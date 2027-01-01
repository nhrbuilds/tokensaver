package registry

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"tokensaver/internal/cache"
)

func isolatedHome(t *testing.T) (base, home string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home = filepath.Join(base, "user", "home")
	if err := os.MkdirAll(filepath.Join(home, "work", "app"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return base, home
}

func TestBroadRoot(t *testing.T) {
	base, home := isolatedHome(t)
	link := filepath.Join(base, "home-link")
	if err := os.Symlink(home, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		string(filepath.Separator):          true,
		home:                                true,
		home + string(filepath.Separator):   true,
		filepath.Dir(home):                  true,
		base:                                true,
		resolved:                            true,
		tmp:                                 true,
		filepath.Join(home, "work"):         false,
		filepath.Join(home, "work", "app"):  false,
		filepath.Join(home, "work", ".."):   true,
		filepath.Join(base, "user", "else"): false,
	}
	for path, want := range cases {
		got, err := BroadRoot(path)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("BroadRoot(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestAddRefusesNewBroadRootsButKeepsExisting(t *testing.T) {
	_, home := isolatedHome(t)
	r, err := ProjectRegistry(DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Add(home); !errors.Is(err, ErrBroadRoot) {
		t.Fatalf("Add(home) = %v, want ErrBroadRoot", err)
	}
	project := filepath.Join(home, "work", "app")
	if _, err := r.Add(project); err != nil {
		t.Fatalf("Add(project) = %v", err)
	}
	// A registration written by an older release keeps working.
	record := append(make([]byte, 32), home...)
	record[0] = 1
	if err := os.WriteFile(filepath.Join(r.dir, cache.Key(home)+".project"), record, 0600); err != nil {
		t.Fatal(err)
	}
	if e, err := r.Add(home); err != nil || e.Root != home {
		t.Fatalf("existing broad registration: %+v %v", e, err)
	}
	list, err := r.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %v %v, want 2 entries", list, err)
	}
	if err := r.Remove(home); err != nil {
		t.Fatalf("Remove(home) = %v", err)
	}
	if _, err := r.BridgeProject(home, true); !errors.Is(err, ErrBroadRoot) {
		t.Fatalf("auto bridge of home = %v, want ErrBroadRoot", err)
	}
}

func TestGrantsRevokeRootAndDiscard(t *testing.T) {
	_, home := isolatedHome(t)
	r, err := ProjectRegistry(DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(home, "work", "app")
	gone := filepath.Join(home, "work", "old")
	temp := filepath.Join(home, "work", "sample")
	for _, dir := range []string{gone, temp} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{keep, gone, temp} {
		if _, err := r.Add(dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	// A corrupt record must not hide the valid grants.
	if err := os.WriteFile(filepath.Join(r.dir, cache.Key("/x")+".project"), []byte("short"), 0600); err != nil {
		t.Fatal(err)
	}
	grants, invalid, err := r.Grants()
	if err != nil || invalid != 1 || len(grants) != 3 {
		t.Fatal(grants, invalid, err)
	}
	for _, g := range grants {
		if g.Missing != (g.Root == gone) {
			t.Fatalf("missing flag wrong: %+v", g)
		}
	}
	// Revoking a moved or deleted folder works with its recorded root.
	if err := r.RevokeRoot(gone); err != nil {
		t.Fatal(err)
	}
	if err := r.RevokeRoot(gone); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second revoke = %v", err)
	}
	if _, err := r.BridgeProject(keep, true); err != nil {
		t.Fatalf("unrelated grant lost: %v", err)
	}
	if err := os.MkdirAll(gone, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := r.BridgeProject(gone, true); err == nil {
		t.Fatal("automatic bridge restored a revoked folder")
	}
	// Discard removes a temporary registration without leaving a marker.
	if err := r.Discard(temp); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".project", ".revoked"} {
		if _, err := os.Lstat(filepath.Join(r.dir, cache.Key(temp)+suffix)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s left behind: %v", suffix, err)
		}
	}
	if err := r.Discard(temp); err != nil {
		t.Fatalf("discard not idempotent: %v", err)
	}
	// State persists across a new registry handle, as after a restart.
	again, err := ProjectRegistry(DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	grants, _, _ = again.Grants()
	if len(grants) != 1 || grants[0].Root != keep {
		t.Fatalf("after restart: %+v", grants)
	}
}

func TestRevokeRootRejectsMismatch(t *testing.T) {
	isolatedHome(t)
	r, err := ProjectRegistry(DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RevokeRoot("/not/registered"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
