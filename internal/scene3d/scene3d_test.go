package scene3d

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestAllBuiltinsRenderCleanly(t *testing.T) {
	accent := RGB{80, 210, 245}
	for _, name := range BuiltinNames() {
		sc, ok := Builtin(name, accent)
		if !ok {
			t.Fatalf("Builtin(%q) missing", name)
		}
		for _, sz := range [][2]int{{20, 6}, {36, 10}, {41, 11}, {60, 14}} {
			cols, rows := sz[0], sz[1]
			f1 := sc.RenderFrame(cols, rows, 0.4)
			f2 := sc.RenderFrame(cols, rows, 1.8)
			if len(f1) != rows || len(f2) != rows {
				t.Fatalf("%s %dx%d: got %d/%d rows", name, cols, rows, len(f1), len(f2))
			}
			nonBlank := false
			for _, l := range f1 {
				if w := ansi.StringWidth(l); w > cols {
					t.Errorf("%s %dx%d: line width %d > %d", name, cols, rows, w, cols)
				}
				if strings.TrimSpace(ansi.Strip(l)) != "" {
					nonBlank = true
				}
			}
			if !nonBlank {
				t.Errorf("%s %dx%d: frame is completely blank", name, cols, rows)
			}
			if strings.Join(f1, "\n") == strings.Join(f2, "\n") {
				t.Errorf("%s %dx%d: frame did not change across rotation", name, cols, rows)
			}
		}
	}
}

func TestClassifyDomains(t *testing.T) {
	cases := map[string]string{
		// Minecraft
		"mc-server":       "voxel",
		"Minecraft World": "voxel",
		"modded-ships":    "voxel",
		// Music / audio
		"Music Player":  "audio",
		"drum-sampler":  "audio",
		"my-tts-mcp":    "audio",
		"midi-keyboard": "audio",
		// University / study
		"Course Notes": "study",
		"exam-planner": "study",
		// Hardware
		"Arduino-Clock":         "circuit",
		"Pi-5-Fan":              "circuit",
		"thermal-camera":        "circuit",
		"Solder Pad Silkscreen": "circuit",
		// AI agents
		"agents-board": "agents",
		"agent-notes":  "agents",
		// Networking
		"HomeRouter":        "router",
		"Office networking": "router",
		"mail-forwarding":   "router",
		// Files / editing
		"manga-sorter":  "files",
		"bulk-download": "files",
		"Photo-Backups": "files",
		"font-fixes":    "files",
		// Everything else
		"Cloudflare-Page":      "globe",
		"serv":                 "server",
		"Loyalty Wallet":       "card",
		"modded-wiki-guide":    "book",
		"context-render":       "terminal",
		"comfy-nodes":          "prism",
		"Reverse-Engineer-Kit": "gear",
		"Github Helper":        "gear",
		"app-installers":       "gear",
		"FlightBoard":          "airplane",
		"Water usage meter":    "droplet",
		"Apps":                 "coding",
	}
	for proj, want := range cases {
		got := Classify(Hint{Name: proj})
		if got.Kind != want {
			t.Errorf("Classify(%q) = %q, want %q", proj, got.Kind, want)
		}
	}

	// Purpose text alone must not turn a Minecraft server manager into "a server".
	if got := Classify(Hint{Name: "minecraft-panel", Purpose: "Self-hosted, invite-only, zero-telemetry game server management"}); got.Kind != "voxel" {
		t.Errorf("minecraft-panel with purpose = %q", got.Kind)
	}
	// File types decide when the name says nothing.
	for want, e := range map[string]Exts{
		"modelling": {Model3D: 5},
		"voxel":     {Minecraft: 1},
		"coding":    {Code: 12},
		"files":     {Image: 30},
	} {
		if got := Classify(Hint{Name: "untitled", Exts: e}); got.Kind != want {
			t.Errorf("Exts %+v = %q, want %q", e, got.Kind, want)
		}
	}
	if got := Classify(Hint{Name: "untitled"}); got.Kind != "polyhedron" {
		t.Errorf("no signals = %q", got.Kind)
	}
}

func TestScanExts(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "parts", "v2"), 0o755)
	os.MkdirAll(filepath.Join(dir, "node_modules", "x"), 0o755)
	for _, f := range []string{"main.go", "parts/a.stl", "parts/v2/b.3mf", "parts/v2/c.STL", "node_modules/x/y.js", "song.mp3", "pack.mcmeta"} {
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	e := ScanExts(dir)
	if e.Model3D != 3 || e.Code != 1 || e.Audio != 1 || e.Minecraft != 1 {
		t.Fatalf("ScanExts = %+v", e)
	}
}

func TestClassifyOverrideAndCustomFiles(t *testing.T) {
	dir := t.TempDir()
	obj := filepath.Join(dir, "tetra.obj")
	os.WriteFile(obj, []byte(`
v 0 1 0
v -1 -1 1
v 1 -1 1
v 0 -1 -1
f 1 2 3
f 1 3 4
f 1 4 2
f 2 4 3
`), 0o644)

	sc := Classify(Hint{Name: "anything", Path: dir, Override: "tetra.obj"})
	if sc.Kind != "custom" || sc.Label != "tetra" {
		t.Fatalf("custom OBJ: %+v", sc)
	}
	if lines := sc.RenderFrame(24, 8, 0.5); len(lines) != 8 {
		t.Fatalf("custom OBJ render: %d rows", len(lines))
	}

	// Binary STL with 1 triangle.
	stl := filepath.Join(dir, "tri.stl")
	buf := make([]byte, 84+50)
	binary.LittleEndian.PutUint32(buf[80:84], 1)
	putF := func(off int, v float32) { binary.LittleEndian.PutUint32(buf[off:off+4], math.Float32bits(v)) }
	putF(84+12, 0)
	putF(84+16, 0)
	putF(84+20, 1)
	putF(84+24, 1)
	putF(84+28, 0)
	putF(84+32, -1)
	putF(84+36, -1)
	putF(84+40, 0)
	putF(84+44, -1)
	os.WriteFile(stl, buf, 0o644)

	m, err := LoadPart(stl, RGB{120, 200, 255})
	if err != nil || len(m.Tris) != 1 || m.Tris[0].N == nil {
		t.Fatalf("binary STL: %v, %d triangles", err, len(m.Tris))
	}

	// Built-in override takes precedence.
	sc3 := Classify(Hint{Name: "Loyalty Wallet", Override: "airplane"})
	if sc3.Kind != "airplane" {
		t.Fatalf("override ignored: %q", sc3.Kind)
	}
}
