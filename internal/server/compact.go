package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/run"
)

// The MCP surface is one tool on purpose. A client lists every tool with its
// input schema in the model's context on every session, so nine verbose
// definitions cost tokens before any work starts. One compact definition with
// an op selector keeps the whole registry reachable at a fraction of that
// cost. Handlers still receive the labels the surface had before the merge,
// so recorded analytics events stay comparable across the change.

// CondenseFile is one entry of the batch op.
type CondenseFile struct {
	Context   *int    `json:"context,omitempty"`
	Since     *string `json:"since,omitempty"`
	StartLine *int    `json:"start_line,omitempty"`
	EndLine   *int    `json:"end_line,omitempty"`
	Path      string  `json:"path"`
	Match     string  `json:"match,omitempty"`
	MaxLines  int     `json:"max_lines,omitempty"`
	MaxChars  int     `json:"max_chars,omitempty"`
}

// CondenseInput is the single tool's arguments. Fields that do not apply to
// the chosen op are ignored; only op is required. The struct carries almost
// no field descriptions because every byte here is injected into each session.
type CondenseInput struct {
	Task        string         `json:"task,omitempty"`
	Pointer     string         `json:"pointer,omitempty"`
	StartLine   *int           `json:"start_line,omitempty"`
	EndLine     *int           `json:"end_line,omitempty"`
	Op          string         `json:"op"`
	Path        string         `json:"path,omitempty"`
	Match       string         `json:"match,omitempty"`
	Command     string         `json:"command,omitempty"`
	Args        []string       `json:"args,omitempty"`
	Files       []CondenseFile `json:"files,omitempty"`
	Name        string         `json:"name,omitempty"`
	Language    string         `json:"language,omitempty"`
	Source      bool           `json:"source,omitempty"`
	Since       string         `json:"since,omitempty"`
	Context     *int           `json:"context,omitempty"`
	Cache       bool           `json:"cache,omitempty"`
	Diagnostics bool           `json:"diagnostics,omitempty"`
	MaxChars    int            `json:"max_chars,omitempty"`
	MaxLines    int            `json:"max_lines,omitempty"`
	StripNoise  *bool          `json:"strip_noise,omitempty"`
	Timeout     *int           `json:"timeout,omitempty"`
	Period      string         `json:"period,omitempty"`
	Date        string         `json:"date,omitempty"`
	By          string         `json:"by,omitempty"`
	Global      bool           `json:"global,omitempty"`
}

