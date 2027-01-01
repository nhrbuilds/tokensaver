package server

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"tokensaver/internal/inspect"
	"tokensaver/internal/lazyre"
)

var (
	helpers          = lazyre.New(`(?i)\b(helpers?|callees?|call chain|functions? (it calls|that|which)|function names? that|what does .+ call)\b`)
	referencesWanted = lazyre.New(`(?i)\b(callers?|called (by|from|in)|calls? to|(that|which) calls?|call sites?|references?|usages?|used|uses|mentions?|where|who calls)\b`)
	outgoing         = lazyre.New(`(?i)\b((which|what) (functions?|helpers?|methods?|routines?) does _ call|(?:helpers?|functions?|methods?|routines?) (?:are )?(?:used|called) by _|what (?:is|gets) called by _)\b`)
	callerDetail     = lazyre.New(`(?i)\b(implementations?|definitions? of|(?:show|include|and|its|the) definitions?|indirect(?:ly)?|transitive(?:ly)?|aliases|inheritance|subclasses|overrides?|callees?|call chain)\b`)
	fileCallers      = lazyre.New(`(?i)\b((?:callers?|calls?|call sites?|uses|usages|references) (?:of|to|for) _|who calls _|where (?:is|are|was|were) _ (?:called|used|referenced)|(?:functions?|methods?|components?|tests?|routines?) (?:(?:that|which|directly) )*(?:call|use|reference)s? _)\b`)
	multiCallers     = lazyre.New(`(?i)\b(?:functions?|methods?|classes?|files?|components?) (?:call|use|reference)s? _\b`)
	behaviorWanted   = lazyre.New(`(?i)\b(_ (?:on|for|with [^_ ]\S*|given)|given|inputs?|outputs?|behaviou?r|when|raises?|throws?|(?:do|does|will|would) .+ return)\b`)
	comparison       = lazyre.New(`(?i)\b(compare|contrast|vs|versus|differ|differences?|implementations?|definitions?|how (?:do|does)|what (?:do|does))\b`)
	implementation   = lazyre.New(`(?i)\b(explain|how does|what does|implementation|definition|fix|refactor|modify|change|optimize)\b`)
)

// selectSymbols classifies explicitly named code. Only pathless questions
// may walk the project. With files, limit the selection to those paths.
func (plan *selection) selectSymbols(task string, tokens, names []string, whole bool) error {
	if len(plan.files) == 0 {
		// Dotted words in a task with a JSON path are fields. Only
		// backtick-qualified names in a pathless task opt into a search
		// for the final identifier across packages and receivers.
		var qualified []string
		for i, token := range tokens {
			word := taskWord(token)
			if strings.HasPrefix(token, "\x60") && dotted.MatchString(word) {
				name := word[strings.LastIndexByte(word, '.')+1:]
				if !codeWord.MatchString(name) {
					return errors.New("invalid qualified identifier")
				}
				qualified = appendDistinct(qualified, []string{name})
				tokens[i] = name
			}
		}
		if len(qualified) > 0 {
			plan.qualified = true
			names = appendDistinct(qualified, names)
		}
		// The explicit binary form also works with ordinary names like
		// "Compare parse and format". Require both declarations below.
		if len(tokens) >= 4 && strings.EqualFold(tokens[0], "compare") &&
			(strings.EqualFold(tokens[2], "and") || strings.EqualFold(tokens[2], "with")) {
			left, right := taskWord(tokens[1]), taskWord(tokens[3])
			if codeWord.MatchString(left) && codeWord.MatchString(right) && left != right {
				names = appendDistinct([]string{left, right}, names)
			}
		}
		if len(names) < 1 || len(names) > 8 {
			return errors.New("name project files or 1–8 code identifiers")
		}
		plan.definitions = implementation.MatchString(task) || plan.qualified && comparison.MatchString(task)
	}
	if len(names) > 0 && (len(plan.files) == 0 || (!whole && len(plan.locations) == 0 && slices.ContainsFunc(plan.files, inspect.SourcePath))) {
		pairs := pairFileSymbols(tokens, plan.files, names)
		// Exclude the requested name itself. A lookup for "helper" alone
		// should not change the direction of the lookup.
		for i, token := range tokens {
			if !(i == 0 && len(names) > 1 && strings.EqualFold(token, "compare")) && slices.Contains(names, taskWord(token)) {
				tokens[i] = "_"
			}
		}
		intent := strings.Join(tokens, " ")
		if len(plan.files) > 0 {
			intent = fileIntent(tokens, plan.files)
		}
		// Disambiguate "functions called by X" before the caller check.
		// Other caller or reference requests still take precedence.
		remainder := outgoing.Regexp().ReplaceAllString(intent, " ")
		if (intent != remainder || helpers.MatchString(intent)) && !referencesWanted.MatchString(remainder) {
			plan.helpers = len(plan.files) == 0
			plan.localHelpers = len(plan.files) != 0
		}
		if len(plan.files) > 0 && len(names) <= 8 && !plan.localHelpers && intent == remainder {
			plan.localCallers = fileCallers.MatchString(intent) && !callerDetail.MatchString(intent)
		}
		if pairs != nil && !plan.localCallers && !plan.localHelpers &&
			!behaviorWanted.MatchString(intent) && !referencesWanted.MatchString(intent) &&
			(comparison.MatchString(intent) || implementation.MatchString(intent)) {
			plan.fileSymbols = pairs
		}
		if len(plan.files) == 0 && len(names) > 1 && !plan.helpers {
			plan.definitions = implementation.MatchString(intent) || comparison.MatchString(intent)
			plan.behavior = plan.definitions && behaviorWanted.MatchString(intent)
			if !plan.definitions && !referencesWanted.MatchString(intent) && !multiCallers.MatchString(intent) {
				return errors.New("specify whether to compare implementations, find references or trace helpers")
			}
		}
	}
	if len(plan.files) == 0 || !whole {
		plan.identifiers = names
	}
	return nil
}

