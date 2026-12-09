package world

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market/marketfake"
)

type marketRig struct {
	w      *World
	store  *marketfake.Store
	clock  *testClock
	tess   *Player // id 1
	bran   *Player // id 2
	ct, cb *fakeConn
}

// newMarketRig joins Tess and Bran by Eldoria's banker, with the market usecase over the in-memory store.
func newMarketRig(t *testing.T) *marketRig {
	t.Helper()
	w, fp, c := setup(t)
	clock := &testClock{t: time.UnixMilli(1_000_000)}
	w.deps.Now = clock.Now
	st := marketfake.New()
	w.deps.Market = marketuc.New(st, w.deps.Data.Market, clock.Now)
	_ = fp
	r := &marketRig{w: w, store: st, clock: clock, ct: &fakeConn{}, cb: &fakeConn{}}
	r.tess = w.Join(r.ct, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	r.bran = w.Join(r.cb, c2)
	b := w.deps.Data.ObjectByID("eldoria", "banker:eldoria")
	if b == nil {
		t.Fatal("eldoria has a banker")
	}
	w.mu.Lock()
	for _, p := range []*Player{r.tess, r.bran} {
		p.x, p.y = b.X, b.Y
		p.bag = item.NewBag()
	}
	w.mu.Unlock()
	w.saves.Wait()
	return r
}

func (r *marketRig) give(t *testing.T, p *Player, base string, qty int) string {
	t.Helper()
	r.w.mu.Lock()
	defer r.w.mu.Unlock()
	if _, lost := r.w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}}, newUID); lost > 0 {
		t.Fatal("bag full")
	}
	for i := len(p.bag.Inv) - 1; i >= 0; i-- { // the stack it joined, or the one it made
		if p.bag.Inv[i].Base == base {
			return p.bag.Inv[i].UID
		}
	}
	return ""
}

func (r *marketRig) setGold(p *Player, g int64) {
	r.w.mu.Lock()
	p.char.Gold = g
	r.w.mu.Unlock()
}

// fill makes the bag full of unstackable gear.
func (r *marketRig) fill(t *testing.T, p *Player) {
	t.Helper()
	for len(p.bag.Inv) < r.w.deps.Data.Items.BagSize {
		r.give(t, p, "longsword", 1)
	}
}

func (r *marketRig) eco(p *Player, op string, mod func(*Input)) {
	in := Input{T: "eco", Op: op}
	if mod != nil {
		mod(&in)
	}
	r.w.Handle(p, in)
	r.w.saves.Wait()
}

