package scene3d

import "math"

// Scene describes a project's rotating 3D visual.
type Scene struct {
	Kind     string // model id: airplane, voxel, circuit, ...
	Icon     string // short glyph for the caption
	Label    string // human-readable theme label (e.g. "Aviation")
	BaseTilt float64
	// Build returns the normalized mesh at animation phase (radians).
	// Static models return their precomputed mesh; dynamic ones animate parts.
	Build func(phase float64) Mesh
}

// RenderFrame renders one frame of the scene at the given phase.
func (s Scene) RenderFrame(cols, rows int, phase float64) []string {
	if s.Build == nil {
		return nil
	}
	if cols < 6 || rows < 3 {
		return nil
	}
	return HalfBlocks(Shot{
		W: cols, H: rows * 2, Samples: 3, RotY: phase, Tilt: s.Tilt(phase),
		Meshes: []Mesh{s.Build(phase)},
	}.Take())
}

// Tilt is how far the scene leans towards the viewer at a phase.
func (s Scene) Tilt(phase float64) float64 { return s.BaseTilt + 0.08*math.Sin(phase*0.5) }

func staticScene(kind, icon, label string, tilt float64, mesh Mesh) Scene {
	mesh.Normalize(0.92)
	return Scene{
		Kind: kind, Icon: icon, Label: label, BaseTilt: tilt,
		Build: func(float64) Mesh { return mesh },
	}
}

// Builtin returns a named 3D scene, or false if unknown.
func Builtin(kind string, accent RGB) (Scene, bool) {
	switch kind {
	case "airplane":
		return airplaneScene(), true
	case "voxel":
		return voxelScene(), true
	case "circuit":
		return circuitScene(), true
	case "audio":
		return audioScene(), true
	case "agents":
		return agentsScene(), true
	case "router":
		return routerScene(), true
	case "globe":
		return globeScene(), true
	case "server":
		return serverScene(), true
	case "card":
		return cardScene(), true
	case "book":
		return bookScene(), true
	case "terminal":
		return terminalScene(), true
	case "prism":
		return prismScene(), true
	case "gear":
		return gearScene(), true
	case "droplet":
		return dropletScene(), true
	case "polyhedron":
		return polyhedronScene(accent, "Project"), true
	case "study":
		return studyScene(), true
	case "modelling":
		return modellingScene(), true
	case "files":
		return filesScene(), true
	case "coding":
		return codingScene(accent, "Software / Coding"), true
	}
	return Scene{}, false
}

// BuiltinNames lists all built-in 3D model names.
func BuiltinNames() []string {
	return []string{
		"voxel", "audio", "modelling", "study", "coding", "files",
		"circuit", "agents", "router", "globe", "server", "book",
		"prism", "airplane", "card", "terminal", "gear", "droplet", "polyhedron",
	}
}