// Remove path qualifiers before looking at the direction of calls. For
// example "functions in helpers.py that call f" asks for callers of f.
func fileIntent(tokens, files []string) string {
	prose := make([]string, 0, len(tokens))
	for _, token := range tokens {
		path := filepath.FromSlash(strings.TrimPrefix(taskWord(token), "./"))
		if slices.Contains(files, path) {
			if len(prose) > 0 && strings.EqualFold(prose[len(prose)-1], "in") {
				prose = prose[:len(prose)-1]
			}
			continue
		}
		prose = append(prose, token)
	}
	return strings.Join(prose, " ")
}

func quotedNames(names []string) []string {
	labels := make([]string, len(names))
	for i, name := range names {
		labels[i] = strconv.Quote(name)
	}
	return labels
}

func appendDistinct(dst, names []string) []string {
	for _, name := range names {
		if !slices.Contains(dst, name) {
			dst = append(dst, name)
		}
	}
	return dst
}

// Restrict pathless scope queries to a single explicitly quoted literal.
// A question naming a source file outside the quotes uses normal selection.
func enclosingQuery(task string) (string, bool) {
	text := strings.TrimSpace(task)
	text = strings.TrimSuffix(strings.TrimSuffix(text, "?"), ".")
	split := strings.IndexAny(text, "\x60\"")
	if split < 0 || split+1 >= len(text) || text[len(text)-1] != text[split] {
		return "", false
	}
	literal := text[split+1 : len(text)-1]
	if strings.IndexByte(literal, text[split]) >= 0 {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(text[:split])) {
	case "show functions containing", "find functions containing", "which functions contain", "find code containing", "show code containing":
		return literal, true
	}
	return "", false
}

// Only split explicit "name in file" or "name from file" requests.
// Never infer an assignment from two lists or from project-wide search.
func pairFileSymbols(tokens, files, names []string) map[string][]string {
	if len(files) < 2 || len(names) < 2 || len(names) > 8 {
		return nil
	}
	pairs := make(map[string][]string)
	assigned := make(map[string]bool)
	for i, token := range tokens {
		path := filepath.FromSlash(strings.TrimPrefix(taskWord(token), "./"))
		if !slices.Contains(files, path) {
			continue
		}
		if i < 2 || !inspect.SourcePath(path) || !(strings.EqualFold(tokens[i-1], "in") || strings.EqualFold(tokens[i-1], "from")) {
			return nil
		}
		name := taskWord(tokens[i-2])
		if !slices.Contains(names, name) {
			return nil
		}
		pairs[path] = appendDistinct(pairs[path], []string{name})
		assigned[name] = true
	}
	if len(assigned) != len(names) || len(pairs) != len(files) {
		return nil
	}
	return pairs
}
