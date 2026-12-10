package world

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
)

// fakeMarket is the market usecase in memory: a change applies whole, like a transaction.
type fakeMarket struct {
	mu       sync.Mutex
	auctions map[int64]entities.Auction
	claims   map[int64]entities.AuctionClaim
	sales    []entities.AuctionSale
	progress map[int64]entities.CharacterProgress
}

func newFakeMarket() *fakeMarket {
	return &fakeMarket{auctions: map[int64]entities.Auction{}, claims: map[int64]entities.AuctionClaim{},
		progress: map[int64]entities.CharacterProgress{}}
}

func (f *fakeMarket) Load(context.Context, int) (marketuc.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var s marketuc.Snapshot
	for _, a := range f.auctions {
		s.Auctions = append(s.Auctions, a)
	}
	for _, c := range f.claims {
		s.Claims = append(s.Claims, c)
	}
	s.Sales = f.sales
	return s, nil
}

func (f *fakeMarket) Commit(_ context.Context, c marketuc.Change) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range c.Progress {
		f.progress[s.ID] = s.Progress
	}
	if c.Save != nil {
		f.auctions[c.Save.ID] = *c.Save
	}
	delete(f.auctions, c.Delete)
	for _, cl := range c.Claims {
		if cl.Gold == 0 && string(cl.Items) == "[]" {
			delete(f.claims, cl.CharacterID)
		} else {
			f.claims[cl.CharacterID] = cl
		}
	}
	if c.Sale != nil {
		f.sales = append(f.sales, *c.Sale)
	}
	return nil
}

// testClock is a settable clock that background saves can read safely.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Set moves the clock under its lock: the world's tickers read it from their own goroutine.
func (c *testClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

func marketOfTwo(t *testing.T) (*World, *fakeMarket, *Player, *Player, *fakeConn, *fakeConn, *testClock) {
	t.Helper()
	w, _, c := setup(t)
	store := newFakeMarket()
	w.deps.Market = store
	clock := &testClock{now: time.UnixMilli(1_000_000)}
	w.deps.Now = clock.Now
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	b := w.Join(cb, c2)
	w.mu.Lock()
	a.bag, b.bag = item.Bag{Eq: map[string]item.Item{}}, item.Bag{Eq: map[string]item.Item{}}
	w.deps.Data.Items.Add(&a.bag, []item.Item{{Base: "hp_potion", Qty: 5}}, newUID)
	a.char.Gold, b.char.Gold = 0, 1000
	w.mu.Unlock()
	return w, store, a, b, ca, cb, clock
}

func TestMarketListBuyAndCollect(t *testing.T) {
	w, store, a, b, ca, cb, _ := marketOfTwo(t)
	uid := a.bag.Inv[0].UID
	w.Handle(a, Input{T: "eco", Op: "list", UID: uid, Qty: 3, Price: 300, Hours: 7})
	if ca.last("no")["why"] != errMarketHours.Error() {
		t.Fatal("12, 24 or 48 hours")
	}
	w.Handle(a, Input{T: "eco", Op: "list", UID: uid, Qty: 3, Price: 300, Hours: 24})
	if a.bag.CountBase("hp_potion") != 2 || len(w.auctions) != 1 {
		t.Fatalf("3 potions listed: %v", ca.last("no"))
	}
	raw, _ := json.Marshal(map[string]any{"t": "eco", "op": "search", "text": "potion", "sort": "price_asc"})
	var in Input
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	w.Handle(b, in)
	ah := cb.last("ah")
	if ah["total"] != 1.0 {
		t.Fatalf("Bran finds it by name: %v", ah)
	}
	row := ah["list"].([]any)[0].(map[string]any)
	id := int64(row["id"].(float64))
	if row["mine"] != false || row["seller"] != "Tess" {
		t.Fatalf("a row: %v", row)
	}
	w.Handle(b, Input{T: "eco", Op: "buy", ID: id, Price: 250})
	if cb.last("no")["why"] != errMarketChanged.Error() {
		t.Fatal("the price must match")
	}
	w.Handle(a, Input{T: "eco", Op: "buy", ID: id, Price: 300})
	if ca.last("no")["why"] != errMarketOwn.Error() {
		t.Fatal("not your own")
	}
	w.Handle(b, Input{T: "eco", Op: "buy", ID: id, Price: 300})
	if b.char.Gold != 700 || b.bag.CountBase("hp_potion") != 3 || len(w.auctions) != 0 {
		t.Fatalf("bought: %d %v", b.char.Gold, cb.last("no"))
	}
	if c := ca.last("ah")["claims"].(map[string]any); c["gold"] != 240.0 {
		t.Fatalf("Tess has 240 waiting after the 20%% tax: %v", c)
	}
	w.Handle(a, Input{T: "eco", Op: "collect"})
	if a.char.Gold != 240 || w.claims[a.char.ID] != nil {
		t.Fatal("collected")
	}
	w.Handle(a, Input{T: "eco", Op: "history"})
	if h := ca.last("ahhist")["rows"].([]any); len(h) != 1 || h[0].(map[string]any)["sold"] != true {
		t.Fatal("history shows the sale")
	}
	w.Handle(a, Input{T: "eco", Op: "fair", UID: a.bag.Inv[0].UID})
	if f := ca.last("ahfair"); f["avg"] != 100.0 || f["n"] != 1.0 {
		t.Fatalf("fair price: 100 each from one sale: %v", f)
	}
	w.saves.Wait()
	if len(store.sales) != 1 || len(store.auctions) != 0 || len(store.claims) != 0 {
		t.Fatalf("the store agrees: %+v", store)
	}
	if store.progress[b.char.ID].Gold != 700 || store.progress[a.char.ID].Gold != 240 {
		t.Fatal("the bags and gold were saved with the market rows")
	}
}

func TestMarketCancelExpireAndReload(t *testing.T) {
	w, store, a, b, ca, _, now := marketOfTwo(t)
	uid := a.bag.Inv[0].UID
	w.Handle(a, Input{T: "eco", Op: "list", UID: uid, Qty: 1, Price: 50, Hours: 12})
	w.Handle(a, Input{T: "eco", Op: "list", UID: uid, Qty: 1, Price: 60, Hours: 48})
	var cheap int64
	for id, x := range w.auctions {
		if x.price == 50 {
			cheap = id
		}
	}
	w.Handle(b, Input{T: "eco", Op: "cancel", ID: cheap})
	if len(w.auctions) != 2 {
		t.Fatal("only the seller cancels")
	}
	w.Handle(a, Input{T: "eco", Op: "cancel", ID: cheap})
	if a.bag.CountBase("hp_potion") != 4 {
		t.Fatal("cancelled back to the bag")
	}
	now.Add(49 * time.Hour)
	w.Handle(a, Input{T: "eco", Op: "search", Raw: json.RawMessage(`{"mine":true}`)})
	if ca.last("ah")["total"] != 0.0 || len(w.claims[a.char.ID].items) != 1 {
		t.Fatal("an expired listing waits to be collected")
	}
	w.saves.Wait()

	w2, _, _ := setup(t)
	w2.deps.Market = store
	if err := w2.LoadMarket(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := w2.claims[a.char.ID]; c == nil || len(c.items) != 1 || c.items[0].Qty != 1 {
		t.Fatal("claims come back after a restart")
	}
}
