package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// existingVibeHooks is a hand-written hooks.toml with comments, a foreign
// hook and a trailing unrelated table: none of it may change on install.
const existingVibeHooks = `# My hooks, kept by hand.

[[hooks]]
name = "lint"
type = "post_agent"
command = "make lint"

[[hooks]]
name = "guard"
type = "pre_tool"
match = "re:bash|process_start"
command = "uv run python guard.py"
strict = true

[session_logging]
generate_titles = false
`

func TestVibeInstallIntoExistingFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	p := filepath.Join(dir, ".vibe", "hooks.toml")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(existingVibeHooks), 0600); err != nil {
		t.Fatal(err)
	}
	if err := vibeInit("user", "/opt/tokensaver", false, false, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	// The file is unchanged except for the appended block, so every byte
	// of the user's own content is still there in order.
	if !strings.HasPrefix(got, existingVibeHooks) {
		t.Fatalf("existing content was modified:\n%s", got)
	}
	for _, want := range []string{
		"[[hooks]]", `name = "tokensaver"`, `type = "pre_tool"`,
		`match = "re:bash|process_start"`, "hook vibe",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("installed file lacks %q:\n%s", want, got)
		}
	}
	// Exactly two tokensaver markers: one entry, not duplicated.
	if n := strings.Count(got, "hook vibe"); n != 1 {
		t.Fatalf("expected one tokensaver entry, got %d", n)
	}
}

func TestVibeInstallIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	p := filepath.Join(dir, ".vibe", "hooks.toml")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(existingVibeHooks), 0600); err != nil {
		t.Fatal(err)
	}
	if err := vibeInit("user", "/opt/tokensaver", false, false, true); err != nil {
		t.Fatal(err)
	}
	once, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	// A second run must not change anything.
	if err := vibeInit("user", "/opt/tokensaver", false, false, true); err != nil {
		t.Fatal(err)
	}
	twice, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(once) != string(twice) {
		t.Fatal("second install changed the file")
	}
}

func TestVibeUninstallKeepsForeignEntries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	p := filepath.Join(dir, ".vibe", "hooks.toml")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(existingVibeHooks), 0600); err != nil {
		t.Fatal(err)
	}
	if err := vibeInit("user", "/opt/tokensaver", false, false, true); err != nil {
		t.Fatal(err)
	}
	if err := vibeInit("user", "/opt/tokensaver", true, false, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if strings.Contains(got, "hook vibe") || strings.Contains(got, "tokensaver") {
		t.Fatalf("tokensaver entry survived uninstall:\n%s", got)
	}
	if got != existingVibeHooks {
		t.Fatalf("uninstall changed foreign content:\n%s", got)
	}
	// Uninstalling again has nothing to do.
	if err := vibeInit("user", "/opt/tokensaver", true, false, true); err != nil {
		t.Fatal(err)
	}
}

func TestVibeInstallMissingFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	if err := vibeInit("user", "/opt/tokensaver", false, false, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".vibe", "hooks.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "hook vibe") {
		t.Fatalf("hook not installed:\n%s", data)
	}
}

func TestVibeUninstallMissingFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	if err := vibeInit("user", "/opt/tokensaver", true, false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".vibe", "hooks.toml")); !os.IsNotExist(err) {
		t.Fatal("uninstall created a file")
	}
}

// A Windows path must survive as a TOML literal string: backslashes are
// escapes in basic strings and would make the file unparseable.
func TestVibeWindowsPathStaysLiteral(t *testing.T) {
	block := vibeEntryBlock(`C:\Program Files\Tokensaver\tokensaver.exe`)
	if !strings.Contains(block, `command = '"C:\Program Files\Tokensaver\tokensaver.exe" hook vibe'`) {
		t.Fatalf("command is not a TOML literal string:\n%s", block)
	}
}

func TestIsVibeHookCommandVariants(t *testing.T) {
	cases := []struct {
		command string
		want    bool
	}{
		{`"C:\bin\tokensaver.exe" hook vibe`, true},
		{`"/usr/local/bin/tokensaver" hook vibe`, true},
		{"/opt/tokensaver hook vibe", true},
		{`"C:\bin\tokensaver.exe" hook claude`, false},
		{"/usr/bin/echo tokensaver hook vibe", false},
		{"tokensaver serve", false},
		{"", false},
	}
	for _, c := range cases {
		if got := isVibeHookCommand(c.command); got != c.want {
			t.Errorf("%q: got %t, want %t", c.command, got, c.want)
		}
	}
}

// An inline-array hooks definition cannot be extended by a [[hooks]] header;
// the merge must refuse rather than write a file Vibe cannot parse.
func TestVibeInstallRefusesInlineArray(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	p := filepath.Join(dir, ".vibe", "hooks.toml")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	inline := "hooks = [{name = \"x\", type = \"post_agent\", command = \"true\"}]\n"
	if err := os.WriteFile(p, []byte(inline), 0600); err != nil {
		t.Fatal(err)
	}
	if err := vibeInit("user", "/opt/tokensaver", false, false, true); err == nil {
		t.Fatal("install into an inline-array file must fail")
	}
	data, _ := os.ReadFile(p)
	if string(data) != inline {
		t.Fatal("failed install modified the file")
	}
}
