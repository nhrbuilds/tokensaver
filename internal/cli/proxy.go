package cli

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	proxyapi "tokensaver/internal/proxy"
)

const (
	proxyTokenEnv       = "TOKENSAVER_PROXY_ADMIN_TOKEN"
	sessionConfigEnv    = "TOKENSAVER_SESSION_CONFIG"
	sessionStatePathEnv = "TOKENSAVER_SESSION_STATE_PATH"
	sessionTokenFileEnv = "TOKENSAVER_SESSION_TOKEN_FILE"
)

func proxyCommand(args []string) error {
	action := "start"
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		action, args = args[0], args[1:]
	}
	switch action {
	case "start":
		return proxyStart(args)
	case "serve":
		return proxyServe(args)
	case "status":
		return proxyStatus(args)
	case "stop":
		return proxyStop(args)
	case "env":
		return proxyEnv(args)
	default:
		return usagef(fmt.Errorf("unknown proxy action %q. Run tokensaver --help.", action))
	}
}

func proxyStart(args []string) error {
	f := flag.NewFlagSet("tokensaver proxy start", flag.ContinueOnError)
	configPath := f.String("config", "", "user proxy configuration file")
	bind := f.String("bind", "", "override the configured loopback bind address")
	foreground := f.Bool("foreground", false, "run in the foreground instead of detaching")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected proxy start argument")
	}
	cfg, err := proxyapi.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if *bind != "" {
		cfg.Bind = *bind
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	path, err := absoluteProxyConfigPath(*configPath)
	if err != nil {
		return err
	}
	if *foreground {
		// The shared state path belongs to the detached daemon. Never run a
		// foreground proxy on top of a healthy daemon state.
		if state, err := proxyapi.ReadState(); err == nil {
			if checkProxy(state) == nil {
				return errors.New("a detached proxy is already running; stop it with `tokensaver proxy stop` first")
			}
			_ = proxyapi.RemoveState()
		}
		return serveProxy(cfg, "")
	}
	if strings.HasSuffix(cfg.Bind, ":0") {
		return errors.New("detached proxy requires a fixed port; use --foreground or a fixed --bind")
	}
	return startProxyDaemon(cfg, path)
}

func absoluteProxyConfigPath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	return filepath.Abs(path)
}

func proxyServe(args []string) error {
	f := flag.NewFlagSet("tokensaver proxy serve", flag.ContinueOnError)
	configPath := f.String("config", "", "user proxy configuration file")
	bind := f.String("bind", "", "override the configured loopback bind address")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected proxy serve argument")
	}
	sessionConfig := os.Getenv(sessionConfigEnv)
	statePath := os.Getenv(sessionStatePathEnv)
	if sessionConfig == "" && (statePath != "" || os.Getenv(sessionTokenFileEnv) != "") {
		return errors.New("private state requires a session configuration")
	}
	var cfg proxyapi.Config
	if sessionConfig != "" {
		if *configPath != "" || *bind != "" {
			return errors.New("session config cannot be combined with --config or --bind")
		}
		if statePath == "" {
			return errors.New("session config requires a private state path")
		}
		defaultPath, err := proxyapi.StatePath()
		if err == nil && filepath.Clean(statePath) == filepath.Clean(defaultPath) {
			return errors.New("session config cannot use the shared daemon state path")
		}
		// A session owns only two files in a fresh launcher directory.
		// Never create, overwrite or remove paths inherited from an
		// unrelated environment.
		dir := filepath.Dir(statePath)
		if filepath.Dir(dir) != filepath.Clean(os.TempDir()) || !strings.HasPrefix(filepath.Base(dir), "tokensaver-session-") ||
			statePath != filepath.Join(dir, "daemon.json") || os.Getenv(sessionTokenFileEnv) != filepath.Join(dir, "admin-token") || os.Getenv(proxyTokenEnv) != "" {
			return errors.New("invalid private session paths")
		}
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return errors.New("invalid private session directory")
		}
		if _, err := os.Lstat(statePath); !errors.Is(err, os.ErrNotExist) {
			return errors.New("session state already exists")
		}
		if info, err := os.Lstat(os.Getenv(sessionTokenFileEnv)); err != nil || !info.Mode().IsRegular() || info.Size() != 64 {
			return errors.New("invalid session token file")
		}
		if err := json.Unmarshal([]byte(sessionConfig), &cfg); err != nil {
			return errors.New("invalid session proxy config")
		}
	} else {
		var err error
		cfg, err = proxyapi.LoadConfig(*configPath)
		if err != nil {
			return err
		}
		if *bind != "" {
			cfg.Bind = *bind
		}
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	token := os.Getenv(proxyTokenEnv)
	if token == "" {
		// Session children receive the token through a transient 0600 file
		// instead of the process environment.
		if path := os.Getenv(sessionTokenFileEnv); path != "" {
			data, err := os.ReadFile(path)
			if err != nil {
				return errors.New("proxy serve could not read the session token file")
			}
			if err := os.Remove(path); err != nil {
				return errors.New("could not clear session token file")
			}
			token = strings.TrimSpace(string(data))
		}
	}
	if token == "" {
		return errors.New("proxy serve requires the private admin token")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if sessionConfig != "" {
		// The launcher holds the write end of our stdin pipe. When it closes
		// — normally or because the launcher died — shut the session down
		// and remove its private state directory.
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			cancel()
		}()
	}
	err := proxyapi.Serve(serveCtx, cfg, proxyapi.State{Bind: cfg.Bind, Token: token, StatePath: statePath}, func(state proxyapi.State) {
		fmt.Printf("ready %s\n", state.Bind)
	})
	// Serve owns the state file. Only remove an empty launcher-created
	// directory if the parent exited before it could perform cleanup.
	if sessionConfig != "" && filepath.Base(statePath) == "daemon.json" {
		dir := filepath.Dir(statePath)
		if filepath.Dir(dir) == filepath.Clean(os.TempDir()) && strings.HasPrefix(filepath.Base(dir), "tokensaver-session-") {
			_ = os.Remove(dir)
		}
	}
	return err
}

