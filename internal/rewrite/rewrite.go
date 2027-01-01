// Package rewrite wraps recognised shell commands with "tokensaver run" so an
// agent's own command executes through the proxy runner. Only top-level
// simple commands change; every other byte of the command stays identical.
package rewrite

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"tokensaver/internal/analyze"
	"tokensaver/internal/filters"
	"tokensaver/internal/launchpath"
)

// Prefix starts a rewritten command. The bare command name keeps the hook
// output readable; tokensaver must therefore be on the agent's PATH.
const Prefix = "tokensaver run "

// Options tunes one rewrite.
type Options struct {
	// Prefix replaces the default bare splice. DefaultOptions uses the
	// absolute binary path when tokensaver is not on PATH, so a hook never
	// rewrites to a command the shell cannot find.
	Prefix string
	// Exclude lists commands to leave alone: subcommand prefixes such as
	// "git push", or a ^-anchored regular expression.
	Exclude []string
	// DenyCheck reports that the agent's own permission rules deny or ask
	// about this command; rewriting it would hide it from those rules.
	DenyCheck func(command string) bool
	// NoMutating leaves commands that change repository state unwrapped, for
	// agents whose permission rules cannot be read.
	NoMutating bool
	// ReadOnlyOnly rewrites only lines made of read-only commands, for agents
	// that apply a rewrite only together with an "allow" decision.
	ReadOnlyOnly bool
	// Workspace bounds what a ReadOnlyOnly line may read, and Dir is where the
	// line runs. Empty means the working directory.
	Workspace, Dir string
	// ReadDenied reports that the agent's permission rules protect a path
	// from being read. A line that could read one is left as typed.
	ReadDenied func(path string) bool
}

// DefaultOptions resolves the prefix for the current environment: the
// readable bare form when tokensaver is on PATH, the absolute binary path
// otherwise.
func DefaultOptions() Options {
	o := Options{Prefix: Prefix}
	if _, err := exec.LookPath("tokensaver"); err == nil {
		return o
	}
	exe, err := launchpath.Persistent()
	if err != nil {
		return o
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	o.Prefix = `"` + exe + `" run `
	return o
}

// Command returns cmd with every recognised top-level simple command wrapped,
// using the default options.
func Command(reg *filters.Registry, cmd string) (string, bool) {
	return CommandWith(reg, cmd, Options{Prefix: Prefix})
}

// CommandWith is Command with explicit options. The second result is false
// when the command should pass through unchanged: a parse failure, no
// recognisable command, or no decision to wrap.
func CommandWith(reg *filters.Registry, cmd string, o Options) (string, bool) {
	if strings.TrimSpace(cmd) == "" || o.Prefix == "" {
		return "", false
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return "", false
	}
	// A rule may span the whole line, operators included.
	if o.DenyCheck != nil && o.DenyCheck(cmd) {
		return "", false
	}
	if o.ReadOnlyOnly {
		in, ok := newScope(o.Dir, o.Workspace)
		if !ok || !readOnly(file.Stmts, in) {
			return "", false
		}
	}
	if changesPath(cmd, file) ||
		o.ReadDenied != nil && mayReadDenied(file, o.ReadDenied) {
		return "", false
	}
	r := &rewriter{src: cmd, reg: reg, opt: o}
	r.visit = r.call
	r.stmts(file.Stmts)
	if len(r.edits) == 0 {
		return "", false
	}
	// Apply from last to first so earlier offsets stay valid.
	out := cmd
	for i := len(r.edits) - 1; i >= 0; i-- {
		e := r.edits[i]
		out = out[:e.start] + o.Prefix + out[e.start:e.end] + out[e.end:]
	}
	return out, true
}

type rewriter struct {
	src   string
	reg   *filters.Registry
	opt   Options
	edits []edit
	// visit receives every simple command the traversal rules allow, with
	// its statement for redirect and background inspection.
	visit func(*syntax.Stmt, *syntax.CallExpr)
}

type edit struct{ start, end int }

func (r *rewriter) stmts(stmts []*syntax.Stmt) {
	for _, s := range stmts {
		r.stmt(s)
	}
}

// stmt walks only the constructs the plan allows: top-level simple commands
// and && or || lists. Pipelines, subshells, command substitutions and
// here-documents are never rewritten, because filtering inside them changes
// what the next stage sees.
func (r *rewriter) stmt(s *syntax.Stmt) {
	if s == nil || s.Cmd == nil {
		return
	}
	switch c := s.Cmd.(type) {
	case *syntax.BinaryCmd:
		if c.Op == syntax.AndStmt || c.Op == syntax.OrStmt {
			r.stmt(c.X)
			r.stmt(c.Y)
		}
	case *syntax.TimeClause:
		// `time` is a shell keyword in bash. Recursing is safe: a pipeline
		// inside is never rewritten, only a single simple command.
		r.stmt(c.Stmt)
	case *syntax.CallExpr:
		if r.visit != nil {
			r.visit(s, c)
		}
	}
}

// Statements returns the words of every top-level simple command and &&/||
// operand, in source order. Words that no expansion can change are spelled
// out literally; every other word is the raw source slice. Commands inside
// pipelines, substitutions and subshells are not included, and ok is false
// when the command does not parse.
func Statements(cmd string) ([][]string, bool) {
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil, false
	}
	r := &rewriter{src: cmd}
	var out [][]string
	r.visit = func(_ *syntax.Stmt, c *syntax.CallExpr) {
		if words := r.words(c); len(words) > 0 {
			// Leading assignments are part of the statement the user wrote,
			// so show them; the rewriter itself splices only the arguments.
			for _, a := range c.Assigns {
				words = append([]string{r.src[a.Pos().Offset():a.End().Offset()]}, words...)
			}
			out = append(out, words)
		}
	}
	r.stmts(file.Stmts)
	return out, true
}

