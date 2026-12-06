//go:build linux

package main

import (
	"os/exec"
	"strconv"
	"strings"
)

func have(bin string) bool { _, err := exec.LookPath(bin); return err == nil }

func displaySet() bool {
	out, err := exec.Command("sh", "-c", "printf %s \"$DISPLAY\"").Output()
	return err == nil && len(strings.TrimSpace(string(out))) > 0
}

func controlSupported() bool { return have("xdotool") && displaySet() }

func screenSize() (int, int) {
	out, err := exec.Command("xdotool", "getdisplaygeometry").Output()
	if err != nil {
		return 1920, 1080
	}
	f := strings.Fields(string(out))
	if len(f) != 2 {
		return 1920, 1080
	}
	w, _ := strconv.Atoi(f[0])
	h, _ := strconv.Atoi(f[1])
	return w, h
}

func injectMouse(nx, ny float64, button int, down bool, hasButton bool) {
	w, h := screenSize()
	x, y := int(nx*float64(w)), int(ny*float64(h))
	if !hasButton {
		exec.Command("xdotool", "mousemove", "--sync", strconv.Itoa(x), strconv.Itoa(y)).Run()
		return
	}
	btn := "1"
	if button == 1 {
		btn = "2"
	} else if button == 2 {
		btn = "3"
	}
	action := "mouseup"
	if down {
		action = "mousedown"
	}
	exec.Command("xdotool", "mousemove", "--sync", strconv.Itoa(x), strconv.Itoa(y), action, btn).Run()
}

func injectWheel(dy int) {
	btn := "4"
	if dy > 0 {
		btn = "5"
	}
	exec.Command("xdotool", "click", btn).Run()
}

func xdotoolKey(key string) string {
	switch key {
	case " ":
		return "space"
	case "Enter":
		return "Return"
	case "Escape":
		return "Escape"
	case "Tab":
		return "Tab"
	case "Backspace":
		return "BackSpace"
	case "ArrowLeft":
		return "Left"
	case "ArrowRight":
		return "Right"
	case "ArrowUp":
		return "Up"
	case "ArrowDown":
		return "Down"
	case "Control":
		return "ctrl"
	case "Shift":
		return "shift"
	case "Alt":
		return "alt"
	case "Meta":
		return "super"
	}
	if len(key) == 1 {
		return key
	}
	return ""
}

func injectKey(key string, code int, down bool) {
	k := xdotoolKey(key)
	if k == "" {
		return
	}
	if down {
		exec.Command("xdotool", "keydown", k).Run()
	} else {
		exec.Command("xdotool", "keyup", k).Run()
	}
}
