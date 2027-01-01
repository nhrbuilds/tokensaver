package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/cache"
	"tokensaver/internal/registry"
)

func accessHome(t *testing.T) (registry.Registry, string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r, err := registry.ProjectRegistry(registry.DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	return r, home
}

func TestTrayAccessListAndRevoke(t *testing.T) {
	app := &App{}
	if !app.SupportsTray() {
		t.Skip("no shared server on this platform")
	}
	r, home := accessHome(t)
	var roots []string
	for _, name := range []string{"shop", "blog", "moved"} {
		dir := filepath.Join(home, "work", name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Add(dir); err != nil {
			t.Fatal(err)
		}
		roots = append(roots, dir)
	}
	if err := os.Rename(roots[2], roots[2]+"-new"); err != nil {
		t.Fatal(err)
	}
	// An unreadable record is reported without hiding other grants.
	if err := os.WriteFile(filepath.Join(home, ".tokensaver", "projects", "8765", cache.Key("/bad")+".project"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := app.TrayAccess()
	if err != nil || len(list.Grants) != 3 || list.Invalid != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if g := list.Grants[0]; g.Name != "blog" || g.Missing {
		t.Fatalf("first grant = %+v", g)
	}
	if g := list.Grants[1]; g.Name != "moved" || !g.Missing {
		t.Fatalf("stale grant = %+v", g)
	}
	// Revoke a stale entry and one live folder. The rest stays.
	for _, root := range []string{roots[2], roots[0]} {
		if err := app.RevokeAccess(root); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.RevokeAccess(roots[0]); err == nil || !strings.Contains(err.Error(), "Refresh") {
		t.Fatalf("second revoke = %v", err)
	}
	for _, bad := range []string{"", "relative/path", roots[1] + "\nx"} {
		if err := app.RevokeAccess(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	// Files stay, and the state survives a new registry handle.
	if data, err := os.ReadFile(filepath.Join(roots[0], "keep.txt")); err != nil || string(data) != "shop" {
		t.Fatal("revocation touched folder contents")
	}
	again, err := app.TrayAccess()
	if err != nil || len(again.Grants) != 1 || again.Grants[0].Root != roots[1] {
		t.Fatalf("after revoke = %+v, %v", again, err)
	}
	if _, err := r.BridgeProject(roots[0], true); err == nil {
		t.Fatal("automatic access returned after revocation")
	}
}

// A connection test's temporary registration is not a user grant.
func TestTrayAccessHidesActiveSample(t *testing.T) {
	app := &App{}
	if !app.SupportsTray() {
		t.Skip("no shared server on this platform")
	}
	r, _ := accessHome(t)
	dir, err := os.MkdirTemp("", samplePrefix)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	root, _ := filepath.EvalSymlinks(dir)
	if _, err := r.Add(root); err != nil {
		t.Fatal(err)
	}
	defer r.Discard(root)
	if list, err := app.TrayAccess(); err != nil || len(list.Grants) != 0 {
		t.Fatalf("list = %+v, %v", list, err)
	}
}
