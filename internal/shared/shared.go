// Package shared lets sidebars that run at the same time ask a slow question
// once and share the answer, through small files in the user's own temporary
// folder.
package shared

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// Dir is where the answers are kept.
var Dir = os.TempDir

// Get returns the answer called name, asking again when it is older than age.
// A question that failed is not remembered.
func Get(name string, age time.Duration, ask func() (string, error)) (string, error) {
	path := filepath.Join(Dir(), fmt.Sprintf("ctx-%s-%d", name, os.Getuid()))
	if s, ok := read(path, age); ok {
		return s, nil
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return ask()
	}
	defer lock.Close() // also unlocks
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return ask()
	}
	if s, ok := read(path, age); ok { // another sidebar was first
		return s, nil
	}
	s, err := ask()
	if err != nil {
		return "", err
	}
	tmp := path + ".new"
	os.Remove(tmp)
	if f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		_, werr := f.WriteString(s)
		if cerr := f.Close(); werr == nil && cerr == nil {
			os.Rename(tmp, path)
		}
	}
	return s, nil
}

func read(path string, age time.Duration) (string, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return "", false
	}
	if since := time.Since(st.ModTime()); since < 0 || since > age {
		return "", false
	}
	data := make([]byte, st.Size())
	if n, err := f.Read(data); err != nil && st.Size() > 0 || int64(n) != st.Size() {
		return "", false
	}
	return string(data), true
}
