package filters

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// ProjectFile is the project-local filter file, relative to a project root.
var ProjectFile = filepath.Join(".tokensaver", "filters.toml")

// maxFileBytes bounds one filter file.
const maxFileBytes = 1 << 20

// Options selects which filter files take part in a registry.
type Options struct {
	// ProjectDir is a directory that may hold .tokensaver/filters.toml.
	ProjectDir string
	// UserFile is the user's own filter file. Empty disables it.
	UserFile string
	// Trust gates the project file. The zero value ignores it.
	Trust Trust
	// NoBuiltins leaves out the embedded filters.
	NoBuiltins bool
}

// Registry holds the filters of every source in lookup order: project, user,
// builtin. A name is defined once; a later source with the same name is
// dropped with a warning.
type Registry struct {
	entries  []Entry
	index    map[string]int
	tests    []NamedTest
	problems []string
	warnings []string
}

// New builds a registry. It never fails: an unreadable or invalid file is
// reported in Problems and the remaining sources still load, so a broken
// filter file cannot stop a command from running.
func New(o Options) *Registry {
	r := &Registry{index: map[string]int{}}
	if o.ProjectDir != "" && o.Trust.Enabled() {
		data, err := ProjectFilters(o.ProjectDir)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			r.problems = append(r.problems, "project filters: "+err.Error())
		case !o.Trust.Granted(o.ProjectDir, data):
			r.warnings = append(r.warnings, "project filters ignored until you run: tokensaver trust "+o.ProjectDir)
		default:
			r.add(Load(data, SourceProject), SourceProject)
		}
	}
	if o.UserFile != "" {
		if data, err := readUserFile(o.UserFile); err == nil {
			r.add(Load(data, SourceUser), SourceUser)
		} else if !errors.Is(err, os.ErrNotExist) {
			r.problems = append(r.problems, "user filters: "+err.Error())
		}
	}
	if !o.NoBuiltins {
		r.add(builtin(), SourceBuiltin)
	}
	return r
}

// BuiltinRegistry holds only the embedded filters.
func BuiltinRegistry() *Registry { return New(Options{}) }

func (r *Registry) add(l Loaded, source string) {
	for _, p := range l.Problems {
		r.problems = append(r.problems, source+": "+p)
	}
	for _, e := range l.Entries {
		if i, ok := r.index[e.Name]; ok {
			r.warnings = append(r.warnings, fmt.Sprintf("filter %s from %s shadows the %s filter of the same name", e.Name, r.entries[i].Source, source))
			continue
		}
		r.index[e.Name] = len(r.entries)
		r.entries = append(r.entries, e)
	}
	r.tests = append(r.tests, l.Tests...)
}

// Entries returns every loaded filter in lookup order.
func (r *Registry) Entries() []Entry {
	out := make([]Entry, len(r.entries))
	copy(out, r.entries)
	return out
}

// Lookup finds a filter by name.
func (r *Registry) Lookup(name string) (Entry, bool) {
	i, ok := r.index[name]
	if !ok {
		return Entry{}, false
	}
	return r.entries[i], true
}

// Match returns the first filter that applies to a command line.
func (r *Registry) Match(command string) *Entry {
	for i := range r.entries {
		if r.entries[i].Matches(command) {
			e := r.entries[i]
			return &e
		}
	}
	return nil
}

// Problems lists filters and files that could not be loaded.
func (r *Registry) Problems() []string { return append([]string(nil), r.problems...) }

// Warnings lists shadowed filters and ignored project files.
func (r *Registry) Warnings() []string { return append([]string(nil), r.warnings...) }

// Tests returns every inline fixture.
func (r *Registry) Tests() []NamedTest { return append([]NamedTest(nil), r.tests...) }

// RunTests executes the inline fixtures, optionally of one filter, and
// returns how many passed together with the failures.
func (r *Registry) RunTests(name string) (passed int, failures []Failure) {
	for _, t := range r.tests {
		if name != "" && t.Filter != name {
			continue
		}
		e, ok := r.Lookup(t.Filter)
		if !ok {
			failures = append(failures, Failure{t.Filter, t.Test.Name, "filter did not load"})
			continue
		}
		got := e.Apply(t.Test.Input)
		if Same(got, t.Test.Expected) {
			passed++
			continue
		}
		failures = append(failures, Failure{t.Filter, t.Test.Name, fmt.Sprintf("got %q, want %q", got, t.Test.Expected)})
	}
	sort.SliceStable(failures, func(i, j int) bool { return failures[i].Filter < failures[j].Filter })
	return passed, failures
}

// ProjectFilters reads a project filter file without leaving the project
// directory, so a symlink cannot point the reader at an unrelated file.
func ProjectFilters(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(ProjectFile)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return nil, errors.New("unexpected filter file")
	}
	return io.ReadAll(io.LimitReader(f, maxFileBytes+1))
}

func readUserFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return nil, errors.New("unexpected filter file")
	}
	return os.ReadFile(path)
}
