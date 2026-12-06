// Remote support server: agents connect out with a one-time code, an
// LDAP-authenticated technician claims the code and gets a live view of the
// user's desktop over a WebSocket. TLS is terminated by nginx in front.
package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/go-ldap/ldap/v3"
	"github.com/gorilla/websocket"
)

//go:embed web
var webFS embed.FS

type config struct {
	bind       string
	ldapURLs   []string
	baseDN     string
	netbios    string
	secret     []byte
	auditPath  string
	codeTTL    time.Duration
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func loadConfig() config {
	var urls []string
	for _, u := range strings.Split(env("LDAP_URLS", ""), ",") {
		if u = strings.TrimSpace(u); u != "" {
			urls = append(urls, u)
		}
	}
	secret := []byte(env("COOKIE_SECRET", ""))
	if len(secret) < 16 {
		log.Fatal("COOKIE_SECRET must be set (>=16 bytes)")
	}
	if len(urls) == 0 {
		log.Fatal("LDAP_URLS is required")
	}
	return config{
		bind:      env("BIND", "127.0.0.1:8090"),
		ldapURLs:  urls,
		baseDN:    env("LDAP_BASE_DN", ""),
		netbios:   env("AUTH_NETBIOS", ""),
		secret:    secret,
		auditPath: env("AUDIT_LOG", "/var/lib/remote-support/audit.jsonl"),
		codeTTL:   10 * time.Minute,
	}
}

// ---------------------------------------------------------------- sessions

type session struct {
	code      string
	agent     *websocket.Conn
	agentMu   sync.Mutex
	viewer    *websocket.Conn
	viewerMu  sync.Mutex
	created   time.Time
	control   bool
	clipboard bool
	token     string
	replaced  bool
	claimed   bool
	claimedBy string
	closed    bool
}

type store struct {
	mu       sync.Mutex
	sessions map[string]*session
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func newStore() *store { return &store{sessions: map[string]*session{}} }

func (s *store) add(sess *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[sess.code] = sess
}

func (s *store) get(code string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[code]
}

func (s *store) claim(code, user string) (*session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[code]
	if !ok {
		return nil, fmt.Errorf("code not found")
	}
	if time.Since(sess.created) > codeTTLglobal {
		delete(s.sessions, code)
		return nil, fmt.Errorf("code expired")
	}
	if sess.claimed {
		return nil, fmt.Errorf("code already used")
	}
	sess.claimed = true
	sess.claimedBy = user
	return sess, nil
}

func (s *store) remove(code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, code)
}

var codeTTLglobal = 10 * time.Minute

func newCode() string {
	n := make([]byte, 4)
	if _, err := rand.Read(n); err != nil {
		log.Fatal(err)
	}
	v := int(n[0])<<24 | int(n[1])<<16 | int(n[2])<<8 | int(n[3])
	return fmt.Sprintf("%06d", v%1000000)
}

// ------------------------------------------------------------------- audit

func audit(path, user, event, detail string) {
	rec, _ := json.Marshal(map[string]any{
		"ts": time.Now().Unix(), "user": user, "event": event, "detail": detail,
	})
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		log.Printf("audit: %v", err)
		return
	}
	defer f.Close()
	f.Write(append(rec, '\n'))
}

// ------------------------------------------------------------------ cookies

func (c config) sign(val string) string {
	m := hmac.New(sha256.New, c.secret)
	m.Write([]byte(val))
	return base64.RawURLEncoding.EncodeToString([]byte(val)) + "." + hex.EncodeToString(m.Sum(nil))
}

func (c config) verify(cookie string) (string, bool) {
	i := strings.LastIndex(cookie, ".")
	if i < 0 {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie[:i])
	if err != nil {
		return "", false
	}
	m := hmac.New(sha256.New, c.secret)
	m.Write(raw)
	if !hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(cookie[i+1:])) {
		return "", false
	}
	return string(raw), true
}

func (c config) user(r *http.Request) (string, bool) {
	ck, err := r.Cookie("rs_session")
	if err != nil {
		return "", false
	}
	return c.verify(ck.Value)
}

// --------------------------------------------------------------------- LDAP

