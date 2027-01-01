//go:build (linux && !android) || windows

package tray

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestQuitPrompt(t *testing.T) {
	for _, tc := range []struct {
		n      int
		expect string
		accept bool
		err    error
	}{
		{0, "", false, nil},
		{1, "1 active MCP session will disconnect.", false, nil},
		{3, "3 active MCP sessions will disconnect.", true, nil},
		{1, "1 active MCP session will disconnect.", false, errors.New("no display")},
	} {
		var message string
		p := quitPrompt{ask: func(_ context.Context, s string) (bool, error) {
			message = s
			return tc.accept, tc.err
		}}
		p.open(context.Background(), tc.n)
		first := p.result
		p.open(context.Background(), 0)
		if first == nil || p.result != first {
			t.Fatal("repeated click replaced prompt")
		}
		a := <-first
		if a.quit != tc.accept || a.err != tc.err || !strings.Contains(message, tc.expect) || (tc.n == 0 && strings.Contains(message, "disconnect")) {
			t.Fatal(message, a)
		}
	}
}
