package version

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The shell installer must preserve an existing installation on failed
// upgrades and leave local state untouched when removed.
func TestInstallerLifecycle(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("installer targets Linux and macOS")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl unavailable")
	}
	home := t.TempDir()
	prefix := filepath.Join(home, "test prefix")
	binary := filepath.Join(prefix, "bin", "tokensaver")
	data := filepath.Join(home, ".tokensaver", "keep")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0700); err != nil {
			t.Fatal(err)
		}
	}
	requireContent := func(path, want string) {
		t.Helper()
		if b, err := os.ReadFile(path); err != nil || string(b) != want {
			t.Fatalf("%s: %q, %v", path, b, err)
		}
	}
	write(data, "private")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		version := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/v"), "/", 2)[0]
		body := "binary " + version
		if strings.HasSuffix(r.URL.Path, ".sha256") {
			if version == "bad" {
				body = "wrong"
			}
			fmt.Fprintf(w, "%x  package\n", sha256.Sum256([]byte(body)))
			return
		}
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	run := func(arg string, success bool) {
		t.Helper()
		cmd := exec.Command("sh", "../../scripts/install.sh", arg)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home,
			"TOKENSAVER_RELEASE_BASE_URL=" + server.URL, "TOKENSAVER_PREFIX=" + prefix}
		if out, err := cmd.CombinedOutput(); (err == nil) != success {
			t.Fatalf("installer %s: %v\n%s", arg, err, out)
		}
		requireContent(data, "private")
	}
	run("0.9.0", true)
	requireContent(binary, "binary 0.9.0")
	run("bad", false)
	requireContent(binary, "binary 0.9.0")
	run(Version, true)
	requireContent(binary, "binary "+Version)
	run("uninstall", true)
	if _, err := os.Stat(binary); !os.IsNotExist(err) {
		t.Fatalf("binary still present: %v", err)
	}
	run("uninstall", true)
	write(binary, "#!/bin/sh\ntouch \"$HOME/ran\"\n")
	run(Version, false)
	run("uninstall", false)
	requireContent(binary, "#!/bin/sh\ntouch \"$HOME/ran\"\n")
	if _, err := os.Stat(filepath.Join(home, "ran")); !os.IsNotExist(err) {
		t.Fatal("unmanaged executable was run")
	}
	if err := os.Remove(binary); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(data, binary); err != nil {
		t.Fatal(err)
	}
	run(Version, false)
	run("uninstall", false)
}
