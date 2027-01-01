package cli

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"tokensaver/internal/guard"
)

//go:embed opencode-reader.json
var openCodeReader []byte

const (
	openCodeDeepSeek = "opencode/deepseek-v4.1-flash-free"
	openCodeMiMo     = "opencode/mimo-v2.6-flash-free"
)

func openCodeModel(model string) bool {
	return model == openCodeDeepSeek || model == openCodeMiMo
}

// Keep global client settings, provider keys and routing overrides out of the
// temporary profile. The prompt travels over stdin, never in argv or config.
func openCodeCommand(ctx context.Context, dir, model string) (*exec.Cmd, error) {
	if !openCodeModel(model) {
		return nil, errors.New("unsupported OpenCode reader model")
	}
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), openCodeReader, 0600); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "opencode", "run", "--standalone", "--archived", "--format", "json", "--title", "TokenSaver question", "--agent", "tokensaver-reader", "-m", model)
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8", "OPENCODE_DISABLE_AUTOUPDATE=1",
		"HOME=" + dir, "USERPROFILE=" + dir, "TMP=" + dir, "TEMP=" + dir,
		"XDG_CONFIG_HOME=" + filepath.Join(dir, "config"), "XDG_DATA_HOME=" + filepath.Join(dir, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(dir, "cache"), "XDG_STATE_HOME=" + filepath.Join(dir, "state"),
		"LOCALAPPDATA=" + filepath.Join(dir, "local"), "APPDATA=" + filepath.Join(dir, "app"),
	}
	return cmd, nil
}

type openCodeUsage struct {
	Input, Output, Reasoning *int64
	Cache                    struct{ Read, Write *int64 }
}

func (u openCodeUsage) summary() (string, error) {
	for _, v := range []*int64{u.Input, u.Output, u.Reasoning, u.Cache.Read, u.Cache.Write} {
		if v == nil || *v < 0 || *v > 1<<50 {
			return "", errors.New("invalid OpenCode token counts")
		}
	}
	in := *u.Input + *u.Cache.Read + *u.Cache.Write
	return fmt.Sprintf("opencode reported %d tokens (%d input including %d cache reads, %d output, %d reasoning)", in+*u.Output+*u.Reasoning, in, *u.Cache.Read, *u.Output, *u.Reasoning), nil
}

// OpenCode emits completed parts, not streaming text deltas. Accept only a
// single tool-free step, and never publish text before the final stop.
func parseOpenCode(stream io.Reader) (readerResult, error) {
	var result readerResult
	var session, message string
	var stopped bool
	invalid := errors.New("incomplete or unexpected OpenCode reader response")
	decoder := json.NewDecoder(stream)
	for {
		var event struct {
			Type, SessionID string
			Part            struct {
				SessionID, MessageID, Type, Text, Reason string
				Tokens                                   openCodeUsage
				Cost                                     *float64
			}
		}
		var raw json.RawMessage
		err := decoder.Decode(&raw)
		if err == io.EOF {
			break
		}
		if err != nil || stopped || !guard.ValidJSON(raw) || json.Unmarshal(raw, &event) != nil {
			return readerResult{}, invalid
		}
		if event.Type == "error" && bytes.Contains(raw, []byte("provider.free-limit")) {
			return readerResult{}, errors.New("OpenCode free model limit reached, no fallback requested")
		}
		p := event.Part
		if event.SessionID == "" || p.SessionID != event.SessionID || p.MessageID == "" {
			return readerResult{}, invalid
		}
		if session == "" {
			if event.Type != "step_start" || p.Type != "step-start" {
				return readerResult{}, invalid
			}
			session, message = event.SessionID, p.MessageID
			continue
		}
		if event.SessionID != session || p.MessageID != message {
			return readerResult{}, invalid
		}
		switch {
		case event.Type == "reasoning" && p.Type == "reasoning":
		case event.Type == "text" && p.Type == "text":
			if result.text != "" || strings.TrimSpace(p.Text) == "" {
				return readerResult{}, invalid
			}
			result.text = p.Text
		case event.Type == "step_finish" && p.Type == "step-finish":
			if p.Reason != "stop" || result.text == "" || p.Cost == nil || *p.Cost != 0 {
				return readerResult{}, invalid
			}
			result.usage, err = p.Tokens.summary()
			if err != nil {
				return readerResult{}, err
			}
			stopped = true
		default:
			return readerResult{}, invalid
		}
	}
	if !stopped {
		return readerResult{}, invalid
	}
	return result, nil
}
