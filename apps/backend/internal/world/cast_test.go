package world

import (
	"encoding/json"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
	"math"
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
		m.homeX, m.homeY = m.x, m.y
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

func TestSkillStatusesStunSlowAndBreak(t *testing.T) {
	w, _, c := setup(t)
	c.Build = []byte(`{"skills":{"shield_bash":1}}`)
	p := w.Join(&fakeConn{}, c)
	ms := fightSpot(t, w, p, 1)
	m := ms[0]
	w.Handle(p, Input{T: "use", A: "shield_bash", TID: m.id})
	stun, _ := w.deps.Data.Abilities.Status("stun")
	crack, crackDef := w.deps.Data.Abilities.Status("armor_crack")
	if m.fx[stun] == nil || m.fx[crack] == nil || m.fx[crack].stacks != 2 {
		t.Fatalf("shield bash stuns and cracks armour twice: %+v", m.fx)
	}
	if got, want := m.fx.defMul(), 1-crackDef.Pow*2; got != want {
		t.Fatalf("armour crack lowers defence: %v want %v", got, want)
	}
	words, ok := m.fx.bits().([]uint32) // armor_crack's index is past 31: the mask becomes words
	if !ok || words[stun>>5]&(1<<uint(stun&31)) == 0 || words[crack>>5]&(1<<uint(crack&31)) == 0 {
		t.Fatalf("others see both statuses in the mask: %v", m.fx.bits())
	}

	// Stunned: the monster neither moves nor attacks.
	w.mu.Lock()
	x, y := m.x, m.y
	m.state, m.target = chase, p.char.ID
	p.x += 200
	now := w.nowMs()
	p.zone.tickMonster(m, now+100, 0.05)
	if m.x != x || m.y != y {
		t.Fatal("a stunned monster does not move")
	}
	p.zone.tickMonster(m, now+5000, 0.05) // stun over
	w.mu.Unlock()
	if m.fx[stun] != nil || (m.x == x && m.y == y) {
		t.Fatal("the stun ends and the monster moves again")
	}
}

func TestDamageOverTimeAndSelfBuff(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	ms := fightSpot(t, w, p, 1)
	m := ms[0]
	burn, bd := w.deps.Data.Abilities.Status("burn")
	guard, gd := w.deps.Data.Abilities.Status("guard")
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.nowMs()
	m.fx.add(burn, bd, now+4000, 1, 0, 10, p.char.ID, now)
	hp := m.hp
	p.zone.tickMonster(m, now+1000, 0.05)
	if m.hp != hp-10 {
		t.Fatalf("burn ticks each second: %d -> %d", hp, m.hp)
	}
	p.fx.add(guard, gd, now+6000, 1, 0, 0, p.char.ID, now)
	if p.fx.defMul() != gd.DefMul || len(p.fx.mine(now)) != 1 {
		t.Fatal("guard stance raises defence and shows in your own status list")
	}
	w.tickPlayerEffects(p, now+7000, 0.05)
	if len(p.fx) != 0 {
		t.Fatal("statuses expire")
	}
}

func TestMovementSkillsAndKnockback(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level = "assassin", 200
	c.Build = []byte(`{"skills":{"shadow_step":1}}`)
	p := w.Join(&fakeConn{}, c)
	if w.deps.Data.Abilities.Get("shadow_step").Move != "behind" {
		t.Skip("data changed")
	}
	m := fightSpot(t, w, p, 1)[0]
	w.mu.Lock()
	m.x += 120 // 150 px away: inside shadow step's range
	w.mu.Unlock()
	w.Handle(p, Input{T: "use", A: "shadow_step", TID: m.id})
	if p.x <= m.x {
		t.Fatalf("shadow step lands behind the target: player %v monster %v", p.x, m.x)
	}

	c2 := c
	c2.ID, c2.Job = 2, "ranger"
	c2.Build = []byte(`{"skills":{"power_shot":1}}`)
	r := w.Join(&fakeConn{}, c2)
	m2 := fightSpot(t, w, r, 1)[0]
	x0 := m2.x
	w.Handle(r, Input{T: "use", A: "power_shot", TID: m2.id})
	if m2.x <= x0 {
		t.Fatalf("power shot pushes the target away: %v -> %v", x0, m2.x)
	}
}

func TestBarrierAbsorbs(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	defer w.mu.Unlock()
	p.shield = 30
	left, flags := w.absorb(p, 50)
	if left != 20 || flags&flagShield == 0 || p.shield != 0 {
		t.Fatalf("the barrier takes the hit first: left %d shield %v", left, p.shield)
	}
	left, flags = w.absorb(p, 10)
	if left != 10 || flags != 0 {
		t.Fatal("an empty barrier absorbs nothing")
	}
	ab := *w.deps.Data.Abilities.Get("sacred_ward")
	w.grantBarrier(p, &ab, 1)
	if want := ab.Barrier * p.stats.Matk; p.shield != float64(int(want+0.5)) {
		t.Fatalf("barrier = share × matk: %v want %v", p.shield, want)
	}
}

func TestRunesBuyCastAndLevel(t *testing.T) {
	w, _, c := setup(t)
	c.Job = "mage"
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.Handle(p, Input{T: "inv", Op: "buyrune", El: ptr("fire")})
	if conn.last("no")["why"] != errNoRuneHere.Error() {
		t.Fatal("runes are bought from a rune merchant")
	}
	standBy(t, w, p, "runesmith:eldoria")
	gold := p.char.Gold
	w.Handle(p, Input{T: "inv", Op: "buyrune", El: ptr("fire")})
	if p.build.Runes.Lv["fire"] != 1 || p.char.Gold != gold {
		t.Fatalf("the first rune is free: lv %v gold %d", p.build.Runes.Lv, p.char.Gold)
	}
	w.Handle(p, Input{T: "inv", Op: "buyrune", El: ptr("water")})
	if conn.last("no")["why"] != errNoGold.Error() {
		t.Fatal("the second rune costs gold")
	}

	m := fightSpot(t, w, p, 1)[0]
	hp := m.hp
	w.Handle(p, Input{T: "use", A: "fireball", TID: m.id})
	if conn.last("no")["why"] != errRuneNotSlotted.Error() || m.hp != hp {
		t.Fatal("a rune must be slotted to cast")
	}
	w.Handle(p, Input{T: "rune", Slot2: 0, El: ptr("fire")})
	w.mu.Lock()
	p.gcdUntil = 0
	w.mu.Unlock()
	w.Handle(p, Input{T: "use", A: "fireball", TID: m.id})
	if why := conn.last("no"); m.hp >= hp {
		t.Fatalf("fireball hits: %v", why)
	}
	if p.build.Runes.Xp["fire"] != w.deps.Data.Abilities.RuneXpPerCast {
		t.Fatal("a rune cast trains its element")
	}
	ab := w.deps.Data.Abilities
	w.mu.Lock()
	ab.GainRuneXp(&p.build, "fire", ab.RuneXp[1]+ab.RuneXp[2])
	w.mu.Unlock()
	if p.build.Runes.Lv["fire"] != 3 {
		t.Fatalf("rune XP levels the rune: %d", p.build.Runes.Lv["fire"])
	}
	var locked string
	for _, a := range ab.List {
		if a.Kind == "rune" && a.El == "water" && a.Proc == nil {
			locked = a.ID
			break
		}
	}
	w.Handle(p, Input{T: "use", A: locked, TID: m.id})
	if conn.last("no")["why"] != errRuneNotSlotted.Error() {
		t.Fatal("an unowned rune element can't be cast")
	}
	w.mu.Lock()
	p.build.Runes.Lv["fire"] = 1 // slotted but below the rune's unlock level
	w.mu.Unlock()
	var high string
	for _, a := range ab.List {
		if a.Kind == "rune" && a.El == "fire" && a.Proc == nil && a.Unlock > 1 {
			high = a.ID
			break
		}
	}
	w.Handle(p, Input{T: "use", A: high, TID: m.id})
	if why, _ := conn.last("no")["why"].(string); len(why) < 8 || why[:8] != "Requires" {
		t.Fatalf("a rune below its unlock level is locked: %v", why)
	}
}

func TestRuneSlotFromTheWire(t *testing.T) {
	w, _, c := setup(t)
	c.Build = []byte(`{"skills":{},"runes":{"lv":{"fire":1}}}`)
	p := w.Join(&fakeConn{}, c)
	var in Input
	if err := json.Unmarshal([]byte(`{"t":"rune","slot":1,"el":"fire"}`), &in); err != nil || in.Slot2 != 1 {
		t.Fatalf("a numeric slot decodes: %+v %v", in, err)
	}
	var eq Input
	if err := json.Unmarshal([]byte(`{"t":"inv","op":"unequip","slot":"weapon"}`), &eq); err != nil || eq.Slot != "weapon" || eq.Slot2 != -1 {
		t.Fatalf("an equipment slot still decodes: %+v %v", eq, err)
	}
	w.Handle(p, in)
	if s := p.build.Runes.Slots; len(s) != 2 || s[1] == nil || *s[1] != "fire" {
		t.Fatalf("the rune goes in its slot: %v", s)
	}
}

func ptr(s string) *string { return &s }

func TestFearAndWallStun(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	m := fightSpot(t, w, p, 1)[0]
	ab := w.deps.Data.Abilities
	w.mu.Lock()
	i, fear := ab.Status("fear")
	now := w.nowMs()
	m.fx.add(i, fear, now+2000, 1, 0, 0, p.char.ID, now)
	m.state, m.target = chase, p.char.ID
	d0 := math.Hypot(m.x-p.x, m.y-p.y)
	p.zone.tickMonster(m, now, 0.5)
	if d := math.Hypot(m.x-p.x, m.y-p.y); d <= d0 || m.windupUntil != 0 {
		t.Fatalf("a feared monster runs away: %v -> %v", d0, d)
	}
	delete(m.fx, i)
	// push the monster into the first wall to its right
	x := m.x
	for !p.zone.def.Blocked(x+40, m.y) {
		x += 4
		if x > m.x+2000 {
			w.mu.Unlock()
			t.Skip("no wall nearby")
		}
	}
	m.x, p.x, p.y = x, x-30, m.y
	p.zone.displace(p, &skill.Disp{Kind: "push", Dist: 64, WallStun: true}, []int64{m.id}, 0, 0)
	stunned := m.fx.stunned()
	w.mu.Unlock()
	if !stunned {
		t.Fatal("a push into a wall stuns")
	}
}

func TestFusionNeedsBothRunes(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level = "mage", 60
	c.Build = []byte(`{"skills":{},"runes":{"lv":{"fire":5,"water":4},"slots":["fire","water"]}}`)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	m := fightSpot(t, w, p, 1)[0]
	hp := m.hp
	w.Handle(p, Input{T: "use", A: "fu_steam", TID: m.id})
	if why, _ := conn.last("no")["why"].(string); m.hp != hp || why != "Both runes need level 5" {
		t.Fatalf("a fusion needs both runes at level 5: %q", why)
	}
	w.mu.Lock()
	p.build.Runes.Lv["water"] = 5
	w.mu.Unlock()
	w.Handle(p, Input{T: "use", A: "fu_steam", TID: m.id})
	if m.hp >= hp {
		t.Fatalf("the fusion hits: %v", conn.last("no"))
	}

	k := c
	k.ID, k.Job = 2, "knight"
	kc := &fakeConn{}
	kn := w.Join(kc, k)
	w.Handle(kn, Input{T: "use", A: "fu_steam", TID: m.id})
	if kc.last("no")["why"] != errWrongClass.Error() {
		t.Fatal("classes with their own runes can't cast fusions")
	}
}
