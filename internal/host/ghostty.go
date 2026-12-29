package host

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"context-render/internal/shared"
	"context-render/internal/shell"
)

// All values reach AppleScript through argv. The scripts are constants: no path
// or id is ever spliced into script text.
const (
	osascript = "/usr/bin/osascript"

	scriptList = `on run argv
	set f to character id 31
	set r to character id 30
	set out to ""
	tell application "Ghostty"
		repeat with w in windows
			repeat with tb in tabs of w
				repeat with t in terminals of tb
					set out to out & (id of w) & f & (id of tb) & f & (id of t) & f & (tty of t) & r
				end repeat
			end repeat
		end repeat
	end tell
	return out
end run`

	scriptPane = `on run argv
	tell application "Ghostty"
		set t to terminal id (item 1 of argv)
		return (tty of t) & (character id 31) & (working directory of t)
	end tell
end run`

	// The terminals that are in view, one tab per window. This one is JavaScript:
	// it first asks macOS whether a Ghostty window can be seen at all, and leaves
	// Ghostty alone when all are on another space, hidden or fully covered.
	scriptShown = `ObjC.import("CoreGraphics")
function seen(windows) { // front to back
	const covers = (a, b) => a.X <= b.X && a.Y <= b.Y && a.X + a.Width >= b.X + b.Width && a.Y + a.Height >= b.Y + b.Height
	const mine = w => w.kCGWindowOwnerName === "Ghostty"
	const solid = w => w.kCGWindowLayer === 0 && w.kCGWindowAlpha === 1
	return windows.some((w, i) => mine(w) && w.kCGWindowBounds.Width > 200 && w.kCGWindowBounds.Height > 200 &&
		!windows.slice(0, i).some(o => !mine(o) && solid(o) && covers(o.kCGWindowBounds, w.kCGWindowBounds)))
}
function run() {
	const onScreen = 1, noDesktop = 16
	const all = ObjC.deepUnwrap(ObjC.castRefToObject($.CGWindowListCopyWindowInfo(onScreen | noDesktop, 0))) || []
	if (all.length && !seen(all)) return "nobody"
	return Application("Ghostty").windows().map(w => w.selectedTab().terminals.tty().join("\n")).join("\n")
}`

	scriptOpen = `on run argv
	set envs to {}
	if (count of argv) > 3 then set envs to items 4 thru -1 of argv
	tell application "Ghostty"
		set src to terminal id (item 1 of argv)
		set cfg to new surface configuration
		set command of cfg to item 2 of argv
		set initial working directory of cfg to item 3 of argv
		set environment variables of cfg to envs
		set side to split src direction left with configuration cfg
		delay 0.15
		focus src
		return id of side
	end tell
end run`

	// Opening on its own must never move the user: "focus" brings a tab to the
	// front, and a split shrinks whatever runs beside it. So this does nothing
	// unless the terminal is the one in use, and hands the keyboard back only if
	// the user is still in that tab.
	scriptAutoOpen = `on run argv
	set envs to {}
	if (count of argv) > 3 then set envs to items 4 thru -1 of argv
	tell application "Ghostty"
		if not frontmost then return ""
		set src to terminal id (item 1 of argv)
		set here to selected tab of front window
		set hereID to id of here
		if (id of focused terminal of here) is not (id of src) then return ""
		set cfg to new surface configuration
		set command of cfg to item 2 of argv
		set initial working directory of cfg to item 3 of argv
		set environment variables of cfg to envs
		set side to split src direction left with configuration cfg
		delay 0.15
		if frontmost and (id of selected tab of front window) is hereID then focus src
		return id of side
	end tell
end run`

	scriptFocus = `on run argv
	tell application "Ghostty" to focus (terminal id (item 1 of argv))
end run`

	// Ctrl-C first drops a half-typed line, a continuation prompt or a history
	// search, and puts a vi-mode shell back into insert mode.
	scriptType = `on run argv
	tell application "Ghostty"
		set t to terminal id (item 1 of argv)
		send key "c" modifiers "control" to t
		delay 0.08
		input text (item 2 of argv) to t
		send key "enter" to t
	end tell
end run`

	scriptNewTab = `on run argv
	tell application "Ghostty"
		set cfg to new surface configuration
		set initial working directory of cfg to item 2 of argv
		if item 3 of argv is not "" then set command of cfg to item 3 of argv
		if item 1 of argv is "" then
			new tab with configuration cfg
		else
			new tab in (window id (item 1 of argv)) with configuration cfg
		end if
	end tell
end run`

	// Ghostty's scripting cannot set the size of a window.
	scriptWindow = `on run argv
	tell application "Ghostty"
		set cfg to new surface configuration
		set initial working directory of cfg to item 1 of argv
		set command of cfg to item 2 of argv
		if (count of argv) > 2 then set environment variables of cfg to items 3 thru -1 of argv
		new window with configuration cfg
	end tell
end run`

	scriptResize = `on run argv
	tell application "Ghostty" to perform action (item 2 of argv) on (terminal id (item 1 of argv))
end run`

	// Runs after the sidebar has exited.
	scriptClose = `on run argv
	delay 0.3
	tell application "Ghostty" to close (terminal id (item 1 of argv))
end run`

	scriptListDetailed = `on run argv
	set f to character id 31
	set r to character id 30
	set out to ""
	tell application "Ghostty"
		repeat with w in windows
			repeat with tb in tabs of w
				set ft to id of (focused terminal of tb)
				set sel to "0"
				if selected of tb then set sel to "1"
				repeat with t in terminals of tb
					set foc to "0"
					if (id of t) is ft then set foc to "1"
					set out to out & (tty of t) & f & (working directory of t) & f & sel & f & foc & r
				end repeat
			end repeat
		end repeat
	end tell
	return out
end run`
)

