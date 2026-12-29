// Package live finds out what is going on in the projects right now: which
// files change, which agents and servers run, and how the battery is doing.
// It reads names, sizes, times and process details, never contents.
package live

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"

	"context-render/internal/gitinfo"
	"context-render/internal/scene3d"
)

const (
	maxFiles = 6000
	maxDepth = 7
)

// Folders full of files nobody wrote by hand.
var skipDirs = map[string]bool{"node_modules": true, "dist": true, "build": true, "target": true, "venv": true,
	"__pycache__": true, "vendor": true, "Pods": true, "DerivedData": true}

// Names lists a project's files without looking at them: what git tracks or
// would add, or everything in a folder without git.
func Names(ctx context.Context, dir string) []string {
	if names, ok := gitinfo.Files(ctx, dir); ok {
		out := names[:0]
		for _, n := range names {
			if !hidden(n) && !strings.HasSuffix(n, "/") && len(out) < maxFiles {
				out = append(out, n)
			}
		}
		// Repositories inside this one are not in its list.
		es, _ := os.ReadDir(dir)
		var inner []string
		for _, e := range es {
			if e.IsDir() && !hidden(e.Name()) {
				if _, err := os.Lstat(filepath.Join(dir, e.Name(), ".git")); err == nil {
					inner = append(inner, e.Name())
				}
			}
		}
		if len(inner) == 0 {
			return out
		}
		return append(out, walk(dir, inner, 4, maxFiles-len(out))...)
	}
	return walk(dir, []string{""}, maxDepth, maxFiles)
}

// walk lists files level by level, so that a huge sub-folder cannot crowd out
// the rest.
func walk(dir string, level []string, deepest, most int) []string {
	var out []string
	for depth := 0; depth < deepest && len(level) > 0; depth++ {
		var next []string
		for _, rel := range level {
			f, err := os.Open(filepath.Join(dir, rel))
			if err != nil {
				continue
			}
			es, _ := f.ReadDir(2000)
			f.Close()
			for _, e := range es {
				switch name := e.Name(); {
				case strings.HasPrefix(name, "."):
				case e.IsDir():
					if !skipDirs[name] {
						next = append(next, path.Join(rel, name))
					}
				case e.Type().IsRegular():
					if out = append(out, path.Join(rel, name)); len(out) >= most {
						return out
					}
				}
			}
		}
		level = next
	}
	return out
}

func hidden(rel string) bool {
	for p := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(p, ".") || skipDirs[p] {
			return true
		}
	}
	return false
}

// Stat adds sizes and times. Files that are gone are left out.
func Stat(dir string, names []string) []scene3d.File {
	out := make([]scene3d.File, 0, len(names))
	for _, n := range names {
		st, err := os.Lstat(filepath.Join(dir, n))
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		out = append(out, scene3d.File{Rel: n, Size: st.Size(), Mod: st.ModTime()})
	}
	return out
}
