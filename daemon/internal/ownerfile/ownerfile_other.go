//go:build !windows

package ownerfile

import "os"

// Write writes a file only its owner can read.
func Write(path string, body []byte) error {
	// WARNING: os.WriteFile applies the mode only to a file it creates. A
	// stale endpoint file with a wider mode — restored from a backup, copied
	// by hand — would keep it and show the token to every local user, so the
	// old file goes first and the chmod covers a removal that failed.
	_ = os.Remove(path)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return err
	}
	return Restrict(path)
}

// Restrict takes an existing file away from everybody but its owner.
func Restrict(path string) error { return os.Chmod(path, 0o600) }
