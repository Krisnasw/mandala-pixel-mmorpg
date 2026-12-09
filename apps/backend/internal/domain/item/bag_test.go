package item_test

import (
	"errors"
	"strconv"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

func uids() func() string {
	n := 0
	return func() string { n++; return "u" + strconv.Itoa(n) }
}

func pot(qty int) item.Item {
	return item.Item{Base: "hp_potion", Ilvl: 1, Aff: []item.Affix{}, Qty: qty}
}

func TestAddStacksAndOverflows(t *testing.T) {
	r := rules(t)
	b, next := item.NewBag(), uids()
	stack := r.Def("hp_potion").StackSize()

	r.Add(&b, []item.Item{pot(3)}, next)
	r.Add(&b, []item.Item{pot(stack)}, next)
	if len(b.Inv) != 2 || b.Inv[0].Qty != stack || b.Inv[1].Qty != 3 {
		t.Fatalf("must top up the first stack, then open a new one: %+v", b.Inv)
	}
	bound := pot(1)
	bound.Bd = 1
	r.Add(&b, []item.Item{bound}, next)
	if len(b.Inv) != 3 {
		t.Fatal("bound and unbound items never share a stack")
	}

	full := item.NewBag()
	for range r.BagSize {
		full.Inv = append(full.Inv, item.Item{UID: next(), Base: "longsword", Qty: 1})
	}
	added, lost := r.Add(&full, []item.Item{pot(2)}, next)
	if len(added) != 0 || lost != 2 || len(full.Inv) != r.BagSize {
		t.Fatalf("a full bag takes nothing: added=%v lost=%d", added, lost)
	}
}

func TestTake(t *testing.T) {
	r := rules(t)
	b := item.NewBag()
	r.Add(&b, []item.Item{pot(5)}, uids())
	uid := b.Inv[0].UID
	if _, err := b.Take(uid, 6); !errors.Is(err, item.ErrBadAmount) {
		t.Fatal("cannot take more than the stack")
	}
	if got, err := b.Take(uid, 2); err != nil || got.Qty != 2 || b.Inv[0].Qty != 3 {
		t.Fatalf("partial take: %+v %v", got, err)
	}
	if _, err := b.Take(uid, 3); err != nil || len(b.Inv) != 0 {
		t.Fatal("taking the rest removes the slot")
	}
	if _, err := b.Take("nope", 1); !errors.Is(err, item.ErrNoItem) {
		t.Fatal("unknown uid")
	}
}

func TestEquipSwapAndUnequip(t *testing.T) {
	r := rules(t)
	name := func(id string) string { return jobs[id] }
	b, next := item.NewBag(), uids()
	r.Add(&b, []item.Item{
		{Base: "longsword", Ilvl: 1, Aff: []item.Affix{}, Qty: 1},
		{Base: "greatsword", Ilvl: 1, Aff: []item.Affix{}, Qty: 1},
		{Base: "oak_staff", Ilvl: 1, Aff: []item.Affix{}, Qty: 1},
		{Base: "greatsword", Ilvl: 40, Aff: []item.Affix{}, Qty: 1},
	}, next)
	if err := r.Equip(&b, b.Inv[2].UID, "knight", 1, name); err == nil || err.Error() != "Only for Mages" {
		t.Fatalf("class check: %v", err)
	}
	if err := r.Equip(&b, b.Inv[3].UID, "knight", 1, name); err == nil || err.Error() != "Requires level 38" {
		t.Fatalf("level check: %v", err)
	}
	if err := r.Equip(&b, b.Inv[0].UID, "knight", 1, name); err != nil {
		t.Fatal(err)
	}
	if b.Eq["weapon"].Base != "longsword" || b.Eq["weapon"].Bd != 1 || len(b.Inv) != 3 {
		t.Fatalf("equip: %+v / %d in bag", b.Eq, len(b.Inv))
	}
	if err := r.Equip(&b, b.Inv[0].UID, "knight", 1, name); err != nil {
		t.Fatal(err)
	}
	if b.Eq["weapon"].Base != "greatsword" || b.Inv[0].Base != "longsword" || len(b.Inv) != 3 {
		t.Fatalf("swap must put the old weapon where the new one was: %+v", b.Inv)
	}
	if err := r.Unequip(&b, "weapon"); err != nil || len(b.Eq) != 0 || len(b.Inv) != 4 {
		t.Fatalf("unequip: %v", err)
	}
	if err := r.Unequip(&b, "weapon"); !errors.Is(err, item.ErrNotWorn) {
		t.Fatal("empty slot")
	}
}

func TestSort(t *testing.T) {
	r := rules(t)
	b, next := item.NewBag(), uids()
	r.Add(&b, []item.Item{pot(1),
		{Base: "longsword", Ilvl: 5, Rar: 0, Aff: []item.Affix{}, Qty: 1},
		{Base: "greatsword", Ilvl: 2, Rar: 3, Aff: []item.Affix{}, Qty: 1}}, next)
	r.Sort(&b, "kind")
	if b.Inv[0].Base != "greatsword" || b.Inv[2].Base != "hp_potion" {
		t.Fatalf("kind: equipment first, higher rarity first: %v", bases(b))
	}
	r.Sort(&b, "level")
	if b.Inv[0].Base != "longsword" {
		t.Fatalf("level: %v", bases(b))
	}
	r.Sort(&b, "name")
	if b.Inv[0].Base != "greatsword" || b.Inv[1].Base != "hp_potion" {
		t.Fatalf("name: %v", bases(b))
	}
}

func bases(b item.Bag) []string {
	out := make([]string, len(b.Inv))
	for i, it := range b.Inv {
		out[i] = it.Base
	}
	return out
}

func TestTakeBaseAcrossStacks(t *testing.T) {
	b := item.Bag{Inv: []item.Item{{UID: "a", Base: "ess", Qty: 3}, {UID: "x", Base: "hp", Qty: 1}, {UID: "b", Base: "ess", Qty: 4}}}
	if err := b.TakeBase("ess", 8); err == nil || b.CountBase("ess") != 7 {
		t.Fatal("too few: nothing is taken")
	}
	if err := b.TakeBase("ess", 5); err != nil || b.CountBase("ess") != 2 || len(b.Inv) != 2 {
		t.Fatalf("takes across stacks and drops the empty one: %+v %v", b.Inv, err)
	}
}
