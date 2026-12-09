package movement

import "testing"

type open struct{}

func (open) Blocked(x, y float64) bool { return false }

type wallRight struct{ at float64 }

func (w wallRight) Blocked(x, y float64) bool { return x > w.at }

func TestStep(t *testing.T) {
	cases := []struct {
		name         string
		b            Blocker
		dx, dy       int
		run          bool
		mul          float64
		wantX, wantY float64
	}{
		{"run right", open{}, 1, 0, true, 1, 108, 100},
		{"walk with class speed", open{}, 1, 0, false, 0.95, 104.56, 100},
		{"diagonal is scaled", open{}, 1, 1, true, 1, 105.66, 105.66},
		{"no input", open{}, 0, 0, true, 1, 100, 100},
		{"wall stops x, y still moves", wallRight{104}, 1, 1, true, 1, 100, 105.66},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x, y := Step(c.b, 100, 100, c.dx, c.dy, c.run, c.mul)
			if x != c.wantX || y != c.wantY {
				t.Fatalf("got %v,%v want %v,%v", x, y, c.wantX, c.wantY)
			}
		})
	}
}

func TestToward(t *testing.T) {
	x, y, d, moved := Toward(open{}, 0, 0, 10, 0, 4)
	if x != 4 || y != 0 || d != 2 || !moved {
		t.Fatalf("got %v,%v d=%d moved=%v", x, y, d, moved)
	}
	if _, _, _, moved := Toward(open{}, 5, 5, 5, 5, 4); moved {
		t.Fatal("already at the target must not move")
	}
	if x, _, _, _ := Toward(open{}, 0, 0, 3, 0, 10); x != 3 {
		t.Fatalf("must not overshoot, got %v", x)
	}
}

func TestFacing(t *testing.T) {
	for _, c := range []struct {
		dx, dy float64
		want   int
	}{{0, 1, 0}, {-1, 0, 1}, {1, 0, 2}, {0, -1, 3}, {2, -1, 2}} {
		if got := Facing(c.dx, c.dy); got != c.want {
			t.Errorf("Facing(%v,%v) = %d want %d", c.dx, c.dy, got, c.want)
		}
	}
}
