package filters

import (
	"embed"
	"io/fs"
	"sort"
)

//go:embed builtin/*.toml
var builtinFS embed.FS

// builtin loads TokenSaver's own filter rules and their inline examples.
func builtin() Loaded {
	var out Loaded
	names, err := fs.Glob(builtinFS, "builtin/*.toml")
	if err != nil {
		out.Problems = append(out.Problems, "builtin filters: "+err.Error())
		return out
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := builtinFS.ReadFile(name)
		if err != nil {
			out.Problems = append(out.Problems, name+": "+err.Error())
			continue
		}
		l := Load(data, SourceBuiltin)
		for i, p := range l.Problems {
			l.Problems[i] = name + ": " + p
		}
		out.Entries = append(out.Entries, l.Entries...)
		out.Tests = append(out.Tests, l.Tests...)
		out.Problems = append(out.Problems, l.Problems...)
	}
	return out
}
