// Package gitinfo asks git about a repository without ever changing it.
package gitinfo

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"context-render/internal/sanitize"
)

const (
	timeout     = 4 * time.Second
	outputLimit = 1 << 20
)

type Info struct {
	Repo        bool
	Branch      string
	Changes     int // changed, staged, conflicted and untracked paths
	Ahead       int
	Behind      int
	HasUpstream bool
	Err         string

	// Filled by Full only.
	Hash    string
	When    time.Time
	Author  string
	Subject string
}

var gitPath = sync.OnceValue(func() string {
	if p, err := exec.LookPath("git"); err == nil {
		return p
	}
	return "/opt/homebrew/bin/git"
})

type capped struct{ bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := outputLimit - c.Len(); room > 0 {
		c.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// environ drops variables that would point git somewhere else and sets the ones
// that keep it from taking locks, prompting or fetching.
func environ() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	return append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "LC_ALL=C")
}

func run(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	base := []string{
		"-c", "core.fsmonitor=false",
		"-c", "core.hooksPath=/dev/null",
		"-c", "log.showSignature=false",
	}
	base = append(base, extra...)
	cmd := exec.CommandContext(ctx, gitPath(), append(base, args...)...)
	cmd.Dir = dir
	cmd.Env = environ()
	cmd.WaitDelay = time.Second
	var out capped
	cmd.Stdout = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return out.String(), err
}

// noFilters turns off content filters defined in the repository's own config,
// because `git status` would otherwise run them on touched files.
func noFilters(ctx context.Context, dir string) []string {
	cfg := filepath.Join(dir, ".git", "config")
	st, err := os.Stat(cfg)
	if err != nil || !st.Mode().IsRegular() || st.Size() > outputLimit {
		return nil
	}
	data, err := os.ReadFile(cfg)
	if err != nil || !bytes.Contains(bytes.ToLower(data), []byte("filter")) && !bytes.Contains(bytes.ToLower(data), []byte("include")) {
		return nil
	}
	out, _ := run(ctx, dir, nil, "config", "--local", "--includes", "--name-only", "--get-regexp", `^filter\.`)
	var args []string
	seen := map[string]bool{}
	for _, key := range strings.Fields(out) {
		name := key[:max(strings.LastIndexByte(key, '.'), 0)]
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		args = append(args, "-c", name+".clean=", "-c", name+".smudge=", "-c", name+".process=", "-c", name+".required=false")
	}
	return args
}

// Status returns branch and change counts. A folder without its own .git is not
// a repository, even if a parent folder is.
func Status(ctx context.Context, dir string) Info {
	var in Info
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return in
	}
	in.Repo = true
	out, err := run(ctx, dir, noFilters(ctx, dir), "status", "--porcelain=v2", "--branch", "-z",
		"--untracked-files=normal", "--ignore-submodules=dirty")
	if err != nil {
		in.Err = "git status failed"
		if ctx.Err() != nil || err == context.DeadlineExceeded {
			in.Err = "git timed out"
		}
		return in
	}
	parseStatus(&in, out)
	return in
}

func parseStatus(in *Info, out string) {
	oid := ""
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		r := recs[i]
		switch {
		case r == "":
		case strings.HasPrefix(r, "# branch.oid "):
			oid = strings.TrimPrefix(r, "# branch.oid ")
		case strings.HasPrefix(r, "# branch.head "):
			in.Branch = sanitize.Line(strings.TrimPrefix(r, "# branch.head "))
		case strings.HasPrefix(r, "# branch.ab "):
			f := strings.Fields(r)
			if len(f) == 4 {
				in.HasUpstream = true
				in.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f[2], "+"))
				in.Behind, _ = strconv.Atoi(strings.TrimPrefix(f[3], "-"))
			}
		case r[0] == '1', r[0] == 'u', r[0] == '?':
			in.Changes++
		case r[0] == '2':
			in.Changes++
			i++ // the original path is its own record
		}
	}
	if in.Branch == "(detached)" && len(oid) >= 7 {
		in.Branch = "@" + oid[:7]
	}
}

// Full is Status plus the last commit.
func Full(ctx context.Context, dir string) Info {
	in := Status(ctx, dir)
	if !in.Repo {
		return in
	}
	out, err := run(ctx, dir, nil, "log", "-1", "--no-show-signature", "--format=%h%x00%ct%x00%an%x00%s", "--")
	if err != nil {
		return in // no commits yet
	}
	f := strings.SplitN(strings.TrimRight(out, "\n"), "\x00", 4)
	if len(f) == 4 {
		sec, _ := strconv.ParseInt(f[1], 10, 64)
		in.Hash, in.When = sanitize.Line(f[0]), time.Unix(sec, 0)
		in.Author, in.Subject = sanitize.Line(f[2]), sanitize.Line(f[3])
	}
	return in
}

// All runs Status for many folders, a few at a time.
func All(ctx context.Context, dirs []string) map[string]Info {
	out := make(map[string]Info, len(dirs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, d := range dirs {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			in := Status(ctx, d)
			mu.Lock()
			out[d] = in
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}

// Files lists the files git knows or would add in dir, with slashes and
// relative to it. ok is false when dir is not a repository of its own.
func Files(ctx context.Context, dir string) (names []string, ok bool) {
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		return nil, false
	}
	out, err := run(ctx, dir, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--deduplicate")
	if err != nil {
		return nil, false
	}
	i := strings.LastIndexByte(out, 0) // the last name may be cut off
	if i < 0 {
		return nil, true
	}
	return strings.Split(out[:i], "\x00"), true
}
