package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProxyStartRejectsEphemeralDetachedPort(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "proxy.toml")
	config := []byte("bind = \"127.0.0.1:0\"\n\n[upstreams.test]\nprovider = \"anthropic\"\nbase_url = \"https://api.anthropic.com\"\nallowed_paths = [\"/v1/messages\"]\nmethods = [\"POST\"]\n")
	if err := os.WriteFile(path, config, 0600); err != nil {
		t.Fatal(err)
	}
	if err := proxyStart([]string{"--config", path}); err == nil {
		t.Fatal("expected detached ephemeral-port rejection")
	}
}
