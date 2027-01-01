package analytics

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tokensaver/internal/cache"
)

// Effectiveness is the whole-period effectiveness report. Byte-derived token
// estimates are separated from measured counts (failures, repeats, recoveries)
// and never presented as provider billing data.
type Effectiveness struct {
	Scope              string  `json:"scope"`
	Date               string  `json:"date"`
	Period             string  `json:"period"`
	Label              string  `json:"label"`
	Calls              int64   `json:"tool_calls"`
	Comparable         int64   `json:"comparable_calls"`
	Successful         int64   `json:"successful_calls"`
	Failed             int64   `json:"failed_calls"`
	Repeated           int64   `json:"repeated_calls"`
	RepeatedSuccessful int64   `json:"repeated_successful_calls"`
	RepeatedFailed     int64   `json:"repeated_failed_calls"`
	Recovered          int64   `json:"recovered_calls"`
	TelemetryCalls     int64   `json:"telemetry_calls"` // see Totals.TelemetryCalls
	Original           int64   `json:"estimated_original_tokens"`
	Returned           int64   `json:"estimated_returned_tokens"`
	Saved              int64   `json:"estimated_saved_tokens"`
	Reduction          float64 `json:"output_reduction_percent"`
	Positive           int64   `json:"calls_positive_savings"`
	PositivePct        float64 `json:"calls_positive_percent"`
	Ninety             int64   `json:"calls_saved_90_plus"`
	NinetyPct          float64 `json:"calls_saved_90_plus_percent"`
	Negative           int64   `json:"calls_negative_savings"`
	NegativePct        float64 `json:"calls_negative_percent"`
	WholeSession       string  `json:"whole_session_savings"`
	Skipped            int     `json:"skipped_records,omitempty"`
}

// Effectiveness computes the plan's effectiveness report for a scope and
// period. Periods are day (today), week (the last 7 days, the default),
// month (the last 30 days) and all. Percentages of the call distribution use
// comparable calls as the denominator.
func (q Query) Effectiveness(dir, root string, now time.Time) (Effectiveness, error) {
	out := Effectiveness{Scope: "global"}
	if q.Date != "" {
		d, err := time.ParseInLocation(time.DateOnly, q.Date, now.Location())
		if err != nil {
			return out, errors.New("use YYYY-MM-DD for date")
		}
		now = d
	}
	period := q.Period
	switch period {
	case "daily", "today":
		period = "day"
	case "weekly":
		period = "week"
	case "monthly":
		period = "month"
	case "":
		period = "week"
	}
	var cutoff time.Time
	switch period {
	case "day":
		cutoff = now.AddDate(0, 0, 0)
		out.Label = "Today"
	case "week":
		cutoff = now.AddDate(0, 0, -6)
		out.Label = "Last 7 days"
	case "month":
		cutoff = now.AddDate(0, 0, -29)
		out.Label = "Last 30 days"
	case "all":
		out.Label = "All time"
	default:
		return out, errors.New("period must be day, week, month or all")
	}
	out.Date, out.Period = now.Format(time.DateOnly), period
	if !q.Global {
		id, err := ProjectID(root)
		if err != nil {
			return out, err
		}
		out.Scope = id
	}
	if err := (cache.Store{Dir: dir}).Check(false); err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	files, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return out, err
	}
	since := ""
	if !cutoff.IsZero() {
		since = cutoff.Format(time.DateOnly)
	}
	var original, returned int64
	for _, f := range files {
		day, ok := strings.CutSuffix(f.Name(), ".jsonl")
		if !ok || !f.Type().IsRegular() || day > out.Date {
			continue
		}
		if since != "" && day < since {
			continue
		}
		err := scan(filepath.Join(dir, f.Name()), func(e Event) {
			if !q.Global && e.Project != out.Scope {
				return
			}
			out.Calls++
			if e.V == TelemetryVersion {
				out.TelemetryCalls++
			}
			if e.Failed {
				out.Failed++
			}
			if e.Repeat {
				out.Repeated++
				if !e.Failed {
					out.RepeatedSuccessful++
				}
			}
			if e.RepeatFailed {
				out.RepeatedFailed++
			}
			if e.Recovered {
				out.Recovered++
			}
			if !e.Comparable {
				return
			}
			out.Comparable++
			original += e.Original
			returned += e.Returned
			// Reuse the impact bucket so a 0-byte to 0-byte result is
			// unchanged, never a 90% saving, and the exact boundary agrees
			// with the --by impact report.
			switch e.impact() {
			case "larger":
				out.Negative++
			case "saved-90-plus":
				out.Positive++
				out.Ninety++
			case "saved-50-to-90", "saved-under-50":
				out.Positive++
			}
		}, &out.Skipped)
		if err != nil {
			return out, err
		}
	}
	out.Successful = out.Calls - out.Failed
	out.Original = int64(math.Round(float64(original) / 4))
	out.Returned = int64(math.Round(float64(returned) / 4))
	out.Saved = int64(math.Round(float64(original-returned) / 4))
	if original > 0 {
		out.Reduction = math.Round(1000*(float64(original-returned)/float64(original))) / 10
	}
	if out.Comparable > 0 {
		pct := func(n int64) float64 { return math.Round(1000*float64(n)/float64(out.Comparable)) / 10 }
		out.PositivePct, out.NinetyPct, out.NegativePct = pct(out.Positive), pct(out.Ninety), pct(out.Negative)
	}
	out.WholeSession = "Unavailable without client usage data"
	return out, nil
}

