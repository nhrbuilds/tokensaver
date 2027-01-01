package inspect

import (
	"bytes"
	"go/ast"
	"go/token"

	ts "github.com/odvcencio/gotreesitter"
)

// Keep only byte offsets. A spelling is a candidate for lookup, not a claim
// about its receiver, package, overload or runtime target.
type relatedLink struct{ start, end int }
type relatedLinks []relatedLink

func (links *relatedLinks) add(start, end int) {
	if start >= 0 && end > start {
		*links = append(*links, relatedLink{start, end})
	}
}

func (links *relatedLinks) goCalls(set *token.FileSet, file *ast.File) {
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		for expr := call.Fun; ; {
			switch e := expr.(type) {
			case *ast.IndexExpr:
				expr = e.X
			case *ast.IndexListExpr:
				expr = e.X
			case *ast.ParenExpr:
				expr = e.X
			case *ast.SelectorExpr:
				expr = e.Sel
			case *ast.Ident:
				start := set.PositionFor(e.Pos(), false).Offset
				links.add(start, start+len(e.Name))
				return true
			default:
				return true
			}
		}
	})
}

// Inspect identifiers in syntax nodes, so an example in a string or comment
// does not normally cause another file to be included. Also cover named shell
// commands, JSX component tags and bare Ruby method calls.
func (s *syntax) collectLinks(n *ts.Node, typ string) {
	switch typ {
	case "command_name":
		if s.lang != "bash" {
			return
		}
	case "jsx_self_closing_element", "jsx_opening_element":
		n = s.field(n, "name")
		if n == nil {
			return
		}
	case "call":
		if s.lang != "ruby" {
			return
		}
		n = s.field(n, "method")
		if n == nil {
			return
		}
	case "identifier", "simple_identifier", "type_identifier", "field_identifier", "property_identifier", "name":
		rest := bytes.TrimLeft(s.data[n.EndByte():], " \t\r\n")
		if len(rest) == 0 || rest[0] != '(' {
			return
		}
	default:
		return
	}
	s.links.add(int(n.StartByte()), int(n.EndByte()))
}