func serveProxy(cfg proxyapi.Config, token string) error {
	if token == "" {
		var err error
		token, err = proxyapi.NewToken()
		if err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return proxyapi.Serve(ctx, cfg, proxyapi.State{Bind: cfg.Bind, Token: token}, func(state proxyapi.State) {
		fmt.Fprintf(os.Stderr, "tokensaver proxy listening on http://%s\n", state.Bind)
	})
}

func startProxyDaemon(cfg proxyapi.Config, configPath string) error {
	state, started, err := ensureProxyDaemon(cfg, configPath)
	if err != nil {
		return err
	}
	if started {
		fmt.Printf("Started tokensaver proxy on http://%s\n", state.Bind)
	} else {
		fmt.Printf("Already running on http://%s\n", state.Bind)
	}
	return nil
}

// ensureProxyDaemon returns a verified running proxy without writing to the
// caller's stdout or stderr. started is false when an existing daemon was reused.
func ensureProxyDaemon(cfg proxyapi.Config, configPath string) (proxyapi.State, bool, error) {
	if state, err := proxyapi.ReadState(); err == nil {
		if checkProxy(state) == nil {
			if state.ConfigID != cfg.ID() {
				return proxyapi.State{}, false, errors.New("running proxy has different settings; stop it before changing the configuration or bind")
			}
			return state, false, nil
		}
		if err := proxyapi.RemoveState(); err != nil {
			return proxyapi.State{}, false, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return proxyapi.State{}, false, err
	}
	token, err := proxyapi.NewToken()
	if err != nil {
		return proxyapi.State{}, false, err
	}
	exe, err := os.Executable()
	if err != nil {
		return proxyapi.State{}, false, err
	}
	cmd := exec.Command(exe, "proxy", "serve", "--config", configPath, "--bind", cfg.Bind)
	// The daemon serves user config only. It needs no provider credentials
	// and no session routing variables, so neither reaches the child.
	cmd.Env = withoutEnv(os.Environ(), sessionConfigEnv)
	cmd.Env = withoutEnv(cmd.Env, sessionStatePathEnv)
	cmd.Env = withoutEnv(cmd.Env, sessionTokenFileEnv)
	cmd.Env = withoutSensitiveEnv(cmd.Env)
	cmd.Env = setEnv(cmd.Env, proxyTokenEnv, token)
	cmd.Dir = os.TempDir()
	cmd.Stderr = nil
	ready, err := cmd.StdoutPipe()
	if err != nil {
		return proxyapi.State{}, false, err
	}
	defer ready.Close()
	detachProxyCommand(cmd)
	if err := cmd.Start(); err != nil {
		return proxyapi.State{}, false, err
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
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return proxyapi.State{}, false, errors.New("proxy startup failed")
		}
		state, err := proxyapi.ReadState()
		if err == nil && (state.ConfigID != cfg.ID() || state.Token != token) {
			err = errors.New("unexpected proxy state")
		}
		if err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			// A concurrent start may have published a healthy daemon state
			// between our failed read and the kill. Only remove state that
			// no live daemon owns.
			if latest, readErr := proxyapi.ReadState(); readErr == nil && checkProxy(latest) != nil {
				_ = proxyapi.RemoveState()
			}
			return proxyapi.State{}, false, errors.New("proxy state was not published")
		}
		_ = cmd.Process.Release()
		return state, true, nil
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return proxyapi.State{}, false, errors.New("proxy startup timed out")
	}
}

