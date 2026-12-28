package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandLine(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "Projects", "Card Wallet"), 0o755)
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", "")
	// No host at all, so that nothing can reach a real terminal.
	for _, k := range []string{"TMUX", "CMUX_SURFACE_ID", "CMUX_WORKSPACE_ID", "TERM_PROGRAM"} {
		t.Setenv(k, "")
	}
	out := func(args ...string) (string, error) {
		var b strings.Builder
		err := run(args, &b)
		return b.String(), err
	}
	if s, err := out("list"); err != nil || !strings.Contains(s, "Card Wallet  -       empty") {
		t.Errorf("list: %q %v", s, err)
	}
	if s, _ := out("--help"); !strings.Contains(s, "ctx view") {
		t.Errorf("help: %q", s)
	}
	if s, _ := out("--version"); s != "ctx "+version+"\n" {
		t.Errorf("version: %q", s)
	}
	if _, err := out("bogus"); err == nil {
		t.Error("unknown command accepted")
	}
	if _, err := out(); err == nil || !strings.Contains(err.Error(), "ctx view") {
		t.Errorf("no host: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".config")); err == nil {
		t.Error("a config folder was created")
	}
	if s, err := out("render", "--frame", filepath.Join(root, "Projects", "Card Wallet")); err != nil || !strings.Contains(s, "Finance / Wallet") {
		t.Errorf("render --frame: %q %v", s, err)
	}
	if s, err := out("hooks", "status"); err != nil || !strings.Contains(s, "Claude Code") {
		t.Errorf("hooks status: %q %v", s, err)
	}
}

func TestParseHook(t *testing.T) {
	for _, c := range []struct {
		in, dir  string
		starting bool
	}{
		{`{"source":"startup","cwd":"/r/a"}`, "/r/a", true},
		{`{"source":"resume","cwd":"/r/a"}`, "/r/a", true},
		{`{"source":"clear","cwd":"/r/a"}`, "", false},
		{`{"source":"compact","cwd":"/r/a"}`, "", false},
		{`{"workspacePaths":["/r/b","/r/c"]}`, "/r/b", true},
		{``, "", true},
		{`not json`, "", true},
	} {
		if dir, starting := parseHook([]byte(c.in)); dir != c.dir || starting != c.starting {
			t.Errorf("%s: %q %v", c.in, dir, starting)
		}
	}
}
