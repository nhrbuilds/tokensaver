package run

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/recall"
)

func TestCheckIdentity(t *testing.T) {
	argv := []string{"a", "bc", ""}
	raw := []byte("full\ntext\n")
	body := []byte("shown\n")
	header, hit := (CheckRequest{Since: "check"}).Compare("root", argv, raw, body, "")
	tag := strings.TrimSuffix(header, "\n")
	if err := ValidateCheck(tag); err != nil || hit {
		t.Fatal(header, err)
	}
	for _, bad := range []string{"", tag + "=", tag + "\n", "check:", tag[1:], "view", tag[:len(tag)-1] + "!"} {
		if ValidateCheck(bad) == nil {
			t.Fatal(bad)
		}
	}
	for _, tc := range []struct {
		root      string
		args      []string
		raw, body []byte
		want      bool
	}{
		{"root", argv, raw, body, true}, {"other", argv, raw, body, false}, {"root", []string{"ab", "c", ""}, raw, body, false},
		{"root", argv[:2], raw, body, false}, {"root", argv, []byte("full\ntest\n"), body, false}, {"root", argv, raw, []byte("Shown\n"), false},
	} {
		h, ok := (CheckRequest{Since: tag}).Compare(tc.root, tc.args, tc.raw, tc.body, "")
		if ok != tc.want || ok != (h == "check unchanged\n") {
			t.Fatal(tc, h)
		}
	}
	for _, s := range []string{"\x00", "\xff", "password=synthetic-private-value"} {
		for _, input := range []bool{true, false} {
			a, b := raw, []byte(s)
			if input {
				a, b = b, a
			}
			if h, ok := (CheckRequest{Since: tag}).Compare("root", argv, a, b, ""); ok || h != NoCheck {
				t.Fatal(h, ok)
			}
		}
	}
	if h, ok := (CheckRequest{Since: tag}).Compare("root", []string{"tool", "--password", "private-value"}, raw, body, ""); ok || h != NoCheck {
		t.Fatal(h)
	}
}