func proxyStatus(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: tokensaver proxy status")
	}
	state, err := proxyapi.ReadState()
	if err != nil {
		return errors.New("proxy is not running")
	}
	if err := checkProxy(state); err != nil {
		return errors.New("proxy is not running")
	}
	fmt.Printf("running on http://%s\n", state.Bind)
	return nil
}

func proxyStop(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: tokensaver proxy stop")
	}
	state, err := proxyapi.ReadState()
	if err != nil {
		return errors.New("proxy is not running")
	}
	if err := checkProxy(state); err != nil {
		return errors.New("proxy is not running")
	}
	res, err := proxyRequest(state, http.MethodPost, "/admin/shutdown", true)
	if err != nil {
		return errors.New("proxy is not running")
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("proxy shutdown failed with status %d", res.StatusCode)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if checkProxy(state) != nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("proxy shutdown did not complete")
}

func proxyEnv(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: tokensaver proxy env")
	}
	state, err := proxyapi.ReadState()
	if err != nil || checkProxy(state) != nil {
		return errors.New("proxy is not running; start it first")
	}
	fmt.Printf("export ANTHROPIC_BASE_URL='http://%s'\n", state.Bind)
	fmt.Printf("export OPENAI_BASE_URL='http://%s'\n", state.Bind)
	return nil
}

func checkProxy(state proxyapi.State) error {
	res, err := proxyRequest(state, http.MethodGet, "/health", false)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health status %d", res.StatusCode)
	}
	var health struct {
		Status    string `json:"status"`
		TokenHash string `json:"token_sha256"`
	}
	if err := json.NewDecoder(res.Body).Decode(&health); err != nil {
		return err
	}
	if health.Status != "ok" || subtle.ConstantTimeCompare([]byte(health.TokenHash), []byte(proxyapi.TokenHash(state.Token))) != 1 {
		return errors.New("proxy identity mismatch")
	}
	return nil
}

func proxyRequest(state proxyapi.State, method, path string, authenticate bool) (*http.Response, error) {
	req, err := http.NewRequest(method, "http://"+state.Bind+path, nil)
	if err != nil {
		return nil, err
	}
	if authenticate {
		req.Header.Set(proxyapi.AdminTokenHeader, state.Token)
	}
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	defer client.CloseIdleConnections()
	return client.Do(req)
}

func withoutEnv(env []string, key string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(name, key) {
			out = append(out, entry)
		}
	}
	return out
}

// sensitiveEnvSuffixes name environment variables a proxy child never needs:
// it forwards client-provided authorization headers and reads no credentials
// from its own environment.
var sensitiveEnvSuffixes = []string{"_API_KEY", "_API_TOKEN", "_TOKEN", "_SECRET", "_PASSWORD"}

func withoutSensitiveEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		upper := strings.ToUpper(name)
		sensitive := false
		for _, suffix := range sensitiveEnvSuffixes {
			if strings.HasSuffix(upper, suffix) {
				sensitive = true
				break
			}
		}
		if !sensitive {
			out = append(out, entry)
		}
	}
	return out
}

func setEnv(env []string, key, value string) []string {
	return append(withoutEnv(env, key), key+"="+value)
}
