//go:build (linux && !android) || windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"fyne.io/systray"
	"tokensaver/internal/analytics"
	"tokensaver/internal/presence"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

// ErrRunning means a compatible tray verified its identity on the requested port.
var ErrRunning = errors.New("TokenSaver tray is already running")

// The exclusive loopback listener elects the owner even when Desktop and the
// CLI start together. The winner may still be registering its native menu.
func listen(r registry.Registry) (net.Listener, error) {
	deadline := time.Now().Add(3 * time.Second)
	for {
		l, err := net.Listen("tcp4", r.Address())
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, addressInUse) {
			return nil, err
		}
		if _, probeErr := Status(r); probeErr == nil {
			return nil, ErrRunning
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s is in use, but no compatible TokenSaver tray answered. Quit an older tray or move the other server to a different port", r.Address())
		}
		time.Sleep(120 * time.Millisecond)
	}
}

// Run starts the shared tray server on the registry's address and runs the
// system tray until quit, interrupt or a server failure. guide is called
// once the server is listening so the CLI can print connection guidance.
func Run(r registry.Registry, guide func()) error {
	l, err := listen(r)
	if err != nil {
		return err
	}
	defer l.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	sessions := new(server.TraySessions)
	book := &agentBook{address: r.Address()}
	handler, cleanup, err := identifyWith(r, server.SessionHandler(r, sessions), sessions, book)
	if err != nil {
		return err
	}
	defer cleanup()
	httpServer := server.HTTPServer(handler)
	quit := make(chan struct{})
	done, end, err := startTray(func() {
		systray.SetTitle("TokenSaver")
		setIcon(trayIcon)
		systray.SetTooltip("TokenSaver • No agents connected")
		// Nil channels disable the window actions for standalone servers.
		var open, agents, activity, settings <-chan struct{}
		if OpenWindow != nil && r.Address() == fmt.Sprintf("127.0.0.1:%d", registry.DefaultPort) {
			open = systray.AddMenuItem("Open window", "Show or restore TokenSaver").ClickedCh
			agents = systray.AddMenuItem("Connect an agent…", "Open agent setup").ClickedCh
			activity = systray.AddMenuItem("View activity", "See recent tool calls").ClickedCh
			settings = systray.AddMenuItem("Settings…", "Manage the shared server").ClickedCh
			systray.AddSeparator()
		}
		savings := systray.AddMenuItem("Lifetime savings…", "Estimated net output tokens across all projects")
		savings.Disable()
		go analytics.WatchLifetime(ctx, func(value analytics.Lifetime) { savings.SetTitle(value.Label) })
		initial := connectionLabels(presence.Summary{}, 0)
		agentsOnline := systray.AddMenuItem(initial[0], "Agent apps with a recognized name, across MCP and proxy")
		agentsOnline.Disable()
		routes := systray.AddMenuItem(initial[1], "Shared sessions use this server. Direct sessions are started by an agent")
		routes.Disable()
		status := systray.AddMenuItem(initial[2], "Connections through tokensaver proxy")
		status.Disable()
		recent := systray.AddMenuItem(initial[3], "Last three agents seen since startup")
		recent.Disable()
		systray.AddSeparator()
		serverInfo := systray.AddMenuItem("TokenSaver • "+r.Address(), "Shared MCP server")
		serverInfo.Disable()
		systray.AddMenuItem("Read only • shell and cache off", "").Disable()
		systray.AddSeparator()
		item := systray.AddMenuItem("Quit TokenSaver…", "Ask before stopping the shared server")
		go func() {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			last := 0
			var tracker presence.Tracker
			var lastInfo string
			var refresh time.Time
			local := presence.New()
			// Identical inputs give an identical summary, so idle ticks skip the
			// tracker, the book copy and the label formatting.
			var previous presence.Counts
			previousN, updated := 0, false
			prompt := quitPrompt{ask: confirmQuit}
			launch := func(page string) {
				if err := OpenWindow(page); err != nil {
					fmt.Fprintln(os.Stderr, "Could not open TokenSaver:", err)
					serverInfo.SetTitle("Cannot open window · restart TokenSaver")
				} else {
					serverInfo.SetTitle("TokenSaver • " + r.Address())
				}
			}
			for {
				select {
				case now := <-ticker.C:
					n, stats := sessions.Connections()
					if !now.Before(refresh) {
						local = presence.New()
						local.IncludeLocal(now)
						refresh = now.Add(time.Second)
					}
					stats.Merge(local)
					if updated && n == previousN && stats.Equal(previous) {
						continue
					}
					previous, previousN, updated = stats.Clone(), n, true
					summary := tracker.UpdateAt(stats, now)
					book.set(summary, n)
					labels := connectionLabels(summary, n)
					if key := strings.Join(labels[:], "|"); key != lastInfo {
						agentsOnline.SetTitle(labels[0])
						routes.SetTitle(labels[1])
						status.SetTitle(labels[2])
						recent.SetTitle(labels[3])
						systray.SetTooltip("TokenSaver • " + labels[0] + " • " + labels[1])
						lastInfo = key
					}
					// The badge shows every active MCP session, the same total
					// as the menu and the Desktop page.
					if total := max(summary.Sessions, n); total != last {
						setIcon(badgeIcon(total))
						last = total
					}
				case <-open:
					launch("")
				case <-agents:
					launch("agents")
				case <-activity:
					launch("activity")
				case <-settings:
					launch("tray")
				case <-item.ClickedCh:
					prompt.open(ctx, sessions.Count())
				case answer := <-prompt.result:
					prompt.result = nil
					if answer.err != nil {
						fmt.Fprintln(os.Stderr, "Could not show quit dialog:", answer.err)
						serverInfo.SetTitle("Quit dialog unavailable · TokenSaver is still running")
					} else if answer.quit {
						close(quit)
						return
					}
				case <-ctx.Done():
					return
				}
			}
		}()
	})
	if err != nil {
		return err
	}
	defer end()
	result := make(chan error, 1)
	go func() { result <- httpServer.Serve(l) }()
	if guide != nil {
		guide()
	}
	fmt.Println("ready")
	select {
	case <-ctx.Done():
	case <-done:
	case <-quit:
		if err := notifyQuit(r); err != nil {
			fmt.Fprintln(os.Stderr, "Could not notify Desktop of tray quit:", err)
		}
	case err := <-result:
		return err
	}
	timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(timeout); err != nil {
		return httpServer.Close()
	}
	return nil
}

// connectionLabels describes s for the menu. shared is the number of MCP
// sessions served by this tray. Other MCP sessions are direct (stdio).
func connectionLabels(s presence.Summary, shared int) [4]string {
	count := func(n int, noun string) string {
		if n != 1 {
			noun += "s"
		}
		return fmt.Sprintf("%d %s", n, noun)
	}
	names := strings.Join(s.Recent, ", ")
	if names == "" {
		names = "None yet"
	}
	connected := "No agents connected"
	if s.Agents > 0 {
		connected = count(s.Agents, "agent") + " connected"
	}
	if s.Unknown > 0 {
		connected += " · " + count(s.Unknown, "unidentified client")
	}
	sessions := max(s.Sessions, shared)
	mcp := count(sessions, "MCP session")
	if sessions > 0 {
		mcp += fmt.Sprintf(" (%d shared · %d direct)", shared, sessions-shared)
	}
	return [4]string{connected, mcp, count(s.Connections, "proxy connection"), "Recent · " + names}
}
