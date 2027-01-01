package guard

import (
	"strings"
	"testing"
)

func TestSamePaths(t *testing.T) {
	raw := []byte("repo/error.go\nrepo/error.go\nrepo/nested/file.go\nroot.txt\n")
	valid := PathsHeader + "repo/ error.go error.go\nrepo/nested/file.go\nroot.txt"
	for _, body := range []string{valid, valid + "\n"} {
		if !SamePaths(raw, []byte(body)) || Hides(raw, []byte(body)) {
			t.Fatal(body)
		}
	}
	for _, body := range []string{
		PathsHeader, valid + "\n\n", valid + "\nextra", strings.TrimSuffix(valid, "\nroot.txt"),
		strings.Replace(valid, "repo/ ", "repo ", 1), strings.Replace(valid, " error.go", "", 1),
		strings.Replace(valid, "error.go", "panic.go", 1), strings.Replace(valid, " error.go", "  error.go", 1),
		PathsHeader + "repo/ error.go error.go nested/file.go\nroot.txt",
	} {
		if SamePaths(raw, []byte(body)) || !Hides(raw, []byte(body)) {
			t.Fatal(body)
		}
	}
	if SamePaths(raw[:len(raw)-1], []byte(valid)) {
		t.Fatal("invented final newline")
	}
}
