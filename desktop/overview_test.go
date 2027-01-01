package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/analytics"
)

func TestOverviewMatchesLocalAnalytics(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	project := filepath.Join(home, "private project")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	id, err := analytics.ProjectID(project)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	app := new(App)
	empty, err := app.Overview("", "7d")
	if err != nil || empty.Totals.Calls != 0 || len(empty.Series) != 7 || empty.Recent == nil || empty.Agents == nil {
		t.Fatal(empty, err)
	}
	for _, event := range []analytics.Event{
		{Project: id, Tool: "read", Original: 10, Returned: 8, Comparable: true, Cache: "hit", SavedCalls: 3},
		{Project: id, Tool: "read", Original: 10, Returned: 16, Comparable: true, Cache: "miss"},
		{Project: id, Tool: "run", Original: 2048, Failed: true, Filter: "generic", SavedCalls: 4, Micros: 300},
		{Project: "0123456789abcdef", Tool: "brief"},
	} {
		if err := analytics.Append(dir, time.Now(), event); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	got, err := app.Overview(project, "all")
	if err != nil {
		t.Fatal(err)
	}
	report, err := (analytics.Query{Period: "all"}).Report(dir, project, time.Now(), 0)
	if err != nil || got.Scope != id || got.Totals != report.Rows[0].Totals || got.Totals.Tokens != -1 || got.Totals.SavedCalls != 3 {
		t.Fatal(got, report, err)
	}
	if len(got.Recent) != 3 || !got.Recent[0].Failed || got.Recent[0].Filter != "generic" || got.Recent[2].Hits != 1 {
		t.Fatal(got.Recent)
	}
	for _, event := range got.Recent {
		if event.Project != id {
			t.Fatal("folder filter returned an unrelated call", event)
		}
	}
	data, err := json.Marshal(got)
	if err != nil || strings.Contains(string(data), "private project") || !strings.Contains(string(data), `"estimated_tokens_saved":-1`) {
		t.Fatal(string(data), err)
	}
	global, err := app.Overview("", "all")
	if err != nil || global.Scope != "global" || global.Totals.Calls != 4 || len(global.Recent) != 4 || global.Recent[0].Tool != "brief" {
		t.Fatal(global, err)
	}
	if _, err = app.Overview(".", "all"); err == nil {
		t.Fatal("accepted a relative project root")
	}
	if _, err = app.Overview("", "unknown"); err == nil {
		t.Fatal("accepted unknown period")
	}
}

func TestOverviewCalendarAndRecentCalls(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	now := time.Date(2026, 1, 1, 0, 15, 0, 0, time.FixedZone("local", 21600))
	for _, offset := range []int{-7, -6, 0, 1} {
		for i := range 55 {
			e := analytics.Event{Project: "0123456789abcdef", Tool: "read", Micros: int64(i)}
			if err := analytics.Append(dir, now.AddDate(0, 0, offset), e); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "2025-12-27.jsonl"), []byte("malformed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	week, err := overview(dir, "global", "7d", now)
	if err != nil || week.Skipped != 1 || week.Totals.Calls != 110 || len(week.Series) != 7 {
		t.Fatal(week.Totals, week.Skipped, err)
	}
	if week.Series[0].Label != "2025-12-26" || week.Series[1].Calls != 0 || week.Series[6].Label != "2026-01-01" {
		t.Fatal(week.Series)
	}
	if len(week.Recent) != 100 || week.Recent[0].Micros != 54 || week.Recent[99].Micros != 10 || week.Recent[99].Date != "2025-12-26" {
		t.Fatal(week.Recent)
	}
	today, err := overview(dir, "global", "24h", now)
	if err != nil || today.Totals.Calls != 55 || len(today.Series) != 1 || today.Skipped != 0 {
		t.Fatal(today.Totals, today.Skipped, err)
	}
	all, err := overview(dir, "global", "all", now)
	if err != nil || all.Totals.Calls != 165 || len(all.Series) != 8 {
		t.Fatal(all.Totals, all.Series, err)
	}
}

func TestOverviewByAgent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "analytics")
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	for i, agent := range []string{"Claude Code", "codex", "", "untrusted-user", "Codex"} {
		e := analytics.Event{Project: "0123456789abcdef", Agent: agent, Tool: "read", Comparable: true, Original: 10, Returned: 16}
		if i == 4 {
			e.Project = "0123456789abcdee"
		}
		if err := analytics.Append(dir, now.AddDate(0, 0, -i), e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := overviewForAgent(dir, "0123456789abcdef", "30d", "Codex", now)
	if err != nil || len(got.Agents) != 3 || got.Agents[0].Label != "Unattributed" || got.Agents[0].Calls != 2 || len(got.Series) != 30 || got.Series[28].Tokens != -2 || got.Totals.Calls != 1 || len(got.Recent) != 1 || got.Recent[0].Agent != "Codex" {
		t.Fatal(got, err)
	}
	empty, err := overviewForAgent(dir, "global", "24h", "Codex", now)
	if err != nil || len(empty.Agents) != 1 || empty.Totals.Calls != 0 || len(empty.Recent) != 0 {
		t.Fatal(empty, err)
	}
}

func TestActivityRoutesAndLegacyHistory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	project := t.TempDir()
	app := new(App)
	before := app.ActivityRevision()
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	id, err := analytics.ProjectID(project)
	if err != nil {
		t.Fatal(err)
	}
	if err = analytics.Append(dir, time.Now(), analytics.Event{Project: id, Tool: "run"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []analytics.Event{
		{Source: "mcp", Agent: "codex-cli", Tool: "read", Original: 20, Returned: 8, Comparable: true},
		{Source: "hook", Agent: "claude", Tool: "run", Original: 4, Returned: 12, Comparable: true},
		{Source: "proxy", Agent: "Codex", Tool: "proxy", Original: 16, Returned: 8, Comparable: true},
		{Source: "proxy", Agent: "anonymous-app", Tool: "proxy"},
	} {
		analytics.Record(project, e, time.Now())
	}
	for _, tc := range []struct {
		root, agent, source string
		calls, tokens       int64
	}{
		{"", "", "", 5, 3}, {"", "Codex", "", 2, 5}, {"", "Codex", "Proxy", 1, 2},
		{"", "Claude Code", "Hook", 1, -2}, {"", "Unattributed", "Unknown", 1, 0},
		{"", "Unattributed", "Proxy", 1, 0}, {project, "", "", 3, 1}, {project, "", "Proxy", 0, 0},
	} {
		data, err := app.ActivityReport(tc.root, "all", tc.agent, tc.source)
		if err != nil || data.Revision == before || data.Totals.Calls != tc.calls || data.Totals.Tokens != tc.tokens || int64(len(data.Recent)) != tc.calls {
			t.Fatalf("%+v: %+v %v", tc, data, err)
		}
		for _, e := range data.Recent {
			if tc.agent != "" && tc.agent != e.Agent || tc.source != "" && tc.source != e.Source {
				t.Fatal(e)
			}
		}
	}
	for _, by := range []string{"source", "agent"} {
		r, err := (analytics.Query{Global: true, By: by}).Report(dir, "", time.Now(), 0)
		if err != nil || r.Skipped != 0 || r.Rows[0].Calls != 5 || r.Rows[0].Tokens != 3 {
			t.Fatal(r, err)
		}
		var sum int64
		for _, row := range r.Rows[1:] {
			sum += row.Calls
		}
		if sum != 5 {
			t.Fatal(r)
		}
	}
}
