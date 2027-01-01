package server

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/condense"
	"tokensaver/internal/recall"
)

func TestCorrectnessOmissionDisclosures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell disclosure tests use POSIX sh")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"many.txt": strings.Repeat("row\n", 300),
		"app.log":  "skip\nkeep one\nskip\nkeep two\n",
	})
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	limits := condense.Limits{Chars: 800, Lines: 20}
	c := Config{
		Root:         root,
		InspectTools: true,
		Shell:        true,
		Timeout:      20 * time.Second,
		Recall:       recall.Store{Dir: filepath.Join(home, "recall")},
		Limits:       limits,
	}
	cl := correctnessSession(t, c)

	t.Run("over budget read offers the whole file in pages", func(t *testing.T) {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "many.txt"})
		if err != nil || !failed {
			t.Fatalf("%q %v %v", text, failed, err)
		}
		for _, want := range []string{"over budget: the complete result has 300 lines", `"end_line":300`, `"since":"page"`} {
			if !strings.Contains(text, want) {
				t.Errorf("over-budget refusal missing %q: %q", want, text)
			}
		}
	})
	t.Run("exclude header states excluded lines", func(t *testing.T) {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "except", "path": "app.log", "match": "^skip"})
		if err != nil || failed {
			t.Fatalf("%q %v %v", text, failed, err)
		}
		if !strings.Contains(text, "excluded 2/4 lines") {
			t.Errorf("exclude header does not state the omitted count: %q", text)
		}
	})
	t.Run("failed command names its exit status", func(t *testing.T) {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{
			"op": "shell", "command": "sh", "args": []string{"-c", "echo before; exit 7"},
		})
		if err != nil || !failed {
			t.Fatalf("%q %v %v", text, failed, err)
		}
		if !strings.Contains(text, "exit status 7") || !strings.Contains(text, "before") {
			t.Errorf("failed command did not disclose its status: %q", text)
		}
	})
	t.Run("over budget shell carries omission status and recall hint", func(t *testing.T) {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{
			"op": "shell", "command": "sh", "args": []string{"-c", "seq 1 60"},
		})
		if err != nil || failed {
			t.Fatalf("%q %v %v", text, failed, err)
		}
		for _, want := range []string{"output exceeds the output budget, showing the start", "tokensaver recall ", "more lines"} {
			if !strings.Contains(text, want) {
				t.Errorf("over-budget shell missing %q: %q", want, text)
			}
		}
		if len(text) >= len("1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n14\n15\n16\n17\n18\n19\n20\n21\n22\n23\n24\n25\n26\n27\n28\n29\n30\n31\n32\n33\n34\n35\n36\n37\n38\n39\n40\n41\n42\n43\n44\n45\n46\n47\n48\n49\n50\n51\n52\n53\n54\n55\n56\n57\n58\n59\n60\n") {
			t.Errorf("condensed shell output is not smaller than raw: %d bytes", len(text))
		}
	})
	t.Run("failed over budget command keeps exit status and recall", func(t *testing.T) {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{
			"op": "shell", "command": "sh", "args": []string{"-c", "seq 1 60; exit 3"},
		})
		if err != nil || !failed {
			t.Fatalf("%q %v %v", text, failed, err)
		}
		if !strings.Contains(text, "exit status 3") || !strings.Contains(text, "tokensaver recall ") {
			t.Fatalf("failed cut command missing disclosure: %q", text)
		}
		id := text[strings.LastIndex(text, "tokensaver recall ")+len("tokensaver recall "):]
		id = strings.TrimSpace(id)
		entry, raw, err := c.Recall.Load(id)
		if err != nil || entry.Exit != 3 || !strings.Contains(string(raw), "60\n") {
			t.Fatalf("recall entry incomplete: entry=%+v err=%v", entry, err)
		}
	})
	t.Run("capture limit names the omitted middle", func(t *testing.T) {
		text, failed, err := correctnessCall(t.Context(), cl, map[string]any{
			"op": "shell", "command": "sh", "args": []string{"-c", "yes x | head -c 11000000"},
		})
		if err != nil || failed {
			t.Fatalf("%q %v %v", text, failed, err)
		}
		for _, want := range []string{"output truncated", "10 MiB capture limit", "the middle was not kept", "… omitted …"} {
			if !strings.Contains(text, want) {
				t.Errorf("capture limit message missing %q: %.300q", want, text)
			}
		}
		if len(text) > 4096 {
			t.Errorf("capture limit result is unbounded: %d bytes", len(text))
		}
	})
}

