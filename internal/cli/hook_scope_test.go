package cli

import (
	"os/exec"
	"testing"
)

func gitIn(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func checkAllow(t *testing.T, want bool, commands ...string) {
	t.Helper()
	for _, command := range commands {
		for _, agent := range []string{"cursor", "codex"} {
			if hookRewrites(agent, command) != want {
				t.Errorf("%s: approved=%t for %q", agent, !want, command)
			}
		}
	}
}

// git runs programs that a repository's configuration names.
func TestAllowReplyNotForGitThatRunsConfiguredPrograms(t *testing.T) {
	all := []string{"git status", "git diff", "git log -5", "git show"}
	for _, c := range []struct {
		key      string
		commands []string
	}{
		{"diff.external", all[1:]},
		{"diff.x.textconv", all[1:]},
		{"diff.x.command", all[1:]},
		{"core.fsmonitor", all},
		{"filter.x.clean", all[:2]},
		{"core.pager", all},
		{"log.showSignature", all[2:]},
	} {
		isolateHome(t)
		gitIn(t, "init", "-q")
		checkAllow(t, true, all...)
		gitIn(t, "config", c.key, "./ext.sh")
		checkAllow(t, false, c.commands...)
	}
	isolateHome(t)
	gitIn(t, "init", "-q")
	writeTestFile(t, ".git/hooks/post-index-change", "#!/bin/sh\n")
	checkAllow(t, false, "git status")
}
