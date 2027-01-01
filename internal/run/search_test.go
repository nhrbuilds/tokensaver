package run

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func TestNumberedSearchRecall(t *testing.T) {
	if _, err := exec.LookPath("grep"); err != nil {
		t.Skip("grep unavailable")
	}
	t.Chdir(t.TempDir())
	input := strings.Repeat("line\nNEEDLE 1\n", 80) + "NEEDLE ERROR: bad\n"
	const path = "very-long-file-name.txt"
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	o, out, _ := testOptions(t)
	args := []string{"grep", "-nH", "NEEDLE", path}
	raw, err := exec.Command(args[0], args[1:]...).Output()
	if err != nil {
		t.Fatal(err)
	}
	result, err := Command(t.Context(), args, o)
	if err != nil || result.Guarded || !result.Stored || result.Filter != "grep" || result.Original != int64(len(raw)) {
		t.Fatal(result, err)
	}
	hint := fmt.Sprintf("… 81 matches: tokensaver recall %s\n", result.ID)
	view, ok := strings.CutSuffix(out.String(), hint)
	if !ok || !guard.SameSearch(raw, []byte(view)) {
		t.Fatal(out.String())
	}
	if _, body, err := o.Store.Load(result.ID); err != nil || !bytes.Equal(body, raw) {
		t.Fatal("recall mismatch", err)
	}
	o.Store.Dir = ""
	out.Reset()
	if _, err := Command(t.Context(), args, o); err != nil || !bytes.Equal(out.Bytes(), raw) {
		t.Fatal("missing recall must pass through", err)
	}
}
