package filters

import (
	"strings"
	"testing"
)

func TestBuildAndCheckCommandDecisions(t *testing.T) {
	r := BuiltinRegistry()
	for command, want := range map[string]bool{
		"next build":                     true,
		"npx next build --debug":         true,
		"playwright test":                true,
		"npx playwright test -g receipt": true,
		"next dev":                       false,
		"next start":                     false,
		"playwright test --ui":           false,
		"playwright test --ui-port=0":    false,
		"npx playwright test --debug":    false,
		"playwright codegen":             false,
		"playwright show-report":         false,
		"npm run build":                  false,
		"uv sync":                        false,
		"cat build.log":                  false,
		"curl https://example.com":       false,
		"env":                            false,
		"git commit -m \"next build\"":   false,
		"git push":                       false,
	} {
		if got := r.Decide(strings.Fields(command)).Wrap; got != want {
			t.Errorf("Decide(%q).Wrap = %v, want %v", command, got, want)
		}
	}
}
