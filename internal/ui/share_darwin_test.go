package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"context-render/internal/system"
)

func TestPicturesThroughSharedMemory(t *testing.T) {
	t.Setenv("TMUX", "")
	m, _ := onStage(t, tea.ImageProtocolKitty)
	defer m.Close()
	sh := &m.show.share
	if !sh.asked || sh.ok || len(m.pictures()) != 1 {
		t.Fatal("before the terminal answers, pictures go the usual way")
	}
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: sh.testID()}, Payload: []byte("EBADF")})
	if sh.ok {
		t.Fatal("a refusal counted as a yes")
	}
	m.Update(uv.KittyGraphicsEvent{Options: kitty.Options{ID: sh.testID()}, Payload: []byte("OK")})
	m.show.waiting = false
	msg := m.takeFrame()().(frameMsg)
	if msg.im != nil || !strings.Contains(msg.seq, "t=s") || len(msg.seq) > 200 {
		t.Fatalf("the picture was not shared: %.80q", msg.seq)
	}
	m.Update(msg)
	if len(m.pictures()) != 0 {
		t.Error("the picture is sent twice")
	}
	lines := strings.Split(m.Screen(), "\n")
	n := 0
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > m.width {
			t.Errorf("line %d is %d columns wide", i, w)
		}
		if c := strings.Count(l, string(kitty.Placeholder)); c > 0 {
			n++
			if w := ansi.StringWidth(l); c != m.pageWidth() || w != c {
				t.Errorf("line %d: %d placeholders, %d columns", i, c, w)
			}
		}
	}
	if n != m.visualRows() {
		t.Errorf("%d rows of placeholders, want %d", n, m.visualRows())
	}
	before := m.Screen()
	m.show.waiting = false
	m.Update(m.takeFrame()())
	if m.Screen() != before {
		t.Error("the page changes with every picture")
	}
	name := sh.memory(sh.turn - 1)
	if !strings.Contains(sh.end(), "a=d") {
		t.Error("the picture stays in the terminal")
	}
	m.Close()
	if mem, err := system.Share(name, 4); err != nil {
		t.Error("the memory was not let go:", err)
	} else {
		mem.Close()
		system.Unshare(name)
	}
}
