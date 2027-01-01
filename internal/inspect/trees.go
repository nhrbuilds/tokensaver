package inspect

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"time"

	ts "github.com/odvcencio/gotreesitter"
	grammarruntime "github.com/odvcencio/gotreesitter/grammars/runtime"
)

func init() {
	if os.Getenv("GOTREESITTER_GRAMMAR_CACHE_LIMIT") == "" {
		grammarruntime.SetEmbeddedLanguageCacheLimit(5)
	}
}

type syntax struct {
	lang     string
	grammar  *ts.Language
	data     []byte
	list     []Symbol
	links    *relatedLinks
	bindings *moduleBindings
	editing  bool
}

func parseLanguage(ctx context.Context, path, lang string, data []byte) ([]Symbol, error) {
	return parseWithLinks(ctx, path, lang, data, nil, nil)
}

func parseWithLinks(ctx context.Context, path, lang string, data []byte, links *relatedLinks, bindings *moduleBindings) ([]Symbol, error) {
	return parseSource(ctx, path, lang, data, syntax{links: links, bindings: bindings})
}

func parseSource(ctx context.Context, path, lang string, data []byte, s syntax) (out []Symbol, err error) {
	if lang == "go" {
		return parse(path, data, s.links, s.bindings)
	}
	// Keep a parser failure in one grammar from bringing down a long-lived MCP session.
	defer func() {
		if reason := recover(); reason != nil {
			out = nil
			err = fmt.Errorf("%q: %s parser failed: %v", path, lang, reason)
		}
	}()
	// Include embedded scripts and every Razor block in a single file budget.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if lang == "razor" {
		out, err = razorBlocks(ctx, data)
	} else {
		out, err = s.parseTree(ctx, lang, data)
	}
	if err != nil {
		return nil, fmt.Errorf("%q (%s): %w", path, lang, err)
	}
	for _, sym := range out {
		if sym.Start < 0 || sym.End <= sym.Start || sym.End > len(data) || sym.First < 1 || sym.Last < sym.First {
			return nil, fmt.Errorf("%q: invalid declaration range", path)
		}
	}
	return out, nil
}

func parseTree(ctx context.Context, lang string, data []byte) ([]Symbol, error) {
	return (&syntax{}).parseTree(ctx, lang, data)
}

func (s *syntax) parseTree(ctx context.Context, lang string, data []byte) ([]Symbol, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	grammar := grammars[lang]()
	parser := ts.NewParser(grammar)
	var cancelled uint32
	stop := context.AfterFunc(ctx, func() { atomic.StoreUint32(&cancelled, 1) })
	defer stop()
	parser.SetCancellationFlag(&cancelled)
	if deadline, ok := ctx.Deadline(); ok {
		parser.SetTimeoutMicros(uint64(max(1, time.Until(deadline).Microseconds())))
	}
	tree, err := parser.Parse(data)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if tree == nil || tree.RootNode() == nil || tree.ParseStoppedEarly() {
		return nil, fmt.Errorf("incomplete parse")
	}
	root := tree.RootNode()
	if root.HasErrorOrMissing() {
		if bad := syntaxProblem(root, grammar, lang); bad != nil {
			pos := bad.StartPoint()
			return nil, fmt.Errorf("syntax or grammar error at %d:%d", pos.Row+1, pos.Column+1)
		}
	}
	s.lang, s.grammar, s.data = lang, grammar, data
	if s.bindings != nil {
		s.collectBindings(root, s.bindings)
	}
	if err := s.walk(ctx, root, ""); err != nil {
		return nil, err
	}
	return s.list, nil
}

// Kotlin's grammar flags some single-line class bodies even when all nodes
// are present. Only tolerate that flag on a complete brace-delimited body.
func syntaxProblem(n *ts.Node, g *ts.Language, lang string) *ts.Node {
	if n.IsError() || n.IsMissing() {
		return n
	}
	childError := false
	for i := 0; i < n.ChildCount(); i++ {
		ch := n.Child(i)
		if ch.HasErrorOrMissing() {
			childError = true
			if bad := syntaxProblem(ch, g, lang); bad != nil {
				return bad
			}
		}
	}
	if !childError && n.HasError() {
		if lang == "kotlin" && n.Type(g) == "class_body" && n.ChildCount() >= 2 && n.Child(0).Type(g) == "{" && n.Child(n.ChildCount()-1).Type(g) == "}" {
			return nil
		}
		return n
	}
	return nil
}

