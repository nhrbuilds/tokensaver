package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
)

// measure accounts at the public call boundary. Nested reads contribute
// source sizes to the same event, while labels and diagnostics count in the
// final reply. Refused calls are recorded as "invalid" so a retry loop of
// malformed input stays visible. Retry history is scoped as requestKey says,
// and disabling analytics never disables refusal notes or repeat detection.
func (c Config) measure(logs *sessionLogs) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return c.measured(logs, next)
	}
}

func (c Config) measured(logs *sessionLogs, next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		call, ok := req.(*mcp.CallToolRequest)
		if !ok || call.Params == nil {
			return next(ctx, method, req)
		}
		// A doctor probe is a local connectivity check, not agent usage.
		if call.Params.Meta["tokensaver/doctor"] == true {
			return next(ctx, method, req)
		}
		// The merged surface names every call "condense"; the analytics
		// label comes from the op so recorded events stay comparable with
		// the separate tools this server exposed before the merge.
		tool, measured := measuredTool(call.Params.Arguments)
		// A profile that does not offer the op refuses it, which counts.
		if !measured && !c.Focus && !c.BatchOnly && unmeasuredOp(call.Params.Arguments) {
			return next(ctx, method, req)
		}
		log := c.history
		if log == nil {
			log = logs.forKey(requestKey(req))
		}
		token := log.begin(call.Params.Name, call.Params.Arguments)
		start := time.Now()
		e := analytics.Event{V: analytics.TelemetryVersion, Source: "mcp", Tool: tool, Agent: ClientLabel(call.Session), Repeat: token.seen}
		if !measured {
			e.Tool = "invalid"
		}
		result, err := next(analytics.WithEvent(ctx, &e), method, req)
		reply, ok := result.(*mcp.CallToolResult)
		protocolFailure := !ok || reply == nil || err != nil
		if protocolFailure {
			e.Failed = true
			e.Comparable = false
			e.Kind = analytics.KindProtocol
		} else {
			e.Failed = reply.IsError
			if e.Failed && tool != "condensed_shell" {
				e.Comparable = false
			}
		}
		if !e.Failed {
			e.Kind = ""
		} else if e.Kind == "" {
			// The handler classifies every failure it returns, so an
			// unclassified error result was refused before it ran: the SDK
			// rejected the arguments against the schema.
			e.Kind = analytics.KindArguments
		}
		if e.Failed && token.failed {
			// The exact same request failed earlier in this session. This is
			// a repeated identical failure, never inferred from a previous
			// success. Keep the original refusal and its category.
			e.RepeatFailed = true
			if !protocolFailure {
				if explained, ok := repeatExplained(reply, repeatNoteFor(token.kind, e.Kind)).(*mcp.CallToolResult); ok {
					reply, result = explained, explained
				}
			}
		}
		if !protocolFailure {
			for _, part := range reply.Content {
				if text, ok := part.(*mcp.TextContent); ok {
					e.Returned += int64(len(text.Text))
				}
			}
		}
		label := tool
		if !measured {
			label = "invalid"
		}
		if log.end(token, label, e.Failed, e.Kind) && !e.Failed {
			// Observed follow-up success: a later call of the same operation
			// succeeded. This does not prove the failure was recovered.
			e.Recovered = true
		}
		if !measured && !e.Failed {
			return result, err // an unknown op cannot succeed; do not invent a label
		}
		if !measured {
			e.Comparable = false
		}
		if analytics.Enabled() {
			analytics.Record(c.Root, e, start)
		}
		return result, err
	}
}

// Repeat notes follow a refusal for a request that already failed identically
// in this session. They compare only the two failure categories, because one
// category can cover several causes.
const (
	repeatFixRequestNote    = "This identical request also failed earlier in this session in the same category; change the arguments before resending it."
	repeatSameCategoryNote  = "This identical request also failed earlier in this session in the same category; the cause may differ, so read the current error."
	repeatOtherCategoryNote = "This identical request also failed earlier in this session in a different category; act on the current error above."
)

// repeatNoteFor picks the note for an earlier and a current failure category.
// Only two argument or two budget failures advise changing the arguments.
func repeatNoteFor(earlier, current string) string {
	switch {
	case earlier != current:
		return repeatOtherCategoryNote
	case current == analytics.KindArguments || current == analytics.KindBudget:
		return repeatFixRequestNote
	}
	return repeatSameCategoryNote
}

// repeatExplained returns the error reply with the repeat note appended to
// its text, leaving the original refusal intact and any other content as is.
func repeatExplained(result mcp.Result, note string) mcp.Result {
	reply, ok := result.(*mcp.CallToolResult)
	if !ok || reply == nil {
		return result
	}
	content := make([]mcp.Content, 0, len(reply.Content))
	changed := false
	for _, part := range reply.Content {
		text, ok := part.(*mcp.TextContent)
		if !ok {
			content = append(content, part)
			continue
		}
		copyOf := *text
		copyOf.Text = text.Text + "\n" + note
		content = append(content, &copyOf)
		changed = true
	}
	if !changed {
		return result
	}
	copyOf := *reply
	copyOf.Content = content
	return &copyOf
}

// unmeasuredOp reports a well-formed call to an operation that has no output
// to compare, such as analytics itself. The focus profile does not offer it,
// so there it is refused and recorded like any other unavailable op.
func unmeasuredOp(args json.RawMessage) bool {
	var a struct {
		Op string `json:"op"`
	}
	return json.Unmarshal(args, &a) == nil && a.Op == "analytics"
}

// measuredTool maps one condense call onto the analytics label of the
// operation it runs. Operations without output to compare, and unknown
// payloads, are not measured.
func measuredTool(args json.RawMessage) (string, bool) {
	var a struct {
		Op    string `json:"op"`
		Name  string `json:"name"`
		Cache bool   `json:"cache"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "", false
	}
	switch a.Op {
	case "read":
		if a.Cache {
			return "cached_read", true
		}
		return "condensed_read", true
	case "shell":
		// Shell output is never cached, so cache requests run uncached.
		return "condensed_shell", true
	case "pack", "select", "except":
		if a.Op == "select" && (a.Name == "values" || a.Name == "capture") {
			return a.Name, true
		}
		return a.Op, true
	case "brief":
		return "brief", true
	case "batch":
		return "batch_read", true
	case "log":
		return "inspect_log", true
	case "snapshot":
		return "snapshot_read", true
	case "locate":
		return "repo_locate", true
	case "refs":
		return "repo_refs", true
	case "related":
		return "repo_related", true
	case "json":
		return "json", true
	case "symbols":
		return "repo_symbols", true
	default:
		return "", false
	}
}

// analyticsQuery maps the merged tool's arguments onto an analytics query.
func analyticsQuery(a CondenseInput) analytics.Query {
	return analytics.Query{Period: a.Period, Date: a.Date, By: a.By, Global: a.Global}
}

func (c Config) analyticsReport(q analytics.Query) (string, error) {
	if q.By == "project" {
		return "", errors.New("project list is CLI only")
	}
	dir, err := analytics.Directory()
	if err != nil {
		return "", errors.New("analytics unavailable")
	}
	r, err := q.Report(dir, c.Root, time.Now(), 12)
	if err != nil {
		if errors.Is(err, os.ErrPermission) || errors.Is(err, os.ErrNotExist) {
			return "", errors.New("analytics unavailable")
		}
		return "", err
	}
	if !q.Global {
		r.Scope = "current project"
	}
	var b bytes.Buffer
	r.Print(&b)
	return b.String(), nil
}
