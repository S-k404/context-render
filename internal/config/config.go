// Package config reads ~/.config/context-render/config.toml. A missing file is
// normal and the tool never creates one.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	DefaultWidth = 42
	MinWidth     = 24
	MaxWidth     = 120
)

type Config struct {
	Roots  []string          `toml:"roots"`
	Ignore []string          `toml:"ignore"`
	Width  int               `toml:"width"`
	Editor string            `toml:"editor"`
	Models map[string]string `toml:"models"`
	No3D   bool              `toml:"no_3d"`
	// Graphics is how pictures are drawn: auto, kitty, iterm2, sixel or blocks.
	Graphics string `toml:"graphics"`
	// FPS is how often the model is drawn each second when plugged in.
	FPS int `toml:"fps"`
}

// HomeDir returns the user's real home folder. Inside Antigravity profile
// wrappers (which set HOME to ~/AntigravityProfiles/<profile> and REAL_HOME to
// the user's home), REAL_HOME wins so ~/Projects and ~/.config stay reachable.
func HomeDir() string {
	home, _ := os.UserHomeDir()
	if real := os.Getenv("REAL_HOME"); filepath.IsAbs(real) {
		prefix := filepath.Clean(real) + string(filepath.Separator) + "AntigravityProfiles" + string(filepath.Separator)
		if strings.HasPrefix(filepath.Clean(home)+string(filepath.Separator), prefix) {
			if st, err := os.Stat(real); err == nil && st.IsDir() {
				return real
			}
		}
	}
	return home
}

// Path returns where the config file is looked for.
func Path() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(HomeDir(), ".config")
	}
	return filepath.Join(base, "context-render", "config.toml")
}

// Load returns a usable config even when it also returns an error.
func Load(path string) (Config, error) {
	var c Config
	_, err := toml.DecodeFile(path, &c)
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	} else if err != nil {
		c, err = Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if len(c.Roots) == 0 {
		c.Roots = []string{"~/Projects"}
	}
	for i, r := range c.Roots {
		c.Roots[i] = expand(r)
	}
	switch {
	case c.Width == 0:
		c.Width = DefaultWidth
	case c.Width < MinWidth:
		c.Width = MinWidth
	case c.Width > MaxWidth:
		c.Width = MaxWidth
	}
	switch c.Graphics = strings.ToLower(c.Graphics); c.Graphics {
	case "", "auto", "kitty", "iterm2", "sixel", "blocks":
	default:
		err = errors.Join(err, fmt.Errorf("%s: graphics must be auto, kitty, iterm2, sixel or blocks", path))
		c.Graphics = ""
	}
	if c.FPS != 0 && (c.FPS < 1 || c.FPS > 60) {
		err = errors.Join(err, fmt.Errorf("%s: fps must be from 1 to 60", path))
		c.FPS = 0
	}
	return c, err
}

func expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = filepath.Join(HomeDir(), strings.TrimPrefix(p, "~"))
	}
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}
