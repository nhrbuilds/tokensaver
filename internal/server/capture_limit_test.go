package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each script is run through the three shell paths: a user filter matches
// bash, eslint has an analyzer and noisy has neither.
func shellPaths(script string) map[string]func(*testing.T) (string, bool) {
	call := func(t *testing.T, c Config, command string, args ...string) (string, bool) {
		return callShellTool(t, c, map[string]any{"command": command, "args": args, "timeout": 8})
	}
	return map[string]func(*testing.T) (string, bool){
		"filtered": func(t *testing.T) (string, bool) {
			c, dir := filterShellConfig(t)
			if err := os.WriteFile(filepath.Join(dir, "s.sh"), []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			return call(t, c, "bash", "s.sh")
		},
		"analyzed": func(t *testing.T) (string, bool) { return call(t, shimConfig(t, "eslint", script), "eslint", "a.js") },
		"generic":  func(t *testing.T) (string, bool) { return call(t, shimConfig(t, "noisy", script), "noisy") },
	}
}

func TestShellOpOverCaptureLimitReturnsHead(t *testing.T) {
	for exit, status := range map[string]string{"0": "exit 0", "3": "exit 3"} {
		script := "echo FIRST-LINE\nyes 'filler record' | head -c 11000000\necho\necho LAST-LINE\nexit " + exit + "\n"
		for path, run := range shellPaths(script) {
			t.Run(path+"/"+status, func(t *testing.T) {
				got, isErr := run(t)
				if isErr != (exit != "0") {
					t.Errorf("isError=%t for exit %s", isErr, exit)
				}
				for _, want := range []string{"output truncated", "of 11000022 bytes", status, "FIRST-LINE\nfiller record", "not kept", "\nLAST-LINE"} {
					if !strings.Contains(got, want) {
						t.Errorf("missing %q in %d bytes: %.300q", want, len(got), got)
					}
				}
				if len(got) > 200000 {
					t.Errorf("head not condensed: %d bytes", len(got))
				}
			})
		}
	}
}

func TestShellOpTimeoutKeepsOutput(t *testing.T) {
	for path, run := range shellPaths("echo PARTIAL-OUTPUT\nexec sleep 10\n") {
		t.Run(path, func(t *testing.T) {
			got, isErr := run(t)
			if !isErr || !strings.Contains(got, "PARTIAL-OUTPUT") || !strings.Contains(got, "deadline exceeded") {
				t.Fatalf("isError=%t: %q", isErr, got)
			}
		})
	}
}

// A reduced view of a run that timed out says that it did.
func TestShellOpAnalyzedTimeoutIsDisclosed(t *testing.T) {
	c := shimConfig(t, "eslint", "printf '\\n/w/a.js\\n  1:5  error  unused  no-unused-vars\\n\\n✖ 1 problem (1 error, 0 warnings)\\n'\nexec sleep 10\n")
	got, isErr := callShellTool(t, c, map[string]any{"command": "eslint", "args": []string{"a.js"}, "timeout": 2})
	if !isErr || !strings.Contains(got, "no-unused-vars") || !strings.Contains(got, "deadline exceeded") {
		t.Fatalf("isError=%t: %q", isErr, got)
	}
}

// Output too large to send whole, but within the capture budget, is not a
// failure of the command: it gets a head and a recall entry.
func TestShellOpOverBudgetReturnsHeadAndRecall(t *testing.T) {
	for _, size := range []string{"500000", "9000000"} {
		for exit, status := range map[string]string{"0": "exit 0", "3": "exit status 3"} {
			script := "echo FIRST-LINE\nyes 'filler record' | head -c " + size + "\nexit " + exit + "\n"
			for path, run := range shellPaths(script) {
				t.Run(path+"/"+size+"/"+exit, func(t *testing.T) {
					got, isErr := run(t)
					if isErr != (exit != "0") {
						t.Errorf("isError=%t for exit %s", isErr, exit)
					}
					wants := []string{"FIRST-LINE\nfiller record", "tokensaver recall "}
					// A successful filtered run shows the filter's own view.
					if path != "filtered" || exit != "0" {
						wants = append(wants, status)
					}
					for _, want := range wants {
						if !strings.Contains(got, want) {
							t.Errorf("missing %q in %d bytes: %.300q", want, len(got), got)
						}
					}
					if len(got) > 201000 {
						t.Errorf("head not condensed: %d bytes", len(got))
					}
				})
			}
		}
	}
}

// Output of a background process that is still producing is read, and reading
// that stops early is said.
func TestShellOpBackgroundOutput(t *testing.T) {
	const notice = "later output was not captured"
	working := "echo started\n(for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do echo step; sleep 0.1; done; echo LATE-ERROR) &\n"
	for _, exit := range []string{"0", "3"} {
		for path, run := range shellPaths(working + "exit " + exit + "\n") {
			t.Run("working/"+path+"/"+exit, func(t *testing.T) {
				got, isErr := run(t)
				want := "LATE-ERROR"
				// A successful command may still report a late diagnostic.
				if isErr != (exit != "0") || !strings.Contains(got, want) || strings.Contains(got, notice) {
					t.Fatalf("isError=%t: %q", isErr, got)
				}
			})
		}
		for path, run := range shellPaths("echo started\nsleep 3 &\nexit " + exit + "\n") {
			t.Run("silent/"+path+"/"+exit, func(t *testing.T) {
				got, isErr := run(t)
				if isErr != (exit != "0") || !strings.Contains(got, "started") || !strings.Contains(got, notice) {
					t.Fatalf("isError=%t: %q", isErr, got)
				}
			})
		}
	}
}

func TestShellOpAnalyzerFallbackHasOneHint(t *testing.T) {
	c := shimConfig(t, "make", "i=0; while [ $i -lt 200 ]; do echo \"make[1]: Entering directory /tmp/$i\"; echo \"built target $i\"; i=$((i+1)); done\n")
	got, isErr := callShellTool(t, c, map[string]any{"command": "make"})
	if n := strings.Count(got, "tokensaver recall "); isErr || n != 1 {
		t.Fatalf("isError=%t, %d hints: %s", isErr, n, got)
	}
}
