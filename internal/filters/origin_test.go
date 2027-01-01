package filters

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Guard against restoring any of the 16 retired filter definitions' exact
// regexes or nonempty sample inputs. Store only digests. This catches an
// accidental restore from history, not a port or previously unseen material.
func TestOriginalFilterInputs(t *testing.T) {
	b, err := os.ReadFile("testdata/retired.sha256")
	if err != nil {
		t.Fatal(err)
	}
	retired := map[string]bool{}
	for _, hash := range strings.Fields(string(b)) {
		if len(hash) != 64 || retired[hash] {
			t.Fatal("invalid retirement list")
		}
		retired[hash] = true
	}
	if len(retired) == 0 {
		t.Fatal("empty retirement list")
	}
	check := func(name, field, s string) {
		t.Helper()
		if retired[fmt.Sprintf("%x", sha256.Sum256([]byte(s)))] {
			t.Errorf("%s: %s matches a retired filter. Write a new rule or case from the command's behavior", name, field)
		}
	}
	catalog := builtin()
	if len(catalog.Problems) != 0 {
		t.Fatal(catalog.Problems)
	}
	for _, f := range catalog.Entries {
		check(f.Name, "match_command", f.MatchCommand)
		check(f.Name, "exclude_command", f.ExcludeCommand)
		for _, pattern := range f.StripLinesMatching {
			check(f.Name, "strip_lines_matching", pattern)
		}
		for _, pattern := range f.KeepLinesMatching {
			check(f.Name, "keep_lines_matching", pattern)
		}
		for _, r := range f.Replace {
			check(f.Name, "replace", r.Pattern)
		}
		for _, m := range f.MatchOutput {
			check(f.Name, "match_output", m.Pattern)
			check(f.Name, "unless", m.Unless)
		}
	}
	for _, tc := range catalog.Tests {
		check(tc.Filter, "input", tc.Test.Input)
	}
}

func TestBuiltinCommandBoundaries(t *testing.T) {
	r := BuiltinRegistry()
	for cmd, name := range map[string]string{
		"terraform plan -out demo": "terraform-plan", "make -C src": "make", "shellcheck build.sh": "shellcheck",
		"ps aux": "ps", "df -h": "df", "gcc -c a.c": "gcc", "g++ -Wall item.cc": "gcc", "jq .": "jq", "just test": "just",
		"pre-commit run -a": "pre-commit", "systemctl --user status worker": "systemctl-status", "du -sk .": "du",
		"brew install planner": "brew-install", "dotnet build src": "dotnet-build", "swift build -c release": "swift-build",
		"rsync -a dir/ dest": "rsync", "ansible-playbook site.yml": "ansible-playbook",
	} {
		d := r.Decide(strings.Fields(cmd))
		if d.Filter == nil || d.Filter.Name != name {
			t.Errorf("wrong filter for %s: %s", cmd, d.Reason)
		}
	}
	for _, cmd := range []string{"makefile", "psql", "justified", "g++-wrapper", "terraform planning", "brew installer", "dotnet builder", "swift build-tool", "ansible-playbook-helper", "systemctl restart worker", "pre-commit install", "terraform plan -json", "shellcheck --format=json x", "rsync --dry-run src dst", "gcc -E input.c"} {
		if f := r.Match(cmd); f != nil {
			t.Errorf("%q unexpectedly selected %s", cmd, f.Name)
		}
	}
}
