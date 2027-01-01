package cli

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestStandaloneExport(t *testing.T) {
	tempProject(t)
	out := captureOutput(t, func() {
		if err := Run([]string{"config", "standalone"}); err != nil {
			t.Fatal(err)
		}
	})
	if out != string(standaloneScript) || !strings.HasPrefix(out, "#!/bin/sh\n") || !strings.Contains(out, "--sandbox read-only") {
		t.Fatal("missing shell helper")
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Fatal("stdout export wrote files", files, err)
	}
	args := []string{"config", "standalone", "--output", "reader.sh"}
	if err := Run(args); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile("reader.sh"); err != nil || !bytes.Equal(data, standaloneScript) {
		t.Fatal("wrong export", err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat("reader.sh"); err != nil || info.Mode().Perm() != 0600 {
			t.Fatal(info, err)
		}
	}
	if err := os.WriteFile("reader.sh", []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{args, {"config", "standalone", "--tray"}, {"config", "standalone", "--output", "other", "extra"}} {
		if err := Run(bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if data, err := os.ReadFile("reader.sh"); err != nil || string(data) != "keep" {
		t.Fatal("overwrote file", err)
	}
	if _, err := os.Stat("other"); !os.IsNotExist(err) {
		t.Fatal("wrote despite extra argument", err)
	}
}
