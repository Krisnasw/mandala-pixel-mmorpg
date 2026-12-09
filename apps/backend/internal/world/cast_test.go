package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// fightSpot puts the player and n monsters just outside Eldoria's walls, monsters 30 px apart.
func fightSpot(t *testing.T, w *World, p *Player, n int) []*monster {
	t.Helper()
	z := p.zone
	walls := w.deps.Data.Travel.EldoriaWalls
	x := gamedata.TileCenter(z.def.Spawn.TX + int(walls.WX) + 6)
	y := gamedata.TileCenter(z.def.Spawn.TY)
	if z.inTown(x, y) || z.def.Blocked(x, y) {
		t.Fatalf("bad fight spot %v,%v", x, y)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	p.x, p.y = x, y
	var out []*monster
	for _, m := range z.monsters {
		if len(out) == n {
			m.x, m.y = 1e6, 1e6 // everyone else far away
			continue
		}
		m.x, m.y, m.hp, m.state, m.target = x+30+float64(len(out))*30, y, m.def.HP*100, idle, 0
		out = append(out, m)
	}
	return out
}

func TestSkillHitsTargetSpendsAndCoolsDown(t *testing.T) {
	w, _, c := setup(t)
	c.Build = []byte(`{"skills":{"shield_bash":1}}`)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	ms := fightSpot(t, w, p, 2)
	res, hp0, hp1 := p.res, ms[0].hp, ms[1].hp

	w.Handle(p, Input{T: "use", A: "shield_bash", TID: ms[0].id})
	if ms[0].hp >= hp0 || ms[1].hp != hp1 {
		t.Fatalf("a single-target skill hits only its target: %d/%d %d/%d", ms[0].hp, hp0, ms[1].hp, hp1)
	}
	if p.res != res-8 {
		t.Fatalf("the cost is spent: %v -> %v", res, p.res)
	}
	var ev []any
	for _, e := range p.zone.ev {
		if e[1] == evSkill {
			ev = e
		}
	}
	if ev == nil || ev[2] != w.deps.Data.Abilities.Index("shield_bash") || ev[5] != ms[0].id {
		t.Fatalf("the skill event names the ability and target: %v", p.zone.ev)
	}

	w.Handle(p, Input{T: "use", A: "shield_bash", TID: ms[0].id})
	if conn.last("no")["why"] != errSkillNotReady.Error() {
		t.Fatal("the cooldown blocks a second cast")
	}
	w.Handle(p, Input{T: "use", A: "taunt"})
	if conn.last("no")["why"] != errNoSkill.Error() {
		t.Fatal("an unlearned skill is refused")
	}
}

func TestAreaSkillAndCastTime(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level, c.Stage = "mage", 200, 3
	c.Quests = []byte(`{"done":{"prog_mage_2":{"n":1},"prog_mage_3":{"n":1}}}`)
	c.Build = []byte(`{"skills":{"cataclysm":1}}`)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	if w.deps.Data.Abilities.Get("cataclysm").CastMs == 0 {
		t.Skip("cataclysm has no cast time in this data")
	}
	ms := fightSpot(t, w, p, 3)
	before := []int{ms[0].hp, ms[1].hp, ms[2].hp}
	w.Handle(p, Input{T: "use", A: "cataclysm"})
	if why := conn.last("no"); why != nil {
		t.Fatalf("refused: %v", why)
	}
	if p.cast == nil || ms[0].hp != before[0] {
		t.Fatal("a skill with a cast time waits")
	}
	w.mu.Lock()
	w.tickCast(p, w.nowMs()+int64(p.cast.ab.CastMs))
	w.mu.Unlock()
	for i, m := range ms {
		if m.hp >= before[i] {
			t.Fatalf("monster %d inside the area was not hit", i)
		}
	}
}

func TestManaRegensAndRageBuilds(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	p.res = 0
	w.regenResource(p, 1_000_000, 1)
	if p.res <= 0 {
		t.Fatal("mana regenerates")
	}
	w.mu.Unlock()

	c.ID, c.Job = 2, "berserker"
	b := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	defer w.mu.Unlock()
	b.res = 0
	w.gainRage(b, w.deps.Data.Abilities.RagePerHit)
	if b.res != w.deps.Data.Abilities.RagePerHit {
		t.Fatal("hits build rage")
	}
	b.lastCombat = 0
	w.regenResource(b, 1_000_000, 1)
	if b.res >= w.deps.Data.Abilities.RagePerHit {
		t.Fatal("rage drains out of combat")
	}
}
