package scene3d

import (
	"math"
	"testing"
)

// volume is positive when the faces of a closed mesh look outward.
func volume(m Mesh) float64 {
	v := 0.0
	for _, t := range m.Tris {
		v += t.A.Dot(t.B.Cross(t.C)) / 6
	}
	return v
}

// The renderer leaves out faces that look away, so a shape built the wrong way
// round would show its inside.
func TestShapesFaceOutward(t *testing.T) {
	at, bad := Vec3{0.3, -0.2, 0.5}, 0
	for name, c := range map[string]struct {
		build func(m *Mesh)
		want  float64
	}{
		"box":        {func(m *Mesh) { m.AddBox(at, Vec3{0.2, 0.3, 0.4}, Material{}) }, 0.024},
		"cylinder":   {func(m *Mesh) { m.AddCylinder(at, 0.5, 0.5, 0.2, 48, Material{}) }, math.Pi * 0.25 * 0.2},
		"cone":       {func(m *Mesh) { m.AddCylinder(at, 0.5, 0, 0.3, 48, Material{}) }, math.Pi * 0.25 * 0.1},
		"torus":      {func(m *Mesh) { m.AddTorus(at, 0.5, 0.1, 48, 24, Material{}) }, 2 * math.Pi * math.Pi * 0.5 * 0.01},
		"sphere":     {func(m *Mesh) { m.AddSphere(at, 0.4, 24, 32, func(Vec3) Material { return Material{} }) }, 4.0 / 3 * math.Pi * 0.064},
		"tower":      {func(m *Mesh) { m.addTower(at, 0.2, 0.3, 0.4, Material{}, Material{}) }, 0},
		"octahedron": {func(m *Mesh) { m.AddOctahedron(at, 0.3, 0.4, 0.2, Material{}, Material{}) }, 4.0 / 3 * 0.024},
	} {
		var m Mesh
		c.build(&m)
		if name == "tower" { // stands on the ground and has no floor
			for _, t := range m.Tris {
				if mid := t.A.Add(t.B).Add(t.C).Scale(1.0 / 3).Sub(at.Add(Vec3{0, 0.15, 0})); mid.Dot(t.B.Sub(t.A).Cross(t.C.Sub(t.A))) <= 0 {
					bad++
				}
			}
			continue
		}
		if v := volume(m); math.Abs(v-c.want) > 0.05*c.want {
			t.Errorf("%s: volume %.4f, want about %.4f", name, v, c.want)
		}
	}
	if bad > 0 {
		t.Errorf("tower: %d faces look inward", bad)
	}
}
