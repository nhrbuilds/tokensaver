package inspect

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/markdown"
)

// MarkdownSections returns complete, uniquely addressed sections in file order.
// Anchors are plain fragments or slash-separated suffixes of heading paths,
// such as "install/linux/start". A selected parent includes its descendants,
// even when a descendant is also requested.
func MarkdownSections(ctx context.Context, data []byte, anchors []string) (out []SourceRange, err error) {
	defer func() {
		if reason := recover(); reason != nil {
			out = nil
			err = fmt.Errorf("markdown parser failed: %v", reason)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(anchors) == 0 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("expected Markdown text and at least one anchor")
	}
	wanted := make(map[string][]string)
	components := make(map[string]string)
	maxLength := 0
	for _, anchor := range anchors {
		key := strings.ToLower(anchor)
		if strings.Count(key, "/") >= 6 {
			return nil, fmt.Errorf("Markdown anchor exceeds six heading levels")
		}
		parts := strings.Split(key, "/")
		for _, part := range parts {
			if part == "" {
				return nil, fmt.Errorf("empty Markdown anchor component")
			}
			components[part] = part
			maxLength = max(maxLength, len(part))
		}
		wanted[key] = parts
	}

	// The grammar requires a newline after a final ATX heading. Keep all
	// offsets relative to the original file and never modify the caller's bytes.
	input := data
	if len(data) > 0 && data[len(data)-1] != '\n' {
		input = append(data[:len(data):len(data)], '\n')
	}
	grammar := markdown.Language()
	parser := ts.NewParser(grammar)
	var cancelled uint32
	stop := context.AfterFunc(ctx, func() { atomic.StoreUint32(&cancelled, 1) })
	defer stop()
	parser.SetCancellationFlag(&cancelled)
	deadline, _ := ctx.Deadline()
	parser.SetTimeoutMicros(uint64(max(1, time.Until(deadline).Microseconds())))
	tree, err := parser.Parse(input)
	if tree != nil {
		defer tree.Release()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if tree == nil || tree.ParseStoppedEarly() || tree.RootNode() == nil {
		return nil, fmt.Errorf("incomplete Markdown parse")
	}
	root := tree.RootNode()
	if root.Type(grammar) != "document" || root.HasErrorOrMissing() || int(root.EndByte()) != len(input) {
		return nil, fmt.Errorf("invalid Markdown parse")
	}

	// Setext headings may occur inside a section without starting a new
	// section node. Close a selection by heading level, not by node extent.
	active := 0
	var path markdownAncestry
	var scratch bytes.Buffer
	found := make(map[string]bool)
	ts.Walk(root, func(n *ts.Node, _ int) ts.WalkAction {
		if err = ctx.Err(); err != nil {
			return ts.WalkStop
		}
		switch n.Type(grammar) {
		case "document", "section":
			return ts.WalkContinue
		case "atx_heading", "setext_heading":
			// Only document-level headings delimit sections.
		default:
			return ts.WalkSkipChildren
		}
		level, title := markdownHeading(n, grammar, input)
		start := int(n.StartByte())
		line := int(n.StartPoint().Row) + 1
		if level < 1 || level > 6 || start >= len(data) || (start > 0 && data[start-1] != '\n') {
			err = fmt.Errorf("invalid Markdown heading")
			return ts.WalkStop
		}
		if active != 0 && level <= active {
			last := &out[len(out)-1]
			last.End, last.Last = start, line-1
			active = 0
		}
		fragment := markdownFragment(title, &scratch, components, maxLength)
		path.push(level, fragment)
		if fragment == "" {
			return ts.WalkSkipChildren
		}
		for key, parts := range wanted {
			if !path.matches(parts) {
				continue
			}
			if found[key] {
				err = fmt.Errorf("ambiguous Markdown anchor %q", key)
				return ts.WalkStop
			}
			found[key] = true
			if active == 0 {
				active = level
				out = append(out, SourceRange{Start: start, First: line})
			}
		}
		return ts.WalkSkipChildren
	})
	if err != nil {
		return nil, err
	}
	for key := range wanted {
		if !found[key] {
			return nil, fmt.Errorf("Markdown anchor %q not found", key)
		}
	}
	if active != 0 {
		last := &out[len(out)-1]
		last.End = len(data)
		last.Last = bytes.Count(input, []byte("\n"))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Keep one entry per actual ancestor. Even unrelated or untitled headings
// occupy a slot so a qualified anchor cannot skip over them.
type markdownAncestry struct {
	levels [6]int
	names  [6]string
	depth  int
}

func (path *markdownAncestry) push(level int, name string) {
	for path.depth > 0 && path.levels[path.depth-1] >= level {
		path.depth--
	}
	path.levels[path.depth] = level
	path.names[path.depth] = name
	path.depth++
}

func (path *markdownAncestry) matches(parts []string) bool {
	return len(parts) <= path.depth && slices.Equal(path.names[path.depth-len(parts):path.depth], parts)
}

func markdownHeading(n *ts.Node, grammar *ts.Language, input []byte) (int, []byte) {
	if n.Type(grammar) == "atx_heading" {
		marker := n.NamedChild(0)
		level := bytes.Count(input[marker.StartByte():marker.EndByte()], []byte("#"))
		if inline := n.NamedChild(1); inline != nil {
			return level, input[inline.StartByte():inline.EndByte()]
		}
		return level, nil
	}
	paragraph := n.NamedChild(0)
	title := input[paragraph.StartByte():paragraph.EndByte()]
	switch n.NamedChild(1).Type(grammar) {
	case "setext_h1_underline":
		return 1, title
	case "setext_h2_underline":
		return 2, title
	}
	return 0, nil
}

// Only retain fragments present in the request. Normalize a heading once,
// bounding scratch space by the longest component, even for large parents.
func markdownFragment(title []byte, scratch *bytes.Buffer, components map[string]string, maxLength int) string {
	scratch.Reset()
	space := false
	for len(title) > 0 {
		r, width := utf8.DecodeRune(title)
		title = title[width:]
		switch {
		case unicode.IsSpace(r):
			space = scratch.Len() > 0
			continue
		case unicode.IsLetter(r), unicode.IsDigit(r):
			r = unicode.ToLower(r)
		case r != '-' && r != '_':
			continue
		}
		if space {
			scratch.WriteByte('-')
			space = false
		}
		scratch.WriteRune(r)
		if scratch.Len() > maxLength {
			return ""
		}
	}
	return components[string(scratch.Bytes())]
}
