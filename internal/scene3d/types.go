package scene3d

import "math"

// Models for project types: university/study, 3D modelling, files and coding.

// studyScene is a graduation cap on a stack of books, with a swinging tassel.
func studyScene() Scene {
	board := Material{Color: RGB{38, 48, 84}, Specular: 0.5}
	boardTop := Material{Color: RGB{56, 70, 124}, Specular: 0.6}
	capM := Material{Color: RGB{30, 38, 66}, Specular: 0.4}
	gold := Material{Color: RGB{250, 204, 72}, Specular: 0.9, Emissive: 0.3}
	bookA := Material{Color: RGB{220, 72, 84}, Specular: 0.35}
	bookB := Material{Color: RGB{68, 150, 236}, Specular: 0.35}
	pages := Material{Color: RGB{244, 238, 222}, Specular: 0.15}

	var base Mesh
	base.AddBoxFaceColors(Vec3{0, -0.62, 0}, Vec3{1.2, 0.18, 0.86},
		[6]Material{bookA, bookA, pages, bookA, pages, bookA})
	base.AddBoxFaceColors(Vec3{0.04, -0.44, 0.02}, Vec3{1.06, 0.16, 0.78},
		[6]Material{bookB, bookB, pages, bookB, pages, bookB})
	base.AddCylinder(Vec3{0, -0.18, 0}, 0.42, 0.46, 0.36, 14, capM)
	var mb Mesh
	mb.AddBoxFaceColors(Vec3{0, 0.03, 0}, Vec3{1.18, 0.07, 1.18},
		[6]Material{boardTop, board, board, board, board, board})
	mb.Transform(func(v Vec3) Vec3 { return v.RotY(math.Pi / 4) })
	base.Append(mb)
	base.AddCylinder(Vec3{0, 0.09, 0}, 0.07, 0.07, 0.05, 8, gold)
	// Cord from the button to the corner of the board.
	base.AddBox(Vec3{0.41, 0.09, 0}, Vec3{0.82, 0.03, 0.03}, gold)

	fit := base.Fit(0.88)
	base.Transform(fit)
	corner := Vec3{0.82, 0.08, 0}
	return Scene{
		Kind: "study", Icon: "◈", Label: "University / Study", BaseTilt: 0.34,
		Build: func(phase float64) Mesh {
			m := base.clone(24)
			swing := 0.3 * math.Sin(phase*2.2)
			var tassel Mesh
			tassel.AddBox(Vec3{0, -0.2, 0}, Vec3{0.04, 0.4, 0.04}, gold)
			tassel.AddBox(Vec3{0, -0.44, 0}, Vec3{0.11, 0.14, 0.11}, gold)
			tassel.Transform(func(v Vec3) Vec3 { return fit(v.RotX(swing).Add(corner)) })
			m.Append(tassel)
			return m
		},
	}
}

// modellingScene is a 3D printer building a part layer by layer.
func modellingScene() Scene {
	plate := Material{Color: RGB{58, 64, 78}, Specular: 0.5}
	plateTop := Material{Color: RGB{34, 38, 48}, Specular: 0.7}
	frame := Material{Color: RGB{150, 160, 178}, Specular: 0.7}
	nozzle := Material{Color: RGB{230, 190, 80}, Specular: 0.9}
	hot := Material{Color: RGB{255, 120, 60}, Emissive: 0.9}
	pla := RGB{255, 140, 50}
	plaDark := RGB{226, 104, 34}

	var base Mesh
	base.AddBoxFaceColors(Vec3{0, -0.7, 0}, Vec3{1.5, 0.1, 1.2},
		[6]Material{plateTop, plate, plate, plate, plate, plate})
	for _, x := range []float64{-0.72, 0.72} {
		base.AddBox(Vec3{x, 0.05, -0.45}, Vec3{0.08, 1.4, 0.08}, frame)
	}
	base.AddBox(Vec3{0, 0.75, -0.45}, Vec3{1.52, 0.08, 0.08}, frame)

	fit := base.Fit(0.9)
	base.Transform(fit)
	const layers = 9
	return Scene{
		Kind: "modelling", Icon: "◭", Label: "3D Modelling", BaseTilt: 0.36,
		Build: func(phase float64) Mesh {
			m := base.clone(200)
			var part Mesh
			t := math.Mod(phase*0.12, 1)
			n := 1 + int(t*layers)
			for i := range n {
				w := 0.72 - 0.035*float64(i)
				col := pla
				if i%2 == 1 {
					col = plaDark
				}
				part.AddBox(Vec3{0, -0.6 + float64(i)*0.1, 0}, Vec3{w, 0.1, w}, Material{Color: col, Specular: 0.45})
			}
			top := -0.55 + float64(n)*0.1
			x := 0.28 * math.Sin(phase*4)
			// Gantry bar, print head and hot tip.
			part.AddBox(Vec3{0, top + 0.28, -0.2}, Vec3{1.44, 0.05, 0.06}, frame)
			part.AddBox(Vec3{x, top + 0.24, 0}, Vec3{0.22, 0.18, 0.22}, nozzle)
			part.AddCylinder(Vec3{x, top + 0.08, 0}, 0.01, 0.08, 0.14, 8, nozzle)
			part.AddBox(Vec3{x, top + 0.01, 0}, Vec3{0.05, 0.03, 0.05}, hot)
			part.Transform(fit)
			m.Append(part)
			return m
		},
	}
}

