package shell

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var awkward = []string{
	"Card Wallet", "it's", `a"b`, "$HOME", "$(touch PWNED)", "`touch PWNED`", "-rf", "--help",
	"back\\slash", `lit\n`, "semi;colon", "amp&", "star*", "!bang", "~tilde", "#hash", "%s", "a''b", "trailing'", "é 漢",
}

// The quoted form must reach the real shell as exactly the same path.
func TestCDLineInRealShells(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, sh := range []string{"zsh", "bash", "fish"} {
		if _, err := exec.LookPath(sh); err != nil {
			t.Logf("%s not installed; not run", sh)
			continue
		}
		for _, name := range awkward {
			dir := filepath.Join(root, name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			line, err := CDLine(sh, dir)
			if err != nil {
				t.Fatal(err)
			}
			flag := map[string]string{"zsh": "-fc", "bash": "-c", "fish": "-c"}[sh]
			cmd := exec.Command(sh, flag, line+" && pwd")
			cmd.Dir = root
			out, err := cmd.Output()
			if err != nil || strings.TrimSuffix(string(out), "\n") != dir {
				t.Errorf("%s: %q gave %q (%v)", sh, line, out, err)
			}
		}
	}
	if m, _ := filepath.Glob(filepath.Join(root, "PWNED")); m != nil {
		t.Fatal("a path was executed")
	}
}

func TestQuoteRefuses(t *testing.T) {
	for _, p := range []string{"/a\nb", "/a\rb", "/a\x1bb", "/a\x03", "/a\tb", "/a\x7f", "/a\u009b", "/a\u2028b", "/a\u202eb", "/a\xff"} {
		if _, err := CDLine("zsh", p); err == nil {
			t.Errorf("%q was accepted", p)
		}
	}
	if _, err := Quote("tcsh", "/a"); err == nil {
		t.Error("unknown shell accepted")
	}
	if got, _ := Quote("fish", `/a\'b`); got != `'/a\\\'b'` {
		t.Errorf("fish: %s", got)
	}
}

func TestJudge(t *testing.T) {
	fg := func(name string, args ...string) Proc {
		return Proc{PID: 10, PGID: 10, TPGID: 10, Stat: "S+", Name: name, Args: args}
	}
	login := Proc{PID: 1, PGID: 1, TPGID: 10, Stat: "Ss", Name: "login", Args: []string{"/usr/bin/login"}}
	idle := []Proc{fg("zsh", "-zsh"), fg("zsh", "-/bin/zsh"), fg("zsh", "/bin/zsh", "-l"), fg("bash", "bash", "--posix"), fg("fish", "/opt/homebrew/bin/fish", "-il")}
	for _, p := range idle {
		if st := Judge([]Proc{login, p}, false); !st.Idle {
			t.Errorf("%q should be idle: %s", p.Args, st.Reason)
		}
		if st := Judge([]Proc{login, p}, true); st.Idle {
			t.Errorf("%q with a line-buffered terminal is not at a prompt", p.Args)
		}
	}
	busy := map[string][]Proc{
		"nothing":                    nil,
		"no foreground":              {login},
		"claude":                     {fg("claude", "claude")},
		"vim":                        {fg("vim", "vim")},
		"ssh":                        {fg("ssh", "ssh", "host")},
		"python repl":                {fg("Python", "python3")},
		"node":                       {fg("node", "node")},
		"sh":                         {fg("sh", "/bin/sh")},
		"script":                     {fg("zsh", "/bin/zsh", "./run.sh")},
		"bash -c":                    {fg("bash", "bash", "-c", "read x")},
		"zsh -s":                     {fg("zsh", "zsh", "-s")},
		"posing as zsh":              {fg("node", "zsh")},
		"child in the shell's group": {fg("zsh", "-zsh"), {PID: 11, PGID: 10, TPGID: 10, Stat: "S+", Name: "sleep", Args: []string{"sleep"}}},
		"running":                    {{PID: 10, PGID: 10, TPGID: 10, Stat: "R+", Name: "zsh", Args: []string{"-zsh"}}},
		"stopped":                    {{PID: 10, PGID: 10, TPGID: 10, Stat: "T", Name: "zsh", Args: []string{"-zsh"}}},
		"background shell":           {{PID: 10, PGID: 10, TPGID: 99, Stat: "S", Name: "zsh", Args: []string{"-zsh"}}},
	}
	for name, procs := range busy {
		if st := Judge(procs, false); st.Idle || st.Reason == "" {
			t.Errorf("%s must not count as idle", name)
		}
	}
}

func TestParsePSAndLeader(t *testing.T) {
	procs := parsePS("17251  1451 17251 17419 Ss   login            /usr/bin/login -flp me\n17256 17251 17256 17419 S    zsh  -/bin/zsh\ngarbage\n")
	if len(procs) != 2 || procs[1].Name != "zsh" || procs[1].Args[0] != "-/bin/zsh" || Leader(procs) != 17251 {
		t.Fatalf("got %+v", procs)
	}
	if ValidTTY("/dev/ttys004; rm") || ValidTTY("/etc/passwd") || !ValidTTY("/dev/ttys004") {
		t.Fatal("ValidTTY")
	}
}
