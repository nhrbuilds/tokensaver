package recall

import (
	"strings"
	"testing"
)

// Build synthetic credential shapes for the scanner tests. The payloads
// only exercise the redactor and are never parsed as real keys.
var sampleBearer = "sk-" + strings.Repeat("test9", 4)

const (
	sampleKeyBegin = "-----BEGIN " + "PRIVATE KEY-----"
	sampleRSABegin = "-----BEGIN " + "RSA PRIVATE KEY-----"
	sampleSSHBegin = "-----BEGIN " + "OPENSSH PRIVATE KEY-----"
)

// The stored body redacts credential values; secret-free content is stored
// byte-for-byte.
func TestSaveRedactsCredentialsInBody(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	body := "connecting with DATABASE_URL=postgres://user:secretpw@db:5432/shop\n" +
		"curl -H 'Authorization: Bearer " + sampleBearer + "' https://api.example\n" +
		"plain line with no secrets\n"
	id, err := store.Save(Entry{Command: []string{"deploy", "--token", sampleBearer}}, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	e, out, err := store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if e.Original != int64(len(body)) || e.Stored != int64(len(out)) || e.Original == e.Stored {
		t.Fatalf("size before and after redaction: got %d/%d, want %d/%d", e.Original, e.Stored, len(body), len(out))
	}
	for _, leaked := range []string{"secretpw", sampleBearer} {
		if strings.Contains(string(out), leaked) {
			t.Fatalf("body leaks %q:\n%s", leaked, out)
		}
		if strings.Contains(strings.Join(e.Command, " "), leaked) {
			t.Fatalf("argv leaks %q", leaked)
		}
	}
	if !strings.Contains(string(out), "plain line with no secrets") {
		t.Fatalf("non-secret content altered:\n%s", out)
	}
	if !strings.Contains(string(out), "DATABASE_URL=") {
		t.Fatalf("redaction must keep the key name:\n%s", out)
	}
}

// A body with no credential shapes round-trips byte-for-byte.
func TestSaveKeepsSecretFreeBody(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	body := "total 4\n-rw-r--r-- 1 u g 12 Jan 1 x.txt\n"
	id, err := store.Save(Entry{Command: []string{"ls", "-la"}}, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != body {
		t.Fatalf("secret-free body altered:\n got %q\nwant %q", out, body)
	}
}

// Any split of a stream into writes gives the answer redacting it whole would.
func TestScannerChunking(t *testing.T) {
	pad := strings.Repeat("filler line\n", 8000)
	block := sampleKeyBegin + "\nMIIEpAIBAAKCAQEA0Z3VS5JJcds3xfnygWyF8PbnGy0AHB7MhgHc\n-----END PRIVATE KEY-----\n"
	for in, want := range map[string]bool{
		"": false, pad: false, pad + "max_tokens: 100": false,
		pad + block + pad: true, pad + "API_TOKEN=s3cr3t-value-42": true,
		strings.Repeat("x", 200<<10) + " API_TOKEN=s3cr3t-value-42": true,
	} {
		for _, size := range []int{7, 4096, 32 << 10, len(in) + 1} {
			var s Scanner
			for rest := []byte(in); len(rest) > 0; {
				n := min(size, len(rest))
				s.Write(rest[:n])
				rest = rest[n:]
			}
			if got := s.Found(); got != want {
				t.Fatalf("len %d in chunks of %d: got %t", len(in), size, got)
			}
		}
	}
}
