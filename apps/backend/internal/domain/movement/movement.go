// Package movement is how anything walks: the player step the client predicts (its f3/h3) and the
// free movement monsters and auto-approach use. Both slide along walls one axis at a time.
package movement

import "math"

// TickMs is one input tick and one server tick (the client's fixedStep).
const TickMs = 50

// Blocker answers whether a feet position collides (gamedata.Zone fills it).
type Blocker interface {
	Blocked(x, y float64) bool
}

// Round2 mirrors the client's LW(): positions are kept to 2 decimals on both sides.
func Round2(v float64) float64 { return math.Round(v*100) / 100 }

// StepLength is how far one input tick moves (the client's h3).
func StepLength(run bool, moveMul float64) float64 {
	base := 96.0
	if run {
		base = 160
	}
	return Round2(base * TickMs / 1000 * moveMul)
}

// Step applies one input tick in direction (dx, dy) ∈ {-1,0,1}², exactly like the client's f3, so the
// client's prediction never needs correcting.
func Step(b Blocker, x, y float64, dx, dy int, run bool, moveMul float64) (float64, float64) {
	if dx == 0 && dy == 0 {
		return x, y
	}
	step := StepLength(run, moveMul)
	if dx != 0 && dy != 0 {
		step *= math.Sqrt2 / 2
	}
	if nx := Round2(x + float64(dx)*step); !b.Blocked(nx, y) {
		x = nx
	}
	if ny := Round2(y + float64(dy)*step); !b.Blocked(x, ny) {
		y = ny
	}
	return x, y
}

// Toward moves up to dist pixels from (x, y) toward (tx, ty), sliding along walls. It returns the new
// position, the facing (0 down, 1 left, 2 right, 3 up; -1 when already there) and whether it moved.
func Toward(b Blocker, x, y, tx, ty, dist float64) (float64, float64, int, bool) {
	dx, dy := tx-x, ty-y
	l := math.Hypot(dx, dy)
	if l < 0.5 || dist <= 0 {
		return x, y, -1, false
	}
	s := min(dist, l) / l
	nx, ny := Round2(x+dx*s), Round2(y+dy*s)
	moved := false
	if !b.Blocked(nx, y) {
		x, moved = nx, true
	}
	if !b.Blocked(x, ny) {
		y, moved = ny, true
	}
	return x, y, Facing(dx, dy), moved
}

// Facing is the client's direction index for a vector: 0 down, 1 left, 2 right, 3 up.
func Facing(dx, dy float64) int {
	if math.Abs(dx) >= math.Abs(dy) && dx != 0 {
		if dx < 0 {
			return 1
		}
		return 2
	}
	if dy < 0 {
		return 3
	}
	return 0
}
