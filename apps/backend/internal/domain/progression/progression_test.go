package progression

import "testing"

// curve: 100 EXP per level, cap at 5.
type curve struct{}

func (curve) ExpToNext(l int) int64 {
	if l >= 5 {
		return 0
	}
	return 100
}

func TestGain(t *testing.T) {
	cases := []struct {
		name              string
		level             int
		exp, gain         int64
		wantLevel, levels int
		wantExp           int64
	}{
		{"short of a level", 1, 0, 99, 1, 0, 99},
		{"exactly one level", 1, 50, 50, 2, 1, 0},
		{"several levels", 1, 0, 250, 3, 2, 50},
		{"stops at the cap", 4, 0, 1000, 5, 1, 900},
		{"negative gain ignored", 2, 10, -5, 2, 0, 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Gain(c.level, c.exp, c.gain, curve{})
			if r.Level != c.wantLevel || r.Exp != c.wantExp || r.Leveled != c.levels {
				t.Fatalf("got %+v", r)
			}
		})
	}
}

func TestKillExp(t *testing.T) {
	if KillExp(5, 1, 12) != 12 || KillExp(11, 1, 12) != 1 || KillExp(20, 1, 300) != 30 {
		t.Fatal("kill EXP penalty wrong")
	}
}
