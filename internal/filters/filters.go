// Package filters applies declarative TOML output filters and decides which
// commands tokensaver may wrap.
package filters

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"tokensaver/internal/lazyre"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// Where a filter came from. Lookup order is project, user, builtin.
const (
	SourceProject = "project"
	SourceUser    = "user"
	SourceBuiltin = "builtin"
)

var namePattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var ansi = lazyre.New("\x1b\\[[0-?]*[ -/]*[@-~]")

// Replace rewrites text before any line stage.
type Replace struct {
	Pattern     string `toml:"pattern"`
	Replacement string `toml:"replacement"`
}

// MatchOutput replaces the whole result with a message when the output
// matches Pattern and does not match Unless.
type MatchOutput struct {
	Pattern string `toml:"pattern"`
	Message string `toml:"message"`
	Unless  string `toml:"unless"`
}

// Filter is a named pipeline applied to the merged output streams.
// Its TOML keys are part of the user and project configuration format.
type Filter struct {
	Description        string        `toml:"description"`
	MatchCommand       string        `toml:"match_command"`
	ExcludeCommand     string        `toml:"exclude_command"`
	StripANSI          bool          `toml:"strip_ansi"`
	StripLinesMatching []string      `toml:"strip_lines_matching"`
	KeepLinesMatching  []string      `toml:"keep_lines_matching"`
	Replace            []Replace     `toml:"replace"`
	MatchOutput        []MatchOutput `toml:"match_output"`
	TruncateLinesAt    int           `toml:"truncate_lines_at"`
	HeadLines          int           `toml:"head_lines"`
	TailLines          int           `toml:"tail_lines"`
	MaxLines           int           `toml:"max_lines"`
	OnEmpty            string        `toml:"on_empty"`

	match        *regexp.Regexp
	exclude      *regexp.Regexp
	strip        []*regexp.Regexp
	keep         []*regexp.Regexp
	replace      []replacement
	shortCircuit []shortCircuit
}

type replacement struct {
	re   *regexp.Regexp
	with string
}

type shortCircuit struct {
	re      *regexp.Regexp
	unless  *regexp.Regexp
	message string
}

// Entry is a compiled filter with its name and origin.
type Entry struct {
	Filter
	Name   string
	Source string
}

// UserDefined reports whether the filter was written by the user or the
// project, rather than shipped with tokensaver. A user-defined filter is an
// explicit instruction and takes priority over an analyzer, which a built-in
// filter does not.
func (e *Entry) UserDefined() bool {
	return e.Source == SourceUser || e.Source == SourceProject
}

// Test is one inline fixture of a filter file.
type Test struct {
	Name     string `toml:"name"`
	Input    string `toml:"input"`
	Expected string `toml:"expected"`
}

// File is the on-disk document.
type File struct {
	Filters map[string]Filter `toml:"filters"`
	Tests   map[string][]Test `toml:"tests"`
}

// NamedTest ties a fixture to the filter it exercises.
type NamedTest struct {
	Filter string
	Test   Test
}

// Loaded is the result of reading one filter file. A file that cannot be
// parsed contributes no filters at all; a single bad filter is dropped and
// reported, so one typo cannot disable the rest.
type Loaded struct {
	Entries  []Entry
	Tests    []NamedTest
	Problems []string
}

// Load parses and compiles one filter file.
func Load(data []byte, source string) Loaded {
	var l Loaded
	var file File
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		l.Problems = append(l.Problems, "invalid filter file: "+err.Error())
		return l
	}
	loaded := map[string]bool{}
	for _, name := range sortedKeys(file.Filters) {
		f := file.Filters[name]
		if !namePattern.MatchString(name) {
			l.Problems = append(l.Problems, fmt.Sprintf("filter %q: use 1-64 letters, digits, dots, underscores or hyphens", name))
			continue
		}
		if err := f.compile(); err != nil {
			l.Problems = append(l.Problems, fmt.Sprintf("filter %s: %v", name, err))
			continue
		}
		loaded[name] = true
		l.Entries = append(l.Entries, Entry{Filter: f, Name: name, Source: source})
	}
	for _, name := range sortedKeys(file.Tests) {
		if !loaded[name] {
			// A test of a filter that is unknown or was dropped for a load
			// problem is reported here, never as a runtime test failure.
			l.Problems = append(l.Problems, fmt.Sprintf("test for filter %s: filter unknown or did not load", name))
			continue
		}
		for _, t := range file.Tests[name] {
			if strings.TrimSpace(t.Name) == "" {
				l.Problems = append(l.Problems, fmt.Sprintf("test of filter %s: name is required", name))
				continue
			}
			l.Tests = append(l.Tests, NamedTest{Filter: name, Test: t})
		}
	}
	return l
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (f *Filter) compile() error {
	if strings.TrimSpace(f.Description) == "" {
		return errors.New("description is required")
	}
	if strings.TrimSpace(f.MatchCommand) == "" {
		return errors.New("match_command is required")
	}
	if len(f.StripLinesMatching) > 0 && len(f.KeepLinesMatching) > 0 {
		return errors.New("use strip_lines_matching or keep_lines_matching, not both")
	}
	if f.HeadLines > 0 && f.TailLines > 0 {
		return errors.New("use head_lines or tail_lines, not both")
	}
	if f.TruncateLinesAt < 0 || f.HeadLines < 0 || f.TailLines < 0 || f.MaxLines < 0 {
		return errors.New("line limits must not be negative")
	}
	var err error
	if f.match, err = regexp.Compile(f.MatchCommand); err != nil {
		return fmt.Errorf("match_command: %w", err)
	}
	if f.ExcludeCommand != "" {
		if f.exclude, err = regexp.Compile(f.ExcludeCommand); err != nil {
			return fmt.Errorf("exclude_command: %w", err)
		}
	}
	if f.strip, err = compileAll("strip_lines_matching", f.StripLinesMatching); err != nil {
		return err
	}
	if f.keep, err = compileAll("keep_lines_matching", f.KeepLinesMatching); err != nil {
		return err
	}
	for i, r := range f.Replace {
		re, err := regexp.Compile(r.Pattern)
		if err != nil {
			return fmt.Errorf("replace[%d].pattern: %w", i, err)
		}
		f.replace = append(f.replace, replacement{re, r.Replacement})
	}
	for i, m := range f.MatchOutput {
		re, err := regexp.Compile(m.Pattern)
		if err != nil {
			return fmt.Errorf("match_output[%d].pattern: %w", i, err)
		}
		sc := shortCircuit{re: re, message: m.Message}
		if m.Unless != "" {
			if sc.unless, err = regexp.Compile(m.Unless); err != nil {
				return fmt.Errorf("match_output[%d].unless: %w", i, err)
			}
		}
		f.shortCircuit = append(f.shortCircuit, sc)
	}
	return nil
}

