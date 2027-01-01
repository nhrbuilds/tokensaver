package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectScope(t *testing.T) {
	base := t.TempDir()
	home := filepath.Join(base, "home")
	project := filepath.Join(home, "project with spaces")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	app := new(App)
	got, err := app.Project(project)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(project)
	if err != nil || got != want {
		t.Fatalf("resolved path %q, want %q (%v)", got, want, err)
	}
	for _, invalid := range []string{".", home, base, os.TempDir(), filepath.Join(project, "missing")} {
		if _, err := app.Project(invalid); err == nil {
			t.Errorf("unexpected project %q", invalid)
		}
	}
}
