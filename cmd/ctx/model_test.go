package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"context-render/internal/config"
	"context-render/internal/sculpt"
)

func TestModel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "my project")
	os.Mkdir(dir, 0o755)
	var out bytes.Buffer
	if err := run([]string{"model", dir}, &out); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); !strings.Contains(s, "my project.model") || !strings.Contains(s, "`voxels") || strings.Contains(s, "one now") {
		t.Errorf("the guide says %q", s[max(0, len(s)-300):])
	}
	file := filepath.Join(dir, ".ctx.model")
	picture := filepath.Join(dir, "out.png")
	os.WriteFile(file, []byte("name A box\nbox 0 0 0 1 1 1 #ff0000"), 0o644)
	if err := renderCmd([]string{"--png", picture, "--width", "60", "--height", "40", "--while", "busy,serving", dir}, &out, config.Config{}); err != nil {
		t.Error(err)
	}
	// A mistake is told with its line.
	os.WriteFile(file, []byte("name A box\nbocks 0 0 0 1 1 1 #ff0000"), 0o644)
	err := renderCmd([]string{"--png", picture, "--width", "60", "--height", "40", dir}, &out, config.Config{})
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("a mistake gave %v", err)
	}
}

func TestOwnModel(t *testing.T) {
	text, err := os.ReadFile("../../.ctx.model")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sculpt.New(string(text), "../.."); err != nil {
		t.Error(err)
	}
}