func (r *rewriter) words(c *syntax.CallExpr) []string {
	words := make([]string, 0, len(c.Args))
	for _, w := range c.Args {
		if lit, ok := literal(w); ok {
			words = append(words, lit)
		} else {
			words = append(words, r.src[w.Pos().Offset():w.End().Offset()])
		}
	}
	return words
}

func (r *rewriter) call(s *syntax.Stmt, c *syntax.CallExpr) {
	if len(c.Args) == 0 {
		return
	}
	// A redirect changes where tokensaver run's own streams go: stderr would
	// land in a file the command meant to keep clean, and a condensed view
	// would be written where the full output belongs. Heredocs feed stdin the
	// same way. Background jobs return before their output exists.
	if s.Background || hasShellRedir(s.Redirs) {
		return
	}
	// The first word identifies the command and must be decidable; later
	// words may hold expansions and only take part in filter matching.
	if _, ok := literal(c.Args[0]); !ok {
		return
	}
	// A command or process substitution produces output at runtime; splicing
	// around it would leave the substituted output unfiltered while claiming
	// the command was covered, and the substitution could name a wrapper.
	if hasSubst(c.Args) || hasSubstAssign(c.Assigns) {
		return
	}
	if disabledByEnv(c.Assigns) {
		return
	}
	words := r.words(c)
	argv, at := filters.Effective(words)
	if len(argv) == 0 || argv[0] == "tokensaver" {
		return
	}
	line := strings.Join(argv, " ")
	if excluded(r.opt.Exclude, line) {
		return
	}
	// The agent's own permission rules approve the command as typed. A
	// rewrite hides the command from those rules, so commands they deny or
	// question, and mutating commands whose rules cannot be read at all,
	// run as written.
	if r.opt.NoMutating && filters.Mutating(argv) {
		return
	}
	if r.opt.DenyCheck != nil && r.denied(s, c, words, at) {
		return
	}
	// A command is worth wrapping when either a filter or an analyzer can
	// reduce it. The analyzer check matters for a runner the filter policy
	// treats as interactive, such as "python3 -m pytest": the command word is
	// a REPL, but this particular invocation is a test run with a known
	// structure.
	if !r.reg.Decide(argv).Wrap {
		if _, ok := analyze.Analyze(argv); !ok {
			return
		}
	}
	start := c.Args[at].Pos().Offset()
	end := c.Args[len(c.Args)-1].End().Offset()
	r.edits = append(r.edits, edit{int(start), int(end)})
}

