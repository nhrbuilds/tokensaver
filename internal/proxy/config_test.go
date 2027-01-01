package proxy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigValid(t *testing.T) {
	cfg := DefaultConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if cfg.Bind != DefaultBind || cfg.MaxRequestBytes != DefaultMaxRequestBytes {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if len(cfg.Upstreams) != 2 {
		t.Fatalf("got %d upstreams, want 2", len(cfg.Upstreams))
	}
	openaiPaths := cfg.Upstreams["openai"].AllowedPaths
	if len(openaiPaths) != 2 || openaiPaths[0] != "/v1/chat/completions" || openaiPaths[1] != "/v1/responses" {
		t.Fatalf("default openai paths %v, want chat completions and responses", openaiPaths)
	}
}

func TestLoadConfigStrictAndDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "proxy.toml")
	if err := os.WriteFile(path, []byte("bind = \"127.0.0.1:0\"\nmax_request_bytes = 1024\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Bind != "127.0.0.1:0" || cfg.MaxRequestBytes != 1024 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if len(cfg.Upstreams) != 2 {
		t.Fatalf("default upstreams were not retained: %+v", cfg.Upstreams)
	}

	if err := os.WriteFile(path, []byte("unknown = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("expected unknown TOML key to be rejected")
	}
}

func TestConfigRejectsUnsafeValues(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"non-loopback bind", func(c *Config) { c.Bind = "0.0.0.0:8766" }},
		{"hostname bind", func(c *Config) { c.Bind = "localhost:8766" }},
		{"insecure remote upstream", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.BaseURL = "http://example.com"
			c.Upstreams["anthropic"] = u
		}},
		{"upstream credentials", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.BaseURL = "https://user:pass@example.com"
			c.Upstreams["anthropic"] = u
		}},
		{"upstream path", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.BaseURL = "https://api.anthropic.com/v1"
			c.Upstreams["anthropic"] = u
		}},
		{"path traversal", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.AllowedPaths = []string{"/v1/../admin"}
			c.Upstreams["anthropic"] = u
		}},
		{"encoded path", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.AllowedPaths = []string{"/v1/%2e%2e/admin"}
			c.Upstreams["anthropic"] = u
		}},
		{"unsupported method", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.Methods = []string{"DELETE"}
			c.Upstreams["anthropic"] = u
		}},
		{"ambiguous routes", func(c *Config) {
			c.Upstreams["other"] = c.Upstreams["anthropic"]
		}},
		{"admin exact path", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.AllowedPaths = []string{"/stats"}
			c.Upstreams["anthropic"] = u
		}},
		{"admin prefix path", func(c *Config) {
			u := c.Upstreams["anthropic"]
			u.AllowedPaths = []string{"/"}
			c.Upstreams["anthropic"] = u
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := DefaultConfig()
			tt.mutate(&cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestExplicitMissingConfig(t *testing.T) {
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "missing.toml")); err == nil {
		t.Fatal("explicit missing config ignored")
	}
}
