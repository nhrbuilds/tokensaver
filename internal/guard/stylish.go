package guard

import (
	"bytes"
	"maps"
	"strings"
	"tokensaver/internal/lazyre"
)

var stylishRow = lazyre.New("^[ \t]+([0-9]+:[0-9]+(?:,[0-9]+:[0-9]+)*)[ \t]+(error|warning)[ \t]+(.+)$")
var stylishRule = lazyre.New("^(.*?\\S)\\s{2,}(\\S+)$")

// Compare the complete multiset in each section, including duplicates. Only
// formatter padding may change. Non-finding lines anchor file boundaries.
func sameStylish(raw, shown []byte) bool {
	type fact struct {
		section                      int
		pos, severity, message, rule string
	}
	parse := func(b []byte) (map[fact]int, bool) {
		facts := make(map[fact]int)
		section := 0
		budget := len(raw)
		for line := range strings.SplitSeq(string(b), "\n") {
			line = strings.TrimSuffix(line, "\r")
			if strings.TrimSpace(line) == "" {
				continue
			}
			row := stylishRow.FindStringSubmatch(line)
			if row == nil {
				section++
				facts[fact{section: section, message: line}]++
				continue
			}
			msg, rule := strings.TrimRight(row[3], " \t"), ""
			if parts := stylishRule.FindStringSubmatch(msg); parts != nil {
				msg, rule = parts[1], parts[2]
			}
			for pos := range strings.SplitSeq(row[1], ",") {
				budget -= len(pos) + len(msg) + len(rule) + len(row[2])
				if budget < 0 {
					return nil, false
				}
				facts[fact{section, pos, row[2], msg, rule}]++
			}
		}
		return facts, true
	}
	a, ok := parse(raw)
	if !ok {
		return false
	}
	b, ok := parse(bytes.TrimSuffix(shown, []byte("\n")))
	return ok && maps.Equal(a, b)
}