// texts are all the messages of type typ ("sys": text, "no": why) a connection got, oldest first.
func texts(c *fakeConn, typ, key string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, m := range c.msgs {
		if m["t"] == typ {
			out = append(out, m[key].(string))
		}
	}
	return out
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func lastNo(c *fakeConn) string {
	n := texts(c, "no", "why")
	if len(n) == 0 {
		return ""
	}
	return n[len(n)-1]
}

func (r *marketRig) floor(base string, qty int) int64 {
	return r.w.deps.Data.Market.MinPrice(item.Item{Base: base, Ilvl: 1, Qty: qty})
}

// list lists qty of base from Tess's bag at price and returns the listing id.
func (r *marketRig) list(t *testing.T, base string, qty int, price int64) int64 {
	t.Helper()
	uid := r.give(t, r.tess, base, qty)
	before := len(r.store.View().Listings)
	r.eco(r.tess, "list", func(in *Input) { in.UID, in.Price, in.Hours, in.Qty = uid, price, 24, qty })
	v := r.store.View()
	if len(v.Listings) != before+1 {
		t.Fatalf("not listed: %q", lastNo(r.ct))
	}
	return v.Listings[len(v.Listings)-1].ID
}

func TestMarketNeedsABanker(t *testing.T) {
	r := newMarketRig(t)
	r.w.mu.Lock()
	r.tess.x += 2000
	r.w.mu.Unlock()
	for _, op := range []string{"market", "search", "list", "buy", "cancel", "collect", "history", "fair"} {
		r.eco(r.tess, op, nil)
		if got := lastNo(r.ct); got != "You need to be at a banker" {
			t.Fatalf("%s away from the banker: %q", op, got)
		}
	}
	if len(r.store.View().Listings) != 0 {
		t.Fatal("nothing happened")
	}
}

func TestMarketListRefusalsKeepTheBag(t *testing.T) {
	r := newMarketRig(t)
	uid := r.give(t, r.tess, "iron_ore", 5)
	floor := r.floor("iron_ore", 5)
	bound := r.give(t, r.tess, "longsword", 1)
	r.w.mu.Lock()
	for i := range r.tess.bag.Inv {
		if r.tess.bag.Inv[i].UID == bound {
			r.tess.bag.Inv[i].Bd = 1
		}
	}
	r.w.mu.Unlock()
	cases := []struct {
		name string
		mod  func(*Input)
		want string
	}{
		{"not in the bag", func(in *Input) { in.UID, in.Price, in.Hours = "nope", floor, 24 }, "Item not found in your bag"},
		{"bound", func(in *Input) { in.UID, in.Price, in.Hours = bound, 100, 24 }, "Bound items cannot be sold"},
		{"hours", func(in *Input) { in.UID, in.Price, in.Hours = uid, floor, 5 }, "Listings last 12, 24 or 48 hours"},
		{"too cheap", func(in *Input) { in.UID, in.Price, in.Hours = uid, floor-1, 24 }, "Minimum price for this item: " + itoa(floor) + " gold"},
		{"free", func(in *Input) { in.UID, in.Price, in.Hours = uid, 0, 24 }, "Price must be between 1 and"},
		{"too dear", func(in *Input) { in.UID, in.Price, in.Hours = uid, 1_000_000_000, 24 }, "Highest price for this item: "},
	}
	for _, c := range cases {
		r.eco(r.tess, "list", c.mod)
		if got := lastNo(r.ct); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if r.tess.bag.CountBase("iron_ore") != 5 || r.tess.marketBusy || len(r.store.View().Listings) != 0 {
		t.Fatal("a refusal takes nothing out of the bag")
	}
	for _, op := range []string{"deposit", "withdraw", "depgold", "wdgold", "banklog", "nope"} {
		r.eco(r.tess, op, nil)
		if lastNo(r.ct) != errNotYet.Error() {
			t.Fatalf("%s is not available", op)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestMarketListBuyCollectEndToEnd(t *testing.T) {
	r := newMarketRig(t)
	price := r.floor("iron_ore", 5) * 3
	id := r.list(t, "iron_ore", 5, price)
	if r.tess.bag.CountBase("iron_ore") != 0 || r.store.View().Saved[1].Inventory == nil {
		t.Fatal("the item left the bag and the seller was saved with the listing")
	}
	if saved := string(r.store.View().Saved[1].Inventory); strings.Contains(saved, "iron_ore") {
		t.Fatalf("the saved bag no longer holds it: %s", saved)
	}
	if got := texts(r.ct, "sys", "text"); len(got) != 1 || got[0] != "Listed Iron Ore ×5 for "+itoa(price)+" gold. You receive "+itoa(price-price/5)+" gold after 20% tax if it sells." {
		t.Fatalf("listed notice: %v", got)
	}
	ah := r.ct.last("ah")
	if ah == nil || ah["total"] != 1.0 {
		t.Fatalf("the list reply shows the echoed query (mine is empty so far): %v", ah)
	}

	// Bran browses.
	r.eco(r.bran, "market", nil)
	m := r.cb.last("market")["s"].(map[string]any)
	if m["festival"] != 0.0 || m["holders"] != false || m["total"] != 0.0 {
		t.Fatalf("tax panel %v", m)
	}
	browse := r.cb.last("ah")
	rows := browse["list"].([]any)
	if len(rows) != 1 || browse["rates"].(map[string]any)["taxPct"] != 20.0 {
		t.Fatalf("browse %v", browse)
	}
	row := rows[0].(map[string]any)
	if int64(row["id"].(float64)) != id || row["price"] != float64(price) || row["seller"] != "Tess" || row["mine"] != false ||
		row["item"].(map[string]any)["qty"] != 5.0 || row["expires"] != float64(1_000_000+24*3600*1000) {
		t.Fatalf("row %v", row)
	}

	// Not enough gold, then a wrong price, then the purchase.
	r.setGold(r.bran, price-1)
	r.eco(r.bran, "buy", func(in *Input) { in.ID, in.Price = id, price })
	if lastNo(r.cb) != "You do not have that much gold" {
		t.Fatalf("poor: %q", lastNo(r.cb))
	}
	r.setGold(r.bran, price+50)
	r.eco(r.bran, "buy", func(in *Input) { in.ID, in.Price = id, price+1 })
	if lastNo(r.cb) != "That listing is no longer available" || r.bran.char.Gold != price+50 {
		t.Fatalf("a changed price is refused and the gold comes back: %q %d", lastNo(r.cb), r.bran.char.Gold)
	}
	r.eco(r.bran, "buy", func(in *Input) { in.ID, in.Price = id, price })
	if r.bran.char.Gold != 50 || r.bran.bag.CountBase("iron_ore") != 5 || r.bran.marketBusy {
		t.Fatalf("Bran paid and got the ore: %d gold, %d ore", r.bran.char.Gold, r.bran.bag.CountBase("iron_ore"))
	}
	if got := texts(r.cb, "sys", "text"); !has(got, "Bought Iron Ore ×5.") {
		t.Fatalf("bought notice: %v", got)
	}
	if s := r.store.View().Saved[2]; s.Gold != 50 || !strings.Contains(string(s.Inventory), "iron_ore") {
		t.Fatalf("Bran's saved progress holds the ore and the lower gold: %+v", s)
	}
	tax := price / 5
	if got := texts(r.ct, "sys", "text"); !has(got, "Sold Iron Ore ×5 for "+itoa(price)+" gold. After 20% tax ("+itoa(tax)+" gold) you receive "+itoa(price-tax)+" gold at any banker.") {
		t.Fatalf("seller notified: %v", got)
	}
	if after := r.cb.last("ah"); after["total"] != 0.0 {
		t.Fatalf("the sold listing is gone from the browse page: %v", after)
	}

	// Tess collects the proceeds, once.
	r.eco(r.tess, "search", func(in *Input) { in.Sort = "newest" })
	if c := r.ct.last("ah")["claims"].(map[string]any); c["gold"] != float64(price-tax) || c["items"] != 0.0 {
		t.Fatalf("claims shown: %v", c)
	}
	r.eco(r.tess, "collect", nil)
	if r.tess.char.Gold != price-tax || !has(texts(r.ct, "sys", "text"), "Collected "+itoa(price-tax)+" gold from the auction house.") {
		t.Fatalf("collected: %d, %v", r.tess.char.Gold, texts(r.ct, "sys", "text"))
	}
	if r.store.View().Saved[1].Gold != price-tax || len(r.store.View().Claims) != 0 {
		t.Fatal("saved with the claims deleted")
	}
	r.eco(r.tess, "collect", nil)
	if lastNo(r.ct) != "Nothing to collect" || r.tess.char.Gold != price-tax {
		t.Fatalf("collect once: %q", lastNo(r.ct))
	}

	// History and fair.
	r.eco(r.tess, "history", nil)
	h := r.ct.last("ahhist")["rows"].([]any)[0].(map[string]any)
	if h["status"] != "sold" || h["sold"] != true || h["other"] != "Bran" || h["price"] != float64(price) || h["qty"] != 5.0 || h["base"] != "iron_ore" {
		t.Fatalf("history %v", h)
	}
	uid := r.give(t, r.tess, "iron_ore", 1)
	r.eco(r.tess, "fair", func(in *Input) { in.UID = uid })
	f := r.ct.last("ahfair")
	if f["uid"] != uid || f["n"] != 1.0 || f["avg"] != float64(price/5) || f["rare"] != false {
		t.Fatalf("fair %v", f)
	}
	r.eco(r.tess, "fair", func(in *Input) { in.UID = "nope" })
	if lastNo(r.ct) != "Item not found in your bag" {
		t.Fatal("fair needs a bag item")
	}
}

func TestMarketCancelBackToTheBagOrTheBanker(t *testing.T) {
	r := newMarketRig(t)
	id := r.list(t, "iron_ore", 2, r.floor("iron_ore", 2))
	r.eco(r.bran, "cancel", func(in *Input) { in.ID = id })
	if lastNo(r.cb) != "Unknown listing" {
		t.Fatalf("someone else's: %q", lastNo(r.cb))
	}
	r.eco(r.tess, "cancel", func(in *Input) { in.ID = id; in.Q = &marketQueryIn{Mine: true, Sort: "newest"} })
	if r.tess.bag.CountBase("iron_ore") != 2 || !has(texts(r.ct, "sys", "text"), "Listing cancelled. The item is back in your bag.") {
		t.Fatalf("back in the bag: %v", texts(r.ct, "sys", "text"))
	}
	if ah := r.ct.last("ah"); ah["total"] != 0.0 || len(r.store.View().Claims) != 0 {
		t.Fatalf("the list is empty: %v", ah)
	}
	r.eco(r.tess, "cancel", func(in *Input) { in.ID = id })
	if lastNo(r.ct) != "That listing is no longer available" {
		t.Fatalf("cancel twice: %q", lastNo(r.ct))
	}

	// With a full bag the item waits at the banker until there is room (gear does not stack).
	id = r.list(t, "longsword", 1, r.floor("longsword", 1))
	r.fill(t, r.tess)
	r.eco(r.tess, "cancel", func(in *Input) { in.ID = id })
	if !has(texts(r.ct, "sys", "text"), "Listing cancelled. Your bag is full: the item waits with the banker (Collect).") ||
		len(r.tess.bag.Inv) != r.w.deps.Data.Items.BagSize || len(r.store.View().Claims) != 1 {
		t.Fatalf("waits with the banker: %v", texts(r.ct, "sys", "text"))
	}
	if c := r.ct.last("ah")["claims"].(map[string]any); c["items"] != 1.0 {
		t.Fatalf("the claim is shown: %v", c)
	}
	r.eco(r.tess, "collect", nil)
	if lastNo(r.ct) != item.ErrBagFull.Error() || len(r.store.View().Claims) != 1 {
		t.Fatalf("still full: %q", lastNo(r.ct))
	}
	r.w.mu.Lock()
	r.tess.bag.Inv = r.tess.bag.Inv[:len(r.tess.bag.Inv)-1]
	r.w.mu.Unlock()
	r.eco(r.tess, "collect", nil)
	if len(r.tess.bag.Inv) != r.w.deps.Data.Items.BagSize || len(r.store.View().Claims) != 0 ||
		!has(texts(r.ct, "sys", "text"), "Collected 0 gold and 1 item from the auction house.") {
		t.Fatalf("collected: %v", texts(r.ct, "sys", "text"))
	}
}

func TestMarketBuyWithAFullBagLeavesTheItemAtTheBanker(t *testing.T) {
	r := newMarketRig(t)
	price := r.floor("iron_ore", 1)
	id := r.list(t, "iron_ore", 1, price)
	r.fill(t, r.bran)
	r.setGold(r.bran, price)
	r.eco(r.bran, "buy", func(in *Input) { in.ID, in.Price = id, price })
	if r.bran.char.Gold != 0 || r.bran.bag.CountBase("iron_ore") != 0 || r.store.View().Listings[0].Status != "sold" {
		t.Fatal("paid, and the item did not fit")
	}
	claims := 0
	for _, c := range r.store.View().Claims {
		if c.CharacterID == 2 && len(c.Item) > 0 {
			claims++
		}
	}
	if claims != 1 || !has(texts(r.cb, "sys", "text"), errAHBagFull.Error()) {
		t.Fatalf("the item waits in Bran's claims: %v", texts(r.cb, "sys", "text"))
	}
}

func TestMarketFailedWritesGiveEverythingBack(t *testing.T) {
	r := newMarketRig(t)
	floor := r.floor("iron_ore", 3)
	uid := r.give(t, r.tess, "iron_ore", 3)
	r.store.FailTransact = true
	r.eco(r.tess, "list", func(in *Input) { in.UID, in.Price, in.Hours = uid, floor, 12 })
	if r.tess.bag.CountBase("iron_ore") != 3 || r.tess.marketBusy || lastNo(r.ct) != errTryLater.Error() {
		t.Fatalf("a failed listing puts the ore back: %d %q", r.tess.bag.CountBase("iron_ore"), lastNo(r.ct))
	}
	r.store.FailTransact = false
	id := r.list(t, "iron_ore", 3, floor)

	r.setGold(r.bran, floor+7)
	r.store.FailSave = true // the purchase's transaction fails at the buyer's save and rolls back whole
	r.eco(r.bran, "buy", func(in *Input) { in.ID, in.Price = id, floor })
	r.store.FailSave = false
	v := r.store.View()
	if r.bran.char.Gold != floor+7 || r.bran.marketBusy || v.Listings[0].Status != "active" || len(v.Claims) != 0 || lastNo(r.cb) != errTryLater.Error() {
		t.Fatalf("a failed purchase gives the gold back and leaves the listing: %d %q", r.bran.char.Gold, lastNo(r.cb))
	}

	// The sale commits but the delivery that follows does not: Bran paid, and the ore waits in his claims.
	r.store.FailNextSave(2)
	r.eco(r.bran, "buy", func(in *Input) { in.ID, in.Price = id, floor })
	v = r.store.View()
	if r.bran.char.Gold != 7 || r.bran.bag.CountBase("iron_ore") != 0 || r.bran.marketBusy || v.Listings[0].Status != "sold" {
		t.Fatalf("paid, nothing delivered: %d gold, %d ore", r.bran.char.Gold, r.bran.bag.CountBase("iron_ore"))
	}
	waiting := 0
	for _, c := range v.Claims {
		if c.CharacterID == 2 && len(c.Item) > 0 {
			waiting++
		}
	}
	if waiting != 1 {
		t.Fatalf("the ore is Bran's claim: %+v", v.Claims)
	}
	r.eco(r.bran, "collect", nil)
	if r.bran.bag.CountBase("iron_ore") != 3 || len(r.store.View().Claims) != 1 {
		t.Fatal("and he collects it later (Tess's proceeds still wait)")
	}
}

func TestMarketCollectFailureTakesTheDeliveryBack(t *testing.T) {
	r := newMarketRig(t)
	price := r.floor("iron_ore", 1) * 2
	id := r.list(t, "iron_ore", 1, price)
	r.setGold(r.bran, price)
	r.eco(r.bran, "buy", func(in *Input) { in.ID, in.Price = id, price })
	r.setGold(r.tess, 100)
	r.store.FailSave = true
	r.eco(r.tess, "collect", nil)
	r.store.FailSave = false
	if r.tess.char.Gold != 100 || r.tess.marketBusy || lastNo(r.ct) != errTryLater.Error() || len(r.store.View().Claims) != 1 {
		t.Fatalf("a collect that did not commit adds nothing: %d %q", r.tess.char.Gold, lastNo(r.ct))
	}
	r.eco(r.tess, "collect", nil)
	if r.tess.char.Gold != 100+price-price/5 || len(r.store.View().Claims) != 0 {
		t.Fatalf("and works the next time: %d", r.tess.char.Gold)
	}
}

func TestMarketBusyBlocksSecondAction(t *testing.T) {
	r := newMarketRig(t)
	floor := r.floor("iron_ore", 1)
	uid := r.give(t, r.tess, "iron_ore", 2)
	gate := make(chan struct{})
	r.store.Gate = gate
	r.w.Handle(r.tess, Input{T: "eco", Op: "list", UID: uid, Price: floor, Hours: 24, Qty: 1})
	r.w.Handle(r.tess, Input{T: "eco", Op: "list", UID: uid, Price: floor, Hours: 24, Qty: 1})
	if lastNo(r.ct) != errAHBusy.Error() {
		t.Fatalf("one market action at a time: %q", lastNo(r.ct))
	}
	r.w.Handle(r.tess, Input{T: "eco", Op: "collect"})
	if lastNo(r.ct) != errAHBusy.Error() {
		t.Fatal("collect is blocked too")
	}
	close(gate)
	r.w.saves.Wait()
	if r.tess.bag.CountBase("iron_ore") != 1 || len(r.store.View().Listings) != 1 || r.store.View().Listings[0].Qty != 1 {
		t.Fatal("a qty split lists part of the stack and keeps the rest in the bag")
	}
	if r.tess.marketBusy {
		t.Fatal("free again")
	}
}

func TestMarketLeavingBetweenReserveAndCommit(t *testing.T) {
	// The commit goes through after the player left: the listing exists, and the logout save (queued after
	// it) holds the bag without the item.
	r := newMarketRig(t)
	floor := r.floor("iron_ore", 1)
	uid := r.give(t, r.tess, "iron_ore", 1)
	gate := make(chan struct{})
	r.store.Gate = gate
	r.w.Handle(r.tess, Input{T: "eco", Op: "list", UID: uid, Price: floor, Hours: 24})
	r.w.Leave(r.tess)
	close(gate)
	r.w.saves.Wait()
	if v := r.store.View(); len(v.Listings) != 1 || len(v.Claims) != 0 {
		t.Fatalf("listed: %+v", v)
	}

	// The commit fails after the player left: the item and gold come back as claims.
	uid2 := r.give(t, r.bran, "iron_ore", 1)
	r.setGold(r.bran, 5)
	r.store.Gate = make(chan struct{})
	gate = r.store.Gate
	r.w.Handle(r.bran, Input{T: "eco", Op: "list", UID: uid2, Price: floor, Hours: 24})
	r.w.Leave(r.bran)
	r.store.FailSave = true
	close(gate)
	r.w.saves.Wait()
	r.store.FailSave = false
	r.store.Gate = nil
	v := r.store.View()
	if len(v.Listings) != 1 || len(v.Claims) != 1 || v.Claims[0].CharacterID != 2 || !strings.Contains(string(v.Claims[0].Item), "iron_ore") {
		t.Fatalf("the unlisted item waits in Bran's claims: %+v", v)
	}
}

func TestMarketExpiryReturnsTheItemToTheSeller(t *testing.T) {
	r := newMarketRig(t)
	r.list(t, "iron_ore", 4, r.floor("iron_ore", 4))
	r.clock.Add(24*time.Hour + time.Minute)
	r.w.sweepMarket()
	r.w.saves.Wait()
	if v := r.store.View(); v.Listings[0].Status != "expired" || len(v.Claims) != 1 {
		t.Fatalf("the sweep closed it: %+v", v)
	}
	r.eco(r.bran, "search", nil)
	if r.cb.last("ah")["total"] != 0.0 {
		t.Fatal("not for sale any more")
	}
	r.eco(r.tess, "collect", nil)
	if r.tess.bag.CountBase("iron_ore") != 4 || len(r.store.View().Claims) != 0 {
		t.Fatal("the seller collects it")
	}
	r.eco(r.tess, "history", nil)
	if h := r.ct.last("ahhist")["rows"].([]any)[0].(map[string]any); h["status"] != "expired" || h["sold"] != true {
		t.Fatalf("history %v", h)
	}
}

func TestMarketBuyerCannotBuyOwnListing(t *testing.T) {
	r := newMarketRig(t)
	price := r.floor("iron_ore", 1)
	id := r.list(t, "iron_ore", 1, price)
	r.setGold(r.tess, price)
	r.eco(r.tess, "buy", func(in *Input) { in.ID, in.Price = id, price })
	if r.tess.char.Gold != price || lastNo(r.ct) == "" || r.store.View().Listings[0].Status != "active" {
		t.Fatalf("own listing: %d %q", r.tess.char.Gold, lastNo(r.ct))
	}
}

func TestMarketPagesAndLimit(t *testing.T) {
	r := newMarketRig(t)
	floor := r.floor("iron_ore", 1)
	for i := 0; i < 20; i++ {
		r.list(t, "iron_ore", 1, floor)
	}
	uid := r.give(t, r.tess, "iron_ore", 1)
	r.eco(r.tess, "list", func(in *Input) { in.UID, in.Price, in.Hours = uid, floor, 24 })
	if lastNo(r.ct) != "You can have at most 20 listings" || r.tess.bag.CountBase("iron_ore") != 1 {
		t.Fatalf("the 21st is refused and the item comes back: %q", lastNo(r.ct))
	}
	r.eco(r.bran, "search", func(in *Input) { in.Page, in.Sort, in.Text = 0, "price_desc", "IRON" })
	ah := r.cb.last("ah")
	if ah["total"] != 20.0 || len(ah["list"].([]any)) != 20 || ah["page"] != 0.0 {
		t.Fatalf("browse: total %v", ah["total"])
	}
	r.eco(r.tess, "search", func(in *Input) { in.Mine = true })
	if ah := r.ct.last("ah"); ah["total"] != 20.0 || ah["list"].([]any)[0].(map[string]any)["mine"] != true {
		t.Fatalf("mine: %v", ah["total"])
	}
}

func TestMarketMessagesDecode(t *testing.T) {
	var in Input
	raw := `{"t":"eco","op":"list","uid":"u1","price":1200,"hours":48,"qty":3,"q":{"mine":true,"sort":"newest","page":0}}`
	if err := json.Unmarshal([]byte(raw), &in); err != nil || in.Op != "list" || in.UID != "u1" || in.Price != 1200 || in.Hours != 48 || in.Qty != 3 {
		t.Fatalf("list: %+v %v", in, err)
	}
	if q := echoQuery(in); !q.Mine || q.Sort != "newest" {
		t.Fatalf("echo %+v", q)
	}
	in = Input{}
	raw = `{"t":"eco","op":"search","text":"Iron","cat":"material","minRar":2,"sort":"ending","page":3}`
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatal(err)
	}
	if q := searchQuery(in); q != (marketuc.Query{Text: "Iron", Cat: "material", MinRar: 2, Sort: "ending", Page: 3}) {
		t.Fatalf("search %+v", q)
	}
	in = Input{}
	if err := json.Unmarshal([]byte(`{"t":"eco","op":"buy","id":42,"price":9,"q":{"text":"x","sort":"price_asc"}}`), &in); err != nil || in.ID != 42 {
		t.Fatalf("buy: %+v %v", in, err)
	}
	if q := echoQuery(Input{}); q != marketuc.DefaultQuery {
		t.Fatal("no q echoes the default browse")
	}
}
