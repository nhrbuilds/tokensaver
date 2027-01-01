package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
)

// A refusal either carries a complete call that succeeds on this server and
// covers the whole requested selection, or says that there is none. This step
// sits closest to the SDK: it sees schema errors and handler errors, and runs
// a candidate through the same schema, profile and path checks as any call
// before printing it. Probes are not measured.

const noReplacement = "No replacement call keeps this request."

// maxWalk bounds the search for a bare file name. Past it no name is offered,
// because a second match could not be ruled out.
const maxWalk = 20000

func (c Config) recovery(ops func() []string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok || call.Params == nil || call.Params.Name != "condense" {
				return next(ctx, method, req)
			}
			event := analytics.CurrentEvent(ctx)
			if event == nil { // unmeasured server: the category is still needed
				event = &analytics.Event{}
				ctx = analytics.WithEvent(ctx, event)
			}
			result, err := next(ctx, method, req)
			reply, ok := result.(*mcp.CallToolResult)
			if err != nil || !ok || reply == nil || !reply.IsError || len(reply.Content) != 1 {
				return result, err
			}
			content, ok := reply.Content[0].(*mcp.TextContent)
			if !ok {
				return result, err
			}
			p := prober{config: c, ctx: ctx, next: next, call: call, ops: ops()}
			if text := p.explain(content.Text, event.Kind); text != content.Text {
				copyOf, textCopy := *reply, *content
				textCopy.Text = text
				copyOf.Content = []mcp.Content{&textCopy}
				return &copyOf, nil
			}
			return result, err
		}
	}
}

type prober struct {
	config Config
	ctx    context.Context
	next   mcp.MethodHandler
	call   *mcp.CallToolRequest
	ops    []string
}

// works reports whether these arguments succeed on this server.
func (p prober) works(args json.RawMessage) bool {
	_, ok := p.probe(args)
	return ok
}

// probe runs a call without recording it and returns the text of a success.
func (p prober) probe(args json.RawMessage) (string, bool) {
	call, params := *p.call, *p.call.Params
	params.Arguments = args
	call.Params = &params
	result, err := p.next(analytics.WithEvent(p.ctx, &analytics.Event{}), "tools/call", &call)
	reply, ok := result.(*mcp.CallToolResult)
	if err != nil || !ok || reply == nil || reply.IsError || len(reply.Content) != 1 {
		return "", false
	}
	content, ok := reply.Content[0].(*mcp.TextContent)
	if !ok {
		return "", false
	}
	return content.Text, true
}

// explain returns the refusal the caller should read.
func (p prober) explain(text, kind string) string {
	schema := strings.HasPrefix(text, `validating "arguments"`)
	// An empty category means the SDK refused the call before any handler.
	// A literal search over the budget is recorded as a tool failure.
	over := !schema && (kind == analytics.KindBudget || kind == analytics.KindTool && overMatches(text))
	if !schema && !over && kind != analytics.KindArguments && kind != analytics.KindNotFound &&
		kind != analytics.KindDenied && kind != analytics.KindTool {
		return text // canceled or a failed command
	}
	var args arguments
	if json.Unmarshal(p.call.Params.Arguments, &args) != nil || args == nil {
		args = arguments{}
	}
	op, _ := args.text("op")
	if !schema && (op == "shell" || op == "analytics") {
		return text // the reply can hold command output
	}
	if over {
		return p.overBudget(text, args, op)
	}
	original := text
	switch {
	case schema:
		text = shortSchemaError(text)
	case op != "batch": // a batch reply holds file content
		if kind == analytics.KindArguments {
			// A template with placeholders is not a call.
			text = strings.TrimSpace(strings.ReplaceAll(text, columnHint, ""))
		}
		if at := strings.Index(text, `{"op":`); at >= 0 {
			// The handler offered a call. Keep it only when it works and no
			// part of the selection was left out of it.
			var offered json.RawMessage
			narrowed := args.has("start_line") || args.has("end_line") || args.has("files")
			if !narrowed && json.NewDecoder(strings.NewReader(text[at:])).Decode(&offered) == nil && p.works(offered) {
				return original
			}
			if end := strings.LastIndex(text[:at], ". "); end >= 0 {
				text = text[:end]
			}
		}
	}
	if found, note := p.replacement(args); found != nil {
		out := sentence(text) + " Use " + string(found)
		if note != "" {
			out += " (" + note + ")"
		}
		return out
	}
	if schema || kind == analytics.KindArguments || strings.Contains(text, "JSON pointer starting with /") {
		return sentence(text) + " " + noReplacement
	}
	return original
}

