package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"slices"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

// argumentError marks input the server refuses before doing any work, so
// analytics can tell a malformed call from a failed one.
type argumentError struct{ error }

func (e argumentError) Unwrap() error { return e.error }

func badArguments(err error) error {
	if err == nil {
		return nil
	}
	return argumentError{err}
}

// failureKind maps an error onto one fixed analytics category. The message
// itself is never recorded: it can hold paths and file contents.
func failureKind(err error) string {
	var arg argumentError
	var exit *exec.ExitError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &arg):
		return analytics.KindArguments
	case errors.Is(err, context.DeadlineExceeded):
		return analytics.KindTimeout
	case errors.Is(err, context.Canceled):
		return analytics.KindCanceled
	case errors.As(err, &exit), errors.Is(err, exec.ErrWaitDelay), errors.Is(err, exec.ErrNotFound):
		return analytics.KindCommand
	case errors.Is(err, inspect.ErrBudget), errors.Is(err, condense.ErrLosslessCeiling), errors.Is(err, condense.ErrMatchLineBudget),
		errors.Is(err, errBriefBudget), strings.HasPrefix(err.Error(), batchBudget), strings.HasPrefix(err.Error(), batchLabelBudget):
		return analytics.KindBudget
	case errors.Is(err, fs.ErrNotExist):
		return analytics.KindNotFound
	case errors.Is(err, fs.ErrPermission), escapesRoot(err):
		return analytics.KindDenied
	}
	return analytics.KindTool
}

// batchBudget starts both batch over-budget messages, which have no
// sentinel. TestFailureKindBatchBudget pins the text.
const batchBudget = "batch exceeds output budget"

// batchLabelBudget starts the message for labels that cannot fit.
const batchLabelBudget = "batch labels exceed output budget"

// escapesRoot reports an os.Root refusal of a path outside the project. The
// standard library exposes no sentinel for it, only this fixed text.
func escapesRoot(err error) bool {
	var pe *fs.PathError
	return errors.As(err, &pe) && strings.Contains(pe.Err.Error(), "escapes from parent")
}

// classify records the category of a failed call on the current event. The
// first category wins, so the cause seen deepest in the call is kept.
func classify(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if e := analytics.CurrentEvent(ctx); e != nil && e.Kind == "" {
		e.Kind = failureKind(err)
	}
}

// concluded records why a call as a whole failed. Its own error replaces a
// category left by one of its parts, such as a batch that ran over budget
// after a file was missing. An error that lost its identity on the way up
// says less than the part did, so it does not replace.
func concluded(ctx context.Context, err error) {
	if err == nil {
		return
	}
	if e := analytics.CurrentEvent(ctx); e != nil {
		if kind := failureKind(err); kind != analytics.KindTool || e.Kind == "" {
			e.Kind = kind
		}
	}
}

// callState is the last completed outcome of one exact tool call. Only a
// digest, a boolean and a fixed failure category are stored; arguments and
// file content are never kept.
type callState struct {
	done   bool
	failed bool
	kind   string
}

// callToken is what one session knew about an exact call before it ran.
type callToken struct {
	key    [sha256.Size]byte
	seen   bool
	failed bool
	kind   string
}

// callLog remembers which calls one MCP session has seen, by a digest of the
// tool name and normalized arguments. It separates a previously seen call
// from a previous failure: a successful read followed by a missing file is a
// repeat of the request, not a repeated identical failure.
type callLog struct {
	mu   sync.Mutex
	seen map[[sha256.Size]byte]callState
	// failed holds the operation labels whose last call in this session
	// failed. A success on the same label consumes it and is recorded as an
	// observed follow-up success, not proof of recovery. Only labels, never
	// arguments or paths.
	failed map[string]struct{}
}

// maxFailedOps bounds the follow-up state on a long-lived shared server.
const maxFailedOps = 1024

// maxLoggedCalls bounds memory on a long-lived shared server. Past it new
// calls are no longer compared.
const maxLoggedCalls = 4096

// maxLoggedSessions bounds per-session retry histories. The least recently
// used one is dropped first; each history is itself bounded.
const maxLoggedSessions = 64

func newCallLog() *callLog {
	return &callLog{seen: make(map[[sha256.Size]byte]callState), failed: make(map[string]struct{})}
}

