package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

func armPlayer(t *testing.T, level int) (*World, *Player, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	c.Level = level
	conn := &fakeConn{}
	p := w.Join(conn, c)
	return w, p, conn
}

func giveBase(w *World, p *Player, base string, qty int) {
	w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}}, newUID)
}

func TestArmEnhanceSuccess(t *testing.T) {
	w, p, conn := armPlayer(t, 30)
	w.deps.Rand = lowRand{}
	p.char.Gold = 25000
	giveBase(w, p, "arm_shard", 5)
	w.Handle(p, Input{T: "inv", Op: "arm", Slot: "weapon"})
	if p.gear.arm["weapon"] != 1 || p.char.Gold != 15000 || p.bag.CountBase("arm_shard") != 4 {
		t.Fatalf("+1 costs 10000 gold and a shard: %v gold %d shards %d", p.gear.arm, p.char.Gold, p.bag.CountBase("arm_shard"))
	}
	if conn.last("sys")["cue"] != "upgrade_ok" {
		t.Fatalf("the enhance animation waits for upgrade_ok: %v", conn.last("sys"))
	}
	arm := conn.last("inv")["gear"].(map[string]any)["arm"].(map[string]any)
	if arm["weapon"] != 1.0 {
		t.Fatalf("inv carries the gear: %v", arm)
	}
}

func TestArmFailureFallsBackToMilestone(t *testing.T) {
	w, p, conn := armPlayer(t, 30)
	w.deps.Rand = fixedRand{0.999} // every chance below 100% fails
	p.char.Gold = 1_000_000
	giveBase(w, p, "arm_core", 9)
	p.gear.arm["weapon"], p.gear.arm["armor"] = 7, 6
	w.Handle(p, Input{T: "inv", Op: "arm", Slot: "weapon"})
	w.Handle(p, Input{T: "inv", Op: "arm", Slot: "armor"})
	if p.gear.arm["weapon"] != 6 || p.gear.arm["armor"] != 6 {
		t.Fatalf("+7 falls to +6; +6 holds at its milestone: %v", p.gear.arm)
	}
	if conn.last("sys")["cue"] != "upgrade_fail" || p.char.Gold != 1_000_000-80000-70000 {
		t.Fatalf("a failure still costs: gold %d, %v", p.char.Gold, conn.last("sys"))
	}
}

func TestArmRefusals(t *testing.T) {
	w, p, conn := armPlayer(t, 29)
	w.deps.Rand = lowRand{}
	p.char.Gold = 1_000_000
	giveBase(w, p, "arm_shard", 9)
	refused := func(op Input, want error) {
		t.Helper()
		before, gold := p.gear.marshal(), p.char.Gold
		w.Handle(p, op)
		if conn.last("no")["why"] != want.Error() || string(p.gear.marshal()) != string(before) || p.char.Gold != gold {
			t.Fatalf("%v: %v", want, conn.last("no"))
		}
	}
	refused(Input{T: "inv", Op: "arm", Slot: "weapon"}, errArmLevel)
	p.char.Level = 30
	refused(Input{T: "inv", Op: "arm", Slot: "nope"}, errArmSlot)
	p.gear.arm["ring"] = item.ArmMax
	refused(Input{T: "inv", Op: "arm", Slot: "ring"}, errArmMax)
	p.char.Gold = 9999
	refused(Input{T: "inv", Op: "arm", Slot: "weapon"}, errNoGold)
	p.char.Gold = 1_000_000
	p.gear.arm["weapon"] = 6 // needs a core
	refused(Input{T: "inv", Op: "arm", Slot: "weapon"}, errNoArmMat)
}

func TestArmBoostsStatsFromLevel30(t *testing.T) {
	w, p, _ := armPlayer(t, 30)
	d := w.deps.Data
	p.bag.Eq["weapon"] = item.Item{Base: "longsword", Rar: 0, Ilvl: 10, Aff: []item.Affix{}, Qty: 1}
	p.recalcStats(d)
	base := p.stats.Atk
	p.gear.arm["weapon"] = 6
	p.recalcStats(d)
	if p.stats.Atk <= base {
		t.Fatalf("+6 raises the weapon's attack: %v vs %v", p.stats.Atk, base)
	}
	p.char.Level = 29
	p.recalcStats(d)
	low, _ := d.StatsFor("knight", 0, 29)
	if p.stats.Atk != low.Atk+d.Items.Stats(p.bag.Eq["weapon"])["atk"] {
		t.Fatalf("below level 30 armaments do nothing: %v", p.stats.Atk)
	}
	// every accessory slot at +5 adds the first accessory set's flat bonus
	p.char.Level = 30
	for _, s := range []string{"amulet", "ring", "back"} {
		p.gear.arm[s] = 5
	}
	p.gear.arm["weapon"] = 0
	p.recalcStats(d)
	if got := p.stats.Atk - base; got != 50 {
		t.Fatalf("accessory set +5 adds 50 attack: %v", got)
	}
}

func TestGearSetBonusThresholds(t *testing.T) {
	w, p, _ := armPlayer(t, 40)
	d := w.deps.Data
	p.recalcStats(d)
	bare := p.stats
	wear := func(ids ...string) {
		p.bag.Eq = map[string]item.Item{}
		for _, id := range ids {
			p.bag.Eq[d.Items.Def(id).Slot] = item.Item{Base: id, Ilvl: 1, Aff: []item.Affix{}, Qty: 1}
		}
		p.recalcStats(d)
	}
	wear("rb_circlet")
	one := p.stats
	wear("rb_circlet", "rb_amulet")
	two := p.stats
	if two.Mdef <= one.Mdef*1.05 || two.MaxRes <= one.MaxRes {
		t.Fatalf("2 pieces unlock +12%% mana and +10%% magic defense: %+v vs %+v", two, one)
	}
	wear("rb_circlet", "rb_amulet", "rb_ring", "rb_cloak")
	four := p.stats
	if four.Atk <= two.Atk || four.Matk <= two.Matk {
		t.Fatalf("4 pieces add the attack bonus: %+v vs %+v", four, two)
	}
	_ = bare
}

// bossRun clears the Ruins on hard, then plays the boss as diff.
func bossRun(t *testing.T, diff string) (*World, *Player) {
	t.Helper()
	w, _, c := dungeonWorld(t)
	w.deps.Rand = lowRand{}
	p := atRuinsGate(t, w, &fakeConn{}, c)
	w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins", Diff: "hard"})
	w.mu.Lock()
	r := p.run
	for range r.last() {
		clearStage(w, p)
	}
	room := r.m.Rooms[w.deps.Data.Dungeons.BossRoom]
	p.x, p.y = gamedata.TileCenter(room.CX), gamedata.TileCenter(room.CY)
	w.tickDungeons(w.nowMs())
	r.diff = diff
	clearStage(w, p)
	w.mu.Unlock()
	return w, p
}

func TestBossDropsArmamentMaterialsByDifficulty(t *testing.T) {
	for diff, want := range map[string]int{"normal": 0, "hard": 0, "nightmare": 2, "armageddon": 3} {
		_, p := bossRun(t, diff)
		if got := p.bag.CountBase("arm_shard"); got != want {
			t.Errorf("%s boss: %d shards, want %d", diff, got, want)
		}
	}
}
