package shell

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Proc is one process attached to a terminal.
type Proc struct {
	PID, PPID, PGID, TPGID int
	Stat                   string
	Name                   string // the executable's own name
	Args                   []string
}

// State is the verdict on a terminal. Anything that cannot be established is
// reported as not idle.
type State struct {
	Idle   bool
	Shell  string // zsh, bash or fish when Idle
	Reason string
	Leader int // see Leader; set by Check
}

var shells = map[string]bool{"zsh": true, "bash": true, "fish": true}

// Flags that keep a shell interactive. Anything else (a script, -c) is refused.
var interactiveFlags = map[string]bool{
	"-l": true, "-i": true, "-il": true, "-li": true, "--login": true, "--interactive": true, "--posix": true,
}

// Judge decides from a terminal's processes and input mode whether an
// interactive shell is waiting at its prompt. canonical is true when the
// terminal is in line-buffered mode, which a shell's line editor never is.
func Judge(procs []Proc, canonical bool) State {
	var fg []Proc
	for _, p := range procs {
		if p.PGID > 0 && p.PGID == p.TPGID {
			fg = append(fg, p)
		}
	}
	if len(fg) == 0 {
		return State{Reason: "cannot see what is running there"}
	}
	if len(fg) > 1 {
		return State{Reason: "a command is running there"}
	}
	p := fg[0]
	if len(p.Args) == 0 {
		return State{Reason: "cannot see what is running there"}
	}
	name := filepath.Base(strings.TrimPrefix(p.Args[0], "-"))
	if !shells[name] || strings.TrimPrefix(p.Name, "-") != name {
		return State{Reason: "not at a shell prompt"}
	}
	for _, a := range p.Args[1:] {
		if !interactiveFlags[a] {
			return State{Reason: "the shell is running a script"}
		}
	}
	if !strings.HasPrefix(p.Stat, "S") && !strings.HasPrefix(p.Stat, "I") {
		return State{Reason: "the shell is busy"}
	}
	if canonical {
		return State{Reason: "the shell is not waiting at its prompt"}
	}
	return State{Idle: true, Shell: name}
}

var ttyPath = regexp.MustCompile(`^/dev/(ttys?[0-9]+|pts/[0-9]+)$`)

// ValidTTY reports whether s names a terminal device.
func ValidTTY(s string) bool { return ttyPath.MatchString(s) }

// Processes lists what is attached to a terminal.
func Processes(ctx context.Context, tty string) ([]Proc, error) {
	if !ValidTTY(tty) {
		return nil, errors.New("not a terminal: " + strconv.Quote(tty))
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-ww", "-t", strings.TrimPrefix(tty, "/dev/"),
		"-o", "pid=,ppid=,pgid=,tpgid=,stat=,ucomm=,command=").Output()
	if err != nil {
		return nil, err
	}
	return parsePS(string(out)), nil
}

func parsePS(out string) []Proc {
	var procs []Proc
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 7 {
			continue
		}
		var n [4]int
		var err error
		for i := range n {
			if n[i], err = strconv.Atoi(f[i]); err != nil {
				break
			}
		}
		if err != nil {
			continue
		}
		procs = append(procs, Proc{PID: n[0], PPID: n[1], PGID: n[2], TPGID: n[3], Stat: f[4], Name: f[5], Args: slices.Clone(f[6:])})
	}
	return procs
}

// Leader returns the first process of a terminal: the one whose parent is not
// attached to it. It stays the same for as long as the terminal is open, so a
// change means the device now belongs to another terminal.
func Leader(procs []Proc) int {
	on := map[int]bool{}
	for _, p := range procs {
		on[p.PID] = true
	}
	lead := 0
	for _, p := range procs {
		if !on[p.PPID] && (lead == 0 || p.PID < lead) {
			lead = p.PID
		}
	}
	return lead
}

// Check inspects a terminal right now.
func Check(ctx context.Context, tty string) State {
	procs, err := Processes(ctx, tty)
	if err != nil {
		return State{Reason: "cannot see what is running there"}
	}
	canonical, err := canonicalMode(tty)
	if err != nil {
		return State{Reason: "cannot read the terminal mode"}
	}
	st := Judge(procs, canonical)
	st.Leader = Leader(procs)
	return st
}

// Cwd returns the working folder of the shell on a terminal, or "".
func Cwd(ctx context.Context, tty string) string {
	procs, err := Processes(ctx, tty)
	if err != nil {
		return ""
	}
	// The foreground shell if there is one, otherwise the most recent shell.
	pid, fg := 0, false
	for _, p := range procs {
		if len(p.Args) == 0 || !shells[filepath.Base(strings.TrimPrefix(p.Args[0], "-"))] {
			continue
		}
		isFg := p.PGID == p.TPGID
		if isFg && !fg || isFg == fg && p.PID > pid {
			pid, fg = p.PID, isFg
		}
	}
	if pid == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "n/") {
			return l[1:]
		}
	}
	return ""
}
