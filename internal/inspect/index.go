package inspect

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

type Symbol struct {
	Kind, Name, Receiver    string
	Start, End, First, Last int
	Shared                  bool `json:",omitempty"` // part of a statement declaring multiple bindings
}

func parse(path string, data []byte, links *relatedLinks, bindings *moduleBindings) ([]Symbol, error) {
	fset := token.NewFileSet()
	mode := parser.ParseComments
	if bindings == nil {
		mode |= parser.SkipObjectResolution
	}
	f, err := parser.ParseFile(fset, path, data, mode)
	if err != nil {
		return nil, err
	}
	if links != nil {
		links.goCalls(fset, f)
	}
	if bindings != nil {
		bindings.goBindings(fset, f)
	}
	var out []Symbol
	add := func(kind, name, recv string, node ast.Node, doc *ast.CommentGroup) {
		start := node.Pos()
		if doc != nil {
			start = doc.Pos()
		}
		a, b := fset.PositionFor(start, false), fset.PositionFor(node.End(), false)
		out = append(out, Symbol{Kind: kind, Name: name, Receiver: recv, Start: a.Offset, End: b.Offset, First: a.Line, Last: b.Line})
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			recv := ""
			if d.Recv != nil && len(d.Recv.List) > 0 {
				r := d.Recv.List[0].Type
				recv = string(data[fset.PositionFor(r.Pos(), false).Offset:fset.PositionFor(r.End(), false).Offset])
			}
			add("func", d.Name.Name, recv, d, d.Doc)
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				t := spec.(*ast.TypeSpec)
				if d.Lparen.IsValid() {
					add("type", t.Name.Name, "", t, t.Doc)
				} else {
					add("type", t.Name.Name, "", d, d.Doc)
				}
			}
		}
	}
	return out, nil
}

// Verify the live file on every query. Cached offsets are only reused for the
// same source bytes, parser version and index format.
func symbols(ctx context.Context, path, lang string, data []byte, store *cache.Store) ([]Symbol, error) {
	if store == nil {
		return parseLanguage(ctx, path, lang, data)
	}
	key := cache.Key("symbols-v3", lang, "gotreesitter-0.59.0", runtime.Version(), sha256.Sum256(data))
	if r, ok := store.Get(key); ok {
		var list []Symbol
		if json.Unmarshal([]byte(r.Text), &list) == nil && r.Original == int64(len(data)) {
			valid := true
			for _, s := range list {
				if s.Start < 0 || s.End <= s.Start || s.End > len(data) || s.First < 1 || s.Last < s.First || s.Name == "" {
					valid = false
					break
				}
			}
			if valid {
				return list, nil
			}
		}
	}
	list, err := parseLanguage(ctx, path, lang, data)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	if len(raw) < 2<<20 {
		if err := store.Put(key, cache.Record{Text: string(raw), Original: int64(len(data))}); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// IndexGo searches syntactic declarations, including tests and build variants.
func IndexGo(ctx context.Context, root *os.Root, name string, source bool, store *cache.Store, l condense.Limits) (string, error) {
	return Index(ctx, root, "go", name, source, store, l)
}

func Index(ctx context.Context, root *os.Root, language, name string, source bool, store *cache.Store, l condense.Limits) (string, error) {
	if source && name == "" {
		return "", errors.New("source requires an exact declaration name")
	}
	if strings.ContainsAny(name, "\r\n") || len(name) > 512 {
		return "", errors.New("expected a single declaration name up to 512 bytes")
	}
	var output records
	err := walkSource(ctx, root, language, func(path, lang string, data []byte) error {
		list, err := symbols(ctx, path, lang, data, store)
		if err != nil {
			return err
		}
		for _, s := range list {
			if name != "" && s.Name != name {
				continue
			}
			label := s.Name
			if s.Receiver != "" {
				label = "(" + s.Receiver + ")." + label
			}
			rec := fmt.Sprintf("%q:%d-%d %s %s", path, s.First, s.Last, s.Kind, label)
			if source {
				rec += "\n" + string(data[s.Start:s.End])
			}
			if err := output.add(rec, l); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if output.Len() == 0 {
		return "", errors.New("no matching declaration in the indexed scope")
	}
	return output.String(), nil
}

// walkSource shares exactly the same language, path and size limits across
// declaration and reference queries. Errors invalidate the whole result.
func walkSource(ctx context.Context, root *os.Root, language string, visit func(string, string, []byte) error) error {
	return walkSourceAt(ctx, root, ".", language, false, visit)
}

func skipSourceDir(name string, includeDeps bool) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	switch name {
	case "vendor", "node_modules", "target", "obj", "dist":
		return !includeDeps
	case "__pycache__":
		return true
	}
	return false
}

func walkSourceAt(ctx context.Context, root *os.Root, dir, language string, includeDeps bool, visit func(string, string, []byte) error) error {
	selected, err := languages(language)
	if err != nil {
		return err
	}
	return fs.WalkDir(root.FS(), dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if entry.IsDir() {
			if skipSourceDir(entry.Name(), includeDeps) {
				return fs.SkipDir
			}
			return nil
		}
		lang := languageOf(path)
		if selected != nil && selected["c"] && strings.HasSuffix(path, ".h") {
			lang = "c"
		}
		if lang == "" || (selected != nil && !selected[lang]) || !entry.Type().IsRegular() || strings.HasPrefix(entry.Name(), ".") {
			return nil
		}
		data, err := ReadSource(ctx, root, filepath.FromSlash(path))
		if err != nil {
			return err
		}
		return visit(path, lang, data)
	})
}

type records struct {
	strings.Builder
	lines, chars int
}

func (r *records) add(rec string, l condense.Limits) error {
	if r.lines != 0 {
		r.chars++
	}
	r.lines += 1 + strings.Count(rec, "\n")
	r.chars += utf8.RuneCountInString(rec)
	if r.lines > l.Lines || r.chars > l.Chars {
		return ErrBudget
	}
	if r.Len() != 0 {
		r.WriteByte('\n')
	}
	r.WriteString(rec)
	return nil
}
