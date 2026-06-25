#!/usr/bin/env bash
# install.sh — Nexo Agent installer for macOS
# Copies the binary, runs setup, stores the certificate (optional),
# and registers a launchd user agent that starts at login.
#
# Usage:
#   chmod +x install.sh
#   ./install.sh --org-id 1 --nexo-url https://backendnexo.shop --token "your-token"
#
# To also store the TaxCore certificate at install time:
#   ./install.sh --org-id 1 --nexo-url https://... --token "..." \
#                --pfx /ruta/cert.pfx --pfx-password "pass" --pac "ABCDEF"

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_BIN="$SCRIPT_DIR/nexo-agent"

ORG_ID=""
NEXO_URL=""
TOKEN=""
PFX_PATH=""
PFX_PASSWORD=""
PAC=""

usage() {
    echo "Usage: $0 --org-id ID --nexo-url URL --token TOKEN [--pfx PATH --pfx-password PASS --pac PAC]"
    exit 1
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --org-id)        ORG_ID="$2";        shift 2 ;;
        --nexo-url)      NEXO_URL="$2";      shift 2 ;;
        --token)         TOKEN="$2";         shift 2 ;;
        --pfx)           PFX_PATH="$2";      shift 2 ;;
        --pfx-password)  PFX_PASSWORD="$2";  shift 2 ;;
        --pac)           PAC="$2";           shift 2 ;;
        *) echo "Unknown argument: $1" >&2; usage ;;
    esac
done

[[ -z "$ORG_ID" || -z "$NEXO_URL" || -z "$TOKEN" ]] && usage

if [[ ! -f "$SRC_BIN" ]]; then
    echo "Error: nexo-agent binary not found next to install.sh ($SRC_BIN)" >&2
    exit 1
fi

INSTALL_DIR="/usr/local/bin"
if [[ ! -w "$INSTALL_DIR" ]]; then
    echo "Note: /usr/local/bin is not writable, using ~/bin instead."
    INSTALL_DIR="$HOME/bin"
    mkdir -p "$INSTALL_DIR"
    export PATH="$INSTALL_DIR:$PATH"
fi

cp "$SRC_BIN" "$INSTALL_DIR/nexo-agent"
chmod +x "$INSTALL_DIR/nexo-agent"
EXE="$INSTALL_DIR/nexo-agent"
echo "Binary installed to: $EXE"

echo "Running setup..."
"$EXE" setup -org-id "$ORG_ID" -nexo-url "$NEXO_URL" -token "$TOKEN"
echo "Setup complete."

if [[ -n "$PFX_PATH" ]]; then
    if [[ ! -f "$PFX_PATH" ]]; then
        echo "Error: PFX file not found: $PFX_PATH" >&2
        exit 1
    fi
    echo "Storing TaxCore certificate..."
    "$EXE" cert -pfx "$PFX_PATH" -password "$PFX_PASSWORD" -pac "$PAC"
    echo "Certificate stored."
fi

PLIST_DIR="$HOME/Library/LaunchAgents"
PLIST_FILE="$PLIST_DIR/com.auspac.nexo-agent.plist"
mkdir -p "$PLIST_DIR"

cat > "$PLIST_FILE" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.auspac.nexo-agent</string>
    <key>ProgramArguments</key>
    <array>
        <string>$EXE</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>ThrottleInterval</key>
    <integer>5</integer>
    <key>StandardOutPath</key>
    <string>$HOME/Library/Application Support/NexoAgent/agent.log</string>
    <key>StandardErrorPath</key>
    <string>$HOME/Library/Application Support/NexoAgent/agent.log</string>
</dict>
</plist>
PLIST

# Reload launchd (unload old if exists, load new)
launchctl unload "$PLIST_FILE" 2>/dev/null || true
launchctl load "$PLIST_FILE"
launchctl start com.auspac.nexo-agent 2>/dev/null || true

echo ""
echo "====================================="
echo " Nexo Agent installed successfully!"
echo "====================================="
echo "Log: $HOME/Library/Application Support/NexoAgent/agent.log"

if [[ -z "$PFX_PATH" ]]; then
    echo ""
    echo "Next step: store the TaxCore certificate:"
    echo "  $EXE cert -pfx cert.pfx -password PASS -pac PAC"
fi
