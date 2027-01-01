package inspect

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/condense"
)

func TestRelated(t *testing.T) {
	root := t.TempDir()
	for name, code := range map[string]string{
		"app.go":     "package app\nfunc startJob(){\n cleanInput (1)\n finish()\n}\n",
		"lib.go":     "package app\nfunc cleanInput(i int){\n finish()\n startJob()\n p.save()\n}\nfunc finish(){}\nfunc hidden(){}\n",
		"sinks.go":   "package app\nfunc (a A) save(){commit()}\nfunc (b B) save(){commit()}\nfunc commit(){println(543)}\n",
		".hidden.go": "package app\nfunc finish(){leak()}\n",
		"app.py":     "def cleanInput(i):\n    raise Exception()\n",
		"invalid.go": "not source",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(code), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	limits := condense.Limits{Chars: 8000, Lines: 80}
	for depth := range 5 {
		got, err := Related(t.Context(), r, "go", []string{"startJob"}, depth, limits)
		if err != nil {
			t.Fatal(err)
		}
		for name, n := range map[string]int{"func startJob": 0, "func cleanInput": 1, "func finish": 1, "func (a A) save": 2, "func (b B) save": 2, "func commit": 3} {
			if strings.Contains(got, name) != (depth >= n) || strings.Count(got, name) > 1 {
				t.Fatalf("depth %d: %s in %s", depth, name, got)
			}
		}
		if strings.Contains(got, "hidden") || strings.Contains(got, "leak") || strings.Contains(got, "Exception") {
			t.Fatal(got)
		}
	}
	if got, err := Related(t.Context(), r, "go", []string{"startJob"}, 2, condense.Limits{Chars: 300, Lines: 3}); got != "" || !errors.Is(err, ErrBudget) {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", "bad name", "absent", "startJob()"} {
		if got, err := Related(t.Context(), r, "go", []string{bad}, 2, limits); err == nil || got != "" {
			t.Fatal(bad, err)
		}
	}
}

func TestRelatedLanguages(t *testing.T) {
	for extension, body := range map[string]string{
		"sh":    "runJob() { getValue; }\ngetValue() { echo 332; }\n",
		"tsx":   "function Run(){return <div/>}\nfunction runJob(){return <Value/>}\nfunction Value(){return <div>332</div>}",
		"py":    "def runJob():\n    return getValue()\n\ndef getValue():\n    return 332\n",
		"js":    "export const runJob = () => getValue();\nconst getValue = () => 332;",
		"ts":    "export function runJob(): number {return getValue();}\nfunction getValue(){return 332;}",
		"rb":    "def runJob()\n getValue()\nend\ndef getValue()\n 332\nend\n",
		"rs":    "fn runJob() -> i32 { getValue() }\nfn getValue() -> i32 { 332 }",
		"cs":    "class A { int runJob(){return getValue();}\n int getValue(){return 332;} }",
		"php":   "<?php function runJob(){return getValue();}\nfunction getValue(){return 332;}",
		"cpp":   "int getValue(){return 332;}\nint runJob(){return getValue();}",
		"dart":  "int runJob() => getValue();\nint getValue() => 332;",
		"kt":    "fun runJob() = getValue()\nfun getValue() = 332\n",
		"lua":   "function runJob() return getValue() end\nfunction getValue() return 332 end",
		"swift": "func runJob() -> Int {getValue()}\nfunc getValue() -> Int {332}",
		"java":  "class A { int runJob(){return getValue();}\n int getValue(){return 332;} }",
		"vue":   "<script setup>function runJob(){return getValue()}\nfunction getValue(){return 332}</script>",
	} {
		t.Run(extension, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "source."+extension), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			r, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			view, err := Related(t.Context(), r, "", []string{"runJob"}, 1, condense.Limits{Chars: 8000, Lines: 80})
			if err != nil || !strings.Contains(view, "332") || !strings.Contains(view, "(depth 1)") {
				t.Fatal(view, err)
			}
		})
	}
}
