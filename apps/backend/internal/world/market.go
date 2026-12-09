package world

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// The market (the client's auction house, {t:"eco"}). The world loads listings and claims at start and
// is their authority, so a buy is decided under the lock; writes go through the ordered queue.
// shortcut: a sale's buyer bag (a progress save) and its listing/claim rows are written separately,
// so a crash between them can lose or duplicate one sale; upgrade by saving both in one transaction.
// No weekly gold limits or rare-move caps (the client's fairNote/rareListing) yet.

const (
	marketMaxListings = 20          // AUCTION_MAX_LISTINGS
	marketPage        = 30          // AUCTION_PAGE
	marketPriceMax    = 100_000_000 // AUCTION_PRICE_MAX
	marketTaxPct      = 20          // DEFAULT_AUCTION_RATES.taxPct; the listing fee is 0
	marketSalesKept   = 2000        // recent sales kept for prices and history
	marketHistory     = 50
	marketFairSales   = 20
)

var marketHours = []int{12, 24, 48} // the client's aV

var (
	errMarketPrice    = errors.New("Set a price from 1 to 100,000,000 gold")
	errMarketHours    = errors.New("List for 12, 24 or 48 hours")
	errMarketFull     = errors.New("You can have at most 20 listings")
	errMarketGone     = errors.New("That listing is gone")
	errMarketChanged  = errors.New("The price changed")
	errMarketOwn      = errors.New("That is your own listing")
	errMarketBoundAny = errors.New("Bound items cannot be sold on the market")
)

type auction struct {
	id       int64
	seller   int64
	name     string // seller's name
	it       item.Item
	price    int64
	expires  time.Time
	listedAt time.Time
}

type claim struct {
	gold  int64
	items []item.Item
}

type sale struct {
	seller, buyer int64
	it            item.Item
	price         int64
	at            time.Time
}

// marketStore persists the market (the postgres game repository).
type marketStore interface {
	LoadMarket(ctx context.Context, sales int) ([]entities.Auction, []entities.AuctionClaim, []entities.AuctionSale, error)
	SaveAuction(ctx context.Context, a entities.Auction) error
	DeleteAuction(ctx context.Context, id int64) error
	SaveClaim(ctx context.Context, c entities.AuctionClaim) error
	AddSale(ctx context.Context, s entities.AuctionSale) error
}

type marketQuery struct {
	Text   string `json:"text"`
	Cat    string `json:"cat"`
	MinRar int    `json:"minRar"`
	Sort   string `json:"sort"`
	Page   int    `json:"page"`
	Mine   bool   `json:"mine"`
}

// LoadMarket reads listings, claims and recent sales; call it once before players join.
func (w *World) LoadMarket(ctx context.Context) error {
	if w.deps.Market == nil {
		return nil
	}
	as, cs, ss, err := w.deps.Market.LoadMarket(ctx, marketSalesKept)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range as {
		var it item.Item
		if json.Unmarshal(a.Item, &it) != nil {
			continue
		}
		w.auctions[a.ID] = &auction{id: a.ID, seller: a.SellerID, name: a.SellerName, it: it, price: a.Price,
			expires: a.ExpiresAt, listedAt: a.CreatedAt}
		w.auctionSeq = max(w.auctionSeq, a.ID)
	}
	for _, c := range cs {
		cl := &claim{gold: c.Gold}
		_ = json.Unmarshal(c.Items, &cl.items)
		w.claims[c.CharacterID] = cl
	}
	for _, s := range ss {
		var it item.Item
		_ = json.Unmarshal(s.Item, &it)
		w.sales = append(w.sales, sale{seller: idOr0(s.SellerID), buyer: idOr0(s.BuyerID), it: it, price: s.Price, at: s.At})
	}
	return nil
}

