// Support agent: runs on the user's Windows machine and serves a local page
// that shows the one-time code. Closing the page does not end the session; the
// agent keeps running until the process is ended or a session completes.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kbinani/screenshot"
	xdraw "golang.org/x/image/draw"
)

// Display is one monitor the agent can stream.
type Display struct {
	Index  int `json:"index"`
	Left   int `json:"left"`
	Top    int `json:"top"`
	Width  int `json:"width"`
	Height int `json:"height"`
	X      int `json:"x"` // position in the virtual desktop, for the viewer
	Y      int `json:"y"`
}

// errSessionEnded tells main to stop the process after a technician session.
var errSessionEnded = errors.New("session ended by technician")

// defaultServer is empty in the public source; release builds set it with
// -ldflags "-X main.defaultServer=wss://support.example.com/ws/agent".
var defaultServer = ""

type state struct {
	mu       sync.Mutex
	code     string
	status   string
	viewer   bool
	lastErr  string
	displays []Display
	token    string
	code0    string // code this process was started with (needed for resume)
}

var st = &state{status: "waiting for a technician"}

func (s *state) snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"code": s.code, "status": s.status, "viewer": s.viewer,
		"error": s.lastErr, "host": hostname(), "displays": s.displays,
		"elevated": isElevated(),
	}
}

func (s *state) set(f func(*state)) {
	s.mu.Lock()
	f(s)
	s.mu.Unlock()
}

func code() string {
	b := make([]byte, 4)
	rand.Read(b)
	v := int(b[0])<<24 | int(b[1])<<16 | int(b[2])<<8 | int(b[3])
	if v < 0 {
		v = -v
	}
	return fmt.Sprintf("%06d", v%1000000)
}

func itoa(n int) string { return strconv.Itoa(n) }

func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "windows"
	}
	return h
}

func main() {
	server := flag.String("server", envOr("SUPPORT_SERVER", defaultServer), "server websocket URL, e.g. wss://support.example.com/ws/agent")
	resume := flag.String("resume", "", "internal: code:token to resume an existing session elevated")
	flag.Parse()

	if *server == "" {
		os.Exit(2)
	}

	go servePage()
	if *resume == "" {
		openPage()
	} else {
		parts := strings.SplitN(*resume, ":", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			os.Exit(2)
		}
		st.set(func(s *state) { s.code0 = parts[0]; s.token = parts[1] })
		st.set(func(s *state) { s.code = parts[0]; s.status = "restarting with administrator rights" })
		if err := run(*server, parts[0]); err != nil {
			st.set(func(s *state) { s.lastErr = err.Error() })
			time.Sleep(3 * time.Second)
		}
		return
	}

	for {
		c := code()
		st.set(func(s *state) {
			s.code = c
			s.status = "waiting for a technician"
			s.viewer = false
			s.lastErr = ""
		})
		err := run(*server, c)
		if errors.Is(err, errSessionEnded) {
			st.set(func(s *state) { s.status = "session finished — the agent is closing" })
			time.Sleep(2 * time.Second)
			return
		}
		if err != nil {
			st.set(func(s *state) { s.lastErr = err.Error() })
		}
		// A code is single use; wait briefly and offer a fresh one.
		st.set(func(s *state) { s.status = "session ended — a new code is ready"; s.viewer = false })
		time.Sleep(2 * time.Second)
	}
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// servePage listens on the first free loopback port and returns nothing; the
// page is for display only and can be closed without affecting the session.
func servePage() {
	for port := 8585; port < 8600; port++ {
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			continue
		}
		go http.Serve(ln, pageHandler())
		return
	}
}

// openPage launches the default browser once the page server is listening.
func openPage() {
	go func() {
		time.Sleep(300 * time.Millisecond)
		for port := 8585; port < 8600; port++ {
			url := fmt.Sprintf("http://127.0.0.1:%d/", port)
			// ShellExecute via rundll32 needs no console and returns immediately.
			if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start(); err == nil {
				return
			}
		}
	}()
}

func pageHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(st.snapshot())
	})
	mux.HandleFunc("/elevate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		st.mu.Lock()
		code, token := st.code0, st.token
		st.mu.Unlock()
		if code == "" || token == "" {
			http.Error(w, "no session", http.StatusBadRequest)
			return
		}
		if err := elevateSelf(code + ":" + token); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Write([]byte("elevating"))
		// The elevated process reconnects with the same code and token; this
		// lower-privilege instance steps aside once the server swaps sockets.
		go func() { time.Sleep(3 * time.Second); os.Exit(0) }()
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(pageHTML))
	})
	return mux
}

