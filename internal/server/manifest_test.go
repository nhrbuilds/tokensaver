package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestBrief(t *testing.T) {
	c := autoFixture(t)
	for name, text := range map[string]string{
		"package.json": "{\"dependencies\":{\"@acme/tool\":\"~1.2\"},\"spare\":true}",
		"ci.yml":       "jobs:\n  - run: check\n    env:\n      a b: 'yes'\n  - run: avoid\n",
		"deploy.toml":  "[limits]\nspare=4\nworkers=0x10\n'k.'=false\n",
		"private.yaml": "x: 123\npassword: sample-value-for-unit-test\n",
	} {
		if err := os.WriteFile(filepath.Join(c.Root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for task, want := range map[string]string{
		"package.json#/dependencies/@acme~1tool": "Data only. \"package.json\"\n> \"~1.2\"\n",
		"ci.yml#/jobs/0/env/a%20b":               "Data only. \"ci.yml\":4-4\n>       a b: 'yes'\n",
		"deploy.toml#/limits/workers":            "Data only. \"deploy.toml\":1-1\n> [limits]\nL3-3\n> workers=0x10\n",
		"deploy.toml#/limits/k%2E":               "Data only. \"deploy.toml\":1-1\n> [limits]\nL4-4\n> 'k.'=false\n",
	} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || got != want {
			t.Errorf("%s: %q %v", task, got, err)
		}
	}
	task := "Compare ci.yml#/jobs/0/env/a%20b, deploy.toml#/limits/workers and package.json#/dependencies/@acme~1tool."
	got, err := c.AgentBriefs(t.Context(), []string{task}, "codex")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"0x10", "'yes'", "~1.2", "/jobs/0/env/a b", "/dependencies/@acme~1tool", "/limits/workers"} {
		if !strings.Contains(got, part) {
			t.Errorf("%q missing in %q", part, got)
		}
	}
	if strings.Contains(got, "spare") || strings.Contains(got, "avoid") {
		t.Fatal(got)
	}
	for _, q := range []string{"deploy.toml deploy.toml#/limits/workers", "deploy.toml#/limits/workers deploy.toml", "whole deploy.toml#/limits/workers"} {
		got, err = c.AutoBrief(t.Context(), q, false)
		if err != nil || !strings.Contains(got, "spare=4") {
			t.Fatal(q, got, err)
		}
	}
	for _, q := range []string{
		"ci.yml#jobs", "ci.yml#/jobs/%zz", "ci.yml#/jobs/%0D", "deploy.toml#/limits/k.#",
		"ci.yml#/jobs/0/other", "ci.yml#/jobs/0 ci.yml:3", "package.json#/spare and dependencies.name",
		"private.yaml#/x", "config.json#/dev duplicate.json#/a/b", "config.json#/dev ci.yml#/bad",
		"missing.toml#/x", "config.json#/dev config.json#/api~3",
	} {
		if got, err := c.AutoBrief(t.Context(), q, false); err == nil || got != "" {
			t.Errorf("unexpected success: %s => %q, %v", q, got, err)
		}
	}
	c.Limits.Chars = 30
	if got, err := c.AutoBrief(t.Context(), "deploy.toml#/limits/workers", false); err == nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestManifestIndexedBrief(t *testing.T) {
	c := autoFixture(t)
	text, parts, err := c.IndexedBrief(t.Context(), []string{"config.json#/api/port", "config.json#/dev", "config.json#/api/port"})
	if err != nil || len(parts) != 3 || len(parts[0]) != 1 || parts[0][0] != parts[2][0] || !strings.Contains(parts[1][0], "> false") || strings.Count(text, "12345678901234567890") != 1 || !strings.Contains(text, "For 1, 3") {
		t.Fatal(text, parts, err)
	}
}
