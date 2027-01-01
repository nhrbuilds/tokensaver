package server

import (
	"errors"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
)

func TestPairedFiles(t *testing.T) {
	c := autoFixture(t)
	padding := strings.Repeat("// unrelated documentation\n", 60) + "\n"
	left := "package shop\nfunc sendOrder() int {\n return 72\n}\n" + padding + "func retry(){ checkStock() }\n"
	right := "package shop\nfunc checkStock() int {\n return 81\n}\n" + padding + "// sendOrder is in the other package\nfunc sendOrder(){\n println(54)\n}\n"
	putBriefFile(t, c, "sale.go", left)
	putBriefFile(t, c, "limits.go", right)
	putBriefFile(t, c, "other.go", "package unrelated\nfunc checkStock(){println(8563)}\n")
	for _, task := range []string{
		"Compare sendOrder in sale.go with checkStock in limits.go.",
		"Explain `checkStock` from ./limits.go and `sendOrder` from sale.go",
		"Compare the implementations of sendOrder() in sale.go and checkStock() in limits.go.",
	} {
		for _, cli := range []bool{false, true} {
			event := new(analytics.Event)
			got, err := c.AutoBrief(analytics.WithEvent(t.Context(), event), task, cli)
			if err != nil || strings.Contains(got, "unrelated") || strings.Contains(got, "8563") ||
				event.Original != int64(len(left)+len(right)) || event.SavedCalls != 1 {
				t.Fatal(task, got, event, err)
			}
			for _, want := range []string{"return 72", "return 81", "func retry(){ checkStock() }", "// sendOrder is in the other package", "println(54)"} {
				if strings.Count(got, want) != 1 {
					t.Fatal(want, got)
				}
			}
		}
	}
	q := "Compare sendOrder in sale.go with checkStock in limits.go."
	c.Limits.Lines = 3
	if got, err := c.AutoBrief(t.Context(), q, true); got != "" || !errors.Is(err, errBriefBudget) {
		t.Fatal(got, err)
	}
	putBriefFile(t, c, "limits.go", right+"// password=unit-test-credential\n")
	if got, err := c.AutoBrief(t.Context(), q, false); got != "" || !errors.Is(err, errSensitive) {
		t.Fatal(got, err)
	}
}

func TestPairedFilesFallback(t *testing.T) {
	c := autoFixture(t)
	for _, pair := range [][2]string{{"first.py", "save_order"}, {"second.py", "load_order"}} {
		putBriefFile(t, c, pair[0], "def "+pair[1]+"():\n    pass\n"+strings.Repeat("# background notes\n", 40))
	}
	for _, q := range []string{
		"Compare save_order and load_order in first.py and second.py.",
		"Compare save_order in first.py with load_order in second.py including the whole file.",
		"Compare save_order in first.py with load_order in second.py given input 43.",
		"Compare save_order in first.py with load_order in second.py and other_action.",
		"Compare save_order in first.py with load_order in second.py and first.py.",
		"Compare load_order in first.py and save_order in second.py.",
	} {
		got, err := c.AutoBrief(t.Context(), q, false)
		if err != nil || strings.Count(got, "background notes") != 2 || strings.Count(got, "[repeat 40 × 1 lines]") != 2 {
			t.Fatal(q, got, err)
		}
	}
}

func TestPairedAcrossLanguages(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "front.ts", "export function checkData(){return 44}\n"+strings.Repeat("// extra context\n", 80))
	for path, body := range map[string]string{
		"a.py":    "def sendData():\n    return 32\n",
		"a.rb":    "def sendData\n  32\nend\n",
		"a.php":   "<?php function sendData(){return 32;}\n",
		"a.rs":    "fn sendData() -> u32 {32}\n",
		"a.cpp":   "int sendData(){return 32;}\n",
		"a.dart":  "int sendData() => 32;\n",
		"a.tsx":   "export function sendData(){return <span>32</span>}\n",
		"a.vue":   "<script setup>\nfunction sendData(){return 32}\n</script>\n",
		"a.js":    "function sendData(){return 32}\n",
		"a.kt":    "fun sendData() = 32\n",
		"a.lua":   "function sendData() return 32 end\n",
		"a.sh":    "sendData() { echo 32; }\n",
		"a.swift": "func sendData() -> Int {32}\n",
		"a.cs":    "class P { public int sendData() => 32; }\n",
		"a.java":  "class P { int sendData() {return 32;} }\n",
	} {
		t.Run(path, func(t *testing.T) {
			putBriefFile(t, c, path, body+strings.Repeat("\n", 600))
			got, err := c.AutoBrief(t.Context(), "Compare checkData in front.ts and sendData in "+path, false)
			if err != nil || strings.Count(got, "declarations of") != 2 || !strings.Contains(got, "32") || !strings.Contains(got, "44") {
				t.Fatal(got, err)
			}
		})
	}
}