// 1. Airplane / Jet (Aviation, Flight trackers, Modded planes)
func airplaneScene() Scene {
	body := Material{Color: RGB{228, 236, 246}, Specular: 0.7}
	wing := Material{Color: RGB{56, 152, 240}, Specular: 0.55, TwoSided: true}
	stripe := Material{Color: RGB{240, 84, 79}, Specular: 0.45, TwoSided: true}
	glass := Material{Color: RGB{72, 224, 248}, Specular: 0.95, Emissive: 0.25}
	dark := Material{Color: RGB{52, 62, 78}, Specular: 0.4}
	glow := Material{Color: RGB{255, 160, 56}, Emissive: 0.92}

	var base Mesh
	// Fuselage along Z (+Z nose, -Z tail).
	var fuse Mesh
	fuse.AddCylinder(Vec3{0, 0, 0}, 0.21, 0.21, 1.55, 10, body)
	fuse.Transform(func(v Vec3) Vec3 { return v.RotX(math.Pi / 2) })
	base.Append(fuse)

	// Pointed nose cone at +Z.
	var nose Mesh
	nose.AddCylinder(Vec3{0, 0, 0}, 0.21, 0.02, 0.55, 10, stripe)
	nose.Transform(func(v Vec3) Vec3 { return v.RotX(math.Pi / 2).Add(Vec3{0, 0, 1.05}) })
	base.Append(nose)

	// Tapered tail cone at -Z.
	var tailCone Mesh
	tailCone.AddCylinder(Vec3{0, 0, 0}, 0.05, 0.21, 0.45, 10, body)
	tailCone.Transform(func(v Vec3) Vec3 { return v.RotX(math.Pi / 2).Add(Vec3{0, 0, -0.98}) })
	base.Append(tailCone)

	// Cockpit canopy.
	base.AddBox(Vec3{0, 0.17, 0.48}, Vec3{0.24, 0.15, 0.46}, glass)

	// Swept main wings (thickened slabs).
	for _, s := range []float64{-1, 1} {
		// Upper & lower swept surfaces.
		rootF := Vec3{s * 0.16, 0.02, 0.34}
		rootB := Vec3{s * 0.16, 0.02, -0.26}
		tipF := Vec3{s * 1.38, -0.04, -0.20}
		tipB := Vec3{s * 1.32, -0.04, -0.50}
		if s > 0 {
			base.AddQuad(rootF, tipF, tipB, rootB, wing)
		} else {
			base.AddQuad(rootB, tipB, tipF, rootF, wing)
		}
		// Under-wing twin engine pods + glowing exhaust.
		base.AddBox(Vec3{s * 0.56, -0.11, 0.02}, Vec3{0.16, 0.14, 0.44}, dark)
		base.AddBox(Vec3{s * 0.56, -0.11, -0.22}, Vec3{0.11, 0.10, 0.08}, glow)
	}

	// Vertical tail fin.
	base.AddQuad(
		Vec3{0, 0.12, -0.55}, Vec3{0, 0.10, -1.12},
		Vec3{0, 0.72, -1.24}, Vec3{0, 0.68, -0.92},
		stripe,
	)
	// Horizontal tail stabilizers.
	for _, s := range []float64{-1, 1} {
		base.AddQuad(
			Vec3{s * 0.06, 0.05, -0.78}, Vec3{s * 0.62, 0.05, -1.04},
			Vec3{s * 0.58, 0.05, -1.20}, Vec3{s * 0.06, 0.05, -1.10},
			wing,
		)
	}
	base.Normalize(0.92)
	return Scene{
		Kind: "airplane", Icon: "✈", Label: "Aviation", BaseTilt: 0.36,
		Build: func(phase float64) Mesh {
			// Gentle banking roll as it circles.
			roll := 0.18 * math.Sin(phase)
			m := Mesh{Tris: make([]Tri, len(base.Tris))}
			copy(m.Tris, base.Tris)
			m.Transform(func(v Vec3) Vec3 { return v.RotZ(roll) })
			return m
		},
	}
}

