package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"context-render/internal/shell"
	"context-render/internal/system"
)

type cmux struct {
	run       Runner
	bin       string
	workspace string // the tab the pair lives in
	pair      string // paired surface id
	pairTTY   string
	self      string // sidebar surface id
	stateDir  string
	sidebar   func(context.Context, string) bool
	cwd       func(context.Context, string) string
}

// CmuxCLI finds the cmux command, which is not necessarily on PATH.
func CmuxCLI() string {
	if p, err := exec.LookPath("cmux"); err == nil {
		return p
	}
	return "/Applications/cmux.app/Contents/Resources/bin/cmux"
}

func (c *cmux) cmd(ctx context.Context, args ...string) (string, error) {
	return c.run.Run(ctx, "", c.bin, args...)
}

func (c *cmux) target(surface string) []string {
	args := []string{"--surface", surface}
	if c.workspace != "" {
		args = append(args, "--workspace", c.workspace)
	}
	return args
}

var unsafeFile = regexp.MustCompile(`[^A-Za-z0-9-]`)

// stateFile records which surface holds the sidebar of a workspace.
func (c *cmux) stateFile() string {
	return filepath.Join(c.stateDir, "ctx-sidebar-"+unsafeFile.ReplaceAllString(c.workspace, "_"))
}

// Register notes this sidebar, so that a second `ctx` can focus it.
func (c *cmux) Register(tty string) error {
	if c.self == "" {
		return nil
	}
	_ = os.Remove(c.stateFile())
	return os.WriteFile(c.stateFile(), []byte(c.self+"\n"+tty), 0o600)
}

func (c *cmux) Open(ctx context.Context, req OpenRequest) (bool, error) {
	if c.pair == "" {
		return false, errors.New("CMUX_SURFACE_ID is not set")
	}
	if data, err := os.ReadFile(c.stateFile()); err == nil {
		id, tty, _ := strings.Cut(string(data), "\n")
		if id != c.pair && c.sidebar(ctx, tty) {
			if req.NoFocus {
				_ = WriteSignal(req.TTY, req.Cwd, req.Source)
				return true, nil
			}
			args := []string{"focus-panel", "--panel", id}
			if c.workspace != "" {
				args = append(args, "--workspace", c.workspace)
			}
			if _, err := c.cmd(ctx, args...); err == nil {
				return true, nil
			}
		}
	}
	if req.NoFocus && !TryLockOpen(req.TTY, 2*time.Second) {
		_ = WriteSignal(req.TTY, req.Cwd, req.Source)
		return true, nil
	}
	args := append([]string{"new-split", "left"}, c.target(c.pair)...)
	args = append(args, "--focus", "false", "--command",
		shellJoin(append(append([]string{"env"}, req.Env...), pairArgv(req, Cmux, c.pair, "--fit")...)))
	if _, err := c.cmd(ctx, args...); err != nil {
		return false, fmt.Errorf("cmux split failed: %w", err)
	}
	return false, nil
}

func (c *cmux) Pane(ctx context.Context) (Pane, error) {
	// cmux does not report a surface's tty or folder here, so both come from the
	// terminal device recorded at pairing. read-screen proves the surface exists.
	if _, err := c.cmd(ctx, append(append([]string{"read-screen"}, c.target(c.pair)...), "--lines", "1")...); err != nil {
		return Pane{}, err
	}
	return Pane{TTY: c.pairTTY, Cwd: c.cwd(ctx, c.pairTTY)}, nil
}

func (c *cmux) Type(ctx context.Context, line string) error {
	steps := [][]string{
		append(append([]string{"send-key"}, c.target(c.pair)...), "ctrl+c"),
		// --paste: plain `send` would turn a literal \n in a path into enter.
		append(append([]string{"send"}, c.target(c.pair)...), "--paste", "--", line),
		append(append([]string{"send-key"}, c.target(c.pair)...), "enter"),
	}
	for _, s := range steps {
		if _, err := c.cmd(ctx, s...); err != nil {
			return err
		}
	}
	return nil
}

func (c *cmux) NewTab(ctx context.Context, dir string, argv []string) error {
	args := []string{"new-workspace", "--cwd", dir, "--focus", "true"}
	if len(argv) > 0 {
		args = append(args, "--command", shellJoin(argv))
	}
	_, err := c.cmd(ctx, args...)
	return err
}

// paneOf returns the pane that holds a surface.
func (c *cmux) paneOf(ctx context.Context, surface string) (string, error) {
	out, err := c.cmd(ctx, append([]string{"identify"}, c.target(surface)...)...)
	if err != nil {
		return "", err
	}
	var id struct {
		Caller struct {
			PaneRef string `json:"pane_ref"`
			PaneID  string `json:"pane_id"`
		} `json:"caller"`
	}
	if err := json.Unmarshal([]byte(out), &id); err != nil {
		return "", err
	}
	if id.Caller.PaneID != "" {
		return id.Caller.PaneID, nil
	}
	if id.Caller.PaneRef != "" {
		return id.Caller.PaneRef, nil
	}
	return "", errors.New("cmux did not name the pane")
}

func (c *cmux) Resize(ctx context.Context, shrink int) error {
	if shrink == 0 || c.self == "" {
		return nil
	}
	flag, n := "-L", shrink
	if shrink < 0 {
		flag, n = "-R", -shrink
	}
	resize := func(surface string) error {
		pane, err := c.paneOf(ctx, surface)
		if err != nil {
			return err
		}
		args := []string{"resize-pane", "--pane", pane}
		if c.workspace != "" {
			args = append(args, "--workspace", c.workspace)
		}
		_, err = c.cmd(ctx, append(args, flag, "--amount", strconv.Itoa(n))...)
		return err
	}
	// If the sidebar has no border on that side, move the pair's instead.
	if err := resize(c.self); err != nil {
		return resize(c.pair)
	}
	return nil
}

func (c *cmux) CloseSelf() error {
	if c.self == "" {
		return nil
	}
	_ = os.Remove(c.stateFile())
	return c.run.Start(c.bin, append(append([]string{"close-surface"}, c.target(c.self)...), "--force")...)
}

// Config says which terminals an adapter is about.
type Config struct {
	Host      string
	Pair      string // paired terminal id; empty when opening
	PairTTY   string
	SelfTTY   string // the sidebar's own terminal, when it is the sidebar
	Workspace string // cmux only
	Self      string // cmux only: the sidebar's surface id
	Run       Runner
}

// New builds the adapter for a host.
func New(c Config) (Adapter, error) {
	if c.Run == nil {
		c.Run = ExecRunner{}
	}
	switch c.Host {
	case Tmux:
		return &tmux{run: c.Run, pair: c.Pair, sidebar: RunsSidebar}, nil
	case Ghostty:
		return &ghostty{run: c.Run, pair: c.Pair, selfTTY: c.SelfTTY, sidebar: RunsSidebar, cwd: system.ShellCwd}, nil
	case Cmux:
		return &cmux{run: c.Run, bin: CmuxCLI(), workspace: c.Workspace, pair: c.Pair, pairTTY: c.PairTTY,
			self: c.Self, stateDir: os.TempDir(), sidebar: RunsSidebar, cwd: shell.Cwd}, nil
	}
	return nil, fmt.Errorf("unknown host %q", c.Host)
}
