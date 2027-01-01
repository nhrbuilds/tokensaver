package cli

import (
	"encoding/json"
	"testing"

	proxyapi "tokensaver/internal/proxy"
)

func TestProxyServeRejectsSharedSessionState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	data, err := json.Marshal(proxyapi.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defaultPath, err := proxyapi.StatePath()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(sessionConfigEnv, string(data))
	t.Setenv(sessionStatePathEnv, defaultPath)
	t.Setenv(proxyTokenEnv, "a-token-with-enough-entropy")
	if err := proxyServe(nil); err == nil {
		t.Fatal("expected shared state path rejection")
	}
}
