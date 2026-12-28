package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	c, err := Load(path) // no file
	home := HomeDir()
	if err != nil || c.Width != 42 || len(c.Roots) != 1 || c.Roots[0] != filepath.Join(home, "Projects") {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("Load created the config file")
	}
	os.WriteFile(path, []byte("roots=[\"/a\",\"~/b\"]\nignore=[\"x*\"]\nwidth=5\nno_3d=true\n[models]\nmy-app=\"voxel\"\n"), 0o600)
	c, err = Load(path)
	if err != nil || c.Width != MinWidth || c.Roots[1] != filepath.Join(home, "b") || c.Ignore[0] != "x*" || !c.No3D || c.Models["my-app"] != "voxel" {
		t.Fatalf("file: %+v %v", c, err)
	}
	os.WriteFile(path, []byte("width = ["), 0o600)
	if c, err = Load(path); err == nil || c.Width != 42 || len(c.Roots) != 1 {
		t.Fatalf("broken file must give defaults and an error: %+v %v", c, err)
	}
	if _, err := Load("../../config.example.toml"); err != nil {
		t.Fatalf("example config: %v", err)
	}
}

func TestHomeDirRespectsAntigravityProfile(t *testing.T) {
	real := t.TempDir()
	profile := filepath.Join(real, "AntigravityProfiles", "agy-work")
	os.MkdirAll(profile, 0o755)
	t.Setenv("REAL_HOME", real)
	t.Setenv("HOME", profile)
	if got := HomeDir(); got != real {
		t.Fatalf("HomeDir() = %q, want %q", got, real)
	}

	other := t.TempDir()
	t.Setenv("HOME", other)
	if got := HomeDir(); got != other {
		t.Fatalf("HomeDir() outside profile = %q, want %q", got, other)
	}
}
