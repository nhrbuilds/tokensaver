// Package companion adapts the TokenSaver CLI for the Desktop application.
package companion

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	commandTimeout = 30 * time.Second
	maxOutput      = 256 << 10
)

var secretValue = regexp.MustCompile(`(?i)(token|secret|api[_-]?key|password|authorization)(["']?\s*[:=]\s*["']?)[^\s,"'}]+`)
var bearerValue = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]+`)
var urlPassword = regexp.MustCompile(`(?i)(://[^:/\s]+:)[^@/\s]+(@)`)

type result struct {
	stdout string
	stderr string
}

type runnerFunc func(ctx context.Context, path string, args ...string) (result, error)

var commandRunner runnerFunc = runCommand
var binaryPath = Path

// Re-enter this executable in command mode. No PATH lookup or shell.
func Path() (string, error) { return os.Executable() }

// Version returns the version string printed by this executable.
func Version() (string, error) {
	r, err := invoke("version")
	if err != nil {
		return "", err
	}
	return r.stdout, nil
}

// Doctor runs the read-only CLI doctor checks against root.
func Doctor(root string, tray bool) (string, error) {
	return DoctorContext(context.Background(), root, tray)
}

// DoctorContext is Doctor with cancellation. Cancelling ctx stops the CLI
// process before DoctorContext returns.
func DoctorContext(ctx context.Context, root string, tray bool) (string, error) {
	root, err := validRoot(root)
	if err != nil {
		return "", err
	}
	args := []string{"doctor", "--root", root, "--inspect", "--no-cache"}
	if tray {
		args = append(args, "--tray")
	}
	r, err := invokeContext(ctx, args...)
	// Keep the checks that ran so a failure is shown in context.
	return r.stdout, err
}

// Profile prints a stdio profile for an allowed agent.
func Profile(root, agent string, batchOnly bool) (string, error) {
	root, err := validRoot(root)
	if err != nil {
		return "", err
	}
	args := []string{"--stdio", "--root", root}
	if batchOnly {
		args = append(args, "--batch-only")
	}
	return clientProfile(agent, args...)
}

// AutoProfile generates a reusable stdio bridge without registering a project.
func AutoProfile(agent string) (string, error) {
	return clientProfile(agent, "--auto")
}

// The same CLI formatter backs desktop previews and terminal exports.
// Reject special exports such as "all" before starting the subprocess.
func clientProfile(agent string, flags ...string) (string, error) {
	switch agent {
	case "claude", "claude-desktop", "zcode", "codex", "opencode", "kiro",
		"vibe", "cursor", "gemini", "copilot", "cline", "cline-vscode", "windsurf",
		"antigravity", "vscode", "jetbrains", "devin", "zed", "qwen-code", "minimax-code":
		return output(invoke(append([]string{"config", agent}, flags...)...))
	default:
		return "", errors.New("unsupported agent")
	}
}

// StartTray starts the detached tray process and returns its guide text.
func StartTray() (string, error) {
	r, err := invoke("tray")
	if err != nil {
		return "", err
	}
	return r.stderr, nil
}

// Brief creates a local, evidence-backed prompt for task without model calls.
func Brief(root, task string) (string, error) {
	root, err := validRoot(root)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(task) == "" {
		return "", errors.New("task must not be empty")
	}
	return output(invoke("brief", "--root", root, "--auto", "--task", task))
}

// Read reads a relative path inside root, optionally filtering to match and context.
func Read(root, relativePath, match string) (string, error) {
	root, err := validRoot(root)
	if err != nil {
		return "", err
	}
	if !validRelativePath(relativePath) {
		return "", errors.New("path must be relative and stay inside the project root")
	}
	args := []string{"read", "--root", root, "--quiet"}
	if match != "" {
		args = append(args, "--match", match)
	}
	args = append(args, "--", relativePath)
	return output(invoke(args...))
}

// Analytics returns the JSON tool breakdown for an optional project and period.
func Analytics(root, period string) (string, error) {
	return Breakdown(root, period, "tool")
}

// Breakdown limits desktop usage reports to the supported grouping choices.
func Breakdown(root, period, by string) (string, error) {
	if by != "tool" && by != "agent" && by != "source" {
		return "", errors.New("unsupported analytics grouping")
	}
	args := []string{"analytics", "--json", "--by", by}
	if root != "" {
		root, err := validRoot(root)
		if err != nil {
			return "", err
		}
		args = append(args, "--root", root)
	}
	if period != "" {
		if !validPeriod(period) {
			return "", errors.New("unsupported analytics period")
		}
		args = append(args, "--period", period)
	}
	return output(invoke(args...))
}

func invoke(args ...string) (result, error) {
	return invokeContext(context.Background(), args...)
}

func invokeContext(ctx context.Context, args ...string) (result, error) {
	path, err := binaryPath()
	if err != nil {
		return result{}, err
	}
	r, err := commandRunner(ctx, path, args...)
	if err != nil {
		return result{stdout: r.stdout}, errors.New(scrubError(err.Error()))
	}
	return r, nil
}

func runCommand(parent context.Context, path string, args ...string) (result, error) {
	ctx, cancel := context.WithTimeout(parent, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = 2 * time.Second
	hideConsole(cmd)
	var stdout, stderr cappedBuffer
	stdout.limit, stderr.limit = maxOutput, maxOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if parent.Err() != nil {
		return result{}, fmt.Errorf("tokensaver command stopped: %w", parent.Err())
	}
	if ctx.Err() == context.DeadlineExceeded {
		return result{}, errors.New("tokensaver command timed out")
	}
	r := result{stdout: stdout.String(), stderr: stderr.String()}
	if stdout.overflow || stderr.overflow {
		return result{}, errors.New("tokensaver command output exceeded the limit")
	}
	if err != nil {
		message := strings.TrimSpace(r.stderr)
		// A failed single-file read writes the actionable diagnostic to stdout.
		if len(args) > 0 && args[0] == "read" && message == "read failed" && r.stdout != "" {
			message = r.stdout
		}
		if message == "" {
			message = err.Error()
		}
		kept := result{}
		if len(args) > 0 && args[0] == "doctor" && utf8.ValidString(r.stdout) {
			kept.stdout = r.stdout
		}
		return kept, fmt.Errorf("tokensaver command failed: %s", message)
	}
	if !utf8.ValidString(r.stdout) {
		return result{}, errors.New("the CLI returned non-UTF-8 data that Desktop cannot display faithfully")
	}
	return r, nil
}

type cappedBuffer struct {
	data     []byte
	limit    int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - len(b.data)
	if remaining > 0 {
		if remaining > len(p) {
			remaining = len(p)
		}
		b.data = append(b.data, p[:remaining]...)
	}
	if n > remaining {
		b.overflow = true
	}
	return n, nil
}

func (b *cappedBuffer) String() string { return string(b.data) }

func output(r result, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return r.stdout, nil
}

func validRoot(root string) (string, error) {
	if root == "" || !filepath.IsAbs(root) {
		return "", errors.New("project root must be an absolute path")
	}
	clean := filepath.Clean(root)
	info, err := os.Stat(clean)
	if err != nil || !info.IsDir() {
		return "", errors.New("project root must be an existing directory")
	}
	return clean, nil
}

func validRelativePath(path string) bool {
	return filepath.IsLocal(path) && filepath.Clean(path) != "."
}

func validPeriod(period string) bool {
	switch period {
	case "day", "week", "month", "all":
		return true
	default:
		return false
	}
}

func scrubError(s string) string {
	s = bearerValue.ReplaceAllString(s, "Bearer [redacted]")
	s = secretValue.ReplaceAllString(s, "$1$2[redacted]")
	s = urlPassword.ReplaceAllString(s, "$1[redacted]$2")
	if len(s) > 4096 {
		s = s[:4096] + "…"
	}
	return s
}

var _ io.Writer = (*cappedBuffer)(nil)
