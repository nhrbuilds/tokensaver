package rewrite

import (
	"strings"
	"sync"
	"testing"
)

// Stress: parser and splicer must never panic or corrupt the command, no
// matter how hostile the input is.
func TestStressHostileInputs(t *testing.T) {
	long := strings.Repeat("git status && ", 2000) + "make"
	cases := []string{
		long,
		strings.Repeat("a", 1<<20), // one enormous word
		"git status\x00make",       // NUL byte
		"git \xff\xfe status",      // invalid UTF-8
		"git status\r\nmake\r\n",   // CRLF
		"é=1 git státus",           // unicode assignment and command
		"A=1",                      // assignments only
		"env time nohup git status",
		"git status <(make) > >(cat)", // process substitutions
		"cat <<EOF\ngit status\nEOF",
		"$(git status) `make`",
		strings.Repeat("(", 500) + "git status" + strings.Repeat(")", 500),
		"git status # " + strings.Repeat("comment ", 10000),
		"if true; then git status; fi",
		"for i in 1 2; do make; done",
		"git status && " + strings.Repeat("&& ", 500) + "make",
	}
	var wg sync.WaitGroup
	for _, in := range cases {
		wg.Go(func() {
			got, ok := Command(reg, in)
			if ok {
				// A rewrite must be a pure splice: removing the inserted
				// prefixes yields the input byte for byte.
				if stripped := strings.ReplaceAll(got, Prefix, ""); stripped != in {
					t.Errorf("input %.40q…: splice corrupted the command", in)
				}
			}
		})
	}
	wg.Wait()
}

func TestStressDeepChains(t *testing.T) {
	// A chain of 500 commands must wrap every one, in order.
	parts := make([]string, 500)
	for i := range parts {
		parts[i] = "git status"
	}
	in := strings.Join(parts, " && ")
	got, ok := Command(reg, in)
	if !ok {
		t.Fatal("expected a rewrite")
	}
	if n := strings.Count(got, Prefix); n != len(parts) {
		t.Fatalf("wrapped %d commands, want %d", n, len(parts))
	}
	if strings.ReplaceAll(got, Prefix, "") != in {
		t.Fatal("splice corrupted the chain")
	}
}

func TestStressConcurrentUse(t *testing.T) {
	// The registry and the rewriter are read-only after construction; parallel
	// hook invocations must be race free.
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			for j := 0; j < 50; j++ {
				if _, ok := Command(reg, "git status && make"); !ok {
					t.Error("expected a rewrite")
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestStressHugeSingleLine(t *testing.T) {
	// One 4 MiB line with no newline: the parser and the splice must cope.
	in := "make " + strings.Repeat("x", 4<<20)
	got, ok := Command(reg, in)
	if !ok {
		t.Fatal("expected a rewrite")
	}
	if !strings.HasPrefix(got, Prefix+"make ") {
		t.Fatal("unexpected rewrite shape")
	}
	if len(got) != len(in)+len(Prefix) {
		t.Fatalf("length changed: %d vs %d", len(got), len(in)+len(Prefix))
	}
}
