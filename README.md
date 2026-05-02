# claude-context-monitor

Context awareness tools for [Claude Code](https://docs.anthropic.com/en/docs/claude-code). Makes both you and the AI agent aware of how much context window remains, so work can be saved before hitting limits.

## What's included

**claude-context-monitor** -- A `PostToolUse` hook that injects warnings into the agent's conversation when remaining context drops below thresholds:

- **WARNING** at 35% remaining -- agent should wrap up current task
- **CRITICAL** at 25% remaining -- agent should stop and save state

**claude-statusline** -- A statusline provider that shows:

```
opus 4 | Fix login bug | ~/project | [========  ] 62%
```

Model, current task, working directory, and a color-coded context usage bar.

The statusline also writes bridge metrics to `/tmp/claude-ctx-{session}.json` that the context monitor reads, so both tools work together.

## Install

### Linux / macOS

```bash
curl -fsSL https://raw.githubusercontent.com/stigsb/claude-context-monitor/main/install.sh | bash
```

### Windows (PowerShell)

```powershell
irm https://raw.githubusercontent.com/stigsb/claude-context-monitor/main/install.ps1 | iex
```

Both scripts will:
1. Download the correct binary for your OS and architecture
2. Install to `~/bin` (override with `INSTALL_DIR` env var or `-InstallDir` parameter)
3. Configure Claude Code's `~/.claude/settings.json` with the hook and statusline

Restart Claude Code after installing.

### Manual install

Download the appropriate archive from the [latest release](https://github.com/stigsb/claude-context-monitor/releases/latest), extract it, and place the binaries somewhere on your PATH. Then add to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "PostToolUse": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/claude-context-monitor"
          }
        ]
      }
    ]
  },
  "statusLine": {
    "type": "command",
    "command": "/path/to/claude-statusline"
  }
}
```

## Supported platforms

| OS | Architecture |
|---|---|
| Linux | amd64, arm64 |
| macOS | Intel (amd64), Apple Silicon (arm64) |
| Windows | amd64, arm64 |

## Building from source

```bash
make          # build both binaries
make install  # install to $GOPATH/bin
```

Requires Go 1.24+.

## License

MIT
