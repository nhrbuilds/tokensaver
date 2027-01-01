package recall

import (
	"strings"
	"testing"
)

func TestRedactURLPasswords(t *testing.T) {
	for in, want := range map[string]string{
		"redis://:" + secret + "@host:6379/0":            "redis://:[redacted]@host:6379/0",
		"postgres://u:p@ss@" + secret + "@db/x":          "postgres://u:[redacted]@db/x",
		"amqp://:@" + secret + "@mq":                     "amqp://:[redacted]@mq",
		"db://u:a@b#" + secret + "@host?sslmode=off":     "db://u:[redacted]@host?sslmode=off",
		"smtp://bob@corp.com:" + secret + "@mail:587":    "smtp://bob@corp.com:[redacted]@mail:587",
		`{"u":"redis://:` + secret + `@h","e":"a@b.io"}`: `{"u":"redis://:[redacted]@h","e":"a@b.io"}`,
	} {
		if out := string(redactBody([]byte(in))); out != want {
			t.Errorf("%q: got %q, want %q", in, out, want)
		}
	}
}

func TestRedactBodyKeepsURLsAndEmails(t *testing.T) {
	for _, in := range []string{
		"http://localhost:8080/users/bob@example.com",
		"http://localhost:8080?email=bob@example.com",
		"http://localhost:8080#bob@example.com",
		"http://[::1]:8080?email=bob@example.com",
		`{"url":"http://api:80","email":"bob@example.com"}`,
		"<http://api:80>,bob@example.com",
		"http://api:80 bob@example.com",
		"ssh://git@github.com/org/repo",
		"git+ssh://git@github.com:org/repo@v1",
		"https://example.com/@scope/pkg",
		"mailto:bob@example.com",
		"see https://example.com: mail bob@example.com",
	} {
		if out := string(redactBody([]byte(in))); out != in {
			t.Errorf("altered: %q -> %q", in, out)
		}
	}
}

// A newline followed by a very long line must not be buffered whole.
func TestScannerBoundedMemory(t *testing.T) {
	in := []byte("head\n" + strings.Repeat("x", 8<<20))
	for _, size := range []int{4096, 32 << 10, len(in)} {
		var s Scanner
		for rest := in; len(rest) > 0; {
			n := min(size, len(rest))
			s.Write(rest[:n])
			rest = rest[n:]
		}
		if c := cap(s.buf); c > 16*scanOverlap {
			t.Errorf("chunks of %d: buffer grew to %d bytes", size, c)
		}
		if s.Found() {
			t.Errorf("chunks of %d: false positive", size)
		}
	}
}

// A secret lying across any point where a long line is split is still found.
func TestScannerSplitBoundaries(t *testing.T) {
	for _, item := range []string{
		" API_TOKEN=" + secret + " ",
		" redis://:" + secret + "@host ",
		" Authorization: Bearer " + secret + "\" ",
	} {
		for boundary := scanOverlap; boundary <= 12*scanOverlap; boundary += scanOverlap {
			for _, shift := range []int{1, len(item) / 2, len(item) - 1} {
				in := []byte("head\n" + strings.Repeat("x", boundary-shift) + item + strings.Repeat("y", 6*scanOverlap))
				for _, size := range []int{4096, len(in)} {
					var s Scanner
					for rest := in; len(rest) > 0; {
						n := min(size, len(rest))
						s.Write(rest[:n])
						rest = rest[n:]
					}
					if !s.Found() {
						t.Fatalf("missed %q at %d-%d in chunks of %d", item, boundary, shift, size)
					}
				}
			}
		}
	}
}

// A password that starts like a port number is still a password.
func TestRedactURLPasswordStartingWithDigits(t *testing.T) {
	for _, delim := range []string{"?", "#", `"`, "'", "<", ">", "`"} {
		for _, pw := range []string{"1" + delim + "abc", "12345" + delim + "x9"} {
			in, want := "db://u:"+pw+"@h", "db://u:[redacted]@h"
			if out := string(redactBody([]byte(in))); out != want {
				t.Errorf("%q: got %q, want %q", in, out, want)
			}
		}
	}
}
