//go:build (linux && !android) || windows

package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"time"

	"tokensaver/internal/registry"
	"tokensaver/internal/tray"
)

func trayCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver tray", flag.ContinueOnError)
	port := f.Int("port", registry.DefaultPort, "shared loopback port")
	foreground := f.Bool("foreground", false, "keep terminal attached and show metrics")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("use config AGENT --auto to get a reusable agent profile")
	}
	r, err := registry.ProjectRegistry(*port)
	if err != nil {
		return err
	}
	guide := func() { trayGuide(r, *port) }
	if _, err := tray.Status(r); err == nil {
		if *foreground {
			fmt.Println("running")
		}
		log.Printf("TokenSaver tray already running at %s", r.Address())
		return nil
	}
	if !*foreground {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := exec.Command(exe, "tray", "--foreground", "--port", fmt.Sprint(*port))
		detachTray(cmd)
		ready, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		defer ready.Close()
		if err = cmd.Start(); err != nil {
			return err
		}
		// A non-responsive session bus must not strand the caller or a child.
		timer := time.AfterFunc(16*time.Second, func() { _ = cmd.Process.Kill() })
		line, err := bufio.NewReader(ready).ReadString('\n')
		if !timer.Stop() {
			_ = cmd.Wait()
			return errors.New("tray startup timed out")
		}
		if err == nil && line == "running\n" {
			if err := cmd.Wait(); err != nil {
				return err
			}
			log.Printf("TokenSaver tray already running at %s", r.Address())
			return nil
		}
		if err != nil || line != "ready\n" {
			cmd.Wait()
			return fmt.Errorf("tray startup failed: %s", line)
		}
		log.Printf("Started tokensaver tray (PID %d)", cmd.Process.Pid)
		cmd.Process.Release()
		guide()
		return nil
	}
	// Use stdout only for the detached parent's readiness handshake.
	if err := tray.Run(r, guide); err != nil {
		if errors.Is(err, tray.ErrRunning) {
			fmt.Println("running")
			log.Printf("TokenSaver tray already running at %s", r.Address())
			return nil
		}
		fmt.Println(err)
		return err
	}
	return nil
}

func trayGuide(r registry.Registry, port int) {
	log.Printf("tokensaver tray | http://%s/mcp | read only | use Quit in the tray to stop", r.Address())
	log.Printf("Connect each agent once with tokensaver config AGENT --auto --port %d. Use tokensaver projects list to inspect registrations.", port)
	for _, a := range agents {
		log.Printf("  %-15s %s", a, destinations[a])
	}
}
