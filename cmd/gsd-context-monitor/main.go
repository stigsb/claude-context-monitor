// Context Monitor - PostToolUse/AfterTool hook (Gemini uses AfterTool)
// Reads context metrics from the statusline bridge file and injects
// warnings when context usage is high. This makes the AGENT aware of
// context limits (the statusline only shows the user).
//
// How it works:
//  1. The statusline hook writes metrics to /tmp/claude-ctx-{session_id}.json
//  2. This hook reads those metrics after each tool use
//  3. When remaining context drops below thresholds, it injects a warning
//     as additionalContext, which the agent sees in its conversation
//
// Thresholds:
//
//	WARNING  (remaining <= 35%): Agent should wrap up current task
//	CRITICAL (remaining <= 25%): Agent should stop immediately and save state
//
// Debounce: 5 tool uses between warnings to avoid spam
// Severity escalation bypasses debounce (WARNING -> CRITICAL fires immediately)
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const (
	warningThreshold = 35
	criticalThreshold = 25
	staleSeconds     = 60
	debounceCalls    = 5
)

type hookInput struct {
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
}

type metrics struct {
	Timestamp          int64   `json:"timestamp"`
	RemainingPct       float64 `json:"remaining_percentage"`
	UsedPct            float64 `json:"used_pct"`
}

type warnState struct {
	CallsSinceWarn int    `json:"callsSinceWarn"`
	LastLevel      string `json:"lastLevel"`
}

type hookOutput struct {
	HookSpecificOutput hookSpecific `json:"hookSpecificOutput"`
}

type hookSpecific struct {
	HookEventName     string `json:"hookEventName"`
	AdditionalContext string `json:"additionalContext"`
}

func main() {
	if err := run(); err != nil {
		// Silent fail -- never block tool execution
		os.Exit(0)
	}
}

func run() error {
	// Read stdin with 3s timeout guard.
	// If stdin doesn't close in time (e.g. pipe issues on Windows/Git Bash),
	// exit silently instead of hanging until Claude Code kills the process.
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

	var inp hookInput
	if err := json.Unmarshal(raw, &inp); err != nil {
		return err
	}
	if inp.SessionID == "" {
		os.Exit(0)
	}

	tmpDir := os.TempDir()
	metricsPath := filepath.Join(tmpDir, fmt.Sprintf("claude-ctx-%s.json", inp.SessionID))

	// If no metrics file, this is a subagent or fresh session -- exit silently
	if _, err := os.Stat(metricsPath); os.IsNotExist(err) {
		os.Exit(0)
	}

	metricsRaw, err := os.ReadFile(metricsPath)
	if err != nil {
		return err
	}
	var m metrics
	if err := json.Unmarshal(metricsRaw, &m); err != nil {
		return err
	}

	now := time.Now().Unix()
	if m.Timestamp > 0 && (now-m.Timestamp) > staleSeconds {
		os.Exit(0)
	}

	remaining := m.RemainingPct
	usedPct := m.UsedPct

	if remaining > warningThreshold {
		os.Exit(0)
	}

	// Debounce: check if we warned recently
	warnPath := filepath.Join(tmpDir, fmt.Sprintf("claude-ctx-%s-warned.json", inp.SessionID))
	var ws warnState
	firstWarn := true

	if warnRaw, err := os.ReadFile(warnPath); err == nil {
		if json.Unmarshal(warnRaw, &ws) == nil {
			firstWarn = false
		}
	}

	ws.CallsSinceWarn++

	isCritical := remaining <= criticalThreshold
	currentLevel := "warning"
	if isCritical {
		currentLevel = "critical"
	}

	severityEscalated := currentLevel == "critical" && ws.LastLevel == "warning"
	if !firstWarn && ws.CallsSinceWarn < debounceCalls && !severityEscalated {
		// Update counter and exit without warning
		b, _ := json.Marshal(ws)
		os.WriteFile(warnPath, b, 0644)
		os.Exit(0)
	}

	// Reset debounce counter
	ws.CallsSinceWarn = 0
	ws.LastLevel = currentLevel
	b, _ := json.Marshal(ws)
	os.WriteFile(warnPath, b, 0644)

	// Detect if GSD is active (has .planning/STATE.md in working directory)
	cwd := inp.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	isGsdActive := fileExists(filepath.Join(cwd, ".planning", "STATE.md"))

	// Build advisory warning message (never use imperative commands that
	// override user preferences)
	var message string
	switch {
	case isCritical && isGsdActive:
		message = fmt.Sprintf(
			"CONTEXT CRITICAL: Usage at %.0f%%. Remaining: %.0f%%. "+
				"Context is nearly exhausted. Do NOT start new complex work or write handoff files — "+
				"GSD state is already tracked in STATE.md. Inform the user so they can run "+
				"/gsd:pause-work at the next natural stopping point.",
			usedPct, remaining,
		)
	case isCritical:
		message = fmt.Sprintf(
			"CONTEXT CRITICAL: Usage at %.0f%%. Remaining: %.0f%%. "+
				"Context is nearly exhausted. Inform the user that context is low and ask how they "+
				"want to proceed. Do NOT autonomously save state or write handoff files unless the user asks.",
			usedPct, remaining,
		)
	case isGsdActive:
		message = fmt.Sprintf(
			"CONTEXT WARNING: Usage at %.0f%%. Remaining: %.0f%%. "+
				"Context is getting limited. Avoid starting new complex work. If not between "+
				"defined plan steps, inform the user so they can prepare to pause.",
			usedPct, remaining,
		)
	default:
		message = fmt.Sprintf(
			"CONTEXT WARNING: Usage at %.0f%%. Remaining: %.0f%%. "+
				"Be aware that context is getting limited. Avoid unnecessary exploration or "+
				"starting new complex work.",
			usedPct, remaining,
		)
	}

	hookEvent := "PostToolUse"
	if os.Getenv("GEMINI_API_KEY") != "" {
		hookEvent = "AfterTool"
	}

	out := hookOutput{
		HookSpecificOutput: hookSpecific{
			HookEventName:     hookEvent,
			AdditionalContext: message,
		},
	}

	return json.NewEncoder(os.Stdout).Encode(out)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
