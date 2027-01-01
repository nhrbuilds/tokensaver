package analyze

import (
	"strings"

	"tokensaver/internal/guard"
)

// Repeated generated commits can share their complete metadata and body.
// Only message digits may vary. Keep the entire original commit header
// and its corresponding value for every entry, including leading zeros.
func commitSeries(raw string) string {
	if len(raw) > 2<<20 || !strings.HasPrefix(raw, "commit ") || strings.Contains(raw, "⟦") || strings.Contains(raw, "[shared text]") || sensitiveLog.MatchString(raw) || guard.HasDiagnostic([]byte(raw)) {
		return ""
	}
	records := strings.SplitN(strings.TrimPrefix(raw, "commit "), "\n\ncommit ", 129)
	if len(records) < 4 || len(records) > 128 {
		return ""
	}
	var head, template string
	var out strings.Builder
	for i, record := range records {
		header, record, ok := strings.Cut(record, "\n")
		if !ok || len(header) > 2048 || !gitCommitLine.MatchString("commit "+header) {
			return ""
		}
		metadata, body, ok := strings.Cut(record, "\n\n")
		if !ok || len(body) > 65536 || len(metadata) > 4096 || !strings.HasPrefix(body, "    ") {
			return ""
		}
		if i+1 == len(records) {
			body = strings.TrimSuffix(body, "\n")
		}
		if i == 0 {
			head = metadata
		}
		if metadata != head {
			return ""
		}
		// Only one distinct numeric value per body is eligible. A changing
		// author, date, version, extra trailer or exception breaks the group.
		n := ""
		var b strings.Builder
		for {
			k := strings.IndexAny(body, "0123456789")
			if k < 0 {
				b.WriteString(body)
				break
			}
			end := decimalEnd(body, k)
			if end-k > 9 || n != "" && body[k:end] != n {
				return ""
			}
			n = body[k:end]
			b.WriteString(body[:k])
			b.WriteString(guard.FileNumber)
			body = body[end:]
		}
		if i == 0 {
			template = b.String()
			out.WriteString("[same text after each commit")
			if n != "" {
				out.WriteString(", replace " + guard.FileNumber)
			}
			out.WriteString("]\n")
		}
		if b.String() != template {
			return ""
		}
		if n != "" {
			out.WriteString("N=" + n + " ")
		}
		out.WriteString("commit " + header + "\n")
	}
	out.WriteString("[shared text]\n" + head + "\n\n" + template + "\n")
	view := out.String()
	if !guard.ExactCommits(raw, view) {
		return ""
	}
	return view
}