// 2. Voxel Block (Minecraft servers, Fabric mods, voxel worlds)
func voxelScene() Scene {
	grassTop := Material{Color: RGB{78, 208, 92}, Specular: 0.25}
	grassSide := Material{Color: RGB{64, 184, 78}, Specular: 0.2}
	dirt := Material{Color: RGB{146, 98, 62}, Specular: 0.15}
	stone := Material{Color: RGB{118, 126, 138}, Specular: 0.2}
	diamond := Material{Color: RGB{68, 240, 246}, Specular: 0.9, Emissive: 0.65}
	emerald := Material{Color: RGB{56, 245, 132}, Specular: 0.9, Emissive: 0.55}

	var core Mesh
	// Dirt base + stone bottom layer + lush grass cap.
	core.AddBox(Vec3{0, -0.34, 0}, Vec3{1.05, 0.32, 1.05}, stone)
	core.AddBox(Vec3{0, 0.04, 0}, Vec3{1.05, 0.48, 1.05}, dirt)
	core.AddBoxFaceColors(Vec3{0, 0.39, 0}, Vec3{1.08, 0.24, 1.08},
		[6]Material{grassTop, dirt, grassSide, grassSide, grassSide, grassSide})

	// Sparkling diamond ore studs on the stone sides.
	for _, p := range []Vec3{
		{0.53, -0.32, 0.20}, {-0.53, -0.28, -0.18}, {0.22, -0.36, 0.53}, {-0.20, -0.30, -0.53},
	} {
		core.AddBox(p, Vec3{0.14, 0.14, 0.14}, diamond)
	}
	// Tiny green voxel grass tufts on top.
	core.AddBox(Vec3{-0.22, 0.57, 0.16}, Vec3{0.26, 0.14, 0.26}, grassTop)
	core.AddBox(Vec3{0.26, 0.55, -0.22}, Vec3{0.20, 0.10, 0.20}, grassTop)
	fit := core.Fit(0.8)
	core.Transform(fit)

	return Scene{
		Kind: "voxel", Icon: "▣", Label: "Minecraft", BaseTilt: 0.42,
		Build: func(phase float64) Mesh {
			m := core.clone(24)
			// Floating emerald mini-voxel bobbing above.
			bob := 0.12 * math.Sin(phase*2)
			var orb Mesh
			orb.AddBox(Vec3{0, 0, 0}, Vec3{0.26, 0.26, 0.26}, emerald)
			orb.Transform(func(v Vec3) Vec3 {
				return fit(v.RotY(-phase * 1.5).RotX(0.5).Add(Vec3{0.6, 0.72 + bob, 0.25}))
			})
			m.Append(orb)
			return m
		},
	}
}

// 3. Hardware PCB / Single-Board Computer (Raspberry Pi, Arduino, PCB, USB hardware)
func circuitScene() Scene {
	pcb := Material{Color: RGB{28, 138, 84}, Specular: 0.35}
	pcbEdge := Material{Color: RGB{42, 168, 102}, Specular: 0.3}
	chip := Material{Color: RGB{36, 42, 52}, Specular: 0.55}
	metal := Material{Color: RGB{196, 206, 218}, Specular: 0.85}
	gold := Material{Color: RGB{234, 194, 72}, Specular: 0.9}
	copper := Material{Color: RGB{220, 146, 68}, Specular: 0.7}

	var board Mesh
	board.AddBoxFaceColors(Vec3{0, -0.08, 0}, Vec3{1.55, 0.12, 1.12},
		[6]Material{pcb, pcb, pcbEdge, pcbEdge, pcbEdge, pcbEdge})
	// Main SoC / MCU chip + heatsink fins.
	board.AddBox(Vec3{-0.05, 0.06, 0.02}, Vec3{0.52, 0.16, 0.52}, chip)
	for i := -2; i <= 2; i++ {
		board.AddBox(Vec3{-0.05 + float64(i)*0.10, 0.20, 0.02}, Vec3{0.04, 0.14, 0.46}, metal)
	}
	// GPIO gold pin header strip along back edge.
	for i := -5; i <= 5; i++ {
		board.AddBox(Vec3{float64(i) * 0.11, 0.08, -0.42}, Vec3{0.045, 0.20, 0.08}, gold)
	}
	// Silver USB / Ethernet port blocks on right edge.
	board.AddBox(Vec3{0.62, 0.10, -0.22}, Vec3{0.34, 0.24, 0.28}, metal)
	board.AddBox(Vec3{0.62, 0.10, 0.22}, Vec3{0.34, 0.24, 0.28}, metal)
	// Copper trace accents.
	board.AddBox(Vec3{-0.52, 0.00, 0.22}, Vec3{0.34, 0.04, 0.14}, copper)
	fit := board.Fit(0.9)
	board.Transform(fit)

	return Scene{
		Kind: "circuit", Icon: "⬡", Label: "Hardware / Electronics", BaseTilt: 0.50,
		Build: func(phase float64) Mesh {
			m := board.clone(24)
			// Pulsing status LED.
			pulse := 0.5 + 0.5*math.Sin(phase*3.0)
			ledCol := lerpRGB(RGB{40, 180, 90}, RGB{120, 255, 160}, pulse)
			var leds Mesh
			leds.AddBox(Vec3{-0.60, 0.06, -0.34}, Vec3{0.12, 0.12, 0.12},
				Material{Color: ledCol, Emissive: 0.45 + 0.5*pulse})
			leds.AddBox(Vec3{-0.60, 0.06, -0.14}, Vec3{0.10, 0.10, 0.10},
				Material{Color: RGB{255, 92, 76}, Emissive: 0.75})
			leds.Transform(fit)
			m.Append(leds)
			return m
		},
	}
}

