package gitinfo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestStatusAndNoSideEffects(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "my repo")
	os.MkdirAll(dir, 0o755)
	git(t, dir, "init", "-q", "-b", "main")
	if in := Full(ctx, dir); !in.Repo || in.Branch != "main" || in.Hash != "" || in.Err != "" {
		t.Fatalf("no commits: %+v", in)
	}
	a := filepath.Join(dir, "a.txt")
	os.WriteFile(a, []byte("one\n"), 0o644)
	os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("*.txt filter=evil\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "first \x1b[31mred")

	// Traps that must not fire: fsmonitor, hooks and a content filter.
	marker := filepath.Join(t.TempDir(), "ran")
	trap := filepath.Join(t.TempDir(), "trap.sh")
	os.WriteFile(trap, []byte("#!/bin/sh\necho x >> '"+marker+"'\ncat\n"), 0o755)
	git(t, dir, "config", "core.fsmonitor", trap)
	git(t, dir, "config", "filter.evil.clean", trap)
	os.MkdirAll(filepath.Join(dir, ".git/hooks"), 0o755)
	os.WriteFile(filepath.Join(dir, ".git/hooks/post-index-change"), []byte("#!/bin/sh\necho h >> '"+marker+"'\n"), 0o755)

	// Make the index stale: same content, new time.
	later := time.Now().Add(time.Hour)
	os.Chtimes(a, later, later)
	os.WriteFile(filepath.Join(dir, "new file"), nil, 0o644)
	index := filepath.Join(dir, ".git/index")
	before, _ := os.ReadFile(index)

	in := Full(ctx, dir)
	if in.Err != "" || in.Branch != "main" || in.Changes != 1 || in.Subject != "first red" || in.Author != "t" || in.Hash == "" {
		t.Fatalf("got %+v", in)
	}
	if after, _ := os.ReadFile(index); string(after) != string(before) {
		t.Error("the index was rewritten")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a program configured in the repository was run")
	}

	sub := filepath.Join(dir, "sub")
	os.Mkdir(sub, 0o755)
	if Status(ctx, sub).Repo {
		t.Error("a folder without .git counted as a repository")
	}
}

func TestParseStatus(t *testing.T) {
	var in Info
	parseStatus(&in, "# branch.oid 0123456789\x00# branch.head (detached)\x00# branch.ab +2 -3\x00"+
		"1 .M x\x002 R. new\x00old\x00u UU y\x00? z\x00")
	if in.Branch != "@0123456" || in.Ahead != 2 || in.Behind != 3 || in.Changes != 4 || !in.HasUpstream {
		t.Fatalf("got %+v", in)
	}
}
