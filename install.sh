#!/usr/bin/env bash
set -euo pipefail

REPO="stigsb/claude-context-monitor"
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

echo "Installing claude-context-monitor for ${OS}/${ARCH}..."

# Get latest release tag
LATEST="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | sed -E 's/.*"([^"]+)".*/\1/')"
if [ -z "$LATEST" ]; then
  echo "Error: could not determine latest release"
  exit 1
fi
echo "Latest release: ${LATEST}"

# Download and extract
TARBALL="claude-context-monitor_${LATEST#v}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${LATEST}/${TARBALL}"
TMPDIR="$(mktemp -d)"
trap 'rm -rf "$TMPDIR"' EXIT

echo "Downloading ${URL}..."
curl -fsSL "$URL" -o "${TMPDIR}/${TARBALL}"
tar -xzf "${TMPDIR}/${TARBALL}" -C "$TMPDIR"

# Install binaries
mkdir -p "$INSTALL_DIR"
for bin in claude-context-monitor claude-statusline; do
  if [ -f "${TMPDIR}/${bin}" ]; then
    install -m 755 "${TMPDIR}/${bin}" "${INSTALL_DIR}/${bin}"
    echo "Installed ${INSTALL_DIR}/${bin}"
  fi
done

# Migration: remove obsolete gsd-* binaries from prior installs
for old_bin in gsd-context-monitor gsd-statusline; do
  if [ -f "${INSTALL_DIR}/${old_bin}" ]; then
    rm -f "${INSTALL_DIR}/${old_bin}"
    echo "Removed obsolete binary ${INSTALL_DIR}/${old_bin}"
  fi
done

# Configure Claude Code settings
configure_claude() {
  local monitor_path="${INSTALL_DIR}/claude-context-monitor"
  local statusline_path="${INSTALL_DIR}/claude-statusline"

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
import json

settings_file = '$SETTINGS_FILE'
monitor = '$monitor_path'
statusline = '$statusline_path'

MONITOR_NAMES = ('claude-context-monitor', 'gsd-context-monitor')
STATUSLINE_NAMES = ('claude-statusline', 'gsd-statusline')

def is_monitor(cmd):
    return cmd.endswith(MONITOR_NAMES)

def is_old_monitor(cmd):
    return cmd.endswith('gsd-context-monitor')

with open(settings_file) as f:
    settings = json.load(f)

hooks = settings.setdefault('hooks', {})
post_hooks = hooks.setdefault('PostToolUse', [])

already_installed = False
migrated_hook = False
for entry in post_hooks:
    for h in entry.get('hooks', []):
        cmd = h.get('command', '')
        if is_monitor(cmd):
            already_installed = True
            if is_old_monitor(cmd):
                migrated_hook = True
            h['command'] = monitor

if not already_installed:
    post_hooks.append({'hooks': [{'type': 'command', 'command': monitor}]})
    print(f'Added PostToolUse hook: {monitor}')
elif migrated_hook:
    print(f'Migrated PostToolUse hook from gsd-context-monitor to {monitor}')
else:
    print(f'PostToolUse hook already configured, updated path to {monitor}')

# StatusLine: detect migration before overwrite
prev_statusline = (settings.get('statusLine') or {}).get('command', '')
settings['statusLine'] = {'type': 'command', 'command': statusline}
if prev_statusline.endswith('gsd-statusline'):
    print(f'Migrated statusLine from gsd-statusline to {statusline}')
else:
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
