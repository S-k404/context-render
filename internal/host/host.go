// Package host puts tmux, cmux and Ghostty behind one small interface.
//
// Every action is aimed at an explicit terminal id: the pair made when the
// sidebar was opened, or the sidebar's own pane. Nothing ever acts on
// "whatever is focused".
package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"

	"context-render/internal/shell"
)

const (
	Tmux    = "tmux"
	Cmux    = "cmux"
	Ghostty = "ghostty"
)

// Detect names the terminal host, or "". User tmux wins because it is the
// innermost layer (agentctl's private agentsterm tmux is skipped so its agent
// panes are never split); cmux comes before Ghostty because it also reports
// TERM_PROGRAM=ghostty.
func Detect(getenv func(string) string) string {
	switch {
	case getenv("TMUX") != "" && !IsAgentstermTMUX(getenv("TMUX")):
		return Tmux
	case getenv("CMUX_SURFACE_ID") != "" || getenv("CMUX_WORKSPACE_ID") != "":
		return Cmux
	case getenv("TERM_PROGRAM") == "ghostty":
		return Ghostty
	}
	return ""
}

// Pane is what a host knows about the paired terminal right now.
type Pane struct {
	TTY     string
	Cwd     string
	Blocked string // why typing is not allowed regardless of what runs there
	Hidden  bool   // its tab is known not to be on screen
}

// OpenRequest describes the sidebar to create.
type OpenRequest struct {
	TTY     string   // terminal that `ctx` was typed in
	Cwd     string   // its folder
	Width   int      // wanted columns
	Argv    []string // `ctx view ...` without the pairing flags
	Env     []string // KEY=VALUE pairs to hand to the sidebar
	NoFocus bool     // opened by a hook, not by the user: never move the keyboard or switch tabs
	Source  string   // optional trigger source label (claude, agy, agentctl)
}

// Adapter is one terminal host.
type Adapter interface {
	// Open makes the sidebar left of the terminal on req.TTY and leaves the
	// keyboard there, or focuses the sidebar that this tab already has.
	Open(ctx context.Context, req OpenRequest) (existed bool, err error)
	// Pane reads the paired terminal.
	Pane(ctx context.Context) (Pane, error)
	// Type clears the paired shell's line, types line and presses enter.
	// Only Session.GoTo may call it.
	Type(ctx context.Context, line string) error
	// NewTab opens a tab in dir, running argv there if it is not empty.
	NewTab(ctx context.Context, dir string, argv []string) error
	// Resize narrows (shrink > 0) or widens the sidebar's own pane by an amount
	// in the host's units.
	Resize(ctx context.Context, shrink int) error
	// CloseSelf closes the sidebar's own pane as the program exits.
	CloseSelf() error
}

// Runner starts external commands, so that tests can record them instead.
type Runner interface {
	Run(ctx context.Context, stdin, name string, args ...string) (string, error)
	// Start launches a command that outlives this process.
	Start(name string, args ...string) error
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(errOut.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func (ExecRunner) Start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// sidebarArgs matches the command line of a running sidebar.
var sidebarArgs = regexp.MustCompile(`(^|/)ctx view( |$)`)

// RunsSidebar reports whether a sidebar is in the foreground of a terminal.
func RunsSidebar(ctx context.Context, tty string) bool {
	procs, err := shell.Processes(ctx, tty)
	if err != nil {
		return false
	}
	for _, p := range procs {
		if p.PGID == p.TPGID && p.Name == "ctx" && sidebarArgs.MatchString(strings.Join(p.Args, " ")) {
			return true
		}
	}
	return false
}

// pairArgv adds the pairing flags to the sidebar's command line.
func pairArgv(req OpenRequest, host, id string, extra ...string) []string {
	argv := append([]string{}, req.Argv...)
	argv = append(argv, "--host", host, "--pair", id, "--pair-tty", req.TTY, "--own-pane")
	return append(argv, extra...)
}

func shellJoin(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = shell.POSIXQuote(a)
	}
	return strings.Join(q, " ")
}

var errNotPaired = errors.New("the paired terminal is gone")

// Session is a sidebar's pairing with one terminal.
type Session struct {
	Adapter
	TTY    string
	Leader int // first process of the paired terminal when the sidebar started
	// Check inspects a terminal; shell.Check outside tests.
	Check func(ctx context.Context, tty string) shell.State
}

// Folder returns the paired shell's working folder, following any agentctl
// (agentsterm) session attached on that terminal.
func (s *Session) Folder(ctx context.Context) (string, error) {
	dir, _, err := s.Look(ctx)
	return dir, err
}

// Look returns Folder and whether the pair's tab is known to be out of sight.
func (s *Session) Look(ctx context.Context) (dir string, hidden bool, err error) {
	var p Pane
	if g, ok := s.Adapter.(interface {
		Glance(context.Context, string) (Pane, error)
	}); ok {
		p, err = g.Glance(ctx, s.TTY)
	} else {
		p, err = s.Pane(ctx)
	}
	if err != nil {
		return "", false, err
	}
	if p.TTY != s.TTY {
		return "", false, errNotPaired
	}
	if dir := AgentstermCwd(ctx, s.TTY); dir != "" {
		return dir, p.Hidden, nil
	}
	return p.Cwd, p.Hidden, nil
}

// GoTo takes the paired shell to dir. It types only when an interactive shell
// is verifiably idle there, checked immediately before typing. In every other
// case it opens a new tab and types nothing.
func (s *Session) GoTo(ctx context.Context, dir string) (string, error) {
	if err := shell.CheckPath(dir); err != nil {
		return "", err
	}
	reason := ""
	switch p, err := s.Pane(ctx); {
	case err != nil:
		reason = "paired terminal not reachable"
	case p.TTY == "" || p.TTY != s.TTY:
		reason = "paired terminal changed"
	case p.Blocked != "":
		reason = p.Blocked
	default:
		st := s.Check(ctx, s.TTY)
		switch {
		case s.Leader != 0 && st.Leader != s.Leader:
			reason = "paired terminal changed"
		case !st.Idle:
			reason = st.Reason
		default:
			line, err := shell.CDLine(st.Shell, dir)
			if err != nil {
				return "", err
			}
			if err := s.Type(ctx, line); err != nil {
				return "", err
			}
			return "moved the shell", nil
		}
	}
	if err := s.NewTab(ctx, dir, nil); err != nil {
		return "", fmt.Errorf("%s; new tab failed: %w", reason, err)
	}
	return reason + ": opened a new tab", nil
}
