//go:build darwin

package main

import (
	"fmt"
	"os/exec"
	"strconv"
)

func have(bin string) bool { _, err := exec.LookPath(bin); return err == nil }

// macOS input goes through cliclick (mouse) and osascript (keys). Both need the
// user to grant Accessibility permission; without cliclick the session is
// view-only and the viewer says so.
func controlSupported() bool { return have("cliclick") }

func screenSize() (int, int) {
	out, err := exec.Command("osascript", "-e",
		`tell application "Finder" to get bounds of window of desktop`).Output()
	var a, b, w, h int
	if err == nil {
		if n, _ := fmt.Sscanf(string(out), "%d, %d, %d, %d", &a, &b, &w, &h); n == 4 && w > 0 && h > 0 {
			return w, h
		}
	}
	return 1920, 1080
}

func injectMouse(nx, ny float64, button int, down bool, hasButton bool) {
	if !have("cliclick") {
		return
	}
	w, h := screenSize()
	x, y := int(nx*float64(w)), int(ny*float64(h))
	move := "m:" + strconv.Itoa(x) + "," + strconv.Itoa(y)
	if !hasButton {
		exec.Command("cliclick", move).Run()
		return
	}
	// cliclick: dd:left / du:left, dd:right, dd:middle
	name := "left"
	if button == 1 {
		name = "right"
	} else if button == 2 {
		name = "middle"
	}
	action := "du"
	if down {
		action = "dd"
	}
	exec.Command("cliclick", move, action+":"+name).Run()
}

func injectWheel(dy int) {
	if !have("cliclick") {
		return
	}
	key := "ku" // scroll up
	if dy > 0 {
		key = "kd"
	}
	exec.Command("cliclick", key+":3").Run()
}

func injectKey(key string, code int, down bool) {
	// System Events has no key-up, so modifiers held by the technician are not
	// reproduced faithfully; ordinary keystrokes work.
	if !down {
		return
	}
	script := ""
	switch key {
	case "Enter":
		script = "key code 36"
	case "Tab":
		script = "key code 48"
	case "Escape":
		script = "key code 53"
	case "Backspace":
		script = "key code 51"
	case "ArrowLeft":
		script = "key code 123"
	case "ArrowRight":
		script = "key code 124"
	case "ArrowUp":
		script = "key code 126"
	case "ArrowDown":
		script = "key code 125"
	}
	if script == "" && len(key) == 1 && key != `"` && key != `\` {
		script = `keystroke "` + key + `"`
	}
	if script == "" {
		return
	}
	exec.Command("osascript", "-e", `tell application "System Events" to `+script).Run()
}
