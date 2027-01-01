package recall

import (
	"strings"
	"testing"
)

func saveAndLoad(t *testing.T, body string) string {
	t.Helper()
	store := Store{Dir: t.TempDir()}
	id, err := store.Save(Entry{Command: []string{"env"}}, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	_, out, err := store.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// Requirement 2.8: secret-named assignments, Authorization values and private
// key blocks are redacted before storage.
func TestSaveRedactsSecretShapes(t *testing.T) {
	for _, c := range []struct{ name, body, secret string }{
		{"password", "PASSWORD=hunter2hunter2\n", "hunter2hunter2"},
		{"aws secret", "AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY\n", "wJalrXUtnFEMI"},
		{"basic", "> Authorization: Basic dXNlcjpwYXNzd29yZA==\n", "dXNlcjpwYXNzd29yZA"},
		{"opaque bearer", "> Authorization: Bearer 9f8a7b6c5d4e3f2a1b0c\n", "9f8a7b6c5d4e3f2a1b0c"},
		{"private key", sampleRSABegin + "\nMIIEowIBAAKCAQEA0Z3VS5JJcds3\nq1X7mN0pQzZ8yTgHk2LwVbXc\n-----END RSA PRIVATE KEY-----\n", "MIIEowIBAAKCAQEA0Z3VS5JJcds3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if out := saveAndLoad(t, c.body); strings.Contains(out, c.secret) {
				t.Errorf("stored in plain text:\n%s", out)
			}
		})
	}
}

// Requirement 3.2: text that only resembles a secret is stored byte-for-byte.
func TestSaveKeepsLookalikeText(t *testing.T) {
	body := "the password policy requires 12 characters\n" +
		"Authorization failed for user bob\n" +
		"max_tokens=4096\n" +
		"-----BEGIN CERTIFICATE-----\nMIIBszCCAVmgAwIBAgIU\n-----END CERTIFICATE-----\n"
	if out := saveAndLoad(t, body); out != body {
		t.Fatalf("secret-free body altered:\n got %q\nwant %q", out, body)
	}
}
