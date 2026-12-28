package ui

import "math"

// Fitter brings the sidebar to its width on a host that can only resize by an
// amount in its own units. It learns how many units make a column.
type Fitter struct {
	Target int
	PerCol float64 // first guess of units per column

	last, prev, tries int
	done              bool
}

// Step takes the current width and returns how much to shrink by (negative
// widens). Zero means stop.
func (f *Fitter) Step(cols int) int {
	diff := cols - f.Target
	// A split that opens narrower than wanted is left alone, so that the paired
	// terminal is never squeezed further. Later steps may undo an overshoot.
	if f.done || (diff >= -1 && diff <= 1) || f.tries >= 6 || (f.tries == 0 && diff < 0) {
		f.done = true
		return 0
	}
	if f.tries > 0 {
		moved := f.prev - cols
		// No effect, or the pane went the wrong way: give up rather than fight.
		if moved == 0 || (moved > 0) != (f.last > 0) {
			f.done = true
			return 0
		}
		f.PerCol = float64(f.last) / float64(moved)
	}
	n := int(math.Round(float64(diff) * f.PerCol))
	if n == 0 {
		n = diff
	}
	n = max(-3000, min(3000, n))
	f.last, f.prev = n, cols
	f.tries++
	return n
}

// Done reports that no further steps will be taken.
func (f *Fitter) Done() bool { return f.done }
