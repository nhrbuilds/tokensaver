package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// rulesMarkerStart and rulesMarkerEnd bracket the section tokensaver manages
// in a rules file. Everything between them is replaced on re-install and
// removed on uninstall; nothing outside them is ever touched.
const (
	rulesMarkerStart = "<!-- tokensaver:start -->"
	rulesMarkerEnd   = "<!-- tokensaver:end -->"
)

// rulesText is the instruction block agents read. It stays short and
// imperative: agents follow plain instructions better than long policy text.
const rulesText = `## Tool output condensing (tokensaver)

Use tokensaver run <command...> for verbose builds, tests and diffs.
Prefer native grep for one lookup. For multiple files, use condense batch
when available. Read exact line ranges before editing. Supply a revision
only if you have its matching contents. Use tokensaver recall <id> for
missing context or tokensaver bypass <command...> for full output.
Never wrap interactive commands.`

// Give each client a cheap native path without requiring an MCP server.
func agentRules(agent string) string {
	const common = "Reuse unchanged evidence. Read missing context before edits. Verify fixes with fresh tests. For verbose noninteractive commands use tokensaver run and recall omitted details."
	switch agent {
	case "codex":
		return "Use one native command for small reads or rg across files. For a large test log plus source, use tokensaver brief --test-log LOG SOURCE in one shell call. Avoid duplicate MCP reads. " + common
	case "claude":
		return "Use Grep for a literal and Read for small files. For a verbose test log plus source, use tokensaver condense op=batch if available, with match and context on the log only. " + common
	case "kiro":
		return "Prefer native reads for small files. For a large log and related source, use @tokensaver/condense with op brief and a task naming the files when available. " + common
	case "opencode":
		return "Use native grep and read for simple lookups. If connected, batch related large reads via tools.tokensaver.condense({op:'batch',files:[{path,match,context}]}). Context requires a literal match. " + common
	default:
		return rulesText
	}
}

// rulesTarget maps an agent name to the rules file it reads, relative to the
// project root. The empty-name default is AGENTS.md, which Codex, opencode
// and most agents read.
var rulesTarget = map[string]string{
	"":         "AGENTS.md",
	"codex":    "AGENTS.md",
	"opencode": "AGENTS.md",
	"kiro":     filepath.Join(".kiro", "steering", "tokensaver.md"),
	"vibe":     "AGENTS.md",
	"claude":   "CLAUDE.md",
	"gemini":   "GEMINI.md",
	"cursor":   ".cursorrules",
	"windsurf": ".windsurfrules",
	"cline":    ".clinerules",
}

// rulesCommand adds or removes the tokensaver instruction block in a rules
// file. It is the fallback path for agents whose hooks cannot rewrite
// commands: the model is told to prefer tokensaver run itself.
func rulesCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver rules", flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: tokensaver rules [--agent NAME] [--file PATH] [--print | --uninstall] [--dry-run] [--yes]")
		f.PrintDefaults()
	}
	agent := f.String("agent", "", "agent guidance and file (codex, claude, opencode, kiro, gemini, cursor, windsurf, cline, vibe)")
	printOnly := f.Bool("print", false, "print just the agent instructions without reading or writing files")
	file := f.String("file", "", "rules file to edit (default: AGENTS.md or the agent's file)")
	uninstall := f.Bool("uninstall", false, "remove the tokensaver block")
	dryRun := f.Bool("dry-run", false, "print the change without writing")
	yes := f.Bool("yes", false, "apply without prompting")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unexpected argument " + f.Arg(0))
	}
	target, ok := rulesTarget[*agent]
	if !ok {
		return fmt.Errorf("unknown agent %q (known: %s, or set --file)", *agent, strings.Join(rulesAgents(), ", "))
	}
	instructions := agentRules(*agent)
	if *printOnly {
		if *file != "" || *uninstall || *dryRun || *yes {
			return errors.New("--print accepts only --agent")
		}
		fmt.Println(instructions)
		return nil
	}
	path := *file
	if path == "" {
		root, err := os.Getwd()
		if err != nil {
			return err
		}
		path = filepath.Join(root, target)
		if *agent == "kiro" {
			path, err = kiroProjectFile(root, "steering", "tokensaver.md")
			if err != nil {
				return err
			}
		}
	}
	previous, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	doc := string(previous)
	if strings.Contains(doc, rulesMarkerStart) || strings.Contains(doc, rulesMarkerEnd) {
		head, _, tail, found := splitRules(doc)
		if !found || strings.Count(doc, rulesMarkerStart) != 1 || strings.Count(doc, rulesMarkerEnd) != 1 ||
			(head != "" && !strings.HasSuffix(head, "\n")) || (tail != "" && !strings.HasPrefix(tail, "\n") && !strings.HasPrefix(tail, "\r\n")) {
			return errors.New("ambiguous tokensaver rules markers, review the file manually")
		}
	}
	updated, changed := editRulesBlock(doc, *uninstall, instructions)
	if !changed {
		fmt.Println("nothing to do:", path)
		return nil
	}
	if *dryRun {
		fmt.Printf("dry run for %s:\n%s\n", path, updated)
		return nil
	}
	if !*yes && stdinIsTerminal() {
		verb := "Add the tokensaver block to"
		if *uninstall {
			verb = "Remove the tokensaver block from"
		}
		fmt.Printf("%s %s? [y/N] ", verb, path)
		if !confirm() {
			fmt.Println("cancelled")
			return nil
		}
	}
	mode := os.FileMode(0644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := writeBackedUp(path, []byte(updated), mode); err != nil {
		return err
	}
	fmt.Println("updated", path)
	return nil
}

func rulesAgents() []string {
	names := make([]string, 0, len(rulesTarget))
	for name := range rulesTarget {
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}

// editRules returns the document with the tokensaver block added, replaced or
// removed, and whether anything changed. The caller validates the markers.
func editRules(doc string, remove bool) (string, bool) {
	return editRulesBlock(doc, remove, rulesText)
}

func editRulesBlock(doc string, remove bool, instructions string) (string, bool) {
	head, body, tail, found := splitRules(doc)
	switch {
	case remove:
		if !found {
			return doc, false
		}
		merged := head + tail
		merged = strings.TrimLeft(merged, "\n")
		if merged != "" && !strings.HasPrefix(doc, "\n\n") {
			merged = strings.TrimRight(merged, "\n") + "\n"
		}
		return strings.TrimLeft(merged, "\n"), true
	case found:
		if body == instructions {
			return doc, false
		}
		return head + rulesMarkerStart + "\n" + instructions + "\n" + rulesMarkerEnd + tail, true
	default:
		if doc == "" {
			return rulesMarkerStart + "\n" + instructions + "\n" + rulesMarkerEnd + "\n", true
		}
		sep := "\n\n"
		if !strings.HasSuffix(doc, "\n") {
			sep = "\n\n"
			doc += "\n"
		}
		return doc + sep + rulesMarkerStart + "\n" + instructions + "\n" + rulesMarkerEnd + "\n", true
	}
}

// splitRules splits the document around the marker block: text before the
// start marker, the block body, and text from the end marker on. found is
// false when either marker is missing.
func splitRules(doc string) (head, body, tail string, found bool) {
	i := strings.Index(doc, rulesMarkerStart)
	if i < 0 {
		return doc, "", "", false
	}
	rest := doc[i+len(rulesMarkerStart):]
	j := strings.Index(rest, rulesMarkerEnd)
	if j < 0 {
		return doc, "", "", false
	}
	return doc[:i], strings.Trim(rest[:j], "\n"), rest[j+len(rulesMarkerEnd):], true
}
