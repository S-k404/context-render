package scene3d

import (
	"math"
	"strconv"
	"strings"
)

type pixel struct {
	r, g, b uint8
	covered bool
}

var (
	keyLight  = Vec3{0.58, 0.72, 0.80}.Norm()
	fillLight = Vec3{-0.70, -0.25, 0.55}.Norm()
	viewDir   = Vec3{0, 0, 1}
)

// Render rasterizes mesh into rows lines, each at most cols terminal cells wide.
// It uses 2x2 supersampling and half-block characters (▀/▄) with 24-bit RGB
// foreground/background and transparent terminal background around the model.
func Render(mesh Mesh, cols, rows int, rotY, rotX float64) []string {
	if cols < 6 || rows < 3 {
		return nil
	}
	// Half-block gives 2 vertical pixels per terminal row; 2x2 SSAA doubles both axes.
	pxW := cols
	pxH := rows * 2
	ssW := pxW * 2
	ssH := pxH * 2

	buf := make([]pixel, ssW*ssH)
	zbuf := make([]float64, ssW*ssH)
	for i := range zbuf {
		zbuf[i] = -1e9
	}

	// Perspective projection parameters: model is normalized to radius ~0.92.
	const camDist = 3.15
	// Fit comfortably inside the smaller dimension (with a touch of breathing room).
	scale := min(float64(ssW), float64(ssH)) * 1.18
	cx := float64(ssW) * 0.5
	cy := float64(ssH) * 0.5

	cosY, sinY := math.Cos(rotY), math.Sin(rotY)
	cosX, sinX := math.Cos(rotX), math.Sin(rotX)
	xform := func(v Vec3) Vec3 {
		// Rotate around Y first, then tilt around X.
		x1 := v.X*cosY + v.Z*sinY
		y1 := v.Y
		z1 := -v.X*sinY + v.Z*cosY
		return Vec3{
			X: x1,
			Y: y1*cosX - z1*sinX,
			Z: y1*sinX + z1*cosX,
		}
	}

	project := func(v Vec3) (sx, sy, z float64, ok bool) {
		dz := camDist - v.Z
		if dz < 0.25 {
			return 0, 0, 0, false
		}
		inv := scale / dz
		return cx + v.X*inv, cy - v.Y*inv, v.Z, true
	}

	for _, t := range mesh.Tris {
		a := xform(t.A)
		b := xform(t.B)
		c := xform(t.C)

		normal := b.Sub(a).Cross(c.Sub(a)).Norm()
		if normal.Len() < 1e-9 {
			continue
		}

		// Perspective-aware facing check (camera sits at (0, 0, camDist)).
		toCam := Vec3{0, 0, camDist}.Sub(a.Add(b).Add(c).Scale(1.0 / 3.0)).Norm()
		facing := normal.Dot(toCam)
		if facing < 0 {
			if !t.Mat.TwoSided {
				continue
			}
			normal = normal.Scale(-1)
			facing = -facing
		}

		ax, ay, az, okA := project(a)
		bx, by, bz, okB := project(b)
		cxp, cyp, cz, okC := project(c)
		if !okA || !okB || !okC {
			continue
		}

		// Bounding box clipped to supersampled framebuffer.
		minX := max(0, int(math.Floor(min(ax, min(bx, cxp)))))
		maxX := min(ssW-1, int(math.Ceil(max(ax, max(bx, cxp)))))
		minY := max(0, int(math.Floor(min(ay, min(by, cyp)))))
		maxY := min(ssH-1, int(math.Ceil(max(ay, max(by, cyp)))))
		if minX > maxX || minY > maxY {
			continue
		}

		area := (bx-ax)*(cyp-ay) - (by-ay)*(cxp-ax)
		if math.Abs(area) < 1e-6 {
			continue
		}
		invArea := 1.0 / area

		col := shade(t.Mat, normal, toCam)

		for y := minY; y <= maxY; y++ {
			py := float64(y) + 0.5
			rowOff := y * ssW
			for x := minX; x <= maxX; x++ {
				px := float64(x) + 0.5
				w0 := ((bx-px)*(cyp-py) - (by-py)*(cxp-px)) * invArea
				w1 := ((cxp-px)*(ay-py) - (cyp-py)*(ax-px)) * invArea
				w2 := 1.0 - w0 - w1
				if w0 < -1e-4 || w1 < -1e-4 || w2 < -1e-4 {
					continue
				}
				z := w0*az + w1*bz + w2*cz
				idx := rowOff + x
				if z > zbuf[idx] {
					zbuf[idx] = z
					buf[idx] = pixel{r: col.R, g: col.G, b: col.B, covered: true}
				}
			}
		}
	}

	// Downsample 2x2 SSAA into pxW x pxH.
	down := make([]pixel, pxW*pxH)
	for y := range pxH {
		sy := y * 2
		for x := range pxW {
			sx := x * 2
			var sr, sg, sb, cov int
			for dy := range 2 {
				off := (sy+dy)*ssW + sx
				for dx := range 2 {
					p := buf[off+dx]
					if p.covered {
						sr += int(p.r)
						sg += int(p.g)
						sb += int(p.b)
						cov++
					}
				}
			}
			if cov >= 2 {
				down[y*pxW+x] = pixel{
					r:       uint8(sr / cov),
					g:       uint8(sg / cov),
					b:       uint8(sb / cov),
					covered: true,
				}
			}
		}
	}

	// Emit terminal rows using ▀ / ▄ / space.
	lines := make([]string, rows)
	var b strings.Builder
	b.Grow(cols * 24)
	for r := range rows {
		b.Reset()
		topRow := (r * 2) * pxW
		botRow := (r*2 + 1) * pxW
		styled := false
		var curFG, curBG RGB
		var hasFG, hasBG bool

		reset := func() {
			if styled {
				b.WriteString("\x1b[0m")
				styled, hasFG, hasBG = false, false, false
			}
		}

		for x := range pxW {
			top := down[topRow+x]
			bot := down[botRow+x]
			switch {
			case !top.covered && !bot.covered:
				reset()
				b.WriteByte(' ')
			case top.covered && !bot.covered:
				fg := RGB{top.r, top.g, top.b}
				if hasBG {
					reset()
				}
				if !hasFG || curFG != fg {
					writeFG(&b, fg)
					curFG, hasFG, styled = fg, true, true
				}
				b.WriteRune('▀')
			case !top.covered && bot.covered:
				fg := RGB{bot.r, bot.g, bot.b}
				if hasBG {
					reset()
				}
				if !hasFG || curFG != fg {
					writeFG(&b, fg)
					curFG, hasFG, styled = fg, true, true
				}
				b.WriteRune('▄')
			default:
				fg := RGB{top.r, top.g, top.b}
				bg := RGB{bot.r, bot.g, bot.b}
				if !hasFG || curFG != fg {
					writeFG(&b, fg)
					curFG, hasFG, styled = fg, true, true
				}
				if !hasBG || curBG != bg {
					writeBG(&b, bg)
					curBG, hasBG, styled = bg, true, true
				}
				b.WriteRune('▀')
			}
		}
		reset()
		lines[r] = b.String()
	}
	return lines
}