// denied asks DenyCheck about every form a permission rule may be written
// against: the statement as typed, then, from each leading wrapper down to the
// command itself, the source text and the unquoted words.
func (r *rewriter) denied(s *syntax.Stmt, c *syntax.CallExpr, words []string, at int) bool {
	end := c.Args[len(c.Args)-1].End().Offset()
	forms := []string{r.src[s.Pos().Offset():end]}
	if len(c.Assigns) > 0 {
		var assigned []string
		for _, a := range c.Assigns {
			text := r.src[a.Pos().Offset():a.End().Offset()]
			if a.Name != nil && a.Value != nil && !a.Append {
				if lit, ok := literal(a.Value); ok {
					text = a.Name.Value + "=" + lit
				}
			}
			assigned = append(assigned, text)
		}
		forms = append(forms, strings.Join(append(assigned, words...), " "))
	}
	for i := 0; i <= at; i++ {
		forms = append(forms, r.src[c.Args[i].Pos().Offset():end], strings.Join(words[i:], " "))
	}
	return slices.ContainsFunc(forms, r.opt.DenyCheck)
}

// hasShellRedir reports whether any redirect would move tokensaver run's own
// streams. Only input redirects are safe: run inherits stdin, so a file
// redirect on fd 0 reaches the child unchanged.
func hasShellRedir(redirs []*syntax.Redirect) bool {
	for _, rd := range redirs {
		if rd.Op != syntax.RdrIn && rd.Op != syntax.DplIn {
			return true
		}
	}
	return false
}

// hasSubst reports whether any argument word contains a command or process
// substitution.
func hasSubst(words []*syntax.Word) bool {
	for _, w := range words {
		for _, p := range w.Parts {
			switch p.(type) {
			case *syntax.CmdSubst, *syntax.ProcSubst:
				return true
			}
		}
	}
	return false
}

// hasSubstAssign reports the same for leading variable assignments: a value
// computed by a substitution can change what the command sees.
func hasSubstAssign(assigns []*syntax.Assign) bool {
	for _, a := range assigns {
		if a.Value != nil && hasSubst([]*syntax.Word{a.Value}) {
			return true
		}
	}
	return false
}

// disabledByEnv reports the per-command off switch, written as a leading
// assignment: TOKENSAVER_DISABLED=1 git status runs raw.
func disabledByEnv(assigns []*syntax.Assign) bool {
	for _, a := range assigns {
		if a.Name == nil || a.Name.Value != "TOKENSAVER_DISABLED" || a.Value == nil {
			continue
		}
		if lit, ok := literal(a.Value); ok {
			switch strings.ToLower(lit) {
			case "1", "true", "on", "yes":
				return true
			}
		}
	}
	return false
}

// excluded reports whether one of the user's exclusion patterns covers
// command, matched against the effective words behind wrappers and
// assignments.
func excluded(patterns []string, command string) bool {
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "^") {
			if re, err := regexp.Compile(p); err == nil && re.MatchString(command) {
				return true
			}
			continue
		}
		// A subcommand prefix covers everything that starts with it:
		// "git push" excludes "git push origin main".
		if command == p || strings.HasPrefix(command, p+" ") {
			return true
		}
	}
	return false
}

// literal reports the plain text of a word that no expansion, glob or
// substitution can change at runtime.
func literal(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, p := range w.Parts {
		switch part := p.(type) {
		case *syntax.Lit:
			b.WriteString(part.Value)
		case *syntax.SglQuoted:
			b.WriteString(part.Value)
		case *syntax.DblQuoted:
			for _, dp := range part.Parts {
				lit, ok := dp.(*syntax.Lit)
				if !ok {
					return "", false
				}
				b.WriteString(lit.Value)
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}
