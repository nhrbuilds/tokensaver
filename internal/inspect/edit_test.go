package inspect

import (
	"context"
	"strings"
	"testing"
)

func TestEditableFunctions(t *testing.T) {
	for path, body := range map[string]string{
		"q.go":    "package stock\nfunc cost(x int) int {return x}\n",
		"q.py":    "@validated\ndef cost(x):\n    return x\n",
		"q.rb":    "def cost(x)\n  x\nend\n",
		"q.rs":    "fn cost(x: u64) -> u64 {x}\n",
		"q.php":   "<?php\nfunction cost($x) {return $x;}\n",
		"q.cpp":   "int cost(int x){return x;}\n",
		"q.dart":  "int cost(int x) => x;\n",
		"q.tsx":   "export function cost(){return <span>123</span>}\n",
		"q.vue":   "<script setup>\nfunction cost(){return 1}\n</script>\n",
		"q.ts":    "export const cost = (x: number) => x;\n",
		"q.js":    "module.exports.cost = x => x;\n",
		"q.cjs":   "exports.cost = function (x){return x;};\n",
		"q.kt":    "fun cost(x: Int) = x\n",
		"q.lua":   "function cost(x) return x end\n",
		"q.sh":    "cost() { echo 1; }\n",
		"q.swift": "func cost(_ x: Int) -> Int {x}\n",
		"q.cs":    "class Bill {\n  public int cost(int x) => x;\n}\n",
		"q.java":  "class Bill {\n  int cost(int x){return x;}\n}\n",
	} {
		t.Run(path, func(t *testing.T) {
			for _, data := range []string{body, strings.ReplaceAll(body, "\n", "\r\n")} {
				got, err := EditableFunctions(t.Context(), path, []byte(data), []string{"cost"})
				if err != nil || len(got.Functions) != 1 || got.Functions[0].Name != "cost" || !strings.Contains(data[got.Functions[0].Start:got.Functions[0].End], "cost") {
					t.Fatal(got, err)
				}
				if path == "q.py" && (got.Functions[0].First != 1 || got.Functions[0].Last != 3) {
					t.Fatal("decorator omitted", got)
				}
			}
		})
	}
}

func TestEditableFunctionsRefuseAmbiguity(t *testing.T) {
	for _, src := range []string{
		"const cost = () => 1, other = 2;\n",
		"const cost = () => 1; other();\n",
		"other(); exports.cost = () => 1;\n",
		"obj.cost = () => 1;\n",
		"exports[key] = () => 1;\n",
		"const s = 'exports.cost = () => 1';\n",
		"exports.cost = other();\n",
		"function cost(){function other(){} }\n",
		"function cost() {\n",
	} {
		if got, err := EditableFunctions(t.Context(), "a.js", []byte(src), []string{"cost", "other"}); err == nil || got != nil {
			t.Fatal(src, got, err)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if got, err := EditableFunctions(ctx, "a.py", []byte("def cost(): pass\n"), []string{"cost"}); err == nil || got != nil {
		t.Fatal("cancelled", got)
	}
}

func TestEditablePythonTrailingComments(t *testing.T) {
	src := `@memo
def label():
    if ready():
        return """first
# final"""
        # unrelated reminder

    # another note
`
	got, err := EditableFunctions(t.Context(), "a.py", []byte(src), []string{"label"})
	if err != nil || len(got.Functions) != 1 || got.Functions[0].First != 1 || got.Functions[0].Last != 5 {
		t.Fatal(got, err)
	}
}