// 4. Audio Equalizer / Studio Deck (Music visualiser, sampler, TTS, lyrics)
func audioScene() Scene {
	deck := Material{Color: RGB{40, 46, 62}, Specular: 0.55}
	trim := Material{Color: RGB{96, 108, 134}, Specular: 0.65}
	barCols := [5]RGB{
		{54, 232, 248},  // cyan
		{72, 162, 255},  // electric blue
		{154, 108, 255}, // violet
		{242, 92, 184},  // magenta
		{255, 178, 66},  // warm amber
	}
	baseHeights := [5]float64{0.55, 0.92, 1.15, 0.80, 0.62}

	return Scene{
		Kind: "audio", Icon: "♫", Label: "Audio / Music", BaseTilt: 0.34,
		Build: func(phase float64) Mesh {
			var m Mesh
			m.AddBox(Vec3{0, -0.48, 0}, Vec3{1.56, 0.18, 0.76}, deck)
			m.AddBox(Vec3{0, -0.37, 0}, Vec3{1.48, 0.05, 0.68}, trim)
			for i := range 5 {
				x := -0.56 + float64(i)*0.28
				wave := 0.30 * math.Sin(phase*2.4+float64(i)*1.15)
				h := max(0.24, baseHeights[i]+wave)
				mat := Material{Color: barCols[i], Specular: 0.7, Emissive: 0.32}
				m.AddBox(Vec3{x, -0.34 + h/2, 0}, Vec3{0.20, h, 0.32}, mat)
				// Glowing peak cap floating slightly above each bar.
				capMat := Material{Color: lerpRGB(barCols[i], RGB{255, 255, 255}, 0.45), Emissive: 0.88}
				m.AddBox(Vec3{x, -0.34 + h + 0.09, 0}, Vec3{0.20, 0.06, 0.32}, capMat)
			}
			// Fixed scale keeps the base rock-steady as bars pulse.
			m.Transform(func(v Vec3) Vec3 { return v.Scale(0.74) })
			return m
		},
	}
}

// 5. Multi-Agent Core (Agents Deck, Agent Ops, AI Orchestrators)
func agentsScene() Scene {
	coreTop := Material{Color: RGB{148, 108, 255}, Specular: 0.85, Emissive: 0.25}
	coreBot := Material{Color: RGB{88, 72, 218}, Specular: 0.8, Emissive: 0.18}
	ringMat := Material{Color: RGB{92, 168, 232}, Specular: 0.7, Emissive: 0.22}
	sats := [3]RGB{
		{64, 236, 224}, // cyan agent
		{92, 238, 134}, // green agent
		{255, 178, 76}, // amber agent
	}

	var base Mesh
	base.AddOctahedron(Vec3{0, 0, 0}, 0.42, 0.62, 0.42, coreTop, coreBot)
	var r1 Mesh
	r1.AddTorus(Vec3{0, 0, 0}, 0.86, 0.035, 22, 6, ringMat)
	r1.Transform(func(v Vec3) Vec3 { return v.RotX(0.45).RotZ(0.25) })
	base.Append(r1)
	var r2 Mesh
	r2.AddTorus(Vec3{0, 0, 0}, 0.76, 0.03, 20, 6, Material{Color: RGB{188, 122, 255}, Emissive: 0.2})
	r2.Transform(func(v Vec3) Vec3 { return v.RotX(-0.62).RotZ(-0.35) })
	base.Append(r2)

	return Scene{
		Kind: "agents", Icon: "✦", Label: "AI Agents", BaseTilt: 0.28,
		Build: func(phase float64) Mesh {
			m := Mesh{Tris: make([]Tri, len(base.Tris), len(base.Tris)+96)}
			copy(m.Tris, base.Tris)
			for i, col := range sats {
				a := phase*1.4 + float64(i)*(2*math.Pi/3)
				pos := Vec3{0.86 * math.Cos(a), 0, 0.86 * math.Sin(a)}.RotX(0.45).RotZ(0.25)
				mat := Material{Color: col, Specular: 0.9, Emissive: 0.55}
				m.AddOctahedron(pos, 0.15, 0.15, 0.15, mat, mat)
			}
			m.Transform(func(v Vec3) Vec3 { return v.Scale(0.84) })
			return m
		},
	}
}