func commas(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprint(n)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, ",")
	if neg {
		return "-" + out
	}
	return out
}

// Print writes the report. Measured counts and byte-derived estimates are
// kept apart and the estimate caveat is always printed.
func (e Effectiveness) Print(w io.Writer) {
	fmt.Fprintln(w, "TokenSaver Effectiveness")
	fmt.Fprintln(w, e.Label)
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%-28s %9s\n", "Tool calls", commas(e.Calls))
	fmt.Fprintf(w, "%-28s %9s\n", "Comparable calls", commas(e.Comparable))
	fmt.Fprintf(w, "%-28s %9s\n", "Successful calls", commas(e.Successful))
	fmt.Fprintf(w, "%-28s %9s\n", "Failed calls", commas(e.Failed))
	fmt.Fprintf(w, "%-28s %9s\n", "Repeated calls", commas(e.Repeated))
	fmt.Fprintf(w, "%s %9s\n", repeatedSuccessLabel, commas(e.RepeatedSuccessful))
	fmt.Fprintf(w, "%-28s %9s\n", "Repeated identical failures", commas(e.RepeatedFailed))
	fmt.Fprintf(w, "%-28s %9s\n", "Observed follow-up successes", commas(e.Recovered))
	if e.TelemetryCalls < e.Calls {
		fmt.Fprintf(w, "%s Calls with versioned telemetry: %s of %s\n", unknownSplitNote, commas(e.TelemetryCalls), commas(e.Calls))
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Estimated output tokens")
	fmt.Fprintf(w, "%-28s %9s\n", "Original", commas(e.Original))
	fmt.Fprintf(w, "%-28s %9s\n", "Returned", commas(e.Returned))
	fmt.Fprintf(w, "%-28s %9s\n", "Saved", commas(e.Saved))
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%-28s %8.2f%%\n", "Output reduction", e.Reduction)
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%-28s %8.1f%%\n", "Calls with positive savings", e.PositivePct)
	fmt.Fprintf(w, "%-28s %8.1f%%\n", "Calls with 90%+ savings", e.NinetyPct)
	fmt.Fprintf(w, "%-28s %8.1f%%\n", "Calls with negative savings", e.NegativePct)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Whole-session savings")
	fmt.Fprintln(w, e.WholeSession)
	if e.Skipped > 0 {
		fmt.Fprintln(w, "Skipped malformed records:", e.Skipped)
	}
	fmt.Fprintln(w, "~ Output tokens are byte estimates (bytes / 4) for comparable calls only. Tool definitions, prompts, cached or uncached input, reasoning, failed attempts and billing are not measured here.")
}
