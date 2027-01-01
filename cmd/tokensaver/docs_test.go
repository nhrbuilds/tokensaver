package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readRepoFile(t *testing.T, root, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Keep the quick start and reference links consistent with the repository.
func TestReadmeDocumentationChecklist(t *testing.T) {
	root := repoRoot()
	readme := readRepoFile(t, root, "README.md")
	topics := map[string][]string{
		"project description":         {"coding agents", "command output"},
		"supported operating systems": {"## Supported platforms", "Linux", "Windows", "macOS"},
		"desktop installation":        {"## Desktop", "AppImage", "tokensaver-desktop_", "Windows x64"},
		"CLI installation":            {"## Install the CLI", "scripts/install.sh", ".sha256"},
		"quick start":                 {"## Try it in a minute", "go build -o ./build/ ./cmd/tokensaver", "doctor --no-cache"},
		"supported agents":            {"## Connect an agent", "Claude Code", "Codex", "OpenCode", "Kiro", "Gemini", "Copilot", "Vibe"},
		"agent-specific setup":        {"docs/compatibility.md", "claude mcp add", "config codex"},
		"HTTP and stdio":              {"stdio", "HTTP", "tokensaver start", "authorization header"},
		"tray setup":                  {"tokensaver tray", "tokensaver config codex --auto", "port 8765"},
		"recommended workflows":       {"## Recommended workflows", "read --match", "recall ID", "patch replace --match", "brief --auto"},
		"analytics explanation":       {"## Check your savings", "tokensaver analytics", "docs/analytics.md"},
		"benchmark methodology":       {"**Methodology.**", "benchmarks/METHOD.md", "o200k_base", "cl100k_base"},
		"verified savings":            {"61.72%", "53.85%", "82.0%", "19.88%", "31.85%", "97.95%", "48.9%"},
		"known limitations":           {"## Known limitations", "RELEASE_TARGETS.md", "docs/verification.md"},
		"privacy explanation":         {"## Privacy", "~/.tokensaver", "TOKENSAVER_ANALYTICS=off", "SECURITY.md#data-stored-on-disk"},
		"troubleshooting":             {"## Troubleshooting", "doctor --no-cache --inspect", "--port 8766"},
		"contribution guidelines":     {"## Contributing", "CONTRIBUTING.md", "AGENTS.md"},
		"originality statement":       {"## Inspiration and credits", "inspired the idea", "CONTRIBUTING.md#original-work"},
		"third-party notices":         {"THIRD_PARTY_NOTICES.md", "third-party notices", "licenses"},
	}
	for name, needles := range topics {
		for _, want := range needles {
			if !strings.Contains(readme, want) {
				t.Errorf("README topic %q missing %q", name, want)
			}
		}
	}
	for _, linked := range []string{
		"scripts/install.sh",
		"cmd/tokensaver/main.go",
		"Makefile",
		"docs/compatibility.md",
		"docs/verification.md",
		"docs/analytics.md",
		"docs/agent" + "s.md",
		"benchmarks/METHOD.md",
		"benchmarks/RESULTS.md",
		"benchmarks/SUITE.md",
		"benchmarks/WORKFLOW_COVERAGE.md",
		"benchmarks/RELEASE_TARGETS.md",
		"benchmarks/savings.py",
		"SECURITY.md",
		"CONTRIBUTING.md",
		"AGENTS.md",
		"THIRD_PARTY_NOTICES.md",
	} {
		if _, err := os.Stat(filepath.Join(root, linked)); err != nil {
			t.Errorf("README links missing file %s: %v", linked, err)
		}
	}
}

func TestReadmeDesktopScreenshots(t *testing.T) {
	root := repoRoot()
	readme := readRepoFile(t, root, "README.md")
	for _, path := range []string{"assets/desktop-light.png", "assets/desktop-dark.png"} {
		if !strings.Contains(readme, path) {
			t.Errorf("README does not embed %s", path)
		}
		f, err := os.Open(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		_, err = png.Decode(f)
		f.Close()
		if err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestPublicClaimsStayMeasured(t *testing.T) {
	root := repoRoot()
	readme := readRepoFile(t, root, "README.md")
	changelog := readRepoFile(t, root, "CHANGELOG.md")
	lower := strings.ToLower(readme + "\n" + changelog + "\n" + readRepoFile(t, root, "docs/verification.md"))
	for _, forbidden := range []string{
		"save 90% of tokens on everything",
		"objective remains active",
		"universal compatibility",
		"guaranteed zero accuracy loss",
		"works automatically with every ai agent",
		"reduce your ai bill by 90%",
		"guaranteed",
		"zero accuracy loss",
	} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("public docs contain forbidden claim %q", forbidden)
		}
	}
	if strings.Contains(changelog, "46.0%") {
		t.Error("CHANGELOG keeps the stale -46.0% ESLint claim")
	}
	if !strings.Contains(changelog, "90.4%") {
		t.Error("CHANGELOG is missing the current ESLint measurement")
	}
	// The measured values quoted in the README must match the generated reports.
	coverage := readRepoFile(t, root, "benchmarks/WORKFLOW_COVERAGE.md")
	for _, want := range []string{"61.72%", "53.85%", "55.88%", "59.5%", "82.0%", "8.33%"} {
		if !strings.Contains(coverage, want) {
			t.Errorf("WORKFLOW_COVERAGE.md no longer reports %s", want)
		}
		if !strings.Contains(readme, want) && want != "8.33%" {
			t.Errorf("README no longer quotes the current measured value %s", want)
		}
	}
	for _, want := range []string{"61.72%", "59.5%", "55.88%", "18 of 24", "24-task synthetic benchmark", "prepared prompts", "not a guarantee", "zero or negative", "What it can’t do"} {
		if !strings.Contains(readme, want) {
			t.Errorf("check public benchmark claims and scope for %q", want)
		}
	}
	suite := readRepoFile(t, root, "benchmarks/SUITE.md")
	for _, want := range []string{"19.52%", "30.07%"} {
		if !strings.Contains(suite, want) || !strings.Contains(readme, want) {
			t.Errorf("check holdout replay result %s", want)
		}
	}
	verbose := readRepoFile(t, root, "benchmarks/VERBOSE.md")
	for _, row := range []string{"| validation | o200k_base | 32 | 317627 | 6525 | 97.95% |", "| validation | cl100k_base | 32 | 316843 | 6121 | 98.07% |"} {
		if !strings.Contains(verbose, row) {
			t.Errorf("recheck README's verbose-output claims against %q", row)
		}
	}
	targets := readRepoFile(t, root, "benchmarks/RELEASE_TARGETS.md")
	if !strings.Contains(targets, "targets are met") || !strings.Contains(targets, "are unverified") {
		t.Error("RELEASE_TARGETS.md lost its status summary")
	}
	if strings.Contains(readme, "5 of 14") || strings.Contains(readme, "5 are met") {
		t.Error("README hardcodes the number of passing release targets")
	}
	if !strings.Contains(readme, "subq/subq-savant-1.5") || strings.Contains(readme, "older client and free model") {
		t.Error("README model/cost description is inaccurate")
	}
}

func TestReadmeBenchmarkScope(t *testing.T) {
	root := repoRoot()
	readme := readRepoFile(t, root, "README.md")
	for _, scope := range []string{"Neither used MCP", "22 sessions used fewer tokens and two used more", "91 stayed the same length", "simulated activity"} {
		if !strings.Contains(readme, scope) {
			t.Errorf("missing benchmark context: %s", scope)
		}
	}
	for _, row := range []string{"| Paired tasks | 24 |", "| Successful optimizations | 18 |", "| Correctness-preserving savings | 55.88% |"} {
		if !strings.Contains(readRepoFile(t, root, "benchmarks/WORKFLOW_COVERAGE.md"), row) {
			t.Errorf("recheck public results against %s", row)
		}
	}
}
