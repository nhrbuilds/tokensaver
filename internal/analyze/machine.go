package analyze

import (
	"bytes"
	"strings"
)

// MachineView is the view to print for a command whose injected flag made raw a
// machine document that name's reducer understood: the reducer's text followed
// by whatever the tool printed around the document, such as a warning or a
// crash message. complete selects the unfolded findings, for a reader who
// cannot recall the report.
func MachineView(name string, res Result, raw []byte, complete bool) string {
	text := res.Text
	if complete && res.Complete != "" {
		text = res.Complete
	}
	if rest := strings.TrimSpace(string(outsideDocument(name, raw))); rest != "" {
		text += "\n" + rest
	}
	return text
}

// outsideDocument returns raw without the machine document.
func outsideDocument(name string, raw []byte) []byte {
	doc := extractJSONValue(raw)
	i := bytes.Index(raw, doc)
	if len(doc) == 0 || i < 0 {
		return nil
	}
	return append(append([]byte(nil), raw[:i]...), raw[i+len(doc):]...)
}