func (s *syntax) field(n *ts.Node, name string) *ts.Node {
	if n == nil {
		return nil
	}
	return n.ChildByFieldName(name, s.grammar)
}
func (s *syntax) kind(n *ts.Node) string {
	if n == nil {
		return ""
	}
	return n.Type(s.grammar)
}

func (s *syntax) name(n *ts.Node) *ts.Node {
	id := s.field(n, "name")
	if s.lang == "kotlin" || s.lang == "swift" {
		for i := 0; i < n.NamedChildCount(); i++ {
			ch := n.NamedChild(i)
			if k := s.kind(ch); k == "simple_identifier" || k == "type_identifier" {
				return ch
			}
		}
	}
	if s.lang == "lua" {
		switch s.kind(id) {
		case "method_index_expression", "dot_index_expression":
			return id.NamedChild(id.NamedChildCount() - 1)
		}
	}
	if id != nil {
		return id
	}
	if s.lang == "c" || s.lang == "cpp" {
		for d := s.field(n, "declarator"); d != nil; d = s.field(d, "declarator") {
			switch s.kind(d) {
			case "qualified_identifier":
				return s.field(d, "name")
			case "identifier", "field_identifier", "type_identifier", "operator_name", "destructor_name":
				return d
			}
		}
	}
	return nil
}

func (s *syntax) add(kind, name, owner string, start, end *ts.Node) {
	if name == "" || strings.ContainsAny(name, "\r\n") {
		return
	}
	s.list = append(s.list, Symbol{
		Kind: kind, Name: name, Receiver: owner,
		Start: int(start.StartByte()), End: int(end.EndByte()),
		First: int(start.StartPoint().Row) + 1, Last: int(end.EndPoint().Row) + 1,
	})
}

func (s *syntax) walk(ctx context.Context, n *ts.Node, owner string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	typ := s.kind(n)
	if s.links != nil {
		s.collectLinks(n, typ)
	}
	if s.bindings != nil && (typ == "identifier" || typ == "shorthand_property_identifier") {
		s.bindingUse(n)
	}
	if s.lang == "vue" || s.lang == "blade" {
		if err := s.template(ctx, n, typ); err != nil {
			return err
		}
	}
	var kind string
	var id *ts.Node
	start, end := n, n
	switch typ {
	case "class_definition", "class_declaration", "class", "class_specifier", "struct_specifier",
		"union_specifier", "enum_specifier", "type_definition", "type_alias_declaration",
		"type_item", "struct_item", "enum_item", "union_item", "trait_item", "typealias_declaration",
		"protocol_declaration", "interface_declaration", "struct_declaration", "record_declaration",
		"enum_declaration", "trait_declaration", "object_declaration", "module", "mod_item",
		"mixin_declaration", "extension_declaration", "type_alias":
		kind = "type"
	case "function_definition", "function_declaration", "function_item", "function_signature_item",
		"method_declaration", "method_definition", "method", "singleton_method", "generator_function_declaration",
		"constructor_declaration", "local_function_statement", "function_signature", "method_signature",
		"getter_signature", "setter_signature", "abstract_method_signature":
		kind = "func"
		if s.lang == "dart" {
			if typ == "method_signature" {
				s.dartMethod(n, owner)
				return nil
			}
			if next := n.NextSibling(); s.kind(next) == "function_body" {
				end = next
			}
		}
	case "assignment_expression":
		if id = s.exportedFunction(n); id != nil {
			kind, start, end = "func", n.Parent(), n.Parent()
		}
	case "variable_declarator", "public_field_definition", "pair":
		if s.lang == "javascript" || s.lang == "typescript" || s.lang == "tsx" {
			v := s.field(n, "value")
			switch s.kind(v) {
			case "arrow_function", "function_expression", "generator_function":
				kind = "func"
			case "call_expression":
				if f := s.field(v, "function"); f != nil {
					switch f.Text(s.data) {
					case "memo", "React.memo", "forwardRef", "React.forwardRef", "defineComponent":
						kind = "component"
					}
				}
			}
			if typ == "pair" {
				id = s.field(n, "key")
			}
			if typ == "variable_declarator" && n.Parent() != nil {
				start = n.Parent()
				end = start
			}
		}
	case "assignment_statement":
		if s.lang == "lua" && n.NamedChildCount() == 2 {
			left, right := n.NamedChild(0), n.NamedChild(1)
			if left.NamedChildCount() == 1 && right.NamedChildCount() == 1 && s.kind(right.NamedChild(0)) == "function_definition" {
				id = left.NamedChild(0)
				kind = "func"
				if s.kind(n.Parent()) == "variable_declaration" {
					start = n.Parent()
					end = start
				}
			}
		}
	case "member_call_expression":
		if s.lang == "php" {
			s.route(n)
		}
	case "property_declaration":
		if s.lang == "c_sharp" {
			kind = "property"
		}
	case "impl_item":
		if recv := s.field(n, "type"); recv != nil {
			owner = recv.Text(s.data)
		}
	}
	if kind != "" {
		if id == nil {
			id = s.name(n)
		}
		if id != nil {
			name := id.Text(s.data)
			switch s.kind(start.Parent()) {
			case "export_statement", "decorated_definition", "template_declaration":
				start = start.Parent()
				end = start
			}
			if s.lang == "cpp" && typ == "function_definition" && s.kind(id.Parent()) == "qualified_identifier" {
				if scope := s.field(id.Parent(), "scope"); scope != nil {
					owner = scope.Text(s.data)
				}
			}
			if s.lang == "lua" && s.kind(id.Parent()) == "method_index_expression" {
				owner = id.Parent().NamedChild(0).Text(s.data)
			}
			// An enclosing typedef can already name the same tag.
			if kind != "type" || s.kind(n.Parent()) != "type_definition" || owner != name {
				if s.editing && s.lang == "python" && kind == "func" {
					end = s.pythonEditEnd(end)
				}
				prev := len(s.list)
				s.add(kind, name, owner, start, end)
				if typ == "variable_declarator" && len(s.list) > prev && n.Parent() != nil && n.Parent().NamedChildCount() > 1 {
					s.list[prev].Shared = true
				}
			}
			if kind == "type" {
				owner = name
			}
		}
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		if err := s.walk(ctx, n.NamedChild(i), owner); err != nil {
			return err
		}
	}
	return nil
}

