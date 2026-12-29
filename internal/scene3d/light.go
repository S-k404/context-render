package scene3d

import "math"

// Light is a small glowing ball that also lights up what is near it.
type Light struct {
	Pos    Vec3
	Color  RGB
	Power  float64 // 0..1
	Radius float64 // size of the ball
}

// Colours are mixed in linear light and turned back into sRGB at the end.
var (
	toLinear [256]float32
	toSRGB   [4096]uint8
)

func init() {
	for i := range toLinear {
		c := float64(i) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		toLinear[i] = float32(c)
	}
	for i := range toSRGB {
		c := float64(i) / float64(len(toSRGB)-1)
		if c <= 0.0031308 {
			c *= 12.92
		} else {
			c = 1.055*math.Pow(c, 1/2.4) - 0.055
		}
		toSRGB[i] = clampByte(c * 255)
	}
}

type col struct{ r, g, b float32 }

func linear(c RGB) col { return col{toLinear[c.R], toLinear[c.G], toLinear[c.B]} }

func (c col) add(o col) col            { return col{c.r + o.r, c.g + o.g, c.b + o.b} }
func (c col) mul(o col) col            { return col{c.r * o.r, c.g * o.g, c.b * o.b} }
func (c col) scale(s float32) col      { return col{c.r * s, c.g * s, c.b * s} }
func (c col) mix(o col, t float32) col { return c.scale(1 - t).add(o.scale(t)) }

// encode keeps colours up to 0.8 as they are and rolls brighter ones off.
func encode(v float32) uint8 {
	if v > 0.8 {
		v = 0.8 + 0.2*(1-1/(1+(v-0.8)*4))
	}
	if v <= 0 {
		return 0
	}
	return toSRGB[min(int(v*float32(len(toSRGB)-1)+0.5), len(toSRGB)-1)]
}

var (
	// Directions towards the lights, fixed to the camera so that the shine
	// moves over a turning model.
	keyLight  = Vec3{0.52, 0.86, 0.62}.Norm()
	fillLight = Vec3{-0.75, 0.10, 0.55}.Norm()

	keyColor    = col{1.62, 1.52, 1.36}
	fillColor   = col{0.20, 0.26, 0.40}
	skyColor    = col{0.40, 0.45, 0.56}
	groundColor = col{0.17, 0.15, 0.15}
	rimColor    = col{0.35, 0.45, 0.62}
)
