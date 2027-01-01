package recall

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"
)

var secret = strings.Repeat("Sample9", 2)

func TestRedactBodyShapes(t *testing.T) {
	for _, in := range []string{
		"PASSWORD=" + secret,
		"export DB_PASSWORD='" + secret + "'",
		"MYSQL_PWD=" + secret,
		"  DB_PASSWORD:  " + secret,
		"password: " + secret,
		"  - token: " + secret,
		`{"client_secret": "` + secret + `", "id": 1}`,
		`{\"api_key\":\"` + secret + `\"}`,
		`'password' => '` + secret + `',`,
		`password := "` + secret + `"`,
		"SecretAccessKey = " + secret,
		"GET /cb?access_token=" + secret + "&state=1",
		"Server=db;Password=" + secret + ";",
		"Authorization: Token " + secret,
		"Authorization: ApiKey " + secret,
		"Authorization: Custom " + secret,
		"Authorization: " + secret,
		"Proxy-Authorization: Basic " + secret,
		"x-api-key: " + secret,
		`-H "X-API-Key: ` + secret + `"`,
		`{"Authorization":"Bearer ` + secret + `"}`,
		"map[Authorization:[Bearer " + secret + "]]",
		`Authorization: Digest username="bob", response="` + secret + `"`,
		`"private_key": "` + sampleKeyBegin + `\n` + secret + `\n-----END PRIVATE KEY-----\n",`,
		sampleSSHBegin + "\nb3BlbnNzaC1rZXktdjEA" + secret + "\n" + secret, // unterminated
		"log: " + sampleKeyBegin + "\nlog: MIIEowIBAAKCAQEA" + secret + "\nother line\nlog: AAAAAAAAAAAA" + secret + "\nlog: -----END PRIVATE KEY-----",
	} {
		out := string(redactBody([]byte(in + "\n")))
		if strings.Contains(out, secret) {
			t.Errorf("leak: %q -> %q", in, out)
		}
		if strings.Count(out, "\n") != strings.Count(in, "\n")+1 {
			t.Errorf("line count changed: %q -> %q", in, out)
		}
	}
}

func TestRedactBodyKeepsOrdinaryText(t *testing.T) {
	for _, in := range []string{
		"token: expected identifier",
		"syntax error: unexpected token: }",
		"password field is required",
		"password: required",
		"Password: ",
		"token := next()",
		"token := p.lexer.Next",
		"token, err = parse(input)",
		"if token == nil {",
		"secret := os.Getenv(\"SECRET\")",
		"apiKey = cfg.APIKey",
		"self.password = password",
		"f(token=token)",
		"  token: string;",
		"	Token:   tokens[0],",
		`fmt.Printf("token: " + name)`,
		`log.Printf("password: %s", p)`,
		"max_tokens=4096",
		"token_count: 1523441",
		"TOKEN_FILE=/var/run/token",
		"PWD=/home/user/project",
		"PASSWORD=$DB_PASSWORD",
		"password: ********",
		"  secretName: tls-cert",
		"  DB_PASSWORD:  <set to the key 'password' in secret 'db'>",
		"secret::Manager::new()",
		"Authorization failed for user bob",
		"authorization: denied for user bob",
		"Authorization: Bearer ${TOKEN}",
		"Authorization: Basic authentication is required",
		`req.Header.Set("Authorization", "Bearer "+token)`,
		fmt.Sprintf("if strings.HasPrefix(s, %q) {\n\treturn\n}", sampleRSABegin),
		"-----BEGIN CERTIFICATE-----\nMIIBszCCAVmgAwIBAgIUq1X7mN0pQz\n-----END CERTIFICATE-----",
	} {
		if out := string(redactBody([]byte(in))); out != in {
			t.Errorf("altered: %q -> %q", in, out)
		}
	}
}

func TestRedactArgs(t *testing.T) {
	got := redactArgs([]string{
		"cmd", "--password", secret, "--token=" + secret, "-H", "Authorization: Basic " + secret,
		"--header=X-Api-Key: " + secret, "PASSWORD=two words " + secret, "--password-stdin", "file",
	})
	want := []string{
		"cmd", "--password", redacted, "--token=" + redacted, "-H", "Authorization: Basic " + redacted,
		"--header=X-Api-Key: " + redacted, "PASSWORD=" + redacted, "--password-stdin", "file",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestSaveRejectsRedactionGrowthPastLimit(t *testing.T) {
	body := bytes.Repeat([]byte("PASSWORD=abcd\n"), MaxBytes/14)
	if _, err := (Store{Dir: t.TempDir()}).Save(Entry{}, body); err != ErrTooLarge {
		t.Fatalf("got %v", err)
	}
}

func BenchmarkRedactBody10MiB(b *testing.B) {
	for name, line := range map[string]string{
		"plain":    "2024-01-01 INFO request served path=/api/items status=200 in 12ms\n",
		"keywords": "2024-01-01 INFO token: expected key password=required secret field\n",
		"secrets":  "DB_PASSWORD=hunter2hunter2 Authorization: Bearer 9f8a7b6c5d4e3f2a\n",
		"pem":      sampleKeyBegin + "\n",
	} {
		body := []byte(strings.Repeat(line, MaxBytes/len(line)))
		b.Run(fmt.Sprint(name), func(b *testing.B) {
			b.SetBytes(int64(len(body)))
			for b.Loop() {
				redactBody(body)
			}
		})
	}
}
