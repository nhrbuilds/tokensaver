package server

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"tokensaver/internal/cache"
	"tokensaver/internal/registry"
)

func TestStandaloneRefusesLegacyHomeRegistration(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r, err := registry.NewRegistry("endpoints", 8765)
	if err != nil {
		t.Fatal(err)
	}
	id := cache.Key(home)
	record := append(make([]byte, 32), home...)
	name := filepath.Join(home, ".tokensaver", "endpoints", "8765", id+".project")
	if err := os.WriteFile(name, record, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LocalEndpoint(home, 8765); !errors.Is(err, registry.ErrBroadRoot) {
		t.Fatalf("expected refusal for legacy home endpoint, got %v", err)
	}
	if old, err := r.Read(id); err != nil || old.Root != home {
		t.Fatalf("old registration changed: %v, root %q", err, old.Root)
	}
}