func TestCheckRun(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	t.Chdir(t.TempDir())
	cmd := []string{"sh", "-c", "echo called >> calls; cat input; echo note >&2; test ! -f fail"}
	write := func(content string) {
		if err := os.WriteFile("input", []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	call := func(since string) (string, Summary) {
		out.Reset()
		o.Check.Since = since
		s, err := Command(t.Context(), cmd, o)
		count++
		calls, e := os.ReadFile("calls")
		if err != nil || e != nil || s.Returned != int64(out.Len()) || !s.Comparable || string(calls) != strings.Repeat("called\n", count) {
			t.Fatal(s, err, e, out.Len(), count)
		}
		return out.String(), s
	}
	write("data\n")
	text, _ := call("check")
	tag, body, _ := strings.Cut(text, "\n")
	if ValidateCheck(tag) != nil || body != "data\nnote\n" {
		t.Fatal(text)
	}
	if got, _ := call(tag); got != "check unchanged\n" {
		t.Fatal(got)
	}
	write("DATA\n")
	if got, _ := call(tag); !strings.HasSuffix(got, "DATA\nnote\n") || strings.HasPrefix(got, tag) {
		t.Fatal(got)
	}
	write("data\n")
	if err := os.WriteFile("fail", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, s := call(tag); s.Exit != 1 || !s.Failed || got != NoCheck+body {
		t.Fatal(s, got)
	}
	o.Check.Since = "invalid"
	if _, err := Command(t.Context(), cmd, o); err == nil {
		t.Fatal("invalid tag accepted")
	}
	if calls, _ := os.ReadFile("calls"); strings.Count(string(calls), "called") != count {
		t.Fatal("ran after invalid tag")
	}
}

func TestCheckRecallRefresh(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	o.Check.Since = "check"
	cmd := []string{"sh", "-c", "i=0; while [ $i -lt 150 ]; do echo value-$i; i=$((i+1)); done"}
	first, err := Command(t.Context(), cmd, o)
	if err != nil || !first.Stored {
		t.Fatal(first, err)
	}
	tag, _, _ := strings.Cut(out.String(), "\n")
	if err := ValidateCheck(tag); err != nil {
		t.Fatal(tag, err)
	}
	if _, err := o.Store.Clear(); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	o.Check.Since = tag
	next, err := Command(t.Context(), cmd, o)
	if err != nil || !next.Stored || next.ID == first.ID || out.String() != "check unchanged\ntokensaver recall "+next.ID+"\n" {
		t.Fatal(next, err, out.String())
	}
	if _, raw, err := o.Store.Load(next.ID); err != nil || !bytes.Contains(raw, []byte("value-123")) {
		t.Fatal(err)
	}
}

func TestCheckOverflow(t *testing.T) {
	var out bytes.Buffer
	writer := &overflowWriter{dst: &out}
	sink := captureSink{stdout: writer}
	block := bytes.Repeat([]byte("x"), recall.MaxBytes)
	sink.Write([]byte("check unchanged\n"))
	sink.Write(block)
	sink.Write([]byte("extra"))
	if !sink.overflow || !bytes.HasPrefix(out.Bytes(), []byte(NoCheck+"check unchanged\n")) || !bytes.HasSuffix(out.Bytes(), []byte("extra")) || int64(out.Len()) != sink.out.total+int64(writer.prefix) {
		t.Fatal(out.Len(), writer.prefix)
	}
}

func TestCheckDelta(t *testing.T) {
	dir := t.TempDir()
	q := CheckRequest{Since: "delta", Store: cache.Store{Dir: filepath.Join(dir, "index"), TTL: time.Minute}}
	if err := q.Validate(); err != nil {
		t.Fatal(err)
	}
	cmd := []string{"command", "one"}
	a := []byte(strings.Repeat("original line\r\n", 25) + "before\n")
	full, ok := q.Compare(dir, cmd, a, a, "")
	tag, data, found := strings.Cut(full, " full\n")
	if !ok || !found || data != string(a) {
		t.Fatal(full)
	}
	q.Since = tag
	if out, ok := q.Compare(dir, cmd, a, a, ""); !ok || out != "delta unchanged\n" {
		t.Fatal(out)
	}
	b := []byte(strings.Repeat("original line\r\n", 25) + "after!")
	if out, ok := q.Compare(dir, cmd, b, b, ""); !ok || !strings.HasSuffix(out, " edits\n"+`[[26,1,"after!"]]`) {
		t.Fatal(out)
	}
	// The index has moved. A previous tag or different command cannot be used.
	for _, args := range [][]string{cmd, {"command", "two"}} {
		if out, ok := q.Compare(dir, args, b, b, ""); !ok || !strings.Contains(out, " full\n") {
			t.Fatal(out)
		}
	}
	files, err := os.ReadDir(q.Store.Dir)
	if err != nil || len(files) != 2 {
		t.Fatal(err, files)
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(q.Store.Dir, f.Name()))
		if err != nil || bytes.Contains(data, []byte("original line")) || bytes.Contains(data, []byte("command")) {
			t.Fatal(err, f)
		}
	}
	q.Store.Dir = filepath.Join(dir, "unwritable")
	if err := os.WriteFile(q.Store.Dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if h, ok := q.Compare(dir, cmd, b, b, ""); ok || h != NoCheck {
		t.Fatal(h)
	}
}

func TestCheckDeltaRequiresFreshEvidence(t *testing.T) {
	dir := t.TempDir()
	q := CheckRequest{Since: "delta", Store: cache.Store{Dir: filepath.Join(dir, "index"), TTL: time.Minute}}
	cmd := []string{"tool"}
	for _, raw := range []string{"contains more", "password=synthetic-private-value"} {
		if h, ok := q.Compare(dir, cmd, []byte(raw), []byte("summary"), ""); ok || h != NoCheck {
			t.Fatal(h)
		}
	}
	if _, err := os.Stat(q.Store.Dir); !os.IsNotExist(err) {
		t.Fatal("unexpected digest files")
	}
	if (CheckRequest{Since: "delta"}).Validate() == nil {
		t.Fatal("accepted delta without store")
	}
}
