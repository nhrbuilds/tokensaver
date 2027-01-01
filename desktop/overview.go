package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"tokensaver/internal/analytics"
)

type OverviewData struct {
	Revision string           `json:"revision"`
	Scope    string           `json:"scope"`
	Date     string           `json:"date"`
	Period   string           `json:"period"`
	Totals   analytics.Totals `json:"totals"`
	Series   []analytics.Row  `json:"series"`
	Agents   []analytics.Row  `json:"agents"`
	Recent   []Activity       `json:"recent"`
	Skipped  int              `json:"skipped_records"`
}

type Activity struct {
	Source  string `json:"source"`
	Agent   string `json:"agent"`
	Date    string `json:"date"`
	Project string `json:"project"`
	Tool    string `json:"tool"`
	Filter  string `json:"filter"`
	Cache   string `json:"cache"`
	Failed  bool   `json:"failed"`
	analytics.Totals
}

// Overview reads historical usage even when recording is currently disabled.
// An empty root combines projects, identified only by their local hashes.
func (a *App) Overview(root, period string) (OverviewData, error) {
	return a.OverviewForAgent(root, period, "")
}

func (a *App) OverviewForAgent(root, period, agent string) (OverviewData, error) {
	return a.ActivityReport(root, period, agent, "")
}

// ActivityRevision changes on append or local midnight, without scanning history.
func (a *App) ActivityRevision() string {
	dir, err := analytics.Directory()
	if err != nil {
		return ""
	}
	return activityRevision(dir, time.Now())
}

func activityRevision(dir string, now time.Time) string {
	day := now.Format(time.DateOnly)
	info, err := os.Lstat(filepath.Join(dir, day+".jsonl"))
	if err != nil {
		return day
	}
	return fmt.Sprintf("%s/%d/%d", day, info.Size(), info.ModTime().UnixNano())
}

// ActivityReport applies the same filters to the chart, totals and recent rows.
func (a *App) ActivityReport(root, period, agent, source string) (OverviewData, error) {
	dir, err := analytics.Directory()
	if err != nil {
		return OverviewData{}, err
	}
	scope := "global"
	if root != "" {
		project, err := a.Project(root)
		if err != nil {
			return OverviewData{}, err
		}
		scope, err = analytics.ProjectID(project)
		if err != nil {
			return OverviewData{}, err
		}
	}
	return filteredOverview(dir, scope, period, agent, source, time.Now())
}

// Records have a local calendar date and append order, with no time of day.
// Work in calendar dates so clock changes cannot shift the series by a day.
func overview(dir, scope, period string, now time.Time) (OverviewData, error) {
	return overviewForAgent(dir, scope, period, "", now)
}

func overviewForAgent(dir, scope, period, agent string, now time.Time) (OverviewData, error) {
	return filteredOverview(dir, scope, period, agent, "", now)
}

func filteredOverview(dir, scope, period, agent, source string, now time.Time) (OverviewData, error) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	first := today
	switch period {
	case "24h":
	case "7d":
		first = today.AddDate(0, 0, -6)
	case "30d":
		first = today.AddDate(0, 0, -29)
	case "all":
	default:
		return OverviewData{}, errors.New("unsupported overview period")
	}
	out := OverviewData{Revision: activityRevision(dir, now), Scope: scope, Date: today.Format(time.DateOnly), Period: period}
	agents := make(groups)
	days := make(groups)
	// Retain only the last calls while including every call in the aggregates.
	var recent [100]Activity
	skipped, err := analytics.ReadDays(dir, func(day time.Time) func(analytics.Event) {
		if day.After(today) || (period != "all" && day.Before(first)) {
			return nil
		}
		date := day.Format(time.DateOnly)
		return func(e analytics.Event) {
			if scope != "global" && e.Project != scope {
				return
			}
			if source != "" && source != e.SourceLabel() {
				return
			}
			label := e.AgentLabel()
			agents.add(label, e)
			if agent != "" && label != agent {
				return
			}
			if day.Before(first) {
				first = day
			}
			days.add(date, e)
			i := out.Totals.Calls % int64(len(recent))
			recent[i] = Activity{
				Source: e.SourceLabel(), Agent: label, Date: date, Project: e.Project, Tool: e.Tool,
				Filter: e.Filter, Cache: e.Cache, Failed: e.Failed,
			}
			recent[i].Add(e)
			out.Totals.Add(e)
		}
	})
	if err != nil {
		return OverviewData{}, err
	}
	out.Skipped = skipped
	out.Agents = agents.rows()
	n := min(out.Totals.Calls, int64(len(recent)))
	out.Recent = make([]Activity, n)
	for i := range n {
		out.Recent[i] = recent[(out.Totals.Calls-1-i)%int64(len(recent))]
	}
	for day := first; !day.After(today); day = day.AddDate(0, 0, 1) {
		label := day.Format(time.DateOnly)
		out.Series = append(out.Series, analytics.Row{Label: label, Totals: days[label]})
	}
	return out, nil
}

type groups map[string]analytics.Totals

func (g groups) add(label string, e analytics.Event) {
	total := g[label]
	total.Add(e)
	g[label] = total
}

func (g groups) rows() []analytics.Row {
	rows := make([]analytics.Row, 0, len(g))
	for label, total := range g {
		rows = append(rows, analytics.Row{Label: label, Totals: total})
	}
	slices.SortFunc(rows, func(a, b analytics.Row) int {
		if a.Calls != b.Calls {
			return cmp.Compare(b.Calls, a.Calls)
		}
		return cmp.Compare(a.Label, b.Label)
	})
	return rows
}
