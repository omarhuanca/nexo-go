# nexo-agent

A Go daemon that runs on the taxpayer's machine. It is the only place where the PFX certificate and PAC exist in plaintext — and only during an active V-SDC call. Neither the PFX nor the PAC ever reach the Nexo backend.

## Why it exists

TaxCore explicitly requires that:
1. The **PAC** must not be requested or stored by the software provider (Nexo).
2. The **PFX** may be stored with the taxpayer's consent, but only on their own machine.

This agent fulfills both requirements. The PFX is encrypted at rest using the OS keychain (DPAPI on Windows, Keychain on macOS) and the PAC is stored in the same encrypted store — neither ever leaves the client machine.

## Architecture

The agent connects to the Nexo server via **WebSocket (Laravel Reverb, Pusher-compatible protocol)**. When a sale is submitted, the server broadcasts a `fiscalization.requested` event to the agent's private channel (`private-agent.{org_id}`). The agent receives the task, calls V-SDC directly using mTLS with the locally stored certificate, then posts the fiscal result back to the server via REST.

```
Nexo Server                     nexo-agent (client machine)
───────────────                 ────────────────────────────
POST /api/sales
  → queue job
  → broadcast                →  WebSocket (Reverb)
    fiscalization.requested      private-agent.{org_id}
                             ←
                                 Load cert + PAC from OS keychain
                                 POST /api/v3/invoices (mTLS → V-SDC)
                                 POST /api/agent/result
  ← fiscal_number stored
```

## Repository structure

```
desktop-agent/
  cmd/nexo-agent/main.go        entry point — setup, cert, daemon subcommands
  internal/config/              encrypted config (org_id, nexo_url, token)
  internal/crypto/              AES-256-GCM + OS master key (DPAPI / Keychain)
  internal/certstore/           stores and loads PFX + PAC, encrypted at rest
  internal/wsagent/             Pusher WebSocket client, reconnect with jitter
  internal/vsdc/                mTLS HTTP client for V-SDC calls
  installer/windows/install.ps1
  installer/macos/install.sh
```

## Build

Requires Go 1.22+.

```bash
cd desktop-agent
go mod tidy

# Windows
GOOS=windows GOARCH=amd64 go build -o installer/windows/nexo-agent.exe ./cmd/nexo-agent

# macOS (Intel)
GOOS=darwin GOARCH=amd64 go build -o installer/macos/nexo-agent ./cmd/nexo-agent

# macOS (Apple Silicon)
GOOS=darwin GOARCH=arm64 go build -o installer/macos/nexo-agent-arm64 ./cmd/nexo-agent

# macOS universal binary (runs on both Intel and Apple Silicon)
lipo -create -output installer/macos/nexo-agent \
     installer/macos/nexo-agent \
     installer/macos/nexo-agent-arm64
```

## Install

### Windows

```powershell
cd installer\windows

# Basic install (add certificate separately afterwards)
.\install.ps1 -OrgId 1 -NexoUrl https://backendnexo.shop -Token "your-agent-token"

# Full install with certificate
.\install.ps1 -OrgId 1 -NexoUrl https://backendnexo.shop -Token "your-agent-token" `
              -PfxPath "C:\path\to\cert.pfx" -PfxPassword "cert-password" -Pac "YOUR-PAC"
```

The script copies the binary to `%LOCALAPPDATA%\NexoAgent\bin\`, runs `setup`, optionally stores the certificate, and registers a **Task Scheduler** task (`NexoAgent`) that starts at logon and auto-restarts on failure.

### macOS

```bash
cd installer/macos
chmod +x install.sh nexo-agent

# Basic install
./install.sh --org-id 1 --nexo-url https://backendnexo.shop --token "your-agent-token"

# Full install with certificate
./install.sh --org-id 1 --nexo-url https://backendnexo.shop --token "your-agent-token" \
             --pfx /path/to/cert.pfx --pfx-password "cert-password" --pac "YOUR-PAC"
```

The script copies the binary to `/usr/local/bin/`, runs `setup`, optionally stores the certificate, and registers a **launchd** user agent (`com.auspac.nexo-agent`) that starts at login and auto-restarts on crash.

## Manual subcommands

```bash
# 1. Configure connection to the Nexo server (run once)
nexo-agent setup -org-id 1 -nexo-url https://backendnexo.shop -token TOKEN

# 2. Store the TaxCore certificate and PAC (run once, or to renew)
nexo-agent cert -pfx /path/to/cert.pfx -password CERT_PASSWORD -pac YOUR_PAC

# 3. Run the daemon (normally handled by Task Scheduler / launchd)
nexo-agent

# Print version
nexo-agent version
```

## Obtaining the agent token

The agent token is issued by the Nexo server and identifies which organization this agent represents:

```http
POST /api/agent/token
Content-Type: application/json

{ "organization_id": 1, "name": "office-laptop" }
```

The response contains a `token` field. **Copy it immediately — it is only shown once.**

## File locations

| File | Windows | macOS |
|---|---|---|
| Encrypted config | `%AppData%\NexoAgent\config.enc` | `~/Library/Application Support/NexoAgent/config.enc` |
| Encrypted certificates | `%AppData%\NexoAgent\certs\` | `~/Library/Application Support/NexoAgent/certs/` |
| Log | `%AppData%\NexoAgent\agent.log` | `~/Library/Application Support/NexoAgent/agent.log` |

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| `config: not found — run 'nexo-agent setup' first` | Setup was never run on this machine |
| `certificate not found` | `nexo-agent cert` was never run, or was run as a different OS user |
| `tls: no renegotiation` | Fixed in v0.2+ — rebuild with the latest source |
| `wsagent: disconnected` | Network issue or Reverb restarted — agent reconnects automatically with backoff |
| `channel auth: HTTP 401` | Agent token is invalid or revoked — re-run `nexo-agent setup` with a new token |
| Sale stays `pending_fiscal` | Agent is offline — it will reconcile pending tasks on next reconnect |