func compileAll(field string, patterns []string) ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for i, p := range patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", field, i, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// Matches reports whether this filter applies to a command line.
func (f *Filter) Matches(command string) bool {
	if f.match == nil || !f.match.MatchString(command) {
		return false
	}
	return f.exclude == nil || !f.exclude.MatchString(command)
}

// Apply runs the pipeline and reports success text even when the command
// failed. Callers that know the exit status use ApplyStatus instead, so a
// crash cannot be reported as a clean run.
func (f *Filter) Apply(raw string) string {
	return f.ApplyStatus(raw, 0)
}

// ApplyStatus runs the pipeline in order: strip ANSI, replace, match_output
// short-circuits, strip or keep lines, truncate lines, head or tail, max
// lines, on_empty. Line stages never add a marker of their own; tokensaver
// run discloses cut output with its recall hint.
//
// exit is the command's exit code. A non-zero exit suppresses on_empty and
// match_output, both of which replace the output with a fixed success
// message: an eslint crash or a failed brew install must not read as clean.
// A zero exit keeps the pipeline exactly as a fixture exercises it.
func (f *Filter) ApplyStatus(raw string, exit int) string {
	text := raw
	if f.StripANSI {
		text = ansi.ReplaceAllString(text, "")
	}
	for _, r := range f.replace {
		text = r.re.ReplaceAllString(text, r.with)
	}
	if exit == 0 {
		for _, m := range f.shortCircuit {
			if m.re.MatchString(text) && (m.unless == nil || !m.unless.MatchString(text)) {
				return m.message
			}
		}
	}
	lines := strings.Split(text, "\n")
	if len(f.strip) > 0 {
		kept := lines[:0]
		for _, line := range lines {
			if !matchesAny(f.strip, line) {
				kept = append(kept, line)
			}
		}
		lines = kept
	} else if len(f.keep) > 0 {
		kept := lines[:0]
		for _, line := range lines {
			if matchesAny(f.keep, line) {
				kept = append(kept, line)
			}
		}
		lines = kept
	}
	if f.TruncateLinesAt > 0 {
		for i, line := range lines {
			lines[i] = truncateLine(line, f.TruncateLinesAt)
		}
	}
	if f.HeadLines > 0 && len(lines) > f.HeadLines {
		lines = lines[:f.HeadLines]
	}
	if f.TailLines > 0 && len(lines) > f.TailLines {
		lines = lines[len(lines)-f.TailLines:]
	}
	if f.MaxLines > 0 && len(lines) > f.MaxLines {
		lines = lines[:f.MaxLines]
	}
	out := strings.Join(lines, "\n")
	if out == "" && exit == 0 && f.OnEmpty != "" {
		return f.OnEmpty
	}
	return out
}

func matchesAny(res []*regexp.Regexp, line string) bool {
	for _, re := range res {
		if re.MatchString(line) {
			return true
		}
	}
	return false
}

// truncateLine keeps at most n runes, including the ellipsis.
func truncateLine(line string, n int) string {
	if utf8.RuneCountInString(line) <= n {
		return line
	}
	return string([]rune(line)[:n-1]) + "…"
}

// Failure is one inline test that did not pass.
type Failure struct {
	Filter string
	Test   string
	Reason string
}

// Same compares filter output with a fixture. Trailing newlines are ignored
// because a filter joins lines and a fixture may or may not end with one.
func Same(got, want string) bool {
	return strings.TrimRight(got, "\r\n") == strings.TrimRight(want, "\r\n")
}
