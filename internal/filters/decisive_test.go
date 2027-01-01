package filters

import (
	"fmt"
	"strings"
	"testing"
)

// filler returns n distinct lines that no builtin filter treats as noise.
func filler(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "info %d\n", i)
	}
	return b.String()
}

// A shipped filter must never cap a long output: the decisive line can be at
// the start, the middle or the end, and can be arbitrarily wide.
func TestBuiltinsDoNotCapOrCut(t *testing.T) {
	wide := "x.c:1:1: error TS1: " + strings.Repeat("w", 300) + " END"
	for _, e := range BuiltinRegistry().Entries() {
		in := wide + "\n" + filler(200) + "a.c:2:2: error TS2: middle\n" + filler(200) + "src/a.py:3:3: error TS3: last"
		out := e.ApplyStatus(in, 1)
		for _, want := range []string{wide, "error TS2: middle", "error TS3: last", "info 0\n", "info 199\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s dropped %.40q", e.Name, want)
			}
		}
	}
}

func TestBuiltinsKeepDecisiveLines(t *testing.T) {
	const rsyncTail = "\nsent 100 bytes  received 20 bytes  240.00 bytes/sec\ntotal size is 10  speedup is 0.08"
	cases := []struct {
		name, filter, in string
		want             []string
	}{
		{"rsync dry run", "rsync", "sending incremental file list\ndeleting precious_1.db\na\n" + rsyncTail + " (DRY RUN)",
			[]string{"deleting precious_1.db", "(DRY RUN)"}},
		{"rsync dry run without changes", "rsync", "sending incremental file list\n" + rsyncTail + " (DRY RUN)", []string{"(DRY RUN)"}},
		{"rsync deletion", "rsync", "sending incremental file list\ndeleting old.db\n" + rsyncTail, []string{"deleting old.db"}},
		{"rsync warning", "rsync", "sending incremental file list\nskipping non-regular file \"sock\"\n" + rsyncTail, []string{"skipping non-regular file"}},
		{"brew partial", "brew-install", "Warning: jq 1.7 is already installed\n==> Installing newpkg\n==> Caveats\nyou must run 'newpkg migrate' or data will be lost\n### Important\n",
			[]string{"already installed", "Installing newpkg", "Caveats", "newpkg migrate", "### Important"}},
		{"brew not linked", "brew-install", "Warning: jq 1.7 is already installed, it's just not linked.\nYou can use `brew link jq`.", []string{"not linked", "brew link jq"}},
		{"terraform named unchanged", "terraform-plan", "  # aws_db_instance.unchanged will be destroyed\nPlan: 0 to add, 0 to change, 1 to destroy.",
			[]string{"will be destroyed", "Plan:"}},
		{"dotnet ten warnings", "dotnet-build", "a.cs(1,1): warning CS1: x\nBuild succeeded.\n    10 Warning(s)\n    0 Error(s)\n", []string{"warning CS1", "10 Warning(s)"}},
		{"dotnet extra output", "dotnet-build", "DEPLOY SKIPPED: no credentials\nBuild succeeded.\n    0 Warning(s)\n    0 Error(s)\n", []string{"DEPLOY SKIPPED"}},
		{"swift extra output", "swift-build", "plugin: resources were not copied\nBuild complete! (1.0s)\n", []string{"not copied"}},
		{"make sub-make error", "make", "make[1]: *** [Makefile:3: x] Error 1 (ignored)\nmake[2]: warning: jobserver unavailable\n",
			[]string{"Error 1", "jobserver unavailable"}},
		{"ansible debug message", "ansible-playbook", "ok: [web01] => {\n    \"msg\": \"disk almost full\"\n}\n", []string{"ok: [web01] => {", "disk almost full"}},
		{"ruff full format", "ruff", "F401 [*] `os` imported but unused\n --> a.py:1:8\nwarning: `select` is deprecated\nruff failed\n  Cause: bad config\n",
			[]string{"F401", "a.py:1:8", "deprecated", "Cause: bad config"}},
		{"tsc continuation", "tsc", "a.ts(1,1): error TS2322: Type 'A' is not assignable to type 'B'.\n  Property 'id' is missing in type 'A'.\n",
			[]string{"error TS2322", "Property 'id' is missing"}},
	}
	reg := BuiltinRegistry()
	for _, c := range cases {
		e, ok := reg.Lookup(c.filter)
		if !ok {
			t.Fatalf("no filter %s", c.filter)
		}
		out := e.Apply(c.in)
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: output lost %q:\n%s", c.name, w, out)
			}
		}
	}
}

// The success messages still apply when nothing but boilerplate was printed.
func TestBuiltinShortCircuitsOnBoilerplateOnly(t *testing.T) {
	cases := []struct{ filter, in, want string }{
		{"rsync", "sending incremental file list\n./\n\nsent 100 bytes  received 12 bytes  224.00 bytes/sec\ntotal size is 10  speedup is 0.09\n", "ok (synced)"},
		{"brew-install", "Warning: jq 1.7 is already installed and up-to-date.\nTo reinstall 1.7, run:\n  brew reinstall jq\nWarning: yq 4.0 is already installed and up-to-date.\nTo reinstall 4.0, run:\n  brew reinstall yq\n", "ok (already installed)"},
		{"swift-build", "Building for debugging...\n[1/3] Compiling App main.swift\n[2/3] Linking App\nBuild complete! (1.0s)\n", "ok (build complete)"},
	}
	reg := BuiltinRegistry()
	for _, c := range cases {
		e, _ := reg.Lookup(c.filter)
		if got := e.Apply(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.filter, got, c.want)
		}
	}
}
