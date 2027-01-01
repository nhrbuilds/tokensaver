//go:build (linux && !android) || windows

package tray

import (
	"context"
	"fmt"
)

type quitAnswer struct {
	quit bool
	err  error
}

// Keep the tray responsive while a native modal is open. A second click
// cannot authorize a quit, even if the session count changes underneath it.
type quitPrompt struct {
	ask    func(context.Context, string) (bool, error)
	result <-chan quitAnswer
}

func (p *quitPrompt) open(ctx context.Context, sessions int) {
	if p.result != nil {
		return
	}
	message := "This will stop the shared server and close linked TokenSaver windows."
	if sessions == 1 {
		message += "\n\n1 active MCP session will disconnect."
	} else if sessions > 1 {
		message += fmt.Sprintf("\n\n%d active MCP sessions will disconnect.", sessions)
	}
	result := make(chan quitAnswer, 1)
	p.result = result
	go func() {
		yes, err := p.ask(ctx, message)
		result <- quitAnswer{yes, err}
	}()
}
