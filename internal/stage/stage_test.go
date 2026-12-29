package stage

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"context-render/internal/live"
	"context-render/internal/scene3d"
)

const tetra = "v 0 0 0\nv 1 0 0\nv 0 1 0\nv 0 0 1\nf 1 3 2\nf 1 2 4\nf 1 4 3\nf 2 3 4\n"

const board = `(kicad_pcb (version 1) (layers (0 "F.Cu" signal) (44 "Edge.Cuts" user))
 (gr_rect (start 0 0) (end 40 30) (layer "Edge.Cuts") (width 0.1)))`

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	old := time.Now().Add(-time.Hour)
	for name, text := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, old, old)
	}
	return dir
}

func options(dir, override string) Options {
	return Options{Name: "p", Path: dir, Override: override, Fallback: func() scene3d.Scene {
		sc, _ := scene3d.Builtin("gear", scene3d.RGB{})
		sc.Label = "ready-made"
		return sc
	}}
}

func TestChoosesTheModel(t *testing.T) {
	ctx := context.Background()
	code := map[string]string{"main.go": "package main", "a.go": "package main"}
	many := map[string]string{"one.obj": tetra}
	for i := range 30 {
		many[fmt.Sprintf("src/f%d.go", i)] = "package src"
	}
	for name, c := range map[string]struct {
		files    map[string]string
		override string
		want     string
	}{
		"code":                {code, "", "2 files · Go"},
		"empty":               {nil, "", "ready-made"},
		"part":                {map[string]string{"case.obj": tetra, "make.py": "x"}, "", "case.obj"},
		"board":               {map[string]string{"hw/b.kicad_pcb": board, "README.md": "x"}, "", "b.kicad_pcb"},
		"one part, much code": {many, "", "31 files · Go"},
		"broken part":         {map[string]string{"case.obj": "nonsense"}, "", "1 file"},
		"city wanted":         {map[string]string{"case.obj": tetra}, "city", "1 file"},
		"built-in wanted":     {code, "server", "Server"},
		"file wanted":         {map[string]string{"a/one.obj": tetra, "b.kicad_pcb": board}, "a/one.obj", "one.obj"},
		"no such model":       {code, "nonsense", "2 files · Go"},
	} {
		st := New(options(project(t, c.files), c.override))
		if st.Take(Picture{W: 40, H: 30}, time.Now()) != nil {
			t.Errorf("%s: a picture before the first look", name)
		}
		if !st.Refresh(ctx) {
			t.Errorf("%s: the first look shows nothing new", name)
		}
		if in, ok := st.Info(); !ok || !strings.HasPrefix(in.Label, c.want) || in.Icon == "" {
			t.Errorf("%s: label %q, want %q", name, in.Label, c.want)
		}
		if im := st.Take(Picture{W: 40, H: 30}, time.Now()); im == nil || im.Rect.Dx() != 40 {
			t.Errorf("%s: no picture", name)
		}
	}
}

func TestFollowsTheProject(t *testing.T) {
	ctx := context.Background()
	dir := project(t, map[string]string{"a.obj": tetra, "b.obj": tetra})
	st := New(options(dir, ""))
	st.Refresh(ctx)
	if st.Refresh(ctx) {
		t.Error("something new although nothing changed")
	}
	os.WriteFile(filepath.Join(dir, "b.obj"), []byte(strings.Replace(tetra, "1 0 0", "3 0 0", 1)), 0o600)
	if !st.Refresh(ctx) {
		t.Error("a saved part was not noticed")
	}
	if in, _ := st.Info(); in.Label != "b.obj" || in.Changed != "b.obj" {
		t.Errorf("after saving b.obj: %+v", in)
	}
	// Half written: the old model stays until the file is whole again.
	os.WriteFile(filepath.Join(dir, "b.obj"), []byte("v 0 0"), 0o600)
	if st.Refresh(ctx) {
		t.Error("a half written part was shown")
	}
	if in, _ := st.Info(); in.Label != "b.obj" {
		t.Errorf("the model changed to %q while its file was written", in.Label)
	}
}

