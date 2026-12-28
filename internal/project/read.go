package project

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

var errRefused = errors.New("refused")

// IsEnvFile reports whether a file name looks like it holds secrets from the
// environment. Such files are never opened.
func IsEnvFile(name string) bool {
	n := strings.ToLower(name)
	return n == ".env" || n == ".envrc" || strings.HasPrefix(n, ".env.") || strings.HasSuffix(n, ".env")
}

// readFile reads at most limit bytes of a regular file inside dir. It refuses
// .env files, anything that resolves outside dir (symlinks) and special files.
func readFile(dir, name string, limit int64) (data []byte, truncated bool, err error) {
	if IsEnvFile(filepath.Base(name)) {
		return nil, false, errRefused
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, false, err
	}
	path, err := filepath.EvalSymlinks(filepath.Join(dir, name))
	if err != nil {
		return nil, false, err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, false, errRefused
	}
	if IsEnvFile(filepath.Base(path)) {
		return nil, false, errRefused
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, false, errRefused
	}
	data, err = io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		data, truncated = data[:limit], true
	}
	return data, truncated, err
}

// entries lists a folder, reading at most max names.
func entries(dir string, max int) []os.DirEntry {
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	es, _ := f.ReadDir(max)
	return es
}
