package cli

import (
	"regexp"
	"strings"
	"testing"
)

func TestRecallWithHeaders(t *testing.T) {
	raw := "file x\r\nmiss\r\nfile y\r\nhit\r\nhit\r\nfile x\r\nhit"
	out, err := selectWithHeaders([]byte(raw), regexp.MustCompile("^file [xy]$"), regexp.MustCompile("^hit$"))
	if err != nil || string(out) != "file y\r\nhit\r\nhit\r\nfile x\r\nhit" {
		t.Fatal(err, string(out))
	}
	out, err = selectWithHeaders([]byte(raw), regexp.MustCompile("^file"), regexp.MustCompile("file y|hit"))
	if err != nil || string(out) != "file y\r\nhit\r\nhit\r\nfile x\r\nhit" {
		t.Fatal(err, string(out))
	}
	for _, s := range []string{"hit\nfile x\nhit\n", "file x\nunrelated", ""} {
		if got, err := selectWithHeaders([]byte(s), regexp.MustCompile("^file"), regexp.MustCompile("hit")); err == nil || got != nil {
			t.Fatal(s, err)
		}
	}
	for _, args := range []string{"id --header a", "--clear --header a --grep b", "--header a --grep b --tail 8 id", "--header a --grep b --max-chars 1 id"} {
		if err := recallCommand(strings.Fields(args)); err == nil || !strings.Contains(err.Error(), "--header requires") {
			t.Fatal(args, err)
		}
	}
}
