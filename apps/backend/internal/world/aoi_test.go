package world

import (
	"fmt"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
)

func idsOf(rows any) map[int64]bool {
	out := map[int64]bool{}
	switch list := rows.(type) {
	case []int64:
		for _, id := range list {
			out[id] = true
		}
	case []any:
		for _, e := range list {
			out[e.(map[string]any)["id"].(int64)] = true
		}
	}
	return out
}

// aoiPair joins two players in one zone with the monsters hidden, so only the pair matters.
func aoiPair(t *testing.T) (*Player, *Player) {
	w, _, ch := setup(t)
	a := w.Join(&fakeConn{}, ch)
	ch2 := ch
	ch2.ID, ch2.UUID, ch2.Name = 2, "u-2", "Bo"
	b := w.Join(&fakeConn{}, ch2)
	for _, m := range a.zone.monsters {
		m.visible = false
	}
	return a, b
}

// snapOf is one broadcast for p alone, then clears the tick's flags like broadcast does.
func snapOf(p *Player) map[string]any {
	z := p.zone
	z.buildGrid()
	s := z.snapFor(p, 1000)
	for _, o := range z.players {
		o.moved, o.hpDirty = false, false
	}
	z.ev, z.dm = nil, nil
	return s
}

func TestInterestAddRemoveHysteresis(t *testing.T) {
	a, b := aoiPair(t)
	b.x, b.y = a.x+viewRange+10, a.y
	if s := snapOf(a); s["add"] != nil || a.seen[2] {
		t.Fatal("a player past the range is not added")
	}
	b.x = a.x + viewRange - 10
	if s := snapOf(a); s["add"] == nil || !a.seen[2] {
		t.Fatal("a player inside the range is added")
	}
	b.x = a.x + viewRange + viewMargin - 10 // between R and R+margin: stays
	if s := snapOf(a); s["rm"] != nil || !a.seen[2] {
		t.Fatalf("no flicker inside the margin: %v", s["rm"])
	}
	b.x = a.x + viewRange + viewMargin + 10
	if s := snapOf(a); !idsOf(s["rm"])[2] || a.seen[2] {
		t.Fatalf("past the margin is removed: %v", s["rm"])
	}
	if s := snapOf(a); s["add"] != nil {
		t.Fatal("not re-added until back inside R")
	}
}

func TestInterestFiltersMoveHpEventsDamage(t *testing.T) {
	a, b := aoiPair(t)
	z := a.zone
	b.x, b.y = a.x+viewRange+viewMargin+500, a.y
	snapOf(a)
	b.moved, b.hpDirty = true, true
	z.event(2, evAttack, 99)
	z.damage(2, combat.Hit{Amount: 3}, 77)
	s := snapOf(a)
	for _, k := range []string{"mv", "hp", "ev", "dm"} {
		if s[k] != nil {
			t.Fatalf("%s about an unseen entity must not be sent: %v", k, s[k])
		}
	}
	b.x = a.x + 100
	snapOf(a)
	b.moved, b.hpDirty = true, true
	z.event(2, evAttack, 99)
	z.damage(1, combat.Hit{Amount: 3}, 77) // a hit on the player itself is always sent
	s = snapOf(a)
	for _, k := range []string{"mv", "hp", "ev", "dm"} {
		if s[k] == nil {
			t.Fatalf("%s about a seen entity is sent", k)
		}
	}
	z.event(1, evLevelUp, 2)
	if s = snapOf(a); s["ev"] == nil {
		t.Fatal("the player's own events are always sent")
	}
}

func TestInterestResendAfterSeenCleared(t *testing.T) {
	a, b := aoiPair(t)
	b.x, b.y = a.x+50, a.y
	snapOf(a)
	delete(a.seen, 2) // what cosmetics and companions do
	if !idsOf(snapOf(a)["add"])[2] {
		t.Fatal("a cleared seen entry is resent")
	}
}

// BenchmarkSnapshotTick: 300 players and 500 monsters in one zone; "everyone" is the old behaviour
// (an infinite range), "interest" the grid.
func BenchmarkSnapshotTick(b *testing.B) {
	for _, tc := range []struct {
		name string
		r    float64
	}{{"everyone", 1e9}, {"interest", viewRange}} {
		b.Run(tc.name, func(b *testing.B) {
			old := viewRange
			viewRange = tc.r
			defer func() { viewRange = old }()
			w, _, ch := setup(&testing.T{})
			var z *zone
			for i := 0; i < 300; i++ {
				c := ch
				c.ID, c.UUID, c.Name = int64(i+1), fmt.Sprint("u", i), fmt.Sprint("P", i)
				p := w.Join(&fakeConn{}, c)
				z = p.zone
				p.x, p.y = float64(i%30)*400, float64(i/30)*1200
			}
			var def *monster
			for _, m := range z.monsters {
				def = m
				break
			}
			for i := 0; i < 500; i++ {
				id := int64(monsterIDBase + 10000 + i)
				z.monsters[id] = &monster{id: id, def: def.def, visible: true, x: float64(i%50) * 240, y: float64(i/50) * 1200}
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, p := range z.players {
					p.moved = true
				}
				for _, m := range z.monsters {
					m.moved = true
				}
				z.broadcast(int64(i) * 50)
			}
		})
	}
}

// Mana regenerates in fractions; the client prints me.res as is, so it gets whole points (floored: never
// more than a cast may spend).
func TestSnapshotSendsWholeMana(t *testing.T) {
	a, _ := aoiPair(t)
	a.res = 78.123123123
	if got := snapOf(a)["me"].(map[string]any)["res"]; got != 78.0 {
		t.Fatalf("me.res = %v, want 78", got)
	}
}
