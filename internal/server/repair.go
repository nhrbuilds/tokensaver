package server

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Models often send a call with one clear meaning in a shape the schema
// rejects. The repair step rewrites such a call into the canonical one before
// anything else sees it. The result then passes the same schema, profile and
// path checks as any call. It is all or nothing: when any part of a call has
// two readings, or cannot be rewritten, the original bytes go through and are
// refused as before.

// maxLiterals is the most literals one select or locate accepts.
const maxLiterals = 8

// repair rewrites the arguments of condense calls. ops is the op list of the
// profile's schema.
func (c Config) repair(ops []string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if call, ok := req.(*mcp.CallToolRequest); ok && call.Params != nil && call.Params.Name == "condense" {
				call.Params.Arguments = repairArguments(call.Params.Arguments, ops, c.Focus)
			}
			return next(ctx, method, req)
		}
	}
}

// arguments is one JSON object. Untouched values keep their original bytes.
type arguments map[string]json.RawMessage

func (a arguments) has(key string) bool { _, ok := a[key]; return ok }

// text returns a field that holds a JSON string.
func (a arguments) text(key string) (string, bool) { return jsonString(a[key]) }

func (a arguments) set(key string, value any) {
	// Strings, string slices, integers and objects of raw values only.
	a[key], _ = json.Marshal(value)
}

// onlyKeys reports whether every field is one of the named ones.
func (a arguments) onlyKeys(keys ...string) bool {
	for key := range a {
		if !slices.Contains(keys, key) {
			return false
		}
	}
	return true
}

