package live

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"context-render/internal/config"
)

// Agent is one coding agent that runs in a terminal.
type Agent struct {
	Tool   string // claude, agy, codex, opencode, gemini
	Status string // busy, idle, waiting, or "" when the tool does not say
	PID    int
	Cwd    string
}

// Server is something that runs from a project: a process that listens on
// ports, or a container.
type Server struct {
	Name  string
	Ports []int
	Cwd   string
}

// State is what runs right now, in no particular project.
type State struct {
	Agents  []Agent
	Servers []Server
}

// Tools names the agents that are recognised, by the name of their process.
var tools = map[string]string{"claude": "claude", "agy": "agy", "antigravity": "agy", "codex": "codex", "opencode": "opencode", "gemini": "gemini"}

type proc struct {
	pid, ppid int
	tty, name string
}

func command(ctx context.Context, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output() // lsof fails when any one process is gone, and still answers
	return string(out)
}

func processes(ctx context.Context) map[int]proc {
	// Only names: command lines can hold secrets.
	return parseProcs(command(ctx, "ps", "-axo", "pid=,ppid=,tty=,ucomm="))
}

func parseProcs(out string) map[int]proc {
	procs := map[int]proc{}
	for l := range strings.Lines(out) {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil {
			procs[pid] = proc{pid, ppid, f[2], strings.Join(f[3:], " ")}
		}
	}
	return procs
}

// folders asks for the working folders of processes.
func folders(ctx context.Context, pids []int) map[int]string {
	if len(pids) == 0 {
		return nil
	}
	ids := make([]string, len(pids))
	for i, p := range pids {
		ids[i] = strconv.Itoa(p)
	}
	return parseFolders(command(ctx, "lsof", "-a", "-d", "cwd", "-p", strings.Join(ids, ","), "-Fpn"))
}

func parseFolders(out string) map[int]string {
	dirs := map[int]string{}
	pid := 0
	for l := range strings.Lines(out) {
		l = strings.TrimSuffix(l, "\n")
		switch {
		case strings.HasPrefix(l, "p"):
			pid, _ = strconv.Atoi(l[1:])
		case strings.HasPrefix(l, "n/"):
			dirs[pid] = l[1:]
		}
	}
	return dirs
}

func parseListeners(out string) map[int][]int {
	ports := map[int][]int{}
	pid := 0
	for l := range strings.Lines(out) {
		l = strings.TrimSuffix(l, "\n")
		switch {
		case strings.HasPrefix(l, "p"):
			pid, _ = strconv.Atoi(l[1:])
		case strings.HasPrefix(l, "n"):
			if i := strings.LastIndexByte(l, ':'); i >= 0 {
				if n, err := strconv.Atoi(l[i+1:]); err == nil && !slices.Contains(ports[pid], n) {
					ports[pid] = append(ports[pid], n)
				}
			}
		}
	}
	return ports
}

// claudeSession is the part of Claude Code's session files that is used. The
// key files next to them are never opened.
type claudeSession struct {
	PID    int    `json:"pid"`
	Cwd    string `json:"cwd"`
	Status string `json:"status"`
}

func claudeSessions(home string) map[int]claudeSession {
	out := map[int]claudeSession{}
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "sessions", "*.json"))
	for _, name := range files[:min(len(files), 200)] {
		f, err := os.Open(name)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, 64<<10))
		f.Close()
		var s claudeSession
		if err == nil && json.Unmarshal(data, &s) == nil && s.PID > 0 {
			out[s.PID] = s
		}
	}
	return out
}

