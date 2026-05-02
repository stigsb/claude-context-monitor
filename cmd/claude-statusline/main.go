// Claude Code Statusline - GSD Edition
// Shows: model | current task | directory | context usage
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const autoCompactBufferPct = 16.5

type stdinData struct {
	Model         *modelInfo     `json:"model"`
	Workspace     *workspaceInfo `json:"workspace"`
	SessionID     string         `json:"session_id"`
	ContextWindow *ctxWindow     `json:"context_window"`
}

type modelInfo struct {
	DisplayName string `json:"display_name"`
}

type workspaceInfo struct {
	CurrentDir string `json:"current_dir"`
}

type ctxWindow struct {
	RemainingPercentage *float64 `json:"remaining_percentage"`
}

type bridgeData struct {
	SessionID    string  `json:"session_id"`
	RemainingPct float64 `json:"remaining_percentage"`
	UsedPct      int     `json:"used_pct"`
	Timestamp    int64   `json:"timestamp"`
}

type todoItem struct {
	Status     string `json:"status"`
	ActiveForm string `json:"activeForm"`
}

type updateCache struct {
	UpdateAvailable bool `json:"update_available"`
}

func main() {
	if err := run(); err != nil {
		// Silent fail - don't break statusline
		os.Exit(0)
	}
}

func run() error {
	// Read stdin with 3s timeout guard
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		b, err := io.ReadAll(os.Stdin)
		ch <- result{b, err}
	}()

	var raw []byte
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		raw = r.data
	case <-time.After(3 * time.Second):
		os.Exit(0)
	}

	var data stdinData
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}

	model := "Claude"
	if data.Model != nil && data.Model.DisplayName != "" {
		model = data.Model.DisplayName
	}

	dir, _ := os.Getwd()
	if data.Workspace != nil && data.Workspace.CurrentDir != "" {
		dir = data.Workspace.CurrentDir
	}

	session := data.SessionID

	// Context window display (shows USED percentage scaled to usable context)
	// Claude Code reserves ~16.5% for autocompact buffer, so usable context
	// is 83.5% of the total window. We normalize to show 100% at that point.
	var ctx string
	if data.ContextWindow != nil && data.ContextWindow.RemainingPercentage != nil {
		remaining := *data.ContextWindow.RemainingPercentage

		// Normalize: subtract buffer from remaining, scale to usable range
		usableRemaining := math.Max(0, ((remaining-autoCompactBufferPct)/(100-autoCompactBufferPct))*100)
		used := int(math.Max(0, math.Min(100, math.Round(100-usableRemaining))))

		// Write context metrics to bridge file for the context-monitor PostToolUse hook.
		if session != "" {
			bridgePath := filepath.Join(os.TempDir(), fmt.Sprintf("claude-ctx-%s.json", session))
			bd := bridgeData{
				SessionID:    session,
				RemainingPct: remaining,
				UsedPct:      used,
				Timestamp:    time.Now().Unix(),
			}
			if b, err := json.Marshal(bd); err == nil {
				_ = os.WriteFile(bridgePath, b, 0644)
			}
		}

		// Build progress bar (10 segments)
		filled := used / 10
		bar := strings.Repeat("█", filled) + strings.Repeat("░", 10-filled)

		// Color based on usable context thresholds
		switch {
		case used < 50:
			ctx = fmt.Sprintf(" \x1b[32m%s %d%%\x1b[0m", bar, used)
		case used < 65:
			ctx = fmt.Sprintf(" \x1b[33m%s %d%%\x1b[0m", bar, used)
		case used < 80:
			ctx = fmt.Sprintf(" \x1b[38;5;208m%s %d%%\x1b[0m", bar, used)
		default:
			ctx = fmt.Sprintf(" \x1b[5;31m💀 %s %d%%\x1b[0m", bar, used)
		}
	}

	// Current task from todos
	var task string
	claudeDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if claudeDir == "" {
		home, _ := os.UserHomeDir()
		claudeDir = filepath.Join(home, ".claude")
	}
	todosDir := filepath.Join(claudeDir, "todos")

	if session != "" {
		if entries, err := os.ReadDir(todosDir); err == nil {
			type fileEntry struct {
				name  string
				mtime time.Time
			}
			var matches []fileEntry
			for _, e := range entries {
				name := e.Name()
				if strings.HasPrefix(name, session) && strings.Contains(name, "-agent-") && strings.HasSuffix(name, ".json") {
					if info, err := e.Info(); err == nil {
						matches = append(matches, fileEntry{name, info.ModTime()})
					}
				}
			}
			sort.Slice(matches, func(i, j int) bool {
				return matches[i].mtime.After(matches[j].mtime)
			})
			if len(matches) > 0 {
				if raw, err := os.ReadFile(filepath.Join(todosDir, matches[0].name)); err == nil {
					var todos []todoItem
					if json.Unmarshal(raw, &todos) == nil {
						for _, t := range todos {
							if t.Status == "in_progress" {
								task = t.ActiveForm
								break
							}
						}
					}
				}
			}
		}
	}

	// GSD update available?
	var gsdUpdate string
	cacheFile := filepath.Join(claudeDir, "cache", "gsd-update-check.json")
	if raw, err := os.ReadFile(cacheFile); err == nil {
		var cache updateCache
		if json.Unmarshal(raw, &cache) == nil && cache.UpdateAvailable {
			gsdUpdate = "\x1b[33m⬆ /gsd:update\x1b[0m │ "
		}
	}

	// Output
	dirname := filepath.Base(dir)
	if task != "" {
		fmt.Printf("%s\x1b[2m%s\x1b[0m │ \x1b[1m%s\x1b[0m │ \x1b[2m%s\x1b[0m%s", gsdUpdate, model, task, dirname, ctx)
	} else {
		fmt.Printf("%s\x1b[2m%s\x1b[0m │ \x1b[2m%s\x1b[0m%s", gsdUpdate, model, dirname, ctx)
	}

	return nil
}
