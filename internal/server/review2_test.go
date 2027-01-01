package server

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tokensaver/internal/condense"
)

func TestTruncatedTailKeepsEndOfPartialLongLine(t *testing.T) {
	var buf limitedBuffer
	buf.max = filterBudget
	buf.Write([]byte(strings.Repeat("x", 11<<20) + "END-OF-LONG-LINE\nFINAL-ERROR-LINE\n"))
	res := Config{Quiet: true}.truncatedResult(context.Background(), "run", "x", &buf, nil, condense.Limits{Lines: 200, Chars: 8000})
	text := res.Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"END-OF-LONG-LINE", "FINAL-ERROR-LINE"} {
		if !strings.Contains(text, want) {
			t.Errorf("lost %s; tail: %q", want, text[max(0, len(text)-300):])
		}
	}
}
