# Privacy and data flow

The agent is a remote-support tool started by the person receiving help. This
document states exactly what leaves their machine.

## What is transmitted

| Data | When | Where it goes |
| --- | --- | --- |
| Screen images (JPEG, ~5 fps) | only while a technician is attached | to your own support server over WSS |
| Mouse/keyboard events | only while attached | server → agent |
| Clipboard text (≤ 64 KB) | only while attached, on change or on request | both directions |
| Files chosen by the technician | only while attached | written to the user's Downloads folder |
| Hostname and OS name | at registration | support server |

Nothing is sent when no technician is connected. There is no telemetry, no
analytics, no third-party service, and no auto-update channel.

## What is stored on the server

- A six-digit session code and the live sockets, in memory; codes expire after
  10 minutes and are removed when the session ends.
- An append-only audit log (`/var/lib/remote-support/audit.jsonl` by default)
  containing the technician account, event type and session code. It does not
  contain screen content, clipboard text or file contents.
- Uploaded files go to the user's machine, not to the server.

## User control

The user can end a session at any time by closing the agent process (Task
Manager → Remote support agent → End task) or by disconnecting the machine from
the network. Closing the local code page does not end the session; the process
does.