func sentence(s string) string {
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s + "."
}

// shortSchemaError names the field and the problem of an SDK validation error
// without echoing the value that was sent.
func shortSchemaError(text string) string {
	var field []string
	for _, part := range strings.Split(text, "validating /properties/")[1:] {
		name, _, _ := strings.Cut(part, ":")
		field = append(field, strings.ReplaceAll(strings.ReplaceAll(name, "/items/properties/", "."), "/items", ""))
	}
	where := "arguments"
	if len(field) > 0 {
		where = field[len(field)-1]
	}
	// short echoes a value only when it cannot be large.
	short := func(before, after string) string {
		_, rest, ok := strings.Cut(text, before)
		if !ok {
			return ""
		}
		value, _, ok := strings.Cut(rest, after)
		if !ok || len(value) > 40 || strings.ContainsFunc(value, unicode.IsControl) {
			return ""
		}
		return value
	}
	listed := func(marker string) (string, bool) {
		_, rest, ok := strings.Cut(text, marker)
		if !ok {
			return "", false
		}
		rest, _, _ = strings.Cut(rest, "]")
		rest = strings.ReplaceAll(strings.TrimPrefix(rest, "["), `"`, "")
		if len(rest) > 80 {
			rest = "too many to list"
		}
		return rest, true
	}
	if names, ok := listed("unexpected additional properties "); ok {
		return names + ": unknown field"
	}
	if names, ok := listed("required: missing properties: "); ok {
		return names + ": required"
	}
	if _, values, ok := strings.Cut(text, "does not equal any of: "); ok {
		if value := short("enum: ", " does not equal any of"); value != "" {
			where += ": " + strconv.Quote(value) + " is not allowed"
		}
		return where + ": use one of " + strings.Trim(values, "[]")
	}
	if at := strings.LastIndex(text, ", want "); at >= 0 {
		want := strings.TrimPrefix(text[at+len(", want "):], "one of ")
		out := where + ": want " + strings.TrimPrefix(strings.Trim(want, `"`), "null, ")
		if got := short(`has type "`, `"`); got != "" {
			out += ", got " + got
		}
		return out
	}
	return where + ": invalid value"
}

// replacement returns a working call for the same selection, or nil. The note
// says what the call returns beyond the request.
func (p prober) replacement(sent arguments) (json.RawMessage, string) {
	a := arguments{}
	for key, value := range sent {
		if string(value) != "null" {
			a[key] = value
		}
	}
	// A view or delta probe would store a digest of text the caller never
	// received, so only page requests are tried.
	if since, isText := a.text("since"); a.has("since") && (!isText || since != "" && since != "page" && !strings.HasPrefix(since, "page:")) {
		return nil, ""
	}
	op, ok := a.text("op")
	if !a.has("op") {
		op, ok = inferOp(a)
		if ok {
			a.set("op", op)
		}
	}
	// Never a command, and never an op that writes or reads other state.
	if !ok || !slices.Contains(p.ops, op) || slices.Contains([]string{"shell", "analytics", "snapshot", "log"}, op) {
		return nil, ""
	}
	fixTypes(a)
	if p.config.Focus && op != "brief" {
		delete(a, "task")
	}
	fixName(a, op)
	var notes []string
	root, err := os.OpenRoot(p.config.Root)
	if err != nil {
		return nil, ""
	}
	defer root.Close()
	f := fixer{root: root, base: p.config.Root, ctx: p.ctx}
	switch op {
	case "locate":
		if file, ok := a.text("path"); ok && f.regular(file) {
			if a = fileSearch(a); a == nil {
				return nil, ""
			}
			a.set("path", filepath.ToSlash(f.relative(file)))
		}
	case "json":
		if !p.pointers(a, &f) {
			return nil, ""
		}
	case "read", "select", "except", "pack", "batch":
		if a.has("paths") || len(a["path"]) > 0 && a["path"][0] == '[' {
			if a = severalPaths(a, op); a == nil {
				return nil, ""
			}
		}
		if a.has("files") {
			if !f.entries(a) {
				return nil, ""
			}
		} else {
			note := f.selector(a, op)
			if note != "" {
				notes = append(notes, note)
			}
			// read cannot combine a literal with a range; select returns both.
			if op == "read" && a.has("match") && a.has("start_line") && a.has("end_line") && !a.has("cache") && !a.has("since") {
				a.set("op", "select")
				notes = append(notes, "returns the range and every matching line")
			}
		}
	}
	// Caching changes no selection, and some combinations refuse it.
	delete(a, "cache")
	out, err := encodeCall(a)
	if err != nil {
		return nil, ""
	}
	out = repairArguments(out, p.ops, p.config.Focus)
	var repaired arguments
	if json.Unmarshal(out, &repaired) != nil {
		return nil, ""
	}
	if out, err = encodeCall(repaired); err != nil || sameArguments(repaired, sent) || !p.works(out) {
		return nil, ""
	}
	return out, strings.Join(notes, "; ")
}

