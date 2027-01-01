package patch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

// StructuredDiff accepts the object returned by a schema-constrained client.
// Keep the original JSON values intact so Diff rejects the same malformed
// strings, coordinates and stale snapshots as for hand-written arrays.
func StructuredDiff(files, context []File, response []byte, create ...string) (string, error) {
	edits, err := structuredArray(response, "target", "old", "new")
	if err != nil {
		return "", err
	}
	return Diff(files, context, edits, create...)
}

// StructuredLineDiff accepts only individual matched lines from the bound snapshot.
func StructuredLineDiff(files, context []File, matches []string, response []byte) (string, error) {
	if err := ValidateMatches(matches); err != nil {
		return "", err
	}
	data, err := structuredArray(response, "target", "line", "relative")
	if err != nil {
		return "", err
	}
	edits, err := parseProposal(data, RelativeBase(files, context, matches))
	if err != nil {
		return "", err
	}
	return coordinateDiff(files, edits, matches, true, nil)
}

// StructuredNumberedDiff accepts inclusive original ranges from complete targets.
func StructuredNumberedDiff(files, context []File, response []byte) (string, error) {
	edits, err := structuredArray(response, "target", "first", "last", "new")
	if err != nil {
		return "", err
	}
	return NumberedDiff(files, context, edits)
}

func structuredArray(response []byte, names ...string) ([]byte, error) {
	if len(response) > MaxResponse || !utf8.Valid(response) || !json.Valid(response) {
		return nil, errors.New("expected one UTF-8 JSON proposal up to 256 KiB")
	}
	proposal, err := fields(response, "base", "edits")
	if err != nil {
		return nil, fmt.Errorf("proposal: %w", err)
	}
	var edits []json.RawMessage
	if json.Unmarshal(proposal["edits"], &edits) != nil || edits == nil || len(edits) > 64 {
		return nil, errors.New("expected an array of at most 64 edits")
	}
	if len(edits) == 0 {
		return nil, errors.New("no changes proposed, review the task and supply missing context")
	}
	var converted bytes.Buffer
	converted.WriteByte('[')
	converted.Write(proposal["base"])
	for i, raw := range edits {
		item, err := fields(raw, names...)
		if err != nil {
			return nil, fmt.Errorf("edit %d: %w", i+1, err)
		}
		converted.WriteString(",[")
		for j, name := range names {
			if j > 0 {
				converted.WriteByte(',')
			}
			converted.Write(item[name])
		}
		converted.WriteByte(']')
	}
	converted.WriteByte(']')
	return converted.Bytes(), nil
}

// encoding/json normally accepts duplicate and differently cased keys. A
// patch must have one unambiguous interpretation, even without client checks.
// The caller has already validated a single JSON value.
func fields(raw []byte, names ...string) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("expected an object")
	}
	values := make(map[string]json.RawMessage, len(names))
	for _, name := range names {
		values[name] = nil
	}
	count := 0
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		previous, known := values[key]
		if !ok || !known || previous != nil {
			return nil, errors.New("unexpected or repeated field")
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return nil, err
		}
		values[key] = v
		count++
	}
	if count != len(names) {
		return nil, errors.New("missing required field")
	}
	return values, nil
}
