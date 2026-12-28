package host

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"context-render/internal/shell"
)

// private runs tmux against a throw-away server of its own.
type private struct{ socket string }

func (p private) Run(ctx context.Context, stdin, name string, args ...string) (string, error) {
	return ExecRunner{}.Run(ctx, stdin, name, append([]string{"-L", p.socket}, args...)...)
}
func (p private) Start(string, ...string) error { return nil }

// TestLiveGoTo drives real shells on real terminals.
func TestLiveGoTo(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	ctx := context.Background()
	p := private{fmt.Sprintf("ctxtest-go-%d", os.Getpid())}
	tm := func(args ...string) string {
		out, err := p.Run(ctx, "", "tmux", args...)
		if err != nil {
			t.Fatalf("tmux %v: %v", args, err)
		}
		return out
	}
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, ".zshrc"), []byte("PS1='%% '\n"), 0o644)
	root, _ := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(root, "-it's $(touch PWNED) `x` dir")
	os.Mkdir(dir, 0o755)

	for _, sh := range []string{"/bin/zsh -i", "/bin/bash -i"} {
		t.Run(sh, func(t *testing.T) {
			pane := tm("-f", "/dev/null", "new-session", "-d", "-P", "-F", "#{pane_id}", "-x", "200", "-y", "50",
				"-c", root, "env", "-i", "HOME="+home, "ZDOTDIR="+home, "TERM=xterm-256color", "PATH=/usr/bin:/bin",
				strings.Fields(sh)[0], "-i")
			socket := tm("display-message", "-p", "-t", pane, "#{socket_path}")
			defer os.Remove(socket)
			defer p.Run(ctx, "", "tmux", "kill-server")
			tty := tm("display-message", "-p", "-t", pane, "#{pane_tty}")
			waitFor := func(what string, ok func() bool) {
				for range 60 {
					if ok() {
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
				t.Fatalf("timed out waiting for %s: %+v\n%s", what, shell.Check(ctx, tty), tm("capture-pane", "-p", "-t", pane))
			}
			isIdle := func() bool { return shell.Check(ctx, tty).Idle }
			waitFor("the prompt", isIdle)
			a, _ := New(Config{Host: Tmux, Pair: pane, PairTTY: tty, Run: p})
			procs, _ := shell.Processes(ctx, tty)
			s := &Session{Adapter: a, TTY: tty, Leader: shell.Leader(procs), Check: shell.Check}

			// A half-typed line is discarded, not extended.
			tm("send-keys", "-t", pane, "-l", "echo half-typed '")
			tm("send-keys", "-t", pane, "Enter") // now at a continuation prompt
			tm("send-keys", "-t", pane, "-l", "more")
			waitFor("the continuation prompt", isIdle)
			msg, err := s.GoTo(ctx, dir)
			if err != nil || msg != "moved the shell" {
				t.Fatalf("idle: %q %v (%+v)", msg, err, shell.Check(ctx, tty))
			}
			waitFor("the folder change", func() bool { f, _ := s.Folder(ctx); return f == dir })
			if got := shell.Cwd(ctx, tty); got != dir {
				t.Errorf("Cwd by tty: %q", got)
			}
			waitFor("the prompt", isIdle)

			// Each of these leaves something other than an idle prompt.
			for _, running := range []string{"cat", "sleep 30", "read x", "read -s x", "while :; do :; done", "x=$(sleep 30)", "/bin/sh"} {
				tm("send-keys", "-t", pane, "-l", "clear; "+running)
				tm("send-keys", "-t", pane, "Enter")
				time.Sleep(400 * time.Millisecond)
				before := tm("capture-pane", "-p", "-t", pane)
				windows := tm("list-windows", "-a", "-F", "#{window_id}")
				msg, err := s.GoTo(ctx, root)
				if err != nil || !strings.HasSuffix(msg, "opened a new tab") {
					t.Errorf("%q: %q %v", running, msg, err)
				}
				time.Sleep(200 * time.Millisecond)
				if after := tm("capture-pane", "-p", "-t", pane); after != before {
					t.Errorf("%q: the pane changed:\n%s", running, after)
				}
				for _, w := range strings.Fields(tm("list-windows", "-a", "-F", "#{window_id}")) {
					if !strings.Contains(windows, w) {
						tm("kill-window", "-t", w)
					}
				}
				tm("select-pane", "-t", pane)
				tm("send-keys", "-t", pane, "C-c")
				if running == "/bin/sh" {
					tm("send-keys", "-t", pane, "C-d")
				}
				waitFor("the prompt after "+running, isIdle)
			}

			// tmux expands formats in a start folder; the name must stay literal.
			trap := filepath.Join(root, "#(touch PWNED) #{pane_id};")
			os.MkdirAll(trap, 0o755)
			if err := a.NewTab(ctx, trap, nil); err != nil {
				t.Fatal(err)
			}
			time.Sleep(500 * time.Millisecond)
			if got := tm("list-panes", "-a", "-F", "#{pane_current_path}"); !strings.Contains(got, trap) {
				t.Errorf("new tab is not in %q: %q", trap, got)
			}
		})
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(root, "PWNED")); err == nil {
		t.Error("a folder name was executed")
	}
}
