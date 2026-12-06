# Remote support

Self-hosted remote desktop support: a Windows agent shows a one-time code, an
LDAP-authenticated technician enters it at https://support.example.com and
views/controls that desktop through a WebSocket relay.

## Components

- `cmd/server` — Go server: LDAP login (LDAPS), signed session cookie, code
  registry (6 digits, 10-minute TTL, single use), agent/viewer relay, audit log,
  static portal, agent download.
- `cmd/agent` — Windows agent (GUI subsystem, no console): starts a local page at
  `http://127.0.0.1:8585` showing the one-time code and session status, opens it
  in the default browser, and keeps running if the page is closed. Captures the
  screen (JPEG, 5 fps) only while a technician is connected and injects mouse and
  keyboard through SendInput. Ships a Windows manifest for 10/11 compatibility.
- `cmd/server/web` — login and session pages (canvas viewer, no external assets).

## Build

```bash
docker run --rm -u $(id -u):$(id -g) -v "$PWD":/src -w /src -e HOME=/tmp golang:1.26 \
  sh -c 'export PATH=$PATH:/usr/local/go/bin;
         GOOS=linux   GOARCH=amd64 go build -o bin/remote-support ./cmd/server;
         GOOS=windows GOARCH=amd64 go build -o bin/support-agent.exe ./cmd/agent'
```

The agent is built as a GUI-subsystem binary with an embedded manifest
(Win7–11, per-monitor DPI, asInvoker). It is unsigned until the SignPath
Foundation workflow is enabled, so SmartScreen and some antivirus heuristics may
warn on first run; a trusted signature is required for those to clear.

## Deploy (Linux + nginx)

- Binary: `/opt/remote-support/remote-support`, agent at `agent.exe` plus
  `agent.exe.sha256`.
- Config: `/etc/remote-support/env` (COOKIE_SECRET, LDAP_URLS, AUTH_NETBIOS,
  AUDIT_LOG, AGENT_FILE).
- Unit: `remote-support.service` (user `remote-support`, loopback :8090).
- nginx: `support.example.com` on 443 with the *.example.com wildcard;
  WebSocket upgrade to 127.0.0.1:8090.

## Flow

1. User opens https://support.example.com, downloads the agent, runs it.
2. Agent prints a 6-digit code and connects out over WSS.
3. Technician signs in with the domain account, enters the code.
4. Server pairs the sockets; the agent starts streaming only then; input flows
   back to the user's machine. Codes expire after 10 minutes and are single-use.
5. Every login, claim and viewer connect/disconnect is appended to the audit log.

## Windows launcher

`cmd/launcher` builds **Start-RemoteSupport.exe**, the primary download for
Windows 10/11. Running it fetches the agent, verifies its SHA-256, caches it in
`%LOCALAPPDATA%\RemoteSupport` and starts it — one executable, no `.cmd` to find
in a downloads folder and no PowerShell to paste. It is unsigned, so SmartScreen
shows "More info → Run anyway" once.

## One-click launcher (Windows)

`deploy/windows/install.ps1` registers a per-user `remotesupport://` protocol
handler (no administrator rights): it writes `start-agent.ps1` under
`%LOCALAPPDATA%\RemoteSupport` and one `HKCU\Software\Classes\remotesupport`
key. The support page's **Launch support agent** button then starts the agent
directly, with no download and no SmartScreen prompt; the launcher re-verifies
the agent's SHA-256 every run. `uninstall.ps1` removes both. Without the handler
the button falls back to the PowerShell instructions page.

## File transfer (technician → user)

The viewer's **Send file** button uploads a file (100 MB limit, 256 KB chunks,
base64 over the session socket) to the user's machine while a session is live.
The agent writes it into the user's `Downloads` folder, never overwriting an
existing file (it appends ` (1)`, ` (2)`…), strips directories and characters
Windows rejects, and acknowledges with the final path, which the viewer shows.
Transfers are refused when no technician is attached.

## Multiple monitors

The agent enumerates the machine's displays and announces them to the viewer,
which shows a **Display** selector when there is more than one. Switching
streams that monitor and maps pointer coordinates into it: on Windows the agent
converts viewer coordinates into absolute virtual-desktop coordinates with
`MOUSEEVENTF_VIRTUALDESK`, so monitors at negative offsets (left or above
the primary) are handled correctly. Linux/macOS keep a single-display input
model.

## Session lifetime

The agent starts when the user runs it and ends itself once a technician
session finishes: 20 seconds after the viewer disconnects (the grace period
covers a page refresh), the agent closes its socket and exits. If a session ends
before a technician ever attaches, the agent offers a fresh code instead.

## Clipboard

Text clipboard sync runs only while a session is attached. The agent polls the
Windows clipboard sequence number and sends changes to the viewer; the technician
can push text with **Send clipboard**, or simply paste (Ctrl+V) into the viewer
page. Text arriving from the user appears as **Copy user's text**. Ctrl+V is not
forwarded as a keystroke on the remote desktop, so the technician's text is not
overwritten by the user's own clipboard. Binary data and files are not synced.

## Not yet implemented

- Public exposure: support.example.com currently resolves internally only; a
  public A record plus ASA NAT/ACL is required for outside users.
- Code signing for the agent, clipboard/file transfer, multi-monitor selection.
