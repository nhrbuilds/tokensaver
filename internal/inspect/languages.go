package inspect

import (
	"fmt"
	"path/filepath"
	"strings"

	ts "github.com/odvcencio/gotreesitter"
	bash "github.com/odvcencio/gotreesitter/grammars/bash"
	blade "github.com/odvcencio/gotreesitter/grammars/blade"
	c "github.com/odvcencio/gotreesitter/grammars/c"
	c_sharp "github.com/odvcencio/gotreesitter/grammars/c_sharp"
	cpp "github.com/odvcencio/gotreesitter/grammars/cpp"
	dart "github.com/odvcencio/gotreesitter/grammars/dart"
	java "github.com/odvcencio/gotreesitter/grammars/java"
	javascript "github.com/odvcencio/gotreesitter/grammars/javascript"
	kotlin "github.com/odvcencio/gotreesitter/grammars/kotlin"
	lua "github.com/odvcencio/gotreesitter/grammars/lua"
	php "github.com/odvcencio/gotreesitter/grammars/php"
	python "github.com/odvcencio/gotreesitter/grammars/python"
	ruby "github.com/odvcencio/gotreesitter/grammars/ruby"
	rust "github.com/odvcencio/gotreesitter/grammars/rust"
	swift "github.com/odvcencio/gotreesitter/grammars/swift"
	tsx "github.com/odvcencio/gotreesitter/grammars/tsx"
	typescript "github.com/odvcencio/gotreesitter/grammars/typescript"
	vue "github.com/odvcencio/gotreesitter/grammars/vue"
)

var grammars = map[string]func() *ts.Language{
	"bash":       bash.Language,
	"blade":      blade.Language,
	"c":          c.Language,
	"cpp":        cpp.Language,
	"c_sharp":    c_sharp.Language,
	"dart":       dart.Language,
	"java":       java.Language,
	"javascript": javascript.Language,
	"kotlin":     kotlin.Language,
	"lua":        lua.Language,
	"php":        php.Language,
	"python":     python.Language,
	"ruby":       ruby.Language,
	"rust":       rust.Language,
	"swift":      swift.Language,
	"tsx":        tsx.Language,
	"typescript": typescript.Language,
	"vue":        vue.Language,
}

var extensions = map[string]string{
	".go": "go", ".py": "python", ".pyi": "python", ".pyw": "python",
	".js": "javascript", ".jsx": "javascript", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "typescript", ".mts": "typescript", ".cts": "typescript", ".tsx": "tsx",
	".vue": "vue", ".rb": "ruby", ".rake": "ruby", ".gemspec": "ruby", ".ru": "ruby",
	".php": "php", ".phtml": "php", ".rs": "rust", ".c": "c", ".h": "cpp",
	".cpp": "cpp", ".cxx": "cpp", ".cc": "cpp", ".hpp": "cpp", ".hh": "cpp", ".hxx": "cpp", ".ipp": "cpp", ".tpp": "cpp", ".ixx": "cpp",
	".dart": "dart", ".java": "java", ".kt": "kotlin", ".kts": "kotlin", ".lua": "lua",
	".sh": "bash", ".bash": "bash", ".swift": "swift",
	".cs": "c_sharp", ".csx": "c_sharp", ".razor": "razor", ".cshtml": "razor",
}

func languageOf(path string) string {
	if strings.HasSuffix(strings.ToLower(path), ".blade.php") {
		return "blade"
	}
	switch filepath.Base(path) {
	case "Rakefile", "Gemfile", "Podfile":
		return "ruby"
	}
	switch filepath.Ext(path) {
	case ".C":
		return "cpp"
	}
	return extensions[strings.ToLower(filepath.Ext(path))]
}

func languages(filter string) (map[string]bool, error) {
	key := strings.ToLower(strings.TrimSpace(filter))
	if key == "" || key == "all" {
		return nil, nil
	}
	groups := map[string]string{
		"js/ts": "javascript typescript tsx", "js": "javascript", "jsx": "javascript", "ts": "typescript tsx", "typescript": "typescript tsx",
		"react": "javascript typescript tsx", "nuxt": "vue javascript typescript tsx",
		"laravel": "php blade", "php": "php blade", "flutter": "dart",
		"c++": "cpp", "c": "c", "c#": "c_sharp razor", "csharp": "c_sharp razor", "dotnet": "c_sharp razor", ".net": "c_sharp razor",
		"sh": "bash", "py": "python", "rb": "ruby", "kt": "kotlin", "cs": "c_sharp razor",
	}
	if group := groups[key]; group != "" {
		key = group
	}
	names := map[string]bool{}
	for _, k := range strings.Fields(key) {
		if k != "go" && k != "razor" && grammars[k] == nil {
			return nil, fmt.Errorf("unsupported language %q", filter)
		}
		names[k] = true
	}
	return names, nil
}

// SourcePath reports whether the source index recognizes a filename.
func SourcePath(path string) bool { return languageOf(path) != "" }