func idOr0(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// marketOp handles {t:"eco", op, ...}.
func (w *World) marketOp(p *Player, in Input) {
	var q marketQuery
	if len(in.Q) > 0 {
		_ = json.Unmarshal(in.Q, &q)
	}
	err := func() error {
		w.expireAuctions()
		switch in.Op {
		case "search":
			_ = json.Unmarshal(in.Raw, &q) // the query is the message itself
		case "list":
			return w.marketList(p, in, &q)
		case "buy":
			return w.marketBuy(p, in.ID, in.Price, &q)
		case "cancel":
			return w.marketCancel(p, in.ID, &q)
		case "collect":
			w.marketCollect(p)
		case "history":
			w.sendMarketHistory(p)
			return nil
		case "fair":
			w.sendFair(p, in.UID)
			return nil
		default: // bank, banklog and the economy panel are not in yet
			return errNotYet
		}
		return nil
	}()
	if err != nil {
		w.refuse(p, err)
	}
	if in.Op != "history" && in.Op != "fair" {
		w.sendMarket(p, q)
	}
}

func (w *World) marketList(p *Player, in Input, q *marketQuery) error {
	it, ok := p.bag.Peek(in.UID)
	mine := 0
	for _, a := range w.auctions {
		if a.seller == p.char.ID {
			mine++
		}
	}
	switch {
	case !ok:
		return item.ErrNoItem
	case it.Bd != 0:
		return errMarketBoundAny
	case in.Price < 1 || in.Price > marketPriceMax:
		return errMarketPrice
	case !slices.Contains(marketHours, in.Hours):
		return errMarketHours
	case mine >= marketMaxListings:
		return errMarketFull
	}
	qty := it.Qty
	if in.Qty > 0 {
		qty = min(in.Qty, it.Qty)
	}
	got, err := p.bag.Take(in.UID, qty)
	if err != nil {
		return err
	}
	got.UID = ""
	now := w.deps.Now()
	w.auctionSeq++
	a := &auction{id: w.auctionSeq, seller: p.char.ID, name: p.char.Name, it: got, price: in.Price,
		expires: now.Add(time.Duration(in.Hours) * time.Hour), listedAt: now}
	w.auctions[a.id] = a
	w.sendInv(p)
	w.save(p.char.ID, p.progress())
	raw, _ := json.Marshal(a.it)
	e := entities.Auction{ID: a.id, SellerID: a.seller, SellerName: a.name, Item: raw, Price: a.price,
		ExpiresAt: a.expires, CreatedAt: a.listedAt}
	w.marketWrite("list", func(ctx context.Context) error { return w.deps.Market.SaveAuction(ctx, e) })
	*q = marketQuery{Mine: true, Sort: "newest"}
	return nil
}

// marketBuy pays the price (the client sends the price it saw, so a changed listing is refused), puts
// the item in the bag and the price minus tax in the seller's claims.
func (w *World) marketBuy(p *Player, id, price int64, q *marketQuery) error {
	a := w.auctions[id]
	switch {
	case a == nil:
		return errMarketGone
	case a.seller == p.char.ID:
		return errMarketOwn
	case a.price != price:
		return errMarketChanged
	case p.char.Gold < a.price:
		return errNoGold
	}
	bag := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&bag, []item.Item{a.it}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	delete(w.auctions, a.id)
	p.bag, p.char.Gold = bag, p.char.Gold-a.price
	w.sendInv(p)
	w.save(p.char.ID, p.progress())
	w.marketWrite("buy", func(ctx context.Context) error { return w.deps.Market.DeleteAuction(ctx, a.id) })
	w.addClaim(a.seller, a.price-a.price*marketTaxPct/100, nil)
	s := sale{seller: a.seller, buyer: p.char.ID, it: a.it, price: a.price, at: w.deps.Now()}
	w.recordSale(s)
	if o := w.players[a.seller]; o != nil {
		w.sys(o, "", "Your "+w.itemName(a.it)+" sold on the market")
		w.sendMarket(o, marketQuery{Mine: true, Sort: "newest"})
	}
	return nil
}

func (w *World) marketCancel(p *Player, id int64, q *marketQuery) error {
	a := w.auctions[id]
	if a == nil || a.seller != p.char.ID {
		return errMarketGone
	}
	delete(w.auctions, a.id)
	w.marketWrite("cancel", func(ctx context.Context) error { return w.deps.Market.DeleteAuction(ctx, a.id) })
	bag := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&bag, []item.Item{a.it}, newUID); lost > 0 {
		w.addClaim(p.char.ID, 0, []item.Item{a.it}) // no room: it waits to be collected
		return nil
	}
	p.bag = bag
	w.sendInv(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// marketCollect moves waiting gold and whatever items fit into the bag.
func (w *World) marketCollect(p *Player) {
	c := w.claims[p.char.ID]
	if c == nil {
		return
	}
	left := []item.Item{}
	for _, it := range c.items {
		if added, lost := w.deps.Data.Items.Add(&p.bag, []item.Item{it}, newUID); lost > 0 {
			rest := it
			rest.Qty = lost
			left = append(left, rest)
			_ = added
		}
	}
	p.char.Gold += c.gold
	c.gold, c.items = 0, left
	if len(left) > 0 {
		w.refuse(p, item.ErrBagFull)
	}
	w.sendInv(p)
	w.save(p.char.ID, p.progress())
	w.saveClaim(p.char.ID)
}

// expireAuctions returns ended listings to their sellers' claims.
func (w *World) expireAuctions() {
	now := w.deps.Now()
	for id, a := range w.auctions {
		if now.Before(a.expires) {
			continue
		}
		delete(w.auctions, id)
		w.marketWrite("expire", func(ctx context.Context) error { return w.deps.Market.DeleteAuction(ctx, id) })
		w.addClaim(a.seller, 0, []item.Item{a.it})
	}
}

func (w *World) addClaim(id, gold int64, items []item.Item) {
	c := w.claims[id]
	if c == nil {
		c = &claim{}
		w.claims[id] = c
	}
	c.gold += gold
	c.items = append(c.items, items...)
	w.saveClaim(id)
}

func (w *World) saveClaim(id int64) {
	c := w.claims[id]
	e := entities.AuctionClaim{CharacterID: id, Items: json.RawMessage("[]")}
	if c != nil {
		e.Gold = c.gold
		if len(c.items) > 0 {
			e.Items, _ = json.Marshal(c.items)
		}
		if c.gold == 0 && len(c.items) == 0 {
			delete(w.claims, id)
		}
	}
	w.marketWrite("claim", func(ctx context.Context) error { return w.deps.Market.SaveClaim(ctx, e) })
}

func (w *World) recordSale(s sale) {
	w.sales = append(w.sales, s)
	if len(w.sales) > marketSalesKept {
		w.sales = slices.Clone(w.sales[len(w.sales)-marketSalesKept:])
	}
	raw, _ := json.Marshal(s.it)
	seller, buyer := s.seller, s.buyer
	e := entities.AuctionSale{SellerID: &seller, BuyerID: &buyer, Base: s.it.Base, Item: raw, Price: s.price, At: s.at}
	w.marketWrite("sale", func(ctx context.Context) error { return w.deps.Market.AddSale(ctx, e) })
}

func (w *World) marketWrite(what string, fn func(ctx context.Context) error) {
	if w.deps.Market != nil {
		w.enqueue("market "+what, fn)
	}
}

func (w *World) itemName(it item.Item) string {
	if d := w.deps.Data.Items.Def(it.Base); d != nil {
		return d.Name
	}
	return it.Base
}

// marketCat mirrors the client's eV: an equipment piece's slot, otherwise its kind.
func (w *World) marketCat(it item.Item) string {
	d := w.deps.Data.Items.Def(it.Base)
	switch {
	case d == nil:
		return ""
	case d.Kind == "equip":
		return d.Slot
	}
	return d.Kind
}

// sendMarket answers a search: {t:"ah", list, total, page, claims, rates}.
func (w *World) sendMarket(p *Player, q marketQuery) {
	text := strings.ToLower(strings.TrimSpace(q.Text))
	rows := []*auction{}
	for _, a := range w.auctions {
		switch {
		case q.Mine && a.seller != p.char.ID,
			q.Cat != "" && w.marketCat(a.it) != q.Cat,
			a.it.Rar < q.MinRar,
			text != "" && !strings.Contains(strings.ToLower(w.itemName(a.it)), text):
			continue
		}
		rows = append(rows, a)
	}
	slices.SortFunc(rows, func(x, y *auction) int {
		switch q.Sort {
		case "price_desc":
			return cmp.Or(cmp.Compare(y.price, x.price), cmp.Compare(x.id, y.id))
		case "newest":
			return cmp.Compare(y.id, x.id)
		case "ending":
			return cmp.Or(x.expires.Compare(y.expires), cmp.Compare(x.id, y.id))
		}
		return cmp.Or(cmp.Compare(x.price, y.price), cmp.Compare(x.id, y.id))
	})
	page := max(0, q.Page)
	from := min(len(rows), page*marketPage)
	list := make([]map[string]any, 0, marketPage)
	for _, a := range rows[from:min(len(rows), from+marketPage)] {
		list = append(list, map[string]any{"id": a.id, "item": a.it, "price": a.price, "seller": a.name,
			"mine": a.seller == p.char.ID, "expires": a.expires.UnixMilli()})
	}
	claims := map[string]any{"gold": 0, "items": 0}
	if c := w.claims[p.char.ID]; c != nil {
		claims = map[string]any{"gold": c.gold, "items": len(c.items)}
	}
	w.send(p.conn, map[string]any{"t": "ah", "list": list, "total": len(rows), "page": page, "claims": claims,
		"rates": map[string]any{"feePct": 0, "taxPct": marketTaxPct}})
}

// sendMarketHistory lists p's recent sales and purchases ({t:"ahhist", rows}).
func (w *World) sendMarketHistory(p *Player) {
	rows := []map[string]any{}
	for i := len(w.sales) - 1; i >= 0 && len(rows) < marketHistory; i-- {
		s := w.sales[i]
		if s.seller != p.char.ID && s.buyer != p.char.ID {
			continue
		}
		price := s.price
		if s.seller == p.char.ID {
			price -= s.price * marketTaxPct / 100
		}
		rows = append(rows, map[string]any{"item": s.it, "qty": s.it.Qty, "price": price,
			"sold": s.seller == p.char.ID, "at": s.at.UnixMilli()})
	}
	w.send(p.conn, map[string]any{"t": "ahhist", "rows": rows})
}

// sendFair gives the average price per item of the latest sales of this base ({t:"ahfair"}).
func (w *World) sendFair(p *Player, uid string) {
	it, ok := p.bag.Peek(uid)
	if !ok {
		return
	}
	var sum, qty int64
	n := 0
	for i := len(w.sales) - 1; i >= 0 && n < marketFairSales; i-- {
		if s := w.sales[i]; s.it.Base == it.Base && s.it.Qty > 0 {
			sum += s.price
			qty += int64(s.it.Qty)
			n++
		}
	}
	var avg any
	if qty > 0 {
		avg = (sum + qty/2) / qty
	}
	w.send(p.conn, map[string]any{"t": "ahfair", "uid": uid, "avg": avg, "n": n, "fair": nil, "floor": nil,
		"ceiling": nil, "rare": false})
}
