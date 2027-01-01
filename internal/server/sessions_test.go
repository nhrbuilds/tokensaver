package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/registry"
)

func TestTrayProjectIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r, err := registry.ProjectRegistry(9500)
	if err != nil {
		t.Fatal(err)
	}
	h := TrayHandler(r)
	call := func(e registry.Endpoint) (int, string) {
		req := httptest.NewRequest("POST", e.URL(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"condense","arguments":{"op":"read","path":"sample"}}}`))
		req.Header.Set("Authorization", "Bearer "+e.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	var projects []registry.Endpoint
	for _, v := range []string{"red", "blue"} {
		root := t.TempDir()
		if err = os.WriteFile(filepath.Join(root, "sample"), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
		e, err := r.Add(root)
		if err != nil {
			t.Fatal(err)
		}
		projects = append(projects, e)
	}
	a, b := projects[0], projects[1]
	if a.URL() != b.URL() || a.Token == b.Token {
		t.Fatal("invalid project routing")
	}
	done := make(chan bool, 20)
	for i := 0; i < 10; i++ {
		for j, v := range []string{"red", "blue"} {
			go func() {
				code, text := call(projects[j])
				done <- code == 200 && strings.Contains(text, `"text":"`+v+`"`)
			}()
		}
	}
	for i := 0; i < 20; i++ {
		if !<-done {
			t.Error("wrong project")
		}
	}
	if err = r.Remove(a.Root); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(a); code != 401 {
		t.Fatal("revoked key accepted")
	}
	if code, _ := call(b); code != 200 {
		t.Fatal("unrelated project revoked")
	}
	next, err := r.Add(a.Root)
	if err != nil || next.Token == a.Token {
		t.Fatal("expected fresh key")
	}
}
