//go:build !windows

package main

func isElevated() bool             { return true }
func elevateSelf(arg string) error { return nil }
