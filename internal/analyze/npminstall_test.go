package analyze

import (
	"strings"
	"testing"
)

func TestPlanNpmInstall(t *testing.T) {
	for _, argv := range [][]string{
		{"npm", "install"},
		{"npm", "ci"},
		{"npm", "add", "left-pad"},
		{"yarn", "install"},
		{"pnpm", "install"},
	} {
		p, ok := Analyze(argv)
		if !ok {
			t.Fatalf("%v was not claimed", argv)
		}
		if p.Name != "npm-install" {
			t.Fatalf("%v claimed by %q", argv, p.Name)
		}
		// The install runs exactly as written: npm's own log level decides
		// how verbose the output is.
		if strings.Join(p.Argv, " ") != strings.Join(argv, " ") {
			t.Fatalf("%v was rewritten to %v", argv, p.Argv)
		}
	}
}

// A command that is not an install is left alone.
func TestPlanNpmInstallLeavesOtherCommands(t *testing.T) {
	for _, argv := range [][]string{
		{"npm", "test"},
		{"npm", "run", "build"},
		{"npm", "publish"},
		{"yarn", "run", "lint"},
	} {
		if p, ok := Analyze(argv); ok && p.Name == "npm-install" {
			t.Fatalf("%v was claimed by npm-install", argv)
		}
	}
}

// The registry progress lines report request status and timing; they carry no
// diagnostic.
func TestReduceNpmInstallDropsTheRegistryProgress(t *testing.T) {
	raw := "npm verbose cli /usr/local/bin/node /usr/local/bin/npm\n" +
		"npm info using npm@12.2.3\n" +
		"npm http fetch GET 200 https://registry.npmjs.org/express 411ms (cache hit)\n" +
		"npm http fetch GET 200 https://registry.npmjs.org/axios 4ms (cache hit)\n" +
		"npm verbose exit 0\n" +
		"\n" +
		"added 83 packages in 740ms\n"
	res := ReduceForTest("npm-install", []byte(raw))
	if res.Text == "" {
		t.Fatal("an install output was not recognized")
	}
	for _, unwanted := range []string{"npm http fetch", "npm verbose", "npm info using"} {
		if strings.Contains(res.Text, unwanted) {
			t.Fatalf("progress was kept (%q):\n%s", unwanted, res.Text)
		}
	}
	if !strings.Contains(res.Text, "added 83 packages in 740ms") {
		t.Fatalf("the summary was dropped:\n%s", res.Text)
	}
}

// Every error line is the diagnostic of a failed install and all of them
// survive.
func TestReduceNpmInstallKeepsEveryError(t *testing.T) {
	raw := "npm http fetch GET 404 https://registry.npmjs.org/nope 100ms (cache miss)\n" +
		"npm error code E404\n" +
		"npm error 404 Not Found - GET https://registry.npmjs.org/nope - Not found\n" +
		"npm error 404\n" +
		"npm error 404  The requested resource 'nope@*' could not be found.\n" +
		"npm error A complete log of this run can be found in: /home/u/.npm/_logs/x-debug-0.log\n"
	res := ReduceForTest("npm-install", []byte(raw))
	for _, want := range []string{
		"npm error code E404",
		"404 Not Found - GET",
		"The requested resource 'nope@*' could not be found",
		"A complete log of this run can be found in",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("dropped %q:\n%s", want, res.Text)
		}
	}
}

// The blocked-install-script advice is actionable and must survive.
func TestReduceNpmInstallKeepsTheScriptAdvice(t *testing.T) {
	raw := "npm warn install-scripts 1 package had install scripts blocked because they are not covered by allowScripts:\n" +
		"npm warn install-scripts   @parcel/watcher@2.6.0 (install: node-gyp rebuild)\n" +
		"npm warn install-scripts Run `npm install-scripts ls` to review.\n"
	res := ReduceForTest("npm-install", []byte(raw))
	if !strings.Contains(res.Text, "install scripts blocked") {
		t.Fatalf("the advice was dropped:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "@parcel/watcher@2.6.0") {
		t.Fatalf("the package name was dropped:\n%s", res.Text)
	}
}

func TestReduceNpmInstallRejectsForeign(t *testing.T) {
	for _, in := range []string{
		"",
		"hello world\n",
		"added 83 packages in 740ms\n",
	} {
		if r := ReduceForTest("npm-install", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}
