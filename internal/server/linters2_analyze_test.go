package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/recall"
)

// biome's text reporter hides diagnostics; the MCP shell op must request the
// JSON reporter so every diagnostic reaches the agent.
func TestShellOpUsesBiomeAnalyzer(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	argvFile := filepath.Join(dir, "argv.txt")
	var report strings.Builder
	report.WriteString(`{"summary":{"errors":0,"warnings":70,"infos":0},"diagnostics":[`)
	for i := 0; i < 70; i++ {
		if i > 0 {
			report.WriteByte(',')
		}
		fmt.Fprintf(&report, `{"severity":"warning","message":"This variable is unused.","category":"lint/correctness/noUnusedVariables","location":{"path":"a.js","start":{"line":%d,"column":5}}}`, i+1)
	}
	report.WriteString(`]}`)
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + argvFile + "\n" +
		"cat <<'BIOMEJSON'\n" + report.String() + "\nBIOMEJSON\n" +
		"exit 1\n"
	os.WriteFile(filepath.Join(dir, "biome"), []byte(script), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 200000, Lines: 5000},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "biome", "args": []string{"check", "src"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	if !strings.Contains(got, "70 diagnostic(s)") {
		t.Fatalf("count line missing:\n%s", got)
	}
	for _, needle := range []string{"a.js:1-70", "(×70)", "noUnusedVariables"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("biome summary dropped %q:\n%s", needle, got)
		}
	}
	argv, err := os.ReadFile(argvFile)
	if err != nil {
		t.Fatalf("biome was not run: %v", err)
	}
	line := strings.TrimSpace(string(argv))
	if strings.Index(line, "check") > strings.Index(line, "--reporter") {
		t.Fatalf("--reporter must follow the subcommand: %q", line)
	}
}

// terraform validate is rewritten to -json and keeps every diagnostic.
func TestShellOpUsesTerraformValidateAnalyzer(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	var rep strings.Builder
	rep.WriteString(`{"format_version":"1.0","valid":false,"error_count":3,"warning_count":0,"diagnostics":[`)
	for i := 0; i < 3; i++ {
		if i > 0 {
			rep.WriteByte(',')
		}
		fmt.Fprintf(&rep, `{"severity":"error","summary":"Invalid operand","detail":"Unsuitable value.","range":{"filename":"main.tf","start":{"line":%d,"column":17}}}`, i*4+3)
	}
	rep.WriteString(`]}`)
	script := "#!/bin/sh\ncat <<'TFJSON'\n" + rep.String() + "\nTFJSON\nexit 1\n"
	os.WriteFile(filepath.Join(dir, "terraform"), []byte(script), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 200000, Lines: 5000},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "terraform", "args": []string{"validate"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	for _, needle := range []string{"3 error(s)", "main.tf:3:17", "main.tf:7:17", "main.tf:11:17"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("terraform summary dropped %q:\n%s", needle, got)
		}
	}
}

// hadolint's text is parsed and every finding kept.
func TestShellOpUsesHadolintAnalyzer(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	var b strings.Builder
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&b, "Dockerfile:3 DL3008 \x1b[1m\x1b[93mwarning\x1b[0m: Pin versions in apt get install.\n")
		_ = i
	}
	script := "#!/bin/sh\ncat <<'HL'\n" + b.String() + "HL\nexit 1\n"
	os.WriteFile(filepath.Join(dir, "hadolint"), []byte(script), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 200000, Lines: 5000},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "hadolint", "args": []string{"Dockerfile"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	for _, needle := range []string{"DL3008", "Pin versions in apt get install.", "(×50)"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("hadolint summary dropped %q:\n%s", needle, got)
		}
	}
}
