package main

// virtualCoords converts a normalized pointer position on one display into
// Windows absolute mouse coordinates over the whole virtual desktop.
//
// Windows maps 0..65535 across the virtual screen, and a monitor placed left
// of or above the primary lives at negative coordinates, so the display origin
// must be added before normalizing. Kept platform-neutral so it can be tested
// without a Windows desktop.
func virtualCoords(nx, ny float64, d Display, vx, vy, vw, vh int32) (dx, dy int32) {
	if vw < 2 {
		vw = 2
	}
	if vh < 2 {
		vh = 2
	}
	ax := float64(d.Left) + nx*float64(d.Width)
	ay := float64(d.Top) + ny*float64(d.Height)
	dx = int32((ax - float64(vx)) / float64(vw-1) * 65535)
	dy = int32((ay - float64(vy)) / float64(vh-1) * 65535)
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
	return dx, dy
}