func TestShowsWhatRuns(t *testing.T) {
	st := New(options(project(t, map[string]string{"main.go": "package main"}), ""))
	st.Refresh(context.Background())
	at := time.Now().Add(time.Minute)
	take := func() []byte { return st.Take(Picture{W: 80, H: 60}, at).Pix }
	st.Take(Picture{W: 80, H: 60}, at)
	quiet := take()
	if !bytes.Equal(quiet, take()) || st.Restless(at) {
		t.Error("the model moves although nothing happens")
	}
	idle := []live.Agent{{Tool: "claude", Status: "idle", PID: 1}}
	if !st.SetLive(idle, false) || st.SetLive(idle, false) {
		t.Error("SetLive does not report exactly the changes")
	}
	at = at.Add(time.Minute)
	take() // makes room for the light
	at = at.Add(time.Minute)
	withAgent := take()
	if bytes.Equal(quiet, withAgent) || st.Restless(at) {
		t.Error("an idle agent has no light, or does not rest")
	}
	st.SetLive([]live.Agent{{Tool: "claude", Status: "busy", PID: 1}}, false)
	if !st.Restless(at) || bytes.Equal(withAgent, take()) {
		t.Error("a working agent looks like an idle one")
	}
	st.SetLive(idle, true)
	if bytes.Equal(withAgent, take()) {
		t.Error("a running server is not visible")
	}
	for i, v := range st.Take(Picture{W: 41, H: 30, Plain: true}, at).Pix {
		if i%4 == 3 && v != 0 && v != 255 {
			t.Fatal("a plain picture has see-through parts")
		}
	}
}

// The sidebar draws, looks at files and reports agents at the same time.
func TestAtTheSameTime(t *testing.T) {
	st := New(options(project(t, map[string]string{"a.go": "package a", "b/c.go": "package b"}), ""))
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for j := range 10 {
				switch i {
				case 0:
					st.Refresh(context.Background())
				case 1:
					st.SetLive([]live.Agent{{Tool: "agy", PID: j}}, j%2 == 0)
				default:
					st.Take(Picture{W: 30, H: 20, Spin: true}, time.Now())
					st.Info()
					st.Restless(time.Now())
				}
			}
		})
	}
	wg.Wait()
}

func TestSway(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.model")
	os.WriteFile(file, []byte("name A\nsway 60\nbox 0 0 0 1 1 .1 #ffffff\n"), 0o644)
	st := New(Options{Name: "x", Path: dir, Models: []string{filepath.Join(dir, "none.model"), file}, Fallback: func() scene3d.Scene { return scene3d.Scene{} }})
	st.Refresh(context.Background())
	if in, _ := st.Info(); in.Label != "A" || in.Problem != "" {
		t.Fatalf("on stage: %+v", in)
	}
	// Seen from the side or from behind it would be narrow, or as dark as its
	// back: it never is.
	now := time.Now()
	for range 200 {
		now = now.Add(200 * time.Millisecond)
		im := st.Take(Picture{W: 60, H: 60, Spin: true, Plain: true}, now)
		lo, hi := 60, 0
		for x := range 60 {
			if c := im.NRGBAAt(x, 22); c.A > 0 && c.R > 90 {
				lo, hi = min(lo, x), max(hi, x)
			}
		}
		if hi-lo < 12 {
			t.Fatalf("turned away: only %d wide", hi-lo)
		}
	}
	// A mistake keeps the last good model and is told.
	os.WriteFile(file, []byte("name B\nbocks\n"), 0o644)
	st.Refresh(context.Background())
	if in, _ := st.Info(); in.Label != "A" || !strings.Contains(in.Problem, "line 2") {
		t.Errorf("after a mistake: %+v", in)
	}
}
