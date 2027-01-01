package version

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReleaseVersionConsistency(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate release consistency test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "..", ".."))
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		return string(data)
	}

	// An RC tag is valid when the source, changelog and packaged executable
	// all carry that same version. Do not pin the test to a single stable tag.
	_, current, ok := strings.Cut(read("CHANGELOG.md"), "\n## ")
	if !ok || Version == "" || !strings.HasPrefix(current, Version+" (") {
		t.Fatalf("first changelog heading must match version %q", Version)
	}
	if !strings.Contains(read("desktop/build.sh"), "internal/version/version.go") {
		t.Error("desktop packaging must read the CLI version")
	}

	formula := read("Formula/tokensaver.rb")
	if !strings.Contains(formula, "class Tokensaver < Formula") || !strings.Contains(formula, "std_go_args(ldflags: \"-s -w -X tokensaver/internal/version.Version=#{version}\")") {
		t.Error("Homebrew formula does not stamp the formula version")
	}
	readme := read("README.md")
	if !strings.Contains(readme, "`version`") || !strings.Contains(readme, "tokensaver.exe version") {
		t.Error("README examples do not expose the version command")
	}

	ci := read(".github/workflows/ci.yml")
	release := read(".github/workflows/release.yml")
	if strings.Contains(ci, "go-version:") || !strings.Contains(ci, "go-version-file: go.mod") {
		t.Error("CI must take its Go version from go.mod")
	}
	for _, required := range []string{
		"uses: ./.github/workflows/ci.yml",
		"needs: checks",
		"tag matches version.go",
		"go-version-file: go.mod",
		"contains(github.ref_name, '-')",
		"Extract current release notes",
		"name: Download tested desktop packages",
		"name: verify artifact list against installer",
		"body_path: ${{ runner.temp }}/release-notes.md",
		"grep -Fq 'asset=\"tokensaver_${version}_${os_name}_${arch_name}\"' scripts/install.sh",
	} {
		if !strings.Contains(release, required) {
			t.Errorf("release workflow is missing %q", required)
		}
	}
	if strings.Index(release, "name: Download tested desktop packages") > strings.Index(release, "name: verify artifact list against installer") {
		t.Error("release artifact verification must run after the native packages are downloaded")
	}

	tmp := t.TempDir()
	binary := filepath.Join(tmp, "tokensaver.exe")
	cmd := exec.Command("go", "build", "-o", binary, "./cmd/tokensaver")
	cmd.Dir = root
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build version probe: %v\n%s", err, output)
	}
	output, err := exec.Command(binary, "version").CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != "tokensaver "+Version {
		t.Fatalf("built binary version = %q, err %v; want tokensaver %s", output, err, Version)
	}
}
