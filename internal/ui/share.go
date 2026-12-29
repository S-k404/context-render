package ui

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"image"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"

	"context-render/internal/system"
)

// share hands pictures to the terminal through shared memory, which Ghostty and
// kitty can read. Sent the usual way, every picture is packed, turned into text
// and unpacked again, which costs more than drawing it.
//
// The picture belongs to placeholder characters in the page. It is replaced
// under them, so between two pictures nothing on the page changes.
type share struct {
	ok     bool // the terminal can do it
	asked  bool
	hi, lo byte // of the picture's number in the terminal
	turn   int
}

const shareTurns = 6 // pictures that may wait for the terminal at once

func (s *share) id() int     { return int(s.hi)<<24 | int(s.lo) }
func (s *share) testID() int { return s.id() + 1 }

func (s *share) memory(turn int) string { return fmt.Sprintf("/ctx-%d-%d", os.Getpid(), turn) }

func shareSeq(options, memory string) string {
	return "\x1b_G" + options + ";" + base64.StdEncoding.EncodeToString([]byte(memory)) + "\x1b\\"
}

// ask finds out whether the terminal reads shared memory. It answers with a
// message that heard takes.
func (s *share) ask() tea.Cmd {
	if s.asked || os.Getenv("TMUX") != "" {
		return nil
	}
	s.asked = true
	var b [2]byte
	rand.Read(b[:])
	s.hi, s.lo = max(b[0], 1), min(max(b[1], 1), 250)
	name := s.memory(shareTurns)
	m, err := system.Share(name, 4)
	if err != nil {
		return nil
	}
	m.Close()
	return tea.Raw(shareSeq(fmt.Sprintf("a=q,t=s,f=32,s=1,v=1,S=4,i=%d", s.testID()), name))
}

func (s *share) heard(id int, answer string) {
	if s.asked && id == s.testID() {
		s.ok = answer == "OK"
		system.Unshare(s.memory(shareTurns))
	}
}

// picture returns memory to draw the next picture into, and what tells the
// terminal to show it. It returns nil when there is no memory.
func (s *share) picture(w, h, cols, rows int) (im *image.NRGBA, m *system.Memory, seq string) {
	name := s.memory(s.turn)
	s.turn = (s.turn + 1) % shareTurns
	m, err := system.Share(name, w*h*4)
	if err != nil {
		return nil, nil, ""
	}
	im = &image.NRGBA{Pix: m.Data, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
	return im, m, shareSeq(fmt.Sprintf("a=T,q=2,t=s,f=32,s=%d,v=%d,S=%d,i=%d,p=1,U=1,c=%d,r=%d", w, h, w*h*4, s.id(), cols, rows), name)
}

// rows returns the placeholders that the picture shows on.
func (s *share) rows(cols, rows int) []string {
	out := make([]string, rows)
	for y := range out {
		var b strings.Builder
		fmt.Fprintf(&b, "\x1b[38;5;%dm", s.lo)
		for x := range cols {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(kitty.Diacritic(y))
			b.WriteRune(kitty.Diacritic(x))
			b.WriteRune(kitty.Diacritic(int(s.hi)))
		}
		b.WriteString("\x1b[39m")
		out[y] = b.String()
	}
	return out
}

// free removes the names of memory that the terminal has not read.
func (s *share) free() {
	for i := range shareTurns + 1 {
		system.Unshare(s.memory(i))
	}
}

// end returns what takes the picture out of the terminal.
func (s *share) end() string {
	if !s.ok {
		return ""
	}
	return fmt.Sprintf("\x1b_Ga=d,d=I,q=2,i=%d\x1b\\", s.id())
}
