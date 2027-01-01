package server

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

func TestCorrectnessReadInvalidTextRefused(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"bad.txt":  "ok\xffbad\n",
		"nul.txt":  "ok\x00bad\n",
		"good.txt": "fine\n",
	})
	c := Config{Root: root, InspectTools: true, Store: cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: 60000000000}, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)
	compact := Config{Root: root, InspectTools: true, Compact: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	clCompact := correctnessSession(t, compact)
	for _, name := range []string{"bad.txt", "nul.txt"} {
		t.Run(name, func(t *testing.T) {
			text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": name})
			if err != nil {
				t.Fatalf("read protocol error: %v", err)
			}
			if !failed {
				t.Fatalf("read of %s silently succeeded: %q", name, text)
			}
			if strings.Contains(text, "\uFFFD") || strings.Contains(text, "ok") && strings.Contains(text, "bad") {
				t.Errorf("refusal leaked or corrupted file bytes: %q", text)
			}
			if !strings.Contains(strings.ToLower(text), "utf-8") {
				t.Errorf("refusal does not name the encoding problem: %q", text)
			}
			match, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": name, "match": "ok"})
			if err != nil || !failed || strings.Contains(match, "\uFFFD") || !strings.Contains(strings.ToLower(match), "utf-8") {
				t.Errorf("match read of %s: %q %v %v", name, match, failed, err)
			}
			compactText, failed, err := correctnessCall(t.Context(), clCompact, map[string]any{"op": "read", "path": name})
			if err != nil || !failed || strings.Contains(compactText, "\uFFFD") || !strings.Contains(strings.ToLower(compactText), "utf-8") {
				t.Errorf("compact read of %s: %q %v %v", name, compactText, failed, err)
			}
			cached, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": name, "cache": true})
			if err != nil || !failed || strings.Contains(cached, "\uFFFD") {
				t.Errorf("cached read of %s: %q %v %v", name, cached, failed, err)
			}
			sel, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": name, "match": "ok"})
			if err != nil || !failed || !strings.Contains(strings.ToLower(sel), "utf-8") {
				t.Errorf("select of %s: %q %v %v", name, sel, failed, err)
			}
			batch, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "batch", "files": []map[string]any{{"path": name}}})
			if err != nil || !failed || !strings.Contains(strings.ToLower(batch), "utf-8") {
				t.Errorf("batch read of %s: %q %v %v", name, batch, failed, err)
			}
		})
	}
	out, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "good.txt"})
	if err != nil || failed || out != "fine\n" {
		t.Fatalf("server unusable after invalid text reads: %q %v %v", out, failed, err)
	}
}

func TestCorrectnessUnicodeAndLineEndingsAreByteAccurate(t *testing.T) {
	root := t.TempDir()
	content := "\xef\xbb\xbfbom line\n" + "e\u0301 combining\n" + "日本語 CJK\n" + "🙂 emoji\n" + "crlf\r\n" + "line\r\n"
	writeFiles(t, root, map[string]string{"utf8.txt": content})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)

	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "utf8.txt"})
	if err != nil || failed {
		t.Fatalf("utf8 read: %q %v %v", text, failed, err)
	}
	if text != content {
		t.Errorf("read changed bytes:\ngot  %q\nwant %q", text, content)
	}
	if !utf8.ValidString(text) {
		t.Errorf("read output is invalid UTF-8")
	}

	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "utf8.txt", "match": "CJK"})
	if err != nil || failed || text != "3: 日本語 CJK" {
		t.Errorf("match on CJK line: %q %v %v", text, failed, err)
	}
	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "utf8.txt", "match": "crlf"})
	if err != nil || failed || text != "5: crlf\r" {
		t.Errorf("match on CRLF line lost the carriage return: %q %v %v", text, failed, err)
	}
	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "utf8.txt", "match": "line"})
	if err != nil || failed || text != "1: \xef\xbb\xbfbom line\n6: line\r" {
		t.Errorf("match over BOM and CRLF lines changed bytes: %q %v %v", text, failed, err)
	}
	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": "utf8.txt", "match": "日本語"})
	if err != nil || failed || text != "\"utf8.txt\"\nL3-3\n日本語 CJK\n" {
		t.Errorf("select on CJK line: %q %v %v", text, failed, err)
	}
	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": "utf8.txt", "match": "crlf"})
	if err != nil || failed || text != "\"utf8.txt\"\nL5-5\ncrlf\r\n" {
		t.Errorf("select on CRLF line: %q %v %v", text, failed, err)
	}
	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{
		"op": "select", "name": "columns", "path": "utf8.txt", "match": "日本語", "context": 4,
	})
	if err != nil || failed {
		t.Fatalf("columns on CJK line: %q %v %v", text, failed, err)
	}
	if !utf8.ValidString(text) || !strings.Contains(text, "日本語 CJK") || !strings.Contains(text, "L3 B") {
		t.Errorf("columns on CJK line lost bytes: %q", text)
	}

	small := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 120, Lines: 2}}
	clSmall := correctnessSession(t, small)
	text, failed, err = correctnessCall(t.Context(), clSmall, map[string]any{"op": "read", "path": "utf8.txt"})
	if err != nil || !failed {
		t.Fatalf("small budget accepted the file: %q %v %v", text, failed, err)
	}
	if !utf8.ValidString(text) || strings.Contains(text, "\uFFFD") || !strings.Contains(text, "budget") {
		t.Errorf("small-budget refusal is not a clean UTF-8 refusal: %q", text)
	}
}
