package setup

import (
	"context"
	"golang.org/x/sys/windows"
	"runtime"
	"unsafe"
)

var (
	advapi     = windows.NewLazySystemDLL("advapi32.dll")
	credRead   = advapi.NewProc("CredReadW")
	credWrite  = advapi.NewProc("CredWriteW")
	credDelete = advapi.NewProc("CredDeleteW")
	credFree   = advapi.NewProc("CredFree")
)

const genericCredential = 1
const persistLocalMachine = 2

type credential struct {
	Flags, Type             uint32
	TargetName, Comment     *uint16
	LastWritten             windows.Filetime
	Size                    uint32
	Blob                    *byte
	Persist, AttributeCount uint32
	Attributes              uintptr
	Alias, User             *uint16
}

func target(name string) *uint16 {
	s, _ := windows.UTF16PtrFromString(service + "/" + name)
	return s
}
func (SystemVault) Read(_ context.Context, name string) (string, error) {
	var c *credential
	ok, _, err := credRead.Call(uintptr(unsafe.Pointer(target(name))), genericCredential, 0, uintptr(unsafe.Pointer(&c)))
	if ok == 0 {
		if err == windows.ERROR_NOT_FOUND {
			return "", ErrMissing
		}
		return "", ErrVault
	}
	defer credFree.Call(uintptr(unsafe.Pointer(c)))
	if c.Size > 2560 || c.Blob == nil {
		return "", ErrVault
	}
	return string(unsafe.Slice(c.Blob, c.Size)), nil
}
func (SystemVault) Store(_ context.Context, name, value string) error {
	if value == "" || len(value) > 2560 {
		return ErrVault
	}
	raw := []byte(value)
	c := credential{Type: genericCredential, TargetName: target(name), Blob: &raw[0], Size: uint32(len(raw)), Persist: persistLocalMachine}
	ok, _, _ := credWrite.Call(uintptr(unsafe.Pointer(&c)), 0)
	runtime.KeepAlive(c)
	if ok == 0 {
		return ErrVault
	}
	return nil
}
func (SystemVault) Remove(_ context.Context, name string) error {
	ok, _, err := credDelete.Call(uintptr(unsafe.Pointer(target(name))), genericCredential, 0)
	if ok == 0 && err != windows.ERROR_NOT_FOUND {
		return ErrVault
	}
	return nil
}
