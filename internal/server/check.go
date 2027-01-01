package server

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/run"
)

// commandCheck belongs to one request. The server never retains it on the
// shared Config. A recall ID can only come from this execution's own Save.
type commandCheck struct {
	request  run.CheckRequest
	recallID string
}

// finishShell runs after ordinary filtering, error reporting and recall.
// The status header is outside the content budget, like the cut notice.
// Never replace a failed, incomplete or rewritten command with a marker.
func (c Config) finishShell(ctx context.Context, res *mcp.CallToolResult, buf *limitedBuffer, argv []string, rewritten bool) {
	discloseCut(res, buf)
	if c.check == nil || res == nil || len(res.Content) != 1 {
		return
	}
	t, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		return
	}
	header, replace := run.NoCheck, false
	if !rewritten && !res.IsError && !buf.cut && !buf.overflow && ctx.Err() == nil {
		header, replace = c.check.request.Compare(c.Root, argv, buf.bytes(), []byte(t.Text), c.check.recallID)
	}
	if replace {
		t.Text = header
	} else {
		t.Text = header + t.Text
	}
}
