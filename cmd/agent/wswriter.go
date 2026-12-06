package main

import (
	"sync"

	"github.com/gorilla/websocket"
)

// wsWriter serializes writes. gorilla/websocket allows only one concurrent
// writer; the screen loop, clipboard watcher and file acks all write.
type wsWriter struct {
	mu sync.Mutex
	c  *websocket.Conn
}

func newWriter(c *websocket.Conn) *wsWriter { return &wsWriter{c: c} }

func (w *wsWriter) text(b []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.c.WriteMessage(websocket.TextMessage, b)
}

func (w *wsWriter) binary(b []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.c.WriteMessage(websocket.BinaryMessage, b)
}
