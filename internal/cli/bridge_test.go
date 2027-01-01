package cli

import (
	"os"
	"path/filepath"
	"testing"

	"tokensaver/internal/registry"
)

func TestAutomaticBridge(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r, err := registry.ProjectRegistry(registry.DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{home, filepath.Dir(home), os.TempDir()} {
		if _, err := r.BridgeProject(path, true); err == nil {
			t.Fatalf("accepted broad root %s", path)
		}
	}
	root := t.TempDir()
	t.Chdir(root)
	if _, err := r.BridgeProject("", false); err == nil {
		t.Fatal("implicit registration without --auto")
	}
	first, err := r.BridgeProject("", true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.BridgeProject("", true)
	if err != nil || again != first {
		t.Fatal("registration was not reused", err)
	}
	t.Chdir(t.TempDir())
	second, err := r.BridgeProject("", true)
	if err != nil || second.Token == first.Token {
		t.Fatal("expected distinct project", err)
	}
	if err := projectsCommand([]string{"remove", root}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.BridgeProject(root, true); err == nil {
		t.Fatal("automatic bridge undid revocation")
	}
	fresh, err := r.Add(root)
	if err != nil || fresh == first {
		t.Fatal("explicit registration failed", err)
	}
	if e, err := r.BridgeProject(root, true); err != nil || e != fresh {
		t.Fatal("failed to use renewed grant", err)
	}
}