func run(url, once string) error {
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		st.set(func(s *state) { s.status = "cannot reach the support server"; s.lastErr = err.Error() })
		return err
	}
	defer conn.Close()
	st.set(func(s *state) { s.code0 = once })
	helloMap := map[string]any{
		"code": once, "host": hostname(), "os": runtime.GOOS,
		"control": controlSupported(), "clipboard": clipboardSupported(),
		"elevated": isElevated(),
	}
	st.mu.Lock()
	if st.token != "" {
		helloMap["resume"] = st.token
	}
	st.mu.Unlock()
	hello, _ := json.Marshal(helloMap)
	if err := newWriter(conn).text(hello); err != nil {
		return err
	}
	st.set(func(s *state) { s.status = "connected — waiting for the technician to enter the code" })
	return session(conn)
}

func session(conn *websocket.Conn) error {
	w := newWriter(conn)
	var viewing atomic.Bool
	displays := listDisplays()
	st.set(func(s *state) { s.displays = displays })
	current := 0
	var currentBounds atomic.Value
	if len(displays) > 0 {
		currentBounds.Store(displays[0])
		setInputDisplay(displays[0])
	}
	// Mouse moves are coalesced: only the newest position is applied, so a
	// backlog of stale events cannot make the pointer lag behind the screen.
	mouseCh := make(chan [4]float64, 1)
	var hadViewer atomic.Bool
	var viewerOffAt atomic.Int64
	var sink = &fileSink{}
	var clipMu sync.Mutex
	lastSeq := clipboardSequence()
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }
	// Never leave a half-written file or an open handle behind.
	defer sink.abort()

	// Tell the technician which monitors exist; the first is streamed by default.
	if msg, err := json.Marshal(map[string]any{"t": "displays", "current": current, "list": displays}); err == nil {
		w.text(msg)
	}

	// Clipboard sync, only while a viewer is attached.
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
				if err := w.text(msg); err != nil {
					return
				}
			}
		}
	}()

	go func() {
		defer stop()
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
				on := msg["state"] == "on"
				viewing.Store(on)
				if on {
					hadViewer.Store(true)
					viewerOffAt.Store(0)
				} else {
					viewerOffAt.Store(time.Now().Unix())
				}
				st.set(func(s *state) {
					s.viewer = on
					if on {
						s.status = "live — the technician is viewing your screen"
					} else {
						s.status = "the technician disconnected"
					}
				})
			case "display":
				idxF, _ := msg["index"].(float64)
				idx := int(idxF)
				if idx >= 0 && idx < len(displays) {
					current = idx
					currentBounds.Store(displays[idx])
					setInputDisplay(displays[idx])
					st.set(func(s *state) { s.status = "streaming display " + itoa(idx+1) })
				}
			case "m":
				x, _ := msg["x"].(float64)
				y, _ := msg["y"].(float64)
				btn, _ := msg["btn"].(float64)
				down, _ := msg["down"].(float64)
				if msg["down"] == nil {
					ev := [4]float64{x, y, -1, 0}
					select {
					case mouseCh <- ev:
					default:
						select {
						case <-mouseCh:
						default:
						}
						select {
						case mouseCh <- ev:
						default:
						}
					}
					break
				}
				injectMouse(x, y, int(btn), down == 1, true)
			case "w":
				dy, _ := msg["dy"].(float64)
				injectWheel(int(dy))
			case "token":
				if tok, ok := msg["token"].(string); ok {
					st.set(func(s *state) { s.token = tok })
				}
			case "clip":
				if text, ok := msg["text"].(string); ok && len(text) <= 64*1024 {
					if setClipboardText(text) == nil {
						clipMu.Lock()
						lastSeq = clipboardSequence()
						clipMu.Unlock()
					}
				}
			case "file":
				name, _ := msg["name"].(string)
				data, _ := msg["data"].(string)
				done, _ := msg["done"].(bool)
				start, _ := msg["start"].(bool)
				if !viewing.Load() {
					ack, _ := json.Marshal(map[string]any{"t": "file", "ok": false, "error": "no active session"})
					w.text(ack)
					break
				}
				// Only the first chunk of a transfer may open the sink; a chunk
				// arriving after an abort is reported, never silently restarted
				// as a second (truncated) file.
				if sink.f == nil && !start {
					ack, _ := json.Marshal(map[string]any{"t": "file", "ok": false, "error": "no transfer in progress"})
					w.text(ack)
					break
				}
				if sink.f == nil {
					if err := sink.start(name); err != nil {
						ack, _ := json.Marshal(map[string]any{"t": "file", "ok": false, "error": err.Error()})
						w.text(ack)
						break
					}
					st.set(func(s *state) { s.status = "receiving file: " + name })
				}
				path, n, err := sink.write(data, done)
				if err != nil {
					ack, _ := json.Marshal(map[string]any{"t": "file", "ok": false, "error": err.Error()})
					w.text(ack)
					sink.abort()
					break
				}
				if done {
					ack, _ := json.Marshal(map[string]any{"t": "file", "ok": true, "path": path, "bytes": n})
					w.text(ack)
					st.set(func(s *state) { s.status = "file saved to Downloads — session live" })
				}
			case "k":
				key, _ := msg["key"].(string)
				codeF, _ := msg["code"].(float64)
				down, _ := msg["down"].(float64)
				injectKey(key, int(codeF), down == 1)
			}
		}
	}()

	// Apply the newest coalesced mouse position at up to 120 Hz.
	go func() {
		t := time.NewTicker(8 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				select {
				case ev := <-mouseCh:
					if ev[2] < 0 {
						injectMouse(ev[0], ev[1], 0, false, false)
					}
				default:
				}
			}
		}
	}()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return nil
		case <-ticker.C:
			// Stop the agent once the technician's session has ended. A short
			// grace period covers a page refresh or a brief network blip.
			if hadViewer.Load() && !viewing.Load() {
				off := viewerOffAt.Load()
				if off > 0 && time.Now().Unix()-off > 20 {
					w.text([]byte(`{"t":"bye"}`))
					return errSessionEnded
				}
				continue
			}
			if !viewing.Load() {
				continue
			}
			d := currentBounds.Load().(Display)
			bounds := image.Rect(d.Left, d.Top, d.Left+d.Width, d.Top+d.Height)
			img, err := screenshot.CaptureRect(bounds)
			if err != nil {
				continue
			}
			data, err := encode(img)
			if err != nil {
				continue
			}
			if err := w.binary(data); err != nil {
				return err
			}
		}
	}
}

