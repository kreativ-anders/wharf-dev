package ownerfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAFileWithAWiderModeIsNarrowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a mode says nothing about access on Windows; its own test reads the access list")
	}
	for name, narrow := range map[string]func(string) error{
		"Write":    func(p string) error { return Write(p, []byte("new")) },
		"Restrict": Restrict,
	} {
		path := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(path, []byte("stale"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := narrow(path); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode = %o, want 600", name, info.Mode().Perm())
		}
	}
}
