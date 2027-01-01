package analyze

import (
	"strings"
	"testing"
)

// A diagnostic repeated at five locations names all five.
func TestCargoBuildKeepsEveryLocation(t *testing.T) {
	var b strings.Builder
	for _, loc := range []string{"src/a.rs:2:5", "src/b.rs:3:5", "src/c.rs:4:5", "src/d.rs:5:5", "src/e.rs:6:5"} {
		b.WriteString("error[E0308]: mismatched types\n")
		b.WriteString(" --> " + loc + "\n  |\n2 |     let x: i32 = \"s\";\n  |            ---   ^^^ expected `i32`, found `&str`\n\n")
	}
	b.WriteString("error: could not compile `proj` (lib) due to 5 previous errors\n")
	res := ReduceForTest("cargo-build", []byte(b.String()))
	for _, loc := range []string{"src/a.rs:2:5", "src/b.rs:3:5", "src/c.rs:4:5", "src/d.rs:5:5", "src/e.rs:6:5"} {
		if !strings.Contains(res.Text, loc) {
			t.Fatalf("location lost %q:\n%s", loc, res.Text)
		}
	}
}

// A whitespace-only change survives in the reduced diff.
func TestGitDiffKeepsTrailingWhitespace(t *testing.T) {
	raw := "diff --git a/x.txt b/x.txt\n" +
		"index 1111111..2222222 100644\n" +
		"--- a/x.txt\n" +
		"+++ b/x.txt\n" +
		"@@ -1 +1 @@\n" +
		"-line without spaces\n" +
		"+line with spaces   \n"
	res := reduceGitDiff([]byte(raw))
	if !strings.Contains(res.Text, "+line with spaces   ") {
		t.Fatalf("trailing whitespace trimmed:\n%q", res.Text)
	}
}

// docker ps keeps every published mapping.
func TestDockerPsKeepsAllPortMappings(t *testing.T) {
	raw := "CONTAINER ID                                           IMAGE                                                  COMMAND                                               CREATED                                                STATUS                                                PORTS                                                                                                                               NAMES\n" +
		"abcdef123456                                           app:1.0                                                \"/run\"                                                2 hours ago                                            Up 2 hours                                            0.0.0.0:6001->6001/tcp, [::]:6001->6001/tcp, 0.0.0.0:8100->8080/tcp, [::]:8100->8080/tcp                                           web\n"
	res := reduceDockerPs([]byte(raw))
	for _, want := range []string{"6001->6001", "8100->8080"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("mapping lost %q:\n%s", want, res.Text)
		}
	}
}

// Legacy docker images table keeps the tag.
func TestDockerImagesLegacyKeepsTag(t *testing.T) {
	raw := "REPOSITORY                                                  TAG                                               IMAGE ID                                               CREATED                                                SIZE\n" +
		"app                                                         1.25                                              abcdef123456                                           2 days ago                                             283MB\n" +
		"app                                                         latest                                            abcdef123456                                           2 days ago                                             283MB\n"
	res := reduceDockerImages([]byte(raw))
	if !strings.Contains(res.Text, "app") || !strings.Contains(res.Text, "1.25") || !strings.Contains(res.Text, "latest") {
		t.Fatalf("tag lost:\n%s", res.Text)
	}
}

// Compose's table, which starts with NAME, parses like docker ps.
func TestDockerComposePsParses(t *testing.T) {
	raw := "NAME                                                        IMAGE                                                  COMMAND                                               STATUS                                                PORTS\n" +
		"shop-web-1                                                app:1.0                                                \"/run\"                                                Up 2 hours                                            0.0.0.0:8080->8080/tcp\n"
	res := reduceDockerPs([]byte(raw))
	if strings.TrimSpace(res.Text) == "" {
		t.Fatal("compose table refused")
	}
	if !strings.Contains(res.Text, "shop-web-1") || !strings.Contains(res.Text, "8080->8080") {
		t.Fatalf("compose row mangled:\n%s", res.Text)
	}
}
