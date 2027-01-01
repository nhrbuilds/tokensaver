package analyze

import "testing"

func TestPlanGitDiff(t *testing.T) {
	for _, c := range []struct {
		name string
		argv []string
		want bool
	}{
		{"diff", []string{"git", "diff"}, true},
		{"diff staged", []string{"git", "diff", "--cached"}, true},
		{"diff paths", []string{"git", "diff", "HEAD~2", "--", "src/"}, true},
		{"diff -C", []string{"git", "-C", "/repo", "diff"}, true},
		{"show", []string{"git", "show"}, true},
		{"show commit", []string{"git", "show", "abc123"}, true},
		{"diff stat declined", []string{"git", "diff", "--stat"}, false},
		{"diff numstat declined", []string{"git", "diff", "--numstat"}, false},
		{"diff name-only declined", []string{"git", "diff", "--name-only"}, false},
		{"diff word-diff declined", []string{"git", "diff", "--word-diff"}, false},
		{"diff check declined", []string{"git", "diff", "--check"}, false},
		{"diff context declined", []string{"git", "diff", "-U9"}, false},
		{"diff unified declined", []string{"git", "diff", "--unified=0"}, false},
		{"show stat declined", []string{"git", "show", "--stat"}, false},
		{"show oneline declined", []string{"git", "show", "--oneline"}, false},
		{"status untouched", []string{"git", "status"}, false},
		{"log untouched", []string{"git", "log"}, false},
		{"not git", []string{"diff", "a", "b"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, ok := planGitDiff(c.argv)
			if ok != c.want {
				t.Fatalf("planGitDiff(%v) = %v, want %v", c.argv, ok, c.want)
			}
		})
	}
}

// A custom format must never be misread: the gate refuses output that does
// not start with the default shape.
func TestReduceGitDiffRefusesCustomFormats(t *testing.T) {
	for _, raw := range []string{
		"sample.txt | 2 +-\n 1 file changed, 1 insertion(+), 1 deletion(-)\n",
		"sample.txt\n",
		"",
	} {
		if res := reduceGitDiff([]byte(raw)); res.Text != "" {
			t.Errorf("%q: expected a refusal, got %q", raw, res.Text)
		}
	}
}
