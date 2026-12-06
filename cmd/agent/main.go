// Support agent: runs on the user's Windows machine, shows a one-time code,
// and streams the desktop to the technician once the code is claimed.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"sync"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kbinani/screenshot"
)

func code() string {
	b := make([]byte, 4)
	rand.Read(b)
	v := int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
	if v < 0 {
		v = -v
	}
	return fmt.Sprintf("%06d", v%1000000)
}

func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "windows"
	}
	return h
}

// defaultServer is empty in the public source; release builds set it with
// -ldflags "-X main.defaultServer=wss://support.example.com/ws/agent".
var defaultServer = ""

func main() {
	server := flag.String("server", envOr("SUPPORT_SERVER", defaultServer), "server websocket URL, e.g. wss://support.example.com/ws/agent")
	flag.Parse()

	if *server == "" {
		fmt.Fprintln(os.Stderr, "set SUPPORT_SERVER or pass -server wss://support.example.com/ws/agent")
		os.Exit(2)
	}
	once := code()
	fmt.Println("==============================================")
	fmt.Println("  Remote support")
	fmt.Println("")
	fmt.Printf("  Your one-time code:  %s\n", once)
	fmt.Println("")
	fmt.Println("  Give this code to the technician. It expires")
	fmt.Println("  in 10 minutes and works once.")
	fmt.Println("==============================================")

	if err := run(*server, once); err != nil {
		log.Fatal(err)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func run(url, once string) error {
	for {
		conn, _, err := websocket.DefaultDialer.Dial(url, nil)
		if err != nil {
			log.Printf("connect: %v (retrying in 5s)", err)
			time.Sleep(5 * time.Second)
			continue
		}
		log.Printf("connected to %s", url)
		hello, _ := json.Marshal(map[string]string{"code": once, "host": hostname(), "os": "windows"})
		if err := conn.WriteMessage(websocket.TextMessage, hello); err != nil {
			conn.Close()
			continue
		}
		err = session(conn)
		conn.Close()
		if err != nil {
			log.Printf("session ended: %v", err)
		}
		// A used code cannot register again; a fresh run gets a new one.
		log.Println("session closed; exit and re-run for a new code")
		return nil
	}
}

func session(conn *websocket.Conn) error {
	var viewing atomic.Bool
	var clipMu sync.Mutex
	var lastSeq uint32 = clipboardSequence()
	done := make(chan struct{})

	// Clipboard sync: push local changes to the technician, and apply text the
	// technician sends. Runs only while a viewer is attached.
	go func() {
		ticker := time.NewTicker(700 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if !viewing.Load() {
					continue
				}
				clipMu.Lock()
				seq := clipboardSequence()
				if seq == lastSeq {
					clipMu.Unlock()
					continue
				}
				lastSeq = seq
				clipMu.Unlock()
				text, err := getClipboardText()
				if err != nil || text == "" || len(text) > 64*1024 {
					continue
				}
				msg, _ := json.Marshal(map[string]string{"t": "clip", "text": text})
				if err := conn.WriteMessage(websocket.TextMessage, msg); err != nil {
					return
				}
			}
		}
	}()

	// Input frames from the technician.
	go func() {
		defer close(done)
		for {
			mt, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if mt != websocket.TextMessage {
				continue
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			switch msg["t"] {
			case "viewer":
				viewing.Store(msg["state"] == "on")
			case "m":
				x, _ := msg["x"].(float64)
				y, _ := msg["y"].(float64)
				btn, _ := msg["btn"].(float64)
				down, _ := msg["down"].(float64)
				injectMouse(x, y, int(btn), down == 1, msg["down"] != nil)
			case "w":
				dy, _ := msg["dy"].(float64)
				injectWheel(int(dy))
			case "clip":
				if text, ok := msg["text"].(string); ok && len(text) <= 64*1024 {
					if setClipboardText(text) == nil {
						clipMu.Lock()
						lastSeq = clipboardSequence() // do not echo it back
						clipMu.Unlock()
					}
				}
			case "k":
				key, _ := msg["key"].(string)
				codeF, _ := msg["code"].(float64)
				down, _ := msg["down"].(float64)
				injectKey(key, int(codeF), down == 1)
			}
		}
	}()

	// Screen stream.
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	bounds := screenshot.GetDisplayBounds(0)
	for {
		select {
		case <-done:
			return nil
		case <-ticker.C:
			if !viewing.Load() {
				continue
			}
			img, err := screenshot.CaptureRect(bounds)
			if err != nil {
				continue
			}
			data, err := encode(img)
			if err != nil {
				continue
			}
			if err := conn.WriteMessage(websocket.BinaryMessage, data); err != nil {
				return err
			}
		}
	}
}

func encode(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 55}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

var _ = strings.TrimSpace
