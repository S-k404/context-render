package live

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestCombine(t *testing.T) {
	procs := parseProcs(`
  10     1 ttys001  claude
  11    10 ttys001  claude
  12     1 ttys002  claude
  20     1 ttys003  antigravity
  30     1 ??       codex
  31     1 ttys004  codex
  40    10 ttys001  node
  50     1 ??       postgres
  60     1 ??       mDNSResponder
`)
	sessions := map[int]claudeSession{10: {10, "/p/app", "busy"}, 99: {99, "/p/dead", "busy"}}
	ports := parseListeners("p10\nf5\nn127.0.0.1:50001\np40\nf3\nn127.0.0.1:5173\nf4\nn[::1]:5173\nf9\nn*:8080\np50\nn127.0.0.1:5432\np60\nn*:5353\n")
	var asked []int
	st := combine(procs, sessions, ports, func(pids []int) map[int]string {
		asked = pids
		return parseFolders("p12\nfcwd\nn/p/other\np20\nfcwd\nn/p/app\np31\nfcwd\nn/p/tool/src\np40\nfcwd\nn/p/app/web\np50\nfcwd\nn/p/db\np60\nfcwd\nn/\n")
	}, parseContainers("/p/shop\tshop-web-1\n\tloose\n"))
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
	if slices.Contains(asked, 30) || slices.Contains(asked, 10) {
		t.Errorf("asked for the folders of %v", asked)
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
		"Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t29%; discharging; 1:00 remaining\n": {true, 29},
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t80%; charging\n":                         {false, 80},
		"Now drawing from 'AC Power'\n": {false, 100},
		"":                              {false, 100},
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