// Scan looks at the running processes once.
func Scan(ctx context.Context) State {
	procs := processes(ctx)
	sessions := claudeSessions(config.HomeDir())
	ports := parseListeners(command(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpn"))
	return combine(procs, sessions, ports, func(pids []int) map[int]string { return folders(ctx, pids) }, containers(ctx))
}

func combine(procs map[int]proc, sessions map[int]claudeSession, ports map[int][]int, dirs func([]int) map[int]string, extra []Server) State {
	var ask []int
	agents := map[int]Agent{}
	for pid, p := range procs {
		tool, ok := tools[strings.ToLower(p.name)]
		if !ok {
			continue
		}
		if s, known := sessions[pid]; tool == "claude" && known {
			agents[pid] = Agent{Tool: tool, Status: s.Status, PID: pid, Cwd: s.Cwd}
			continue
		}
		// Background services of these tools have no terminal.
		if !strings.HasPrefix(p.tty, "?") && p.tty != "-" {
			agents[pid] = Agent{Tool: tool, PID: pid}
			ask = append(ask, pid)
		}
	}
	for pid := range ports {
		if p, ok := procs[pid]; ok && tools[strings.ToLower(p.name)] == "" {
			ask = append(ask, pid)
		}
	}
	slices.Sort(ask)
	cwd := dirs(ask)

	var st State
	for pid, a := range agents {
		if a.Cwd == "" {
			a.Cwd = cwd[pid]
		}
		// A tool that starts itself again counts once.
		if up, ok := agents[procs[pid].ppid]; ok && up.Tool == a.Tool {
			continue
		}
		if a.Cwd != "" {
			st.Agents = append(st.Agents, a)
		}
	}
	slices.SortFunc(st.Agents, func(a, b Agent) int { return a.PID - b.PID })
	for _, pid := range ask {
		if ps := ports[pid]; len(ps) > 0 && cwd[pid] != "" && cwd[pid] != "/" && agents[pid].Tool == "" {
			slices.Sort(ps)
			st.Servers = append(st.Servers, Server{Name: procs[pid].name, Ports: ps, Cwd: cwd[pid]})
		}
	}
	st.Servers = append(st.Servers, extra...)
	return st
}

var docker struct {
	sync.Mutex
	at   time.Time
	last []Server
}

// containers lists running Docker Compose services by the folder of their
// compose file. Docker is only asked when it runs, and at most twice a minute.
func containers(ctx context.Context) []Server {
	docker.Lock()
	defer docker.Unlock()
	if time.Since(docker.at) < 30*time.Second {
		return docker.last
	}
	docker.at, docker.last = time.Now(), nil
	up := false
	for _, sock := range []string{filepath.Join(config.HomeDir(), ".docker", "run", "docker.sock"), "/var/run/docker.sock"} {
		if _, err := os.Stat(sock); err == nil {
			up = true
		}
	}
	if bin, err := exec.LookPath("docker"); err == nil && up {
		docker.last = parseContainers(command(ctx, bin, "ps", "--format",
			`{{.Label "com.docker.compose.project.working_dir"}}`+"\t"+`{{.Names}}`))
	}
	return docker.last
}

func parseContainers(out string) []Server {
	var list []Server
	for l := range strings.Lines(out) {
		dir, name, ok := strings.Cut(strings.TrimSuffix(l, "\n"), "\t")
		if ok && filepath.IsAbs(dir) {
			list = append(list, Server{Name: name, Cwd: dir})
		}
	}
	return list
}

// Power is how the computer is fed.
type Power struct {
	Battery bool // running from the battery
	Percent int  // 100 when unknown
}

// CheckPower asks macOS about the battery. Other systems count as plugged in.
func CheckPower(ctx context.Context) Power {
	return parsePower(command(ctx, "pmset", "-g", "batt"))
}

func parsePower(out string) Power {
	p := Power{Battery: strings.Contains(out, "'Battery Power'"), Percent: 100}
	if i := strings.IndexByte(out, '%'); i > 0 {
		j := i
		for j > 0 && out[j-1] >= '0' && out[j-1] <= '9' {
			j--
		}
		if n, err := strconv.Atoi(out[j:i]); err == nil {
			p.Percent = n
		}
	}
	return p
}