func (s *syntax) dartMethod(n *ts.Node, owner string) {
	start, end := n, n
	for p := n.PrevSibling(); s.kind(p) == "annotation"; p = p.PrevSibling() {
		start = p
	}
	if next := n.NextSibling(); s.kind(next) == "function_body" {
		end = next
	}
	for i := 0; i < n.NamedChildCount(); i++ {
		if id := s.name(n.NamedChild(i)); id != nil {
			s.add("func", id.Text(s.data), owner, start, end)
			break
		}
	}
}

func insertNested(ctx context.Context, all []byte, start, end int, prefix, lang string) ([]Symbol, error) {
	input := append([]byte(prefix), all[start:end]...)
	list, err := parseTree(ctx, lang, input)
	if err != nil {
		return nil, err
	}
	offset := start - len(prefix)
	row := bytes.Count(all[:start], []byte("\n")) - strings.Count(prefix, "\n")
	for i := range list {
		list[i].Start += offset
		list[i].End += offset
		list[i].First += row
		list[i].Last += row
		if list[i].Start < start || list[i].End > end {
			return nil, fmt.Errorf("invalid embedded source range")
		}
	}
	return list, nil
}

// Recognize only direct CommonJS exports, excluding dynamic keys and
// assignments nested in other expressions.
func (s *syntax) exportedFunction(n *ts.Node) *ts.Node {
	if (s.lang != "javascript" && s.lang != "typescript" && s.lang != "tsx") || s.kind(n.Parent()) != "expression_statement" {
		return nil
	}
	left := s.field(n, "left")
	if s.kind(left) != "member_expression" {
		return nil
	}
	receiver, id := s.field(left, "object"), s.field(left, "property")
	if receiver == nil || s.kind(id) != "property_identifier" {
		return nil
	}
	if name := receiver.Text(s.data); name != "exports" && name != "module.exports" {
		return nil
	}
	switch s.kind(s.field(n, "right")) {
	case "function_expression", "arrow_function", "generator_function":
		return id
	}
	return nil
}
