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

| File                   | Windows                          | macOS                                                |
| ---------------------- | -------------------------------- | ---------------------------------------------------- |
| Encrypted config       | `%AppData%\NexoAgent\config.enc` | `~/Library/Application Support/NexoAgent/config.enc` |
| Encrypted certificates | `%AppData%\NexoAgent\certs\`     | `~/Library/Application Support/NexoAgent/certs/`     |
| Log                    | `%AppData%\NexoAgent\agent.log`  | `~/Library/Application Support/NexoAgent/agent.log`  |

## Troubleshooting

| Symptom                                            | Likely cause                                                                    |
| -------------------------------------------------- | ------------------------------------------------------------------------------- |
| `config: not found — run 'nexo-agent setup' first` | Setup was never run on this machine                                             |
| `certificate not found`                            | `nexo-agent cert` was never run, or was run as a different OS user              |
| `tls: no renegotiation`                            | Fixed in v0.2+ — rebuild with the latest source                                 |
| `wsagent: disconnected`                            | Network issue or Reverb restarted — agent reconnects automatically with backoff |
| `channel auth: HTTP 401`                           | Agent token is invalid or revoked — re-run `nexo-agent setup` with a new token  |
| Sale stays `pending_fiscal`                        | Agent is offline — it will reconcile pending tasks on next reconnect            |

---

## Local development

This section documents a complete, end-to-end setup that connects the agent to a **local Laravel backend** (Herd + Reverb + Postgres) for development and testing. The production install/uninstall flow described above is untouched.

### Prerequisites

- **Windows** with [Herd](https://herdphp.com) installed and a **PHP 8.4** site set up.
- **Go 1.22+** installed and on `PATH`.
- The `nexo` Laravel project at `~\Herd\nexo` (so Herd serves it as `https://nexo.test`).
- The `nexo-go` project (this repo) at `~\Herd\nexo-go`.
- **Postgres** running with the `nexo` database migrated.
- A **TaxCore sandbox** `.pfx` certificate, its password, and the **PAC**.
- A free Reverb port — this guide uses **8090** on developer machines.

> All `~\Herd\…` paths are shorthand for `$env:USERPROFILE\Herd\…`.

### 1. Backend — enable Reverb in `~\Herd\nexo\.env`

Edit `.env` and:

- Change `BROADCAST_CONNECTION=log` to `BROADCAST_CONNECTION=reverb`.
- Add this block (use any value for the credentials; they only need to be consistent):

```env
REVERB_APP_ID=nexo-local
REVERB_APP_KEY=nexo-local-key
REVERB_APP_SECRET=nexo-local-secret
REVERB_HOST=127.0.0.1
REVERB_PORT=8090
REVERB_SCHEME=http
REVERB_SERVER_HOST=127.0.0.1
REVERB_SERVER_PORT=8090
```

Then pin PHP 8.4 for the project and clear the config cache:

```powershell
cd ~\Herd\nexo
herd use php@8.4
php artisan config:clear
```

### 2. Start Reverb (leave this terminal open)

```powershell
cd ~\Herd\nexo
php artisan reverb:start
```

It should print `Starting server on 127.0.0.1:8090`.

### 3. Start the queue worker (leave this terminal open)

```powershell
cd ~\Herd\nexo
php artisan queue:work --queue=sales,default
```

### 4. Confirm Herd serves `nexo.test`

Open the Herd app and make sure `nexo` shows as a secured site. Test:

```powershell
curl.exe -sk -X POST https://nexo.test/api/agent/token -H "Content-Type: application/json" -d "{\"organization_id\":1,\"name\":\"x\"}"
```

You should get a JSON `{"success":true,"data":{"token":"..."}}`. If you get `HTTP_CODE:000`, the Herd Caddy service is not running.

### 5. Issue an agent token (one-time)

Open `https://nexo.test/api/documentation` (Swagger UI) → find **POST /api/agent/token** → _Try it out_ with:

```json
{ "organization_id": 1, "name": "my-pc-local" }
```

Copy the returned `token` — it is shown **only once**.

### 6. Build and configure the agent

```powershell
cd ~\Herd\nexo-go
go build -ldflags "-s -w" -o installer\windows\nexo-agent.exe .\cmd\nexo-agent

# Copy the binary to the standard install location
New-Item -ItemType Directory -Force -Path "$env:LOCALAPPDATA\NexoAgent\bin" | Out-Null
Copy-Item .\installer\windows\nexo-agent.exe "$env:LOCALAPPDATA\NexoAgent\bin\" -Force

# Save connection settings (use the token from step 5)
& "$env:LOCALAPPDATA\NexoAgent\bin\nexo-agent.exe" setup -org-id 1 -nexo-url https://nexo.test -token "<TOKEN_FROM_SWAGGER>"

# Store the TaxCore certificate + PAC
& "$env:LOCALAPPDATA\NexoAgent\bin\nexo-agent.exe" cert -pfx "C:\path\to\cert.pfx" -password "<pfx-password>" -pac "<PAC>"
```

Open **PowerShell as Administrator** and register the scheduled task so the agent auto-starts at logon:

```powershell
schtasks /Create /TN "NexoAgent" /TR '"%LOCALAPPDATA%\NexoAgent\bin\nexo-agent.exe"' /SC ONLOGON /RL LIMITED /F
schtasks /Run   /TN "NexoAgent"
```

> `%LOCALAPPDATA%` is expanded by schtasks at task-creation time, so the command works for any user. If the task creation fails with **Access is denied**, PowerShell is not elevated — re-run as Administrator. The `setup` and `cert` steps are idempotent.

Verify the agent is live:

```powershell
Get-Content $env:APPDATA\NexoAgent\agent.log -Tail 5 -Wait
```

Expected:

```
nexo-agent 0.2.0 starting (org=1, api=https://nexo.test, reverb=http://127.0.0.1:8090)
wsagent: connected, socket_id=...
wsagent: subscribed to private-agent.1
```

### 7. Common local issues

- **`Failed to listen on "tcp://127.0.0.1:8090"`** — port taken. Change `REVERB_PORT` and `REVERB_SERVER_PORT` in `.env`, run `php artisan config:clear`, restart Reverb.
- **Agent log: `WebSocket: expected status 101 but got 200`** — something else is answering on the Reverb port (BurpSuite on 8080 is the classic). Check with `netstat -ano | findstr :PORT`.
- **`channel auth: HTTP 401`** — token wrong or revoked. Generate a new one in Swagger (step 5) and re-run `nexo-agent setup`.
- **Training invoice rejected by V-SDC (HTTP 400)** — your payload had a `buyerId` or labels other than `['A']`. The developer certificate on the sandbox only signs `invoiceType=3` with `buyer.id = null` and `labels = ['A']`.
- **Sale stuck in `pending_fiscal` after the agent connects** — the queue worker (step 3) is not running, so `ProcessSaleJob` never executed.
- **`Access is denied` creating the scheduled task** — PowerShell is not elevated. Re-run as Administrator.

### 8. Switching the agent back to production

```powershell
& "$env:LOCALAPPDATA\NexoAgent\bin\nexo-agent.exe" setup -org-id 1 -nexo-url https://backendnexo.shop -token "<prod-token>"
schtasks /End /TN "NexoAgent"; schtasks /Run /TN "NexoAgent"
```

The PFX + PAC stay loaded (they are keyed by `org_id`); only the backend URL and token change.
