package host

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"context-render/internal/config"
	"context-render/internal/shell"
)

const agentstermSocketName = "agentsterm"

// agentstermSocket returns the tmux socket path used by agentctl, or "" when
// no agentsterm server is running. Checking the socket file avoids spawning
// tmux on every poll when agentctl is not active.
func agentstermSocket() string {
	uid := os.Getuid()
	bases := []string{os.Getenv("TMUX_TMPDIR"), "/private/tmp", "/tmp"}
	for _, base := range bases {
		if base == "" {
			continue
		}
		p := filepath.Join(base, fmt.Sprintf("tmux-%d", uid), agentstermSocketName)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// IsAgentstermTMUX reports whether the TMUX env var points at agentctl's
// private tmux server (whose panes must never be split directly).
func IsAgentstermTMUX(tmuxEnv string) bool {
	sock, _, _ := strings.Cut(tmuxEnv, ",")
	return filepath.Base(sock) == agentstermSocketName
}

// AgentstermCwd returns the active project folder of an agentctl session
// attached on clientTTY, or "" if clientTTY is not attached to agentsterm.
func AgentstermCwd(ctx context.Context, clientTTY string) string {
	if !shell.ValidTTY(clientTTY) || agentstermSocket() == "" {
		return ""
	}
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, tmuxBin, "-L", agentstermSocketName,
		"list-clients", "-F", "#{client_tty}\x1f#{session_name}\x1f#{pane_current_path}").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\x1f")
		if len(f) != 3 || f[0] != clientTTY {
			continue
		}
		if dir := strings.TrimSpace(f[2]); dir != "" {
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				return dir
			}
		}
		if id, ok := strings.CutPrefix(f[1], "a-"); ok {
			if dir := agentCwdByID(id); dir != "" {
				return dir
			}
		}
	}
	return ""
}

// AgentstermClientTTY returns the outer terminal TTY currently attached to an
// agentctl session (for example Ghostty's /dev/ttys023), or "" if detached.
func AgentstermClientTTY(ctx context.Context, agentID string) string {
	if agentstermSocket() == "" {
		return ""
	}
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		return ""
	}
	args := []string{"-L", agentstermSocketName, "list-clients", "-F", "#{session_name}\x1f#{client_tty}"}
	if agentID != "" {
		args = []string{"-L", agentstermSocketName, "list-clients", "-t", "a-" + agentID, "-F", "#{session_name}\x1f#{client_tty}"}
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, tmuxBin, args...).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\x1f")
		if len(f) == 2 && shell.ValidTTY(f[1]) {
			return f[1]
		}
	}
	return ""
}

type agentRecord struct {
	Agent struct {
		ID      string `json:"id"`
		Cwd     string `json:"cwd"`
		Title   string `json:"title"`
		AITitle string `json:"aiTitle"`
		Folder  string `json:"folder"`
	} `json:"agent"`
	CustomTitle string `json:"customTitle"`
	TmuxName    string `json:"tmuxName"`
}

func readAgentsJSON() []agentRecord {
	p := filepath.Join(config.HomeDir(), ".local", "share", "agents-terminal", "agents.json")
	data, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var recs []agentRecord
	if err := json.Unmarshal(data, &recs); err != nil {
		return nil
	}
	return recs
}

func agentCwdByID(id string) string {
	for _, r := range readAgentsJSON() {
		if r.Agent.ID == id || r.TmuxName == "a-"+id {
			return r.Agent.Cwd
		}
	}
	return ""
}

// AgentCwdByQuery looks up an agentctl agent's cwd by id prefix, folder, or title
// substring (mirroring agentctl attach/resume lookup).
func AgentCwdByQuery(query string) string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return ""
	}
	recs := readAgentsJSON()
	// Exact id or folder match first.
	for _, r := range recs {
		if strings.ToLower(r.Agent.ID) == q || strings.ToLower(r.Agent.Folder) == q {
			return r.Agent.Cwd
		}
	}
	// Prefix id match or title substring match.
	var match string
	for _, r := range recs {
		if strings.HasPrefix(strings.ToLower(r.Agent.ID), q) ||
			strings.Contains(strings.ToLower(r.CustomTitle), q) ||
			strings.Contains(strings.ToLower(r.Agent.AITitle), q) ||
			strings.Contains(strings.ToLower(r.Agent.Title), q) ||
			strings.Contains(strings.ToLower(r.Agent.Folder), q) {
			if match != "" && match != r.Agent.Cwd {
				return "" // ambiguous
			}
			match = r.Agent.Cwd
		}
	}
	return match
}
