package world

import (
	"strings"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// crystalPlayer joins a player standing on the first red crystal of the Frostveil Depths.
func crystalPlayer(t *testing.T) (*World, *testClock, *Player, *fakeConn, string) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	var id string
	for _, o := range w.deps.Data.Objects[depthZone] {
		if o.Kind == "crystal" {
			id, c.X, c.Y = o.ID, o.X, o.Y
			break
		}
	}
	if id == "" {
		t.Fatal("the Depths have no crystals")
	}
	c.Level, c.Zone, c.HasPos = 30, depthZone, true
	conn := &fakeConn{}
	return w, clock, w.Join(conn, c), conn, id
}

func TestCrystalGatherPaysCapsAndRegrows(t *testing.T) {
	w, clock, p, conn, id := crystalPlayer(t)
	gather := func() string {
		conn.msgs = nil
		w.Handle(p, Input{T: "obj", Op: "gather", Key: id})
		if no := conn.last("no"); no != nil {
			return no["why"].(string)
		}
		return ""
	}
	if why := gather(); why != "" || p.shop.RD != 5 || p.life.DM.G != 5 {
		t.Fatalf("first gather: %q, RD %d, today %d", why, p.shop.RD, p.life.DM.G)
	}
	if rd := conn.last("rd"); rd["n"] != 5.0 || rd["d"] != 5.0 || rd["why"] != "gather" {
		t.Fatalf("rd message %v", rd)
	}
	if cr := conn.last("crystals")["list"].([]any); len(cr) != 1 || cr[0].([]any)[0] != id || cr[0].([]any)[2] != float64(crystalRegrowMs) {
		t.Fatalf("regrowth list %v", cr)
	}
	if dm := conn.last("life")["life"].(map[string]any)["dm"].(map[string]any); dm["g"] != 5.0 {
		t.Fatalf("life.dm %v", dm)
	}
	if why := gather(); why != errCrystalGrowing.Error() {
		t.Fatalf("a crystal grows back first: %q", why)
	}
	clock.Add(crystalRegrowMs*time.Millisecond + time.Millisecond)
	p.life.DM.G = 48 // two short of the cap: the last gather pays only what is left
	if why := gather(); why != "" || p.shop.RD != 7 || p.life.DM.G != 50 {
		t.Fatalf("capped gather: %q, RD %d, today %d", why, p.shop.RD, p.life.DM.G)
	}
	clock.Add(crystalRegrowMs*time.Millisecond + time.Millisecond)
	if why := gather(); !strings.HasPrefix(why, "You have gathered today's Red Diamonds") || p.shop.RD != 7 {
		t.Fatalf("the day's cap: %q, RD %d", why, p.shop.RD)
	}
	clock.Add(24 * time.Hour)
	if why := gather(); why != "" || p.shop.RD != 12 || p.life.DM.G != 5 {
		t.Fatalf("a new day: %q, RD %d, today %d", why, p.shop.RD, p.life.DM.G)
	}
}

func TestCrystalNeedsTheDepthsAndReach(t *testing.T) {
	w, _, p, conn, id := crystalPlayer(t)
	p.x += 400
	w.Handle(p, Input{T: "obj", Op: "gather", Key: id})
	if conn.last("no")["why"] != errNotNear.Error() || p.shop.RD != 0 {
		t.Fatalf("too far: %v", conn.last("no"))
	}
}

// zeroRand makes every roll succeed and pick the first of anything.
type zeroRand struct{ v float64 }

func (r zeroRand) Float64() float64   { return r.v }
func (r zeroRand) Int64N(int64) int64 { return 0 }

func TestEliteDropsAWhistleAndBossesDropReins(t *testing.T) {
	w, _, _ := dungeonWorld(t)
	d := w.deps.Data
	has := func(items []item.Item, base string) bool {
		for _, it := range items {
			if it.Base == base {
				return true
			}
		}
		return false
	}
	if got := d.Items.Loot(zeroRand{0}, 5, true, "knight", false, 1, 1); !has(got.Items, "pet_ember_kit") {
		t.Fatalf("an elite drops a whistle: %+v", got.Items)
	}
	if got := d.Items.Loot(zeroRand{0.99}, 5, true, "knight", false, 1, 1); has(got.Items, "pet_ember_kit") {
		t.Fatalf("rarely: %+v", got.Items)
	}
	if got := d.Comp.GroundMount(zeroRand{0}); got != d.Comp.GroundMounts[0] {
		t.Fatalf("a dungeon boss carries ground reins: %q", got)
	}
	if got := d.Comp.GroundMount(zeroRand{0.5}); got != "" {
		t.Fatalf("not every time: %q", got)
	}
	if got := d.Comp.WorldMount(zeroRand{0}, 119); got != "" {
		t.Fatalf("no flier below its level: %q", got)
	}
	if got := d.Comp.WorldMount(zeroRand{0}, 200); got == "" {
		t.Fatal("a level 200 world boss drops fliers' reins")
	}
}

