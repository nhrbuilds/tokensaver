package inspect

import (
	"context"
	"strings"
	"testing"
)

const primaryChange = "diff --git a/service.go b/service.go\n--- a/service.go\n+++ b/service.go\n@@ -1,2 +1,2 @@\n same\n--- a/fake.go\n+++ b/fake.go\n@@ -7 +7 @@\n-first\n+next\n@@ -21 +21 @@\n-old\n+final\n"
const secondChange = "diff --git a/read me b/read me\nnew file mode 100644\n--- /dev/null\n+++ b/read me\t\n@@ -0,0 +1 @@\n+service.go\n\\ No newline at end of file\n"

func TestDiffFiles(t *testing.T) {
	for _, tc := range []struct{ path, block string }{
		{"read me", secondChange},
		{"read me", strings.ReplaceAll(secondChange, "\n", "\r\n")},
		{"m", "diff --git a/m b/m\nold mode 100644\nnew mode 100755\n"},
		{"空", "diff --git \"a/\\347\\251\\272\" \"b/\\347\\251\\272\"\nnew file mode 100644\nindex 0000000..e69de29\n"},
		{"pre", "diff --git a/pre b/post\nsimilarity index 100%\nrename from pre\nrename to post\n"},
		{"post", "diff --git a/pre b/post\nsimilarity index 100%\ncopy from pre\ncopy to post\n"},
		{"img.png", "diff --git a/img.png b/img.png\nBinary files a/img.png and b/img.png differ\n"},
		{"old", "diff --git a/old b/old\ndeleted file mode 100644\n--- a/old\n+++ /dev/null\n@@ -1 +0,0 @@\n-gone\n"},
	} {
		data := primaryChange + tc.block + primaryChange
		got, err := DiffFiles(t.Context(), []byte(data), []string{tc.path})
		if err != nil || len(got) != 1 || data[got[0].Start:got[0].End] != tc.block || got[0].First != 1+strings.Count(primaryChange, "\n") || got[0].Last != strings.Count(primaryChange+tc.block, "\n") {
			t.Fatal(tc.path, err, got)
		}
	}
	data := []byte(primaryChange + secondChange)
	if r, err := DiffFiles(t.Context(), data, []string{"service.go", "fake.go"}); err == nil || r != nil {
		t.Fatal("hunk text selected as a file header")
	}
	r, err := DiffFiles(t.Context(), data, []string{"service.go"})
	if err != nil || len(r) != 1 || r[0].End != len(primaryChange) {
		t.Fatal(r, err)
	}
	for _, q := range []struct {
		term         string
		count, parts int
	}{{"final", 1, 2}, {"same", 1, 1}, {"@@", 3, 1}} {
		pieces, n, total, err := DiffHunks(t.Context(), data, r[0], q.term)
		if err != nil || n != q.count || total != 3 || len(pieces) != q.parts || pieces[0].Start != 0 {
			t.Fatal(q, pieces, n, total, err)
		}
	}
	if pieces, _, _, err := DiffHunks(t.Context(), data, r[0], "service.go"); err == nil || pieces != nil {
		t.Fatal("file header treated as a hunk")
	}
}

func TestDiffRefusesIncomplete(t *testing.T) {
	for _, tail := range []string{
		"diff --git a/q b/q\n", "diff --cc q\n", "diff --git a/q b/q\nGIT binary patch\n",
		"diff --git a/q b/q\nnew file mode 100644\n",
		"diff --git a/q b/q\nnew mode 100755\n",
		"diff --git a/q b/z\nrename from q\ncopy to z\n",
		strings.Replace(primaryChange, "--- a/service.go", "--- /dev/null", 1),
		strings.TrimSuffix(primaryChange, "+final\n"), primaryChange + "-extra\n",
		strings.Replace(primaryChange, "-1,2", "-1,1", 1),
		strings.Replace(primaryChange, "+1,2", "+1,999999999999999999", 1),
		strings.Replace(primaryChange, "+++ b/service.go", "+++ b/other", 1),
		strings.Replace(primaryChange, "@@ -7", "@@@ -7", 1),
		"diff --git a/old b/new\nrename from old\n",
	} {
		got, err := DiffFiles(t.Context(), []byte(secondChange+tail), []string{"read me"})
		if err == nil || got != nil {
			t.Fatal(tail, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := DiffFiles(ctx, []byte(primaryChange), []string{"service.go"}); got != nil || err == nil {
		t.Fatal("cancelled")
	}
}

func TestDiffScope(t *testing.T) {
	data := []byte(primaryChange + secondChange)
	q := Selection{Matches: []string{"fake.go", "absent"}, Scope: true}
	spans, missing, err := q.Select(t.Context(), "review.patch", data, 200)
	if err != nil || len(spans) != 1 || spans[0].End != len(primaryChange) || len(missing) != 1 || missing[0] != 2 {
		t.Fatal(spans, missing, err)
	}
	if got, _, err := q.Select(t.Context(), "review.patch", data, 2); err == nil || got != nil {
		t.Fatal("partial", got)
	}
}
