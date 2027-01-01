package analyze

import (
	"errors"
	"io"
	"os"
	"strings"
	"tokensaver/internal/guard"
)

// ReadReport caps the structured input independently of stdout and stderr.
// Never decode a partial document, even when the file grows during the read.
func ReadReport(path string) ([]byte, error) {
	const limit = 10 << 20
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("tokensaver: report unavailable, showing console output")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("tokensaver: invalid report or over 10 MiB, showing console output")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit {
		return nil, errors.New("tokensaver: report incomplete or over 10 MiB, showing console output")
	}
	return b, nil
}

// A report file is a machine document that is deleted with the run, so both
// the run command and the MCP server treat it and the console text as one
// output.

// ReportSource is what the recall entry of a report-file run keeps.
func ReportSource(report, console []byte) string {
	out := strings.TrimSuffix(string(report), "\n") + "\n"
	return out + string(console)
}

// ReportView is the answer when no recall hint can be given: every finding
// unfolded, what the command printed, and for a failed command the exit line.
func ReportView(res Result, console, exit string, code int) string {
	out := res.Complete
	if out == "" {
		out = res.Text
	}
	if rest := strings.TrimSpace(console); rest != "" {
		out += "\n" + rest
	}
	if code != 0 {
		out += exit
	}
	return out
}

// ReportSummary keeps console-only diagnostics alongside a parsed report. Banners
// and unrelated progress lines still stay out of the summary.
func ReportSummary(res Result, console []byte) string {
	text := res.Text
	if missing := guard.Missing(console, []byte(text)); len(missing) > 0 {
		text += "\n" + strings.Join(missing, "\n")
	}
	return text
}