func TestQuartermasterSellsTheFirstPetAndMountOnce(t *testing.T) {
	w, _, p, conn := compPlayer(t)
	m := w.deps.Data.Items.Merchants["eldoria"][0]
	w.transfer(p, "eldoria", m.X, m.Y)
	p.char.Gold = 1_000_000
	for _, base := range []string{"pet_moss_sprout", "mount_plains_strider"} {
		conn.msgs = nil
		w.Handle(p, Input{T: "inv", Op: "buy", Base: base, Qty: 1})
		if no := conn.last("no"); no != nil || p.bag.CountBase(base) != 1 {
			t.Fatalf("%s: refused %v", base, no)
		}
		w.Handle(p, Input{T: "inv", Op: "buy", Base: base, Qty: 1})
		if conn.last("no")["why"] != errBoughtOnce.Error() || p.bag.CountBase(base) != 1 {
			t.Fatalf("%s sells once: %v", base, conn.last("no"))
		}
	}
	w.transfer(p, StartZone, p.x, p.y)
	w.Handle(p, Input{T: "inv", Op: "buy", Base: "pet_moss_sprout", Qty: 1})
	if conn.last("no")["why"] == "" {
		t.Fatal("only in Eldoria")
	}
}

func TestPetSkillsCastOnCooldownAndWhenWorthIt(t *testing.T) {
	w, _, p, _ := compPlayer(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	pet := compPet(p, "a", "moss_sprout", 1, 0, 50)
	p.comp.Pet = pet.UID
	p.hp = p.stats.MaxHP * 0.5
	now := w.nowMs()
	w.tickPet(p, now)
	want := p.stats.MaxHP*0.5 + float64(int(0.06*p.stats.MaxHP+0.5))
	if p.hp != want || len(p.zone.ev) == 0 || p.zone.ev[len(p.zone.ev)-1][1] != evPetSkill {
		t.Fatalf("Mending Spores heals 6%% of health: hp %v want %v, ev %v", p.hp, want, p.zone.ev)
	}
	before := p.hp
	w.tickPet(p, now+11_999)
	if p.hp != before {
		t.Fatal("12 s cooldown")
	}
	w.tickPet(p, now+12_000)
	if p.hp <= before {
		t.Fatal("heals again after the cooldown")
	}
	p.hp, p.petAt = p.stats.MaxHP, 0
	w.tickPet(p, now+30_000)
	if p.hp != p.stats.MaxHP || p.petAt != 0 {
		t.Fatal("no cast above 75% health")
	}
}

func TestPetStrikeHitsTheTargetAndBurns(t *testing.T) {
	w, _, p, _ := compPlayer(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	pet := compPet(p, "a", "ember_kit", 10, 2, 50)
	p.comp.Pet = pet.UID
	var m *monster
	for _, o := range p.zone.monsters {
		if o.alive() && !p.zone.inTown(o.x, o.y) {
			m = o
			break
		}
	}
	if m == nil {
		t.Skip("no monster outside the town")
	}
	p.x, p.y, p.target = m.x, m.y, m.id
	hp := m.hp
	w.deps.Rand = zeroRand{0.5}
	w.tickPet(p, w.nowMs())
	if m.hp >= hp {
		t.Fatalf("Ember Bite hurt nothing: %d of %d", m.hp, hp)
	}
	if ev := p.zone.ev[len(p.zone.ev)-1]; ev[1] != evPetSkill || ev[3] != m.id {
		t.Fatalf("the client is told: %v", ev)
	}
}

func TestPetPowerAndRevive(t *testing.T) {
	w, _, p, _ := compPlayer(t)
	r := w.deps.Data.Comp
	if got := r.Power(&companion.Pet{Level: 11, Tier: 2}); got != 1.4*1.1 {
		t.Fatalf("power %v: +1%% a level, times the tier", got)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	div := w.deps.Data.Pets.Divine
	pet := compPet(p, "d", "div_star_phoenix", 1, r.DivineTier, 50)
	p.comp.Pet = pet.UID
	if i := r.KindIndex("div_star_phoenix"); i < 0 {
		t.Fatalf("not in the order: %v", div)
	}
	now := w.nowMs()
	p.hp = 1
	p.zone.hurtPlayerBy(p, 100000, now, nil)
	if !p.alive() || p.hp != float64(int(0.3*p.stats.MaxHP+0.5)) {
		t.Fatalf("Rebirth Flame stands the owner at 30%%: alive %v hp %v", p.alive(), p.hp)
	}
	p.hp = 1
	p.zone.hurtPlayerBy(p, 100000, now, nil)
	if p.alive() {
		t.Fatal("once every 10 minutes")
	}
}
