package analytics

import (
	"context"
	"log"
	"os"
	"time"
)

// usageKey carries the event under construction through a request context,
// so nested tool implementations can add their source sizes to it.
type usageKey struct{}

// WithEvent attaches e to ctx for the duration of one tool call.
func WithEvent(ctx context.Context, e *Event) context.Context {
	return context.WithValue(ctx, usageKey{}, e)
}

// CurrentEvent returns the event under construction, if any.
func CurrentEvent(ctx context.Context) *Event {
	e, _ := ctx.Value(usageKey{}).(*Event)
	return e
}

// Record appends one finished event to the local store. Failures are logged
// and never propagated: analytics must never break a tool call.
func Record(root string, e Event, start time.Time) {
	if !Enabled() {
		return
	}
	now := time.Now()
	// A CLI call belongs to no MCP session, so it can neither repeat nor
	// follow up: its unset outcome fields are measurements too.
	e.V = TelemetryVersion
	e.Micros = now.Sub(start).Microseconds()
	if e.Source == "" {
		e.Source = "cli"
	}
	var path string
	dir, err := Directory()
	if e.Source == "proxy" {
		// A proxy request has no trustworthy workspace. Never use the daemon cwd.
		e.Project = ""
	} else if err == nil {
		e.Project, path, err = projectIdentity(root)
	}
	if err == nil {
		err = Append(dir, now, e)
		if err == nil && path != "" {
			rememberLabel(dir, e.Project, path)
		}
	}
	// A broken store is silent by default: an agent reading stderr must not
	// see noise about a bookkeeping feature. Verbose runs see the reason.
	if err != nil && os.Getenv("TOKENSAVER_VERBOSE") == "1" {
		log.Printf("analytics unavailable: %v", err)
	}
}