// 6. Wireless Router (routers, networking, mail forwarding)
func routerScene() Scene {
	chassis := Material{Color: RGB{48, 56, 72}, Specular: 0.6}
	topPlate := Material{Color: RGB{68, 80, 102}, Specular: 0.65}
	ant := Material{Color: RGB{186, 198, 214}, Specular: 0.8}
	led := Material{Color: RGB{64, 242, 188}, Emissive: 0.92}

	var base Mesh
	base.AddBoxFaceColors(Vec3{0, -0.38, 0}, Vec3{1.32, 0.26, 0.86},
		[6]Material{topPlate, chassis, chassis, chassis, chassis, chassis})
	// Front glowing status LEDs.
	for i := -2; i <= 2; i++ {
		c := led
		if i == 2 {
			c = Material{Color: RGB{76, 180, 255}, Emissive: 0.92}
		}
		base.AddBox(Vec3{float64(i) * 0.20, -0.36, 0.44}, Vec3{0.08, 0.06, 0.04}, c)
	}
	// Dual upright antennas.
	base.AddCylinder(Vec3{-0.46, 0.18, -0.26}, 0.055, 0.035, 0.96, 8, ant)
	base.AddCylinder(Vec3{0.46, 0.18, -0.26}, 0.055, 0.035, 0.96, 8, ant)

	return Scene{
		Kind: "router", Icon: "◎", Label: "Networking", BaseTilt: 0.34,
		Build: func(phase float64) Mesh {
			m := Mesh{Tris: make([]Tri, len(base.Tris), len(base.Tris)+96)}
			copy(m.Tris, base.Tris)
			// Rising wireless signal rings above the antennas.
			for i := range 2 {
				t := math.Mod(phase*0.35+float64(i)*0.5, 1.0)
				r := 0.22 + t*0.56
				y := 0.22 + t*0.52
				col := lerpRGB(RGB{64, 244, 232}, RGB{72, 146, 255}, t)
				m.AddTorus(Vec3{0, y, -0.10}, r, 0.032, 18, 5, Material{Color: col, Emissive: 0.65})
			}
			m.Transform(func(v Vec3) Vec3 { return v.Scale(0.86) })
			return m
		},
	}
}

// 7. Geodesic Globe (Websites, Cloud, Campus Portals, Scrapers)
func globeScene() Scene {
	ocean := Material{Color: RGB{36, 118, 224}, Specular: 0.65}
	deep := Material{Color: RGB{26, 88, 188}, Specular: 0.5}
	land := Material{Color: RGB{68, 208, 120}, Specular: 0.25}
	ice := Material{Color: RGB{218, 238, 252}, Specular: 0.5}
	ring := Material{Color: RGB{255, 206, 84}, Specular: 0.85, Emissive: 0.35}

	var m Mesh
	m.AddSphere(Vec3{0, 0, 0}, 0.72, 8, 14, func(d Vec3) Material {
		if math.Abs(d.Y) > 0.82 {
			return ice
		}
		// Simple procedural continent pattern.
		n := math.Sin(d.X*3.1+0.4)*math.Cos(d.Z*2.7-0.3) + 0.5*math.Sin(d.Y*4.2+d.X*2.0)
		if n > 0.24 {
			return land
		}
		if n < -0.35 {
			return deep
		}
		return ocean
	})
	var orbit Mesh
	orbit.AddTorus(Vec3{0, 0, 0}, 0.96, 0.032, 24, 6, ring)
	orbit.Transform(func(v Vec3) Vec3 { return v.RotX(0.38).RotZ(-0.28) })
	m.Append(orbit)
	return staticScene("globe", "◉", "Website / Web", 0.28, m)
}

