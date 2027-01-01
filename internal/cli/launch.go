package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"tokensaver/internal/proc"
	proxyapi "tokensaver/internal/proxy"
	"tokensaver/internal/route"
)

type launchSpec struct {
	binary     string
	baseURLEnv string
}

// Only integrations with a known provider base-URL variable are named here.
// Other agents can use --env with an explicit command.
var launchSpecs = map[string]launchSpec{
	"claude": {binary: "claude", baseURLEnv: "ANTHROPIC_BASE_URL"},
	"codex":  {binary: "codex", baseURLEnv: "OPENAI_BASE_URL"},
}

// launchFlags are tokensaver's own launch flags. Parsing stops at the first
// argument that is not one of these, so agent arguments may start with -
// without a -- separator.
var launchFlags = map[string]bool{
	"agent": true, "env": true, "config": true, "bind": true,
	"route-upstream": true, "route-model": true, "routes-config": true,
	"h": true, "help": true,
}

// splitLaunchArgs separates tokensaver's leading launch flags from the agent
// command and its arguments.
func splitLaunchArgs(args []string) (flags, rest []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return args[:i], args[i+1:]
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return args[:i], args[i:]
		}
		name := strings.TrimLeft(arg, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name = name[:eq]
		}
		if !launchFlags[name] {
			return args[:i], args[i:]
		}
		if !strings.Contains(arg, "=") && name != "h" && name != "help" {
			i++ // the flag consumes the next argument as its value
		}
	}
	return args, nil
}

func launchCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver launch", flag.ContinueOnError)
	agent := f.String("agent", "", "verified agent name: claude or codex")
	envName := f.String("env", "", "provider base-URL environment variable for an explicit command")
	configPath := f.String("config", "", "user proxy configuration file")
	bind := f.String("bind", "", "override the configured loopback bind address")
	routeUpstream := f.String("route-upstream", "", "named user route target for this session")
	routeModel := f.String("route-model", "", "model override for this session")
	routesConfig := f.String("routes-config", "", "user route-target configuration file")
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: tokensaver launch --agent NAME [-- AGENT ARGS...] | --env VAR -- COMMAND [ARG...]")
		fmt.Fprintln(f.Output(), "Agent arguments after the launch flags are passed through as-is; -- before them is optional.")
		f.PrintDefaults()
	}
	flags, rest := splitLaunchArgs(args)
	if err := parseFlags(f, flags); err != nil {
		return err
	}
	if *agent != "" && *envName != "" {
		return errors.New("choose --agent or --env, not both")
	}
	var binary, baseURLEnv string
	var agentArgs []string
	switch {
	case *agent != "":
		spec, ok := launchSpecs[*agent]
		if !ok {
			return fmt.Errorf("unknown launch agent %q", *agent)
		}
		binary, baseURLEnv, agentArgs = spec.binary, spec.baseURLEnv, rest
	case *envName != "":
		if len(rest) == 0 {
			return errors.New("--env requires a command after --")
		}
		binary, baseURLEnv, agentArgs = rest[0], *envName, rest[1:]
	default:
		return errors.New("choose --agent or --env")
	}
	if baseURLEnv == "" || strings.ContainsAny(baseURLEnv, "= \t\r\n") {
		return errors.New("invalid base-URL environment variable")
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		return fmt.Errorf("agent command %q not found: %w", binary, err)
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
	var state proxyapi.State
	if *routeUpstream != "" || *routeModel != "" {
		if *bind != "" {
			return errors.New("--bind cannot be combined with per-session routing")
		}
		if *routesConfig != "" && *routeUpstream == "" {
			return errors.New("--routes-config requires --route-upstream")
		}
		provider := providerForEnv(baseURLEnv)
		if provider == "" {
			return errors.New("per-session routing requires a recognized provider base-URL variable")
		}
		routes := route.Config{}
		if *routeUpstream != "" {
			routes, err = route.LoadConfig(*routesConfig)
			if err != nil {
				return err
			}
		}
		sp, err := startRoutedSession(cfg, routes, provider, *routeUpstream, *routeModel)
		if err != nil {
			return fmt.Errorf("start routed session: %w", err)
		}
		defer sp.Stop()
		state = sp.state
	} else {
		pathConfig, err := absoluteProxyConfigPath(*configPath)
		if err != nil {
			return err
		}
		state, _, err = ensureProxyDaemon(cfg, pathConfig)
		if err != nil {
			return fmt.Errorf("start proxy: %w", err)
		}
	}

	cmd := exec.CommandContext(context.Background(), path, agentArgs...)
	cmd.Env = withoutEnv(os.Environ(), proxyTokenEnv)
	cmd.Env = withoutEnv(cmd.Env, sessionConfigEnv)
	cmd.Env = withoutEnv(cmd.Env, sessionStatePathEnv)
	cmd.Env = withoutEnv(cmd.Env, sessionTokenFileEnv)
	cmd.Env = setEnv(cmd.Env, baseURLEnv, "http://"+state.Bind)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// A terminal agent must stay in the foreground process group so
	// that its first interactive read does not suspend it with SIGTTIN.
	foreground := runtime.GOOS != "windows" && stdinIsTerminal()
	if !foreground {
		proc.Group(cmd)
	}
	defer proc.Release(cmd)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := proc.Attach(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "tokensaver launch: process tree tracking unavailable:", err)
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case sig := <-signals:
				if !foreground {
					_ = proc.Signal(cmd, sig)
				} else if sig != os.Interrupt {
					// Ctrl-C already reaches the entire foreground group.
					_ = cmd.Process.Signal(sig)
				}
			case <-done:
				return
			}
		}
	}()
	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return &ExitError{Code: proc.ExitCode(err)}
		}
		return err
	}
	return nil
}
