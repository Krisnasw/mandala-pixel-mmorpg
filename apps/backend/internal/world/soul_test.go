package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

func soulPlayer(t *testing.T) (*World, *Player, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.mu.Lock()
	p.bag = item.NewBag()
	w.mu.Unlock()
	return w, p, conn
}

func giveSouls(w *World, p *Player, its ...item.Item) {
	w.mu.Lock()
	w.deps.Data.Items.Add(&p.bag, its, newUID)
	w.mu.Unlock()
}

func soul(base string, tier int, ss ...item.Affix) item.Item {
	return item.Item{Base: base, Rar: tier + 1, Ilvl: 1, Aff: []item.Affix{}, Qty: 1, St: tier, Ss: ss, Bd: 1}
}

func soulRefusal(c *fakeConn) any {
	if m := c.last("no"); m != nil {
		return m["why"]
	}
	return nil
}

func TestSoulEquipSwapAndUnequip(t *testing.T) {
	w, p, conn := soulPlayer(t)
	base := p.stats
	a, b := soul("soul_might", 1), soul("soul_might", 2)
	giveSouls(w, p, a, b, item.Item{Base: "hp_potion", Qty: 1})
	w.Handle(p, Input{T: "inv", Op: "soul", UID: "nope"})
	if soulRefusal(conn) != item.ErrNoItem.Error() {
		t.Fatalf("unknown soul: %v", soulRefusal(conn))
	}
	w.Handle(p, Input{T: "inv", Op: "soul", UID: p.bag.Inv[2].UID})
	if soulRefusal(conn) != errNotSoul.Error() {
		t.Fatalf("a potion is not a soul: %v", soulRefusal(conn))
	}
	uidA, uidB := p.bag.Inv[0].UID, p.bag.Inv[1].UID
	w.Handle(p, Input{T: "inv", Op: "soul", UID: uidA})
	if p.souls.Soul[0] == nil || p.souls.Soul[0].UID != uidA || len(p.bag.Inv) != 2 {
		t.Fatalf("worn: %+v bag %d", p.souls.Soul[0], len(p.bag.Inv))
	}
	if p.stats.Atk != base.Atk+2 || p.stats.Matk != base.Matk+2 { // level 1: 2 attack and 2 magic attack
		t.Fatalf("might adds attack: %v vs %v", p.stats.Atk, base.Atk)
	}
	gear := conn.last("inv")["gear"].(map[string]any)
	if worn := gear["soul"].([]any)[0].(map[string]any); worn["sl"] != 1.0 || worn["uid"] != uidA {
		t.Fatalf("the client reads the worn soul and its level: %v", worn)
	}
	w.Handle(p, Input{T: "inv", Op: "soul", UID: uidB}) // replaces: the old one returns to the bag
	if p.souls.Soul[0].UID != uidB || p.bag.Inv[0].UID != uidA || len(p.bag.Inv) != 2 {
		t.Fatalf("swap: %+v", p.bag.Inv)
	}
	w.Handle(p, Input{T: "inv", Op: "unsoul", Slot2: 1})
	if soulRefusal(conn) != errSlotEmpty.Error() {
		t.Fatalf("empty slot: %v", soulRefusal(conn))
	}
	w.Handle(p, Input{T: "inv", Op: "unsoul", Slot2: 9})
	if soulRefusal(conn) != errBadSlot.Error() {
		t.Fatalf("bad slot: %v", soulRefusal(conn))
	}
	w.Handle(p, Input{T: "inv", Op: "unsoul", Slot2: 0})
	if p.souls.Soul[0] != nil || len(p.bag.Inv) != 3 || p.stats.Atk != base.Atk {
		t.Fatalf("unworn: stats %v", p.stats.Atk)
	}
	w.mu.Lock()
	for len(p.bag.Inv) < w.deps.Data.Items.BagSize {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "longsword", Qty: 1})
	}
	p.souls.Soul[2] = &item.Item{UID: "x", Base: "soul_vitality", St: 1, Qty: 1}
	w.mu.Unlock()
	w.Handle(p, Input{T: "inv", Op: "unsoul", Slot2: 2})
	if soulRefusal(conn) != item.ErrBagFull.Error() || p.souls.Soul[2] == nil {
		t.Fatalf("a full bag keeps the soul worn: %v", soulRefusal(conn))
	}
}

