package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// maxTransfer caps a single upload so a modified viewer cannot fill the disk.
var maxTransfer int64 = 100 << 20

// windowsReserved are device names that OpenFile routes to a device, not a file.
var windowsReserved = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// fileSink writes a technician-uploaded file to the user's Downloads folder.
// Blobs arrive as base64 chunks in text frames; the final chunk has done=true.
type fileSink struct {
	mu      sync.Mutex
	name    string
	f       *os.File
	path    string
	written int64
}

func downloadsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	dir := filepath.Join(home, "Downloads")
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return dir
	}
	return home
}

// safeName strips directories and characters Windows rejects so a technician
// cannot write outside the download folder.
func safeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return '_'
		}
		if r < 32 {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	// Windows strips trailing dots and spaces from names.
	name = strings.TrimRight(name, " .")
	if name == "" || name == "." || name == ".." {
		name = "received-file"
	}
	// A device name stays reserved with any extension (nul.txt hits the device).
	stem := name
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	if windowsReserved[strings.ToUpper(stem)] {
		name = "_" + name
	}
	// Truncate on a rune boundary so multi-byte names stay valid.
	if len(name) > 180 {
		runes := []rune(name)
		if len(runes) > 180 {
			runes = runes[:180]
		}
		name = string(runes)
	}
	return name
}

// uniquePath avoids clobbering an existing download: report.pdf → report (1).pdf
func uniquePath(dir, name string) string {
	p := filepath.Join(dir, name)
	if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
		return p
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < 1000; i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
	}
	return filepath.Join(dir, name)
}

func (s *fileSink) start(name string) error {
	dir := downloadsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	p := uniquePath(dir, safeName(name))
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	s.f = f
	s.path = p
	s.name = safeName(name)
	s.written = 0
	return nil
}

// write decodes one chunk. It returns the final path when done is true.
func (s *fileSink) write(data string, done bool) (path string, n int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		return "", 0, errors.New("no file transfer in progress")
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", s.written, err
	}
	if s.written+int64(len(raw)) > maxTransfer {
		return "", s.written, errors.New("file exceeds the 100 MB limit")
	}
	if _, err := s.f.Write(raw); err != nil {
		return "", s.written, err
	}
	s.written += int64(len(raw))
	if !done {
		return "", s.written, nil
	}
	if err := s.f.Close(); err != nil {
		return "", s.written, err
	}
	p := s.path
	n = s.written
	s.f = nil
	return p, n, nil
}

func (s *fileSink) abort() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f != nil {
		s.f.Close()
		os.Remove(s.path)
		s.f = nil
	}
}
