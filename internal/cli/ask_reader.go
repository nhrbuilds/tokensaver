package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"tokensaver/internal/guard"
	"tokensaver/internal/proc"
)

type readerResult struct{ text, usage string }

type readerBuffer struct {
	data     bytes.Buffer
	overflow bool
}

func (b *readerBuffer) Write(p []byte) (int, error) {
	if len(p) > (8<<20)-b.data.Len() {
		b.overflow = true
		return 0, errors.New("reader event stream too large")
	}
	return b.data.Write(p)
}

func (q askRequest) runReader(ctx context.Context, d askDraft) (readerResult, error) {
	var empty readerResult
	dir, err := os.MkdirTemp("", "tokensaver-ask-")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.Abs(dir)
	if err != nil {
		return empty, err
	}
	var cmd *exec.Cmd
	if q.client == "opencode" {
		cmd, err = openCodeCommand(ctx, dir, q.model)
		if err != nil {
			return empty, err
		}
	} else if q.client == "kiro" {
		agents := filepath.Join(dir, ".kiro", "agents")
		if err := os.MkdirAll(agents, 0700); err != nil {
			return empty, err
		}
		if err := os.WriteFile(filepath.Join(agents, "tokensaver-reader.json"), kiroReader, 0600); err != nil {
			return empty, err
		}
		cmd = exec.CommandContext(ctx, "kiro-cli", "chat", "--agent-engine", "v3",
			"--agent", "tokensaver-reader", "--model", q.model, "--no-interactive",
			"--output-format", "stream-json", "--require-mcp-startup", "--trust-tools=")
	} else {
		if _, err = exec.LookPath(q.client); err != nil {
			return empty, err
		}
		// Only the embedded helper is shell source. The prompt goes through
		// stdin. Client, mode and effort are fixed choices passed as argv.
		cmd = exec.CommandContext(ctx, "sh", "-c", string(standaloneScript), "standalone.sh", q.client, d.mode, q.effort, "--events")
	}
	cmd.Dir = dir
	env := cmd.Environ()
	for _, key := range []string{"BASH_ENV", "ENV", "CDPATH"} {
		env = withoutEnv(env, key)
	}
	cmd.Env = setEnv(env, "TMPDIR", dir)
	cmd.Stdin = strings.NewReader(d.prompt)
	var events readerBuffer
	cmd.Stdout = &events
	cmd.WaitDelay = 3 * time.Second
	proc.Group(cmd)
	defer proc.Release(cmd)
	if err := cmd.Start(); err != nil {
		return empty, err
	}
	if err := proc.Attach(cmd); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return empty, err
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return empty, ctx.Err()
	}
	if events.overflow {
		return empty, errors.New("reader event stream exceeds 8 MiB")
	}
	if q.client == "opencode" {
		result, parseErr := parseOpenCode(&events.data)
		if parseErr != nil {
			return empty, parseErr
		}
		if err == nil {
			return result, nil
		}
	}
	if err != nil {
		return empty, fmt.Errorf("%s reader failed (%w), check CLI version, login and model availability", q.client, err)
	}
	return parseReader(q.client, q.model, &events.data)
}

type tokenUsage struct {
	Input  *int64 `json:"input_tokens"`
	Output *int64 `json:"output_tokens"`
	Cached int64  `json:"cached_input_tokens"`
	Read   int64  `json:"cache_read_input_tokens"`
	Write  int64  `json:"cache_creation_input_tokens"`
}

func (u tokenUsage) summary(client string) string {
	if u.Input == nil || u.Output == nil {
		return ""
	}
	for _, n := range []int64{*u.Input, *u.Output, u.Cached, u.Read, u.Write} {
		if n < 0 || n > 1<<50 {
			return ""
		}
	}
	input, cached := *u.Input, u.Cached
	if client == "claude" {
		input += u.Read + u.Write
		cached = u.Read
	}
	if cached > input {
		return ""
	}
	return fmt.Sprintf("%s reported %d tokens (%d input including %d cache reads, %d output)", client, input+*u.Output, input, cached, *u.Output)
}

