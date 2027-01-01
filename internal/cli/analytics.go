package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"tokensaver/internal/analytics"
)

func analyticsCLI(args []string) error {
	f := flag.NewFlagSet("tokensaver analytics", flag.ContinueOnError)
	var q analytics.Query
	root := f.String("root", "", "limit to one project directory (default global)")
	global := f.Bool("global", false, "combine all projects (default)")
	f.StringVar(&q.Period, "period", "", "day, week, month, all or summary (default)")
	f.StringVar(&q.Date, "date", "", "local calendar date YYYY-MM-DD for the selected period")
	f.StringVar(&q.By, "by", "", "break down by agent, source, tool, impact, error, filter, project ID, day, week or month")
	asJSON := f.Bool("json", false, "emit machine-readable JSON")
	effectiveness := f.Bool("effectiveness", false, "report measured counts and estimated output token savings (day, week (default 7 days), month (30 days) or all)")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("see tokensaver analytics --help")
	}
	if *global && *root != "" {
		return errors.New("choose --global or --root")
	}
	if *effectiveness && q.By != "" {
		return errors.New("use --effectiveness without --by")
	}
	q.Global = *root == ""
	dir, err := analytics.Directory()
	if err != nil {
		return err
	}
	if *effectiveness {
		e, err := q.Effectiveness(dir, *root, time.Now())
		if err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(os.Stdout).Encode(e)
		}
		if !analytics.Enabled() {
			fmt.Fprintln(os.Stderr, "Analytics collection disabled. Showing historical data.")
		}
		e.Print(os.Stdout)
		return nil
	}
	r, err := q.Report(dir, *root, time.Now(), 0)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(r)
	}
	if !analytics.Enabled() {
		fmt.Fprintln(os.Stderr, "Analytics collection disabled. Showing historical data.")
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	r.Print(w)
	return w.Flush()
}
