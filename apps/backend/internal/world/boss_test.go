package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// ruinsBoss opens the Ancient Ruins' boss fight: the player stands in the boss room, the boss at their side.
func ruinsBoss(t *testing.T) (*World, *testClock, *Player, *monster, *fakeConn) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	conn := &fakeConn{}
	p := atRuinsGate(t, w, conn, c)
	w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins"})
	w.mu.Lock()
	defer w.mu.Unlock()
	r := p.run
	for range r.last() {
		clearStage(w, p)
	}
	room := r.m.Rooms[w.deps.Data.Dungeons.BossRoom]
	p.x, p.y = gamedata.TileCenter(room.CX), gamedata.TileCenter(room.CY)
	p.hp = 1e12
	w.tickDungeons(w.nowMs())
	for _, m := range r.z.monsters {
		if m.alive() {
			m.x, m.y = p.x+20, p.y
			m.homeX, m.homeY = m.x, m.y
			m.state, m.target = chase, p.char.ID
			return w, clock, p, m, conn
		}
	}
	t.Fatal("no boss")
	return nil, nil, nil, nil, nil
}

// swingAdds makes the boss finish a wind-up of the attack that summons (when it has one in this phase).
func swingAdds(m *monster, z *zone, now int64) bool {
	for n := range 12 {
		if a := m.def.AttackAt(float64(m.hp)/float64(m.def.HP), n); a.Adds != nil {
			m.swings, m.windupUntil = n, now-1
			z.chase(m, now, 0.05)
			return true
		}
	}
	return false
}

func owned(z *zone, boss *monster) (n int) {
	for _, m := range z.monsters {
		if m.owner == boss.id && m.alive() {
			n++
		}
	}
	return n
}

func TestBossSummonsAddsInItsPhase(t *testing.T) {
	w, clock, p, boss, _ := ruinsBoss(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	z := p.zone
	boss.hp = boss.def.HP // the first phase has no summon
	if swingAdds(boss, z, w.nowMs()) || owned(z, boss) != 0 {
		t.Fatal("no adds in the first phase")
	}
	boss.hp = boss.def.HP * 6 / 10 // "Wake the Sentries": two ruin_sentry
	boss.state, boss.target = chase, p.char.ID
	before := len(z.monsters)
	hp := p.hp
	if !swingAdds(boss, z, w.nowMs()) {
		t.Fatal("the second phase summons")
	}
	adds := owned(z, boss)
	if adds != 2 || len(z.monsters) != before+2 || p.hp != hp {
		t.Fatalf("two sentries come in and nothing hits: %d adds, hp %v -> %v", adds, hp, p.hp)
	}
	for _, m := range z.monsters {
		if m.owner == boss.id && (m.def.ID != "ruin_sentry" || m.state != chase || m.target != p.char.ID || m.stage != 0) {
			t.Fatalf("an add fights for the boss and does not hold the hall open: %+v", m)
		}
	}

	// the cap, and the boss falling takes its adds along
	for range 10 {
		boss.windupUntil = 0
		swingAdds(boss, z, w.nowMs())
	}
	if owned(z, boss) != maxAdds {
		t.Fatalf("adds stop at the cap: %d", owned(z, boss))
	}
	z.hurtMonster(boss, p, boss.hp, w.nowMs())
	if owned(z, boss) != 0 {
		t.Fatal("the adds fall with the boss")
	}
	clock.Add(corpseMs + 100)
	z.tick(w.nowMs())
	for _, m := range z.monsters {
		if m.owner != 0 {
			t.Fatal("dead adds are removed for good")
		}
	}
}

func TestBossEnrages(t *testing.T) {
	w, clock, p, boss, conn := ruinsBoss(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	z := p.zone
	ms := boss.def.Boss.EnrageMs
	if ms != 360000 {
		t.Fatalf("the ruins guardian enrages after 6 minutes: %d", ms)
	}
	z.chase(boss, w.nowMs(), 0.05) // the fight starts
	atk0, iv0 := boss.fx.atkMul(), boss.fx.intervalMul()
	clock.Add(time.Duration(ms-1) * time.Millisecond)
	z.chase(boss, w.nowMs(), 0.05)
	if boss.enraged {
		t.Fatal("not yet")
	}
	clock.Add(time.Millisecond)
	z.chase(boss, w.nowMs(), 0.05)
	if !boss.enraged || boss.fx.byID("enrage") == nil || boss.fx.atkMul() <= atk0 || boss.fx.intervalMul() >= iv0 {
		t.Fatalf("enraged: atk %v -> %v, interval %v -> %v", atk0, boss.fx.atkMul(), iv0, boss.fx.intervalMul())
	}
	if s := conn.last("sys"); s == nil || s["text"] != boss.def.Name+" is enraged. End this quickly!" {
		t.Fatalf("announced: %v", s)
	}
	clock.Add(10 * time.Minute) // a status that never wears off during the fight
	boss.tickEffectsForTest(z, w.nowMs())
	if boss.fx.byID("enrage") == nil {
		t.Fatal("it stays enraged")
	}

	boss.dropTarget() // a wipe: the boss resets, calm and with a fresh clock
	z.tickMonster(boss, w.nowMs(), 0.05)
	if boss.enraged || boss.fightAt != 0 || boss.fx.byID("enrage") != nil {
		t.Fatal("a leash break calms it")
	}
}

func (m *monster) tickEffectsForTest(z *zone, now int64) { z.tickMonsterEffects(m, now) }
