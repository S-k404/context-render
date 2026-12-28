package host

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

func ttyKey(tty string) string {
	s := strings.TrimPrefix(strings.TrimSpace(tty), "/dev/")
	return unsafeFile.ReplaceAllString(s, "_")
}

// SignalPath returns the per-terminal file that hooks write to when switching
// an already-open sidebar's selected project without stealing keyboard focus.
func SignalPath(pairTTY string) string {
	k := ttyKey(pairTTY)
	if k == "" {
		return ""
	}
	return filepath.Join(os.TempDir(), "ctx-focus-"+k)
}

// WriteSignal tells a running sidebar paired with pairTTY to select dir.
func WriteSignal(pairTTY, dir, source string) error {
	p := SignalPath(pairTTY)
	if p == "" || dir == "" {
		return nil
	}
	content := dir + "\n" + source + "\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		return err
	}
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	return nil
}

// TryLockOpen debounces rapid auto-open triggers (for example when both zsh
// preexec and a SessionStart hook fire within a second) so only one sidebar is
// opened per terminal tab.
func TryLockOpen(pairTTY string, ttl time.Duration) bool {
	k := ttyKey(pairTTY)
	if k == "" {
		return true
	}
	p := filepath.Join(os.TempDir(), "ctx-open-"+k+".lock")
	if st, err := os.Stat(p); err == nil {
		if time.Since(st.ModTime()) < ttl {
			return false
		}
		_ = os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
