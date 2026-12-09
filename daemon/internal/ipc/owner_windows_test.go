package ipc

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

// The token file allows its owner and SYSTEM only, whatever the folder it
// lands in lets everybody else do — a file there before included.
func TestTheEndpointFileAllowsItsOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wharf.endpoint")
	if err := os.WriteFile(path, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteEndpoint(path, Endpoint{Transport: TransportTCP, Address: "127.0.0.1:1", Token: "secret"}); err != nil {
		t.Fatal(err)
	}
	// INFO: Windows may add "AI" (auto-inherited) to the flags; it changes
	// nothing about who has access.
	if got := strings.Replace(dacl(t, path), "D:PAI(", "D:P(", 1); got != ownerOnlySDDL {
		t.Fatalf("DACL = %q, want %q", got, ownerOnlySDDL)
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
