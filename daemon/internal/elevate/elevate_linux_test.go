package elevate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPkexecIsNotTakenFromThePath(t *testing.T) {
	dir := t.TempDir()
	planted := filepath.Join(dir, "pkexec")
	if err := os.WriteFile(planted, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	if got, err := findPkexec([]string{filepath.Join(dir, "missing")}); err == nil {
		t.Fatalf("found %s, want an error naming the fix", got)
	}
	if got, err := findPkexec([]string{planted}); err != nil || got != planted {
		t.Fatalf("found %q, %v, want %s", got, err, planted)
	}
}
