package ownerfile

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// ownerOnlySDDL grants the file's owner and SYSTEM full access and nobody
// else; "P" stops the folder's entries from being inherited. A mode such as
// 0o600 means nothing to Windows, and a Wharf folder outside the user's
// profile (WHARF_ROOT) may let every local user read what it holds.
const ownerOnlySDDL = "D:P(A;;FA;;;OW)(A;;FA;;;SY)"

var (
	advapi32                      = syscall.NewLazyDLL("advapi32.dll")
	procConvertStringSDToSD       = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	procGetSecurityDescriptorDacl = advapi32.NewProc("GetSecurityDescriptorDacl")
	procSetNamedSecurityInfoW     = advapi32.NewProc("SetNamedSecurityInfoW")
)

const (
	sddlRevision1                    = 1
	seFileObject                     = 1
	daclSecurityInformation          = 0x00000004
	protectedDaclSecurityInformation = 0x80000000
)

// Write writes a file only its owner can read. A new file is created
// with that access, so a secret is never readable under inherited rights,
// not even for a moment. A file that cannot be removed gets the same access
// before the secret is written into it.
func Write(path string, body []byte) error {
	sd, err := ownerOnlyDescriptor()
	if err != nil {
		return err
	}
	defer syscall.LocalFree(syscall.Handle(sd))

	_ = os.Remove(path)
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sa := syscall.SecurityAttributes{Length: uint32(unsafe.Sizeof(syscall.SecurityAttributes{})), SecurityDescriptor: sd}
	h, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, &sa, syscall.CREATE_NEW, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(err, syscall.ERROR_FILE_EXISTS) {
		if err := protect(name, sd); err != nil {
			return err
		}
		return os.WriteFile(path, body, 0o600)
	}
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), path)
	if _, err := f.Write(body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Restrict takes an existing file away from everybody but its owner and SYSTEM.
func Restrict(path string) error {
	sd, err := ownerOnlyDescriptor()
	if err != nil {
		return err
	}
	defer syscall.LocalFree(syscall.Handle(sd))
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return protect(name, sd)
}

func ownerOnlyDescriptor() (uintptr, error) {
	sddl, err := syscall.UTF16PtrFromString(ownerOnlySDDL)
	if err != nil {
		return 0, err
	}
	var sd uintptr
	if r, _, err := procConvertStringSDToSD.Call(uintptr(unsafe.Pointer(sddl)), sddlRevision1, uintptr(unsafe.Pointer(&sd)), 0); r == 0 {
		return 0, err
	}
	return sd, nil
}

// protect replaces the access of an existing file with the descriptor's.
func protect(name *uint16, sd uintptr) error {
	var present, defaulted int32
	var dacl uintptr
	if r, _, err := procGetSecurityDescriptorDacl.Call(sd, uintptr(unsafe.Pointer(&present)), uintptr(unsafe.Pointer(&dacl)), uintptr(unsafe.Pointer(&defaulted))); r == 0 {
		return err
	}
	if r, _, _ := procSetNamedSecurityInfoW.Call(uintptr(unsafe.Pointer(name)), seFileObject, daclSecurityInformation|protectedDaclSecurityInformation, 0, 0, dacl, 0); r != 0 {
		return syscall.Errno(r)
	}
	return nil
}
