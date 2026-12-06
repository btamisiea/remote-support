# Security policy

## Reporting a vulnerability

Open a private security advisory on this repository (Security → Advisories →
Report a vulnerability) rather than a public issue. Include the affected
version, reproduction steps and impact. You can expect an acknowledgement
within 5 business days.

## Scope

In scope: the Go server (`cmd/server`), the agent (`cmd/agent`), and the web
viewer (`cmd/server/web`). Out of scope: the Proxmox/RDP/SSH infrastructure
this project is deployed against, and third-party dependencies (report those
upstream).

## Design properties worth knowing

- Agents connect outbound; no inbound port is opened on the user's machine.
- A session requires a six-digit code that expires after 10 minutes and is
  single use, plus an authenticated technician account.
- Screen capture, input injection, clipboard sync and file transfer only run
  while a technician is attached.
- Uploaded files are written to the user's Downloads folder with sanitized
  names; transfers are capped at 100 MB.
- Every login, code claim, viewer connect and disconnect is appended to an
  audit log.
