//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32        = windows.NewLazySystemDLL("user32.dll")
	procSendInput = user32.NewProc("SendInput")
	procGetSys    = user32.NewProc("GetSystemMetrics")
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseMove     = 0x0001
	mouseDown     = 0x0002
	mouseUp       = 0x0004
	mouseWheel    = 0x0800
	keyEventUp    = 0x0002
	vkBack        = 0x08
	vkTab         = 0x09
	vkReturn      = 0x0D
	vkShift       = 0x10
	vkControl     = 0x11
	vkMenu        = 0x12
	vkEscape      = 0x1B
	vkSpace       = 0x20
	vkLeft        = 0x25
	vkUp          = 0x26
	vkRight       = 0x27
	vkDown        = 0x28
	vkLWin        = 0x5B
)

type mouseInput struct {
	dx, dy      int32
	mouseData   uint32
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// Windows INPUT is 40 bytes on x64: a 4-byte type, 4 bytes of padding, then a
// 32-byte union (MOUSEINPUT is 28 bytes padded to 32). Sending a larger cbSize
// makes SendInput reject the call, which is why nothing was being injected.
type mouseInputT struct {
	inputType uint32
	_         uint32
	mi        mouseInput
}

type keybdInputT struct {
	inputType uint32
	_         uint32
	ki        keybdInput
	_         [8]byte
}

const inputSize = 40

// Virtual desktop metrics: 76 = X, 77 = Y, 78 = width, 79 = height.
func virtualDesktop() (x, y, w, h int32) {
	xv, _, _ := procGetSys.Call(76)
	yv, _, _ := procGetSys.Call(77)
	wv, _, _ := procGetSys.Call(78)
	hv, _, _ := procGetSys.Call(79)
	return int32(xv), int32(yv), int32(wv), int32(hv)
}

func sendMouse(mi mouseInput) {
	in := mouseInputT{inputType: inputMouse, mi: mi}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), inputSize)
}

func sendKey(ki keybdInput) {
	in := keybdInputT{inputType: inputKeyboard, ki: ki}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), inputSize)
}

// injectMouse moves to a normalized position and optionally presses a button.
// When `hasButton` is false the event is a plain move.
func injectMouse(nx, ny float64, button int, down bool, hasButton bool) {
	// The technician's coordinates are relative to the display being streamed.
	// Convert to absolute coordinates over the whole virtual desktop, which is
	// what Windows expects with MOUSEEVENTF_VIRTUALDESK.
	d := Display{Width: 1920, Height: 1080}
	if v, ok := activeDisplay.Load().(Display); ok {
		d = v
	}
	vx, vy, vw, vh := virtualDesktop()
	if vw < 2 {
		vw = 2
	}
	if vh < 2 {
		vh = 2
	}
	ax := float64(d.Left) + nx*float64(d.Width)
	ay := float64(d.Top) + ny*float64(d.Height)
	dx := int32((ax - float64(vx)) / float64(vw-1) * 65535)
	dy := int32((ay - float64(vy)) / float64(vh-1) * 65535)
	if dx < 0 {
		dx = 0
	}
	if dx > 65535 {
		dx = 65535
	}
	if dy < 0 {
		dy = 0
	}
	if dy > 65535 {
		dy = 65535
	}
	flags := uint32(mouseMove | 0x8000 | 0x4000) // MOVE | ABSOLUTE | VIRTUALDESK
	mi := mouseInput{dx: dx, dy: dy, dwFlags: flags}
	if hasButton {
		switch button {
		case 1:
			mi.mouseData = 0x0010 // XBUTTON1
			mi.dwFlags |= 0x0080
		case 2:
			mi.mouseData = 0x0020
			mi.dwFlags |= 0x0080
		default:
			if down {
				mi.dwFlags |= mouseDown
			} else {
				mi.dwFlags |= mouseUp
			}
		}
	}
	sendMouse(mi)
}

func injectWheel(dy int) {
	delta := uint32(120)
	if dy < 0 {
		neg := int32(-120)
		delta = uint32(neg)
	}
	mi := mouseInput{mouseData: delta, dwFlags: mouseWheel}
	sendMouse(mi)
}

func vkFor(key string, code int) uint16 {
	switch key {
	case "Enter":
		return vkReturn
	case "Tab":
		return vkTab
	case "Escape":
		return vkEscape
	case "Backspace":
		return vkBack
	case " ":
		return vkSpace
	case "Shift":
		return vkShift
	case "Control":
		return vkControl
	case "Alt":
		return vkMenu
	case "Meta":
		return vkLWin
	case "ArrowLeft":
		return vkLeft
	case "ArrowUp":
		return vkUp
	case "ArrowRight":
		return vkRight
	case "ArrowDown":
		return vkDown
	}
	if len(key) == 1 {
		// US layout: letters and digits map directly to their virtual key.
		c := key[0]
		if c >= 'a' && c <= 'z' {
			return uint16(c - 'a' + 'A')
		}
		if c >= 'A' && c <= 'Z' {
			return uint16(c)
		}
		if c >= '0' && c <= '9' {
			return uint16(c)
		}
	}
	if code > 0 {
		return uint16(code)
	}
	return 0
}

func injectKey(key string, code int, down bool) {
	vk := vkFor(key, code)
	if vk == 0 {
		return
	}
	ki := keybdInput{wVk: vk}
	if !down {
		ki.dwFlags = keyEventUp
	}
	sendKey(ki)
}

func controlSupported() bool { return true }
