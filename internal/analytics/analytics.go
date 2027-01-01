// Package analytics records local tool usage without storing inputs or output text.
package analytics

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/presence"
)

// TelemetryVersion marks events whose retry outcome fields were all
// measured. An event without it says nothing about a field it leaves unset.
const TelemetryVersion = 2

// Event is one top-level invocation, including all reads in a batch.
type Event struct {
	Source string `json:"source,omitempty"`
	Agent  string `json:"agent,omitempty"`
	// V is TelemetryVersion on events whose outcome fields are known: MCP
	// calls measured by the server, and CLI calls, which cannot repeat. It is
	// zero on older events.
	V          int    `json:"v,omitempty"`
	Project    string `json:"p"`
	Tool       string `json:"t"`
	Original   int64  `json:"i,omitempty"`
	Returned   int64  `json:"o,omitempty"`
	Comparable bool   `json:"b,omitempty"`
	SavedCalls int    `json:"s,omitempty"`
	Cache      string `json:"c,omitempty"`
	// Filter names the filter that ran: a filter name, "generic" for the
	// built-in condenser, or empty when output passed through unfiltered.
	Filter string `json:"f,omitempty"`
	Failed bool   `json:"e,omitempty"`
	// Kind is a fixed failure category, never message text. Empty on
	// success, on CLI failures other than a command run through "run", and
	// in records written before categories existed.
	Kind string `json:"k,omitempty"`
	// Repeat marks a call whose tool and arguments match an earlier call
	// in the same MCP session. It need not be wasted work: the files may
	// have changed in between, or the earlier call may have succeeded.
	Repeat bool `json:"r,omitempty"`
	// RepeatFailed marks a failed call whose exact tool and arguments also
	// failed earlier in the same session. Unlike Repeat, a previous success
	// never sets it.
	RepeatFailed bool `json:"rf,omitempty"`
	// Recovered marks an observed successful call that follows a failed call
	// of the same operation in one MCP session. This is an observed follow-up
	// success, not proof that the failure was recovered or the request fixed.
	Recovered bool  `json:"rc,omitempty"`
	Micros    int64 `json:"us,omitempty"`
}

// Failure categories. Only these values are recorded.
const (
	KindArguments = "arguments" // rejected input: unknown op, bad field, schema
	KindNotFound  = "not-found"
	KindDenied    = "denied" // permission or project boundary
	KindBudget    = "budget" // result over the output limits
	KindTimeout   = "timeout"
	KindCanceled  = "canceled"
	KindCommand   = "command" // a shell command failed or was cut
	KindProtocol  = "protocol"
	KindTool      = "tool" // any other tool error
)

// SourceLabel maps only recorded routes. Legacy events may be ambiguous.
func (e Event) SourceLabel() string {
	switch e.Source {
	case "mcp":
		return "MCP"
	case "cli":
		return "CLI"
	case "hook":
		return "Hook"
	case "proxy":
		return "Proxy"
	}
	return "Unknown"
}

// AgentLabel never exposes a raw client identifier in reports.
func (e Event) AgentLabel() string {
	if name := presence.Label(e.Agent); name != "" {
		return name
	}
	return "Unattributed"
}

// failure is the breakdown label for a call.
func (e Event) failure() string {
	switch {
	case !e.Failed:
		return "ok"
	case e.Kind == "":
		return "unknown"
	}
	return e.Kind
}

func ProjectID(root string) (string, error) {
	id, _, err := projectIdentity(root)
	return id, err
}

func projectIdentity(root string) (string, string, error) {
	path, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return cache.Key(path)[:16], path, nil
}

func Directory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".tokensaver", "analytics"), nil
}

func Enabled() bool {
	switch strings.ToLower(os.Getenv("TOKENSAVER_ANALYTICS")) {
	case "off", "false", "0":
		return false
	}
	return true
}

// Append each event in a single write so independent local processes never
// race a read-modify-write of a shared counter.
func Append(dir string, now time.Time, e Event) error {
	if err := (cache.Store{Dir: dir}).Check(true); err != nil {
		return err
	}
	e.Agent = presence.Label(e.Agent)
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, now.Format(time.DateOnly)+".jsonl")
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("invalid analytics file")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Close())
}

