package inspect

import (
	"context"
	"strings"
	"testing"
)

var samples = map[string]string{
	"razor":      "<div>Header</div>\n@code { private string Load() { return \"}\"; } }",
	"python":     "@decorator\nasync def load(x: int):\n    return x\nclass User:\n    def save(self): pass\n",
	"ruby":       "module Shop\n class User\n  def self.load(id)\n   id\n  end\n  def valid?; true; end\n end\nend\n",
	"php":        "<?php namespace App; class UserController { public function save(int $id): void {} } function load() {} Route::get('/users', [UserController::class,'index'])->name('users.index');",
	"rust":       "pub struct User {} impl User { pub fn load(&self) {} } enum Color {Red} trait Repo { fn save(); }",
	"cpp":        "namespace App { class User { public: void save() {} }; int User::load(int x) {return x;} }",
	"c":          "typedef struct User { int id; } User; int load(int x){return x;}",
	"dart":       "class Login extends StatelessWidget { const Login({super.key}); @override Widget build(BuildContext context) { return Text('hello'); } } int load(int x) => x;",
	"javascript": "export function App(){return <div/>} const load = async (id) => id; class User {save(){}}",
	"typescript": "export interface User { id: number } type Key = string; export const load = (x: Key) => x; function save() {}",
	"tsx":        "export const App = () => <div/>; export function View(){return <App/>}",
	"kotlin":     "data class User(val id: Int) { fun save() = id }\nfun load() {}\n",
	"lua":        "local function load(x) return x end\nfunction User:save() end\nlocal foo = function() end",
	"bash":       "load() { echo hello; }\nfunction save { true; }\n",
	"swift":      "struct User { func save() {} }\nclass App {}\nfunc load(_ x: Int) -> Int { x }\n",
	"c_sharp":    "namespace Web; public record User(int Id); public class HomeController { public async Task<string> Load() => await Fetch(); public int Count {get;set;} }",
	"java":       "package web; class User { public int load() {return 1;} }",
	"vue":        "<template><div>{{ foo }}</div></template>\n<script setup lang=\"ts\">\nconst load = (x: string) => x;\n</script>",
	"blade":      "<div>{{ $user }}</div>\n@php\nfunction load() {return 1;}\n@endphp\n@section('title')Headline@endsection",
}

func TestLanguages(t *testing.T) {
	expected := map[string]string{
		"python": "load User save", "ruby": "Shop User load valid?", "php": "UserController save load users.index",
		"cpp": "User save load", "c": "User load", "dart": "Login build load", "rust": "User load Color Repo save",
		"javascript": "App load User save", "typescript": "User Key load save", "tsx": "App View",
		"kotlin": "User save load", "lua": "load save foo", "bash": "load save", "swift": "User save App load",
		"c_sharp": "User HomeController Load Count", "java": "User load", "vue": "load", "blade": "load title", "razor": "Load",
	}
	if len(samples) != len(expected) {
		t.Fatal("incomplete language fixtures")
	}
	for lang, input := range samples {
		t.Run(lang, func(t *testing.T) {
			list, err := parseLanguage(context.Background(), "sample", lang, []byte(input))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, sym := range list {
				names = append(names, sym.Name)
				text := input[sym.Start:sym.End]
				if sym.First != strings.Count(input[:sym.Start], "\n")+1 || sym.Last != strings.Count(input[:sym.End], "\n")+1 {
					t.Fatal(sym)
				}
				if lang == "dart" && sym.Name == "build" && !strings.Contains(text, "return Text") {
					t.Fatal("missing Dart body")
				}
				if lang == "python" && sym.Name == "load" && !strings.HasPrefix(text, "@decorator") {
					t.Fatal(text)
				}
				if !strings.Contains(text, sym.Name) {
					t.Fatal(sym)
				}
			}
			if got := strings.Join(names, " "); got != expected[lang] {
				t.Fatalf("got %q want %q", got, expected[lang])
			}
		})
	}
}

func TestMixedIndex(t *testing.T) {
	r, store := project(t)
	ctx := context.Background()
	for filename, source := range map[string]string{
		"Home.vue":        "<template>🍵</template>\n<script setup lang='ts'>\nexport function Find(id: number) { return id }\n</script>",
		"Store.cs":        "namespace Shop; class Store { public int Find(int key) => key; }",
		"Menu.tsx":        "// function Ghost() {}\nexport const Menu = React.memo(() => <div/>);",
		"price.blade.php": "@section('head')\nHello\n@endsection",
		"Route.php":       "<?php Route::get('/users', [User::class, 'show'])->name('users.show');",
		"Counter.razor":   "@*\n@code { void Ghost() {} }\n*@\n@code { private void Tick() { } }",
		"Example.cshtml":  "@functions { public string RenderId(int id) => id.ToString(); }",
		"widget.dart":     samples["dart"],
	} {
		write(t, r, filename, source)
	}
	for _, q := range []struct{ lang, name, want string }{
		{"nuxt", "Find", "Home.vue\"" + ":3-3"}, {"dotnet", "Find", "Store.cs"}, {"c#", "Tick", "private void Tick() { }"},
		{".net", "RenderId", "=> id.ToString();"}, {"react", "Menu", "React.memo"}, {"laravel", "head", "@endsection"},
		{"laravel", "users.show", "Route::get"}, {"flutter", "build", "@override"},
	} {
		got, err := Index(ctx, r, q.lang, q.name, true, &store, budget)
		if err != nil || !strings.Contains(got, q.want) {
			t.Errorf("%s/%s: %s %v", q.lang, q.name, got, err)
		}
	}
	got, err := Index(ctx, r, "", "Find", false, &store, budget)
	if err != nil || strings.Count(got, "Find") != 2 {
		t.Fatal(got, err)
	}
	if _, err := Index(ctx, r, "", "Ghost", false, &store, budget); err == nil {
		t.Fatal("matched commented code")
	}
	write(t, r, "broken.py", "def broken(:\n  return )\n")
	if s, err := Index(ctx, r, "", "Find", false, nil, budget); err == nil || s != "" {
		t.Fatalf("returned partial results for invalid source: %q", s)
	}
	if _, err := Index(ctx, r, "dotnet", "Find", false, nil, budget); err != nil {
		t.Fatal(err)
	}
}