// Consume structured completion events only. Never echo raw client events,
// stderr, thinking, or a partial proposal into the answer stream.
func parseReader(client, model string, stream io.Reader) (readerResult, error) {
	decoder := json.NewDecoder(stream)
	var result readerResult
	var finished, started bool
	// Kiro announces its initial defaults before selecting the requested
	// agent and model. Verify the active settings during output and at end.
	var activeModel, activeAgent, session string
	selected := func() bool { return started && activeAgent == "tokensaver-reader" && activeModel == model }
	invalid := errors.New("incomplete or unexpected reader response")
	for {
		var event struct {
			Type, Subtype string
			IsError       bool `json:"is_error"`
			Result        json.RawMessage
			Usage         tokenUsage
			Item          struct{ Type, Text string }
			Message       struct{ Content []struct{ Type string } }
			Data          struct {
				Engine, Status, StopReason, FinalText, SessionID string
				FinalTextTruncated                               *bool
				Update                                           struct {
					SessionUpdate string
					ConfigOptions []struct {
						ID           string
						CurrentValue json.RawMessage
					}
				}
				MeteringUsage []struct {
					Unit  string
					Value *float64
				}
			}
		}
		var raw json.RawMessage
		err := decoder.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil || !guard.ValidJSON(raw) || json.Unmarshal(raw, &event) != nil || event.Type == "" || event.Type == "error" || event.Type == "turn.failed" || event.IsError {
			return readerResult{}, invalid
		}
		switch client {
		case "codex":
			switch event.Type {
			case "item.completed":
				if finished {
					return readerResult{}, invalid
				}
				switch event.Item.Type {
				case "agent_message":
					result.text = event.Item.Text
				case "reasoning", "todo_list":
				default:
					return readerResult{}, errors.New("unexpected Codex tool or item in a standalone response")
				}
			case "turn.completed":
				if finished {
					return readerResult{}, invalid
				}
				finished = true
				result.usage = event.Usage.summary(client)
			}
		case "claude":
			if event.Type == "assistant" {
				for _, block := range event.Message.Content {
					if strings.HasSuffix(block.Type, "tool_use") {
						return readerResult{}, invalid
					}
				}
			}
			if event.Type == "result" {
				if finished || event.Subtype != "success" || json.Unmarshal(event.Result, &result.text) != nil {
					return readerResult{}, invalid
				}
				finished = true
				result.usage = event.Usage.summary(client)
			}
		case "kiro":
			d := event.Data
			if d.SessionID != "" {
				if session != "" && session != d.SessionID {
					return readerResult{}, invalid
				}
				session = d.SessionID
			}
			switch event.Type {
			case "runStarted":
				if started || d.Engine != "v3" {
					return readerResult{}, invalid
				}
				started = true
			case "sessionUpdate":
				switch d.Update.SessionUpdate {
				case "tool_call":
					return readerResult{}, invalid
				case "agent_message_chunk", "agent_thought_chunk":
					if !selected() {
						return readerResult{}, invalid
					}
				}
				for _, o := range d.Update.ConfigOptions {
					switch o.ID {
					case "mode":
						if json.Unmarshal(o.CurrentValue, &activeAgent) != nil {
							return readerResult{}, invalid
						}
					case "model":
						if json.Unmarshal(o.CurrentValue, &activeModel) != nil {
							return readerResult{}, invalid
						}
					}
				}
			case "metadata":
				if len(d.MeteringUsage) == 1 {
					u := d.MeteringUsage[0]
					if u.Unit == "credit" && u.Value != nil && *u.Value >= 0 {
						result.usage = fmt.Sprintf("kiro reported %.5f credits", *u.Value)
					}
				}
			case "runFinished":
				if !selected() || d.SessionID == "" || finished || d.Status != "success" || d.StopReason != "end_turn" || d.FinalTextTruncated == nil || *d.FinalTextTruncated {
					return readerResult{}, invalid
				}
				finished = true
				result.text = d.FinalText
			}
		}
	}
	if !finished || strings.TrimSpace(result.text) == "" {
		return readerResult{}, invalid
	}
	return result, nil
}
