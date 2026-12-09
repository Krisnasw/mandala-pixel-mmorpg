package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

func TestAurasFortifyTheHolderAndEnfeebleEnemies(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level = "berserker", 120
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.Handle(p, Input{T: "aura", Key: "dread"})
	if conn.last("no")["why"] != "Requires stage 4: finish its class quest" {
		t.Fatalf("stage gate: %v", conn.last("no"))
	}
	w.Handle(p, Input{T: "aura", Key: "valor"})
	if conn.last("no")["why"] != "Not an aura of this class" {
		t.Fatal("class gate")
	}
	w.mu.Lock()
	p.char.Stage = 4
	w.mu.Unlock()
	w.Handle(p, Input{T: "aura", Key: "dread"})
	if p.build.Skills[skill.AuraKey] == 0 {
		t.Fatal("the aura is on")
	}

	m := fightSpot(t, w, p, 1)[0]
	w.mu.Lock()
	atk0 := m.fx.atkMul()
	w.tickAura(p, w.nowMs())
	atk1 := m.fx.atkMul()
	w.mu.Unlock()
	if atk1 >= atk0 || atk1 < 0.89 {
		t.Fatalf("dread enfeebles nearby enemies by 10%%: %v -> %v", atk0, atk1)
	}

	w.Handle(p, Input{T: "aura", Key: "bloodlust"})
	w.mu.Lock()
	p.auraAt = 0
	w.tickAura(p, w.nowMs())
	iv := p.fx.intervalMul()
	w.mu.Unlock()
	if iv >= 1 {
		t.Fatalf("bloodlust quickens the holder: %v", iv)
	}
	w.Handle(p, Input{T: "aura", Key: ""})
	if _, on := p.build.Skills[skill.AuraKey]; on {
		t.Fatal("turned off")
	}
}

func TestStatusModsMatchTheClient(t *testing.T) {
	w, _, _ := setup(t)
	ab := w.deps.Data.Abilities
	fx := effects{}
	add := func(id string, pow float64, stacks int) {
		i, d := ab.Status(id)
		fx.add(i, d, 1<<40, stacks, pow, 0, 0, 0)
	}
	add("might", 0.15, 1)
	add("enfeeble", 0.1, 1)
	add("fortify", 0.2, 1)
	add("armor_crack", 0.1, 2)
	add("expose", 0.2, 1)
	add("clarity", 0.8, 1)
	near := func(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }
	if !near(fx.atkMul(), 1.15*0.9) || !near(fx.defMul(), 1.2*0.8) || !near(fx.takeMul(""), 1.2) || fx.cdr() != 0.5 {
		t.Fatalf("atk %v def %v take %v cdr %v", fx.atkMul(), fx.defMul(), fx.takeMul(""), fx.cdr())
	}
}

func TestProcRunesFollowTheSignatureSkill(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level = "knight", 30
	c.Build = []byte(`{"skills":{"shield_bash":1},"runes":{"lv":{"fire":3},"slots":["fire",null]}}`)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	ms := fightSpot(t, w, p, 2)
	w.mu.Lock()
	ms[0].hp, ms[1].hp = 1<<30, 1<<30
	ms[1].x, ms[1].y = p.x+30, p.y // inside Burning Bulwark's burst around the knight
	hp1 := ms[1].hp
	p.res = p.stats.MaxRes
	w.mu.Unlock()
	w.Handle(p, Input{T: "use", A: "shield_bash", TID: ms[0].id})
	if p.cdReady["pr_knight_fire_skill"] == 0 || ms[1].hp >= hp1 {
		t.Fatalf("Burning Bulwark follows Shield Bash: cd %v hp %d->%d %v", p.cdReady["pr_knight_fire_skill"], hp1, ms[1].hp, conn.last("no"))
	}
	if p.build.Runes.Xp["fire"] == 0 {
		t.Fatal("a proc trains its rune")
	}
}

func TestComboFinisherHitsAroundTheTarget(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level, c.Stage = "mage", 80, 3
	c.Build = []byte(`{"skills":{"arcane_bolt":1,"elemental_surge":1}}`)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	if w.deps.Data.Abilities.Combos.For("mage").Steps[1] != "elemental_surge" {
		t.Skip("data changed")
	}
	ms := fightSpot(t, w, p, 2)
	w.mu.Lock()
	ms[0].hp, ms[1].hp = 1<<30, 1<<30
	ms[1].x, ms[1].y = ms[0].x+40, ms[0].y
	w.mu.Unlock()
	cast := func(id string) {
		w.mu.Lock()
		p.gcdUntil, p.cdReady[id], p.res, p.cast = 0, 0, p.stats.MaxRes, nil
		w.mu.Unlock()
		w.Handle(p, Input{T: "use", A: id, TID: ms[0].id})
		w.mu.Lock()
		if p.cast != nil { // finish a cast time at once
			w.fire(p, p.cast, w.nowMs())
			p.cast = nil
		}
		w.mu.Unlock()
	}
	cast("arcane_bolt")
	cast("elemental_surge")
	if conn.last("combo")["i"] != 2.0 {
		t.Fatalf("two steps: %v %v", conn.last("combo"), conn.last("no"))
	}
	hp := ms[1].hp
	cast("arcane_bolt")
	if conn.last("combo")["i"] != 3.0 || ms[1].hp >= hp || p.combo != 0 {
		t.Fatalf("the finisher bursts around the target: %v hp %d->%d", conn.last("combo"), hp, ms[1].hp)
	}
}