// encodeCall prints op first, as every call in these messages does.
func encodeCall(a arguments) (json.RawMessage, error) {
	rest := arguments{}
	for key, value := range a {
		if key != "op" {
			rest[key] = value
		}
	}
	op, err := json.Marshal(a["op"])
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(rest)
	if err != nil {
		return nil, err
	}
	out := append([]byte(`{"op":`), op...)
	if len(rest) > 0 {
		out = append(out, ',')
	}
	return append(out, body[1:]...), nil
}

func sameArguments(a, b arguments) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// inferOp reads an op from a call that names literals and no op.
func inferOp(a arguments) (string, bool) {
	switch {
	case a.has("path") && a.has("args") && a.onlyKeys("path", "match", "args", "context", "start_line", "end_line"):
		return "select", true
	case (a.has("match") || a.has("args")) && a.onlyKeys("match", "args"):
		return "locate", true
	}
	return "", false
}

// fixTypes converts values with one reading in the field's type.
func fixTypes(a arguments) {
	for _, key := range []string{"source", "cache", "diagnostics", "global", "strip_noise"} {
		if s, ok := a.text(key); ok && (s == "true" || s == "false") {
			a.set(key, s == "true")
		}
	}
	if s, ok := a.text("args"); ok && s != "" {
		a.set("args", []string{s})
	}
	if s, ok := a.text("files"); ok && s != "" {
		a.set("files", []map[string]string{{"path": s}})
	}
}

// fixName corrects a mode that is one edit from exactly one mode of the op.
func fixName(a arguments, op string) {
	var modes []string
	switch op {
	case "locate":
		modes = []string{"summary", "counts", "columns", "deps", "deps-counts", "deps-summary", "deps-columns"}
	case "select":
		modes = []string{"values", "capture", "columns", "duplicates", "changes"}
	}
	name, ok := a.text("name")
	if !ok || name == "" || slices.Contains(modes, name) {
		return
	}
	var near []string
	for _, mode := range modes {
		if oneEdit(strings.ToLower(name), mode) {
			near = append(near, mode)
		}
	}
	if len(near) == 1 {
		a.set("name", near[0])
	}
}

// oneEdit reports whether at most one inserted, removed or changed byte
// separates a and b.
func oneEdit(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) == len(b) {
		return i == len(a) || a[i+1:] == b[i+1:]
	}
	return a[i:] == b[i+1:]
}

// fileSearch turns a locate on one file into the call that searches it, or
// nil when the requested mode has no equivalent for a file.
func fileSearch(a arguments) arguments {
	if !a.onlyKeys("op", "path", "match", "args", "name", "context", "language", "max_lines", "max_chars") ||
		a.has("match") == a.has("args") {
		return nil
	}
	literals, ok := nonEmptyStrings(a["args"])
	if match, isText := a.text("match"); isText && match != "" {
		literals, ok = []string{match}, true
	}
	if !ok || len(literals) > maxLiterals {
		return nil
	}
	name, _ := a.text("name")
	switch {
	case name == "" && !a.has("context"):
	case name == "columns" && a.has("context"):
	default:
		return nil
	}
	delete(a, "language")
	delete(a, "args")
	delete(a, "match")
	op := "select"
	if len(literals) == 1 {
		a.set("match", literals[0])
		if name == "" {
			op = "read"
		}
	} else {
		a.set("args", literals)
	}
	a.set("op", op)
	return a
}

