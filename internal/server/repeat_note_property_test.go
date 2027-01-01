package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tokensaver/internal/analytics"
)

// Property 2: repeat notes claim only what is known. Every ordered pair of
// failure categories is sent through the middleware as two identical calls
// with seeded diagnostics. A protocol failure has no tool reply, so as the
// current outcome it must pass through untouched.
//
// **Validates: Requirements 2.3**
func TestPropertyRepeatNotesClaimOnlyWhatIsKnown(t *testing.T) {
	t.Setenv("TOKENSAVER_ANALYTICS", "off")

	kinds := []string{
		analytics.KindArguments, analytics.KindNotFound, analytics.KindDenied,
		analytics.KindBudget, analytics.KindTimeout, analytics.KindCanceled,
		analytics.KindCommand, analytics.KindProtocol, analytics.KindTool,
	}
	rng := rand.New(rand.NewPCG(2, 3))
	words := []string{"open", "missing.txt:", "budget", "exit status 2", "reason unchanged", "change the arguments", "é✓", "\n", "\t", " "}
	diagnostic := func() string {
		var b strings.Builder
		b.WriteString("error: ")
		for range rng.IntN(40) {
			b.WriteString(words[rng.IntN(len(words))])
		}
		fmt.Fprintf(&b, " #%d", rng.Uint32())
		return b.String()
	}

	const rounds = 3
	for round := range rounds {
		for _, earlier := range kinds {
			for _, current := range kinds {
				name := fmt.Sprintf("round %d, %s then %s", round, earlier, current)
				var kind, text string
				protocolErr := errors.New("protocol failure")
				handler := Config{}.measured(newSessionLogs(), func(ctx context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
					if kind == analytics.KindProtocol {
						return nil, protocolErr
					}
					analytics.CurrentEvent(ctx).Kind = kind
					return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil
				})
				req := &mcp.CallToolRequest{Session: &mcp.ServerSession{}, Params: &mcp.CallToolParamsRaw{
					Name:      "condense",
					Arguments: json.RawMessage(`{"op":"read","path":"missing.txt"}`),
				}}

				kind, text = earlier, diagnostic()
				_, _ = handler(context.Background(), "tools/call", req)

				kind, text = current, diagnostic()
				result, err := handler(context.Background(), "tools/call", req)
				if current == analytics.KindProtocol {
					if result != nil || !errors.Is(err, protocolErr) {
						t.Fatalf("%s: protocol failure changed: %v, %v", name, result, err)
					}
					continue
				}
				reply, ok := result.(*mcp.CallToolResult)
				if err != nil || !ok || !reply.IsError || len(reply.Content) != 1 {
					t.Fatalf("%s: reply: %v, %v", name, result, err)
				}
				got := reply.Content[0].(*mcp.TextContent).Text
				note, complete := strings.CutPrefix(got, text)
				if !complete {
					t.Fatalf("%s: diagnostic %q is not complete at the start of %q", name, text, got)
				}
				lower := strings.ToLower(note)
				for _, claim := range []string{"unchanged", "same reason", "same cause"} {
					if strings.Contains(lower, claim) {
						t.Fatalf("%s: note claims %q: %q", name, claim, note)
					}
				}
				mayAdvise := earlier == current &&
					(current == analytics.KindArguments || current == analytics.KindBudget)
				if strings.Contains(lower, "change the arguments") && !mayAdvise {
					t.Fatalf("%s: note advises changing arguments: %q", name, note)
				}
			}
		}
	}
}
