package analyze

import (
	"strings"
	"testing"
)

func TestPlanPipInstall(t *testing.T) {
	for _, argv := range [][]string{
		{"pip", "install", "requests"},
		{"pip3", "install", "--user", "requests"},
		{"poetry", "install"},
	} {
		p, ok := Analyze(argv)
		if !ok {
			t.Fatalf("%v was not claimed", argv)
		}
		if p.Name != "pip-install" {
			t.Fatalf("%v claimed by %q", argv, p.Name)
		}
		// The install runs exactly as written.
		if strings.Join(p.Argv, " ") != strings.Join(argv, " ") {
			t.Fatalf("%v was rewritten to %v", argv, p.Argv)
		}
	}
}

// A command that is not an install is left alone.
func TestPlanPipInstallLeavesOtherCommands(t *testing.T) {
	for _, argv := range [][]string{
		{"pip", "uninstall", "requests"},
		{"pip", "list"},
		{"pip", "freeze"},
		{"poetry", "run", "pytest"},
		{"poetry", "add", "requests"},
	} {
		if p, ok := Analyze(argv); ok && p.Name == "pip-install" {
			t.Fatalf("%v was claimed by pip-install", argv)
		}
	}
}

// A requirement that was already met installed nothing, so its line is not a
// diagnostic.
func TestReducePipInstallDropsSatisfiedRequirements(t *testing.T) {
	raw := "Defaulting to user installation because normal site-packages is not writeable\n" +
		"Collecting requests\n" +
		"  Downloading requests-2.34.2-py3-none-any.whl (65 kB)\n" +
		"Requirement already satisfied: charset_normalizer<4,>=2 in /usr/lib/python3.14/site-packages (3.5.1)\n" +
		"Requirement already satisfied: idna<4,>=2.5 in /usr/lib/python3.14/site-packages (3.20)\n" +
		"Requirement already satisfied: urllib3<3,>=1.26 in /usr/lib/python3.14/site-packages (2.8.0)\n" +
		"Installing collected packages: requests\n" +
		"Successfully installed requests-2.34.2\n"
	res := ReduceForTest("pip-install", []byte(raw))
	if res.Text == "" {
		t.Fatal("an install output was not recognized")
	}
	for _, unwanted := range []string{"Requirement already satisfied", "Downloading requests-2.34.2"} {
		if strings.Contains(res.Text, unwanted) {
			t.Fatalf("progress was kept (%q):\n%s", unwanted, res.Text)
		}
	}
	// The lines that say what happened are kept.
	for _, want := range []string{
		"Collecting requests",
		"Installing collected packages: requests",
		"Successfully installed requests-2.34.2",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("dropped %q:\n%s", want, res.Text)
		}
	}
}

// A failing install's error lines are the whole diagnostic.
func TestReducePipInstallKeepsEveryError(t *testing.T) {
	raw := "Collecting this-pkg-does-not-exist-xyz123\n" +
		"ERROR: Could not find a version that satisfies the requirement this-pkg-does-not-exist-xyz123 (from versions: none)\n" +
		"ERROR: No matching distribution found for this-pkg-does-not-exist-xyz123\n"
	res := ReduceForTest("pip-install", []byte(raw))
	for _, want := range []string{
		"ERROR: Could not find a version that satisfies the requirement",
		"ERROR: No matching distribution found for this-pkg-does-not-exist-xyz123",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("dropped %q:\n%s", want, res.Text)
		}
	}
}

// pip's warnings are diagnostics too: they name a broken installation.
func TestReducePipInstallKeepsWarnings(t *testing.T) {
	raw := "WARNING: Ignoring invalid distribution ~ix (/usr/lib/python3.14/site-packages)\n" +
		"Requirement already satisfied: six in /usr/lib/python3.14/site-packages (1.17.0)\n"
	res := ReduceForTest("pip-install", []byte(raw))
	if !strings.Contains(res.Text, "WARNING: Ignoring invalid distribution") {
		t.Fatalf("the warning was dropped:\n%s", res.Text)
	}
}

func TestReducePipInstallRejectsForeign(t *testing.T) {
	for _, in := range []string{
		"",
		"hello world\n",
		"Collecting requests\n",
	} {
		if r := ReduceForTest("pip-install", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}
