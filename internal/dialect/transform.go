// Package dialect implements cache-stable provider request transformations.
package dialect

import (
	"strings"
	"tokensaver/internal/lazyre"
)

var (
	ansiCSI = lazyre.New(`\x1b\[[0-?]*[ -/]*[@-~]`)
	ansiOSC = lazyre.New(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
)

// Normalize transforms tool-result text without reformatting the request.
// The boolean is true only when a smaller, valid transformed request is returned.
func Normalize(provider string, data []byte) ([]byte, bool) {
	out, sizes := NormalizeMeasured(provider, data)
	return out, sizes.Original > sizes.Returned
}

// ToolBytes counts the decoded UTF-8 bytes of changed tool strings only.
type ToolBytes struct {
	Original int64
	Returned int64
}

// NormalizeMeasured also measures the edits that made it into the request.
// JSON framing, escape notation and untouched strings contribute no bytes.
func NormalizeMeasured(provider string, data []byte) ([]byte, ToolBytes) {
	if provider != "anthropic" && provider != "openai" {
		return data, ToolBytes{}
	}
	root, err := parseJSON(data)
	if err != nil {
		return data, ToolBytes{}
	}
	var edits []edit
	switch provider {
	case "anthropic":
		edits = anthropicEdits(root)
	default:
		edits = openAIEdits(root)
	}
	if len(edits) == 0 {
		return data, ToolBytes{}
	}
	out, err := applyEdits(data, edits)
	if err != nil || len(out) >= len(data) {
		return data, ToolBytes{}
	}
	var sizes ToolBytes
	for _, e := range edits {
		sizes.Original += e.toolBytes.Original
		sizes.Returned += e.toolBytes.Returned
	}
	return out, sizes
}

func anthropicEdits(root *jsonNode) []edit {
	messages := child(root, "messages")
	if messages == nil || messages.kind != kindArray {
		return nil
	}
	names := make(map[string]string)
	ambiguous := make(map[string]bool)
	for _, message := range messages.array {
		content := child(message, "content")
		if content == nil || content.kind != kindArray {
			continue
		}
		for _, block := range content.array {
			if textChild(block, "type") != "tool_use" {
				continue
			}
			id, name := textChild(block, "id"), textChild(block, "name")
			registerToolName(names, ambiguous, id, name)
		}
	}
	var edits []edit
	for _, message := range messages.array {
		content := child(message, "content")
		if content == nil || content.kind != kindArray {
			continue
		}
		for _, block := range content.array {
			if textChild(block, "type") != "tool_result" {
				continue
			}
			id := textChild(block, "tool_use_id")
			name := names[id]
			if id == "" || ambiguous[id] || name == "" || excludedTool(name) {
				continue
			}
			normalizeContainer(child(block, "content"), &edits)
		}
	}
	return edits
}

func openAIEdits(root *jsonNode) []edit {
	messages := child(root, "messages")
	if messages == nil || messages.kind != kindArray {
		return nil
	}
	names := make(map[string]string)
	ambiguous := make(map[string]bool)
	for _, message := range messages.array {
		calls := child(message, "tool_calls")
		if calls == nil || calls.kind != kindArray {
			continue
		}
		for _, call := range calls.array {
			id := textChild(call, "id")
			name := textChild(child(call, "function"), "name")
			registerToolName(names, ambiguous, id, name)
		}
	}
	var edits []edit
	for _, message := range messages.array {
		if textChild(message, "role") != "tool" {
			continue
		}
		id := textChild(message, "tool_call_id")
		name := names[id]
		if id == "" || ambiguous[id] || name == "" || excludedTool(textChild(message, "name")) || excludedTool(name) {
			continue
		}
		normalizeContainer(child(message, "content"), &edits)
	}
	return edits
}

func registerToolName(names map[string]string, ambiguous map[string]bool, id, name string) {
	if id == "" || name == "" {
		return
	}
	if previous, exists := names[id]; exists && previous != name {
		ambiguous[id] = true
	}
	names[id] = name
}

func excludedTool(name string) bool {
	compact := strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(name))
	for _, suffix := range []string{"readfile", "editfile", "writefile", "strreplaceeditor"} {
		if strings.HasSuffix(compact, suffix) {
			return true
		}
	}
	switch compact {
	case "read", "edit", "multiedit", "notebookedit", "notebookread", "write":
		return true
	default:
		return false
	}
}

func child(node *jsonNode, key string) *jsonNode {
	if node == nil || node.kind != kindObject {
		return nil
	}
	return node.object[key]
}

func textChild(node *jsonNode, key string) string {
	child := child(node, key)
	if child == nil || child.kind != kindString {
		return ""
	}
	return child.text
}

func normalizeContainer(node *jsonNode, edits *[]edit) {
	if node == nil {
		return
	}
	switch node.kind {
	case kindString:
		normalizeString(node, edits)
	case kindArray:
		for _, item := range node.array {
			if item.kind == kindString {
				normalizeString(item, edits)
				continue
			}
			kind := textChild(item, "type")
			if kind == "" || kind == "text" || kind == "output_text" {
				normalizeString(child(item, "text"), edits)
			}
		}
	}
}

func normalizeString(node *jsonNode, edits *[]edit) {
	if node == nil || node.kind != kindString {
		return
	}
	normalized := normalizeText(node.text)
	if normalized == node.text {
		return
	}
	encoded, err := encodeJSONString(normalized)
	if err != nil {
		return
	}
	*edits = append(*edits, edit{
		start: node.start, end: node.end, text: encoded,
		toolBytes: ToolBytes{Original: int64(len(node.text)), Returned: int64(len(normalized))},
	})
}

// normalizeText strips terminal escapes only. It is deliberately lossless:
// blank lines and content are never collapsed, so a tool result that is sent
// back by the provider can be verified byte for byte against what the model
// produced, which keeps the prompt cache stable and the cache key honest.
func normalizeText(text string) string {
	text = ansiOSC.ReplaceAllString(text, "")
	text = ansiCSI.ReplaceAllString(text, "")
	return text
}
