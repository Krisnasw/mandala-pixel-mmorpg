package world

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
)

// The auction house, opened from a banker. Every market action of a player runs one at a time
// (Player.marketBusy) and follows one pattern, so gold and items are never duplicated or lost:
//
//  1. under the lock, check the rules and take what the action spends out of the bag and gold (a
//     reservation: memory is already what the database will hold), and snapshot the player;
//  2. off the lock, in the player's write queue, the market usecase commits the market rows together with
//     that snapshot in one transaction;
//  3. under the lock again, on success carry on; on failure put the reservation back (into the bag, or into
//     the player's claims when the bag is full or they already left).
//
// What the market gives a character (cancelled and expired items, sale proceeds, a bought item) first
// lands in the character's claims, which needs no snapshot; `deliver` then moves claims into the bag the
// same way: the claims are deleted together with the snapshot, and a failed commit takes the additions back.

const (
	marketSweepEvery = 30 * time.Second
	// shortcut: the festival fund is not implemented, its panel shows 0 of this much; revisit with festivals.
	marketFestThreshold = 1_000_000
)

var (
	errNoBanker  = errors.New("You need to be at a banker")
	errAHItem    = errors.New("Item not found in your bag")
	errAHUnknown = errors.New("Unknown listing")
	errAHGone    = errors.New("That listing is no longer available")
	errAHNoGold  = errors.New("You do not have that much gold")
	errAHNothing = errors.New("Nothing to collect")
	errAHHours   = errors.New("Listings last 12, 24 or 48 hours")
	errAHBusy    = errors.New("Wait for your last market action to finish")
	errAHBagFull = errors.New("Your bag is full: the item waits with the banker (Collect).")
)

// ecoOp handles {t:"eco", op}: the banker's market, search, list, buy, cancel, collect, history, fair.
// The bank (deposit, withdraw) is not implemented.
func (w *World) ecoOp(p *Player, in Input) {
	err := func() error {
		if !w.nearNPC(p, "banker:"+p.zone.def.ID) {
			return errNoBanker
		}
		if w.deps.Market == nil {
			return errTryLater
		}
		echo := echoQuery(in)
		switch in.Op {
		case "market":
			w.marketOpen(p)
		case "search":
			w.refreshAH(p, searchQuery(in))
		case "history":
			w.marketHistory(p)
		case "fair":
			return w.marketFair(p, in.UID)
		case "list":
			return w.marketList(p, in, echo)
		case "buy":
			return w.marketBuy(p, in, echo)
		case "cancel":
			return w.marketCancel(p, in, echo)
		case "collect":
			return w.marketCollect(p, echo)
		default:
			return errNotYet // deposit, withdraw, depgold, wdgold, banklog
		}
		return nil
	}()
	if err != nil {
		w.refuse(p, err)
	}
}

// echoQuery is the query a list, buy, cancel or collect asks to see the result of (its "q").
func echoQuery(in Input) marketuc.Query {
	if in.Q == nil {
		return marketuc.DefaultQuery
	}
	return marketuc.Query{Mine: in.Q.Mine, Text: in.Q.Text, Cat: in.Q.Cat, MinRar: in.Q.MinRar, Sort: in.Q.Sort, Page: in.Q.Page}.Normalize()
}

// searchQuery is the query of a search, whose filters sit in the message itself.
func searchQuery(in Input) marketuc.Query {
	return marketuc.Query{Mine: in.Mine, Text: in.Text, Cat: in.Cat, MinRar: in.MinRar, Sort: in.Sort, Page: in.Page}.Normalize()
}

// marketRefuse shows a market failure: rule texts as they are, anything else as "try again" (and logged).
func (w *World) marketRefuse(p *Player, what string, err error) {
	var ve *fault.ValidationError
	if !errors.As(err, &ve) && !errors.Is(err, fault.ErrConflict) {
		w.deps.Log.Printf("world: market %s for %d: %v", what, p.char.ID, err)
		err = errTryLater
	}
	w.refuse(p, err)
}

func (w *World) online(p *Player) bool { return w.players[p.char.ID] == p }

// fetchPage reads the page to show after a committed change; a failure is logged and the page left out.
func (w *World) fetchPage(ctx context.Context, id int64, q marketuc.Query) *marketuc.Page {
	page, err := w.deps.Market.Search(ctx, id, q)
	if err != nil {
		w.deps.Log.Printf("world: market search for %d: %v", id, err)
		return nil
	}
	return &page
}

// refreshAH sends the page for q.
func (w *World) refreshAH(p *Player, q marketuc.Query) {
	id := p.char.ID
	w.offLock(func(ctx context.Context) func() {
		page, err := w.deps.Market.Search(ctx, id, q)
		return func() {
			if o := w.players[id]; o != nil {
				if err != nil {
					w.storeFailed(id, "market search", err)
					return
				}
				w.sendAH(o, page)
			}
		}
	})
}

