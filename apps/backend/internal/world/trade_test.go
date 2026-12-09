package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

func TestTradeSwapsOffersWhenBothConfirm(t *testing.T) {
	w, _, c := setup(t)
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	b := w.Join(cb, c2)
	w.mu.Lock()
	a.bag, b.bag = item.Bag{Eq: map[string]item.Item{}}, item.Bag{Eq: map[string]item.Item{}}
	w.deps.Data.Items.Add(&a.bag, []item.Item{{Base: "hp_potion", Qty: 5}}, newUID)
	w.deps.Data.Items.Add(&b.bag, []item.Item{{Base: "greatsword", Ilvl: 1, Aff: []item.Affix{}, Qty: 1, Bd: 1}}, newUID)
	a.char.Gold, b.char.Gold = 1000, 0
	b.x, b.y = a.x+40, a.y
	potion, sword := a.bag.Inv[0].UID, b.bag.Inv[0].UID
	w.mu.Unlock()

	w.Handle(a, Input{T: "trade", Op: "invite", ID: b.char.ID})
	if cb.last("tinv")["from"] != "Tess" {
		t.Fatal("the invite reaches Bran")
	}
	w.Handle(b, Input{T: "trade", Op: "accept"})
	w.Handle(b, Input{T: "trade", Op: "offer", UID: sword})
	if cb.last("no")["why"] != errBoundItem.Error() {
		t.Fatal("bound items stay")
	}
	w.Handle(a, Input{T: "trade", Op: "offer", UID: potion, Qty: 3})
	w.Handle(a, Input{T: "trade", Op: "gold", Gold: 200})
	w.Handle(a, Input{T: "trade", Op: "confirm"})
	w.Handle(a, Input{T: "trade", Op: "gold", Gold: 100}) // a change clears both confirmations
	w.Handle(b, Input{T: "trade", Op: "confirm"})
	if a.trade == nil {
		t.Fatal("one confirmation is not enough")
	}
	w.Handle(a, Input{T: "trade", Op: "confirm"})
	if a.trade != nil || b.trade != nil {
		t.Fatalf("the trade settles: %v %v", ca.last("no"), cb.last("no"))
	}
	if a.char.Gold != 900 || b.char.Gold != 95 {
		t.Fatalf("gold moves with the 5%% fee: %d %d", a.char.Gold, b.char.Gold)
	}
	if a.bag.CountBase("hp_potion") != 2 || b.bag.CountBase("hp_potion") != 3 {
		t.Fatal("3 potions move")
	}
}