// filesScene is a stack of documents in front of a folder, with a pencil writing.
func filesScene() Scene {
	paper := Material{Color: RGB{240, 242, 248}, Specular: 0.3}
	paperB := Material{Color: RGB{214, 222, 238}, Specular: 0.3}
	folder := Material{Color: RGB{250, 196, 72}, Specular: 0.45}
	lineBlue := Material{Color: RGB{92, 140, 230}, Emissive: 0.2}
	lineRed := Material{Color: RGB{236, 92, 92}, Emissive: 0.2}
	lineGreen := Material{Color: RGB{80, 200, 120}, Emissive: 0.2}

	var base Mesh
	base.AddBox(Vec3{0.05, 0.02, -0.3}, Vec3{1.25, 0.98, 0.06}, folder)
	base.AddBox(Vec3{-0.32, 0.56, -0.3}, Vec3{0.42, 0.12, 0.06}, folder)
	for i, ang := range []float64{-0.14, 0.07} {
		var doc Mesh
		doc.AddBox(Vec3{0, 0, 0}, Vec3{0.86, 1.1, 0.04}, paperB)
		z := -0.18 + float64(i)*0.1
		doc.Transform(func(v Vec3) Vec3 { return v.RotZ(ang).Add(Vec3{float64(i)*0.06 - 0.04, 0, z}) })
		base.Append(doc)
	}
	base.AddBox(Vec3{0.02, -0.02, 0.05}, Vec3{0.86, 1.1, 0.04}, paper)
	for j, mat := range []Material{lineRed, lineBlue, lineBlue, lineGreen, lineBlue, lineBlue} {
		w := 0.62 - 0.08*float64(j%3)
		base.AddBox(Vec3{-0.06 + (0.62-w)/-2 + 0.05, 0.38 - float64(j)*0.14, 0.075}, Vec3{w, 0.045, 0.012}, mat)
	}

	fit := base.Fit(0.86)
	base.Transform(fit)
	wood := Material{Color: RGB{236, 200, 150}, Specular: 0.2}
	graphite := Material{Color: RGB{50, 54, 64}, Specular: 0.5}
	yellow := Material{Color: RGB{252, 206, 58}, Specular: 0.55}
	eraser := Material{Color: RGB{240, 128, 150}, Specular: 0.3}
	ferrule := Material{Color: RGB{190, 198, 210}, Specular: 0.9}
	return Scene{
		Kind: "files", Icon: "✎", Label: "Files / Editing", BaseTilt: 0.22,
		Build: func(phase float64) Mesh {
			m := base.clone(120)
			var pencil Mesh
			pencil.AddCylinder(Vec3{0, 0.04, 0}, 0.0, 0.06, 0.08, 6, graphite)
			pencil.AddCylinder(Vec3{0, 0.16, 0}, 0.06, 0.065, 0.16, 6, wood)
			pencil.AddCylinder(Vec3{0, 0.58, 0}, 0.065, 0.065, 0.68, 6, yellow)
			pencil.AddCylinder(Vec3{0, 0.96, 0}, 0.067, 0.067, 0.08, 8, ferrule)
			pencil.AddCylinder(Vec3{0, 1.06, 0}, 0.065, 0.06, 0.12, 8, eraser)
			tip := Vec3{-0.3 + 0.32*math.Sin(phase*3), -0.08 + 0.03*math.Sin(phase*9), 0.12}
			pencil.Transform(func(v Vec3) Vec3 { return fit(v.RotX(-0.5).RotZ(-0.55).Add(tip)) })
			m.Append(pencil)
			return m
		},
	}
}

// codingScene is a "</>" glyph in front of an editor window.
func codingScene(accent RGB, label string) Scene {
	window := Material{Color: RGB{30, 36, 50}, Specular: 0.5}
	bar := Material{Color: RGB{52, 60, 80}, Specular: 0.5}
	left := Material{Color: RGB{80, 214, 248}, Specular: 0.8, Emissive: 0.25}
	right := Material{Color: RGB{246, 108, 170}, Specular: 0.8, Emissive: 0.25}
	slash := Material{Color: lerpRGB(accent, RGB{255, 255, 255}, 0.15), Specular: 0.85, Emissive: 0.35}

	var m Mesh
	m.AddBox(Vec3{0, 0.02, -0.28}, Vec3{2.3, 1.5, 0.06}, window)
	m.AddBox(Vec3{0, 0.69, -0.24}, Vec3{2.3, 0.16, 0.04}, bar)
	for i, c := range []RGB{{240, 92, 88}, {250, 196, 64}, {92, 210, 110}} {
		m.AddBox(Vec3{-1.0 + float64(i)*0.14, 0.69, -0.21}, Vec3{0.08, 0.08, 0.03}, Material{Color: c, Emissive: 0.8})
	}
	const l, a = 0.62, 0.6
	stroke := func(center Vec3, ang float64, length float64, mat Material) {
		var s Mesh
		s.AddBox(Vec3{0, 0, 0}, Vec3{length, 0.15, 0.2}, mat)
		s.Transform(func(v Vec3) Vec3 { return v.RotZ(ang).Add(center) })
		m.Append(s)
	}
	h := Vec3{l / 2 * math.Cos(a), l / 2 * math.Sin(a), 0}
	stroke(Vec3{-0.95 + h.X, h.Y, 0}, a, l, left)
	stroke(Vec3{-0.95 + h.X, -h.Y, 0}, -a, l, left)
	stroke(Vec3{0.95 - h.X, h.Y, 0}, -a, l, right)
	stroke(Vec3{0.95 - h.X, -h.Y, 0}, a, l, right)
	stroke(Vec3{0, 0, 0}, 1.2, 1.15, slash)
	return staticScene("coding", "</>", label, 0.2, m)
}
