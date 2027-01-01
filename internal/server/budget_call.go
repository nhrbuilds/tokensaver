package server

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
)

// A result over the budget is answered with a paged call for the same
// selection. Pages obey the caller's limits, so nothing is raised.

const noCoveringCall = "No single call covers this selection."

// maxProbedPages bounds the pages read to check an offer. A page result
// verifies the whole text before it returns the first page, so later pages
// cannot run over the budget.
const maxProbedPages = 64

// overMatches reports the literal search errors that name the budget without
// the budget category.
func overMatches(text string) bool {
	return strings.Contains(text, "matching lines exceed output budget") ||
		strings.Contains(text, "surrounding lines exceed output budget")
}

// overBudget rewrites an over-budget refusal. A composed batch reply holds the
// files that did fit, so it is kept and the offer follows it.
func (p prober) overBudget(text string, a arguments, op string) string {
	var out string
	if op == "batch" && !strings.HasPrefix(text, "batch ") {
		out = strings.TrimSuffix(text, "\n") + "\n"
	} else {
		out = sentence(budgetSummary(text)) + " "
	}
	call := p.pagedCall(a, op)
	if call == nil {
		if op == "read" {
			if offer := p.rangeOffer(a); offer != "" {
				return out + offer
			}
		}
		return out + noCoveringCall
	}
	return out + "For the whole selection use " + string(call) +
		", then repeat it with since set to each page: tag until page end."
}

// budgetAdvice is command-line or narrowing advice that follows a budget
// error. An MCP caller cannot raise limits, and narrowing loses lines.
var budgetAdvice = strings.NewReplacer(
	"; narrow the request or increase --max-lines and --max-chars", "",
	", narrow the selection or raise --max-chars and --max-lines", "",
	", request fewer files or narrow the match", "",
	", request fewer files or raise server limits", "",
	", narrow the match or increase limits", "",
	", increase the character limit", "",
	"; the raw output was kept or the view must be narrowed", "",
	" (try since=page or a narrower path)", "",
	" (try a narrower path or fewer literals)", "",
	" (for paged select retry with since=page)", "",
	" (for paged except retry with since=page)", "",
	" (for paged brief retry with since=page)", "",
	" (for paged related retry with since=page)", "",
	" (for paged pack retry with since=page)", "",
	". "+columnHint, ". name=columns returns excerpts only.",
)

// budgetSummary keeps the opening words of a budget error, which other tools
// match, and drops the advice after them.
func budgetSummary(text string) string {
	rest, whole := strings.CutPrefix(text, "over budget: ")
	if !whole {
		return budgetAdvice.Replace(text)
	}
	if _, count, ok := strings.Cut(rest, "The complete result has "); ok {
		return "over budget: the complete result has " + count
	}
	if strings.Contains(rest, "read one file") {
		return "over budget: the directory listing does not fit"
	}
	return "over budget: the complete result does not fit"
}

// pagedCall returns a verified paged call that covers the whole selection, or
// nil.
func (p prober) pagedCall(sent arguments, op string) json.RawMessage {
	a := arguments{}
	for key, value := range sent {
		if string(value) != "null" && key != "cache" {
			a[key] = value
		}
	}
	if since, _ := a.text("since"); since == "page" || strings.HasPrefix(since, "page:") {
		return nil // already paged
	}
	switch op {
	case "select", "except", "locate", "brief", "related", "pack":
	case "read", "batch":
		if !slices.Contains(p.ops, "select") {
			return nil
		}
		root, err := os.OpenRoot(p.config.Root)
		if err != nil {
			return nil
		}
		defer root.Close()
		f := fixer{root: root, base: p.config.Root, ctx: p.ctx}
		if op == "read" {
			a = f.readSelection(a)
		} else {
			a = f.batchSelection(a)
		}
		if a == nil {
			return nil
		}
	default:
		return nil
	}
	a.set("since", "page")
	first, err := encodeCall(a)
	if err != nil {
		return nil
	}
	next := first
	for range maxProbedPages {
		text, ok := p.probe(next)
		if !ok {
			return nil
		}
		tag, _, _ := strings.Cut(text, "\n")
		if !strings.HasPrefix(tag, "page:") {
			break
		}
		a.set("since", tag)
		if next, err = encodeCall(a); err != nil {
			return nil
		}
	}
	return first
}

// covering is one select entry for a file: its literal with any context, its
// range ending no later than the file, or every line.
func (f fixer) covering(entry arguments) arguments {
	name, ok := entry.text("path")
	if !ok || name == "" {
		return nil
	}
	out := arguments{"path": entry["path"]}
	ranged := entry.has("start_line") || entry.has("end_line")
	if match, _ := entry.text("match"); match != "" {
		if ranged {
			return nil
		}
		out["match"] = entry["match"]
		if entry.has("context") {
			out["context"] = entry["context"]
		}
		return out
	}
	total, ok := f.lines(name)
	if !ok || total == 0 || entry.has("context") {
		return nil
	}
	start, end := 1, total
	if ranged {
		if json.Unmarshal(entry["start_line"], &start) != nil || json.Unmarshal(entry["end_line"], &end) != nil {
			return nil
		}
		end = min(end, total)
	}
	out.set("start_line", start)
	out.set("end_line", end)
	return out
}

var limitKeys = []string{"max_lines", "max_chars"}

func (f fixer) readSelection(a arguments) arguments {
	out := f.covering(a)
	if out == nil {
		return nil
	}
	for _, key := range append(limitKeys, "strip_noise") {
		if a.has(key) {
			out[key] = a[key]
		}
	}
	out.set("op", "select")
	return out
}

// batchSelection turns batch entries into one selection. A limit on one entry
// becomes the limit of each page, so no limit is raised.
func (f fixer) batchSelection(a arguments) arguments {
	var entries []arguments
	if json.Unmarshal(a["files"], &entries) != nil || len(entries) == 0 {
		return nil
	}
	out := arguments{}
	lowest := map[string]int{}
	lower := func(from arguments) {
		for _, key := range limitKeys {
			var n int
			if from.has(key) && json.Unmarshal(from[key], &n) == nil && n > 0 && (lowest[key] == 0 || n < lowest[key]) {
				lowest[key] = n
			}
		}
	}
	lower(a)
	files := make([]arguments, len(entries))
	for i, entry := range entries {
		if files[i] = f.covering(entry); files[i] == nil {
			return nil
		}
		lower(entry)
	}
	for key, n := range lowest {
		out.set(key, n)
	}
	out.set("op", "select")
	out.set("files", files)
	return out
}