func (c config) authenticate(user, pass string) error {
	if pass == "" {
		return fmt.Errorf("empty password")
	}
	bindUser := user
	if !strings.Contains(bindUser, `\`) && !strings.Contains(bindUser, "@") && c.netbios != "" {
		bindUser = c.netbios + `\` + user
	}
	var lastErr error
	for _, url := range c.ldapURLs {
		conn, err := ldap.DialURL(url, ldap.DialWithTLSConfig(tlsConfig()))
		if err != nil {
			lastErr = err
			continue
		}
		err = conn.Bind(bindUser, pass)
		conn.Close()
		if err == nil {
			return nil
		}
		lastErr = err
	}
	return lastErr
}

// -------------------------------------------------------------------- TLS

func tlsConfig() *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if ca := env("LDAP_CA_FILE", ""); ca != "" {
		if pem, err := os.ReadFile(ca); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(pem) {
				cfg.RootCAs = pool
			}
		}
	}
	if env("LDAP_INSECURE", "") == "1" {
		cfg.InsecureSkipVerify = true
	}
	if strings.HasSuffix(env("LDAP_URLS", ""), ":389") {
		cfg.MinVersion = tls.VersionTLS12
	}
	return cfg
}

// --------------------------------------------------------------------- HTTP

func main() {
	cfg := loadConfig()
	st := newStore()

	mux := http.NewServeMux()
	mux.HandleFunc("/install", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		serveFile(w, "web/install.html")
	})
	mux.HandleFunc("/powershell", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		serveFile(w, "web/powershell.html")
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if _, ok := cfg.user(r); ok {
			serveFile(w, "web/portal.html")
			return
		}
		serveFile(w, "web/login.html")
	})
	mux.HandleFunc("/login", cfg.handleLogin)
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "rs_session", Value: "", Path: "/", MaxAge: -1})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.HandleFunc("/api/session/claim", cfg.handleClaim(st))
	// Platform-specific agent builds. Names are allowlisted so the path cannot
	// escape the directory.
	// request name -> {file on disk, name the browser should save}
	type build struct{ file, save string }
	downloads := map[string]build{
		"agent.exe":         {"agent-windows.exe", "RemoteSupport-Agent.exe"},
		"agent-macos-amd64": {"agent-macos-amd64", "RemoteSupport-Agent-macos-amd64"},
		"agent-macos-arm64": {"agent-macos-arm64", "RemoteSupport-Agent-macos-arm64"},
		"agent-linux-amd64": {"agent-linux-amd64", "RemoteSupport-Agent-linux-amd64"},
		"agent-linux-arm64": {"agent-linux-arm64", "RemoteSupport-Agent-linux-arm64"},
		"install.ps1":       {"windows-install.ps1", "RemoteSupport-Install.ps1"},
		"uninstall.ps1":     {"windows-uninstall.ps1", "RemoteSupport-Uninstall.ps1"},
		"launcher.exe":      {"Start-RemoteSupport.exe", "Start-RemoteSupport.exe"},
		"start.cmd":         {"start.cmd", "Start-RemoteSupport.cmd"},
		"install.cmd":       {"install.cmd", "Install-RemoteSupport-Launcher.cmd"},
	}
	mux.HandleFunc("/download/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/download/")
		sum := strings.HasSuffix(name, ".sha256")
		name = strings.TrimSuffix(name, ".sha256")
		b, ok := downloads[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		dir := env("AGENT_DIR", "/opt/remote-support")
		if sum {
			http.ServeFile(w, r, dir+"/"+b.file+".sha256")
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename=\""+b.save+"\"")
		if strings.HasSuffix(b.file, ".exe") {
			w.Header().Set("Content-Type", "application/vnd.microsoft.portable-executable")
		} else if strings.HasSuffix(b.file, ".ps1") || strings.HasSuffix(b.file, ".cmd") {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		http.ServeFile(w, r, dir+"/"+b.file)
	})
	mux.HandleFunc("/ws/agent", func(w http.ResponseWriter, r *http.Request) { handleAgent(st, w, r) })
	mux.HandleFunc("/ws/viewer", func(w http.ResponseWriter, r *http.Request) { cfg.handleViewer(st, w, r) })

	go func() {
		for range time.Tick(time.Minute) {
			st.mu.Lock()
			for code, sess := range st.sessions {
				if time.Since(sess.created) > codeTTLglobal {
					delete(st.sessions, code)
				}
			}
			st.mu.Unlock()
		}
	}()

	log.Printf("remote-support on %s (ldap=%v)", cfg.bind, cfg.ldapURLs)
	srv := &http.Server{Addr: cfg.bind, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func serveFile(w http.ResponseWriter, name string) {
	b, err := webFS.ReadFile(name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(b)
}

func (c config) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	user := strings.TrimSpace(r.FormValue("user"))
	pass := r.FormValue("password")
	if err := c.authenticate(user, pass); err != nil {
		audit(c.auditPath, user, "login-failed", err.Error())
		http.Redirect(w, r, "/?error=1", http.StatusSeeOther)
		return
	}
	audit(c.auditPath, user, "login", "")
	http.SetCookie(w, &http.Cookie{
		Name: "rs_session", Value: c.sign(user), Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
		MaxAge: 8 * 3600,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (c config) handleClaim(st *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := c.user(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var body struct{ Code string `json:"code"` }
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		code := strings.TrimSpace(body.Code)
		sess, err := st.claim(code, user)
		if err != nil {
			audit(c.auditPath, user, "claim-failed", code+": "+err.Error())
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		audit(c.auditPath, user, "claim", code)
		json.NewEncoder(w).Encode(map[string]string{"code": code, "session": sess.code})
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1 << 20,
	WriteBufferSize: 1 << 20,
	CheckOrigin:     func(r *http.Request) bool { return true }, // same-origin behind nginx
}

func handleAgent(st *store, w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	// A single frame is a chunk or a JPEG screenshot; 16 MB bounds memory.
	conn.SetReadLimit(16 << 20)
	// First frame: {"code": "123456", "host": "..."}
	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		conn.Close()
		return
	}
	var hello struct {
		Code      string `json:"code"`
		Host      string `json:"host"`
		Control   bool   `json:"control"`
		Clipboard bool   `json:"clipboard"`
		Resume    string `json:"resume"` // set when the agent restarts elevated
		Elevated  bool   `json:"elevated"`
	}
	if err := json.Unmarshal(msg, &hello); err != nil || len(hello.Code) != 6 {
		conn.Close()
		return
	}
	// Keepalive: WriteControl is safe alongside the relay's writes.
	stopPing := make(chan struct{})
	defer close(stopPing)
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopPing:
				return
			case <-t.C:
				conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			}
		}
	}()

	// A resumed connection (agent restarted with administrator rights) takes
	// over an existing session: the viewer stays connected and the old agent
	// socket is closed.
	if hello.Resume != "" {
		if sess := st.get(hello.Code); sess != nil && sess.token == hello.Resume && sess.claimed {
			sess.agentMu.Lock()
			old := sess.agent
			sess.agent = conn
			sess.replaced = true
			sess.agentMu.Unlock()
			if old != nil {
				old.WriteControl(websocket.CloseMessage, []byte("replaced"), time.Now().Add(2*time.Second))
				old.Close()
			}
			sess.viewerMu.Lock()
			if sess.viewer != nil {
				sess.viewer.WriteMessage(websocket.TextMessage, []byte(`{"t":"agent","state":"elevated"}`))
			}
			sess.viewerMu.Unlock()
			log.Printf("agent resumed elevated code=%s", hello.Code)
			relayAgent(st, sess, conn)
			return
		}
		conn.Close()
		return
	}

	sess := &session{code: hello.Code, agent: conn, created: time.Now(),
		control: hello.Control, clipboard: hello.Clipboard, token: randomToken()}
	st.add(sess)
	log.Printf("agent registered code=%s host=%s", hello.Code, hello.Host)
	conn.SetReadDeadline(time.Time{})
	// The token authorises an elevated restart of this agent into this session.
	conn.WriteMessage(websocket.TextMessage, []byte(`{"t":"token","token":"`+sess.token+`"}`))

	relayAgent(st, sess, conn)
}

func relayAgent(st *store, sess *session, conn *websocket.Conn) {
	defer conn.Close()
	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		sess.viewerMu.Lock()
		viewer := sess.viewer
		sess.viewerMu.Unlock()
		if viewer != nil {
			if err := viewer.WriteMessage(mt, data); err != nil {
				break
			}
		}
	}
	sess.agentMu.Lock()
	replaced := sess.replaced
	sess.agentMu.Unlock()
	if replaced {
		return // a newer agent socket owns this session now
	}
	sess.viewerMu.Lock()
	if sess.viewer != nil {
		sess.viewer.WriteMessage(websocket.CloseMessage, []byte("agent disconnected"))
	}
	sess.viewerMu.Unlock()
	st.remove(sess.code)
	log.Printf("agent gone code=%s", sess.code)
}

func (c config) handleViewer(st *store, w http.ResponseWriter, r *http.Request) {
	user, ok := c.user(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	sess := st.get(code)
	if sess == nil || !sess.claimed || sess.claimedBy != user {
		http.Error(w, "session not available", http.StatusBadRequest)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(16 << 20)
	sess.viewerMu.Lock()
	if sess.viewer != nil {
		sess.viewerMu.Unlock()
		conn.Close()
		return
	}
	sess.viewer = conn
	sess.viewerMu.Unlock()
	// Tell the agent to start/stop capturing; frames only flow during a session.
	sess.agentMu.Lock()
	if sess.agent != nil {
		sess.agent.WriteMessage(websocket.TextMessage, []byte(`{"t":"viewer","state":"on"}`))
	}
	sess.agentMu.Unlock()
	defer func() {
		sess.viewerMu.Lock()
		sess.viewer = nil
		sess.viewerMu.Unlock()
		sess.agentMu.Lock()
		if sess.agent != nil {
			sess.agent.WriteMessage(websocket.TextMessage, []byte(`{"t":"viewer","state":"off"}`))
		}
		sess.agentMu.Unlock()
		conn.Close()
		audit(c.auditPath, user, "viewer-disconnect", code)
	}()
	audit(c.auditPath, user, "viewer-connect", code)
	stopViewerPing := make(chan struct{})
	defer close(stopViewerPing)
	go func() {
		t := time.NewTicker(25 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stopViewerPing:
				return
			case <-t.C:
				conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
			}
		}
	}()
	caps, _ := json.Marshal(map[string]any{"t": "caps", "control": sess.control, "clipboard": sess.clipboard})
	conn.WriteMessage(websocket.TextMessage, caps)

	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		sess.agentMu.Lock()
		agent := sess.agent
		sess.agentMu.Unlock()
		if agent != nil {
			if err := agent.WriteMessage(mt, data); err != nil {
				break
			}
		}
	}
}
