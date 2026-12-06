//go:build darwin

package main

import (
	"os/exec"
	"strings"
)

func clipboardSequence() uint32 {
	out, err := exec.Command("pbpaste").Output()
	if err != nil {
		return 0
	}
	return hash32(string(out))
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
	out, err := exec.Command("pbpaste").Output()
	return string(out), err
}

func setClipboardText(text string) error {
	cmd := exec.Command("pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func clipboardSupported() bool { return true }
