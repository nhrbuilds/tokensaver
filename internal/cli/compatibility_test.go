package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every agent the CLI can install for must be named in docs/compatibility.md,
// so the compatibility matrix cannot silently fall behind the code.
func TestCompatibilityDocCoversEveryAgent(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "compatibility.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ToLower(string(data))
	agents := []string{"claude", "claude-desktop", "codex", "gemini", "copilot", "cursor", "opencode", "kiro", "vibe", "zcode", "windsurf", "cline", "qwen", "zed", "devin"}
	for agent := range hookAgents {
		agents = append(agents, agent)
	}
	for _, agent := range agents {
		if !strings.Contains(doc, agent) {
			t.Errorf("docs/compatibility.md does not mention %q", agent)
		}
	}
	// The status labels the plan defines must all be explained.
	for _, label := range []string{"verified", "configuration verified", "protocol verified", "generated only", "untested"} {
		if !strings.Contains(doc, label) {
			t.Errorf("docs/compatibility.md does not define %q", label)
		}
	}
}