// sendAH is the client's hud.ah: the page, the caller's claims and the rates (a tax, no fee).
func (w *World) sendAH(p *Player, page marketuc.Page) {
	rows := make([]map[string]any, 0, len(page.List))
	for _, l := range page.List {
		rows = append(rows, map[string]any{"id": l.ID, "item": l.Item, "price": l.Price, "seller": l.Seller,
			"expires": l.Expires.UnixMilli(), "mine": l.Mine})
	}
	w.send(p.conn, map[string]any{"t": "ah", "list": rows, "total": page.Total, "page": page.Page,
		"claims": map[string]any{"gold": page.Claims.Gold, "items": page.Claims.Items},
		"rates":  map[string]any{"feePct": domain.FeePct, "taxPct": domain.TaxPct}})
}

// marketOpen answers the banker dialog: the tax panel and the default browse page.
func (w *World) marketOpen(p *Player) {
	id, mk := p.char.ID, w.deps.Market
	w.offLock(func(ctx context.Context) func() {
		st, err := mk.Stats(ctx)
		page, err2 := mk.Search(ctx, id, marketuc.DefaultQuery)
		return func() {
			o := w.players[id]
			if o == nil {
				return
			}
			if err != nil || err2 != nil {
				w.storeFailed(id, "market open", errors.Join(err, err2))
				return
			}
			// The festival, prize pool and treasury are not implemented: they stay at 0.
			w.send(o.conn, map[string]any{"t": "market", "s": map[string]any{"festival": 0, "threshold": marketFestThreshold,
				"festUntil": 0, "total": st.Total, "week": st.Week, "prize": 0, "treasury": 0, "holders": false}})
			w.sendAH(o, page)
		}
	})
}

func (w *World) marketHistory(p *Player) {
	id, mk := p.char.ID, w.deps.Market
	w.offLock(func(ctx context.Context) func() {
		rows, err := mk.History(ctx, id)
		return func() {
			o := w.players[id]
			if o == nil {
				return
			}
			if err != nil {
				w.storeFailed(id, "market history", err)
				return
			}
			out := make([]map[string]any, 0, len(rows))
			for _, r := range rows {
				out = append(out, map[string]any{"id": r.ID, "base": r.Base, "rar": r.Rar, "qty": r.Qty, "sold": r.Sold,
					"status": r.Status, "other": r.Other, "at": r.At.UnixMilli(), "price": r.Price})
			}
			w.send(o.conn, map[string]any{"t": "ahhist", "rows": out})
		}
	})
}

// marketFair answers the price guide for a bag item.
func (w *World) marketFair(p *Player, uid string) error {
	it, ok := p.bag.Peek(uid)
	if !ok {
		return errAHItem
	}
	id, mk := p.char.ID, w.deps.Market
	w.offLock(func(ctx context.Context) func() {
		f, err := mk.Fair(ctx, it)
		return func() {
			o := w.players[id]
			if o == nil {
				return
			}
			if err != nil {
				w.storeFailed(id, "market fair", err)
				return
			}
			w.send(o.conn, map[string]any{"t": "ahfair", "uid": uid, "avg": f.Avg, "n": f.N, "fair": f.Fair, "floor": f.Floor,
				"ceiling": f.Ceiling, "rare": f.Rare})
		}
	})
	return nil
}

// marketList reserves the item (taken out of the bag), then commits the listing with the emptier bag.
func (w *World) marketList(p *Player, in Input, q marketuc.Query) error {
	if p.marketBusy {
		return errAHBusy
	}
	it, ok := p.bag.Peek(in.UID)
	switch {
	case !ok:
		return errAHItem
	case it.Bd != 0:
		return errBound
	case !domain.ValidHours(in.Hours):
		return errAHHours
	}
	listed := it
	if it.Qty > 1 && in.Qty > 0 {
		listed.Qty = min(in.Qty, it.Qty)
	}
	if msg := w.deps.Data.Market.CheckPrice(listed, in.Price); msg != "" {
		return errors.New(msg)
	}
	bag := p.bag.Clone()
	if _, err := bag.Take(it.UID, listed.Qty); err != nil {
		return err
	}
	p.bag, p.marketBusy = bag, true
	w.sendInv(p)
	id, mk := p.char.ID, w.deps.Market
	input := marketuc.ListInput{Seller: id, SellerName: p.char.Name, Item: listed, Price: in.Price, Hours: in.Hours, Progress: p.progress()}
	w.persistChar(id, func(ctx context.Context) func() {
		_, err := mk.List(ctx, input)
		var page *marketuc.Page
		if err == nil {
			page = w.fetchPage(ctx, id, q)
		}
		return func() {
			if err != nil {
				w.putBack(p, 0, []item.Item{listed})
				if w.online(p) {
					w.marketRefuse(p, "list", err)
					w.refreshAH(p, q)
				}
				return
			}
			if !w.online(p) {
				return
			}
			p.marketBusy = false
			net := input.Price - domain.Tax(input.Price)
			w.sys(p, "", fmt.Sprintf("Listed %s for %d gold. You receive %d gold after %d%% tax if it sells.",
				w.deps.Data.Market.Label(listed), input.Price, net, domain.TaxPct))
			if page != nil {
				w.sendAH(p, *page)
			}
		}
	})
	return nil
}

