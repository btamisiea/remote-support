//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	shell32       = syscall.NewLazyDLL("shell32.dll")
	procIsAdmin   = shell32.NewProc("IsUserAnAdmin")
	procShellExec = shell32.NewProc("ShellExecuteW")
)

// isElevated reports whether the process holds an administrator token.
func isElevated() bool {
	r, _, _ := procIsAdmin.Call()
	return r != 0
}

// elevateSelf relaunches this executable with "runas", which shows the UAC
// consent dialog. The new process resumes the existing session using arg.
func elevateSelf(arg string) error {
	self, err := syscall.UTF16PtrFromString(executablePath())
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	params, _ := syscall.UTF16PtrFromString("-resume " + arg)
	ret, _, _ := procShellExec.Call(0, uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(self)), uintptr(unsafe.Pointer(params)), 0, 1)
	if ret <= 32 {
		return syscall.Errno(ret)
	}
	return nil
}
