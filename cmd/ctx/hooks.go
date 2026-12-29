package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"context-render/internal/config"
	"context-render/internal/hooks"
	"context-render/internal/host"
	"context-render/internal/shell"
)

// hookCmd handles `ctx hook <claude|agy>` invoked by Claude Code or Antigravity
// SessionStart hooks. It parses stdin JSON, spawns a detached `ctx trigger`, and
// returns {} immediately so the agent never stalls.
func hookCmd(args []string, out io.Writer) error {
	source := "claude"
	if len(args) > 0 {
		source = strings.ToLower(args[0])
	}
	// Always print valid JSON for agy (strict protojson) and fail open on errors.
	defer fmt.Fprintln(out, "{}")

	if os.Getenv("CTX_NO_AUTO") != "" {
		return nil
	}

	// Read hook payload with a small limit (stdin may be empty).
	data, _ := io.ReadAll(io.LimitReader(os.Stdin, 256<<10))
	dir, starting := parseHook(data)
	if !starting {
		return nil
	}
	if dir == "" {
		dir, _ = os.Getwd()
	}

	tty := resolveCallerTTY()

	self, err := os.Executable()
	if err != nil {
		return nil
	}
	cmdArgs := []string{"trigger", "--dir", dir, "--source", source}
	if tty != "" {
		cmdArgs = append(cmdArgs, "--tty", tty)
	}
	cmd := exec.Command(self, cmdArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
	return nil
}

// parseHook reads the project folder from a SessionStart payload. starting is
// false when the session was already running: Claude Code sends the same event
// after /clear and after compacting, and reopening then would bring back a
// sidebar that the user has closed.
func parseHook(data []byte) (dir string, starting bool) {
	var payload struct {
		Source         string   `json:"source"`
		Cwd            string   `json:"cwd"`
		WorkspacePaths []string `json:"workspacePaths"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", true
	}
	if payload.Source == "clear" || payload.Source == "compact" {
		return "", false
	}
	if payload.Cwd != "" {
		return payload.Cwd, true
	}
	if len(payload.WorkspacePaths) > 0 {
		return payload.WorkspacePaths[0], true
	}
	return "", true
}

// ancestorTTY walks up the process parent chain looking for a controlling tty.
func ancestorTTY() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	pid := os.Getpid()
	for range 12 {
		if pid <= 1 {
			break
		}
		out, err := exec.CommandContext(ctx, "ps", "-o", "ppid=,tty=", "-p", strconv.Itoa(pid)).Output()
		if err != nil {
			break
		}
		f := strings.Fields(string(out))
		if len(f) < 2 {
			break
		}
		if f[1] != "??" && f[1] != "?" {
			tty := "/dev/" + f[1]
			if shell.ValidTTY(tty) {
				return tty
			}
		}
		next, err := strconv.Atoi(f[0])
		if err != nil || next == pid {
			break
		}
		pid = next
	}
	return ""
}

// resolveCallerTTY finds the user's visible outer terminal TTY. When invoked
// inside agentctl's private agentsterm tmux, it resolves the outer attached
// client TTY (or "" if the agent is detached).
func resolveCallerTTY() string {
	if host.IsAgentstermTMUX(os.Getenv("TMUX")) || os.Getenv("AGENTSTERM_ID") != "" {
		return host.AgentstermClientTTY(context.Background(), os.Getenv("AGENTSTERM_ID"))
	}
	if t := ownTTY(); t != "" {
		return t
	}
	return ancestorTTY()
}

// triggerCmd handles `ctx trigger`, opening or updating the sidebar without
// stealing focus from the agent.
func triggerCmd(args []string, cfg config.Config) error {
	if os.Getenv("CTX_NO_AUTO") != "" {
		return nil
	}
	fs := flag.NewFlagSet("ctx trigger", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var (
		dir    = fs.String("dir", "", "project directory")
		tty    = fs.String("tty", "", "target terminal device")
		cmdStr = fs.String("cmd", "", "shell command line from preexec")
		source = fs.String("source", "", "trigger source (claude, agy, codex, opencode, agentctl)")
	)
	if err := fs.Parse(args); err != nil {
		return nil
	}

	src := *source
	if *cmdStr != "" {
		detected, ok := hooks.ShouldTrigger(*cmdStr)
		if !ok {
			return nil
		}
		if src == "" {
			src = detected
		}
	}

	targetDir := strings.TrimSpace(*dir)
	if targetDir == "" {
		targetDir, _ = os.Getwd()
	}

	targetTTY := strings.TrimSpace(*tty)
	if targetTTY != "" && !strings.HasPrefix(targetTTY, "/dev/") {
		targetTTY = "/dev/" + targetTTY
	}
	if !shell.ValidTTY(targetTTY) {
		targetTTY = resolveCallerTTY()
	}

	if src == "codex" || src == "opencode" {
		if d := folder(targetDir, hooks.FolderArg(*cmdStr)); d != "" {
			targetDir = d
		}
	}

	// For agentctl commands, try to resolve the attached/target agent's folder.
	if src == "agentctl" && *cmdStr != "" {
		sub, arg := hooks.AgentctlArg(*cmdStr)
		switch sub {
		case "new", "h", "her", "hermes", "team":
			if d := folder(targetDir, arg); d != "" {
				targetDir = d
			}
		case "attach", "resume", "restore":
			if resolved := host.AgentCwdByQuery(arg); resolved != "" {
				targetDir = resolved
			} else if targetTTY != "" {
				// Wait briefly for agentctl to attach its tmux client on this TTY.
				time.Sleep(350 * time.Millisecond)
				if resolved := host.AgentstermCwd(context.Background(), targetTTY); resolved != "" {
					targetDir = resolved
				}
			}
		}
	}

	ctx := context.Background()
	if targetTTY == "" && host.IsAgentstermTMUX(os.Getenv("TMUX")) {
		// Detached agentctl agent: do not open a sidebar anywhere.
		return nil
	}
	if targetTTY == "" {
		// Shared-server agy hook has no controlling TTY: find the matching Ghostty terminal.
		targetTTY = host.FindGhosttyTTY(ctx, targetDir)
	}
	if !shell.ValidTTY(targetTTY) {
		return nil
	}

	hostName := host.Detect(os.Getenv)
	if hostName == "" {
		// Inside a shared-server hook where TERM_PROGRAM may not be set, try Ghostty if installed.
		if _, err := os.Stat("/Applications/Ghostty.app"); err == nil {
			hostName = host.Ghostty
		}
	}
	if hostName == "" {
		return nil
	}

	self, err := os.Executable()
	if err != nil {
		return nil
	}
	adapter, err := host.New(host.Config{
		Host: hostName, Pair: os.Getenv("CMUX_SURFACE_ID"), PairTTY: targetTTY,
		Workspace: os.Getenv("CMUX_WORKSPACE_ID"),
	})
	if err != nil {
		return nil
	}
	env := ownEnv()
	if os.Getenv("REAL_HOME") == "" {
		env = append(env, "REAL_HOME="+config.HomeDir())
	}
	_, _ = adapter.Open(ctx, host.OpenRequest{
		TTY:     targetTTY,
		Cwd:     targetDir,
		Width:   cfg.Width,
		Env:     env,
		Argv:    []string{self, "view"},
		NoFocus: true,
		Source:  src,
	})
	return nil
}

// folder returns the folder that a word on a command line means, or "" when
// there is no such folder.
func folder(base, arg string) string {
	switch {
	case arg == "":
		return ""
	case arg == "~" || strings.HasPrefix(arg, "~/"):
		arg = filepath.Join(config.HomeDir(), strings.TrimPrefix(arg, "~"))
	case !filepath.IsAbs(arg):
		arg = filepath.Join(base, arg)
	}
	if st, err := os.Stat(arg); err != nil || !st.IsDir() {
		return ""
	}
	return arg
}

// hooksCmd implements `ctx hooks [install|uninstall|status]`.
func hooksCmd(args []string, out io.Writer) error {
	action := "status"
	if len(args) > 0 {
		action = args[0]
	}
	home := config.HomeDir()
	switch action {
	case "install":
		ctxBin := filepath.Join(home, ".local", "bin", "ctx")
		if _, err := os.Stat(ctxBin); err != nil {
			if self, err := os.Executable(); err == nil {
				ctxBin = self
			}
		}
		res, err := hooks.Install(home, ctxBin)
		if err != nil {
			return err
		}
		for _, r := range res {
			fmt.Fprintf(out, "installed  %-26s  %s\n", r.Name, r.Path)
		}
		fmt.Fprintln(out, "\nOpen a new shell tab (or run `source ~/.zshrc`) to activate zsh auto-open.")
		fmt.Fprintln(out, "Set CTX_NO_AUTO=1 to pause auto-open, or run `ctx hooks uninstall` to remove.")
		return nil

	case "uninstall", "remove":
		res, err := hooks.Uninstall(home)
		if err != nil {
			return err
		}
		for _, r := range res {
			fmt.Fprintf(out, "removed    %-26s  %s\n", r.Name, r.Path)
		}
		return nil

	case "status":
		for _, r := range hooks.Status(home) {
			state := "not installed"
			if r.Installed {
				state = "installed"
			}
			fmt.Fprintf(out, "%-14s %-26s  %s\n", state, r.Name, r.Path)
		}
		return nil

	default:
		return errors.New("usage: ctx hooks [install|uninstall|status]")
	}
}