// marketBuy reserves the price (taken out of the gold), then commits the purchase with the poorer buyer.
func (w *World) marketBuy(p *Player, in Input, q marketuc.Query) error {
	switch {
	case p.marketBusy:
		return errAHBusy
	case in.ID <= 0:
		return errAHUnknown
	case in.Price < 1:
		return errAHGone
	case p.char.Gold < in.Price:
		return errAHNoGold
	}
	p.char.Gold -= in.Price
	p.marketBusy = true
	w.sendInv(p)
	id, mk := p.char.ID, w.deps.Market
	input := marketuc.BuyInput{Buyer: id, BuyerName: p.char.Name, ListingID: in.ID, Price: in.Price, Progress: p.progress()}
	w.persistChar(id, func(ctx context.Context) func() {
		sale, err := mk.Buy(ctx, input)
		return func() {
			if err != nil {
				w.putBack(p, input.Price, nil)
				if w.online(p) {
					w.marketRefuse(p, "buy", err)
					w.refreshAH(p, q)
				}
				return
			}
			label := w.deps.Data.Market.Label(sale.Item)
			if s := w.players[sale.SellerID]; s != nil {
				w.sys(s, "", fmt.Sprintf("Sold %s for %d gold. After %d%% tax (%d gold) you receive %d gold at any banker.",
					label, sale.Price, domain.TaxPct, sale.Tax, sale.Net))
				w.refreshMail(sale.SellerID)
			}
			if !w.online(p) {
				return // the item waits in their claims
			}
			w.sys(p, "", "Bought "+label+".")
			w.deliver(p, []marketuc.Claim{sale.Claim}, q, func(d delivery, err error) {
				if d.items == 0 {
					w.sys(p, "", errAHBagFull.Error())
				}
			})
		}
	})
	return nil
}

// marketCancel closes the listing into the seller's claims, then collects that item into the bag.
func (w *World) marketCancel(p *Player, in Input, q marketuc.Query) error {
	switch {
	case p.marketBusy:
		return errAHBusy
	case in.ID <= 0:
		return errAHUnknown
	}
	p.marketBusy = true
	id, mk := p.char.ID, w.deps.Market
	w.persistChar(id, func(ctx context.Context) func() {
		c, err := mk.Cancel(ctx, id, in.ID)
		return func() {
			if !w.online(p) {
				return // the item waits in their claims
			}
			if err != nil {
				p.marketBusy = false
				w.marketRefuse(p, "cancel", err)
				w.refreshAH(p, q)
				return
			}
			w.deliver(p, []marketuc.Claim{c}, q, func(d delivery, err error) {
				if d.items > 0 {
					w.sys(p, "", "Listing cancelled. The item is back in your bag.")
				} else {
					w.sys(p, "", "Listing cancelled. Your bag is full: the item waits with the banker (Collect).")
				}
			})
		}
	})
	return nil
}

// marketCollect moves every claim that fits into the character.
func (w *World) marketCollect(p *Player, q marketuc.Query) error {
	if p.marketBusy {
		return errAHBusy
	}
	p.marketBusy = true
	id, mk := p.char.ID, w.deps.Market
	w.offLock(func(ctx context.Context) func() {
		claims, err := mk.Claims(ctx, id)
		return func() {
			if !w.online(p) {
				return
			}
			switch {
			case err != nil:
				p.marketBusy = false
				w.marketRefuse(p, "claims", err)
			case len(claims) == 0:
				p.marketBusy = false
				w.refuse(p, errAHNothing)
				w.refreshAH(p, q)
			default:
				w.deliver(p, claims, q, func(d delivery, err error) {
					if err != nil {
						return // deliver's caller refuses it
					}
					if d.items == 0 && d.gold == 0 {
						w.refuse(p, item.ErrBagFull)
						return
					}
					s := fmt.Sprintf("Collected %d gold", d.gold)
					if d.items > 0 {
						s += fmt.Sprintf(" and %d item%s", d.items, map[bool]string{true: "s"}[d.items > 1])
					}
					w.sys(p, "", s+" from the auction house.")
					if d.left > 0 {
						w.refuse(p, item.ErrBagFull)
					}
				})
			}
		}
	})
	return nil
}

// delivery is what a deliver put into the character, and how many item claims did not fit.
type delivery struct {
	gold  int64
	items int
	left  int
}