// severalPaths turns a list of files into batch or select entries.
func severalPaths(a arguments, op string) arguments {
	key := "paths"
	if !a.has(key) {
		key = "path"
	} else if a.has("path") {
		return nil
	}
	paths, ok := nonEmptyStrings(a[key])
	if !ok || len(paths) < 2 || !a.onlyKeys("op", key, "match", "args", "context", "max_lines", "max_chars") {
		return nil
	}
	var literals []string
	if match, ok := a.text("match"); ok && match != "" && !a.has("args") {
		literals = []string{match}
	} else if a.has("args") && !a.has("match") && op == "select" {
		if literals, ok = nonEmptyStrings(a["args"]); !ok {
			return nil
		}
	} else if a.has("match") || a.has("args") {
		return nil
	}
	if op != "select" {
		if op != "read" && op != "batch" {
			return nil
		}
		op = "batch"
	} else if len(literals) == 0 {
		return nil
	}
	var entries []arguments
	for _, file := range paths {
		terms := literals
		if len(terms) == 0 {
			terms = []string{""}
		}
		for _, term := range terms {
			entry := arguments{}
			entry.set("path", file)
			if term != "" {
				entry.set("match", term)
			}
			if a.has("context") {
				entry["context"] = a["context"]
			}
			entries = append(entries, entry)
		}
	}
	delete(a, key)
	delete(a, "match")
	delete(a, "args")
	delete(a, "context")
	a.set("op", op)
	a.set("files", entries)
	return a
}

type fixer struct {
	root *os.Root
	base string
	ctx  context.Context
}

// relative is the root-relative form of a path the server would accept.
func (f fixer) relative(name string) string {
	if filepath.IsAbs(name) {
		if rel, err := filepath.Rel(f.base, name); err == nil {
			return rel
		}
	}
	return name
}

func (f fixer) regular(name string) bool {
	info, err := f.root.Stat(f.relative(name))
	return err == nil && info.Mode().IsRegular()
}

// lines counts the lines of a regular file, without a trailing empty one.
func (f fixer) lines(name string) (int, bool) {
	if !f.regular(name) {
		return 0, false
	}
	file, err := f.root.Open(f.relative(name))
	if err != nil {
		return 0, false
	}
	defer file.Close()
	buf := make([]byte, 32<<10)
	count, last := 0, byte('\n')
	for f.ctx.Err() == nil {
		n, err := file.Read(buf)
		if n > 0 {
			count += bytes.Count(buf[:n], []byte{'\n'})
			last = buf[n-1]
		}
		if err == io.EOF {
			if last != '\n' {
				count++
			}
			return count, true
		}
		if err != nil {
			break
		}
	}
	return 0, false
}

func (f fixer) entries(a arguments) bool {
	var entries []arguments
	if json.Unmarshal(a["files"], &entries) != nil {
		return true // the probe judges the list as sent
	}
	op, _ := a.text("op")
	for _, entry := range entries {
		if entry == nil {
			return false
		}
		f.selector(entry, op)
	}
	a.set("files", entries)
	return true
}

// selector repairs one path with its range and context. The note says when
// the completed range may cover more than was meant.
func (f fixer) selector(a arguments, op string) string {
	name, ok := a.text("path")
	if !ok || name == "" {
		return ""
	}
	name = f.path(a, name, op)
	if op == "read" || op == "pack" || op == "batch" {
		if !a.has("match") && !a.has("args") && !a.has("start_line") && !a.has("end_line") {
			delete(a, "context") // surrounds nothing
		}
	}
	if op == "pack" || !a.has("start_line") && !a.has("end_line") {
		return ""
	}
	total, ok := f.lines(name)
	if !ok || total == 0 {
		return ""
	}
	number := func(key string) (int, bool) {
		var n int
		return n, a.has(key) && json.Unmarshal(a[key], &n) == nil
	}
	note := ""
	start, hasStart := number("start_line")
	end, hasEnd := number("end_line")
	if hasStart && start == 0 {
		start = 1
		a.set("start_line", start)
	}
	switch {
	case hasStart && !a.has("end_line") && start >= 1 && start <= total:
		end, hasEnd = total, true
		a.set("end_line", end)
		note = "runs to the end of the file"
	case hasEnd && !a.has("start_line") && end >= 1:
		start, hasStart = 1, true
		a.set("start_line", start)
		note = "starts at line 1"
	}
	if hasStart && hasEnd && start >= 1 && start <= total && end > total {
		a.set("end_line", total)
	}
	return note
}

