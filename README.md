# tranceport

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Personal desktop app to send text and files between your own laptops over the LAN (or a VPN such as Tailscale). Peer-to-peer, no account, no server. Built with Wails v2 (v2.17.3), Go and React/TypeScript.

## Build prerequisites

Common: Go 1.27.5+, Node 24+, pnpm, [Task](https://taskfile.dev). Then `task deps` installs the Wails CLI and frontend packages.

**Ubuntu / Debian:** `task deps:linux` runs
`sudo apt install -y build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev`.
Ubuntu 22.04 only ships `libwebkit2gtk-4.0-dev`; install that instead and drop the `webkit2_41` tag from `LINUX_TAGS` in `Taskfile.yml`.

**Windows:** install Go, Node, pnpm, and the WebView2 runtime (preinstalled on Windows 11). Run `wails doctor` to check. No C compiler is needed.

Optional runtime tools for file clipboard on Linux: `wl-clipboard` (Wayland, including KDE Plasma) or `xclip` (X11).

## Build and run

```
task build:linux      # build/bin/tranceport
task build:windows    # build/bin/tranceport.exe (cross-compiles from Linux, no cgo)
task build            # both
task dev              # hot reload
task dev:two          # two local instances for testing (see below)
task check            # lint + Go tests + frontend checks + osv-scan
```

`task dev:two` starts the built binary twice. The second instance uses its own data directory and port through `TRANCEPORT_DATA_DIR` and `TRANCEPORT_PORT` (defaults: `/tmp/tranceport-dev-b`, port 48201), so it has a separate identity and can be paired with the first.

## Two-laptop setup and pairing

1. Install and start tranceport on both laptops. Open the firewall port (below).
2. On laptop A click **Allow pairing here**. A 2-minute window opens (single use, 5 attempts).
3. On laptop B pick A under **Nearby**, or type A's hostname or IP (`host`, `host:port`, `[fe80::1%eth0]:48200`, a Tailscale MagicDNS name) under **By address**, then **Connect**.
4. Both screens now show two SHA-256 fingerprints. A's "This device" fingerprint must equal B's "other device" fingerprint and vice versa, in every block. If anything differs, cancel.
5. Click **Fingerprints match — accept** on A, then **Fingerprints match — pair** on B.

Pairing is bound to the device key, not the address: the peer keeps working after an IP change or restart. A changed key is a new device and must be paired again. **Forget** revokes trust, closes live connections, and tells the peer to drop you.

### Why fingerprints and not a six-digit code

The spec asks for a six-digit PAKE pairing. No suitable library exists for Go: `filippo.io/cpace` is an empty 2021 stub, `bytemare/cpace` is untagged and states "proof of concept, no warranties", and the SPAKE2 packages are unmaintained since 2021. Per the spec, six-digit pairing is left **pending** and the explicit full-fingerprint comparison ships instead. A relayed (man-in-the-middle) pairing is detected by the fingerprints not matching, which depends on you comparing them.

## Network and firewall

Default TCP port: **48200** (unassigned by IANA; change under Settings, restart required). mDNS discovery uses UDP 5353 multicast and is only a hint; manual addresses work without multicast.

Windows (admin PowerShell):
```
netsh advfirewall firewall add rule name="tranceport" dir=in action=allow protocol=TCP localport=48200
netsh advfirewall firewall add rule name="tranceport mdns" dir=in action=allow protocol=UDP localport=5353
```
Linux (ufw): `sudo ufw allow 48200/tcp && sudo ufw allow 5353/udp`
Linux (firewalld): `sudo firewall-cmd --permanent --add-port=48200/tcp --add-port=5353/udp && sudo firewall-cmd --reload`

Link-local IPv6 addresses found through mDNS keep their interface scope. A manual address keeps whatever zone you type.

## Storage

| What | Linux | Windows |
| --- | --- | --- |
| Identity key/cert, state (peers, inbox) | `~/.config/tranceport/` | `%AppData%\tranceport\` |
| Received files (configurable) | `~/Downloads/Tranceport/` | `%UserProfile%\Downloads\Tranceport\` |

The private key is `0600` inside a `0700` directory; on Windows it relies on the per-user profile ACL. Partial uploads live in `.tranceport-partial/` inside the receive folder and are removed on failure.

## Protocol summary

HTTPS only (TLS 1.3, mutual, self-signed keys). Device ID is the SHA-256 of the public key. Pairing endpoints (`/pair/v1/*`) accept unpaired keys; every `/v1/*` endpoint requires a currently paired key, checked per request. Text is `POST /v1/text`; files are `PUT /v1/files/{id}` with name, size and SHA-256, streamed from disk. The receiver verifies size and digest, fsyncs, saves without overwriting, persists the inbox record, and only then acknowledges. Transfer IDs are stable, so a retry after a lost acknowledgment is deduplicated. Outgoing items are persisted with their IDs, so a future retry-when-peer-returns outbox can reuse them. v1 needs both apps running.

## Clipboard support

| Platform | Paste files from file manager into the app | Copy received files to file manager | Status |
| --- | --- | --- | --- |
| Windows (Explorer, CF_HDROP) | yes | yes | compiles; **not tested on a real Windows desktop** |
| Linux Wayland / KDE Plasma (`wl-clipboard`, `text/uri-list`) | yes | yes | write/read round trip verified with wl-copy/wl-paste; **Dolphin paste not tested** |
| Linux X11 (`xclip`) | yes | yes | **not tested** |
| macOS | no | no | future adapter |

File picker and drag and drop work everywhere. Received text is only copied when you click **Copy text**; incoming items never touch the clipboard.

## Verification status

Automated (`task test`, race detector on): two-node pairing, closed/expired window, reused window, five-attempt limit, rate limit, acceptance required, unpaired and certificate-less clients, wrong server key, relayed-pairing fingerprint mismatch, Forget revoking a live connection, pairing surviving restart and IP change, text both directions, zero-byte, Unicode and spaced names, duplicate names, bad checksum/size, interrupted upload leaving no partial or inbox record, retry after lost acknowledgment, address and filename parsing.

Not done on real hardware: Windows build run, Explorer clipboard, Dolphin paste, two physical laptops, multicast-disabled network (manual connect is covered only on loopback).

## License

[MIT](LICENSE) © Alan Bunjevac
