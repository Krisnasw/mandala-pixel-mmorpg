package combat

import "testing"

type seq []float64

func (s *seq) Float64() float64 { v := (*s)[0]; *s = (*s)[1:]; return v }

func TestRoll(t *testing.T) {
	cases := []struct {
		name  string
		a     Attack
		def   float64
		rolls seq
		want  Hit
	}{
		{"mid spread, no crit", Attack{Atk: 100, Mul: 1, CritPct: 5, CritDmg: 1.5}, 0, seq{0.5, 0.99}, Hit{100, 0}},
		{"defence halves at 100", Attack{Atk: 100, Mul: 1}, 100, seq{0.5, 0.99}, Hit{50, 0}},
		{"crit multiplies", Attack{Atk: 100, Mul: 1, CritPct: 50, CritDmg: 1.5}, 0, seq{0.5, 0.1}, Hit{150, FlagCrit}},
		{"low spread", Attack{Atk: 100, Mul: 1}, 0, seq{0, 0.99}, Hit{90, 0}},
		{"never below 1", Attack{Atk: 1, Mul: 0.1}, 500, seq{0, 0.99}, Hit{1, 0}},
		{"negative defence counts as 0", Attack{Atk: 100, Mul: 1}, -50, seq{0.5, 0.99}, Hit{100, 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := c.rolls
			if got := Roll(c.a, c.def, &r); got != c.want {
				t.Fatalf("got %+v want %+v", got, c.want)
			}
		})
	}
}