type Totals struct {
	Calls      int64 `json:"calls"`
	SavedCalls int64 `json:"estimated_calls_saved"`
	Errors     int64 `json:"errors"`
	Repeats    int64 `json:"repeated_calls"`
	// RepeatedSuccessful and RepeatedFailed separate repeated requests whose
	// outcome was success from repeated identical failures. Older events
	// carry only Repeats.
	RepeatedSuccessful int64 `json:"repeated_successful_calls"`
	RepeatedFailed     int64 `json:"repeated_failed_calls"`
	Recovered          int64 `json:"recovered_calls"`
	// TelemetryCalls counts calls carrying versioned retry telemetry. When
	// it is below Calls, the outcome split and follow-ups of the remaining
	// calls are unknown, so their counts are not complete measurements.
	TelemetryCalls int64   `json:"telemetry_calls"`
	Hits           int64   `json:"cache_hits"`
	Misses         int64   `json:"cache_misses"`
	Compared       int64   `json:"compared_calls"`
	Original       int64   `json:"original_bytes"`
	Returned       int64   `json:"returned_bytes"`
	Tokens         int64   `json:"estimated_tokens_saved"`
	Reduction      float64 `json:"reduction_percent"`
	Micros         int64   `json:"duration_us"`
}

// Add includes a call, rounding the net savings once across the whole group.
func (t *Totals) Add(e Event) {
	t.Calls++
	t.Micros += e.Micros
	if e.V == TelemetryVersion {
		t.TelemetryCalls++
	}
	if e.Repeat {
		t.Repeats++
		if !e.Failed {
			t.RepeatedSuccessful++
		}
	}
	if e.RepeatFailed {
		t.RepeatedFailed++
	}
	if e.Recovered {
		t.Recovered++
	}
	if e.Failed {
		t.Errors++
	} else {
		t.SavedCalls += int64(e.SavedCalls)
	}
	switch e.Cache {
	case "hit":
		t.Hits++
	case "miss", "bypass":
		t.Misses++
	}
	if e.Comparable {
		t.Compared++
		t.Original += e.Original
		t.Returned += e.Returned
		delta := float64(t.Original - t.Returned)
		t.Tokens = int64(math.Round(delta / 4))
		if t.Original > 0 {
			t.Reduction = math.Round(1000*delta/float64(t.Original)) / 10
		}
	}
}

// Bucket each comparable call before summing sizes. Integer division keeps
// boundary cases exact without multiplying potentially large byte counts.
func (e Event) impact() string {
	switch {
	case !e.Comparable:
		return "unmeasured"
	case e.Returned > e.Original:
		return "larger"
	case e.Returned == e.Original:
		return "unchanged"
	case e.Returned <= e.Original/10:
		return "saved-90-plus"
	case e.Returned <= e.Original/2:
		return "saved-50-to-90"
	default:
		return "saved-under-50"
	}
}

