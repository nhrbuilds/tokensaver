package inspect

import (
	"strings"
	"testing"
)

func TestModuleBindings(t *testing.T) {
	for _, tc := range []struct {
		path, input, want string
	}{
		{"url.py", `uses_params = [
    'ftp',
    'https',
]
comment_only = []
unused = 12
shadow = 23
local = 'no'
def compare(shadow):
    # comment_only
    local = "unused"
    return shadow, local, obj.unused, check(unused=uses_params), uses_params
def unrelated():
    return unused
`, "uses_params = [\n    'ftp',\n    'https',\n]"},
		{"url.go", `package app
var unused = false
const shadow = 3
var uses_params = []string{
 "https",
}
func compare(shadow int){ println(uses_params, shadow, obj.unused, "unused") }
`, "var uses_params = []string{\n \"https\",\n}"},
		{"url.js", `export const uses_params = ['https'];
let unused = true;
function compare(unused){ return {uses_params, unused} }
`, "export const uses_params = ['https'];"},
		{"url.ts", `let uses_params: string[] = ['https'];
const unused = 1;
function compare(){ return [uses_params, obj.unused] }
`, "let uses_params: string[] = ['https'];"},
		{"duplicate.py", "setting = 1\nsetting = 2\ndef compare():\n    return setting\n", ""},
		{"direct.py", "base = 7\nsetting = base + 2\ndef compare():\n    return setting\n", "setting = base + 2"},
		{"chain.py", "setting = other = 4\ndef compare():\n    return setting\n", ""},
		{"large.py", "setting = '" + strings.Repeat("z", 8192) + "'\ndef compare():\n    return setting\n", ""},
	} {
		t.Run(tc.path, func(t *testing.T) {
			data := []byte(tc.input)
			b := new(moduleBindings)
			list, err := parseWithLinks(t.Context(), tc.path, languageOf(tc.path), data, nil, b)
			if err != nil || len(list) == 0 || list[0].Name != "compare" {
				t.Fatalf("unexpected index: %+v, %v", list, err)
			}
			got := b.include(data, list[:1])
			if tc.want == "" {
				if len(got) != 1 {
					t.Fatalf("unexpected context: %+v", got)
				}
				return
			}
			if len(got) != 2 || string(data[got[1].Start:got[1].End]) != tc.want {
				t.Fatalf("unexpected context: %+v", got)
			}
		})
	}
}

func TestModuleBindingsUseLimit(t *testing.T) {
	var b moduleBindings
	b.declare(Symbol{Name: "fee", Start: 0, End: 7})
	for range maxBindingUses {
		b.record(8, 11, false)
	}
	b.record(12, 15, true)
	spans := []Symbol{{Start: 8, End: 15}}
	if got := b.include([]byte("fee = 1\nfee fee"), spans); len(got) != 1 {
		t.Fatal("use overflow left a partial binding", got)
	}
}
