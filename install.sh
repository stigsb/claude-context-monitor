#!/usr/bin/env bash
set -euo pipefail

REPO="stigsb/gsd-context-monitor"
INSTALL_DIR="${INSTALL_DIR:-$HOME/bin}"
SETTINGS_FILE="$HOME/.claude/settings.json"

# Detect platform
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64)  ARCH="amd64" ;;
  aarch64) ARCH="arm64" ;;
  arm64)   ARCH="arm64" ;;
  *)       echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

case "$OS" in
  linux|darwin) ;;
  *) echo "Unsupported OS: $OS"; exit 1 ;;
esac

echo "Installing gsd-context-monitor for ${OS}/${ARCH}..."

# Get latest release tag
LATEST="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | sed -E 's/.*"([^"]+)".*/\1/')"
if [ -z "$LATEST" ]; then
  echo "Error: could not determine latest release"
  exit 1
fi
echo "Latest release: ${LATEST}"

# Download and extract
TARBALL="gsd-context-monitor_${LATEST#v}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${LATEST}/${TARBALL}"
TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT

echo "Downloading ${URL}..."
curl -fsSL "$URL" -o "${TMPDIR}/${TARBALL}"
tar -xzf "${TMPDIR}/${TARBALL}" -C "$TMPDIR"

# Install binaries
mkdir -p "$INSTALL_DIR"
for bin in gsd-context-monitor gsd-statusline; do
  if [ -f "${TMPDIR}/${bin}" ]; then
    install -m 755 "${TMPDIR}/${bin}" "${INSTALL_DIR}/${bin}"
    echo "Installed ${INSTALL_DIR}/${bin}"
  fi
done

# Configure Claude Code settings
configure_claude() {
  local monitor_path="${INSTALL_DIR}/gsd-context-monitor"
  local statusline_path="${INSTALL_DIR}/gsd-statusline"

  if ! command -v python3 >/dev/null 2>&1; then
    echo ""
    echo "python3 not found — skipping Claude Code configuration."
    echo "Add the following to ${SETTINGS_FILE} manually:"
    print_manual_config "$monitor_path" "$statusline_path"
    return
  fi

  mkdir -p "$(dirname "$SETTINGS_FILE")"

  if [ ! -f "$SETTINGS_FILE" ]; then
    echo '{}' > "$SETTINGS_FILE"
  fi

  python3 -c "
import json, sys

settings_file = '$SETTINGS_FILE'
monitor = '$monitor_path'
statusline = '$statusline_path'

with open(settings_file) as f:
    settings = json.load(f)

# Add PostToolUse hook if not already present
hooks = settings.setdefault('hooks', {})
post_hooks = hooks.setdefault('PostToolUse', [])

already_installed = any(
    any(h.get('command', '').endswith('gsd-context-monitor') for h in entry.get('hooks', []))
    for entry in post_hooks
)
if not already_installed:
    post_hooks.append({
        'hooks': [{'type': 'command', 'command': monitor}]
    })
    print(f'Added PostToolUse hook: {monitor}')
else:
    # Update path in case install dir changed
    for entry in post_hooks:
        for h in entry.get('hooks', []):
            if h.get('command', '').endswith('gsd-context-monitor'):
                h['command'] = monitor
    print(f'PostToolUse hook already configured, updated path')

# Set statusLine
settings['statusLine'] = {'type': 'command', 'command': statusline}
print(f'Set statusLine: {statusline}')

with open(settings_file, 'w') as f:
    json.dump(settings, f, indent=2)
    f.write('\n')
"
}

print_manual_config() {
  cat <<MANUAL

  "hooks": {
    "PostToolUse": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "$1"
          }
        ]
      }
    ]
  },
  "statusLine": {
    "type": "command",
    "command": "$2"
  }
MANUAL
}

configure_claude

echo ""
echo "Done! Restart Claude Code to activate."
