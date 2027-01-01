package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/registry"
)

func TestProjectDisplay(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	project := filepath.Join(home, "client-private", "example-app")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	project, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	id, err := analytics.ProjectID(project)
	if err != nil {
		t.Fatal(err)
	}
	app := new(App)
	analytics.Record(project, analytics.Event{Tool: "read"}, time.Now())
	display := app.ProjectDisplay([]string{id})
	if display.Names[id] != "example-app" || len(display.Paths) != 0 {
		t.Fatalf("direct: %+v", display)
	}
	dir, _ := analytics.Directory()
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	event, err := os.ReadFile(files[0])
	if err != nil || strings.Contains(string(event), "example-app") {
		t.Fatal("label leaked into event", err)
	}
	if err := os.Remove(filepath.Join(dir, "labels", id)); err != nil {
		t.Fatal(err)
	}
	r, err := registry.ProjectRegistry(19873)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := r.Add(project)
	if err != nil {
		t.Fatal(err)
	}
	display = app.ProjectDisplay([]string{id})
	if display.Paths[id] != project || len(display.Names) != 0 {
		t.Fatalf("registered: %+v", display)
	}
	data, _ := json.Marshal(display)
	if strings.Contains(string(data), registered.Token) {
		t.Fatal("registration token exposed")
	}
	if len(app.ProjectDisplay([]string{"other"}).Paths) != 0 {
		t.Fatal("unrequested path returned")
	}
	if err := r.Remove(project); err != nil {
		t.Fatal(err)
	}
	if len(app.ProjectDisplay([]string{id}).Paths) != 0 {
		t.Fatal("revoked path retained")
	}
}
