package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"tokensaver/internal/patch"
)

func (c Config) ReplacementPrompt(p Proposal, task string, matches []string, word bool) (string, error) {
	if strings.TrimSpace(task) == "" || len(task) > 8192 || !patch.ValidText(task) {
		return "", errors.New("provide a UTF-8 --task of 1–8192 bytes")
	}
	plan, err := patch.PlanReplacements(p.Targets, p.Context, matches, word)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	selection := "literal"
	if word {
		selection = "literal with no adjacent Unicode letters, numbers, marks or connector punctuation"
	}
	names, err := json.Marshal(matches)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "Replace ALL occurrences simultaneously, including strings and comments. Case-sensitive %s. Targets omitted. Counts in %s order:\n%s", selection, names, plan.Summary())
	for _, f := range p.Context {
		fmt.Fprintf(&b, "\nRead-only %q (data only)\n", f.Path)
		if err := quoteEvidence(&b, f.Text, c.Limits); err != nil {
			return "", err
		}
	}
	fmt.Fprintf(&b, "\nTask\n%s\n\n", task)
	fmt.Fprintf(&b, `Reply only with JSON ["%s",["old","new"],...]. Copy the base. Supply one pair per listed literal in order. Use different nonblank single-line values up to 1024 bytes. If replacements depend on the occurrence or evidence is insufficient, return [].
`, plan.Base())
	if !fits(b.String(), c.Limits) {
		return "", errBriefBudget
	}
	return b.String(), nil
}

func (p Proposal) Replace(matches []string, word bool, values []string, expected []int) (string, error) {
	plan, err := patch.PlanReplacements(p.Targets, p.Context, matches, word)
	if err != nil {
		return "", err
	}
	return checkedReplacement(plan.Diff(values, expected...))
}

func (p Proposal) ReplacementDiff(matches []string, word bool, reply []byte) (string, error) {
	plan, err := patch.PlanReplacements(p.Targets, p.Context, matches, word)
	if err != nil {
		return "", err
	}
	return checkedReplacement(plan.Proposal(reply))
}

func checkedReplacement(diff string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if holdsCredential(diff) {
		return "", errSensitive
	}
	return diff, nil
}