type ghostty struct {
	run     Runner
	pair    string // paired terminal id
	selfTTY string
	self    string // sidebar terminal id, looked up once
	sidebar func(context.Context, string) bool
	cwd     func(tty string) string // of a terminal's shell
}

type gterm struct{ window, tab, id, tty string }

func (g *ghostty) script(ctx context.Context, script string, args ...string) (string, error) {
	return g.run.Run(ctx, script, osascript, append([]string{"-"}, args...)...)
}

func (g *ghostty) list(ctx context.Context) ([]gterm, error) {
	out, err := g.script(ctx, scriptList)
	if err != nil {
		return nil, err
	}
	var ts []gterm
	for _, rec := range strings.Split(out, "\x1e") {
		if f := strings.Split(rec, "\x1f"); len(f) == 4 {
			ts = append(ts, gterm{f[0], f[1], f[2], f[3]})
		}
	}
	return ts, nil
}

func findTerm(ts []gterm, match func(gterm) bool) (gterm, bool) {
	for _, t := range ts {
		if match(t) {
			return t, true
		}
	}
	return gterm{}, false
}

func (g *ghostty) Open(ctx context.Context, req OpenRequest) (bool, error) {
	ts, err := g.list(ctx)
	if err != nil {
		return false, fmt.Errorf("cannot ask Ghostty for its terminals: %w", err)
	}
	src, ok := findTerm(ts, func(t gterm) bool { return t.tty == req.TTY })
	if !ok {
		return false, fmt.Errorf("no Ghostty terminal has %s (inside another multiplexer?); run `ctx view` in a pane you open yourself", req.TTY)
	}
	for _, t := range ts {
		if t.tab == src.tab && t.id != src.id && g.sidebar(ctx, t.tty) {
			if req.NoFocus {
				_ = WriteSignal(req.TTY, req.Cwd, req.Source)
				return true, nil
			}
			_, err := g.script(ctx, scriptFocus, t.id)
			return true, err
		}
	}
	if req.NoFocus && !TryLockOpen(req.TTY, 2*time.Second) {
		_ = WriteSignal(req.TTY, req.Cwd, req.Source)
		return true, nil
	}
	command := shellJoin(pairArgv(req, Ghostty, src.id, "--fit"))
	args := append([]string{src.id, command, req.Cwd}, req.Env...)
	script := scriptOpen
	if req.NoFocus {
		script = scriptAutoOpen
	}
	_, err = g.script(ctx, script, args...)
	return false, err
}

func (g *ghostty) Pane(ctx context.Context) (Pane, error) {
	out, err := g.script(ctx, scriptPane, g.pair)
	if err != nil {
		return Pane{}, err
	}
	tty, cwd, ok := strings.Cut(out, "\x1f")
	if !ok {
		return Pane{}, errNotPaired
	}
	return Pane{TTY: tty, Cwd: cwd}, nil
}

// Glance is a cheap Pane for a terminal whose device is known. Ghostty answers
// scripts slowly, so all sidebars share one question about what is in view, and
// the folder comes from the shell itself.
func (g *ghostty) Glance(ctx context.Context, tty string) (Pane, error) {
	out, err := shared.Get("ghostty-shown", 1900*time.Millisecond, func() (string, error) {
		return g.run.Run(ctx, scriptShown, osascript, "-l", "JavaScript", "-")
	})
	if err != nil {
		return Pane{}, err
	}
	cwd := g.cwd(tty)
	if cwd == "" {
		return g.Pane(ctx) // gone, or not the user's own process
	}
	return Pane{TTY: tty, Cwd: cwd, Hidden: !slices.Contains(strings.Fields(out), tty)}, nil
}

