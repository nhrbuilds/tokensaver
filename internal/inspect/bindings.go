package inspect

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"

	ts "github.com/odvcencio/gotreesitter"
)

// moduleBindings supplies optional, file-local context for behavior comparisons.
// Keep only small, complete declarations. This is a direct syntax lookup, not
// evaluation, type inference, import resolution or transitive data flow.
type moduleBindings struct {
	decls map[string]Symbol
	uses  []bindingUse
}

type bindingUse struct {
	start, end int
	local      bool
}

const maxBindingUses = 4096

func (b *moduleBindings) record(start, end int, local bool) {
	if len(b.uses) >= maxBindingUses {
		// A later local assignment could invalidate a previous candidate.
		// Discard the optional context if we cannot check all uses.
		b.uses, b.decls = nil, nil
		return
	}
	b.uses = append(b.uses, bindingUse{start, end, local})
}

func (b *moduleBindings) declare(sym Symbol) {
	if sym.Name == "" || len(sym.Name) > 128 {
		return
	}
	if b.decls == nil {
		b.decls = make(map[string]Symbol)
	}
	if _, duplicate := b.decls[sym.Name]; duplicate {
		// Never prefer one of several module assignments.
		b.decls[sym.Name] = Symbol{}
	} else if len(b.decls) < 256 {
		b.decls[sym.Name] = sym
	}
}

func (b *moduleBindings) include(data []byte, spans []Symbol) []Symbol {
	if b == nil || len(b.uses) == 0 {
		return spans
	}
	// Both syntax walks visit identifiers in source order. Search only
	// the original selected spans, never the declarations added here.
	added := map[string]bool{}
	remaining := 8192
	for _, span := range spans {
		first, _ := slices.BinarySearchFunc(b.uses, span.Start, func(u bindingUse, at int) int {
			return cmp.Compare(u.start, at)
		})
		uses := b.uses[first:]
		var local map[string]bool
		for i, use := range uses {
			if use.end > span.End {
				uses = uses[:i]
				break
			}
			// A local declaration makes even earlier mentions ambiguous.
			if use.local {
				if local == nil {
					local = map[string]bool{}
				}
				local[string(data[use.start:use.end])] = true
			}
		}
		for _, use := range uses {
			name := string(data[use.start:use.end])
			sym := b.decls[name]
			if local[name] || added[name] || sym.End <= sym.Start || sym.End-sym.Start > remaining {
				continue
			}
			spans = append(spans, sym)
			added[name] = true
			remaining -= sym.End - sym.Start
			if len(added) == 16 {
				return spans
			}
		}
	}
	return spans
}

// Accept single-name assignments directly under the module, including
// multi-line initializers. Skip destructuring, chains and function bindings.
func (s *syntax) collectBindings(root *ts.Node, b *moduleBindings) {
	switch s.lang {
	case "python", "javascript", "typescript", "tsx":
	default:
		return
	}
	for i := 0; i < root.NamedChildCount(); i++ {
		stmt := root.NamedChild(i)
		var name *ts.Node
		if s.lang == "python" {
			if s.kind(stmt) != "assignment" {
				continue
			}
			value := s.field(stmt, "right")
			if value == nil || s.kind(value) == "assignment" || s.kind(value) == "lambda" {
				continue
			}
			name = s.field(stmt, "left")
		} else {
			decl := stmt
			if s.kind(stmt) == "export_statement" {
				decl = s.field(stmt, "declaration")
			}
			if s.kind(decl) != "lexical_declaration" || decl.NamedChildCount() != 1 {
				continue
			}
			item := decl.NamedChild(0)
			switch s.kind(s.field(item, "value")) {
			case "", "arrow_function", "function_expression", "generator_function":
				continue
			}
			name = s.field(item, "name")
		}
		if s.kind(name) == "identifier" {
			b.declare(Symbol{Kind: "binding", Name: name.Text(s.data), Start: int(stmt.StartByte()), End: int(stmt.EndByte()),
				First: int(stmt.StartPoint().Row) + 1, Last: int(stmt.EndPoint().Row) + 1})
		}
	}
	if len(b.decls) > 0 {
		s.bindings = b
	}
}

// Filter property names and keyword labels. Simple parameters and local
// assignments suppress candidates. Dynamic rebinding and nested scopes can
// still hide a match, so results are possible bindings only.
func (s *syntax) bindingUse(n *ts.Node) {
	b := s.bindings
	if b.decls[n.Text(s.data)].Name == "" {
		return
	}
	parent := n.Parent()
	local := false
	switch s.kind(parent) {
	case "attribute", "keyword_argument", "function_definition", "function_declaration":
		if n == s.field(parent, "attribute") || n == s.field(parent, "name") {
			return
		}
	case "parameters", "formal_parameters", "typed_parameter":
		local = true
	case "variable_declarator", "default_parameter", "typed_default_parameter":
		local = n == s.field(parent, "name")
	case "assignment", "assignment_expression", "augmented_assignment", "for_statement", "for_in_clause":
		local = n == s.field(parent, "left")
	}
	b.record(int(n.StartByte()), int(n.EndByte()), local)
	if b.decls == nil {
		s.bindings = nil
	}
}

// Go's parser resolves same-file objects when binding collection is enabled.
func (b *moduleBindings) goBindings(set *token.FileSet, file *ast.File) {
	for _, decl := range file.Decls {
		d, ok := decl.(*ast.GenDecl)
		if !ok || (d.Tok != token.VAR && d.Tok != token.CONST) || len(d.Specs) != 1 {
			continue
		}
		item := d.Specs[0].(*ast.ValueSpec)
		if len(item.Names) != 1 || len(item.Values) != 1 {
			continue
		}
		a, z := set.PositionFor(d.Pos(), false), set.PositionFor(d.End(), false)
		b.declare(Symbol{Kind: "binding", Name: item.Names[0].Name, Start: a.Offset, End: z.Offset, First: a.Line, Last: z.Line})
	}
	if len(b.decls) == 0 {
		return
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if b.decls == nil {
			return false
		}
		id, ok := n.(*ast.Ident)
		if !ok || id.Obj == nil {
			return true
		}
		decl := b.decls[id.Name]
		if spec, ok := id.Obj.Decl.(*ast.ValueSpec); ok && decl.Name != "" {
			at := set.PositionFor(spec.Pos(), false).Offset
			if at >= decl.Start && at < decl.End {
				start := set.PositionFor(id.Pos(), false).Offset
				b.record(start, start+len(id.Name), false)
			}
		}
		return true
	})
}