func jsonString(raw json.RawMessage) (string, bool) {
	var s string
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// nonEmptyStrings returns a JSON array that holds only nonempty strings.
func nonEmptyStrings(raw json.RawMessage) ([]string, bool) {
	var items []json.RawMessage
	if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &items) != nil || len(items) == 0 {
		return nil, false
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, ok := jsonString(item)
		if !ok || s == "" {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

func decimal(s string) (int, bool) {
	if s == "" || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// repairArguments returns the canonical form of raw, or raw itself.
func repairArguments(raw json.RawMessage, ops []string, focus bool) json.RawMessage {
	var a arguments
	if json.Unmarshal(raw, &a) != nil || a == nil {
		return raw
	}
	r := repairer{args: a, ops: ops, focus: focus}
	if !r.run() || !r.changed {
		return raw
	}
	out, err := json.Marshal(r.args)
	if err != nil {
		return raw
	}
	return out
}

type repairer struct {
	args           arguments
	ops            []string
	focus, changed bool
	// aliases used, checked against the op once it is known
	pathAlias, patternAlias bool
}

func (r *repairer) omitNulls(a arguments, fields ...string) {
	for _, key := range fields {
		if string(a[key]) == "null" {
			delete(a, key)
			r.changed = true
		}
	}
}

// run applies every rewrite and reports false when the call must stay as sent.
func (r *repairer) run() bool {
	a := r.args
	r.omitNulls(a, "files", "args", "timeout", "strip_noise", "start_line", "end_line", "context")
	op, isText := a.text("op")
	if a.has("op") {
		if !isText {
			return false
		}
		if lower := strings.ToLower(op); !slices.Contains(r.ops, op) && slices.Contains(r.ops, lower) {
			op, r.changed = lower, true
			a.set("op", op)
		}
	}
	if !r.aliases(op) || !r.integers(a) {
		return false
	}
	if !a.has("op") {
		if !a.has("path") || !a.onlyKeys("path", "match", "context", "start_line", "end_line") {
			return false
		}
		op, r.changed = "read", true
		a.set("op", op)
	}
	if !slices.Contains(r.ops, op) {
		return false
	}
	// An op that ignores the field would run a broader call than was asked.
	if r.pathAlias {
		honors := []string{"read", "select", "except", "pack", "locate", "log", "json", "snapshot", "batch"}
		if !slices.Contains(honors, op) && !(r.focus && op == "brief") {
			return false
		}
	}
	if r.patternAlias && !slices.Contains([]string{"read", "select", "locate", "pack"}, op) {
		return false
	}
	inherited := false
	if a.has("files") && (op == "batch" || op == "select") {
		var ok bool
		if inherited, ok = r.files(); !ok {
			return false
		}
	}
	if r.pathAlias && !inherited && (op == "batch" || a.has("files")) {
		return false
	}
	if match := a["match"]; len(match) > 0 && match[0] == '[' {
		return r.matchArray(op)
	}
	r.union(op)
	return true
}

// move renames a field. A target that is already set is a conflict.
func (r *repairer) move(a arguments, from, to string, value any) bool {
	if a.has(to) {
		return false
	}
	delete(a, from)
	a.set(to, value)
	r.changed = true
	return true
}

func (r *repairer) aliases(op string) bool {
	a := r.args
	if a.has("file") {
		path, ok := a.text("file")
		if !ok || path == "" || !r.move(a, "file", "path", path) {
			return false
		}
		r.pathAlias = true
	}
	if a.has("paths") {
		paths, ok := nonEmptyStrings(a["paths"])
		if !ok || len(paths) != 1 || !r.move(a, "paths", "path", paths[0]) {
			return false
		}
		r.pathAlias = true
	}
	for _, f := range [][2]string{{"start", "start_line"}, {"end", "end_line"}} {
		if a.has(f[0]) && !r.move(a, f[0], f[1], a[f[0]]) {
			return false
		}
	}
	if a.has("lines") {
		span, ok := a.text("lines")
		first, last, found := strings.Cut(span, "-")
		start, startOK := decimal(first)
		end, endOK := decimal(last)
		if !ok || !found || !startOK || !endOK || a.has("end_line") || !r.move(a, "lines", "start_line", start) {
			return false
		}
		a.set("end_line", end)
	}
	if a.has("pattern") {
		// Only a pattern that means the same as a literal. except takes a
		// regular expression in match, so a rename there is another question.
		pattern, ok := a.text("pattern")
		if !ok || pattern == "" || op == "except" || regexp.QuoteMeta(pattern) != pattern || !r.move(a, "pattern", "match", pattern) {
			return false
		}
		r.patternAlias = true
	}
	return true
}

// integers converts integer fields sent as strings of decimal digits.
func (r *repairer) integers(a arguments) bool {
	for _, key := range []string{"start_line", "end_line", "context", "max_lines", "max_chars", "timeout"} {
		if s, ok := a.text(key); ok {
			n, ok := decimal(s)
			if !ok {
				return false
			}
			a.set(key, n)
			r.changed = true
		}
	}
	return true
}

// files repairs batch and select entries. inherited reports that the
// top-level path moved into the entries that named none.
func (r *repairer) files() (inherited, ok bool) {
	var items []json.RawMessage
	if raw := r.args["files"]; len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &items) != nil {
		return false, false
	}
	before := r.changed
	r.changed = false
	top, _ := r.args.text("path")
	var entries []arguments
	var missing []arguments
	differs, expanded := false, false
	for _, item := range items {
		var e arguments
		if name, isName := jsonString(item); isName {
			if name == "" {
				return false, false
			}
			e = arguments{}
			e.set("path", name)
			r.changed = true
		} else if json.Unmarshal(item, &e) != nil || e == nil {
			return false, false
		}
		r.omitNulls(e, "start_line", "end_line", "context", "since")
		if e.has("file") {
			path, ok := e.text("file")
			if !ok || path == "" || !r.move(e, "file", "path", path) {
				return false, false
			}
		}
		if !r.integers(e) {
			return false, false
		}
		lacks := !e.has("path")
		if path, _ := e.text("path"); !lacks && path != top {
			differs = true
		}
		split := []arguments{e}
		if e.has("args") {
			literals, ok := nonEmptyStrings(e["args"])
			// Copying a range, tag or limit to several entries would
			// change what it covers.
			if !ok || !e.onlyKeys("path", "context", "args") {
				return false, false
			}
			split = split[:0]
			for _, literal := range literals {
				one := arguments{}
				for key, value := range e {
					if key != "args" {
						one[key] = value
					}
				}
				one.set("match", literal)
				split = append(split, one)
			}
			r.changed, expanded = true, true
		}
		entries = append(entries, split...)
		if lacks {
			missing = append(missing, split...)
		}
	}
	if expanded && len(entries) > maxBatch {
		return false, false
	}
	if len(missing) > 0 {
		// The top path is a default only when no entry names another file.
		if top == "" || differs {
			return false, false
		}
		for _, e := range missing {
			e.set("path", top)
		}
		delete(r.args, "path")
		inherited, r.changed = true, true
	}
	if r.changed {
		r.args.set("files", entries)
	}
	r.changed = r.changed || before
	return inherited, true
}

// matchArray rewrites a string array in match.
func (r *repairer) matchArray(op string) bool {
	a := r.args
	literals, ok := nonEmptyStrings(a["match"])
	if !ok || len(literals) > maxLiterals || a.has("args") ||
		!slices.Contains([]string{"read", "select", "except", "locate", "pack"}, op) {
		return false
	}
	r.changed = true
	if len(literals) == 1 {
		a.set("match", literals[0])
		return true
	}
	switch op {
	case "read":
		if !slices.Contains(r.ops, "select") || !a.has("path") ||
			!a.onlyKeys("op", "path", "match", "context", "max_lines", "max_chars") {
			return false
		}
		a.set("op", "select")
	case "select":
		// Other modes read args as paths or selectors.
		if name, _ := a.text("name"); name != "" && name != "columns" {
			return false
		}
	case "locate":
	default:
		return false
	}
	delete(a, "match")
	a.set("args", literals)
	return true
}

// union merges match and args on select and locate into one literal list. A
// call it cannot merge is left for the handler to judge.
func (r *repairer) union(op string) {
	a := r.args
	match, ok := a.text("match")
	if !ok || match == "" || op != "select" && op != "locate" || a.has("files") {
		return
	}
	args, ok := nonEmptyStrings(a["args"])
	// "columns" among args is a mode word, not a literal.
	if !ok || slices.Contains(args, "columns") {
		return
	}
	if name, _ := a.text("name"); op == "select" && name != "" && name != "columns" {
		return
	}
	literals := []string{match}
	for _, arg := range args {
		if !slices.Contains(literals, arg) {
			literals = append(literals, arg)
		}
	}
	if len(literals) > maxLiterals {
		return
	}
	delete(a, "match")
	a.set("args", literals)
	r.changed = true
}