func TestLoadoutsSaveAndRelearn(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level = "knight", 20
	c.Build = []byte(`{"skills":{"shield_bash":3}}`)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	if len(p.asc.Loadouts) != loadoutSlots {
		t.Fatal("every loadout slot is listed")
	}
	w.Handle(p, Input{T: "asc", Op: "save", Slot2: 1, Name: "Tank<script>"})
	w.mu.Lock()
	p.build.Skills["shield_bash"] = 1
	w.mu.Unlock()
	w.Handle(p, Input{T: "asc", Op: "load", Slot2: 1})
	if p.build.Skills["shield_bash"] != 3 {
		t.Fatalf("the loadout is learned back: %v %v", p.build.Skills, conn.last("no"))
	}
	if lo := p.asc.Loadouts[1].(loadout); lo.Name != "Tankscript" {
		t.Fatalf("the name is cleaned: %q", lo.Name)
	}
	w.Handle(p, Input{T: "asc", Op: "load", Slot2: 0})
	if conn.last("no")["why"] != errBadLoadout.Error() {
		t.Fatal("an empty slot can't be loaded")
	}
}

// fixedRand rolls the same value every time: 0 makes every chance succeed, 0.999 every chance fail.
type fixedRand struct{ v float64 }

func (r fixedRand) Float64() float64     { return r.v }
func (r fixedRand) Int64N(n int64) int64 { return int64(r.v * float64(n)) }

func TestDodgeLifestealVenomAndElements(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level = "assassin", 30
	p := w.Join(&fakeConn{}, c)
	m := fightSpot(t, w, p, 1)[0]
	ab := w.deps.Data.Abilities
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.nowMs()

	// dodge: a roll under the dodge chance misses
	w.deps.Rand = fixedRand{0}
	p.stats.Dodge = 10
	hp := p.hp
	m.state, m.target, m.windupUntil = chase, p.char.ID, now-1
	m.x, m.y = p.x+10, p.y
	p.zone.chase(m, now, 0.05)
	if p.hp != hp {
		t.Fatalf("a dodged blow does no damage: %v -> %v", hp, p.hp)
	}

	// lifesteal and venom ride on landed hits
	p.hp, p.stats.Lifesteal = 10, 50
	i, venom := ab.Status("venom")
	p.fx.add(i, venom, now+5000, 1, 0.15, 0, p.char.ID, now)
	w.afterHit(p, m, 20, now)
	if p.hp != 20 || m.fx.byID("poison") == nil {
		t.Fatalf("50%% lifesteal heals 10, venom poisons: hp %v poison %v", p.hp, m.fx.byID("poison"))
	}

	// elemental weakness: only the weakened element hits harder
	j, weak := ab.Status("elem_weak")
	m.fx.add(j, weak, now+5000, 1, 0.1, 0, p.char.ID, now).el = "fire"
	if m.fx.takeMul("fire") != 1.1 || m.fx.takeMul("water") != 1 || m.fx.takeMul("") != 1 {
		t.Fatalf("elem_weak: fire %v water %v", m.fx.takeMul("fire"), m.fx.takeMul("water"))
	}

	// cleanse lifts harmful effects only
	k, poison := ab.Status("poison")
	p.fx.add(k, poison, now+5000, 1, 0, 1, 0, now)
	if !p.fx.cleanse(-1) || p.fx.byID("poison") != nil || p.fx.byID("venom") == nil {
		t.Fatal("cleanse removes debuffs and keeps buffs")
	}
}

func TestPurityAuraLiftsOneDebuffPerPeriod(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level = "cleric", 120
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	p.char.Stage = 4 // the stage comes from finished trials on join
	w.mu.Unlock()
	w.Handle(p, Input{T: "aura", Key: "purity"})
	if p.build.Skills[skill.AuraKey] == 0 {
		t.Fatal("purity is on")
	}
	ab := w.deps.Data.Abilities
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.nowMs()
	for _, id := range []string{"poison", "burn"} {
		i, d := ab.Status(id)
		p.fx.add(i, d, now+60000, 1, 0, 1, 0, now)
	}
	w.tickAura(p, now)
	left := 0
	for _, f := range p.fx {
		if f.def.Debuff {
			left++
		}
	}
	if left != 1 {
		t.Fatalf("one debuff lifted per period: %d left", left)
	}
	p.auraAt = 0
	w.tickAura(p, now+1000)
	if len(p.fx) == 0 {
		t.Fatal("not again before the period ends")
	}
}
