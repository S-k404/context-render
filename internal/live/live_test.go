package live

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"context-render/internal/system"
)

func TestCombine(t *testing.T) {
	procs := map[int]system.Proc{}
	for _, p := range []system.Proc{
		{PID: 10, PPID: 1, TTY: 1, Name: "claude"}, {PID: 11, PPID: 10, TTY: 1, Name: "claude"}, {PID: 12, PPID: 1, TTY: 2, Name: "claude"},
		{PID: 20, PPID: 1, TTY: 3, Name: "antigravity"}, {PID: 30, PPID: 1, TTY: system.NoTTY, Name: "codex"},
		{PID: 31, PPID: 1, TTY: 4, Name: "codex"}, {PID: 40, PPID: 10, TTY: 1, Name: "node"},
		{PID: 50, PPID: 1, TTY: system.NoTTY, Name: "postgres"}, {PID: 60, PPID: 1, TTY: system.NoTTY, Name: "rapportd"},
	} {
		procs[p.PID] = p
	}
	sessions := map[int]claudeSession{10: {10, "/p/app", "shell"}, 99: {99, "/p/dead", "busy"}}
	ports := map[int][]int{10: {50001}, 40: {8080, 5173}, 50: {5432}, 60: {49152}, 77: {1}}
	cwd := map[int]string{11: "/p/app", 12: "/p/other", 20: "/p/app", 31: "/p/tool/src", 40: "/p/app/web", 50: "/p/db", 60: "/"}
	st := combine(procs, sessions, ports, func(pid int) string { return cwd[pid] }, parseContainers("/p/shop\tshop-web-1\n\tloose\n"))
	wantAgents := []Agent{
		{"claude", "busy", 10, "/p/app"},
		{"claude", "", 12, "/p/other"},
		{"agy", "", 20, "/p/app"},
		{"codex", "", 31, "/p/tool/src"},
	}
	if !reflect.DeepEqual(st.Agents, wantAgents) {
		t.Errorf("agents = %+v", st.Agents)
	}
	// An agent's own port is not a server; one that it started is.
	wantServers := []Server{
		{"node", []int{5173, 8080}, "/p/app/web"},
		{"postgres", []int{5432}, "/p/db"},
		{"shop-web-1", nil, "/p/shop"},
	}
	if !reflect.DeepEqual(st.Servers, wantServers) {
		t.Errorf("servers = %+v", st.Servers)
	}
}

func TestClaudeSessionsLeavesKeysAlone(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "sessions")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "7.json"), []byte(`{"pid":7,"cwd":"/p/a","status":"waiting","name":"x"}`), 0o600)
	os.WriteFile(filepath.Join(dir, "8.json"), []byte(`not json`), 0o600)
	os.WriteFile(filepath.Join(dir, "7.abc.key"), []byte(`{"pid":9,"cwd":"/p/key","status":"busy"}`), 0o600)
	want := map[int]claudeSession{7: {7, "/p/a", "waiting"}}
	if got := claudeSessions(home); !reflect.DeepEqual(got, want) {
		t.Fatalf("sessions = %+v", got)
	}
}

func TestParsePower(t *testing.T) {
	for in, want := range map[string]Power{
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t29%; discharging; 1:00 remaining\n": {Battery: true, Percent: 29},
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t80%; charging\n":                         {Percent: 80},
		"Now drawing from 'AC Power'\n" + lockedWord:                                                       {Percent: 100, Locked: true},
		"Now drawing from 'AC Power'\n":                                                                    {Percent: 100},
		"":                                                                                                 {Percent: 100},
	} {
		if got := parsePower(in); got != want {
			t.Errorf("parsePower(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func TestNamesWithoutGit(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"a.go", "src/b.go", "src/deep/c.md", ".env", ".hidden/x", "node_modules/y.js"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	os.Symlink("a.go", filepath.Join(dir, "link.go"))
	names := Names(context.Background(), dir)
	slices.Sort(names)
	if want := []string{"a.go", "src/b.go", "src/deep/c.md"}; !slices.Equal(names, want) {
		t.Fatalf("names = %v", names)
	}
	if fs := Stat(dir, append(names, "gone.go", "link.go")); len(fs) != 3 || fs[0].Size != 1 {
		t.Fatalf("stat = %+v", fs)
	}
}

func TestLockScreen(t *testing.T) {
	for in, want := range map[string]bool{
		"<key>CGSSessionScreenIsLocked</key>\n\t\t\t<true/>":               true,
		"<key>CGSSessionScreenIsLocked</key>\n<false/><key>x</key><true/>": false,
		"": false,
	} {
		if locked.MatchString(in) != want {
			t.Errorf("%q: want %v", in, want)
		}
	}
}
