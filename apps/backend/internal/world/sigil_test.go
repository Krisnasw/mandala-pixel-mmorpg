package world

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

func sigilItem(uid string, sym, shape, st int, sks ...item.SigilSkill) item.Item {
	return item.Item{UID: uid, Base: item.SigilBase(sym, shape), Ilvl: 1, Aff: []item.Affix{}, Qty: 1, St: st, Sks: sks}
}

func sigilPlayer(t *testing.T, level int) (*World, *fakeProgress, *Player, *fakeConn) {
	t.Helper()
	w, fp, c := setup(t)
	c.Level = level
	conn := &fakeConn{}
	return w, fp, w.Join(conn, c), conn
}

func refusal(conn *fakeConn) string {
	if m := conn.last("no"); m != nil {
		return m["why"].(string)
	}
	return ""
}

func TestSigilEquipSwapAndRemove(t *testing.T) {
	w, fp, p, conn := sigilPlayer(t, 60)
	a, b := sigilItem("a", 1, 0, 1), sigilItem("b", 1, 0, 2)
	p.bag.Inv = []item.Item{a, b, {UID: "x", Base: "hp_potion", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}

	w.Handle(p, Input{T: "inv", Op: "sigil", UID: "x"})
	if refusal(conn) != errNotSigil.Error() {
		t.Fatalf("a potion is no sigil: %q", refusal(conn))
	}
	w.Handle(p, Input{T: "inv", Op: "sigil", UID: "a"})
	if p.sig[0] == nil || p.sig[0].UID != "a" || len(p.bag.Inv) != 2 {
		t.Fatalf("a circle sigil goes to slot 0: %+v", p.sig)
	}
	gear := conn.last("inv")["gear"].(map[string]any)
	if sig := gear["sig"].([]any); sig[0] == nil || sig[1] != nil || len(sig) != 6 || len(gear["soul"].([]any)) != 5 {
		t.Fatalf("the inv message carries the whole gear: %v", gear)
	}
	w.Handle(p, Input{T: "inv", Op: "sigil", UID: "b"})
	if p.sig[0].UID != "b" || p.bag.CountBase(item.SigilBase(1, 0)) != 1 {
		t.Fatalf("the sigil in the slot goes back to the bag: %+v", p.sig[0])
	}
	w.saves.Wait()
	var saved []*item.Item
	if err := json.Unmarshal(fp.saves[p.char.ID].Sigils, &saved); err != nil || len(saved) != 6 || saved[0].UID != "b" {
		t.Fatalf("worn sigils are saved with the bag: %s %v", fp.saves[p.char.ID].Sigils, err)
	}
	if got := loadSigils(Character{Sigils: fp.saves[p.char.ID].Sigils}); got[0] == nil || got[0].UID != "b" {
		t.Fatal("and load back")
	}

	w.Handle(p, Input{T: "inv", Op: "unsigil", Slot2: 3})
	if refusal(conn) != item.ErrNotWorn.Error() {
		t.Fatalf("empty slot: %q", refusal(conn))
	}
	full := p.bag.Inv
	p.bag.Inv = make([]item.Item, w.deps.Data.Items.BagSize)
	for i := range p.bag.Inv {
		p.bag.Inv[i] = item.Item{UID: "f", Base: "hp_potion", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}
	}
	w.Handle(p, Input{T: "inv", Op: "unsigil", Slot2: 0})
	if refusal(conn) != item.ErrBagFull.Error() || p.sig[0] == nil {
		t.Fatal("no room: the sigil stays worn")
	}
	p.bag.Inv = full
	w.Handle(p, Input{T: "inv", Op: "unsigil", Slot2: 0})
	if p.sig[0] != nil || p.bag.CountBase(item.SigilBase(1, 0)) != 2 {
		t.Fatalf("unsigil returns it to the bag: %+v", p.bag.Inv)
	}
}

func TestSigilsNeedLevel(t *testing.T) {
	w, _, p, conn := sigilPlayer(t, 49)
	p.bag.Inv = []item.Item{sigilItem("a", 0, 0, 1)}
	w.Handle(p, Input{T: "inv", Op: "sigil", UID: "a"})
	if refusal(conn) != "Requires level 50" || p.sig[0] != nil {
		t.Fatalf("sigils unlock at 50: %q", refusal(conn))
	}
}

func TestSigilSetBonusChangesStats(t *testing.T) {
	w, _, p, conn := sigilPlayer(t, 60)
	base := p.stats
	p.bag.Inv = []item.Item{sigilItem("a", 1, 0, 1), sigilItem("b", 1, 1, 1), sigilItem("c", 2, 2, 1)}
	w.Handle(p, Input{T: "inv", Op: "sigil", UID: "a"})
	if p.stats.Atk != base.Atk {
		t.Fatal("one sigil is no set")
	}
	w.Handle(p, Input{T: "inv", Op: "sigil", UID: "b"})
	if want := float64(int(base.Atk*1.09 + 0.5)); p.stats.Atk != want || p.stats.CritDmg <= base.CritDmg {
		t.Fatalf("two Bright Ember: +9%% damage, +10%% crit damage: atk %v want %v", p.stats.Atk, want)
	}
	if conn.last("stats") == nil {
		t.Fatal("stats are resent")
	}
	w.Handle(p, Input{T: "inv", Op: "unsigil", Slot2: 1})
	if p.stats.Atk != base.Atk {
		t.Fatal("removing one ends the set")
	}
	// the set is a symbol's: a Fallen Angel does not complete Bright Ember
	w.Handle(p, Input{T: "inv", Op: "sigil", UID: "c"})
	if p.stats.Atk != base.Atk || p.stats.MaxHP != base.MaxHP {
		t.Fatal("different symbols do not combine")
	}
	// a higher sigil tier raises the set's numbers by one point per tier above the first
	p.sig = [6]*item.Item{}
	p.sig[0], p.sig[1] = wear(sigilItem("a", 2, 0, 3)), wear(sigilItem("b", 2, 1, 4))
	p.recalcStats(w.deps.Data)
	if want := float64(int(base.MaxHP*1.12 + 0.5)); p.stats.MaxHP != want {
		t.Fatalf("Fallen Angel set at tier 3: +12%% HP: %v want %v", p.stats.MaxHP, want)
	}
	p.char.Level = 40
	p.recalcStats(w.deps.Data)
	if p.stats.MaxHP == float64(int(base.MaxHP*1.12+0.5)) {
		t.Fatal("below level 50 sigils do nothing")
	}
}

func wear(it item.Item) *item.Item { return &it }

func TestSigilRaisesLearnedSkillsOfTheClass(t *testing.T) {
	w, _, p, _ := sigilPlayer(t, 60)
	var evo, other string
	for _, e := range w.deps.Data.Skills.Evolutions {
		if e.Job == p.char.Job && evo == "" {
			evo = e.ID
		}
		if e.Job != p.char.Job && other == "" {
			other = e.ID
		}
	}
	p.sig[0] = wear(sigilItem("a", 0, 0, 3, item.SigilSkill{ID: evo, N: 2}, item.SigilSkill{ID: other, N: 1}))
	if len(w.sigilExtra(p)) != 0 {
		t.Fatal("a skill that is not learned gets nothing")
	}
	p.build.Skills[evo], p.build.Skills[other] = 1, 1
	if got := w.sigilExtra(p); len(got) != 1 || got[evo] != 2 {
		t.Fatalf("a learned skill of the class: %v", got)
	}
	ev := w.deps.Data.Skills
	parent := ev.Evolutions[0].Parent
	for _, e := range ev.Evolutions {
		if e.ID == evo {
			parent = e.Parent
		}
	}
	base := w.deps.Data.Abilities.Get(parent)
	plus := ev.EffectiveWith(base, p.build, w.sigilExtra(p))
	p.build.Skills[evo] = 3
	if want := ev.Effective(base, p.build); plus.CdMs != want.CdMs || plus.Cost != want.Cost || (plus.Hit == nil) != (want.Hit == nil) ||
		plus.Hit != nil && plus.Hit.Mul != want.Hit.Mul {
		t.Fatalf("learned 1 + sigil 2 casts like rank 3: %+v vs %+v", plus, want)
	}
	p.char.Level = 49
	if len(w.sigilExtra(p)) != 0 {
		t.Fatal("below level 50 sigils do nothing")
	}
}

func TestCraftSigil(t *testing.T) {
	w, _, p, conn := sigilPlayer(t, 60)
	proofs := func(n int) {
		p.bag.Inv = []item.Item{{UID: "p", Base: proofMightiest, Ilvl: 1, Aff: []item.Affix{}, Qty: n}}
	}
	craft := func(sym, shape, tier int) string {
		w.Handle(p, Input{T: "inv", Op: "craftsigil", Sym: sym, Shape: shape, Tier: tier})
		return refusal(conn)
	}
	proofs(500)
	for _, c := range []struct {
		sym, shape, tier int
		want             string
	}{
		{3, 0, 1, errSigilPick.Error()}, {0, 6, 1, errSigilPick.Error()}, {0, 0, 0, errSigilTier.Error()},
		{0, 0, 7, errSigilTier.Error()}, {0, 0, 3, "Requires level 110"},
	} {
		if got := craft(c.sym, c.shape, c.tier); got != c.want {
			t.Fatalf("%+v: %q", c, got)
		}
	}
	proofs(49)
	if got := craft(1, 4, 1); got != "Requires 50 Proof of Mightiest" {
		t.Fatalf("not enough proofs: %q", got)
	}
	proofs(60)
	conn.msgs = nil
	if got := craft(1, 4, 1); got != "" {
		t.Fatalf("craft: %q", got)
	}
	if p.bag.CountBase(proofMightiest) != 10 || p.bag.CountBase(item.SigilBase(1, 4)) != 1 || conn.last("loot") == nil {
		t.Fatalf("50 proofs buy one sigil: %+v", p.bag.Inv)
	}
	made := p.bag.Inv[len(p.bag.Inv)-1]
	if made.St != 1 || len(made.Sks) != 1 || made.Sks[0].N != 1 || made.UID == "" || w.deps.Data.Skills.JobOf(made.Sks[0].ID) == "" {
		t.Fatalf("a tier 1 sigil raises one real skill by 1: %+v", made)
	}
	if b, _ := json.Marshal(made); !strings.Contains(string(b), `"sks":[["`) || !strings.Contains(string(b), `"st":1`) {
		t.Fatalf("the client reads sks as [id, n] pairs: %s", b)
	}
	p.char.Level = 200
	proofs(2000)
	if got := craft(0, 5, 6); got != "" {
		t.Fatal(got)
	}
	if s := p.bag.Inv[len(p.bag.Inv)-1]; len(s.Sks) != 3 || s.St != 6 {
		t.Fatalf("tier 6: three skills: %+v", s)
	}
	// no room: nothing is taken
	p.bag.Inv = []item.Item{{UID: "p", Base: proofMightiest, Ilvl: 1, Aff: []item.Affix{}, Qty: 50}}
	for i := 0; i < w.deps.Data.Items.BagSize-1; i++ {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: "f", Base: "hp_potion", Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	}
	if got := craft(0, 0, 1); got != "" || p.bag.CountBase(proofMightiest) != 0 {
		t.Fatalf("the proofs' slot frees up for the sigil: %q", got)
	}
	p.bag.Inv = append(p.bag.Inv, item.Item{UID: "g", Base: "hp_potion", Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	p.bag.Inv = append([]item.Item{{UID: "p", Base: proofMightiest, Ilvl: 1, Aff: []item.Affix{}, Qty: 51}}, p.bag.Inv[1:]...)
	w.Handle(p, Input{T: "inv", Op: "craftsigil", Sym: 0, Shape: 0, Tier: 1})
	if refusal(conn) != item.ErrBagFull.Error() || p.bag.CountBase(proofMightiest) != 51 {
		t.Fatalf("a full bag keeps the proofs: %q", refusal(conn))
	}
}

type highRand struct{ lowRand }

func (highRand) Float64() float64 { return 0.99 }

func TestArmageddonBossDropsSigil(t *testing.T) {
	w, _, p, conn := sigilPlayer(t, 60)
	w.deps.Rand = highRand{}
	w.sigilDrop(p, 60)
	if len(p.bag.Inv) != 0 {
		t.Fatal("0.99 misses the 35% drop")
	}
	w.deps.Rand = lowRand{} // every roll 0: Circle of the first symbol, tier 1 has one skill slot
	w.sigilDrop(p, 49)
	if len(p.bag.Inv) != 0 {
		t.Fatal("a boss below level 50 drops no sigil")
	}
	w.sigilDrop(p, 60)
	if len(p.bag.Inv) != 1 || p.bag.Inv[0].Base != item.SigilBase(0, 0) || p.bag.Inv[0].St != 1 || conn.last("loot") == nil {
		t.Fatalf("a sigil of the boss's tier: %+v", p.bag.Inv)
	}
	if item.SigilTierFor(140) != 4 || item.SigilTierFor(200) != 6 {
		t.Fatal("tier by boss level")
	}
}
