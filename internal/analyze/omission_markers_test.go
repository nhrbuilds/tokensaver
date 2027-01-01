package analyze

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// changedLines numbers every added and removed line of a unified diff, raw or
// reduced, by walking hunk headers, body lines and omission markers.
func changedLines(diff string) []string {
	var out []string
	var oldAt, newAt int
	inHunk := false
	for _, l := range strings.Split(diff, "\n") {
		var a, b, c, d, n int
		switch {
		case strings.HasPrefix(l, "diff --git "):
			inHunk = false
		case strings.HasPrefix(l, "@@ "):
			if _, err := fmt.Sscanf(l, "@@ -%d,%d +%d,%d @@", &a, &b, &c, &d); err == nil {
				oldAt, newAt, inHunk = a, c, true
			}
		case !inHunk:
		case strings.HasPrefix(l, "… "):
			if _, err := fmt.Sscanf(l, "… %d unchanged lines omitted", &n); err == nil {
				oldAt, newAt = oldAt+n, newAt+n
			}
		case strings.HasPrefix(l, "-"):
			out = append(out, "-"+strconv.Itoa(oldAt)+":"+l[1:])
			oldAt++
		case strings.HasPrefix(l, "+"):
			out = append(out, "+"+strconv.Itoa(newAt)+":"+l[1:])
			newAt++
		case strings.HasPrefix(l, " "):
			oldAt, newAt = oldAt+1, newAt+1
		}
	}
	return out
}

func longContextDiff() string {
	var b strings.Builder
	b.WriteString("diff --git a/pay.py b/pay.py\nindex 1a2b3c4..5d6e7f8 100644\n--- a/pay.py\n+++ b/pay.py\n@@ -30,29 +30,29 @@\n")
	for i := range 14 {
		fmt.Fprintf(&b, "     before_%c = load()\n", 'a'+i)
	}
	b.WriteString("-    rate = 3\n+    rate = 4\n")
	for i := range 14 {
		fmt.Fprintf(&b, "     after_%c = save()\n", 'a'+i)
	}
	return b.String()
}

func TestGitDiffKeepsChangedLineNumbers(t *testing.T) {
	raw := longContextDiff()
	res := reduceGitDiff([]byte(raw))
	got, want := changedLines(res.Text), changedLines(raw)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("changed lines moved: got %q want %q\n%s", got, want, res.Text)
	}
	if n := strings.Count(res.Text, "\n… 12 unchanged lines omitted\n"); n != 2 {
		t.Fatalf("want two markers of 12 lines, got %d:\n%s", n, res.Text)
	}
}

func TestGitDiffPreservesOtherContent(t *testing.T) {
	raw := longContextDiff() + "\\ No newline at end of file\n" +
		"diff --git a/go.sum b/go.sum\n--- a/go.sum\n+++ b/go.sum\n@@ -1,6 +1,7 @@\n" +
		" example.com/a v1\n example.com/b v1\n example.com/c v1\n+example.com/d v1\n example.com/e v1\n example.com/f v1\n example.com/g v1\n"
	res := reduceGitDiff([]byte(raw))
	for _, l := range []string{
		"diff --git a/pay.py b/pay.py", "index 1a2b3c4..5d6e7f8 100644", "--- a/pay.py", "+++ b/pay.py",
		"@@ -30,29 +30,29 @@", "     before_a = load()", "     before_n = load()", "-    rate = 3", "+    rate = 4",
		"     after_a = save()", "     after_n = save()", "\\ No newline at end of file",
	} {
		if !strings.Contains("\n"+res.Text+"\n", "\n"+l+"\n") {
			t.Errorf("lost %q:\n%s", l, res.Text)
		}
	}
	// The generated file's hunk is untouched, context included.
	if tail := raw[strings.Index(raw, "diff --git a/go.sum"):]; !strings.Contains(res.Text+"\n", tail) {
		t.Errorf("generated file changed:\n%s", res.Text)
	}
	for _, unknown := range []string{" pay.py | 2 +-\n", "pay.py\n", "diff -u a b\n@@ -1 +1 @@\n"} {
		if r := reduceGitDiff([]byte(unknown)); r.Text != "" {
			t.Errorf("unknown format claimed: %q", r.Text)
		}
	}
}

func TestGitLogMarksOmittedBody(t *testing.T) {
	res := ReduceForTest("git-log", []byte(gitLogOut))
	// The first body holds two text lines, a blank line and a trailer.
	want := "    Verify proxy and delegation against a live provider\n    [4 lines omitted]\ncommit 192a7b86"
	if !strings.Contains(res.Text, want) {
		t.Fatalf("no counted marker under the subject:\n%s", res.Text)
	}
	if n := strings.Count(res.Text, "lines omitted]"); n != 1 {
		t.Fatalf("a commit without a body needs no marker, got %d:\n%s", n, res.Text)
	}
}

