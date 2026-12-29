package host

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"context-render/internal/shared"
	"context-render/internal/shell"
)

type call struct {
	stdin, name string
	args        []string
}

// fake records every command and never runs one.
type fake struct {
	calls []call
	reply func(c call) (string, error)
}

func (f *fake) Run(_ context.Context, stdin, name string, args ...string) (string, error) {
	c := call{stdin, name, args}
	f.calls = append(f.calls, c)
	if f.reply != nil {
		return f.reply(c)
	}
	return "", nil
}

func (f *fake) Start(name string, args ...string) error {
	f.calls = append(f.calls, call{name: name, args: args})
	return nil
}

const (
	tty  = "/dev/ttys001"
	nine = "/r/it's $(x) `y`"
)

func idle(context.Context, string) shell.State {
	return shell.State{Idle: true, Shell: "zsh", Leader: 7}
}
func busy(context.Context, string) shell.State {
	return shell.State{Reason: "a command is running there", Leader: 7}
}

func ghosttyFake() *fake {
	return &fake{reply: func(c call) (string, error) {
		switch c.stdin {
		case scriptPane:
			return tty + "\x1f/r/a", nil
		case scriptList:
			return "w1\x1ftab1\x1fP\x1f" + tty + "\x1ew1\x1ftab1\x1fS\x1f/dev/ttys002\x1ew2\x1ftab9\x1fZ\x1f/dev/ttys009\x1e", nil
		}
		return "", nil
	}}
}

// sent reports whether anything was typed into a terminal by any host.
func sent(f *fake) bool {
	for _, c := range f.calls {
		if c.stdin == scriptType || (len(c.args) > 0 && (c.args[0] == "send-keys" || c.args[0] == "send" || c.args[0] == "send-key")) {
			return true
		}
		if strings.Contains(c.stdin, "send key") || strings.Contains(c.stdin, "input text") {
			return true
		}
	}
	return false
}

func session(t *testing.T, name string, f *fake, check func(context.Context, string) shell.State) *Session {
	t.Helper()
	pair := map[string]string{Tmux: "%1", Ghostty: "P", Cmux: "surface:1"}[name]
	a, err := New(Config{Host: name, Pair: pair, PairTTY: tty, Self: "surface:2", Workspace: "ws", Run: f})
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := a.(*cmux); ok {
		c.bin, c.stateDir = "cmux", t.TempDir()
		c.cwd = func(context.Context, string) string { return "/r/a" }
	}
	return &Session{Adapter: a, TTY: tty, Leader: 7, Check: check}
}

func fakeFor(name string) *fake {
	switch name {
	case Ghostty:
		return ghosttyFake()
	case Tmux:
		return &fake{reply: func(c call) (string, error) {
			if c.args[0] == "display-message" {
				return "%1|" + tty + "|0|0|0|1|/r/a", nil
			}
			return "", nil
		}}
	}
	return &fake{}
}

func TestGoToIdleShellTypes(t *testing.T) {
	want := `cd -- '/r/it'\''s $(x) ` + "`y`'"
	for _, name := range []string{Ghostty, Tmux, Cmux} {
		f := fakeFor(name)
		msg, err := session(t, name, f, idle).GoTo(context.Background(), nine)
		if err != nil || msg != "moved the shell" {
			t.Fatalf("%s: %q %v", name, msg, err)
		}
		var typed []string
		for _, c := range f.calls {
			switch {
			case c.stdin == scriptType:
				if !slices.Equal(c.args, []string{"-", "P", want}) {
					t.Errorf("ghostty args %q", c.args)
				}
				typed = append(typed, "ok")
			case c.args[0] == "send-keys":
				if c.args[2] != "%1" {
					t.Errorf("tmux typed into %q", c.args[2])
				}
				typed = append(typed, c.args[len(c.args)-1])
			case c.args[0] == "send-key":
				typed = append(typed, c.args[len(c.args)-1])
			case c.args[0] == "send":
				if !slices.Contains(c.args, "--paste") || !slices.Contains(c.args, "surface:1") {
					t.Errorf("cmux send %q", c.args)
				}
				typed = append(typed, c.args[len(c.args)-1])
			}
			if strings.Contains(c.stdin, "/r/") {
				t.Errorf("%s: a path was spliced into script text", name)
			}
		}
		wantSteps := map[string][]string{Ghostty: {"ok"}, Tmux: {"C-c", want, "Enter"}, Cmux: {"ctrl+c", want, "enter"}}[name]
		if !slices.Equal(typed, wantSteps) {
			t.Errorf("%s typed %q", name, typed)
		}
	}
}