// registerCondense adds the tool and returns the ops the profile offers.
func (c Config) registerCondense(s *mcp.Server, slots chan struct{}) []string {
	schema, err := jsonschema.For[CondenseInput](nil)
	if err != nil {
		panic(err)
	} // static Go type
	op := schema.Properties["op"]
	op.Enum = []any{"read"}
	feature := func(enabled bool, name string, fields ...string) {
		if enabled {
			op.Enum = append(op.Enum, name)
			return
		}
		for _, field := range fields {
			delete(schema.Properties, field)
		}
	}
	inspect := c.InspectTools && !c.BatchOnly
	feature(c.Shell && !c.BatchOnly, "shell", "command", "timeout")
	if !inspect && (!c.Shell || c.BatchOnly) {
		delete(schema.Properties, "args")
	}
	feature(inspect || c.BatchOnly, "batch", "files")
	feature(inspect, "log", "diagnostics")
	feature(inspect, "brief", "task")
	feature(inspect, "locate")
	feature(inspect, "refs")
	feature(inspect, "select")
	feature(inspect, "except")
	feature(inspect, "pack")
	feature(inspect, "related")
	feature(inspect, "json", "pointer")
	feature(inspect, "symbols", "name", "language", "source")
	feature(inspect && !c.NoCache, "snapshot")
	if !inspect {
		delete(schema.Properties, "since")
	}
	feature(!c.BatchOnly && analytics.Enabled(), "analytics", "global", "by", "period", "date")
	if c.NoCache || c.BatchOnly {
		if files := schema.Properties["files"]; !inspect && files != nil {
			delete(files.Items.Properties, "since")
		}
		delete(schema.Properties, "cache")
	}
	desc := "Read: match + context (lines) or 1-based range."
	if c.BatchOnly {
		desc += " Batch: each file needs path. For verbose tests add match (e.g. FAIL) and context:2. Omit context without match."
	}
	if inspect {
		desc = "brief:task. context: lines for read/select, chars for columns/locate."
	}
	if c.Focus {
		op.Enum = []any{"brief", "read", "locate", "select"}
		for field := range schema.Properties {
			switch field {
			case "op", "task", "path", "match", "context", "start_line", "end_line", "since", "args", "name":
			default:
				delete(schema.Properties, field)
			}
		}
		desc = "brief:task incl paths. Literals only. context: lines for read/select, chars for columns/locate."
	}
	// Advertise only the value types. The repair middleware drops explicit
	// nulls from optional pointer and slice fields before schema validation.
	shrink := func(obj *jsonschema.Schema) {
		for _, field := range obj.Properties {
			if len(field.Types) == 2 && field.Types[0] == "null" {
				field.Type, field.Types = field.Types[1], nil
			}
		}
	}
	shrink(schema)
	if files := schema.Properties["files"]; files != nil {
		shrink(files.Items)
	}
	mcp.AddTool(s, &mcp.Tool{Name: "condense", Description: desc, InputSchema: schema},
		func(ctx context.Context, _ *mcp.CallToolRequest, a CondenseInput) (*mcp.CallToolResult, any, error) {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				classify(ctx, ctx.Err())
				return nil, nil, ctx.Err()
			}
			defer func() { <-slots }()
			res, out, err := c.condense(ctx, a)
			concluded(ctx, err)
			if err == nil && res != nil && res.IsError {
				classify(ctx, errors.New("tool result"))
			}
			return res, out, err
		})
	ops := make([]string, len(op.Enum))
	for i, name := range op.Enum {
		ops[i] = name.(string)
	}
	return ops
}

