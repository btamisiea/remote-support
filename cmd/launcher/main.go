// RemoteSupport launcher: a tiny Windows executable that fetches the support
// agent, verifies its SHA-256, and starts it. It exists so the button can be a
// single .exe: the user runs it and the agent appears, with no .cmd to find in
// a downloads folder.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// defaultServer is empty in the public source; release builds set it with
// -ldflags "-X main.defaultServer=https://support.example.com".
var defaultServer = "https://support.bebt-tech.com"

func main() {
	base := strings.TrimRight(defaultServer, "/")
	if v := os.Getenv("SUPPORT_SERVER_URL"); v != "" {
		base = strings.TrimRight(v, "/")
	}
	if err := run(base); err != nil {
		messageBox("Remote Support", "Could not start the support agent:\n\n"+err.Error())
		os.Exit(1)
	}
}

func run(base string) error {
	client := &http.Client{Timeout: 60 * time.Second}

	sumResp, err := client.Get(base + "/download/agent.exe.sha256")
	if err != nil {
		return err
	}
	defer sumResp.Body.Close()
	if sumResp.StatusCode != 200 {
		return fmt.Errorf("checksum download: HTTP %d", sumResp.StatusCode)
	}
	sumBody, err := io.ReadAll(io.LimitReader(sumResp.Body, 4096))
	if err != nil {
		return err
	}
	expected := strings.ToLower(strings.Fields(string(sumBody))[0])

	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "RemoteSupport")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	agent := filepath.Join(dir, "RemoteSupport-Agent.exe")

	// Reuse a verified copy; otherwise download.
	if !matches(agent, expected) {
		resp, err := client.Get(base + "/download/agent.exe")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("agent download: HTTP %d", resp.StatusCode)
		}
		tmp := agent + ".part"
		f, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, resp.Body); err != nil {
			f.Close()
			os.Remove(tmp)
			return err
		}
		f.Close()
		if !matches(tmp, expected) {
			os.Remove(tmp)
			return fmt.Errorf("checksum mismatch")
		}
		if err := os.Rename(tmp, agent); err != nil {
			return err
		}
	}

	return exec.Command(agent).Start()
}

func matches(path, expected string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == expected
}

// messageBox shows a blocking dialog without a console window.
func messageBox(title, text string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("MessageBoxW")
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(title)
	proc.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x10)
}