// 8. Server Rack Tower (Game servers, hosting, infrastructure, installers)
func serverScene() Scene {
	frame := Material{Color: RGB{56, 64, 80}, Specular: 0.6}
	blade := Material{Color: RGB{86, 98, 118}, Specular: 0.7}
	ledG := Material{Color: RGB{66, 242, 134}, Emissive: 0.9}
	ledC := Material{Color: RGB{64, 218, 255}, Emissive: 0.9}
	ledA := Material{Color: RGB{255, 196, 68}, Emissive: 0.9}

	var m Mesh
	// Outer rack frame.
	m.AddBox(Vec3{0, 0, 0}, Vec3{0.92, 1.48, 0.84}, frame)
	// Three distinct server blades protruding slightly in front.
	for i := range 3 {
		y := -0.44 + float64(i)*0.44
		m.AddBox(Vec3{0, y, 0.05}, Vec3{0.82, 0.30, 0.82}, blade)
		m.AddBox(Vec3{-0.24, y, 0.47}, Vec3{0.26, 0.07, 0.04}, ledC)
		c := ledG
		if i == 1 {
			c = ledA
		}
		m.AddBox(Vec3{0.24, y, 0.47}, Vec3{0.09, 0.09, 0.04}, c)
	}
	// Top beacon.
	m.AddCylinder(Vec3{0, 0.82, 0}, 0.14, 0.10, 0.16, 8, ledC)
	return staticScene("server", "▤", "Servers / Hosting", 0.30, m)
}

// 9. Smart Card (Card Wallet, Payments, Passes)
func cardScene() Scene {
	body := Material{Color: RGB{72, 86, 218}, Specular: 0.75}
	edge := Material{Color: RGB{140, 158, 255}, Specular: 0.85}
	gold := Material{Color: RGB{248, 204, 78}, Specular: 0.95, Emissive: 0.18}
	stripe := Material{Color: RGB{28, 32, 44}, Specular: 0.3}
	accent := Material{Color: RGB{255, 108, 152}, Specular: 0.6, Emissive: 0.25}

	var m Mesh
	m.AddBoxFaceColors(Vec3{0, 0, 0}, Vec3{1.56, 0.98, 0.11},
		[6]Material{edge, edge, body, body, edge, edge})
	// Front EMV gold chip.
	m.AddBox(Vec3{-0.42, 0.08, 0.065}, Vec3{0.32, 0.24, 0.03}, gold)
	// Front embossed number bar + brand badge.
	m.AddBox(Vec3{-0.08, -0.22, 0.062}, Vec3{0.96, 0.09, 0.02}, edge)
	m.AddBox(Vec3{0.48, 0.26, 0.065}, Vec3{0.22, 0.18, 0.025}, accent)
	// Back magnetic stripe.
	m.AddBox(Vec3{0, 0.24, -0.065}, Vec3{1.52, 0.20, 0.025}, stripe)
	return staticScene("card", "▭", "Finance / Wallet", 0.26, m)
}

// 10. Open Hardcover Book (Manga, Guides, Handbooks, Docs)
func bookScene() Scene {
	cover := Material{Color: RGB{196, 56, 76}, Specular: 0.4}
	spine := Material{Color: RGB{152, 36, 54}, Specular: 0.4}
	page := Material{Color: RGB{244, 238, 222}, Specular: 0.2}
	ink := Material{Color: RGB{88, 108, 142}, Specular: 0.15}
	ribbon := Material{Color: RGB{248, 196, 68}, Specular: 0.5, Emissive: 0.25}

	var m Mesh
	// Spine.
	m.AddBox(Vec3{0, -0.14, 0}, Vec3{0.18, 0.16, 1.18}, spine)
	// Left & right angled covers + thick cream page blocks.
	for _, s := range []float64{-1, 1} {
		ang := -s * 0.34
		var side Mesh
		side.AddBox(Vec3{s * 0.44, -0.08, 0}, Vec3{0.84, 0.08, 1.18}, cover)
		side.AddBox(Vec3{s * 0.42, 0.04, 0}, Vec3{0.76, 0.16, 1.08}, page)
		// Subtle text/panel ink bands on top of pages.
		for j := -2; j <= 2; j++ {
			side.AddBox(Vec3{s * 0.42, 0.13, float64(j) * 0.19}, Vec3{0.54, 0.02, 0.07}, ink)
		}
		side.Transform(func(v Vec3) Vec3 { return v.RotZ(ang) })
		m.Append(side)
	}
	// Gold bookmark ribbon peeking out.
	m.AddBox(Vec3{0.02, 0.08, 0.62}, Vec3{0.09, 0.04, 0.22}, ribbon)
	return staticScene("book", "▥", "Docs / Guides", 0.46, m)
}