const describeSections = `Name:             api-0
Namespace:        edge
Labels:           app=api
                  tier=web
Status:           Running
Containers:
  api:
    Container ID:  containerd://abc
    Image:         registry.local/api:1
    Args:
      --listen
      --verbose
    Ready:         True
Volumes:
  data:
    Type:  EmptyDir
Events:
  Type    Reason  Age  From     Message
  Normal  Pulled  2m   kubelet  pulled
`

func TestKubectlDescribeMarksOmittedLines(t *testing.T) {
	res := reduceKubectlDescribe([]byte(describeSections))
	want := `Name:             api-0
Namespace:        edge
[2 lines omitted]
Status:           Running
Containers:
  api:
[1 lines omitted]
    Image:         registry.local/api:1
[3 lines omitted]
    Ready:         True
[3 lines omitted]
Events:
  Type    Reason  Age  From     Message
  Normal  Pulled  2m   kubelet  pulled`
	if res.Text != want || !res.Cut {
		t.Fatalf("cut=%v got:\n%s", res.Cut, res.Text)
	}
}

// Kept lines of the header, containers and events survive, in order.
func TestKubectlDescribePreservesKeptLines(t *testing.T) {
	res := reduceKubectlDescribe([]byte(describeSections))
	rest := res.Text + "\n"
	for _, l := range []string{"Name:             api-0", "Namespace:        edge", "Status:           Running", "Containers:", "  api:",
		"    Image:         registry.local/api:1", "    Ready:         True", "Events:", "  Normal  Pulled  2m   kubelet  pulled"} {
		i := strings.Index(rest, l+"\n")
		if i < 0 {
			t.Fatalf("lost %q:\n%s", l, res.Text)
		}
		rest = rest[i+len(l):]
	}
	if r := reduceKubectlDescribe([]byte("error: pods \"x\" not found\n")); r.Text != "" {
		t.Fatalf("unknown format claimed: %q", r.Text)
	}
}

// Property 1 and Property 6 for diffs: changed lines keep their numbers, each
// marker counts exactly the context it replaces, and every header, changed line
// and run end F kept is still present, in order.
//
// Validates: Requirements 2.1, 3.1
func TestPropertyDiffLinePositions(t *testing.T) {
	r := rand.New(rand.NewPCG(21, 31))
	word := func() string {
		b := make([]byte, 1+r.IntN(40))
		for i := range b {
			b[i] = byte('a' + r.IntN(26))
		}
		return string(b)
	}
	for it := range 500 {
		var raw, kept []string
		for f := range 1 + r.IntN(3) {
			name := fmt.Sprintf("src/%s%d.go", word(), f)
			header := []string{"diff --git a/" + name + " b/" + name, "--- a/" + name, "+++ b/" + name}
			raw, kept = append(raw, header...), append(kept, header...)
			at := 1
			for range 1 + r.IntN(3) {
				var body []string
				var before, after int
				for range 1 + r.IntN(6) {
					switch r.IntN(5) {
					case 0:
						body = append(body, "-"+word())
						before++
					case 1:
						body = append(body, "+"+word())
						after++
					case 2: // git never writes this note twice in a row
						if len(body) > 0 && body[len(body)-1][0] == '\\' {
							continue
						}
						body = append(body, "\\ No newline at end of file")
					default:
						n := 1 + r.IntN(12)
						for range n {
							body = append(body, " "+word())
							if r.IntN(10) == 0 {
								body[len(body)-1] = " … 5 unchanged lines omitted"
							}
						}
						before, after = before+n, after+n
					}
				}
				at += r.IntN(100)
				hunk := fmt.Sprintf("@@ -%d,%d +%d,%d @@", at, before, at, after)
				raw, kept = append(raw, hunk), append(kept, hunk)
				raw = append(raw, body...)
				for i, l := range body {
					inner := l[0] == ' ' && i > 0 && i+1 < len(body) && body[i-1][0] == ' ' && body[i+1][0] == ' '
					if !inner {
						kept = append(kept, l)
					}
				}
				at += max(before, after)
			}
		}
		in := strings.Join(raw, "\n") + "\n"
		view := reduceGitDiff([]byte(in)).Text
		if got, want := changedLines(view), changedLines(in); !slices.Equal(got, want) {
			t.Fatalf("iteration %d: changed lines %q want %q\n%s", it, got, want, view)
		}
		lines := strings.Split(view, "\n")
		// Expanding each marker restores the raw line count.
		total := 0
		for _, l := range lines {
			var n int
			if _, err := fmt.Sscanf(l, "… %d unchanged lines omitted", &n); err == nil {
				total += n
			} else {
				total++
			}
		}
		if total != len(raw) {
			t.Fatalf("iteration %d: view accounts for %d of %d lines\n%s", it, total, len(raw), view)
		}
		next := 0
		for _, l := range lines {
			if next < len(kept) && l == kept[next] {
				next++
			}
		}
		if next != len(kept) {
			t.Fatalf("iteration %d: lost %q\n%s", it, kept[next], view)
		}
	}
}
