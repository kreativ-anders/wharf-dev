package ownerfile

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

var (
	procGetNamedSecurityInfoW = advapi32.NewProc("GetNamedSecurityInfoW")
	procConvertSDToStringSDW  = advapi32.NewProc("ConvertSecurityDescriptorToStringSecurityDescriptorW")
)

// A secret allows its owner and SYSTEM only, whatever the folder it lands in
// lets everybody else do: new, there before, or written by another program.
func TestASecretAllowsItsOwnerOnly(t *testing.T) {
	for name, write := range map[string]func(path string) error{
		"new": func(p string) error {
			if err := os.Remove(p); err != nil {
				return err
			}
			return Write(p, []byte("secret"))
		},
		"there before": func(p string) error { return Write(p, []byte("secret")) },
		"restricted":   Restrict,
	} {
		path := filepath.Join(t.TempDir(), "secret")
		if err := os.WriteFile(path, []byte("stale"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := write(path); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		// INFO: Windows may add "AI" (auto-inherited) to the flags; it changes
		// nothing about who has access.
		if got := strings.Replace(dacl(t, path), "D:PAI(", "D:P(", 1); got != ownerOnlySDDL {
			t.Fatalf("%s: DACL = %q, want %q", name, got, ownerOnlySDDL)
		}
	}
}

func dacl(t *testing.T, path string) string {
	t.Helper()
	name, _ := syscall.UTF16PtrFromString(path)
	var sd uintptr
	if r, _, _ := procGetNamedSecurityInfoW.Call(uintptr(unsafe.Pointer(name)), seFileObject, daclSecurityInformation, 0, 0, 0, 0, uintptr(unsafe.Pointer(&sd))); r != 0 {
		t.Fatalf("GetNamedSecurityInfo: %v", syscall.Errno(r))
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	var str *uint16
	if r, _, err := procConvertSDToStringSDW.Call(sd, sddlRevision1, daclSecurityInformation, uintptr(unsafe.Pointer(&str)), 0); r == 0 {
		t.Fatalf("ConvertSecurityDescriptorToStringSecurityDescriptor: %v", err)
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(str)))
	n := 0
	for p := unsafe.Pointer(str); *(*uint16)(p) != 0; p = unsafe.Add(p, 2) {
		n++
	}
	return syscall.UTF16ToString(unsafe.Slice(str, n))
}