func TestSoulLevelUp(t *testing.T) {
	w, p, conn := soulPlayer(t)
	essence := w.deps.Data.Souls.Essence
	w.Handle(p, Input{T: "inv", Op: "soulup", Slot2: 3, N: 1})
	if soulRefusal(conn) != errNoEssence.Error() {
		t.Fatalf("no essence: %v", soulRefusal(conn))
	}
	giveSouls(w, p, item.Item{Base: essence, Qty: 100, Bd: 1})
	w.Handle(p, Input{T: "inv", Op: "soulup", Slot2: 3, N: 1})
	if p.souls.Lv[3] != 2 || p.bag.CountBase(essence) != 98 {
		t.Fatalf("one level costs 2: lv %d, left %d", p.souls.Lv[3], p.bag.CountBase(essence))
	}
	w.Handle(p, Input{T: "inv", Op: "soulup", Slot2: 3, N: 10})
	if p.souls.Lv[3] != 12 || p.bag.CountBase(essence) != 98-(9*2+4) {
		t.Fatalf("ten levels: lv %d, left %d", p.souls.Lv[3], p.bag.CountBase(essence))
	}
	w.Handle(p, Input{T: "inv", Op: "soulup", Slot2: 3, N: 7})
	if soulRefusal(conn) != item.ErrBadAmount.Error() {
		t.Fatalf("n is 1, 10 or max: %v", soulRefusal(conn))
	}
	w.Handle(p, Input{T: "inv", Op: "soulup", Slot2: 3, N: nMax})
	if lv := p.souls.Lv[3]; lv <= 12 || p.bag.CountBase(essence) >= w.deps.Data.Souls.LevelCost(lv) {
		t.Fatalf("max spends what it can: lv %d, left %d", lv, p.bag.CountBase(essence))
	}
	w.mu.Lock()
	p.souls.Lv[3] = w.deps.Data.Souls.MaxLevel
	w.mu.Unlock()
	w.Handle(p, Input{T: "inv", Op: "soulup", Slot2: 3, N: 1})
	if soulRefusal(conn) != errSoulMaxed.Error() {
		t.Fatalf("max level: %v", soulRefusal(conn))
	}
}

func TestSoulSlotLevelScalesMainStats(t *testing.T) {
	w, p, _ := soulPlayer(t)
	base := p.stats
	giveSouls(w, p, soul("soul_bulwark", 1), soul("soul_vitality", 1))
	w.Handle(p, Input{T: "inv", Op: "soul", UID: p.bag.Inv[0].UID})
	w.Handle(p, Input{T: "inv", Op: "soul", UID: p.bag.Inv[0].UID})
	w.mu.Lock()
	p.souls.Lv[1], p.souls.Lv[2] = 10, 5
	p.recalcStats(w.deps.Data)
	w.mu.Unlock()
	if p.stats.Def != base.Def+30 || p.stats.Mdef != base.Mdef+20 || p.stats.MaxHP != base.MaxHP+200 || p.stats.MaxRes != base.MaxRes+30 {
		t.Fatalf("bulwark 10 and vitality 5: %+v vs %+v", p.stats, base)
	}
}

func TestSoulCooldownReduction(t *testing.T) {
	w, p, _ := soulPlayer(t)
	if p.cdr() != 0 {
		t.Fatal("no souls, no cut")
	}
	giveSouls(w, p, soul("soul_might", 3, item.Affix{Stat: "cdr", Val: 4}))
	w.Handle(p, Input{T: "inv", Op: "soul", UID: p.bag.Inv[0].UID})
	if got := p.cdr(); got < 0.0199 || got > 0.0201 { // level 1 gives half of the roll
		t.Fatalf("cdr %v", got)
	}
}

func TestSoulMerge(t *testing.T) {
	w, p, conn := soulPlayer(t)
	var uids []string
	for i := 0; i < 5; i++ {
		giveSouls(w, p, soul("soul_might", 1))
	}
	for _, it := range p.bag.Inv {
		uids = append(uids, it.UID)
	}
	w.Handle(p, Input{T: "inv", Op: "soulmerge", UIDs: uids[:4]})
	if soulRefusal(conn) != errSoulMerge["count"].Error() || len(p.bag.Inv) != 5 {
		t.Fatalf("count: %v", soulRefusal(conn))
	}
	w.Handle(p, Input{T: "inv", Op: "soulmerge", UIDs: []string{uids[0], uids[0], uids[1], uids[2], uids[3]}})
	if soulRefusal(conn) != errSoulMerge0.Error() {
		t.Fatalf("duplicates: %v", soulRefusal(conn))
	}
	w.mu.Lock()
	p.bag.Inv[4].St = 2
	w.mu.Unlock()
	w.Handle(p, Input{T: "inv", Op: "soulmerge", UIDs: uids})
	if soulRefusal(conn) != errSoulMerge["tier"].Error() {
		t.Fatalf("tier: %v", soulRefusal(conn))
	}
	w.mu.Lock()
	p.bag.Inv[4].St = 1
	w.mu.Unlock()
	w.Handle(p, Input{T: "inv", Op: "soulmerge", UIDs: uids})
	if len(p.bag.Inv) != 1 || p.bag.Inv[0].St < 1 || p.bag.Inv[0].St > 2 || len(p.bag.Inv[0].Ss) != p.bag.Inv[0].St {
		t.Fatalf("five become one: %+v", p.bag.Inv)
	}
	if got := conn.last("loot")["items"].([]any); len(got) != 1 {
		t.Fatalf("the new soul is announced: %v", got)
	}
}

func TestSoulsAreSavedAndLoaded(t *testing.T) {
	w, p, _ := soulPlayer(t)
	giveSouls(w, p, soul("soul_precision", 1, item.Affix{Stat: "pen", Val: 1}))
	w.Handle(p, Input{T: "inv", Op: "soul", UID: p.bag.Inv[0].UID})
	w.mu.Lock()
	p.souls.Lv[4] = 7
	pr := p.progress()
	w.mu.Unlock()
	_, _, c := setup(t)
	c.ID = 2
	c.Souls = pr.Souls
	q := w.Join(&fakeConn{}, c)
	if q.souls.Soul[3] == nil || q.souls.Soul[3].Base != "soul_precision" || q.souls.Lv[4] != 7 {
		t.Fatalf("loaded: %+v", q.souls)
	}
}
