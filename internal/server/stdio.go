package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Match the HTTP request limit. CRLF framing is separate from the payload.
const maxStdioLine = 1 << 20

// StdioTransport serves MCP over newline-delimited JSON on stdin and stdout.
//
// The SDK's stdio connection ends the session on the first line it cannot
// decode and stops writing as soon as stdin closes. This transport screens
// each line first: a line that is not JSON-RPC gets an error response and the
// session continues. At end of input it waits, up to Drain, for answers to
// every call already read before ending the session. Valid lines reach the
// SDK unchanged, so protocol negotiation, batching and cancellation behave as
// before. Only protocol messages are written to Out.
type StdioTransport struct {
	In    io.Reader     // default os.Stdin
	Out   io.Writer     // default os.Stdout
	Drain time.Duration // how long EOF waits for pending calls; default 35s
}

// Connect implements mcp.Transport.
func (t *StdioTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	in, out, drain := t.In, t.Out, t.Drain
	if in == nil {
		in = os.Stdin
	}
	if out == nil {
		out = os.Stdout
	}
	if drain <= 0 {
		drain = 35 * time.Second
	}
	w := &stdioWriter{w: out, closed: make(chan struct{}), pending: map[jsonrpc.ID]int{}, idle: make(chan struct{}, 1)}
	pr, pw := io.Pipe()
	go screen(in, pw, w, drain)
	return (&mcp.IOTransport{Reader: pr, Writer: w}).Connect(ctx)
}

// DrainFor is the EOF drain bound for a server whose default command timeout
// is timeout: long enough for a running call to finish, capped like the
// shell op's own limit.
func DrainFor(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return min(timeout, 10*time.Minute) + 5*time.Second
}

// screen copies valid messages from in to the SDK and answers invalid ones.
func screen(in io.Reader, pw *io.PipeWriter, w *stdioWriter, drain time.Duration) {
	r := bufio.NewReaderSize(in, 64<<10)
	for {
		line, tooLong, err := readLine(r)
		if tooLong {
			w.reply(nil, jsonrpc.CodeInvalidRequest, fmt.Sprintf("message exceeds %d bytes", maxStdioLine))
		} else if msg := bytes.TrimSpace(line); len(msg) > 0 {
			if w.accept(msg) {
				if _, werr := pw.Write(append(msg, '\n')); werr != nil {
					return // the session already ended
				}
			}
		}
		if err != nil {
			w.waitIdle(drain)
			pw.CloseWithError(err)
			return
		}
	}
}

// readLine returns one line without its newline. Lines longer than
// maxStdioLine are consumed to their end and reported as too long.
func readLine(r *bufio.Reader) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > maxStdioLine+2 {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if len(bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r"))) > maxStdioLine {
			return nil, true, err
		}
		return line, tooLong, err
	}
}

// stdioWriter serializes whole-message writes and tracks calls awaiting an
// answer.
type stdioWriter struct {
	mu      sync.Mutex
	w       io.Writer
	pending map[jsonrpc.ID]int
	idle    chan struct{}
	closed  chan struct{}
	once    sync.Once
}

// accept validates one inbound message. It records calls as pending and
// reports whether the message should reach the SDK.
func (s *stdioWriter) accept(msg []byte) bool {
	if !json.Valid(msg) {
		s.reply(nil, jsonrpc.CodeParseError, "parse error")
		return false
	}
	var msgs []json.RawMessage
	batch := msg[0] == '['
	if batch {
		if json.Unmarshal(msg, &msgs) != nil || len(msgs) == 0 {
			s.reply(nil, jsonrpc.CodeInvalidRequest, "invalid request: empty or malformed batch")
			return false
		}
	} else {
		msgs = []json.RawMessage{msg}
	}
	var calls []jsonrpc.ID
	for _, raw := range msgs {
		m, err := jsonrpc.DecodeMessage(raw)
		if err != nil {
			s.reply(rawID(raw), jsonrpc.CodeInvalidRequest, "invalid request: not a JSON-RPC 2.0 message")
			return false
		}
		req, ok := m.(*jsonrpc.Request)
		if !ok {
			if !answers(raw) {
				s.reply(rawID(raw), jsonrpc.CodeInvalidRequest, "invalid request: a message needs a method, result or error")
				return false
			}
			continue
		}
		if req.IsCall() {
			calls = append(calls, req.ID)
		} else if req.Method == "notifications/cancelled" {
			s.cancelled(req.Params)
		}
	}
	s.mu.Lock()
	for _, id := range calls {
		s.pending[id]++
	}
	s.mu.Unlock()
	return true
}

// cancelled forgets a call the client no longer expects an answer to.
func (s *stdioWriter) cancelled(params json.RawMessage) {
	var p struct {
		RequestID any `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	if id, err := jsonrpc.MakeID(p.RequestID); err == nil && id.IsValid() {
		s.mu.Lock()
		s.settle(id)
		s.mu.Unlock()
	}
}

// settle removes one pending call; s.mu must be held.
func (s *stdioWriter) settle(id jsonrpc.ID) {
	if s.pending[id] > 1 {
		s.pending[id]--
		return
	}
	delete(s.pending, id)
	if len(s.pending) == 0 {
		select {
		case s.idle <- struct{}{}:
		default:
		}
	}
}

// Write sends one complete message from the SDK.
func (s *stdioWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.w.Write(p)
	if len(s.pending) > 0 {
		for _, id := range responseIDs(p) {
			s.settle(id)
		}
	}
	return n, err
}

// Close leaves the process's stdout open.
func (s *stdioWriter) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

// reply writes a JSON-RPC error response for a message the SDK never saw.
func (s *stdioWriter) reply(id any, code int64, message string) {
	data, _ := json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		ID      any    `json:"id"`
		Error   struct {
			Code    int64  `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{"2.0", id, struct {
		Code    int64  `json:"code"`
		Message string `json:"message"`
	}{code, message}})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.w.Write(append(data, '\n'))
}

// waitIdle returns once no call is pending or after limit.
func (s *stdioWriter) waitIdle(limit time.Duration) {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for {
		s.mu.Lock()
		n := len(s.pending)
		s.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-s.closed:
			return
		case <-s.idle:
		case <-timer.C:
			return
		}
	}
}

// answers reports whether a response object carries a result or an error.
func answers(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	_, result := m["result"]
	_, failure := m["error"]
	return result || failure
}

// rawID returns a string or number id from a rejected message, else nil.
func rawID(raw json.RawMessage) any {
	var m struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(raw, &m) != nil || len(m.ID) == 0 {
		return nil
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(m.ID))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return nil
	}
	switch v.(type) {
	case string, json.Number:
		return v
	}
	return nil
}

// responseIDs lists the ids answered by one outgoing message or batch.
func responseIDs(p []byte) []jsonrpc.ID {
	p = bytes.TrimSpace(p)
	msgs := []json.RawMessage{p}
	if len(p) > 0 && p[0] == '[' {
		if json.Unmarshal(p, &msgs) != nil {
			return nil
		}
	}
	var ids []jsonrpc.ID
	for _, raw := range msgs {
		if m, err := jsonrpc.DecodeMessage(raw); err == nil {
			if resp, ok := m.(*jsonrpc.Response); ok && resp.ID.IsValid() {
				ids = append(ids, resp.ID)
			}
		}
	}
	return ids
}
