package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ClaudeReadDenied returns a test for paths that Claude Code's Read deny or
// ask rules cover, or nil when there are none. Claude applies those rules to
// file commands it recognizes, which a rewrite would hide from it.
//
// Matching is deliberately wider than Claude's: the rule's anchor is dropped,
// so it applies at any depth, case is ignored, and a pattern using syntax not
// handled here covers every path.
func ClaudeReadDenied() func(path string) bool {
	var patterns []*regexp.Regexp
	for _, f := range claudeSettingsFiles() {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var settings struct {
			Permissions struct {
				Deny []string `json:"deny"`
				Ask  []string `json:"ask"`
			} `json:"permissions"`
		}
		if json.Unmarshal(data, &settings) != nil {
			continue
		}
		for _, rule := range slices.Concat(settings.Permissions.Deny, settings.Permissions.Ask) {
			if rule == "Read" {
				rule = "Read(**)"
			}
			if p, ok := strings.CutPrefix(rule, "Read("); ok && strings.HasSuffix(p, ")") {
				patterns = append(patterns, readPattern(strings.TrimSuffix(p, ")")))
			}
		}
	}
	if len(patterns) == 0 {
		return nil
	}
	return func(path string) bool {
		abs, err := filepath.Abs(path)
		if err != nil {
			return true
		}
		forms := []string{filepath.ToSlash(abs)}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			forms = append(forms, filepath.ToSlash(resolved))
		}
		return slices.ContainsFunc(patterns, func(re *regexp.Regexp) bool {
			return slices.ContainsFunc(forms, re.MatchString)
		})
	}
}

var everyPath = regexp.MustCompile(``)

// readPattern compiles one gitignore-style rule path.
func readPattern(p string) *regexp.Regexp {
	p = strings.TrimSpace(p)
	for {
		trimmed := p
		for _, anchor := range []string{"/", "~/", "./", "../", "**/"} {
			trimmed = strings.TrimPrefix(trimmed, anchor)
		}
		if trimmed == p {
			break
		}
		p = trimmed
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" || p == "*" || p == "**" || strings.ContainsAny(p, `[{\!`) {
		return everyPath
	}
	body := strings.NewReplacer(`/\*\*/`, `/(.*/)?`, `\*\*`, `.*`, `\*`, `[^/]*`, `\?`, `[^/]`).Replace(regexp.QuoteMeta(p))
	re, err := regexp.Compile(`(?i)(^|/)` + body + `(/|$)`)
	if err != nil {
		return everyPath
	}
	return re
}
