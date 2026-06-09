// Claude Code Statusline - GSD Edition
// Shows: model | current task | directory | context usage
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const autoCompactBufferPct = 16.5

const (
	branchSymbol   = "⎇" // U+2387 alternate key symbol, used for the git branch
	worktreeSymbol = "⧉" // U+29C9 two joined squares, used for a git worktree
)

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

func main() {
	if err := run(); err != nil {
		// Silent fail - don't break statusline
		os.Exit(0)
	}
}

func run() error {
	raw, err := readStdin(3 * time.Second)
	if err != nil {
		return err
	}

	var data stdinData
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}

	claudeDir := claudeConfigDir()

	model := renderModel(&data)
	location := renderLocation(&data)
	task := renderTask(claudeDir, data.SessionID)
	ctx := renderContext(&data)

	// Output
	if task != "" {
		fmt.Printf("\x1b[2m%s\x1b[0m │ \x1b[1m%s\x1b[0m │ \x1b[2m%s\x1b[0m%s", model, task, location, ctx)
	} else {
		fmt.Printf("\x1b[2m%s\x1b[0m │ \x1b[2m%s\x1b[0m%s", model, location, ctx)
	}

	return nil
}

// readStdin reads all of stdin, exiting silently if it takes longer than timeout.
func readStdin(timeout time.Duration) ([]byte, error) {
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		b, err := io.ReadAll(os.Stdin)
		ch <- result{b, err}
	}()

	select {
	case r := <-ch:
		return r.data, r.err
	case <-time.After(timeout):
		os.Exit(0)
		return nil, nil // unreachable
	}
}

// claudeConfigDir returns the Claude configuration directory.
func claudeConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// renderModel returns the model display name.
func renderModel(data *stdinData) string {
	if data.Model != nil && data.Model.DisplayName != "" {
		return data.Model.DisplayName
	}
	return "Claude"
}

// renderLocation returns the git location segment: project name, optional
// worktree path, and branch. Project is the basename of the remote URL
// (github.com/foo/bar.git -> bar). Worktree is the current worktree path
// relative to the main worktree dir (omitted when in the main worktree).
// Branch is the current branch. When the worktree's last path element already
// names the branch, the two are collapsed into a single name preceded by both
// the branch and worktree symbols. Falls back to the directory basename
// outside a git repo.
func renderLocation(data *stdinData) string {
	dir, _ := os.Getwd()
	if data.Workspace != nil && data.Workspace.CurrentDir != "" {
		dir = data.Workspace.CurrentDir
	}

	// One rev-parse for toplevel, common .git dir, and branch.
	info, ok := gitOutput(dir, "rev-parse", "--path-format=absolute",
		"--show-toplevel", "--git-common-dir", "--abbrev-ref", "HEAD")
	lines := strings.Split(info, "\n")
	if !ok || len(lines) < 3 {
		// Not a git repo - fall back to directory basename.
		return filepath.Base(dir)
	}
	toplevel := lines[0]
	mainWorktree := filepath.Dir(lines[1]) // parent of the common .git dir
	branch := lines[2]

	project := gitProject(dir, mainWorktree)

	var worktree string
	if rel, err := filepath.Rel(mainWorktree, toplevel); err == nil && rel != "." {
		worktree = rel
	}

	return formatLocation(project, worktree, branch)
}

// gitProject returns the project name: the basename of the remote URL with any
// ".git" suffix removed, falling back to the main worktree directory name.
func gitProject(dir, mainWorktree string) string {
	if url, ok := gitOutput(dir, "config", "--get", "remote.origin.url"); ok && url != "" {
		base := url
		if i := strings.LastIndexAny(base, "/:"); i >= 0 {
			base = base[i+1:]
		}
		if base = strings.TrimSuffix(base, ".git"); base != "" {
			return base
		}
	}
	return filepath.Base(mainWorktree)
}

// formatLocation joins project, worktree, and branch into a display string.
// A worktree is marked with the worktree symbol and the branch with the branch
// symbol. When the worktree's last path element names the branch, both symbols
// are shown together followed by the shared name once.
func formatLocation(project, worktree, branch string) string {
	out := project
	hasBranch := branch != "" && branch != "HEAD"

	if worktree != "" && hasBranch && filepath.Base(worktree) == branch {
		return out + " " + branchSymbol + worktreeSymbol + " " + branch
	}

	if worktree != "" {
		out += " " + worktreeSymbol + " " + worktree
	}
	if hasBranch {
		out += " " + branchSymbol + " " + branch
	}
	return out
}

// gitOutput runs git in dir and returns its trimmed stdout, with ok=false on
// any error (e.g. not a git repository).
func gitOutput(dir string, args ...string) (string, bool) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

// renderTask returns the active form of the current in-progress todo, if any.
func renderTask(claudeDir, session string) string {
	if session == "" {
		return ""
	}

	todosDir := filepath.Join(claudeDir, "todos")
	entries, err := os.ReadDir(todosDir)
	if err != nil {
		return ""
	}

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
	if len(matches) == 0 {
		return ""
	}

	raw, err := os.ReadFile(filepath.Join(todosDir, matches[0].name))
	if err != nil {
		return ""
	}
	var todos []todoItem
	if json.Unmarshal(raw, &todos) != nil {
		return ""
	}
	for _, t := range todos {
		if t.Status == "in_progress" {
			return t.ActiveForm
		}
	}
	return ""
}

// renderContext returns the context-usage segment (progress bar + percentage)
// and writes context metrics to the bridge file for the context-monitor hook.
//
// Shows USED percentage scaled to usable context. Claude Code reserves ~16.5%
// for the autocompact buffer, so usable context is 83.5% of the total window;
// we normalize to show 100% at that point.
func renderContext(data *stdinData) string {
	if data.ContextWindow == nil || data.ContextWindow.RemainingPercentage == nil {
		return ""
	}
	remaining := *data.ContextWindow.RemainingPercentage

	// Normalize: subtract buffer from remaining, scale to usable range
	usableRemaining := math.Max(0, ((remaining-autoCompactBufferPct)/(100-autoCompactBufferPct))*100)
	used := int(math.Max(0, math.Min(100, math.Round(100-usableRemaining))))

	writeBridgeFile(data.SessionID, remaining, used)

	// Build progress bar (10 segments)
	filled := used / 10
	bar := strings.Repeat("█", filled) + strings.Repeat("░", 10-filled)

	// Color based on usable context thresholds
	switch {
	case used < 50:
		return fmt.Sprintf(" \x1b[32m%s %d%%\x1b[0m", bar, used)
	case used < 65:
		return fmt.Sprintf(" \x1b[33m%s %d%%\x1b[0m", bar, used)
	case used < 80:
		return fmt.Sprintf(" \x1b[38;5;208m%s %d%%\x1b[0m", bar, used)
	default:
		return fmt.Sprintf(" \x1b[5;31m💀 %s %d%%\x1b[0m", bar, used)
	}
}

// writeBridgeFile writes context metrics to the bridge file consumed by the
// context-monitor PostToolUse hook.
func writeBridgeFile(session string, remaining float64, used int) {
	if session == "" {
		return
	}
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
