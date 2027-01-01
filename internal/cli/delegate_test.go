package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
)

func TestDelegateBinaryAndAnalyticsPrivacy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	root := t.TempDir()
	t.Chdir(root)

	var gotAuth, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "worker answer")
	}))
	defer upstream.Close()
	config := fmt.Sprintf("[workers.test]\nprovider = \"anthropic\"\nbase_url = %q\nmodel = \"test-model\"\napi_key_env = \"TEST_WORKER_KEY\"\ntimeout_seconds = 5\nmax_tokens = 64\n\n[tasks.summary]\nworker = \"test\"\nkind = \"summarize\"\n", upstream.URL)
	configPath := filepath.Join(t.TempDir(), "routes.toml")
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	const marker = "uniquesecretmarker12345"
	if err := os.WriteFile(filepath.Join(root, "input.txt"), []byte(marker), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_WORKER_KEY", "secret")
	output, code := runBinary(t, "delegate", "--config", configPath, "--task", "summary", "--question", "What failed?", "--input", "input.txt")
	if code != 0 || output != "worker answer" {
		t.Fatalf("exit %d output %q", code, output)
	}
	if gotAuth != "Bearer secret" || !strings.Contains(gotBody, marker) || !strings.Contains(gotBody, "What failed?") {
		t.Fatalf("worker request did not preserve input: auth=%q body=%q", gotAuth, gotBody)
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	// Check every stored file, including the desktop's folder-label cache.
	var records string
	err = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		records += string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(records, "delegate") || strings.Contains(records, marker) || strings.Contains(records, "What failed?") {
		t.Fatalf("analytics stored sensitive text: %s", records)
	}
}