// 11. Floating Terminal Monitor (TUI, CLI, Sidebar, Shell tools)
func terminalScene() Scene {
	bezel := Material{Color: RGB{56, 64, 82}, Specular: 0.6}
	screen := Material{Color: RGB{18, 34, 46}, Specular: 0.85}
	prompt := Material{Color: RGB{68, 246, 168}, Emissive: 0.92}
	bar := Material{Color: RGB{72, 186, 255}, Emissive: 0.78}
	stand := Material{Color: RGB{132, 144, 164}, Specular: 0.75}

	var m Mesh
	// Monitor shell.
	m.AddBox(Vec3{0, 0.16, 0}, Vec3{1.34, 0.96, 0.42}, bezel)
	// Dark screen recess.
	m.AddBox(Vec3{0, 0.16, 0.21}, Vec3{1.14, 0.74, 0.04}, screen)
	// Glowing ">_" prompt + sidebar divider inside the screen!
	m.AddBox(Vec3{-0.38, 0.16, 0.24}, Vec3{0.24, 0.62, 0.03}, bar)
	m.AddBox(Vec3{0.02, 0.28, 0.24}, Vec3{0.34, 0.09, 0.03}, prompt)
	m.AddBox(Vec3{0.10, 0.10, 0.24}, Vec3{0.48, 0.07, 0.03}, prompt)
	m.AddBox(Vec3{-0.02, -0.06, 0.24}, Vec3{0.26, 0.07, 0.03}, bar)
	// Pedestal stand.
	m.AddCylinder(Vec3{0, -0.44, -0.02}, 0.14, 0.12, 0.30, 8, stand)
	m.AddBox(Vec3{0, -0.60, 0.04}, Vec3{0.76, 0.08, 0.48}, stand)
	return staticScene("terminal", ">_", "Terminal / CLI", 0.26, m)
}

// 12. Luminous Crystal Prism (ComfyUI, Visual AI, Games, Shaders)
func prismScene() Scene {
	top := Material{Color: RGB{96, 234, 255}, Specular: 0.95, Emissive: 0.25}
	bot := Material{Color: RGB{218, 92, 246}, Specular: 0.95, Emissive: 0.25}
	shard := Material{Color: RGB{255, 206, 86}, Specular: 0.9, Emissive: 0.65}

	var core Mesh
	core.AddOctahedron(Vec3{0, 0, 0}, 0.60, 0.95, 0.60, top, bot)
	fit := core.Fit(0.78)
	core.Transform(fit)

	return Scene{
		Kind: "prism", Icon: "◆", Label: "Games / Art", BaseTilt: 0.26,
		Build: func(phase float64) Mesh {
			m := core.clone(48)
			var shards Mesh
			for i := range 2 {
				a := phase*1.5 + float64(i)*math.Pi
				y := 0.24 * math.Sin(phase*2+float64(i)*math.Pi)
				pos := Vec3{0.84 * math.Cos(a), y, 0.84 * math.Sin(a)}
				shards.AddOctahedron(pos, 0.13, 0.22, 0.13, shard, shard)
			}
			shards.Transform(fit)
			m.Append(shards)
			return m
		},
	}
}

