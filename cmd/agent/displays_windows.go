//go:build windows

package main

import (
	"sync/atomic"

	"github.com/kbinani/screenshot"
)

// Windows virtual-desktop metrics: absolute mouse coordinates with the
// MOUSEEVENTF_VIRTUALDESK flag are relative to these bounds, not to the
// primary monitor, so a second screen at a negative offset maps correctly.
var (
	activeDisplay atomic.Value // Display
	_             = atomic.Int32{}
)

func listDisplays() []Display {
	n := screenshot.NumActiveDisplays()
	out := make([]Display, 0, n)
	for i := 0; i < n; i++ {
		b := screenshot.GetDisplayBounds(i)
		out = append(out, Display{
			Index: i, Left: b.Min.X, Top: b.Min.Y,
			Width: b.Dx(), Height: b.Dy(), X: b.Min.X, Y: b.Min.Y,
		})
	}
	if len(out) == 0 {
		out = append(out, Display{Index: 0, Width: 1, Height: 1})
	}
	return out
}

func setInputDisplay(d Display) { activeDisplay.Store(d) }