// Anything but a verified idle shell gets nothing typed, and a new tab instead.
func TestGoToNeverTypesOtherwise(t *testing.T) {
	cases := map[string]func(s *Session){
		"busy":        func(s *Session) { s.Check = busy },
		"other tty":   func(s *Session) { s.TTY = "/dev/ttys055" },
		"tty reused":  func(s *Session) { s.Leader = 1234 },
		"unknown tty": func(s *Session) { s.TTY = "" },
	}
	for _, name := range []string{Ghostty, Tmux, Cmux} {
		for label, breakIt := range cases {
			if name == Cmux && label == "other tty" || name == Cmux && label == "unknown tty" {
				continue // cmux's tty is the recorded one; see TestCmuxGone
			}
			f := fakeFor(name)
			s := session(t, name, f, idle)
			breakIt(s)
			msg, err := s.GoTo(context.Background(), "/r/b")
			if err != nil || !strings.HasSuffix(msg, "opened a new tab") {
				t.Errorf("%s/%s: %q %v", name, label, msg, err)
			}
			if sent(f) {
				t.Errorf("%s/%s: something was typed", name, label)
			}
		}
	}
}

func TestGoToUnreachableAndUnsafe(t *testing.T) {
	gone := &fake{reply: func(c call) (string, error) {
		if c.stdin == scriptPane || c.args[0] == "display-message" || c.args[0] == "read-screen" {
			return "", errors.New("gone")
		}
		return "", nil
	}}
	for _, name := range []string{Ghostty, Tmux, Cmux} {
		gone.calls = nil
		if _, err := session(t, name, gone, idle).GoTo(context.Background(), "/r/b"); err != nil || sent(gone) {
			t.Errorf("%s: gone terminal: err %v typed %v", name, err, sent(gone))
		}
		f := fakeFor(name)
		if _, err := session(t, name, f, idle).GoTo(context.Background(), "/r/a\nrm -rf x"); err == nil || len(f.calls) != 0 {
			t.Errorf("%s: control characters: err %v calls %d", name, err, len(f.calls))
		}
	}
}

func TestTmuxBlockedPane(t *testing.T) {
	for _, info := range []string{"%1|" + tty + "|1|0|0|1|/r", "%1|" + tty + "|0|1|0|1|/r", "%1|" + tty + "|0|0|1|1|/r", "%9|" + tty + "|0|0|0|1|/r", ""} {
		f := &fake{reply: func(c call) (string, error) {
			if c.args[0] == "display-message" {
				return info, nil
			}
			return "", nil
		}}
		if _, err := session(t, Tmux, f, idle).GoTo(context.Background(), "/r/b"); err != nil || sent(f) {
			t.Errorf("%q: err %v typed %v", info, err, sent(f))
		}
	}
}

func TestTmuxEscapesFolderNames(t *testing.T) {
	f := &fake{}
	s := session(t, Tmux, f, idle)
	s.NewTab(context.Background(), "/r/#(touch x);", nil)
	args := f.calls[len(f.calls)-1].args
	if got := args[len(args)-1]; got != `/r/##(touch x)\;` {
		t.Fatalf("got %q", got)
	}
}

var req = OpenRequest{TTY: tty, Cwd: "/r/my dir", Width: 42, Argv: []string{"/bin x/ctx", "view"}, Env: []string{"PATH=/a b"}}

