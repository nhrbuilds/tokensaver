package analyze

import (
	"strings"
	"testing"
)

func TestPlanDockerBuild(t *testing.T) {
	for _, argv := range [][]string{
		{"docker", "build"},
		{"docker", "build", "."},
		{"docker", "build", "-t", "app", "."},
	} {
		p, ok := Analyze(argv)
		if !ok {
			t.Fatalf("%v was not claimed", argv)
		}
		if p.Name != "docker-build" {
			t.Fatalf("%v claimed by %q", argv, p.Name)
		}
		// No flag is injected: buildkit's own text carries the diagnostic.
		if strings.Join(p.Argv, " ") != strings.Join(argv, " ") {
			t.Fatalf("%v was rewritten to %v", argv, p.Argv)
		}
	}
}

// Another docker subcommand is never claimed.
func TestPlanDockerBuildLeavesOtherSubcommands(t *testing.T) {
	for _, argv := range [][]string{
		{"docker", "ps"},
		{"docker", "images"},
		{"docker", "logs", "app"},
		{"docker", "run", "app"},
	} {
		if p, ok := Analyze(argv); ok && p.Name == "docker-build" {
			t.Fatalf("%v was claimed by docker-build", argv)
		}
	}
}

// The diagnostic is the point: the failing step's output, its error line, the
// Dockerfile location and the final error all survive.
func TestReduceDockerBuildKeepsTheDiagnostic(t *testing.T) {
	raw := "#0 building with \"default\" instance using docker driver\n" +
		"\n" +
		"#7 [3/3] RUN nonexistent-command-xyz\n" +
		"#7 0.154 /bin/sh: nonexistent-command-xyz: not found\n" +
		"#7 ERROR: process \"/bin/sh -c nonexistent-command-xyz\" did not complete successfully: exit code: 127\n" +
		"------\n" +
		" > [3/3] RUN nonexistent-command-xyz:\n" +
		"0.154 /bin/sh: nonexistent-command-xyz: not found\n" +
		"------\n" +
		"Dockerfile:3\n" +
		"--------------------\n" +
		"   1 |     FROM alpine:3.19\n" +
		"   2 |     RUN echo hello\n" +
		"   3 | >>> RUN nonexistent-command-xyz\n" +
		"--------------------\n" +
		"ERROR: failed to build: failed to solve: process \"/bin/sh -c nonexistent-command-xyz\" did not complete successfully: exit code: 127\n"
	res := ReduceForTest("docker-build", []byte(raw))
	if res.Text == "" {
		t.Fatal("a build log was not recognized")
	}
	for _, want := range []string{
		"#7 [3/3] RUN nonexistent-command-xyz",
		"/bin/sh: nonexistent-command-xyz: not found",
		"#7 ERROR: process",
		"Dockerfile:3",
		"ERROR: failed to build: failed to solve",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("dropped %q:\n%s", want, res.Text)
		}
	}
}

// The layer progress lines report bytes moved and digests; they carry no
// diagnostic and are dropped.
func TestReduceDockerBuildDropsTheLayerProgress(t *testing.T) {
	raw := "#5 [1/3] FROM docker.io/library/alpine:3.19@sha256:6baf\n" +
		"#5 resolve docker.io/library/alpine:3.19@sha256:6baf done\n" +
		"#5 sha256:83b2b6703a620bf2e001ab57f7adc414d891787b3c59859b1b62909e48dd2242 581B / 581B done\n" +
		"#5 extracting sha256:17a39c0ba978cc27001e9c56a480f981d 0.1s done\n" +
		"#5 DONE 0.9s\n" +
		"#6 [2/3] RUN echo hello\n" +
		"#6 0.211 hello\n"
	res := ReduceForTest("docker-build", []byte(raw))
	for _, unwanted := range []string{"sha256:83b2b670", "extracting sha256", "DONE 0.9s", "581B / 581B"} {
		if strings.Contains(res.Text, unwanted) {
			t.Fatalf("layer progress was kept (%q):\n%s", unwanted, res.Text)
		}
	}
	// The step headers and the step output survive.
	if !strings.Contains(res.Text, "#5 [1/3] FROM") || !strings.Contains(res.Text, "#6 0.211 hello") {
		t.Fatalf("a step was lost:\n%s", res.Text)
	}
}

// A successful build has no diagnostic at all; the analyzer reduces the
// progress but keeps the step headers.
func TestReduceDockerBuildKeepsASuccessfulBuild(t *testing.T) {
	raw := "#0 building with \"default\" instance\n" +
		"#1 [internal] load build definition from Dockerfile\n" +
		"#5 sha256:83b2b670 581B / 581B done\n" +
		"#6 [2/3] RUN echo hello\n" +
		"#6 0.211 hello\n" +
		"#6 DONE 0.2s\n"
	res := ReduceForTest("docker-build", []byte(raw))
	if res.Text == "" {
		t.Fatal("a build log was not recognized")
	}
	if !strings.Contains(res.Text, "#6 [2/3] RUN echo hello") {
		t.Fatalf("a step header was lost:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "581B / 581B") {
		t.Fatalf("layer progress was kept:\n%s", res.Text)
	}
}

func TestReduceDockerBuildRejectsForeign(t *testing.T) {
	for _, in := range []string{
		"",
		"hello world\n",
		"CONTAINER ID   IMAGE\n",
	} {
		if r := ReduceForTest("docker-build", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}
