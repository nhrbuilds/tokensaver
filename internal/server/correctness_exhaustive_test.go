package server

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

func TestCorrectnessMatchNeverDropsRecords(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	var want []int
	for i := 1; i <= 200; i++ {
		if i%37 == 3 || i == 200 {
			fmt.Fprintf(&b, "line %d TARGET\n", i)
			want = append(want, i)
		} else {
			fmt.Fprintf(&b, "line %d filler\n", i)
		}
	}
	writeFiles(t, root, map[string]string{"log.txt": b.String()})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)

	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "log.txt", "match": "TARGET"})
	if err != nil || failed {
		t.Fatalf("read match: %q %v %v", text, failed, err)
	}
	got := map[int]bool{}
	re := regexp.MustCompile("(?m)^([0-9]+): line [0-9]+ TARGET$")
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(m[1])
		got[n] = true
	}
	for _, n := range want {
		if !got[n] {
			t.Errorf("read match dropped line %d", n)
		}
	}
	if len(got) != len(want) {
		t.Errorf("read match returned %d records, want %d", len(got), len(want))
	}

	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": "log.txt", "match": "TARGET"})
	if err != nil || failed {
		t.Fatalf("select match: %q %v %v", text, failed, err)
	}
	if n := strings.Count(text, "TARGET"); n != len(want) {
		t.Errorf("select match returned %d records, want %d", n, len(want))
	}
	for _, n := range want {
		line := fmt.Sprintf("line %d TARGET", n)
		if !strings.Contains(text, line) {
			t.Errorf("select match dropped %q", line)
		}
	}
}

func TestCorrectnessSelectPagesWithoutLoss(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for range 300 {
		b.WriteString("filler\n")
	}
	for i := range 40 {
		fmt.Fprintf(&b, "hit %02d\n", i)
	}
	writeFiles(t, root, map[string]string{"hits.txt": b.String()})

	fullConfig := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 262144, Lines: 10000}}
	clFull := correctnessSession(t, fullConfig)
	full, failed, err := correctnessCall(t.Context(), clFull, map[string]any{"op": "select", "path": "hits.txt", "match": "hit"})
	if err != nil || failed {
		t.Fatalf("full selection: %q %v %v", full, failed, err)
	}
	if n := strings.Count(full, "\nhit "); n != 40 {
		t.Fatalf("full selection has %d hits, want 40", n)
	}

	smallLimits := condense.Limits{Chars: 160, Lines: 6}
	pageConfig := Config{Root: root, InspectTools: true, Store: cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute}, Limits: smallLimits}
	clPage := correctnessSession(t, pageConfig)
	text, failed, err := correctnessCall(t.Context(), clPage, map[string]any{"op": "select", "path": "hits.txt", "match": "hit"})
	if err != nil || !failed {
		t.Fatalf("over-budget select without paging: %q %v %v", text, failed, err)
	}
	if !strings.Contains(text, `"since":"page"`) {
		t.Fatalf("over-budget select does not mention since=page: %q", text)
	}
	cursor := "page"
	var got strings.Builder
	pages := 0
	for {
		page, failed, err := correctnessCall(t.Context(), clPage, map[string]any{
			"op": "select", "path": "hits.txt", "match": "hit", "since": cursor,
		})
		if err != nil || failed {
			t.Fatalf("page %d: %q %v %v", pages, page, failed, err)
		}
		if !fits(page, smallLimits) {
			t.Errorf("page %d exceeds budget: %q", pages, page)
		}
		head, chunk, ok := strings.Cut(page, "\n")
		if !ok || chunk == "" {
			t.Fatalf("page %d has no payload: %q", pages, page)
		}
		got.WriteString(chunk)
		pages++
		if head == "page end" {
			break
		}
		if !strings.HasPrefix(head, "page:") {
			t.Fatalf("page %d has no next-page cursor: %q", pages, head)
		}
		if head == cursor {
			t.Fatalf("page %d repeats its own cursor", pages)
		}
		if pages > 1000 {
			t.Fatal("pagination did not terminate")
		}
		cursor = head
	}
	if pages < 2 {
		t.Fatalf("expected multiple pages, got %d", pages)
	}
	if got.String() != full {
		t.Errorf("pages lost or duplicated records:\ngot  %q\nwant %q", got.String(), full)
	}
}

func TestCorrectnessMatchOverBudgetRefusesInsteadOfTruncating(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"hits.txt": strings.Repeat("hit\n", 100)})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 120, Lines: 10}}
	cl := correctnessSession(t, c)
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "hits.txt", "match": "hit"})
	if err != nil || !failed {
		t.Fatalf("over-budget read match: %q %v %v", text, failed, err)
	}
	if !strings.Contains(text, "exceed output budget") && !strings.Contains(text, "narrow the match") {
		t.Errorf("refusal does not say how to narrow: %q", text)
	}
	if strings.Contains(text, "1: hit") {
		t.Errorf("refusal returned a partial match set: %q", text)
	}
}

func TestCorrectnessScopeAndExcludeDiscloseOmittedLines(t *testing.T) {
	root := t.TempDir()
	source := "package main\n\nfunc one() {\n\tprintln(\"needle\")\n\treturn\n}\n\nfunc two() {\n\tprintln(\"other\")\n\tprintln(\"needle2\")\n}\n"
	writeFiles(t, root, map[string]string{
		"main.go": source,
		"app.log": "skip\nkeep one\nskip\nkeep two\n",
	})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{
		"op": "select", "path": "main.go", "source": true, "args": []string{"needle"},
	})
	if err != nil || failed {
		t.Fatalf("scope selection: %q %v %v", text, failed, err)
	}
	if !strings.Contains(text, "3 of 11 lines excluded") {
		t.Errorf("scope response does not state how many lines were excluded: %q", text)
	}
	if !strings.Contains(text, "func one") || !strings.Contains(text, "func two") {
		t.Errorf("scope response lost an enclosing function: %q", text)
	}
	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "except", "path": "app.log", "match": "^skip"})
	if err != nil || failed {
		t.Fatalf("except selection: %q %v %v", text, failed, err)
	}
	if !strings.Contains(text, "excluded 2/4 lines") {
		t.Errorf("exclude response does not state how many lines were excluded: %q", text)
	}
}
