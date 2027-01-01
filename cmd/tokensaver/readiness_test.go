package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/version"
)

var readinessItems = map[string][]string{
	"Desktop": {
		"Installation works on a clean supported system",
		"Single-executable launch works",
		"Tray startup works",
		"Tray shutdown works",
		"Connection badge updates correctly",
		"Multiple clients can connect simultaneously",
		"Multiple projects remain isolated",
		"Agent configuration installation works",
		"Existing user configuration is preserved",
		"Analytics match CLI results",
		"Project selection works",
		"Reconnection works after restart",
		"Error states are understandable",
		"No background process leaks remain",
	},
	"CLI": {
		"`tokensaver --help`",
		"`tokensaver version`",
		"`tokensaver doctor`",
		"`tokensaver serve`",
		"`tokensaver config`",
		"`tokensaver init`",
		"`tokensaver analytics`",
		"`tokensaver cache stats`",
		"`tokensaver cache clear`",
		"`tokensaver brief`",
		"`tokensaver ask`",
		"Existing inspection and command workflows",
	},
	"Packaging": {
		"Linux amd64",
		"Linux arm64 CLI",
		"Windows amd64",
		"Windows arm64 CLI",
		"macOS amd64 CLI",
		"macOS arm64 CLI",
		"Linux AppImage",
		"Linux Debian package",
		"Linux RPM package",
		"Windows desktop archive",
		"macOS desktop archive",
		"Artifact checksums",
		"Version stamping",
		"Dependency notices",
		"Installation documentation",
		"Uninstallation documentation",
	},
}

func TestReleaseReadinessChecklist(t *testing.T) {
	root := repoRoot()
	data, err := os.ReadFile(filepath.Join(root, "docs", "verification.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	statuses := map[string]bool{
		"Verified locally": true,
		"Covered by tests": true,
		"Covered by CI":    true,
		"Not verified":     true,
	}
	rows := map[string]string{}
	for _, line := range strings.Split(doc, "\n") {
		if !strings.HasPrefix(line, "| ") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 3 {
			continue
		}
		key := strings.TrimSpace(cells[0])
		status := strings.TrimSpace(cells[1])
		if key == "Requirement" || strings.HasPrefix(key, "---") {
			continue
		}
		if !statuses[status] {
			t.Errorf("row %q has unknown status %q", key, status)
		}
		if strings.TrimSpace(cells[2]) == "" {
			t.Errorf("row %q has no evidence", key)
		}
		rows[key] = status
	}
	for section, items := range readinessItems {
		start := strings.Index(doc, "## "+section)
		if start < 0 {
			t.Fatalf("missing section %s", section)
		}
		for _, item := range items {
			if _, ok := rows[item]; !ok {
				t.Errorf("%s checklist item missing from the table: %q", section, item)
			}
		}
	}
}

func TestReleaseWorkflowsCoverPackagingTargets(t *testing.T) {
	root := repoRoot()
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(root, ".github", "workflows", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	release := read("release.yml")
	for _, want := range []string{
		"for os in linux darwin windows",
		"for arch in amd64 arm64",
		"actions/download-artifact@",
		"pattern: desktop-*",
		"merge-multiple: true",
		"_darwin_universal.zip",
		"_windows_amd64.zip",
		"_x86_64.AppImage",
		"_amd64.deb",
		"_x86_64.rpm",
		"SHA256SUMS",
		"attest-build-provenance",
		"notices.tar.gz",
		"-X tokensaver/internal/version.Version=",
		"tag matches version.go",
	} {
		if !strings.Contains(release, want) {
			t.Errorf("release.yml lost %q", want)
		}
	}
	ci := read("ci.yml")
	for _, want := range []string{
		"os: [ubuntu-latest, macos-latest, windows-latest]",
		"desktop/build.sh linux",
		"desktop/build.sh windows",
		"desktop/build.sh darwin",
		"actions/upload-artifact@",
		"name: desktop-${{ runner.os }}",
		"scripts/check-origin.py",
		"scripts/check-notices.py",
		"codesign --verify --strict --all-architectures",
		"-verify_arch x86_64 arm64",
		"desktop/smoke.sh",
		"desktop/smoke.ps1",
		"dpkg-deb -x",
		"rpm -qpl",
		"go test -race ./...",
		"go test ./...",
		"go run ./cmd/tokensaver filters test",
	} {
		if !strings.Contains(ci, want) {
			t.Errorf("ci.yml lost %q", want)
		}
	}
	for _, path := range []string{
		"desktop/build.sh",
		"desktop/packaging/linux.sh",
		"desktop/packaging/macos.sh",
		"scripts/check-origin.py",
		"scripts/check-notices.py",
		"desktop/packaging/native.sh",
		"desktop/packaging/README.txt",
		"THIRD_PARTY_NOTICES.md",
		"desktop/NOTICE.md",
		"desktop/THIRD_PARTY.txt",
	} {
		if _, err := os.Stat(filepath.Join(root, path)); err != nil {
			t.Errorf("packaging file missing: %v", err)
		}
	}
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"### Remove TokenSaver",
		"sudo apt remove tokensaver-desktop",
		"sudo dnf remove tokensaver-desktop",
		"--uninstall",
	} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("README installation/uninstallation docs lost %q", want)
		}
	}
}

func TestReleaseScopeAndEvidence(t *testing.T) {
	root := repoRoot()
	for file, required := range map[string][]string{
		"docs/development.md":   {"benchmarks/workflow_coverage.py", "benchmarks/measure.py"},
		"docs/compatibility.md": {"L1", "L2", "L3", "L4", "L5", "L6", "L7"},
		"docs/verification.md":  {"v" + version.Version, "Verification on Linux amd64", "Unverified", "Limits of the measurements"},
		".gitignore":            {"/semantic-review/"},
	} {
		doc := readRepoFile(t, root, file)
		for _, want := range required {
			if !strings.Contains(doc, want) {
				t.Errorf("%s is missing %q", file, want)
			}
		}
	}
}