func (g *ghostty) Type(ctx context.Context, line string) error {
	_, err := g.script(ctx, scriptType, g.pair, line)
	return err
}

func (g *ghostty) NewTab(ctx context.Context, dir string, argv []string) error {
	window := ""
	if ts, err := g.list(ctx); err == nil {
		if t, ok := findTerm(ts, func(t gterm) bool { return t.id == g.pair }); ok {
			window = t.window
		}
	}
	command := ""
	if len(argv) > 0 {
		command = shellJoin(argv)
	}
	_, err := g.script(ctx, scriptNewTab, window, dir, command)
	return err
}

// OpenWindow runs a program in a new Ghostty window, for apps that ctx cannot
// put a pane into.
func OpenWindow(ctx context.Context, run Runner, dir string, argv, env []string) error {
	if err := shell.CheckPath(dir); err != nil {
		return err
	}
	g := &ghostty{run: run}
	_, err := g.script(ctx, scriptWindow, append([]string{dir, shellJoin(argv)}, env...)...)
	return err
}

func (g *ghostty) selfID(ctx context.Context) (string, error) {
	if g.self != "" {
		return g.self, nil
	}
	ts, err := g.list(ctx)
	if err != nil {
		return "", err
	}
	t, ok := findTerm(ts, func(t gterm) bool { return g.selfTTY != "" && t.tty == g.selfTTY })
	if !ok || t.id == g.pair {
		return "", fmt.Errorf("cannot find the sidebar's own terminal")
	}
	g.self = t.id
	return t.id, nil
}

func (g *ghostty) Resize(ctx context.Context, shrink int) error {
	id, err := g.selfID(ctx)
	if err != nil || shrink == 0 {
		return err
	}
	// The sidebar is on the left, so moving its divider left narrows it.
	dir := "left"
	if shrink < 0 {
		dir, shrink = "right", -shrink
	}
	_, err = g.script(ctx, scriptResize, id, "resize_split:"+dir+","+strconv.Itoa(shrink))
	return err
}

func (g *ghostty) CloseSelf() error {
	id, err := g.selfID(context.Background())
	if err != nil {
		return err
	}
	var args []string
	for _, l := range strings.Split(scriptClose, "\n") {
		args = append(args, "-e", l)
	}
	return g.run.Start(osascript, append(args, id)...)
}

// FindGhosttyTTY finds an open Ghostty terminal running an interactive agent
// (agy/antigravity/claude/agentctl) in targetDir. Used as a fallback when a
// hook runs under a shared CLI server without a controlling TTY.
func FindGhosttyTTY(ctx context.Context, targetDir string) string {
	if targetDir == "" {
		return ""
	}
	want, _ := filepath.EvalSymlinks(targetDir)
	if want == "" {
		want = filepath.Clean(targetDir)
	}
	out, err := (ExecRunner{}).Run(ctx, scriptListDetailed, osascript, "-")
	if err != nil {
		return ""
	}
	bestTTY := ""
	bestRank := -1
	for _, rec := range strings.Split(out, "\x1e") {
		f := strings.Split(rec, "\x1f")
		if len(f) != 4 || !shell.ValidTTY(f[0]) {
			continue
		}
		tty, dir, sel, foc := f[0], f[1], f[2] == "1", f[3] == "1"
		if aDir := AgentstermCwd(ctx, tty); aDir != "" {
			dir = aDir
		}
		if dir == "" {
			continue
		}
		cleanDir, _ := filepath.EvalSymlinks(dir)
		if cleanDir == "" {
			cleanDir = filepath.Clean(dir)
		}
		if cleanDir != want && !strings.HasPrefix(cleanDir, want+string(filepath.Separator)) && !strings.HasPrefix(want, cleanDir+string(filepath.Separator)) {
			continue
		}
		if !runsAgent(ctx, tty) {
			continue
		}
		rank := 0
		if cleanDir == want {
			rank += 4
		}
		if sel {
			rank += 2
		}
		if foc {
			rank += 1
		}
		if rank > bestRank {
			bestRank = rank
			bestTTY = tty
		}
	}
	return bestTTY
}

func runsAgent(ctx context.Context, tty string) bool {
	procs, err := shell.Processes(ctx, tty)
	if err != nil {
		return false
	}
	for _, p := range procs {
		if p.PGID != p.TPGID {
			continue
		}
		name := strings.ToLower(p.Name)
		cmd := strings.ToLower(strings.Join(p.Args, " "))
		if name == "claude" || name == "agy" || name == "antigravity" || name == "agentctl" ||
			strings.Contains(cmd, "antigravity") || strings.Contains(cmd, "claude") || strings.Contains(cmd, "agentsterm") {
			return true
		}
	}
	return false
}
