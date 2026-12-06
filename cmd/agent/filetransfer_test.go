package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		`..\..\Windows\System32\evil.exe`: "evil.exe",
		"../../etc/passwd":                "passwd",
		"report.pdf":                      "report.pdf",
		`bad:name?*.txt`:                  "bad_name__.txt",
		"":                                "received-file",
		"..":                              "received-file",
		"   .hidden ":                     ".hidden",
	}
	for in, want := range cases {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFileSinkStreamsChunksAndAvoidsOverwrite(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir) // downloadsDir falls back to HOME when Downloads is absent

	s := &fileSink{}
	if err := s.start("hello.txt"); err != nil {
		t.Fatal(err)
	}
	part1 := base64.StdEncoding.EncodeToString([]byte("hello "))
	part2 := base64.StdEncoding.EncodeToString([]byte("world"))
	if _, _, err := s.write(part1, false); err != nil {
		t.Fatal(err)
	}
	path, n, err := s.write(part2, true)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len("hello world")) {
		t.Fatalf("wrote %d bytes", n)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello world" {
		t.Fatalf("content = %q", got)
	}

	// A second transfer of the same name must not clobber the first.
	s2 := &fileSink{}
	if err := s2.start("hello.txt"); err != nil {
		t.Fatal(err)
	}
	path2, _, err := s2.write(base64.StdEncoding.EncodeToString([]byte("second")), true)
	if err != nil {
		t.Fatal(err)
	}
	if path2 == path {
		t.Fatal("second transfer overwrote the first")
	}
	if !strings.Contains(filepath.Base(path2), "(1)") {
		t.Fatalf("expected (1) suffix, got %s", filepath.Base(path2))
	}
	if b, _ := os.ReadFile(path); string(b) != "hello world" {
		t.Fatal("first file was modified")
	}
}

func TestSafeNameReservedDevices(t *testing.T) {
	cases := map[string]string{
		"nul.txt":    "_nul.txt",
		"CON":        "_CON",
		"com1.log":   "_com1.log",
		"LPT9":       "_LPT9",
		"evil.exe.":  "evil.exe",
		"normal.txt": "normal.txt",
	}
	for in, want := range cases {
		if got := safeName(in); got != want {
			t.Errorf("safeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFileSinkEnforcesSizeLimit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	old := maxTransfer
	maxTransfer = 8
	defer func() { maxTransfer = old }()

	s := &fileSink{}
	if err := s.start("big.bin"); err != nil {
		t.Fatal(err)
	}
	chunk := base64.StdEncoding.EncodeToString([]byte("0123456789"))
	if _, _, err := s.write(chunk, true); err == nil {
		t.Fatal("expected the size limit to reject the chunk")
	}
	s.abort()
}

func TestFileSinkRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	s := &fileSink{}
	if err := s.start(`..\..\outside.txt`); err != nil {
		t.Fatal(err)
	}
	p, _, err := s.write(base64.StdEncoding.EncodeToString([]byte("x")), true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(p, dir) {
		t.Fatalf("wrote outside the download root: %s", p)
	}
}
