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
	if name == "" || name == "." || name == ".." {
		name = "received-file"
	}
	if len(name) > 180 {
		name = name[:180]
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