// encode downscales large desktops to at most 1600 px wide and uses a lower
// JPEG quality: full-resolution frames saturate the link and make input feel
// laggy, and a 1600 px view is still legible for support work.
func encode(img *image.RGBA) ([]byte, error) {
	const maxWidth = 1600
	out := image.Image(img)
	if b := img.Bounds(); b.Dx() > maxWidth {
		ratio := float64(maxWidth) / float64(b.Dx())
		dst := image.NewRGBA(image.Rect(0, 0, maxWidth, int(float64(b.Dy())*ratio)))
		xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
		out = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 48}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const pageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Remote support</title>
<style>
 body{font:15px/1.5 system-ui,sans-serif;background:#0d1117;color:#e6edf3;margin:0;
      display:grid;place-items:center;min-height:100vh}
 main{width:min(460px,92vw);background:#161b22;border:1px solid #2a2f3a;
      border-radius:12px;padding:28px;text-align:center}
 h1{font-size:19px;margin:0 0 4px}
 p{color:#9aa4b2;font-size:13px;margin:0 0 18px}
 .code{font:700 46px/1 ui-monospace,monospace;letter-spacing:.22em;
       background:#0d1117;border:1px solid #2a2f3a;border-radius:10px;
       padding:18px 10px;margin:12px 0 18px}
 .status{font-size:13px;color:#3fb950}
 .err{color:#f85149;font-size:12px}
 .warn{color:#9aa4b2;font-size:12px;margin-top:16px}
</style></head><body><main>
<h1>Remote support</h1>
<p>Read this code to your technician. It works once and expires in 10 minutes.</p>
<div class="code" id="code">------</div>
<div class="status" id="status">starting…</div>
<div class="err" id="err"></div>
<div id="elevbox" style="margin-top:14px;display:none">
  <button id="elevate" style="background:#1f6feb;border:0;border-radius:6px;color:#fff;
    padding:9px 14px;font:inherit;font-size:13px;cursor:pointer">
    Allow administrator access for this session</button>
  <div class="warn" style="margin-top:6px">Windows will ask for permission (UAC). Only needed
    if the technician must open administrator tools.</div>
</div>
<div class="warn">Keep this window open. Closing it does not end the session —
the agent keeps running in the background.</div>
</main>
<script>
async function tick(){
  try{
    const r=await fetch('/status',{cache:'no-store'});
    const s=await r.json();
    document.getElementById('code').textContent=s.code||'------';
    document.getElementById('status').textContent=s.status||'';
    document.getElementById('err').textContent=s.error||'';
  }catch(e){}
}
async function refreshElev(){
  try{
    const s=await (await fetch('/status',{cache:'no-store'})).json();
    const box=document.getElementById('elevbox');
    if (box) box.style.display = s.elevated ? 'none' : 'block';
  }catch(e){}
}
document.getElementById('elevate')?.addEventListener('click', async ()=>{
  try{
    const r=await fetch('/elevate',{method:'POST'});
    if(!r.ok) throw new Error(await r.text());
    document.getElementById('status').textContent='Waiting for Windows permission…';
  }catch(e){ document.getElementById('err').textContent=String(e); }
});
tick(); refreshElev(); setInterval(tick, 1500);
</script></body></html>`