// sessionLogs keeps one retry history per MCP session, including separate
// clients connected through a shared tray server. Stateless HTTP requests
// have no session identity and share one history per server.
type sessionLogs struct {
	mu    sync.Mutex
	logs  map[any]*callLog
	order []any // least recently used first
}

func newSessionLogs() *sessionLogs {
	return &sessionLogs{logs: make(map[any]*callLog)}
}

// sessionKey identifies a session by its ID or, without one, by the session
// value itself. Holding the value keeps a closed session alive while its
// history is kept, so the runtime cannot hand its address to a new session.
func sessionKey(sess mcp.Session) any {
	if sess == nil {
		return "default"
	}
	if id := sess.ID(); id != "" {
		return "id:" + id
	}
	return sess
}

// statelessKey is the history of HTTP requests without a session ID. Each of
// them arrives on a temporary session, which would never match an earlier call.
const statelessKey = "stateless-http"

// requestKey identifies the history a request belongs to. Only the HTTP
// transports attach headers, so stdio and in-memory sessions without an ID
// stay separate.
func requestKey(req mcp.Request) any {
	sess := req.GetSession()
	if extra := req.GetExtra(); extra != nil && extra.Header != nil && sess.ID() == "" {
		return statelessKey
	}
	return sessionKey(sess)
}

func (s *sessionLogs) forSession(sess mcp.Session) *callLog {
	return s.forKey(sessionKey(sess))
}

func (s *sessionLogs) forKey(key any) *callLog {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.logs == nil {
		s.logs = make(map[any]*callLog)
	}
	if l, ok := s.logs[key]; ok {
		i := slices.Index(s.order, key)
		s.order = append(slices.Delete(s.order, i, i+1), key)
		return l
	}
	if len(s.order) >= maxLoggedSessions {
		delete(s.logs, s.order[0])
		s.order = s.order[1:]
	}
	l := newCallLog()
	s.logs[key] = l
	s.order = append(s.order, key)
	return l
}

// fail records that the last call of one operation label failed.
func (l *callLog) fail(label string) {
	if l == nil || label == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.failed) < maxFailedOps {
		l.failed[label] = struct{}{}
	}
}

// recover reports whether this successful call follows a failed call of the
// same operation, or a rejected malformed call (the "invalid" label), in this
// process. A failure is consumed by the first success that answers it.
func (l *callLog) recover(label string) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.failed[label]; ok {
		delete(l.failed, label)
		return true
	}
	if label != "invalid" {
		if _, ok := l.failed["invalid"]; ok {
			delete(l.failed, "invalid")
			return true
		}
	}
	return false
}

// callKey hashes the tool name and normalized arguments. Arguments are
// decoded and encoded again so key order and spacing do not hide a repeat.
// Undecodable arguments compare as their raw bytes.
func callKey(name string, args json.RawMessage) [sha256.Size]byte {
	norm := []byte(args)
	var v any
	if json.Unmarshal(args, &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			norm = b
		}
	}
	return sha256.Sum256(append([]byte(name+"\x00"), norm...))
}

// begin records one call before it runs and reports what the same session
// knew about the exact call: whether it was seen before and, when that
// previous call finished, whether it had failed and with which category. A
// placeholder entry lets concurrent identical calls see each other and counts
// toward the memory bound.
func (l *callLog) begin(name string, args json.RawMessage) callToken {
	if l == nil {
		return callToken{}
	}
	key := callKey(name, args)
	l.mu.Lock()
	defer l.mu.Unlock()
	tok := callToken{key: key}
	if state, ok := l.seen[key]; ok {
		tok.seen = true
		if state.done {
			tok.failed, tok.kind = state.failed, state.kind
		}
	} else if len(l.seen) < maxLoggedCalls {
		l.seen[key] = callState{}
	}
	return tok
}

// end records the outcome of a call and updates operation-level follow-up
// history. It reports whether this successful call followed a failure of the
// same operation label in this session: an observed follow-up success, not
// proof that the agent recovered or corrected its request.
func (l *callLog) end(tok callToken, label string, failed bool, kind string) bool {
	if l == nil {
		return false
	}
	recovered := false
	if failed {
		l.fail(label)
	} else {
		recovered = l.recover(label)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.seen[tok.key]; ok || len(l.seen) < maxLoggedCalls {
		l.seen[tok.key] = callState{done: true, failed: failed, kind: kind}
	}
	return recovered
}
