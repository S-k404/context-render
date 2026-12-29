package shared

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAskedOnce(t *testing.T) {
	dir := t.TempDir()
	Dir = func() string { return dir }
	var asked atomic.Int32
	ask := func() (string, error) {
		asked.Add(1)
		time.Sleep(20 * time.Millisecond)
		return "yes", nil
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if s, err := Get("q", time.Minute, ask); s != "yes" || err != nil {
				t.Errorf("got %q, %v", s, err)
			}
		})
	}
	wg.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
	time.Sleep(5 * time.Millisecond)
	if Get("q", time.Millisecond, ask); asked.Load() != 2 {
		t.Error("an old answer was used")
	}
	if _, err := Get("bad", time.Minute, func() (string, error) { return "", errors.New("no") }); err == nil {
		t.Error("the error was lost")
	}
	if s, _ := Get("bad", time.Minute, func() (string, error) { return "", nil }); s != "" {
		t.Errorf("got %q", s)
	}
	if _, err := Get("bad", time.Minute, func() (string, error) { return "", errors.New("asked again") }); err != nil {
		t.Error("an empty answer was not remembered")
	}
}