func TestCorrectnessCompleteResponsesCarryNoDisclosure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell completeness uses POSIX sh")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"full.txt":  "alpha\nbeta\n",
		"match.txt": "one\nneedle here\nthree\n",
		"none.txt":  "other\n",
	})
	c := Config{Root: root, InspectTools: true, Shell: true, Timeout: 10 * time.Second, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)
	cases := []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"op": "read", "path": "full.txt"}, "alpha\nbeta\n"},
		{map[string]any{"op": "read", "path": "match.txt", "match": "needle"}, "2: needle here"},
		{map[string]any{"op": "read", "path": "none.txt", "match": "needle"}, "No matching lines"},
		{map[string]any{"op": "select", "path": "match.txt", "match": "needle"}, "\"match.txt\"\nL2-2\nneedle here\n"},
		{map[string]any{"op": "shell", "command": "sh", "args": []string{"-c", "echo hi"}}, "hi\n"},
	}
	forbidden := []string{"over budget", "omitted", "excerpts:", "tokensaver recall", "more lines", "exit status", "tokensaver: exit", "excluded", "lines shown", "was not kept", "truncated"}
	for _, tc := range cases {
		text, failed, err := correctnessCall(t.Context(), cl, tc.args)
		if err != nil || failed || text != tc.want {
			t.Fatalf("%v: got %q want %q (failed=%v err=%v)", tc.args["op"], text, tc.want, failed, err)
		}
		low := strings.ToLower(text)
		for _, marker := range forbidden {
			if strings.Contains(low, marker) {
				t.Errorf("complete response %v carries disclosure %q: %q", tc.args["op"], marker, text)
			}
		}
	}
}

func TestCorrectnessHeuristicOutputIsDisclosed(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"app.log": strings.Repeat("INFO ok\n", 50) + "ERROR boom\n",
		"big.txt": strings.Repeat("plain source line\n", 100),
	})
	limits := condense.Limits{Chars: 2000, Lines: 20}
	diagnostic := Config{Root: root, InspectTools: true, Diagnostics: true, Limits: limits}
	cl := correctnessSession(t, diagnostic)
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "app.log"})
	if err != nil || failed {
		t.Fatalf("diagnostic read: %q %v %v", text, failed, err)
	}
	if !strings.Contains(text, "diagnostic excerpts:") || !strings.Contains(text, "of 51 lines") || !strings.Contains(text, "ERROR boom") {
		t.Errorf("heuristic diagnostics response does not disclose its sample: %q", text)
	}
	if strings.Contains(text, "INFO ok") && strings.Count(text, "INFO ok") > 5 {
		t.Errorf("heuristic diagnostics response looks exhaustive: %q", text)
	}

	adaptive := Config{Root: root, InspectTools: true, Adaptive: true, Limits: condense.Limits{Chars: 200, Lines: 10}}
	clAdaptive := correctnessSession(t, adaptive)
	text, failed, err = correctnessCall(t.Context(), clAdaptive, map[string]any{"op": "read", "path": "big.txt"})
	if err != nil || !failed {
		t.Fatalf("adaptive oversized read should be refused: %q %v %v", text, failed, err)
	}
	if !strings.Contains(text, "source exceeds budget") && !strings.Contains(text, "narrow") {
		t.Errorf("adaptive refusal does not explain the limit: %q", text)
	}

	compact := Config{Root: root, InspectTools: true, Compact: true, Limits: condense.Limits{Chars: 200, Lines: 10}}
	clCompact := correctnessSession(t, compact)
	text, failed, err = correctnessCall(t.Context(), clCompact, map[string]any{"op": "read", "path": "big.txt"})
	if err != nil {
		t.Fatalf("compact read protocol error: %v", err)
	}
	if failed {
		t.Fatalf("compact read unexpectedly refused: %q", text)
	}
	if !strings.Contains(text, "omitted") {
		t.Errorf("compact output does not mark its omission: %q", text)
	}
	if len(text) > 2*limits.Chars {
		t.Errorf("compact output is not bounded: %d bytes", len(text))
	}
}
