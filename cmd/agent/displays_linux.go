//go:build linux

package main

import (
	"os/exec"
	"strconv"
	"strings"

	"github.com/kbinani/screenshot"
)

func listDisplays() []Display {
	if n := screenshot.NumActiveDisplays(); n > 1 {
		out := make([]Display, 0, n)
		for i := 0; i < n; i++ {
			b := screenshot.GetDisplayBounds(i)
			out = append(out, Display{Index: i, Left: b.Min.X, Top: b.Min.Y,
				Width: b.Dx(), Height: b.Dy(), X: b.Min.X, Y: b.Min.Y})
		}
		return out
	}
	w, h := 1920, 1080
	if out, err := exec.Command("xdotool", "getdisplaygeometry").Output(); err == nil {
		f := strings.Fields(string(out))
		if len(f) == 2 {
			if v, err := strconv.Atoi(f[0]); err == nil {
				w = v
			}
			if v, err := strconv.Atoi(f[1]); err == nil {
				h = v
			}
		}
	}
	return []Display{{Index: 0, Width: w, Height: h}}
}

func setInputDisplay(d Display) {}