func shade(mat Material, n, toCam Vec3) RGB {
	baseR, baseG, baseB := float64(mat.Color.R), float64(mat.Color.G), float64(mat.Color.B)
	if mat.Emissive >= 0.99 {
		return mat.Color
	}

	// Diffuse key + cool fill + ambient + rim light.
	kd := max(0, n.Dot(keyLight))
	fd := max(0, n.Dot(fillLight))
	rim := math.Pow(max(0, 1.0-max(0, n.Dot(toCam))), 2.4) * 0.28

	// Blinn-Phong specular highlight from key light.
	halfVec := keyLight.Add(viewDir).Norm()
	spec := 0.0
	if mat.Specular > 0 && kd > 0 {
		spec = math.Pow(max(0, n.Dot(halfVec)), 22) * mat.Specular * 0.65
	}

	amb := 0.28
	litR := baseR*(amb+0.78*kd+0.18*fd) + 22*fd + 255*(spec+rim*0.35)
	litG := baseG*(amb+0.76*kd+0.22*fd) + 26*fd + 255*(spec+rim*0.42)
	litB := baseB*(amb+0.72*kd+0.30*fd) + 40*fd + 255*(spec+rim*0.55)

	if mat.Emissive > 0 {
		e := mat.Emissive
		litR = litR*(1-e) + baseR*1.12*e
		litG = litG*(1-e) + baseG*1.12*e
		litB = litB*(1-e) + baseB*1.12*e
	}
	return RGB{clampByte(litR), clampByte(litG), clampByte(litB)}
}

func writeFG(b *strings.Builder, c RGB) {
	b.WriteString("\x1b[38;2;")
	b.WriteString(strconv.Itoa(int(c.R)))
	b.WriteByte(';')
	b.WriteString(strconv.Itoa(int(c.G)))
	b.WriteByte(';')
	b.WriteString(strconv.Itoa(int(c.B)))
	b.WriteByte('m')
}

func writeBG(b *strings.Builder, c RGB) {
	b.WriteString("\x1b[48;2;")
	b.WriteString(strconv.Itoa(int(c.R)))
	b.WriteByte(';')
	b.WriteString(strconv.Itoa(int(c.G)))
	b.WriteByte(';')
	b.WriteString(strconv.Itoa(int(c.B)))
	b.WriteByte('m')
}
