package route

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRouteConfigStrictAndCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routes.toml")
	data := []byte("[workers.test]\nprovider = \"anthropic\"\nbase_url = \"https://api.anthropic.com\"\nmodel = \"test-model\"\napi_key_env = \"TEST_WORKER_KEY\"\n\n[tasks.summary]\nworker = \"test\"\nkind = \"summarize\"\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workers["test"].TimeoutSeconds != 30 || cfg.Workers["test"].MaxTokens != 1024 {
		t.Fatalf("defaults not applied: %+v", cfg.Workers["test"])
	}
	if err := os.WriteFile(path, []byte("unknown = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected unknown key rejection")
	}
}

func TestRouteConfigRequiresCredentialsUnlessBorrowing(t *testing.T) {
	cfg := Config{
		Workers: map[string]Worker{
			"test": {Provider: "anthropic", BaseURL: "https://api.anthropic.com", Model: "test-model"},
		},
		Tasks: map[string]Task{"summary": {Worker: "test", Kind: "summarize"}},
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected missing credential error")
	}
	cfg.AllowCredentialBorrowing = true
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if got, err := cfg.credentialEnv(cfg.Workers["test"]); err != nil || got != "ANTHROPIC_API_KEY" {
		t.Fatalf("credential env %q, %v", got, err)
	}
}
