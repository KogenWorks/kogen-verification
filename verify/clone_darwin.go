package verify

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	sysCloneFileAt = 462
	cloneNoFollow  = 1
)

func cloneFolder(from, to string) bool {
	if st, err := os.Lstat(from); err != nil || !st.IsDir() {
		return false
	}
	source, err := syscall.BytePtrFromString(from)
	if err != nil {
		return false
	}
	target, err := syscall.BytePtrFromString(to)
	if err != nil {
		return false
	}
	currentDir := -2
	_, _, errno := syscall.Syscall6(sysCloneFileAt, uintptr(currentDir), uintptr(unsafe.Pointer(source)), uintptr(currentDir), uintptr(unsafe.Pointer(target)), cloneNoFollow, 0)
	if errno != 0 {
		os.RemoveAll(to)
		return false
	}
	return true
}
