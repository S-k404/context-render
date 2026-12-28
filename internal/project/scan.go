// Package project finds projects and reads what the sidebar shows about them.
// Nothing here writes to disk.
package project

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Project struct {
	Name string // folder name, unsanitised
	Path string
}

// Scan returns every sub-folder of the roots, sorted by name. Loose files and
// hidden folders are skipped. Unreadable roots are skipped.
func Scan(roots, ignore []string) []Project {
	var out []Project
	seen := map[string]bool{}
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, ".") || ignored(name, ignore) {
				continue
			}
			path := filepath.Join(root, name)
			if !e.IsDir() {
				if e.Type()&os.ModeSymlink == 0 {
					continue
				}
				if st, err := os.Stat(path); err != nil || !st.IsDir() {
					continue
				}
			}
			if !seen[path] {
				seen[path] = true
				out = append(out, Project{Name: name, Path: path})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Project) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

func ignored(name string, patterns []string) bool {
	for _, p := range patterns {
		if ok, err := filepath.Match(p, name); p == name || (err == nil && ok) {
			return true
		}
	}
	return false
}

// Containing returns the index of the project that holds dir, or -1. A
// sub-folder counts as its top-level project. Files are compared by identity,
// so symlinks and case differences on macOS do not matter.
func Containing(projects []Project, dir string) int {
	if !filepath.IsAbs(dir) {
		return -1
	}
	infos := make([]os.FileInfo, len(projects))
	for i, p := range projects {
		infos[i], _ = os.Stat(p.Path)
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		// Try the path as given first, so that a symlinked project keeps its name.
		if i := walkUp(projects, infos, dir); i >= 0 {
			return i
		}
		return walkUp(projects, infos, real)
	}
	return walkUp(projects, infos, dir)
}

func walkUp(projects []Project, infos []os.FileInfo, dir string) int {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		for i, p := range projects {
			if p.Path == d {
				return i
			}
		}
		if st, err := os.Stat(d); err == nil {
			for i := range projects {
				if infos[i] != nil && os.SameFile(st, infos[i]) {
					return i
				}
			}
		}
		if d == filepath.Dir(d) {
			return -1
		}
	}
}
