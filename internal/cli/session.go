package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"tokensaver/internal/proc"
	proxyapi "tokensaver/internal/proxy"
	"tokensaver/internal/route"
)

var sessionExecutable = os.Executable

type sessionProxy struct {
	cmd        *exec.Cmd
	state      proxyapi.State
	done       chan error
	dir        string
	stdinWrite *os.File
	once       sync.Once
}

// startRoutedSession builds an isolated proxy configuration and starts its
// dedicated child. Cross-provider routing is rejected rather than translated
// implicitly.
func startRoutedSession(cfg proxyapi.Config, routes route.Config, provider, upstreamName, model string) (*sessionProxy, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := routes.Validate(); err != nil {
		return nil, err
	}
	var original proxyapi.Upstream
	found := false
	for _, upstream := range cfg.Upstreams {
		if upstream.Provider != provider {
			continue
		}
		if found {
			return nil, errors.New("multiple upstreams match the session provider")
		}
		original, found = upstream, true
	}
	if !found {
		return nil, fmt.Errorf("no %s upstream is configured", provider)
	}
	baseURL := original.BaseURL
	if upstreamName != "" {
		target, ok := routes.RouteTargets[upstreamName]
		if !ok {
			return nil, fmt.Errorf("unknown route target %q", upstreamName)
		}
		if target.Provider != provider {
			return nil, errors.New("cross-provider routing requires a separate dialect design")
		}
		baseURL = target.BaseURL
		if model == "" {
			model = target.Model
		}
	}
	if model == "" {
		return nil, errors.New("route model is required")
	}
	upstream := original
	upstream.BaseURL = baseURL
	upstream.ModelOverride = model
	sessionCfg := cfg
	sessionCfg.Bind = "127.0.0.1:0"
	sessionCfg.Upstreams = map[string]proxyapi.Upstream{"route": upstream}
	if err := sessionCfg.Validate(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "tokensaver-session-")
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0700); err != nil {
		cleanSession(dir)
		return nil, err
	}
	statePath := filepath.Join(dir, "daemon.json")
	sp, err := startSessionProxy(sessionCfg, statePath, dir)
	if err != nil {
		cleanSession(dir)
		return nil, err
	}
	return sp, nil
}

func startSessionProxy(cfg proxyapi.Config, statePath, dir string) (*sessionProxy, error) {
	token, err := proxyapi.NewToken()
	if err != nil {
		return nil, err
	}
	// The token is passed through a transient 0600 file that the child
	// deletes after reading, never through the child's environment, and is
	// scrubbed from the private state file once the parent has read it.
	tokenPath := filepath.Join(dir, "admin-token")
	if err := os.WriteFile(tokenPath, []byte(token), 0600); err != nil {
		return nil, err
	}
	configJSON, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	exe, err := sessionExecutable()
	if err != nil {
		return nil, err
	}
	// The child watches this pipe: if the launcher dies, stdin closes and
	// the session proxy shuts itself down instead of being orphaned.
	watchRead, watchWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer watchRead.Close()
	launched := false
	defer func() {
		if !launched {
			watchWrite.Close()
		}
	}()
	cmd := exec.CommandContext(context.Background(), exe, "proxy", "serve")
	cmd.Stdin = watchRead
	cmd.Env = withoutSensitiveEnv(withoutEnv(os.Environ(), proxyTokenEnv))
	cmd.Env = setEnv(cmd.Env, sessionTokenFileEnv, tokenPath)
	cmd.Env = setEnv(cmd.Env, sessionConfigEnv, string(configJSON))
	cmd.Env = setEnv(cmd.Env, sessionStatePathEnv, statePath)
	cmd.Dir = os.TempDir()
	cmd.Stderr = nil
	ready, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer ready.Close()
	proc.Group(cmd)
	if err := cmd.Start(); err != nil {
		proc.Release(cmd)
		return nil, err
	}
	if err := proc.Attach(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "tokensaver: session process tracking unavailable:", err)
	}
	done := make(chan error, 1)
	go func() { err := cmd.Wait(); proc.Release(cmd); done <- err }()
	fail := func(err error) (*sessionProxy, error) {
		_ = watchWrite.Close()
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		return nil, err
	}
	type result struct {
		line string
		err  error
	}
	lines := make(chan result, 1)
	go func() {
		line, err := bufio.NewReader(ready).ReadString('\n')
		lines <- result{line: line, err: err}
	}()
	select {
	case result := <-lines:
		if result.err != nil || !strings.HasPrefix(result.line, "ready ") {
			return fail(errors.New("session proxy startup failed"))
		}
		state, err := proxyapi.ReadStateAt(statePath)
		if err != nil {
			return fail(errors.New("session proxy state was not published"))
		}
		// Keep the token only in the parent and the transient token file.
		if state.Token != token || state.ConfigID != cfg.ID() {
			return fail(errors.New("unexpected session proxy state"))
		}
		blank, err := json.Marshal(proxyapi.State{Bind: state.Bind})
		if err != nil || os.WriteFile(statePath, blank, 0600) != nil {
			return fail(errors.New("could not clear temporary session state"))
		}
		launched = true
		return &sessionProxy{cmd: cmd, state: state, done: done, dir: dir, stdinWrite: watchWrite}, nil
	case <-time.After(10 * time.Second):
		return fail(errors.New("session proxy startup timed out"))
	}
}

// Only the launcher knows which files belong to its private directory.
func cleanSession(dir string) error {
	for _, name := range []string{"admin-token", "daemon.json"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Remove(dir)
}

// Stop shuts down the child, waits for it, and removes private session state.
func (p *sessionProxy) Stop() {
	if p == nil {
		return
	}
	p.once.Do(func() {
		if p.stdinWrite != nil {
			// Closing the watch pipe is the fallback shutdown signal: the
			// child also exits on its own when the launcher disappears.
			defer p.stdinWrite.Close()
		}
		res, err := proxyRequest(p.state, http.MethodPost, "/admin/shutdown", true)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusNoContent {
				select {
				case <-p.done:
				case <-time.After(5 * time.Second):
					_ = p.cmd.Process.Kill()
					select {
					case <-p.done:
					case <-time.After(5 * time.Second):
					}
				}
				_ = cleanSession(p.dir)
				return
			}
		}
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
		}
		_ = cleanSession(p.dir)
	})
}

func providerForEnv(name string) string {
	upper := strings.ToUpper(name)
	switch {
	case strings.Contains(upper, "ANTHROPIC"):
		return "anthropic"
	case strings.Contains(upper, "OPENAI"):
		return "openai"
	default:
		return ""
	}
}