func (c Config) condense(ctx context.Context, a CondenseInput) (*mcp.CallToolResult, any, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := checkPathLength("path", a.Path); err != nil {
		return nil, nil, err
	}
	for _, f := range a.Files {
		if err := checkPathLength("path", f.Path); err != nil {
			return nil, nil, err
		}
	}
	if err := checkPathLength("command", a.Command); err != nil {
		return nil, nil, err
	}
	if c.Focus {
		if err := a.validateFocus(); err != nil {
			return nil, nil, badArguments(err)
		}
	}
	opts := Options{MaxChars: a.MaxChars, MaxLines: a.MaxLines, StripNoise: a.StripNoise}
	if a.Context != nil && a.Op != "read" && a.Op != "select" && a.Op != "except" && a.Op != "pack" && a.Op != "locate" && a.Op != "log" {
		return nil, nil, badArguments(errors.New("context applies to read, select, except, pack, locate, log or individual batch files"))
	}
	if a.Pointer != "" && a.Op != "json" {
		return nil, nil, badArguments(errors.New("pointer requires json"))
	}
	if a.Op == "pack" || a.Op == "select" || a.Op == "except" || a.Op == "brief" || a.Op == "related" || a.Op == "snapshot" || a.Op == "symbols" || a.Op == "locate" || a.Op == "refs" || a.Op == "json" || a.Op == "log" {
		limits, err := c.limitsFor(opts)
		if err != nil {
			return nil, nil, err
		}
		c.Limits = limits
	}
	if a.Op != "read" && a.Op != "select" && a.Op != "except" && (a.StartLine != nil || a.EndLine != nil) {
		return nil, nil, badArguments(errors.New("ranges apply to read, select, except or individual batch files"))
	}
	if a.Since == "page" || strings.HasPrefix(a.Since, "page:") {
		switch a.Op {
		case "locate":
			return textResult(c.locateResult(ctx, a))
		case "select", "except":
			return textResult(c.selectResult(ctx, a))
		case "pack":
			return textResult(c.packFile(ctx, a))
		case "brief", "related":
			return textResult(c.briefResult(ctx, a))
		}
	}
	if a.Op == "shell" && a.Since != "" {
		if !c.InspectTools || !c.Shell || c.BatchOnly || a.Cache || a.Path != "" || a.Name != "" || a.Match != "" || a.Task != "" || a.Source || a.Diagnostics || len(a.Files) > 0 {
			return nil, nil, badArguments(errors.New("shell rechecks need --allow-shell and --inspect with command, optional args, limits and timeout only"))
		}
		q := run.CheckRequest{Since: a.Since}
		if !c.NoCache {
			q.Store = c.Store
		}
		if err := q.Validate(); err != nil {
			return nil, nil, err
		}
		c.check = &commandCheck{request: q}
	} else if a.Since != "" && a.Op != "snapshot" {
		if !c.InspectTools || c.BatchOnly || a.Cache || !c.validRecheck(a.Since) {
			return nil, nil, badArguments(errors.New("use --inspect with view, delta or a valid tag and omit cache (delta requires an enabled digest cache)"))
		}
		switch a.Op {
		case "read", "batch": // Validate limits and selectors in the read handlers.
		case "brief", "related", "refs", "locate", "symbols", "json", "select", "except":
			since := a.Since
			a.Since = ""
			result, _, err := c.condense(ctx, a)
			return c.viewResult(since, a, c.Limits, result, err)
		default:
			return nil, nil, badArguments(errors.New("since requires read, batch, select, except, brief, related, refs, locate, symbols, json or snapshot"))
		}
	}
	switch a.Op {
	case "pack":
		return textResult(c.packFile(ctx, a))
	case "select", "except":
		return textResult(c.selectResult(ctx, a))
	case "brief", "related":
		return textResult(c.briefResult(ctx, a))
	case "read":
		if a.Path == "" {
			return nil, nil, badArguments(errors.New("path is required"))
		}
		if a.Cache && (c.NoCache || c.BatchOnly) {
			return nil, nil, badArguments(errors.New("caching is disabled on this server"))
		}
		name := "condensed_read"
		if a.Cache {
			name = "cached_read"
		}
		var since *string
		if a.Since != "" {
			since = &a.Since
		}
		return c.read(ctx, name, a.Cache, ReadInput{Since: since, Context: a.Context, StartLine: a.StartLine, EndLine: a.EndLine, Match: a.Match, Path: a.Path, Options: opts})
	case "shell":
		if c.BatchOnly {
			return nil, nil, opDisabled(a.Op)
		}
		// Shell output is never cached: it depends on working-tree and
		// world state the cache key cannot see, so a hit could return
		// results from before an edit. A cache request is ignored and the
		// command runs fresh; reads and snapshots keep their separate
		// cache.
		timeout := time.Duration(0)
		if a.Timeout != nil {
			if *a.Timeout < 1 || *a.Timeout > 600 {
				return nil, nil, badArguments(errors.New("timeout must be 1-600 seconds"))
			}
			timeout = time.Duration(*a.Timeout) * time.Second
		}
		return c.command(ctx, "condensed_shell", ShellInput{Command: a.Command, Args: a.Args, Timeout: timeout, Options: opts, GroupPaths: c.InspectTools && a.Name == "paths"})
	case "log":
		if !c.InspectTools {
			return nil, nil, opDisabled("log")
		}
		if a.Path == "" {
			return nil, nil, badArguments(errors.New("path is required"))
		}
		return textResult(c.logRead(ctx, a))
	case "json":
		if !c.InspectTools || c.BatchOnly {
			return nil, nil, opDisabled(a.Op)
		}
		if a.Args != nil {
			if a.Pointer != "" {
				return nil, nil, badArguments(errors.New("use pointer or args for JSON, not both"))
			}
			return textResult(c.JSON(ctx, a.Path, a.Args...))
		}
		return textResult(c.JSON(ctx, a.Path, a.Pointer))
	case "locate":
		return textResult(c.locateResult(ctx, a))
	case "symbols", "refs":
		if !c.InspectTools || c.BatchOnly {
			return nil, nil, opDisabled(a.Op)
		}
		return textResult(c.Symbols(ctx, SymbolArgs{References: a.Op == "refs", Language: a.Language, Name: a.Name, Source: a.Source}, a.Cache && !c.NoCache))
	case "batch":
		if !c.BatchOnly && !c.InspectTools {
			return nil, nil, opDisabled("batch")
		}
		files := make([]ReadInput, len(a.Files))
		for i, f := range a.Files {
			files[i] = ReadInput{Context: f.Context, Since: f.Since, StartLine: f.StartLine, EndLine: f.EndLine, Match: f.Match, Path: f.Path, Options: Options{MaxChars: f.MaxChars, MaxLines: f.MaxLines}}
		}
		limits, err := c.limitsFor(opts)
		if err != nil {
			return nil, nil, err
		}
		c.Limits = limits
		c.mcpReply = true
		return c.Batch(ctx, BatchInput{Since: a.Since, Files: files})
	case "snapshot":
		if !c.InspectTools {
			return nil, nil, opDisabled("snapshot")
		}
		if c.NoCache {
			return nil, nil, badArguments(errors.New("caching is disabled on this server"))
		}
		if a.Path == "" {
			return nil, nil, badArguments(errors.New("path is required"))
		}
		return textResult(c.Snapshot(ctx, SnapshotArgs{Path: a.Path, Since: a.Since}))
	case "analytics":
		if c.BatchOnly || !analytics.Enabled() {
			return nil, nil, errors.New("analytics unavailable")
		}
		return textResult(c.analyticsReport(analyticsQuery(a)))
	default:
		return nil, nil, opDisabled(a.Op)
	}
}

