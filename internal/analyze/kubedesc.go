package analyze

import (
	"fmt"
	"strings"
	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// planKubectl recognizes kubectl logs and describe. Logs fold like any noisy
// log; describe keeps the identity, container states, conditions and the
// whole Events section, and drops the long label, annotation and volume
// blocks. A format flag the user asked for leaves the command alone.
func planKubectl(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "kubectl" {
		return Plan{}, false
	}
	switch kubectlSubcommand(argv) {
	case "logs":
		if hasFlag(argv, "-f", "--follow", "--tail", "--since", "--since-time") {
			return Plan{}, false
		}
		return Plan{Name: "kubectl-logs", Argv: argv, Reduce: reduceKubectlLogs}, true
	case "describe":
		return Plan{Name: "kubectl-describe", Argv: argv, Reduce: reduceKubectlDescribe}, true
	}
	return Plan{}, false
}

// kubectlValueFlags are the leading kubectl flags that consume the next
// argument.
var kubectlValueFlags = map[string]bool{
	"-n": true, "--namespace": true, "--context": true, "--kubeconfig": true,
	"--cluster": true, "--user": true, "--token": true, "-s": true, "--server": true,
}

func kubectlSubcommand(argv []string) string {
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if !strings.HasPrefix(a, "-") {
			return a
		}
		if strings.Contains(a, "=") {
			continue
		}
		if kubectlValueFlags[a] {
			i++
		}
	}
	return ""
}

// reduceKubectlLogs folds a pod log like any noisy log.
func reduceKubectlLogs(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if strings.TrimSpace(text) == "" {
		return Result{}
	}
	out, cut := FoldLog(text)
	return Result{Text: out, Cut: cut}
}

// describeGate confirms the output is a kubectl describe document: it starts
// with the Name field.
var describeGate = lazyre.New(`(?m)^Name:\s+\S`)

// describeKeepKey whitelists the identity fields of the header block.
var describeKeepKey = map[string]bool{
	"Name": true, "Namespace": true, "Priority": true, "Priority Class Name": true,
	"Service Account": true, "Node": true, "Start Time": true, "Status": true,
	"IP": true, "IPs": true, "Controlled By": true,
}

// describeDropSection names the sections whose bulk is noise next to the
// state: labels, annotations, volumes, selectors and tolerations.
var describeDropSection = map[string]bool{
	"Labels": true, "Annotations": true, "Volumes": true, "Node-Selectors": true,
	"Tolerations": true,
}

// describeKeepContainerKey whitelists the fields of one container block: its
// identity and its state.
var describeKeepContainerKey = map[string]bool{
	"Image": true, "Image ID": true, "State": true, "Reason": true,
	"Ready": true, "Restart Count": true, "Last State": true, "Message": true,
}

// reduceKubectlDescribe parses the describe document into its sections. The
// header keeps only identity fields; each container keeps its name and state
// fields; Conditions and Events are kept whole, because an Event is often the
// only diagnosis. Each run of dropped lines leaves its count in place, and the
// cut is disclosed through recall.
func reduceKubectlDescribe(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !describeGate.MatchString(text) {
		return Result{}
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var out []string
	cut := false
	omitted := 0 // lines dropped since the last kept one
	flush := func() {
		if omitted > 0 {
			out = append(out, fmt.Sprintf("[%d lines omitted]", omitted))
			omitted, cut = 0, true
		}
	}
	keep := func(l string) {
		flush()
		out = append(out, strings.TrimRight(l, " \t"))
	}
	section := "" // current "Word:" section at indent 0
	dropSection := false
	dropHeader := false // inside a dropped multi-line header key (Labels, Annotations)
	for _, l := range lines {
		indent := len(l) - len(strings.TrimLeft(l, " "))
		key, isKey := splitDescribeKey(l)
		switch {
		case indent == 0 && isKey && !strings.Contains(l, ": "):
			// A section header such as "Containers:" or "Events:".
			section = strings.TrimSuffix(key, ":")
			dropSection = describeDropSection[section]
			dropHeader = false
			if dropSection {
				omitted++
				continue
			}
			keep(l)
		case indent == 0 && isKey:
			// A top-level field. Multi-line keys (Labels, Annotations) drop
			// their indented continuation lines too.
			if !describeKeepKey[key] {
				dropHeader = true
				omitted++
				continue
			}
			dropHeader = false
			keep(l)
		case dropSection || dropHeader:
			omitted++
		case section == "Containers":
			if !isKey {
				omitted++
				continue
			}
			// A container name line ends with ":" at the container indent;
			// deeper such lines (Limits:, Requests:, Environment:) head
			// blocks whose bodies are dropped, so they go too.
			if indent <= 2 && strings.HasSuffix(strings.TrimSpace(l), ":") {
				keep(l)
				continue
			}
			// A nested value under State or Last State: the reason, message
			// and exit code are the diagnosis.
			if strings.Contains(l, "Reason:") || strings.Contains(l, "Message:") || strings.Contains(l, "Exit Code:") {
				keep(l)
				continue
			}
			if describeKeepContainerKey[key] {
				keep(l)
			} else {
				omitted++
			}
		default:
			// Conditions and Events are kept whole.
			keep(l)
		}
	}
	flush()
	if len(out) == 0 {
		return Result{}
	}
	view := strings.Join(out, "\n")
	if guard.Hides(raw, []byte(view)) {
		return Result{}
	}
	return Result{Text: view, Cut: cut}
}

// splitDescribeKey splits "Key:  value" into its key. Nested lines keep
// their indentation, so the key is the trimmed text before the first colon.
func splitDescribeKey(l string) (string, bool) {
	t := strings.TrimLeft(l, " ")
	i := strings.IndexByte(t, ':')
	if i <= 0 {
		return "", false
	}
	return t[:i], true
}
