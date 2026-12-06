//go:build !windows

package main

// Stubs so the server build and local checks compile; the agent is built for
// Windows (GOOS=windows) where input_windows.go provides the real injection.
func injectMouse(nx, ny float64, button int, down bool, hasButton bool) {}
func injectWheel(dy int)                                                  {}
func injectKey(key string, code int, down bool)                           {}
