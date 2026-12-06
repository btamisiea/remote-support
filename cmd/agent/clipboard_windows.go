//go:build windows

package main

import (
	"errors"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard      = user32.NewProc("OpenClipboard")
	procCloseClipboard     = user32.NewProc("CloseClipboard")
	procEmptyClipboard     = user32.NewProc("EmptyClipboard")
	procGetClipboardData   = user32.NewProc("GetClipboardData")
	procSetClipboardData   = user32.NewProc("SetClipboardData")
	procClipboardSequence  = user32.NewProc("GetClipboardSequenceNumber")
	procGlobalAlloc        = kernel32.NewProc("GlobalAlloc")
	procGlobalLock         = kernel32.NewProc("GlobalLock")
	procGlobalUnlock       = kernel32.NewProc("GlobalUnlock")
	procGlobalSize         = kernel32.NewProc("GlobalSize")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

// clipboardSequence changes whenever the clipboard content changes.
func clipboardSequence() uint32 {
	n, _, _ := procClipboardSequence.Call()
	return uint32(n)
}

func getClipboardText() (string, error) {
	if ok, _, _ := procOpenClipboard.Call(0); ok == 0 {
		return "", errors.New("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()

	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", errors.New("clipboard has no text")
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return "", errors.New("GlobalLock failed")
	}
	defer procGlobalUnlock.Call(h)

	size, _, _ := procGlobalSize.Call(h)
	n := size / 2
	if n == 0 {
		return "", nil
	}
	units := unsafe.Slice((*uint16)(unsafe.Pointer(p)), n)
	// Drop the trailing NUL if present.
	for i, u := range units {
		if u == 0 {
			units = units[:i]
			break
		}
	}
	return string(utf16.Decode(units)), nil
}

func setClipboardText(text string) error {
	if ok, _, _ := procOpenClipboard.Call(0); ok == 0 {
		return errors.New("OpenClipboard failed")
	}
	defer procCloseClipboard.Call()

	if ok, _, _ := procEmptyClipboard.Call(); ok == 0 {
		return errors.New("EmptyClipboard failed")
	}

	units := append(utf16.Encode([]rune(text)), 0)
	size := len(units) * 2
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(size))
	if h == 0 {
		return errors.New("GlobalAlloc failed")
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return errors.New("GlobalLock failed")
	}
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(units))
	copy(dst, units)
	procGlobalUnlock.Call(h)

	if ok, _, _ := procSetClipboardData.Call(cfUnicodeText, h); ok == 0 {
		return errors.New("SetClipboardData failed")
	}
	// Ownership of h transfers to the clipboard on success.
	return nil
}

var _ = syscall.Errno(0)

func clipboardSupported() bool { return true }
