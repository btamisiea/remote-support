package main

import "os"

func executablePath() string {
	p, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	return p
}
