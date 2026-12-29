package host

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type tmux struct {
	run     Runner
	pair    string // paired pane id, %N
	sidebar func(context.Context, string) bool
}

func (t *tmux) cmd(ctx context.Context, args ...string) (string, error) {
	return t.run.Run(ctx, "", "tmux", args...)
}

// arg stops tmux from reading a trailing ";" as a command separator.
func arg(s string) string {
	if strings.HasSuffix(s, ";") {
		return s[:len(s)-1] + `\;`
	}
	return s
}

// startDir protects a folder name from format expansion: tmux expands -c, and
// "#(...)" in a format runs a shell command.
func startDir(dir string) string { return arg(strings.ReplaceAll(dir, "#", "##")) }

func paneList(out string) (ids, ttys []string) {
	for _, l := range strings.Split(out, "\n") {
		if id, tty, ok := strings.Cut(l, "|"); ok {
			ids, ttys = append(ids, id), append(ttys, tty)
		}
	}
	return
}

func (t *tmux) Open(ctx context.Context, req OpenRequest) (bool, error) {
	out, err := t.cmd(ctx, "list-panes", "-a", "-F", "#{pane_id}|#{pane_tty}")
	if err != nil {
		return false, err
	}
	src := ""
	ids, ttys := paneList(out)
	for i := range ids {
		if ttys[i] == req.TTY {
			src = ids[i]
		}
	}
	if src == "" {
		return false, fmt.Errorf("no tmux pane has %s", req.TTY)
	}
	if out, err = t.cmd(ctx, "list-panes", "-t", src, "-F", "#{pane_id}|#{pane_tty}"); err != nil {
		return false, err
	}
	ids, ttys = paneList(out)
	for i := range ids {
		if ids[i] != src && t.sidebar(ctx, ttys[i]) {
			if req.NoFocus {
				_ = WriteSignal(req.TTY, req.Cwd, req.Source)
				return true, nil
			}
			_, err := t.cmd(ctx, "select-pane", "-t", ids[i])
			return true, err
		}
	}
	if req.NoFocus && !TryLockOpen(req.TTY, 2*time.Second) {
		_ = WriteSignal(req.TTY, req.Cwd, req.Source)
		return true, nil
	}
	args := []string{"split-window", "-h", "-b", "-d", "-l", strconv.Itoa(req.Width), "-t", src, "-c", startDir(req.Cwd)}
	for _, e := range req.Env {
		args = append(args, "-e", arg(e))
	}
	args = append(args, "--")
	for _, a := range pairArgv(req, Tmux, src) {
		args = append(args, arg(a))
	}
	_, err = t.cmd(ctx, args...)
	return false, err
}

func (t *tmux) Pane(ctx context.Context) (Pane, error) {
	out, err := t.cmd(ctx, "display-message", "-p", "-t", t.pair,
		"#{pane_id}|#{pane_tty}|#{pane_in_mode}|#{pane_synchronized}|#{pane_dead}|#{&&:#{window_active},#{session_attached}}|#{pane_current_path}")
	if err != nil {
		return Pane{}, err
	}
	f := strings.SplitN(out, "|", 7)
	if len(f) != 7 || f[0] != t.pair {
		return Pane{}, errNotPaired
	}
	p := Pane{TTY: f[1], Cwd: f[6], Hidden: f[5] == "0"}
	switch {
	case f[2] != "0":
		p.Blocked = "the pane is in copy mode"
	case f[3] != "0":
		p.Blocked = "panes are synchronized"
	case f[4] != "0":
		p.Blocked = "the pane has exited"
	}
	return p, nil
}

func (t *tmux) Type(ctx context.Context, line string) error {
	for _, keys := range [][]string{{"C-c"}, {"-l", "--", arg(line)}, {"Enter"}} {
		if _, err := t.cmd(ctx, append([]string{"send-keys", "-t", t.pair}, keys...)...); err != nil {
			return err
		}
	}
	return nil
}

func (t *tmux) NewTab(ctx context.Context, dir string, argv []string) error {
	args := []string{"new-window"}
	// -t takes a window, not a pane. If the pair is gone, use the current session.
	if w, err := t.cmd(ctx, "display-message", "-p", "-t", t.pair, "#{window_id}"); err == nil && strings.HasPrefix(w, "@") {
		args = append(args, "-a", "-t", w)
	}
	args = append(args, "-c", startDir(dir))
	if len(argv) > 0 {
		args = append(args, "--")
		for _, a := range argv {
			args = append(args, arg(a))
		}
		// With a single argument tmux would hand it to a shell.
		if len(argv) == 1 {
			args[len(args)-1] = shellJoin(argv)
		}
	}
	_, err := t.cmd(ctx, args...)
	return err
}

// tmux panes are sized exactly when split and close when their program exits.
func (t *tmux) Resize(context.Context, int) error { return nil }
func (t *tmux) CloseSelf() error                  { return nil }
