package inspect

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"tokensaver/internal/lazyre"

	ts "github.com/odvcencio/gotreesitter"
)

var scriptLanguage = lazyre.New(`(?i)\blang\s*=\s*["']?([\w-]+)`)
var sectionName = lazyre.New(`^\s*['"]([a-zA-Z0-9_.-]+)['"]`)

func (s *syntax) template(ctx context.Context, n *ts.Node, typ string) error {
	switch typ {
	case "script_element":
		lang := "javascript"
		for i := 0; i < n.NamedChildCount(); i++ {
			child := n.NamedChild(i)
			switch s.kind(child) {
			case "start_tag":
				if m := scriptLanguage.FindStringSubmatch(child.Text(s.data)); len(m) > 0 {
					switch strings.ToLower(m[1]) {
					case "ts", "typescript":
						lang = "typescript"
					case "tsx":
						lang = "tsx"
					case "js", "javascript", "jsx":
					default:
						return fmt.Errorf("unsupported Vue script language %q", m[1])
					}
				}
			case "raw_text":
				list, err := insertNested(ctx, s.data, int(child.StartByte()), int(child.EndByte()), "", lang)
				if err != nil {
					return err
				}
				s.list = append(s.list, list...)
			}
		}
	case "php_statement":
		if n.NamedChildCount() > 1 && n.NamedChild(0).Text(s.data) == "@php" {
			for i := 1; i < n.NamedChildCount(); i++ {
				child := n.NamedChild(i)
				if s.kind(child) != "php_only" {
					continue
				}
				list, err := insertNested(ctx, s.data, int(child.StartByte()), int(child.EndByte()), "<?php ", "php")
				if err != nil {
					return err
				}
				s.list = append(s.list, list...)
			}
		}
	case "section":
		if n.NamedChildCount() > 1 {
			if m := sectionName.FindStringSubmatch(n.NamedChild(1).Text(s.data)); len(m) > 0 {
				s.add("section", m[1], "", n, n)
			}
		}
	}
	return nil
}

// Match literal named Laravel routes only inside PHP call expressions.
var routeName = lazyre.New(`^\(\s*['"]([a-zA-Z0-9_.-]+)['"]\s*\)$`)

func (s *syntax) route(n *ts.Node) {
	if n.NamedChildCount() != 3 || n.NamedChild(1).Text(s.data) != "name" {
		return
	}
	base := n.NamedChild(0)
	for s.kind(base) == "member_call_expression" {
		base = base.NamedChild(0)
	}
	if s.kind(base) != "scoped_call_expression" || base.NamedChildCount() < 1 {
		return
	}
	target := base.NamedChild(0).Text(s.data)
	if target != "Route" && !strings.HasSuffix(target, "\\Route") {
		return
	}
	if m := routeName.FindStringSubmatch(n.NamedChild(2).Text(s.data)); len(m) > 0 {
		for n.Parent() != nil && s.kind(n.Parent()) == "member_call_expression" {
			n = n.Parent()
		}
		if s.kind(n.Parent()) == "expression_statement" {
			n = n.Parent()
		}
		s.add("route", m[1], "", n, n)
	}
}

var razorStart = lazyre.New(`(?ms)@\*.*?\*@|<!--.*?-->|^[ \t]*@(code|functions)\s*\{`)

// Parse directive contents as C# class members. Accept a closing brace only
// when the C# parser accepts the complete wrapper, including nested blocks.
func razorBlocks(ctx context.Context, data []byte) ([]Symbol, error) {
	var list []Symbol
	const prefix = "class __Razor"
	for cursor := 0; cursor < len(data); {
		match := razorStart.FindIndex(data[cursor:])
		if match == nil {
			break
		}
		start := cursor + match[1] - 1
		if data[start] != '{' {
			cursor = start + 1
			continue
		}
		end := start + 1
		for tries := 0; ; tries++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			i := bytes.IndexByte(data[end:], '}')
			if i < 0 || tries >= 256 {
				return nil, fmt.Errorf("unresolved Razor C# block at byte %d", start)
			}
			end += i + 1
			inner, err := parseTree(ctx, "c_sharp", append([]byte(prefix), data[start:end]...))
			if err != nil || len(inner) == 0 || inner[0].Name != "__Razor" || inner[0].End != len(prefix)+end-start {
				continue
			}
			lines := bytes.Count(data[:start], []byte("\n"))
			for _, member := range inner[1:] {
				member.Start += start - len(prefix)
				member.End += start - len(prefix)
				member.First += lines
				member.Last += lines
				if member.Receiver == "__Razor" {
					member.Receiver = ""
				}
				list = append(list, member)
			}
			cursor = end
			break
		}
	}
	return list, nil
}
