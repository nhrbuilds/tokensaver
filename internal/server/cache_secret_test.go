package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// A result that redaction would change is returned as is and never cached.
func TestCachedReadKeepsCredentialsOffDisk(t *testing.T) {
	key := "MIIE" + strings.Repeat("MockData1234", 5)
	// Padding puts the block far past one read chunk.
	pad := strings.Repeat("filler line\n", 6000)
	for name, tc := range map[string]struct {
		file, match, secret string
		compact             bool
		stored              int
	}{
		"whole file":          {file: "API_TOKEN=s3cr3t-value-42\n", secret: "s3cr3t-value-42"},
		"matched line number": {file: "db_password: correcthorse\n", match: "correct", secret: "correcthorse"},
		"matched key body":    {file: pad + "-----BEGIN " + "RSA PRIVATE KEY-----\n" + key + "\n-----END RSA PRIVATE KEY-----\n", match: "MIIE", secret: key},
		"compact view":        {file: "API_TOKEN=s3cr3t-value-42\n", compact: true, secret: "s3cr3t-value-42"},
		"clean file":          {file: "max_tokens: 100\n", stored: 1},
		"clean match":         {file: pad + "needle\n", match: "needle", stored: 1},
	} {
		t.Run(name, func(t *testing.T) {
			c := Config{
				Root:    t.TempDir(),
				Compact: tc.compact,
				Limits:  condense.Limits{Chars: 100000, Lines: 10000},
				Store:   cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute},
			}
			if err := os.WriteFile(filepath.Join(c.Root, "f"), []byte(tc.file), 0600); err != nil {
				t.Fatal(err)
			}
			read := func(cached bool) string {
				t.Helper()
				r, _, err := c.read(context.Background(), "cached_read", cached, ReadInput{Path: "f", Match: tc.match})
				if err != nil || r.IsError {
					t.Fatal(err, r)
				}
				return r.Content[0].(*mcp.TextContent).Text
			}
			want := read(false)
			if !strings.Contains(want, tc.secret) {
				t.Fatalf("result lost the value: %q", want)
			}
			for range 2 {
				if got := read(true); got != want {
					t.Fatalf("got %q want %q", got, want)
				}
			}
			n, _, err := c.Store.Scan(false)
			if err != nil || n != tc.stored {
				t.Fatalf("cache holds %d records, want %d (%v)", n, tc.stored, err)
			}
		})
	}
}
