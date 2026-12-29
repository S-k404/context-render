// Command ctx is a project sidebar for the terminal.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/unix"

	"context-render/internal/config"
	"context-render/internal/gitinfo"
	"context-render/internal/host"
	"context-render/internal/project"
	"context-render/internal/sanitize"
	"context-render/internal/scene3d"
	"context-render/internal/shell"
	"context-render/internal/ui"
)

const version = "0.1.0"

const usage = `ctx - a project sidebar for the terminal (with a live 3D model of each project)

Usage:
  ctx                        open the sidebar left of this pane (or focus it)
  ctx view                   run the sidebar in this pane
  ctx window [dir]           open it in a window of its own (needs Ghostty)
  ctx list                   print the projects
  ctx render [dir]           show a project's 3D model large
  ctx model [dir]            how to make a model for a project, and where it goes
  ctx hooks [install|uninstall|status]
                             auto-open the sidebar for Claude Code, agy, Codex,
                             OpenCode & agentctl
  ctx --help
  ctx --version

Keys in the sidebar:
  j/k, arrows, mouse  choose a project     f      follow the shell again
  enter               go to the project    t      open it in a new tab
  e                   open the editor      /      filter
  p                   pause/spin 3D model  q      quit
  space/b, ctrl-d/u   scroll the page

Hosts: tmux, cmux and Ghostty. Config: ~/.config/context-render/config.toml
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ctx:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "-h", "--help", "help":
		fmt.Fprint(out, usage)
		return nil
	case "-v", "--version", "version":
		fmt.Fprintln(out, "ctx "+version)
		return nil
	case "", "view", "window", "list", "render", "model", "trigger", "hook", "hooks":
	default:
		return fmt.Errorf("unknown command %q (see ctx --help)", cmd)
	}
	if (cmd == "" || cmd == "list") && len(args) > 0 {
		if args[0] == "-h" || args[0] == "--help" {
			fmt.Fprint(out, usage)
			return nil
		}
		return fmt.Errorf("unexpected argument %q (see ctx --help)", args[0])
	}
	switch cmd {
	case "hook":
		return hookCmd(args, out)
	case "hooks":
		return hooksCmd(args, out)
	}
	cfg, cfgErr := config.Load(config.Path())
	switch cmd {
	case "list":
		if cfgErr != nil {
			fmt.Fprintln(os.Stderr, "ctx: ignoring config:", cfgErr)
		}
		return list(out, cfg)
	case "view":
		return view(args, cfg, cfgErr)
	case "window":
		return window(args)
	case "model":
		return modelCmd(args, out)
	case "render":
		return renderCmd(args, out, cfg)
	case "trigger":
		return triggerCmd(args, cfg)
	}
	if cfgErr != nil {
		fmt.Fprintln(os.Stderr, "ctx: ignoring config:", cfgErr)
	}
	return open(out, cfg)
}

func list(out io.Writer, cfg config.Config) error {
	projects := project.Scan(cfg.Roots, cfg.Ignore)
	if len(projects) == 0 {
		return fmt.Errorf("no projects in %s", strings.Join(cfg.Roots, ", "))
	}
	dirs := make([]string, len(projects))
	for i, p := range projects {
		dirs[i] = p.Path
	}
	git := gitinfo.All(context.Background(), dirs)
	kinds := projectTypes(projects, cfg)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PROJECT\tBRANCH\tSTATE\tTYPE")
	for _, p := range projects {
		g := git[p.Path]
		state := "no git"
		switch {
		case g.Err != "":
			state = g.Err
		case g.Changes > 0:
			state = fmt.Sprintf("%d changed", g.Changes)
		case g.Repo:
			state = "clean"
		}
		if es, err := os.ReadDir(p.Path); err == nil && len(es) == 0 {
			state = "empty"
		}
		branch := g.Branch
		if branch == "" {
			branch = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", sanitize.Line(p.Name), branch, state, kinds[p.Path])
	}
	return w.Flush()
}

// projectTypes names each project's type, as shown under its 3D model.
func projectTypes(projects []project.Project, cfg config.Config) map[string]string {
	out := make(map[string]string, len(projects))
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, p := range projects {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			d := project.Load(p.Path)
			sc := scene3d.Classify(scene3d.Hint{
				Name: p.Name, Path: p.Path, Purpose: d.Purpose, Readme: d.Readme,
				Commands: d.Commands, Tree: d.Tree, Exts: scene3d.ScanExts(p.Path),
				Override: cfg.Models[p.Name],
			})
			label := sc.Label
			if d.Empty {
				label = "-"
			}
			mu.Lock()
			out[p.Path] = label
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

// ownTTY is the terminal this process is attached to.
func ownTTY() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-o", "tty=", "-p", fmt.Sprint(os.Getpid())).Output()
	if err != nil {
		return ""
	}
	tty := "/dev/" + strings.TrimSpace(string(out))
	if !shell.ValidTTY(tty) {
		return ""
	}
	return tty
}

const noHost = `this terminal cannot be split from here.
Split it yourself and run:  ctx view
Or open the sidebar in a Ghostty window of its own:  ctx window
(ctx can open the sidebar itself in tmux, cmux and Ghostty.)`

// passEnv is handed to the sidebar, whose pane may start with a bare
// environment.
var passEnv = []string{"PATH", "EDITOR", "VISUAL", "XDG_CONFIG_HOME", "LANG", "REAL_HOME"}

func ownEnv() []string {
	var env []string
	for _, k := range passEnv {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// window opens the sidebar beside an app that has no panes, such as the
// Antigravity app.
func window(args []string) error {
	dir, err := os.Getwd()
	switch {
	case len(args) > 1 || len(args) == 1 && strings.HasPrefix(args[0], "-"):
		return errors.New("usage: ctx window [dir]")
	case len(args) == 1:
		wanted := args[0]
		if args[0] = folder(dir, wanted); args[0] == "" {
			return fmt.Errorf("%s is not a folder", wanted)
		}
		dir = args[0]
	case err != nil:
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := host.OpenWindow(context.Background(), host.ExecRunner{}, dir, []string{self, "view"}, ownEnv()); err != nil {
		return fmt.Errorf("cannot open a Ghostty window: %w", err)
	}
	return nil
}

func open(out io.Writer, cfg config.Config) error {
	name := host.Detect(os.Getenv)
	if name == "" {
		return errors.New(noHost)
	}
	tty := ownTTY()
	if tty == "" {
		return errors.New("not running in a terminal")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		cwd, _ = os.UserHomeDir()
	}
	adapter, err := host.New(host.Config{
		Host: name, Pair: os.Getenv("CMUX_SURFACE_ID"), PairTTY: tty,
		Workspace: os.Getenv("CMUX_WORKSPACE_ID"),
	})
	if err != nil {
		return err
	}
	existed, err := adapter.Open(context.Background(), host.OpenRequest{
		TTY: tty, Cwd: cwd, Width: cfg.Width, Env: ownEnv(), Argv: []string{self, "view"},
	})
	if err != nil {
		return err
	}
	if existed {
		fmt.Fprintln(out, "ctx: this tab already has a sidebar; focused it")
	}
	return nil
}

// cellGuess estimates how many resize units make one column, for hosts that
// resize in pixels or points.
func cellGuess() float64 {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Xpixel == 0 {
		return 8
	}
	// Halved: on a Retina display the pixel size is twice the size in points.
	// The fitter corrects itself after the first step.
	return float64(ws.Xpixel) / float64(ws.Col) / 2
}

func view(args []string, cfg config.Config, cfgErr error) error {
	// A sidebar is open all day. With every core, Go spends more on looking for
	// work than on the work.
	runtime.GOMAXPROCS(min(runtime.GOMAXPROCS(0), 2))
	fs := flag.NewFlagSet("ctx view", flag.ContinueOnError)
	var (
		hostName = fs.String("host", "", "terminal host of the pair: tmux, cmux or ghostty (set by ctx)")
		pair     = fs.String("pair", "", "id of the paired terminal (set by ctx)")
		pairTTY  = fs.String("pair-tty", "", "device of the paired terminal (set by ctx)")
		ownPane  = fs.Bool("own-pane", false, "close the pane on quit (set by ctx)")
		fit      = fs.Bool("fit", false, "shrink the pane to the configured width (set by ctx)")
	)
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}

	opts := ui.Options{Config: cfg}
	if cfgErr != nil {
		opts.Warning = "config ignored: " + cfgErr.Error()
	}
	opts.Cwd, _ = os.Getwd()

	var adapter host.Adapter
	name := *hostName
	if name == "" {
		// Unpaired: the host is still used to open tabs, never to type.
		name = host.Detect(os.Getenv)
		*pair, *pairTTY, *ownPane, *fit = "", "", false, false
	}
	paired := *pair != "" && shell.ValidTTY(*pairTTY)
	if name != "" {
		tty := ownTTY()
		a, err := host.New(host.Config{
			Host: name, Pair: *pair, PairTTY: *pairTTY, SelfTTY: tty,
			Workspace: os.Getenv("CMUX_WORKSPACE_ID"), Self: os.Getenv("CMUX_SURFACE_ID"),
		})
		if err != nil {
			return err
		}
		adapter = a
		if r, ok := a.(interface{ Register(string) error }); ok && *ownPane {
			_ = r.Register(tty)
		}
	}
	if adapter != nil {
		s := &host.Session{Adapter: adapter, TTY: *pairTTY, Check: shell.Check}
		if paired {
			if procs, err := shell.Processes(context.Background(), *pairTTY); err == nil {
				s.Leader = shell.Leader(procs)
			}
			opts.Session = s
			opts.SignalPath = host.SignalPath(*pairTTY)
			if *fit {
				opts.Fitter = &ui.Fitter{Target: cfg.Width, PerCol: cellGuess()}
			}
		} else {
			opts.Tabs = adapter
		}
	}

	m := ui.New(opts)
	defer m.Close()
	// The terminal went away: nothing is left to draw on.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	go func() {
		<-hangup
		m.Close()
		os.Exit(1)
	}()
	_, err := tea.NewProgram(m, graphics(cfg)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		err = nil
	}
	if err == nil && *ownPane && adapter != nil {
		return adapter.CloseSelf()
	}
	return err
}
