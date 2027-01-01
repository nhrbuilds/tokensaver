package run

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash"
	"io"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/analyze"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
	"tokensaver/internal/recall"
)

const checkPrefix = "check:"

// NoCheck marks a fresh response that must not be reused as a base.
const NoCheck = "check unavailable\n"

// ValidateCheck is always called before execution. Check tags are supplied
// by the caller, never treated as commands, paths or permission to run.
func ValidateCheck(s string) error {
	if s == "check" {
		return nil
	}
	v, ok := strings.CutPrefix(s, checkPrefix)
	if ok && len(v) == base64.RawURLEncoding.EncodedLen(sha256.Size) {
		if b, err := base64.RawURLEncoding.Strict().DecodeString(v); err == nil && len(b) == sha256.Size {
			return nil
		}
	}
	return errors.New("expected check or a complete check: tag from a previous command")
}

// CheckRequest describes an explicit rerun. An empty Since disables checks.
// The delta and raw lines modes persist line indexes, never answers.
type CheckRequest struct {
	Since string
	Store cache.Store
	// RawLines is a CLI-only request for unfiltered output. MCP never
	// enables this, even when supplied with a syntactically valid tag.
	RawLines bool
}

// Validate rejects malformed requests before a child can start.
func (q CheckRequest) Validate() error {
	_, delta := inspect.DeltaBase(q.Since)
	if q.RawLines {
		if _, ok := inspect.LineBase(q.Since); !ok {
			return errors.New("expected lines or a returned lines tag")
		}
	}
	if delta || q.RawLines {
		if q.Store.Dir == "" || q.Store.TTL <= 0 {
			return errors.New("command delta requires an enabled digest cache with a positive lifetime")
		}
		return nil
	}
	return ValidateCheck(q.Since)
}

// Compare returns a prefix or a complete replacement. The caller may only
// use this after a successful, complete, unmodified command execution.
// A failed index write falls back to the ordinary fresh rendering. Asking
// the agent to retry could run a state-changing command twice.
func (q CheckRequest) Compare(root string, argv []string, raw, body []byte, recallID string) (text string, replace bool) {
	if !checkableCommand(root, argv) {
		return NoCheck, false
	}
	if q.RawLines {
		if recallID != "" || !bytes.Equal(raw, body) {
			return NoCheck, false
		}
		reply, err := inspect.LineDelta(string(raw), q.Since, cache.Key("raw-command-v1", root, argv), q.Store)
		if err != nil {
			return NoCheck, false
		}
		return reply, true
	}
	if !checkableOutput(raw, body) {
		return NoCheck, false
	}
	if _, delta := inspect.DeltaBase(q.Since); delta {
		// Only exact output or a reduction with a new recovery ID can be
		// compared. A lossy view without an ID could mask changes on a rerun.
		recalled := hasRecall(body, recallID)
		if !recalled && !bytes.Equal(raw, body) {
			return NoCheck, false
		}
		// Separate a literal result from a reduction with a recall footer.
		// A future command might itself print what looks like an old hint.
		scope := cache.Key("command-v1", root, argv, recalled)
		reply, err := inspect.TextDelta(string(body), q.Since, scope, q.Store, condense.Limits{Chars: 262144, Lines: 10000})
		if err != nil {
			return NoCheck, false
		}
		return reply, true
	}
	return checkHeader(q.Since, root, argv, raw, body, recallID)
}

func hasRecall(body []byte, id string) bool {
	return len(id) == recall.IDLength && bytes.HasSuffix(bytes.TrimSuffix(body, []byte("\n")), []byte("tokensaver recall "+id))
}

func checkableCommand(root string, argv []string) bool {
	if root == "" || len(argv) == 0 || !utf8.ValidString(root) || recall.SensitiveArgs(argv) {
		return false
	}
	for _, arg := range argv {
		if !utf8.ValidString(arg) {
			return false
		}
	}
	return true
}

func checkableOutput(raw, body []byte) bool {
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 ||
		!utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return false
	}
	var scanner recall.Scanner
	scanner.Write(raw)
	if !bytes.Equal(raw, body) {
		scanner.Write([]byte{'\n'})
		scanner.Write(body)
	}
	return !scanner.Found()
}

// checkHeader returns the line to prepend and whether the caller may reuse
// its retained body. Only a successful, uncut execution is eligible. Include
// both the complete captured stream and the rendered body: a filter may hide
// source changes, or produce a different view of the same stream.
func checkHeader(since, root string, argv []string, raw, body []byte, recallID string) (string, bool) {
	h := sha256.New()
	// Length prefixes distinguish argument boundaries, including empty args.
	hashPart(h, []byte("tokensaver-command-v1"))
	hashPart(h, []byte(root))
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(argv))))
	for _, a := range argv {
		hashPart(h, []byte(a))
	}
	hashPart(h, raw)
	// Only remove the fresh, internally generated ID. Reissue the new recall
	// command on a hit so a retained summary never relies on an expired entry.
	hint := ""
	if hasRecall(body, recallID) {
		trimmed := bytes.TrimSuffix(body, []byte("\n"))
		hashPart(h, trimmed[:len(trimmed)-len(recallID)])
		hashPart(h, body[len(trimmed):])
		hint = "tokensaver recall " + recallID + "\n"
	} else {
		hashPart(h, body)
	}
	tag := checkPrefix + base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	if since == tag {
		return "check unchanged\n" + hint, true
	}
	return tag + "\n", false
}

func hashPart(h hash.Hash, b []byte) {
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(b)))
	h.Write(size[:])
	h.Write(b)
}

// finishCheck buffers only the normal bounded rendering. The capture path
// handles unbounded results separately and still streams on overflow.
func (o Options) finishCheck(argv []string, plan analyze.Plan, raw rawOutput, reportPath string, rewritten bool, s Summary, root string, active bool) (Summary, error) {
	var rendered bytes.Buffer
	if o.Check.RawLines {
		rendered = raw.buf
		s.Filter = "lines"
	} else {
		render := o
		render.Stdout = &rendered
		s = render.finish(argv, plan, raw, reportPath, rewritten, s)
	}
	header, replace := NoCheck, false
	if !s.Failed && !raw.cut && reportPath == "" && !rewritten && active {
		header, replace = o.Check.Compare(root, argv, raw.buf.Bytes(), rendered.Bytes(), s.ID)
	}
	n, err := io.WriteString(o.Stdout, header)
	s.Returned = int64(n)
	if err != nil {
		return s, err
	}
	if !replace {
		n, err = o.Stdout.Write(rendered.Bytes())
		s.Returned += int64(n)
		if err != nil {
			return s, err
		}
	}

	return s, nil
}

// overflowWriter marks the raw fallback before the first byte is streamed.
// This also keeps a child-printed "check unchanged" from acting as a header.
type overflowWriter struct {
	dst    io.Writer
	prefix int
}

func (w *overflowWriter) Write(p []byte) (int, error) {
	if w.prefix == 0 {
		n, err := io.WriteString(w.dst, NoCheck)
		w.prefix = n
		if err != nil {
			return 0, err
		}
	}
	return w.dst.Write(p)
}