// path returns the file a path that names nothing clearly meant, and stores
// it: a path:line suffix, a root-style path or a unique bare name. Anything
// else stays as sent.
func (f fixer) path(a arguments, name, op string) string {
	if _, err := f.root.Stat(f.relative(name)); err == nil {
		return name
	}
	set := func(found string) string {
		a.set("path", found)
		return found
	}
	if at := strings.LastIndexByte(name, ':'); at > 0 && op != "pack" &&
		!a.has("start_line") && !a.has("end_line") && !a.has("match") && !a.has("args") {
		first, last, ranged := strings.Cut(name[at+1:], "-")
		if !ranged {
			last = first
		}
		start, startOK := decimal(first)
		end, endOK := decimal(last)
		if startOK && endOK && f.regular(name[:at]) {
			a.set("start_line", start)
			a.set("end_line", end)
			return set(name[:at])
		}
	}
	if inside := strings.TrimLeft(name, "/"); inside != name && filepath.IsLocal(inside) && f.regular(inside) {
		return set(inside)
	}
	if !strings.ContainsFunc(name, func(r rune) bool { return r == '/' || r == filepath.Separator || unicode.IsControl(r) }) {
		if found, ok := f.only(name); ok {
			return set(found)
		}
	}
	return name
}

var errStopWalk = errors.New("stop")

// only finds the single regular file in the project with this base name.
func (f fixer) only(name string) (string, bool) {
	var found []string
	seen := 0
	err := fs.WalkDir(f.root.FS(), ".", func(at string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err // an unread directory could hold a second match
		}
		if seen++; seen > maxWalk || f.ctx.Err() != nil {
			return errStopWalk
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return fs.SkipDir
		}
		if entry.Type().IsRegular() && path.Base(at) == name {
			if found = append(found, at); len(found) > 1 {
				return errStopWalk
			}
		}
		return nil
	})
	if err != nil || len(found) != 1 {
		return "", false
	}
	return found[0], true
}

// pointers completes JSON pointers sent without a leading slash. A name can
// mean one key or a dotted chain; it is used only when exactly one resolves.
func (p prober) pointers(a arguments, f *fixer) bool {
	name, ok := a.text("path")
	if !ok || name == "" {
		return true
	}
	name = f.path(a, name, "pack")
	sent, ok := nonEmptyStrings(a["args"])
	if single, isText := a.text("pointer"); isText && !a.has("args") {
		sent, ok = []string{single}, true
	}
	if !ok || len(sent) > maxLiterals {
		return true
	}
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	fixed := slices.Clone(sent)
	for i, pointer := range sent {
		if strings.HasPrefix(pointer, "/") {
			continue
		}
		readings := []string{"/" + escape.Replace(pointer)}
		parts := strings.Split(pointer, ".")
		for j := range parts {
			parts[j] = escape.Replace(parts[j])
		}
		if chain := "/" + strings.Join(parts, "/"); chain != readings[0] {
			readings = append(readings, chain)
		}
		var resolved []string
		for _, reading := range readings {
			probe := arguments{}
			probe.set("op", "json")
			probe.set("path", name)
			probe.set("args", []string{reading})
			if raw, err := encodeCall(probe); err == nil && p.works(raw) {
				resolved = append(resolved, reading)
			}
		}
		if len(resolved) != 1 {
			return false
		}
		fixed[i] = resolved[0]
	}
	if a.has("args") {
		a.set("args", fixed)
	} else if a.has("pointer") {
		a.set("pointer", fixed[0])
	}
	return true
}
