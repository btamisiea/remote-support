package main

import (
	"math"
	"testing"
)

func approx(v int32, want float64, tol float64) bool {
	return math.Abs(float64(v)-want) <= tol
}

func TestVirtualCoordsSingleMonitor(t *testing.T) {
	d := Display{Left: 0, Top: 0, Width: 1920, Height: 1080}
	vx, vy, vw, vh := int32(0), int32(0), int32(1920), int32(1080)
	for _, tc := range []struct{ nx, ny float64 }{{0, 0}, {0.5, 0.5}, {1, 1}} {
		dx, dy := virtualCoords(tc.nx, tc.ny, d, vx, vy, vw, vh)
		// The width-1 denominator trades a sub-pixel skew at the centre for an
		// exact last pixel; 40/65535 is well under one pixel on any monitor.
		if !approx(dx, tc.nx*65535, 40) || !approx(dy, tc.ny*65535, 40) {
			t.Fatalf("(%v,%v) -> %d,%d", tc.nx, tc.ny, dx, dy)
		}
	}
}

func TestVirtualCoordsSecondMonitorRight(t *testing.T) {
	// Two 1920x1080 screens side by side: virtual desktop 3840 wide.
	d := Display{Left: 1920, Top: 0, Width: 1920, Height: 1080}
	dx, dy := virtualCoords(0, 0, d, 0, 0, 3840, 1080)
	if !approx(dx, float64(1920)/float64(3839)*65535, 3) {
		t.Fatalf("left edge of right monitor: dx=%d", dx)
	}
	if dy != 0 {
		t.Fatalf("dy=%d", dy)
	}
	dx2, _ := virtualCoords(1, 0, d, 0, 0, 3840, 1080)
	if dx2 < dx {
		t.Fatalf("right edge must be greater: %d vs %d", dx2, dx)
	}
}

func TestVirtualCoordsMonitorLeftOfPrimary(t *testing.T) {
	// Primary starts at x=0; the second monitor sits at x=-1920. Virtual
	// desktop origin is -1920, so the primary's left edge is at 50%.
	d := Display{Left: -1920, Top: 0, Width: 1920, Height: 1080}
	dx, _ := virtualCoords(0, 0, d, -1920, 0, 3840, 1080)
	if dx != 0 {
		t.Fatalf("left monitor left edge should be 0, got %d", dx)
	}
	dx2, _ := virtualCoords(1, 0, d, -1920, 0, 3840, 1080)
	if !approx(dx2, float64(1920)/float64(3839)*65535, 3) {
		t.Fatalf("left monitor right edge: %d", dx2)
	}
}

func TestVirtualCoordsMonitorAbovePrimary(t *testing.T) {
	d := Display{Left: 0, Top: -1080, Width: 1920, Height: 1080}
	_, dy := virtualCoords(0.5, 0, d, 0, -1080, 1920, 2160)
	if dy != 0 {
		t.Fatalf("top monitor top edge should be 0, got %d", dy)
	}
	_, dy2 := virtualCoords(0.5, 1, d, 0, -1080, 1920, 2160)
	if !approx(dy2, float64(1080)/float64(2159)*65535, 3) {
		t.Fatalf("top monitor bottom edge: %d", dy2)
	}
}

func TestVirtualCoordsClampsOutOfRange(t *testing.T) {
	d := Display{Left: 0, Top: 0, Width: 1920, Height: 1080}
	dx, dy := virtualCoords(2, -1, d, 0, 0, 1920, 1080)
	if dx != 65535 || dy != 0 {
		t.Fatalf("clamp failed: %d,%d", dx, dy)
	}
}