// deliver adds the claims that fit (gold always, an item when the whole stack fits) to the character in
// memory, then deletes them from the database together with the character's snapshot. If that commit
// fails, or the claims were taken meanwhile, the additions are taken back out and the claims stay.
// after runs under the lock once the outcome is known (err set when the claims were not collected); the
// page for q is sent after it. The caller has set marketBusy; deliver clears it.
func (w *World) deliver(p *Player, claims []marketuc.Claim, q marketuc.Query, after func(d delivery, err error)) {
	type added struct {
		it   item.Item
		uids []string // the stacks the item made; the rest went onto existing ones
	}
	var (
		r      = w.deps.Data.Items
		bag    = p.bag.Clone()
		d      delivery
		ids    []int64
		placed []added
	)
	for _, c := range claims {
		if c.Item == nil {
			d.gold += c.Gold
			ids = append(ids, c.ID)
			continue
		}
		a := added{it: *c.Item}
		trial := bag.Clone()
		if _, lost := r.Add(&trial, []item.Item{*c.Item}, func() string { u := newUID(); a.uids = append(a.uids, u); return u }); lost > 0 {
			d.left++
			continue
		}
		bag = trial
		placed = append(placed, a)
		ids = append(ids, c.ID)
		d.items++
	}
	if len(ids) == 0 {
		p.marketBusy = false
		after(d, nil)
		w.refreshAH(p, q)
		return
	}
	p.bag, p.char.Gold = bag, p.char.Gold+d.gold
	w.sendInv(p)
	id, mk := p.char.ID, w.deps.Market
	input := marketuc.CollectInput{Char: id, IDs: ids, Progress: p.progress()}
	w.persistChar(id, func(ctx context.Context) func() {
		err := mk.Collect(ctx, input)
		var page *marketuc.Page
		if err == nil {
			page = w.fetchPage(ctx, id, q)
		}
		return func() {
			if !w.online(p) {
				if err != nil {
					// shortcut: the logout save already holds the delivery while the claims stay; that needs the store to
					// fail and the player to leave within one write, so it is only logged (as for a failed mail claim).
					w.deps.Log.Printf("world: collect of claims %v for %d failed after they left; the delivery may be doubled: %v", ids, id, err)
				}
				return
			}
			p.marketBusy = false
			if err == nil {
				after(d, nil)
				if page != nil {
					w.sendAH(p, *page)
				}
				return
			}
			short := false
			for _, a := range placed {
				left := a.it.Qty
				for _, uid := range a.uids {
					if s, ok := p.bag.Peek(uid); ok {
						n := min(s.Qty, left)
						_, _ = p.bag.Take(uid, n)
						left -= n
					}
				}
				if left > 0 && p.bag.TakeBase(a.it.Base, left) != nil {
					short = true
				}
			}
			if p.char.Gold < d.gold {
				short = true
			}
			p.char.Gold = max(0, p.char.Gold-d.gold)
			if short {
				w.deps.Log.Printf("world: collect for %d failed after it used some of the delivery", id)
			}
			w.sendInv(p)
			w.save(id, p.progress())
			after(delivery{left: d.left + d.items}, err)
			w.marketRefuse(p, "collect", err)
			w.refreshAH(p, q)
		}
	})
}

// putBack undoes a reservation that did not commit: the player gets it back in the bag and gold; whatever
// does not fit, and everything for a player who already left, goes to their claims instead.
func (w *World) putBack(p *Player, gold int64, items []item.Item) {
	id := p.char.ID
	if w.online(p) {
		r := w.deps.Data.Items
		bag, rest := p.bag.Clone(), []item.Item{}
		for _, it := range items {
			trial := bag.Clone()
			if _, lost := r.Add(&trial, []item.Item{it}, newUID); lost > 0 {
				rest = append(rest, it)
			} else {
				bag = trial
			}
		}
		p.bag, p.char.Gold, p.marketBusy = bag, p.char.Gold+gold, false
		w.sendInv(p)
		w.save(id, p.progress())
		gold, items = 0, rest
	}
	if gold == 0 && len(items) == 0 {
		return
	}
	mk := w.deps.Market
	w.persistChar(id, func(ctx context.Context) func() {
		if err := mk.Refund(ctx, id, gold, items); err != nil {
			w.deps.Log.Printf("world: refund to %d (%d gold, %v) failed: %v", id, gold, items, err)
		}
		return nil
	})
}

// sweepMarket closes the listings that ran out, off the lock; the items reach the sellers' claims.
func (w *World) sweepMarket() {
	if w.deps.Market == nil {
		return
	}
	w.offLock(func(ctx context.Context) func() {
		if _, err := w.deps.Market.Sweep(ctx); err != nil {
			w.deps.Log.Printf("world: market sweep: %v", err)
		}
		return nil
	})
}
