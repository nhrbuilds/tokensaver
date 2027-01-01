package server

import (
	"fmt"
	"strings"
	"testing"
)

func TestIndependentRecordQuestions(t *testing.T) {
	c := autoFixture(t)
	var rows strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&rows, "INFO job=%04d processed successfully\n", i)
	}
	rows.WriteString("ERROR unable to submit job=0330\n")
	for _, name := range []string{"jobs.log", "queue.log"} {
		putBriefFile(t, c, name, rows.String())
	}
	tasks := []string{"Check job 131 in jobs.log", "Check job 253 in queue.log", "Compare job 322 in jobs.log and queue.log"}
	got, err := c.JSONAnswerBrief(t.Context(), tasks, "claude")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ label, want, other string }{
		{"For 1, 3\nFile \"jobs.log\"", "0131", "0253"},
		{"For 2, 3\nFile \"queue.log\"", "0253", "0131"},
	} {
		_, section, ok := strings.Cut(got, tc.label)
		section, _, _ = strings.Cut(section, "\nFor ")
		if !ok || !strings.Contains(section, "INFO job="+tc.want) || strings.Contains(section, "INFO job="+tc.other) || !strings.Contains(section, "INFO job=0322") || !strings.Contains(section, "ERROR unable to submit job=0330") {
			t.Fatal(tc.label, got)
		}
	}
	// Unstructured questions may refer back to an earlier identifier.
	plain, err := c.AgentBriefs(t.Context(), tasks, "claude")
	if err != nil || strings.Count(plain, "INFO job=0131") != 2 || strings.Count(plain, "INFO job=0253") != 2 {
		t.Fatal(plain, err)
	}
}