func (c Config) logRead(ctx context.Context, a CondenseInput) (string, error) {
	cfg := c
	cfg.Radius = 2
	if a.Context != nil {
		cfg.Radius = *a.Context
	}
	if cfg.Radius < 0 || cfg.Radius > 20 {
		return "", badArguments(errors.New("context must be 0 to 20"))
	}
	cfg.Limits.Strip = false
	cfg.Diagnostics = a.Diagnostics
	cfg.Adaptive = !a.Diagnostics
	cfg.ForceLog = true
	r, _, err := cfg.read(ctx, "inspect_log", false, ReadInput{Path: a.Path})
	if err != nil {
		return "", err
	}
	text := r.Content[0].(*mcp.TextContent).Text
	if r.IsError {
		return "", errors.New(text)
	}
	return text, nil
}

func textResult(text string, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
}

func opDisabled(op string) error {
	return badArguments(fmt.Errorf("op %q is not enabled on this server", op))
}

// Keep the narrowed operation boundary even for direct calls. In particular
// never interpret an ignored selector as permission for a broader read.
func (a CondenseInput) validateFocus() error {
	if a.Cache || a.Command != "" || a.Timeout != nil || a.StripNoise != nil || a.Diagnostics || a.Files != nil ||
		a.Source || a.Language != "" || a.Pointer != "" || a.MaxLines != 0 || a.MaxChars != 0 ||
		a.Period != "" || a.By != "" || a.Date != "" || a.Global {
		return errors.New("unsupported field for --focus")
	}
	if a.Op != "brief" && a.Task != "" {
		return errors.New("task applies only to op=brief. Retry the same call without task")
	}
	switch a.Op {
	case "brief":
		if a.Match != "" || a.Name != "" || a.Args != nil {
			return errors.New("use brief with task and optional since")
		}
	case "read":
		if a.Name != "" || a.Args != nil {
			return errors.New("read accepts path with optional match, context, line range or since")
		}
	case "select":
		switch a.Name {
		case "", "changes", "columns", "duplicates", "values", "capture":
		default:
			return errors.New("unknown selection mode")
		}
	case "locate":
	default:
		return opDisabled(a.Op)
	}
	return nil
}
