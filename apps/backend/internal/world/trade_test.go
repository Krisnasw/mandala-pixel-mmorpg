package world

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	tradeuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/trade"
)

// fakeTrader records settled trades and saves both sides to fakeProgress.
type fakeTrader struct {
	mu       sync.Mutex
	settled  [][2]tradeuc.Side
	progress *fakeProgress
}

func (f *fakeTrader) Settle(ctx context.Context, a, b tradeuc.Side) error {
	f.mu.Lock()
	f.settled = append(f.settled, [2]tradeuc.Side{a, b})
	f.mu.Unlock()
	_ = f.progress.SaveProgress(ctx, a.ID, a.Progress, time.Time{})
	return f.progress.SaveProgress(ctx, b.ID, b.Progress, time.Time{})
}

func TestTradeSwapsOffersWhenBothConfirm(t *testing.T) {
	w, fp, c := setup(t)
	ft := &fakeTrader{progress: fp}
	w.deps.Trades = ft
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
	w.saves.Wait()
	if len(ft.settled) != 1 {
		t.Fatalf("one transaction for both sides, got %d", len(ft.settled))
	}
	if s := fp.saves[a.char.ID]; s.Gold != 900 || !strings.Contains(string(s.Inventory), "hp_potion") {
		t.Fatalf("Tess is saved after the swap: %d %s", s.Gold, s.Inventory)
	}
	if s := fp.saves[b.char.ID]; s.Gold != 95 || !strings.Contains(string(s.Inventory), "hp_potion") {
		t.Fatalf("Bran is saved after the swap: %d %s", s.Gold, s.Inventory)
	}
}

func TestPersistPairWaitsForBothQueues(t *testing.T) {
	w, _, _ := setup(t)
	gate := make(chan struct{})
	var mu sync.Mutex
	var order []string
	note := func(s string) {
		mu.Lock()
		order = append(order, s)
		mu.Unlock()
	}
	w.mu.Lock()
	w.persistChar(1, func(context.Context) func() { <-gate; note("a1"); return nil }) // a slow earlier write
	w.persistPair(1, 2, func(context.Context) func() { note("pair"); return nil })
	w.persistChar(2, func(context.Context) func() { note("b2"); return nil })
	w.persistPair(2, 1, func(context.Context) func() { note("pair2"); return nil }) // the other way round
	w.mu.Unlock()
	close(gate)
	w.saves.Wait()
	if !slices.Equal(order, []string{"a1", "pair", "b2", "pair2"}) {
		t.Fatalf("order %v", order)
	}
}
