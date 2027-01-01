package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/guard"
)

// Bound the entire input before splitting. Never silently drop a blank
// question or change the position of a later answer.
func readQuestions(r io.Reader) ([]string, error) {
	const limit = 8 * (8192 + 2)
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, fmt.Errorf("question list exceeds %d bytes", limit)
	}
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n"), "\n")
	if len(lines) > 8 {
		return nil, fmt.Errorf("expected at most eight questions")
	}
	for i, line := range lines {
		if !utf8.ValidString(line) || strings.TrimSpace(line) == "" || strings.ContainsAny(line, "\r\x00") || len(line) > 8192 {
			return nil, fmt.Errorf("question %d must be one nonblank line of at most 8192 bytes", i+1)
		}
	}
	return lines, nil
}

// checkAnswers checks shape and explicitly unresolved slots only. Never
// interpret the reply as code or write a partial response on validation errors.
func checkAnswers(in io.Reader, out io.Writer, count int) error {
	if count < 1 || count > 8 {
		return fmt.Errorf("expected 1–8 answers")
	}
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil {
		return err
	}
	if len(raw) > limit {
		return fmt.Errorf("answer array exceeds 1 MiB")
	}
	if _, err := decodeAnswers(raw, count); err != nil {
		return err
	}
	// Preserve escapes and keep downstream input on
	// one line even when a reply contained indented JSON.
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return err
	}
	compact.WriteByte('\n')
	_, err = compact.WriteTo(out)
	return err
}

func decodeAnswers(raw []byte, count int) ([]*string, error) {
	var answers []*string
	if !guard.ValidJSON(raw) || json.Unmarshal(raw, &answers) != nil || len(answers) != count {
		return nil, fmt.Errorf("expected one UTF-8 JSON array containing %d answer strings", count)
	}
	var missing []int
	for i, value := range answers {
		if value == nil || strings.TrimSpace(*value) == "" || strings.EqualFold(strings.TrimSpace(*value), "UNRESOLVED") {
			missing = append(missing, i+1)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("unresolved answers %v, check the source for these questions", missing)
	}
	return answers, nil
}

type reviewItem struct {
	Answer string   `json:"answer"`
	Quotes []string `json:"quotes"`
}

// checkedReview restores the original question order. Decode keys as tokens
// so repeated fields, including escaped variants, cannot overwrite an answer.
func (q askRequest) checkedReview(raw []byte, evidence [][]string) (string, error) {
	count := len(evidence)
	invalid := fmt.Errorf("expected supporting quotes and one answer per question")
	if count < 1 || count > 8 || count != len(q.tasks) || !guard.ValidJSON(raw) {
		return "", invalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return "", invalid
	}
	fields := make(map[string]json.RawMessage, count*2)
	for d.More() {
		k, err := d.Token()
		name, ok := k.(string)
		if err != nil || !ok || len(name) != 2 || (name[0] != 'q' && name[0] != 'e') || name[1] < '1' || name[1] > '0'+byte(count) {
			return "", invalid
		}
		var value json.RawMessage
		if _, seen := fields[name]; seen || d.Decode(&value) != nil {
			return "", invalid
		}
		fields[name] = value
	}
	if len(fields) != count*2 {
		return "", invalid
	}
	answers := make([]reviewItem, count)
	for i, sections := range evidence {
		var quotes []string
		if json.Unmarshal(fields[fmt.Sprintf("e%d", i+1)], &quotes) != nil || len(quotes) < 1 || len(quotes) > 8 {
			return "", fmt.Errorf("answer %d needs supporting quotes, check the source", i+1)
		}
		for _, quote := range quotes {
			if strings.TrimSpace(quote) == "" || strings.ContainsAny(quote, "\r\n") || !safeAskText(quote) || possibleAskSecret(quote) ||
				!slices.ContainsFunc(sections, func(s string) bool {
					_, body, _ := strings.Cut(strings.TrimLeft(s, "\n"), "\n")
					return strings.Contains(body, quote)
				}) {
				return "", fmt.Errorf("answer %d has an unmatched quote, check the source", i+1)
			}
		}
		var value string
		if json.Unmarshal(fields[fmt.Sprintf("q%d", i+1)], &value) != nil || strings.TrimSpace(value) == "" || strings.EqualFold(strings.TrimSpace(value), "UNRESOLVED") {
			return "", fmt.Errorf("invalid or unresolved answer %d, check the source", i+1)
		}
		if err := q.validateAnswer(i, value); err != nil {
			return "", err
		}
		answers[i] = reviewItem{Answer: value, Quotes: quotes}
	}
	result, err := json.Marshal(answers)
	return string(result), err
}