type Query struct {
	Period string `json:"period,omitempty" jsonschema:"summary (today/week/month/all), day, week, month or all"`
	Date   string `json:"date,omitempty" jsonschema:"Local YYYY-MM-DD for day, Monday week or month"`
	By     string `json:"by,omitempty" jsonschema:"Optional breakdown by agent, source, tool, impact, error, filter, day, week or month"`
	Global bool   `json:"global,omitempty" jsonschema:"Combine all projects without revealing paths"`
}
type Row struct {
	Label string `json:"label"`
	Totals
}
type Report struct {
	Scope     string `json:"scope"`
	Date      string `json:"date"`
	Period    string `json:"period"`
	By        string `json:"by,omitempty"`
	Rows      []Row  `json:"rows"`
	Skipped   int    `json:"skipped_records,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

func monday(t time.Time) string {
	return t.AddDate(0, 0, -(int(t.Weekday())+6)%7).Format(time.DateOnly)
}

func (q Query) Report(dir, root string, now time.Time, limit int) (Report, error) {
	var out Report
	if q.Date != "" {
		d, err := time.ParseInLocation(time.DateOnly, q.Date, now.Location())
		if err != nil {
			return out, errors.New("use YYYY-MM-DD for date")
		}
		now = d
	}
	date := now.Format(time.DateOnly)
	if q.Period == "" {
		if q.By == "" {
			q.Period = "summary"
		} else {
			q.Period = "all"
		}
	}
	switch q.Period {
	case "daily", "today":
		q.Period = "day"
	case "weekly":
		q.Period = "week"
	case "monthly":
		q.Period = "month"
	case "day", "week", "month", "all", "summary":
	default:
		return out, errors.New("period must be day, week, month, all or summary")
	}
	switch q.By {
	case "":
	case "agent", "source", "tool", "impact", "error", "filter", "day", "week", "month", "project":
		if q.Period == "summary" {
			return out, errors.New("use a single period with a breakdown")
		}
	default:
		return out, errors.New("invalid breakdown")
	}
	out = Report{Scope: "global", Date: date, Period: q.Period, By: q.By}
	if !q.Global {
		id, err := ProjectID(root)
		if err != nil {
			return out, err
		}
		out.Scope = id
	}
	labels := []string{q.Period}
	if q.Period == "summary" {
		labels = []string{"day", "week", "month", "all"}
	}
	sums := map[string]*Totals{}
	for _, key := range labels {
		sums[key] = &Totals{}
	}
	breakdown := map[string]*Totals{}
	week := monday(now)
	var err error
	out.Skipped, err = ReadDays(dir, func(d time.Time) func(Event) {
		day := d.Format(time.DateOnly)
		wk := monday(d)
		month := day[:7]
		var targets []*Totals
		for _, key := range labels {
			if key == "all" || key == "day" && day == date || key == "week" && wk == week || key == "month" && month == date[:7] {
				targets = append(targets, sums[key])
			}
		}
		if len(targets) == 0 {
			return nil
		}
		return func(e Event) {
			if !q.Global && e.Project != out.Scope {
				return
			}
			for _, t := range targets {
				t.Add(e)
			}
			if q.By == "" {
				return
			}
			var k string
			switch q.By {
			case "agent":
				k = e.AgentLabel()
			case "source":
				k = e.SourceLabel()
			case "day":
				k = day
			case "week":
				k = wk
			case "month":
				k = month
			case "tool":
				k = e.Tool
			case "impact":
				k = e.impact()
			case "error":
				k = e.failure()
			case "filter":
				// Hook-path runs carry the filter name, "generic" or "" for
				// a raw passthrough.
				k = e.Filter
				if k == "" {
					k = "raw"
				}
			case "project":
				k = e.Project
				if k == "" {
					k = "No project"
				}
			}
			if breakdown[k] == nil {
				breakdown[k] = &Totals{}
			}
			breakdown[k].Add(e)
		}
	})
	if err != nil {
		return out, err
	}
	for _, k := range labels {
		out.Rows = append(out.Rows, Row{k, *sums[k]})
	}
	keys := make([]string, 0, len(breakdown))
	for k := range breakdown {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if limit > 0 && len(keys) > limit {
		out.Truncated = true
		keys = keys[len(keys)-limit:]
	}
	for _, k := range keys {
		out.Rows = append(out.Rows, Row{k, *breakdown[k]})
	}
	return out, nil
}

// ReadDays visits the store in date and append order and counts malformed
// records. Dates represent local calendar days parsed at UTC midnight.
// Returning nil for a date skips that file without reading its contents.
func ReadDays(dir string, visitDay func(time.Time) func(Event)) (int, error) {
	if err := (cache.Store{Dir: dir}).Check(false); err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	var skipped int
	for _, f := range files {
		day, ok := strings.CutSuffix(f.Name(), ".jsonl")
		if !ok || !f.Type().IsRegular() {
			continue
		}
		d, err := time.Parse(time.DateOnly, day)
		if err != nil {
			continue
		}
		if visit := visitDay(d); visit != nil {
			if err := scan(filepath.Join(dir, f.Name()), visit, &skipped); err != nil {
				return skipped, err
			}
		}
	}
	return skipped, nil
}

func scan(path string, visit func(Event), skipped *int) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		var e Event
		if json.Unmarshal(s.Bytes(), &e) != nil || (len(e.Project) != 16 && !(e.Source == "proxy" && e.Project == "" && e.Tool == "proxy")) || e.Tool == "" {
			*skipped++
			continue
		}
		visit(e)
	}
	return s.Err()
}

// printRepeats names the repeated calls of each period in a summary, else of
// the report's total. Repeated successes and repeated identical failures are
// named separately, and follow-up successes are labelled as observed rather
// than proven recovery. Periods with calls lacking versioned telemetry state
// for how many calls the split is known.
func (r Report) printRepeats(w io.Writer) {
	rows := r.Rows[:min(len(r.Rows), 1)]
	if r.Period == "summary" {
		rows = r.Rows
	}
	var counts, repeatedOK, repeatedBad, followed, known []string
	for _, t := range rows {
		if t.TelemetryCalls < t.Calls {
			known = append(known, fmt.Sprintf("%s %d of %d", t.Label, t.TelemetryCalls, t.Calls))
		}
		if t.Repeats > 0 {
			counts = append(counts, fmt.Sprintf("%s %d", t.Label, t.Repeats))
		}
		if t.RepeatedSuccessful > 0 {
			repeatedOK = append(repeatedOK, fmt.Sprintf("%s %d", t.Label, t.RepeatedSuccessful))
		}
		if t.RepeatedFailed > 0 {
			repeatedBad = append(repeatedBad, fmt.Sprintf("%s %d", t.Label, t.RepeatedFailed))
		}
		if t.Recovered > 0 {
			followed = append(followed, fmt.Sprintf("%s %d", t.Label, t.Recovered))
		}
	}
	if len(counts) > 0 {
		fmt.Fprintln(w, "Repeated calls (same tool and arguments in one MCP session):", strings.Join(counts, ", "))
	}
	if len(repeatedOK) > 0 {
		fmt.Fprintln(w, repeatedSuccessLabel+":", strings.Join(repeatedOK, ", "))
	}
	if len(repeatedBad) > 0 {
		fmt.Fprintln(w, "Repeated identical failures (an earlier identical call failed):", strings.Join(repeatedBad, ", "))
	}
	if len(followed) > 0 {
		fmt.Fprintln(w, "Observed follow-up success after a failure (a later call of the same operation succeeded; recovery is not proven):", strings.Join(followed, ", "))
	}
	if len(known) > 0 {
		fmt.Fprintln(w, unknownSplitNote, "Calls with versioned telemetry:", strings.Join(known, ", "))
	}
}

// Wording shared by the usage and effectiveness text reports. A repeated
// success states only how the current call ended.
const (
	repeatedSuccessLabel = "Repeated calls that succeeded (the earlier outcome may differ)"
	unknownSplitNote     = "Outcome split and follow-up successes are unknown for calls without versioned telemetry."
)

func (r Report) Print(w io.Writer) {
	fmt.Fprintf(w, "Scope %s   Local date %s   Period %s", r.Scope, r.Date, r.Period)
	if r.By != "" {
		fmt.Fprint(w, "   By ", r.By)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "GROUP\tCALLS\tSAVED CALLS~\tSAVED TOKENS~\tIN B\tOUT B\tREDUCTION\tCOMPARED\tHITS\tMISSES\tERRORS\tTIME ms")
	for _, t := range r.Rows {
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\t%d\t%.1f%%\t%d\t%d\t%d\t%d\t%.1f\n", t.Label, t.Calls, t.SavedCalls, t.Tokens, t.Original, t.Returned, t.Reduction, t.Compared, t.Hits, t.Misses, t.Errors, float64(t.Micros)/1000)
	}
	r.printRepeats(w)
	if r.Skipped > 0 {
		fmt.Fprintln(w, "Skipped malformed records:", r.Skipped)
	}
	if r.Truncated {
		fmt.Fprintln(w, "Showing latest groups only. Totals include all groups.")
	}
	if r.By == "impact" {
		fmt.Fprintln(w, "Impact groups use output bytes per call. 90% belongs to saved-90-plus. Unmeasured calls lack a baseline.")
	}
	fmt.Fprintln(w, "~ Net output bytes saved / 4, compared calls only. Calls saved assume separate reads per batched file. Cache hits avoid work. Session usage and billing are unknown.")
}
