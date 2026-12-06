//go:build darwin

package main

import "github.com/kbinani/screenshot"

func listDisplays() []Display {
	n := screenshot.NumActiveDisplays()
	if n < 1 {
		n = 1
	}
	out := make([]Display, 0, n)
	for i := 0; i < n; i++ {
		b := screenshot.GetDisplayBounds(i)
		out = append(out, Display{Index: i, Left: b.Min.X, Top: b.Min.Y,
			Width: b.Dx(), Height: b.Dy(), X: b.Min.X, Y: b.Min.Y})
	}
	return out
}

func setInputDisplay(d Display) {}
