//go:build linux

package main

import (
	"errors"
	"os/exec"
	"strings"
)

func clipboardSequence() uint32 {
	// No cheap X11 sequence counter; poll content instead and de-duplicate on
	// text in the caller by comparing with the last value sent.
	if have("wl-paste") && !displaySet() {
		out, err := exec.Command("wl-paste", "--no-newline").Output()
		if err != nil {
			return 0
		}
		return hash32(string(out))
	}
	if have("xclip") {
		out, err := exec.Command("xclip", "-selection", "clipboard", "-o").Output()
		if err != nil {
			return 0
		}
		return hash32(string(out))
	}
	return 0
}

func hash32(s string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

func getClipboardText() (string, error) {
	if have("wl-paste") && !displaySet() {
		out, err := exec.Command("wl-paste", "--no-newline").Output()
		return string(out), err
	}
	if have("xclip") {
		out, err := exec.Command("xclip", "-selection", "clipboard", "-o").Output()
		return string(out), err
	}
	return "", errors.New("no clipboard tool (install xclip)")
}

func setClipboardText(text string) error {
	if have("wl-copy") && !displaySet() {
		cmd := exec.Command("wl-copy")
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	if have("xclip") {
		cmd := exec.Command("xclip", "-selection", "clipboard", "-i")
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	return errors.New("no clipboard tool (install xclip)")
}

func clipboardSupported() bool {
	return have("xclip") || have("wl-copy")
}