func TestOpen(t *testing.T) {
	none := func(context.Context, string) bool { return false }
	f := ghosttyFake()
	g := &ghostty{run: f, sidebar: none}
	if existed, err := g.Open(context.Background(), req); err != nil || existed {
		t.Fatal(existed, err)
	}
	last := f.calls[len(f.calls)-1]
	want := []string{"-", "P", `'/bin x/ctx' 'view' '--host' 'ghostty' '--pair' 'P' '--pair-tty' '/dev/ttys001' '--own-pane' '--fit'`, "/r/my dir", "PATH=/a b"}
	if last.stdin != scriptOpen || !slices.Equal(last.args, want) {
		t.Errorf("open args %q", last.args)
	}

	// This tab already has a sidebar: focus it, create nothing.
	f = ghosttyFake()
	g = &ghostty{run: f, sidebar: func(_ context.Context, t string) bool { return t == "/dev/ttys002" || t == "/dev/ttys009" }}
	existed, err := g.Open(context.Background(), req)
	last = f.calls[len(f.calls)-1]
	if err != nil || !existed || last.stdin != scriptFocus || last.args[1] != "S" || len(f.calls) != 2 {
		t.Errorf("existing: %v %v %q", existed, err, last.args)
	}

	// Unknown terminal: nothing is created.
	f = ghosttyFake()
	g = &ghostty{run: f, sidebar: none}
	if _, err := g.Open(context.Background(), OpenRequest{TTY: "/dev/ttys999"}); err == nil || len(f.calls) != 1 {
		t.Error("opened next to an unknown terminal")
	}

	tf := &fake{reply: func(c call) (string, error) {
		if c.args[0] == "list-panes" {
			return "%3|" + tty, nil
		}
		return "", nil
	}}
	tm := &tmux{run: tf, sidebar: none}
	if _, err := tm.Open(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(tf.calls[len(tf.calls)-1].args, "|")
	if !strings.HasPrefix(got, "split-window|-h|-b|-d|-l|42|-t|%3|-c|/r/my dir|-e|PATH=/a b|--|/bin x/ctx|view|--host|tmux|--pair|%3|") {
		t.Errorf("tmux split %q", got)
	}

	cf := &fake{}
	cm := &cmux{run: cf, bin: "cmux", pair: "surface:1", workspace: "ws", stateDir: t.TempDir(), sidebar: none}
	if _, err := cm.Open(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	args := cf.calls[0].args
	if !slices.Equal(args[:8], []string{"new-split", "left", "--surface", "surface:1", "--workspace", "ws", "--focus", "false"}) ||
		!strings.HasPrefix(args[9], `'env' 'PATH=/a b' '/bin x/ctx' 'view' '--host' 'cmux'`) {
		t.Errorf("cmux split %q", args)
	}
	// A registered, running sidebar is focused instead.
	cm.self = "surface:2"
	cm.Register("/dev/ttys002")
	cm.sidebar = func(context.Context, string) bool { return true }
	cf.calls = nil
	if existed, _ := cm.Open(context.Background(), req); !existed || cf.calls[0].args[0] != "focus-panel" || len(cf.calls) != 1 {
		t.Errorf("cmux existing: %v", cf.calls)
	}
}

// Resizing and closing act on the sidebar's own terminal only.
func TestGhosttyResizeAndClose(t *testing.T) {
	f := ghosttyFake()
	g := &ghostty{run: f, pair: "P", selfTTY: "/dev/ttys002"}
	g.Resize(context.Background(), 30)
	g.Resize(context.Background(), -4)
	g.CloseSelf()
	var got []string
	for _, c := range f.calls {
		if c.stdin == scriptResize {
			got = append(got, c.args[1]+" "+c.args[2])
		}
	}
	if !slices.Equal(got, []string{"S resize_split:left,30", "S resize_split:right,4"}) {
		t.Errorf("resize %q", got)
	}
	if last := f.calls[len(f.calls)-1]; last.args[len(last.args)-1] != "S" {
		t.Errorf("close %q", last.args)
	}
	// Never the paired terminal, even if the ttys are confused.
	g = &ghostty{run: ghosttyFake(), pair: "P", selfTTY: tty}
	if err := g.Resize(context.Background(), 3); err == nil {
		t.Error("resized the paired terminal")
	}
}

func TestDetect(t *testing.T) {
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			if i := slices.Index(kv, k); i >= 0 {
				return kv[i+1]
			}
			return ""
		}
	}
	for want, get := range map[string]func(string) string{
		Tmux:    env("TMUX", "x", "CMUX_SURFACE_ID", "s", "TERM_PROGRAM", "ghostty"),
		Cmux:    env("CMUX_SURFACE_ID", "s", "TERM_PROGRAM", "ghostty"),
		Ghostty: env("TERM_PROGRAM", "ghostty"),
		"":      env("TERM_PROGRAM", "Apple_Terminal"),
	} {
		if got := Detect(get); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestSidebarCommandLine(t *testing.T) {
	// Ghostty starts commands through `exec -l`, which puts "-" before argv[0].
	for line, want := range map[string]bool{
		"-/Users/a b/.local/bin/ctx view --host ghostty": true, "ctx view": true, "/x/ctx view": true,
		"ctx list": false, "/x/notctx view": false, "vim ctx view.go": false,
	} {
		if got := sidebarArgs.MatchString(line); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
}

func TestAgentstermSkippedByDetect(t *testing.T) {
	env := func(kv ...string) func(string) string {
		return func(k string) string {
			if i := slices.Index(kv, k); i >= 0 {
				return kv[i+1]
			}
			return ""
		}
	}
	// Inside agentctl's private agentsterm tmux inside Ghostty, Ghostty wins so
	// agentsterm panes are never split.
	if got := Detect(env("TMUX", "/private/tmp/tmux-501/agentsterm,123,0", "TERM_PROGRAM", "ghostty")); got != Ghostty {
		t.Errorf("agentsterm inside ghostty: got %q want %q", got, Ghostty)
	}
	// Normal user tmux still wins over Ghostty.
	if got := Detect(env("TMUX", "/private/tmp/tmux-501/default,123,0", "TERM_PROGRAM", "ghostty")); got != Tmux {
		t.Errorf("user tmux: got %q want %q", got, Tmux)
	}
}

// A hook may fire in a tab the user is not looking at. Opening then goes through
// the script that checks for that, never through the one that takes focus.
func TestNoFocusOpenChecksTheTabInUse(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	f := ghosttyFake()
	g := &ghostty{run: f, sidebar: func(context.Context, string) bool { return false }}
	r := req
	r.NoFocus = true
	if existed, err := g.Open(context.Background(), r); err != nil || existed {
		t.Fatalf("existed=%v err=%v", existed, err)
	}
	if last := f.calls[len(f.calls)-1]; last.stdin != scriptAutoOpen || last.args[1] != "P" {
		t.Errorf("last script %q", last.args)
	}
	for _, c := range f.calls {
		if c.stdin == scriptOpen || c.stdin == scriptFocus {
			t.Error("a hook used a script that takes focus")
		}
	}
	split := strings.Index(scriptAutoOpen, "split src")
	for _, guard := range []string{"if not frontmost then return", "is not (id of src) then return"} {
		if i := strings.Index(scriptAutoOpen, guard); i < 0 || i > split {
			t.Errorf("%q must come before the split", guard)
		}
	}
}

func TestNoFocusSignalsInsteadOfFocusing(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir()) // not the folder that real sidebars watch
	f := ghosttyFake()
	g := &ghostty{run: f, sidebar: func(_ context.Context, t string) bool { return t == "/dev/ttys002" }}
	nfReq := req
	nfReq.NoFocus = true
	nfReq.Source = "claude"
	existed, err := g.Open(context.Background(), nfReq)
	if err != nil || !existed {
		t.Fatalf("NoFocus existing: existed=%v err=%v", existed, err)
	}
	// Must only call scriptList, never scriptFocus (focus stays in claude/agy/agentctl).
	if len(f.calls) != 1 || f.calls[0].stdin != scriptList {
		t.Errorf("NoFocus called unexpected scripts: %+v", f.calls)
	}
}

func TestHiddenTab(t *testing.T) {
	old := shared.Dir
	defer func() { shared.Dir = old }()
	for out, want := range map[string]bool{"nobody\n": true, "/dev/ttys090\n\n": true, "/dev/ttys090\n" + tty + "\n\n": false} {
		dir := t.TempDir() // forgets the last answer
		shared.Dir = func() string { return dir }
		f := &fake{reply: func(call) (string, error) { return out, nil }}
		s := session(t, Ghostty, f, idle)
		s.Adapter.(*ghostty).cwd = func(string) string { return "/r/a" }
		for range 3 {
			dir, hidden, err := s.Look(context.Background())
			if dir != "/r/a" || hidden != want || err != nil {
				t.Errorf("Ghostty %q: %q hidden %v err %v", out, dir, hidden, err)
			}
		}
		if len(f.calls) != 1 {
			t.Errorf("Ghostty was asked %d times", len(f.calls))
		}
	}
	for flag, want := range map[string]bool{"0": true, "1": false} {
		f := &fake{reply: func(call) (string, error) { return "%1|" + tty + "|0|0|0|" + flag + "|/r/a", nil }}
		dir, hidden, err := session(t, Tmux, f, idle).Look(context.Background())
		if dir != "/r/a" || hidden != want || err != nil {
			t.Errorf("tmux %q: %q hidden %v err %v", flag, dir, hidden, err)
		}
	}
}

func TestOpenWindow(t *testing.T) {
	f := &fake{}
	if err := OpenWindow(context.Background(), f, "/r/my dir", []string{"/bin x/ctx", "view"}, []string{"A=b c"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"-", "/r/my dir", "'/bin x/ctx' 'view'", "A=b c"}
	if got := f.calls[0].args; !slices.Equal(got, want) || f.calls[0].stdin != scriptWindow {
		t.Errorf("args = %q, want %q", got, want)
	}
	if err := OpenWindow(context.Background(), f, "/r/a\nb", nil, nil); err == nil || len(f.calls) != 1 {
		t.Error("a folder name with a line break was passed on")
	}
}
