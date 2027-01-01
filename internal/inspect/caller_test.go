package inspect

import (
	"context"
	"strings"
	"testing"
)

func TestCallerLanguages(t *testing.T) {
	cases := map[string]string{
		"a.go":    "package p\nfunc dispatch(){\n   emitEvent()\n}\nfunc skip(){}\n",
		"a.py":    "def dispatch():\n    emitEvent()\n\ndef skip(): pass\n",
		"a.rb":    "def dispatch\n  emitEvent()\nend\ndef skip; end\n",
		"a.rs":    "fn dispatch() {\n  emitEvent();\n}\nfn skip() {}\n",
		"a.ts":    "function dispatch(){\n  emitEvent();\n}\nfunction skip(){}\n",
		"a.tsx":   "function dispatch(){\n  emitEvent();\n}\nfunction skip(){}\n",
		"a.js":    "function dispatch(){\n  emitEvent();\n}\nfunction skip(){}\n",
		"a.vue":   "<script setup>\nfunction dispatch() {\n emitEvent();\n}\nfunction skip(){}\n</script>\n",
		"a.kt":    "fun dispatch(){\n  emitEvent()\n}\nfun skip(){}\n",
		"a.swift": "func dispatch(){\n  emitEvent()\n}\nfunc skip(){}\n",
		"a.cs":    "class A {\nvoid dispatch(){\n emitEvent();\n}\nvoid skip(){}\n}\n",
		"a.java":  "class A {\nvoid dispatch(){\n emitEvent();\n}\nvoid skip(){}\n}\n",
		"a.php":   "<?php\nfunction dispatch(){\n  emitEvent();\n}\nfunction skip(){}\n",
		"a.dart":  "void dispatch(){\n  emitEvent();\n}\nvoid skip(){}\n",
		"a.lua":   "function dispatch()\n  emitEvent()\nend\nfunction skip() end\n",
		"a.sh":    "dispatch() {\n  emitEvent\n}\nskip() { true; }\n",
		"a.cpp":   "void dispatch(){\n  emitEvent();\n}\nvoid skip(){}\n",
		"a.c":     "void dispatch(){\n  emitEvent();\n}\nvoid skip(){}\n",
	}
	for path, body := range cases {
		t.Run(path, func(t *testing.T) {
			parts := CallerRanges(t.Context(), path, []string{"emitEvent"}, []byte(body))
			if len(parts) != 1 {
				t.Fatal(parts)
			}
			got := body[parts[0].Start:parts[0].End]
			if !strings.Contains(got, "dispatch") || !strings.Contains(got, "emitEvent") || strings.Contains(got, "skip") {
				t.Fatal(got)
			}
		})
	}
}

func TestCallerKeepsTypeMentionsAndFunctions(t *testing.T) {
	data := []byte("package p\ntype State struct {\n A int\n B int\n C int\n D int\n}\nfunc unrelated(){}\nfunc dispatch(){\n _ = State{}\n emitEvent()\n}\nfunc second(){\n // emitEvent\n _ = \"emitEvent\"\n}")
	got := CallerRanges(t.Context(), "s.go", []string{"State", "emitEvent"}, data)
	if len(got) != 2 || got[0].First != 1 || got[0].Last != 4 || got[1].First != 9 || got[1].End != len(data) {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if CallerRanges(ctx, "s.go", []string{"State"}, data) != nil {
		t.Fatal("canceled selection")
	}
	for _, names := range [][]string{{"State", "missing"}, {"State", "State"}, nil, {"", "emitEvent"}} {
		if CallerRanges(t.Context(), "s.go", names, data) != nil {
			t.Fatal(names)
		}
	}
}
