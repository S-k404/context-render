package live

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"context-render/internal/config"
	"context-render/internal/shared"
	"context-render/internal/system"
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

func command(ctx context.Context, name string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = time.Second
	out, _ := cmd.Output() // lsof fails when any one process is gone, and still answers
	return string(out)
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
	procs, err := system.Processes()
	if err != nil {
		return State{Servers: containers(ctx)}
	}
	me := uint32(os.Getuid())
	ports := map[int][]int{}
	for pid, p := range procs {
		if p.UID != me {
			continue
		}
		if ps := system.Listening(pid); len(ps) > 0 {
			ports[pid] = ps
		}
	}
	return combine(procs, claudeSessions(config.HomeDir()), ports, system.Cwd, containers(ctx))
}

// status keeps the three that the sidebar shows. Claude Code has more words
// for being at work, such as "shell" while a command runs.
func status(s string) string {
	switch s {
	case "", "idle", "waiting":
		return s
	}
	return "busy"
}

func combine(procs map[int]system.Proc, sessions map[int]claudeSession, ports map[int][]int, cwd func(pid int) string, extra []Server) State {
	agents := map[int]Agent{}
	for pid, p := range procs {
		tool, ok := tools[strings.ToLower(p.Name)]
		if !ok {
			continue
		}
		if s, known := sessions[pid]; tool == "claude" && known {
			agents[pid] = Agent{Tool: tool, Status: status(s.Status), PID: pid, Cwd: s.Cwd}
			continue
		}
		// Background services of these tools have no terminal.
		if p.TTY != system.NoTTY {
			agents[pid] = Agent{Tool: tool, PID: pid, Cwd: cwd(pid)}
		}
	}
	var st State
	for pid, a := range agents {
		// A tool that starts itself again counts once.
		if up, ok := agents[procs[pid].PPID]; ok && up.Tool == a.Tool {
			continue
		}
		if a.Cwd != "" {
			st.Agents = append(st.Agents, a)
		}
	}
	slices.SortFunc(st.Agents, func(a, b Agent) int { return a.PID - b.PID })
	for _, pid := range slices.Sorted(maps.Keys(ports)) {
		p, ok := procs[pid]
		if !ok || tools[strings.ToLower(p.Name)] != "" {
			continue
		}
		if dir := cwd(pid); dir != "" && dir != "/" {
			slices.Sort(ports[pid])
			st.Servers = append(st.Servers, Server{Name: p.Name, Ports: ports[pid], Cwd: dir})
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
	Locked  bool // nobody can see the screen
}

// CheckPower asks macOS about the battery and the lock screen, once for all
// sidebars.
func CheckPower(ctx context.Context) Power {
	out, _ := shared.Get("power", 4*time.Second, func() (string, error) {
		s := command(ctx, "pmset", "-g", "batt")
		if locked.MatchString(command(ctx, "ioreg", "-n", "Root", "-d1", "-a")) {
			s += "\n" + lockedWord
		}
		return s, nil
	})
	return parsePower(out)
}

const lockedWord = "screen locked"

var locked = regexp.MustCompile(`<key>CGSSessionScreenIsLocked</key>\s*<true/>`)

func parsePower(out string) Power {
	p := Power{Battery: strings.Contains(out, "'Battery Power'"), Percent: 100, Locked: strings.Contains(out, lockedWord)}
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
