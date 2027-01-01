package dialect

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode/utf8"
)

const maxJSONDepth = 128

type nodeKind uint8

const (
	kindOther nodeKind = iota
	kindObject
	kindArray
	kindString
)

type jsonNode struct {
	kind   nodeKind
	start  int
	end    int
	object map[string]*jsonNode
	array  []*jsonNode
	text   string
}

type edit struct {
	start     int
	end       int
	text      string
	toolBytes ToolBytes
}

type parser struct {
	data []byte
	pos  int
}

func parseJSON(data []byte) (*jsonNode, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("invalid UTF-8 in JSON")
	}
	p := parser{data: data}
	root, err := p.parseValue(0)
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.pos != len(p.data) {
		return nil, errors.New("trailing JSON data")
	}
	return root, nil
}

func (p *parser) skipSpace() {
	for p.pos < len(p.data) {
		switch p.data[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		default:
			return
		}
	}
}

func (p *parser) consume(c byte) bool {
	if p.pos < len(p.data) && p.data[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *parser) parseValue(depth int) (*jsonNode, error) {
	if depth > maxJSONDepth {
		return nil, errors.New("JSON nesting is too deep")
	}
	p.skipSpace()
	if p.pos >= len(p.data) {
		return nil, errors.New("unexpected end of JSON")
	}
	switch p.data[p.pos] {
	case '{':
		return p.parseObject(depth)
	case '[':
		return p.parseArray(depth)
	case '"':
		return p.parseString()
	default:
		return p.parseLiteral()
	}
}

func (p *parser) parseObject(depth int) (*jsonNode, error) {
	start := p.pos
	p.pos++
	node := &jsonNode{kind: kindObject, start: start, object: make(map[string]*jsonNode)}
	p.skipSpace()
	if p.consume('}') {
		node.end = p.pos
		return node, nil
	}
	for {
		p.skipSpace()
		key, err := p.parseString()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if !p.consume(':') {
			return nil, errors.New("expected colon after object key")
		}
		value, err := p.parseValue(depth + 1)
		if err != nil {
			return nil, err
		}
		if _, exists := node.object[key.text]; exists {
			return nil, errors.New("duplicate object key")
		}
		node.object[key.text] = value
		p.skipSpace()
		if p.consume('}') {
			node.end = p.pos
			return node, nil
		}
		if !p.consume(',') {
			return nil, errors.New("expected comma or object end")
		}
	}
}

func (p *parser) parseArray(depth int) (*jsonNode, error) {
	start := p.pos
	p.pos++
	node := &jsonNode{kind: kindArray, start: start}
	p.skipSpace()
	if p.consume(']') {
		node.end = p.pos
		return node, nil
	}
	for {
		value, err := p.parseValue(depth + 1)
		if err != nil {
			return nil, err
		}
		node.array = append(node.array, value)
		p.skipSpace()
		if p.consume(']') {
			node.end = p.pos
			return node, nil
		}
		if !p.consume(',') {
			return nil, errors.New("expected comma or array end")
		}
	}
}

func (p *parser) parseString() (*jsonNode, error) {
	start := p.pos
	if p.pos >= len(p.data) || p.data[p.pos] != '"' {
		return nil, errors.New("expected JSON string")
	}
	p.pos++
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		switch {
		case c == '"':
			p.pos++
			var text string
			if err := json.Unmarshal(p.data[start:p.pos], &text); err != nil {
				return nil, err
			}
			return &jsonNode{kind: kindString, start: start, end: p.pos, text: text}, nil
		case c == '\\':
			p.pos++
			if p.pos >= len(p.data) {
				return nil, errors.New("unterminated JSON escape")
			}
			p.pos++
		case c < 0x20:
			return nil, errors.New("control character in JSON string")
		default:
			p.pos++
		}
	}
	return nil, errors.New("unterminated JSON string")
}

func (p *parser) parseLiteral() (*jsonNode, error) {
	start := p.pos
	for p.pos < len(p.data) && !isJSONDelimiter(p.data[p.pos]) {
		p.pos++
	}
	if start == p.pos {
		return nil, errors.New("expected JSON value")
	}
	var value any
	if err := json.Unmarshal(p.data[start:p.pos], &value); err != nil {
		return nil, err
	}
	return &jsonNode{kind: kindOther, start: start, end: p.pos}, nil
}

func isJSONDelimiter(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', ',', ']', '}':
		return true
	default:
		return false
	}
}

func applyEdits(data []byte, edits []edit) ([]byte, error) {
	if len(edits) == 0 {
		return data, nil
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out bytes.Buffer
	last := 0
	for _, e := range edits {
		if e.start < last || e.start < 0 || e.end < e.start || e.end > len(data) {
			return nil, errors.New("overlapping JSON edits")
		}
		out.Write(data[last:e.start])
		out.WriteString(e.text)
		last = e.end
	}
	out.Write(data[last:])
	return out.Bytes(), nil
}

func encodeJSONString(text string) (string, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(text); err != nil {
		return "", err
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}
