package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGraphicsAndFPS(t *testing.T) {
	for text, want := range map[string]struct {
		graphics string
		fps      int
		ok       bool
	}{
		"graphics = \"Kitty\"\nfps = 12": {"kitty", 12, true},
		"":                               {"", 0, true},
		`graphics = "jpeg"`:              {"", 0, false},
		"fps = 500":                      {"", 0, false},
		"fps = -1":                       {"", 0, false},
	} {
		p := filepath.Join(t.TempDir(), "config.toml")
		os.WriteFile(p, []byte(text), 0o600)
		c, err := Load(p)
		if c.Graphics != want.graphics || c.FPS != want.fps || (err == nil) != want.ok {
			t.Errorf("%q: %q %d %v", text, c.Graphics, c.FPS, err)
		}
	}
}