// 13. Mechanical Cogwheel / Gear (Reverse engineering, git tools, utilities)
func gearScene() Scene {
	steel := Material{Color: RGB{164, 182, 204}, Specular: 0.85}
	brass := Material{Color: RGB{234, 184, 72}, Specular: 0.9}
	dark := Material{Color: RGB{56, 66, 82}, Specular: 0.4}

	var m Mesh
	// Outer ring + inner hub + spokes in XY plane (stands upright so rotation shows depth).
	var ring Mesh
	ring.AddTorus(Vec3{0, 0, 0}, 0.62, 0.14, 24, 8, steel)
	ring.Transform(func(v Vec3) Vec3 { return v.RotX(math.Pi / 2) })
	m.Append(ring)

	var hub Mesh
	hub.AddCylinder(Vec3{0, 0, 0}, 0.26, 0.26, 0.34, 12, brass)
	hub.Transform(func(v Vec3) Vec3 { return v.RotX(math.Pi / 2) })
	m.Append(hub)

	// 10 gear teeth around the perimeter.
	const teeth = 10
	for i := range teeth {
		a := 2 * math.Pi * float64(i) / teeth
		var tooth Mesh
		tooth.AddBox(Vec3{0.82, 0, 0}, Vec3{0.24, 0.17, 0.24}, steel)
		tooth.Transform(func(v Vec3) Vec3 { return v.RotZ(a) })
		m.Append(tooth)
	}
	// 4 structural spokes.
	for i := range 4 {
		a := math.Pi / 2 * float64(i)
		var spoke Mesh
		spoke.AddBox(Vec3{0.38, 0, 0}, Vec3{0.44, 0.11, 0.14}, dark)
		spoke.Transform(func(v Vec3) Vec3 { return v.RotZ(a) })
		m.Append(spoke)
	}
	return staticScene("gear", "⚙", "Tools / Utilities", 0.24, m)
}

// 14. Aqua Water Droplet + Gauge Ring (Water meter, telemetry, energy)
func dropletScene() Scene {
	aqua := Material{Color: RGB{56, 204, 248}, Specular: 0.95, Emissive: 0.22}
	deep := Material{Color: RGB{32, 132, 224}, Specular: 0.9}
	ring := Material{Color: RGB{186, 232, 255}, Specular: 0.85, Emissive: 0.35}

	var m Mesh
	m.AddSphere(Vec3{0, -0.24, 0}, 0.56, 8, 14, func(d Vec3) Material {
		if d.Y > 0.1 {
			return aqua
		}
		return deep
	})
	// Tapered upper droplet tip.
	m.AddCylinder(Vec3{0, 0.42, 0}, 0.48, 0.02, 0.88, 12, aqua)
	var gauge Mesh
	gauge.AddTorus(Vec3{0, -0.18, 0}, 0.84, 0.04, 22, 6, ring)
	gauge.Transform(func(v Vec3) Vec3 { return v.RotX(0.32).RotZ(0.20) })
	m.Append(gauge)
	return staticScene("droplet", "≈", "Usage / Meter", 0.26, m)
}

// 15. Smart Stack-Tinted Polyhedron (Default fallback for any project)
func polyhedronScene(accent RGB, label string) Scene {
	bright := lerpRGB(accent, RGB{255, 255, 255}, 0.22)
	deep := lerpRGB(accent, RGB{24, 28, 48}, 0.35)
	top := Material{Color: bright, Specular: 0.85, Emissive: 0.18}
	bot := Material{Color: deep, Specular: 0.75}
	ring := Material{Color: lerpRGB(accent, RGB{220, 245, 255}, 0.45), Specular: 0.8, Emissive: 0.28}

	var m Mesh
	m.AddOctahedron(Vec3{0, 0, 0}, 0.66, 0.78, 0.66, top, bot)
	var r Mesh
	r.AddTorus(Vec3{0, 0, 0}, 0.90, 0.04, 22, 6, ring)
	r.Transform(func(v Vec3) Vec3 { return v.RotX(0.42).RotZ(-0.28) })
	m.Append(r)
	return staticScene("polyhedron", "◇", label, 0.30, m)
}
