package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// lockedBuffer collects stdout writes from concurrent handlers.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) lines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Split(strings.TrimSuffix(b.buf.String(), "\n"), "\n")
}

type sleepInput struct {
	Millis int `json:"millis"`
}

// stdioServer has one tool that waits before answering, so responses are
// still being produced when input ends.
func stdioServer() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "stdio-test", Version: "0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "sleep"}, func(ctx context.Context, _ *mcp.CallToolRequest, in sleepInput) (*mcp.CallToolResult, any, error) {
		select {
		case <-time.After(time.Duration(in.Millis) * time.Millisecond):
		case <-ctx.Done():
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, nil, nil
	})
	return s
}

const stdioInit = `{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
`

// runStdio feeds input, closes it, and returns stdout lines and Run's error.
func runStdio(t *testing.T, input string, drain time.Duration) ([]string, error) {
	t.Helper()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- stdioServer().Run(context.Background(), &StdioTransport{In: strings.NewReader(input), Out: out, Drain: drain})
	}()
	select {
	case err := <-done:
		return out.lines(), err
	case <-time.After(drain + 10*time.Second):
		t.Fatal("server did not exit after end of input")
		return nil, nil
	}
}

func decodeLines(t *testing.T, lines []string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range lines {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("stdout carried a non-protocol line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

// Property 1: malformed lines get an error response and the session goes on.
func TestStdioSurvivesMalformedLines(t *testing.T) {
	bad := []string{"not json", "{", `{"jsonrpc":"2.0","id":9,"bogus":true}`, "{}", "[]", "42", `"text"`, "\x00\x01"}
	rng := rand.New(rand.NewPCG(7, 11))
	for trial := 0; trial < 100; trial++ {
		var in strings.Builder
		in.WriteString(stdioInit)
		calls, invalid := 0, 0
		for i := 0; i < 1+rng.IntN(12); i++ {
			if rng.IntN(2) == 0 {
				fmt.Fprintf(&in, "%s\n", bad[rng.IntN(len(bad))])
				invalid++
			} else {
				calls++
				fmt.Fprintf(&in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"sleep","arguments":{"millis":%d}}}`+"\n", calls, rng.IntN(5))
			}
			if rng.IntN(4) == 0 {
				in.WriteString("\r\n \n")
			}
		}
		lines, err := runStdio(t, in.String(), 5*time.Second)
		if err != nil {
			t.Fatalf("trial %d: Run = %v", trial, err)
		}
		results, parseErrors := 0, 0
		for _, m := range decodeLines(t, lines) {
			switch {
			case m["result"] != nil:
				results++
			case m["error"] != nil:
				parseErrors++
			}
		}
		if results != calls+1 || parseErrors != invalid {
			t.Fatalf("trial %d: %d results and %d errors, want %d and %d\ninput:\n%s\noutput:\n%s",
				trial, results, parseErrors, calls+1, invalid, in.String(), strings.Join(lines, "\n"))
		}
	}
}

// Property 2: every call read before end of input is answered.
func TestStdioAnswersPendingCallsAtEOF(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5))
	for n := 1; n <= 32; n++ {
		var in strings.Builder
		in.WriteString(stdioInit)
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&in, `{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"sleep","arguments":{"millis":%d}}}`+"\n", i, rng.IntN(200))
		}
		lines, err := runStdio(t, in.String(), 10*time.Second)
		if err != nil {
			t.Fatalf("%d requests: Run = %v", n, err)
		}
		seen := map[float64]bool{}
		for _, m := range decodeLines(t, lines) {
			if id, ok := m["id"].(float64); ok && m["result"] != nil {
				seen[id] = true
			}
		}
		if len(seen) != n {
			t.Fatalf("%d requests: %d of %d calls answered", n, len(seen), n)
		}
	}
}

// The drain bound ends the session even when a call never finishes.
func TestStdioDrainIsBounded(t *testing.T) {
	in := stdioInit + `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"sleep","arguments":{"millis":60000}}}` + "\n"
	start := time.Now()
	if _, err := runStdio(t, in, 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("drain took %v", elapsed)
	}
}

// A cancelled call is not waited for.
func TestStdioCancelledCallIsNotDrained(t *testing.T) {
	in := stdioInit + `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"sleep","arguments":{"millis":60000}}}
{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}
`
	start := time.Now()
	if _, err := runStdio(t, in, 20*time.Second); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("cancelled call held the session for %v", elapsed)
	}
}

// An oversized line is refused without ending the session.
func TestStdioOversizedLine(t *testing.T) {
	in := stdioInit + `{"jsonrpc":"2.0","id":5,"method":"ping","params":{"pad":"` + strings.Repeat("x", maxStdioLine+1) + "\"}}\n" +
		`{"jsonrpc":"2.0","id":6,"method":"ping"}` + "\n"
	lines, err := runStdio(t, in, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var tooLong, pong bool
	for _, m := range decodeLines(t, lines) {
		if e, ok := m["error"].(map[string]any); ok && e["code"] == float64(-32600) {
			tooLong = true
		}
		if m["id"] == float64(6) && m["result"] != nil {
			pong = true
		}
	}
	if !tooLong || !pong {
		t.Fatalf("oversized %v, later ping %v:\n%s", tooLong, pong, strings.Join(lines, "\n"))
	}
}

// Valid traffic passes through unchanged: the SDK's own stdio transport and
// this one give the same responses.
func TestStdioMatchesSDKForValidTraffic(t *testing.T) {
	in := stdioInit + `{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"sleep","arguments":{"millis":0}}}
{"jsonrpc":"2.0","id":4,"method":"nosuch/method"}
`
	ours, err := runStdio(t, in, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// The SDK transport may stop before answering; let it finish by holding
	// input open until all four responses arrive.
	pr, pw := io.Pipe()
	out := &lockedBuffer{}
	done := make(chan error, 1)
	go func() {
		done <- stdioServer().Run(context.Background(), &mcp.IOTransport{Reader: pr, Writer: nopWriteCloser{out}})
	}()
	io.WriteString(pw, in)
	deadline := time.Now().Add(5 * time.Second)
	for len(decodeLines(t, out.lines())) < 4 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	pw.Close()
	<-done
	byID := func(lines []string) map[string]string {
		m := map[string]string{}
		for _, line := range lines {
			var v struct {
				ID json.RawMessage `json:"id"`
			}
			if json.Unmarshal([]byte(line), &v) == nil {
				m[string(v.ID)] = line
			}
		}
		return m
	}
	want, got := byID(out.lines()), byID(ours)
	if len(want) != 4 {
		t.Fatalf("SDK transport answered %d of 4", len(want))
	}
	for id, line := range want {
		if got[id] != line {
			t.Errorf("id %s:\n got %s\nwant %s", id, got[id], line)
		}
	}
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func TestReadLineSplitsAndBounds(t *testing.T) {
	r := bufio.NewReaderSize(strings.NewReader("short\n"+strings.Repeat("x", maxStdioLine+1)+"\nlast"), 16)
	for _, want := range []struct {
		line    string
		tooLong bool
	}{{"short\n", false}, {"", true}, {"last", false}} {
		line, tooLong, _ := readLine(r)
		if string(line) != want.line || tooLong != want.tooLong {
			t.Fatalf("readLine = %q %v, want %q %v", line, tooLong, want.line, want.tooLong)
		}
	}
}

func TestStdioPipeRecoversBeforeEOF(t *testing.T) {
	input, send := io.Pipe()
	output, reply := io.Pipe()
	defer input.Close()
	defer output.Close()
	done := make(chan error, 1)
	go func() { done <- stdioServer().Run(t.Context(), &StdioTransport{In: input, Out: reply}) }()
	go func() {
		io.WriteString(send, stdioInit+"not json\n"+`{"jsonrpc":"2.0","id":23,"method":"tools/list"}`+"\n"+`{"jsonrpc":"2.0","id":24,"method":"missing"}`+"\n")
	}()
	// A live client waits for answers before closing its input.
	tmr := time.AfterFunc(5*time.Second, func() { output.Close() })
	defer tmr.Stop()
	decoder := json.NewDecoder(output)
	want := map[any]int{"init": 0, nil: -32700, float64(23): 0, float64(24): -32601}
	for range 4 {
		var resp struct {
			ID    any `json:"id"`
			Error struct {
				Code int `json:"code"`
			} `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		if err := decoder.Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if code, exists := want[resp.ID]; !exists || code != resp.Error.Code || code == 0 && len(resp.Result) == 0 {
			t.Fatalf("unexpected reply %+v", resp)
		}
		delete(want, resp.ID)
	}
	send.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
