package world

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	tradeuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/trade"
)

// Trades are between two online players in the same zone and live in memory. Changing either offer
// clears both confirmations; nothing moves until both confirm (the client's trade.help). Gold given pays
// the client's gift fee (tuning.gift, 5%); items are free.

const (
	tradeGiftPct = 5 // the client's Uq
	tradeRange   = 320.0
	tradeMaxGold = 10_000_000 // the client's MAIL_GOLD_MAX, the same cap for trades
)

var (
	errTrading      = errors.New("Already trading")
	errNoTrade      = errors.New("You are not trading")
	errTradeFar     = errors.New("Too far away to trade")
	errBoundItem    = errors.New("Bound items cannot be traded")
	errTheirBagFull = errors.New("Their bag is full")
)

type tradeSide struct {
	id    int64
	items []item.Item // offered stacks: uid from the owner's bag, qty offered
	gold  int64
	ok    bool
}

type trade struct {
	a, b tradeSide
}

func (t *trade) side(id int64) (mine, theirs *tradeSide) {
	if t.a.id == id {
		return &t.a, &t.b
	}
	return &t.b, &t.a
}

// tradeOp handles {t:"trade", op, id, name, uid, qty, gold}.
func (w *World) tradeOp(p *Player, in Input) {
	err := func() error {
		switch in.Op {
		case "invite":
			o := w.players[in.ID]
			switch {
			case o == nil:
				return errNoPlayer
			case o == p:
				return errInviteSelf
			case p.trade != nil || o.trade != nil:
				return errTrading
			case o.zone != p.zone || math.Hypot(o.x-p.x, o.y-p.y) > tradeRange:
				return errTradeFar
			}
			w.tradeInvites[o.char.ID] = invite{from: p.char.ID, until: w.nowMs() + inviteMs}
			w.send(o.conn, map[string]any{"t": "tinv", "from": p.char.Name, "id": p.char.ID, "ms": inviteMs})
			return nil
		case "accept":
			inv, ok := w.tradeInvites[p.char.ID]
			delete(w.tradeInvites, p.char.ID)
			o := w.players[inv.from]
			switch {
			case !ok || w.nowMs() > inv.until || o == nil:
				return errNoInvite
			case p.trade != nil || o.trade != nil:
				return errTrading
			case o.zone != p.zone || math.Hypot(o.x-p.x, o.y-p.y) > tradeRange:
				return errTradeFar
			}
			t := &trade{a: tradeSide{id: o.char.ID}, b: tradeSide{id: p.char.ID}}
			p.trade, o.trade = t, t
			w.sendTrade(t)
			return nil
		case "decline":
			delete(w.tradeInvites, p.char.ID)
			return nil
		}
		t := p.trade
		if t == nil {
			return errNoTrade
		}
		mine, theirs := t.side(p.char.ID)
		switch in.Op {
		case "cancel":
			w.endTrade(t)
			return nil
		case "offer":
			it, ok := p.bag.Peek(in.UID)
			switch {
			case !ok:
				return item.ErrNoItem
			case it.Bd != 0:
				return errBoundItem
			}
			qty := min(max(1, in.Qty), it.Qty)
			if i := slices.IndexFunc(mine.items, func(o item.Item) bool { return o.UID == in.UID }); i >= 0 {
				mine.items[i].Qty = qty
			} else {
				it.Qty = qty
				mine.items = append(mine.items, it)
			}
		case "remove":
			mine.items = slices.DeleteFunc(mine.items, func(o item.Item) bool { return o.UID == in.UID })
		case "gold":
			mine.gold = min(max(0, in.Gold), p.char.Gold, tradeMaxGold)
		case "confirm":
			mine.ok = true
			if theirs.ok {
				return w.settleTrade(t)
			}
			w.sendTrade(t)
			return nil
		case "unconfirm":
			mine.ok = false
			w.sendTrade(t)
			return nil
		default:
			return errNotYet
		}
		t.a.ok, t.b.ok = false, false // any change clears both confirmations
		w.sendTrade(t)
		return nil
	}()
	if err != nil {
		w.refuse(p, err)
	}
}

// settleTrade moves both offers at once on copies of both bags, so either everything moves or nothing.
func (w *World) settleTrade(t *trade) error {
	pa, pb := w.players[t.a.id], w.players[t.b.id]
	if pa == nil || pb == nil {
		w.endTrade(t)
		return errNoPlayer
	}
	r := w.deps.Data.Items
	bagA, bagB := pa.bag.Clone(), pb.bag.Clone()
	take := func(bag *item.Bag, s *tradeSide) ([]item.Item, error) {
		out := []item.Item{}
		for _, it := range s.items {
			got, err := bag.Take(it.UID, it.Qty)
			if err != nil {
				return nil, err // the stack shrank or moved since it was offered
			}
			out = append(out, got)
		}
		return out, nil
	}
	fromA, err := take(&bagA, &t.a)
	if err != nil {
		t.a.ok, t.b.ok = false, false
		w.sendTrade(t)
		return err
	}
	fromB, err := take(&bagB, &t.b)
	if err != nil {
		t.a.ok, t.b.ok = false, false
		w.sendTrade(t)
		return err
	}
	if _, lost := r.Add(&bagA, fromB, newUID); lost > 0 {
		t.a.ok, t.b.ok = false, false
		w.sendTrade(t)
		return item.ErrBagFull
	}
	if _, lost := r.Add(&bagB, fromA, newUID); lost > 0 {
		t.a.ok, t.b.ok = false, false
		w.sendTrade(t)
		return errTheirBagFull
	}
	if pa.char.Gold < t.a.gold || pb.char.Gold < t.b.gold {
		t.a.ok, t.b.ok = false, false
		w.sendTrade(t)
		return errNoGold
	}
	pa.bag, pb.bag = bagA, bagB
	pa.char.Gold += afterFee(t.b.gold) - t.a.gold
	pb.char.Gold += afterFee(t.a.gold) - t.b.gold
	w.endTrade(t)
	for _, o := range []*Player{pa, pb} {
		w.sendInv(o)
		w.sys(o, "", "Trade complete")
	}
	w.savePair(pa, pb)
	return nil
}

// savePair stores two players together (a finished trade, loot taken on a PvP death), so a crash keeps
// both bags or neither.
// shortcut: if the transaction fails, both stay traded in memory and their next saves store them one
// at a time, as before this was atomic; the store being down usually fails those too.
func (w *World) savePair(pa, pb *Player) {
	if w.deps.Trades == nil {
		w.save(pa.char.ID, pa.progress())
		w.save(pb.char.ID, pb.progress())
		return
	}
	a := tradeuc.Side{ID: pa.char.ID, Progress: pa.progress()}
	b := tradeuc.Side{ID: pb.char.ID, Progress: pb.progress()}
	tr := w.deps.Trades
	w.persistPair(a.ID, b.ID, func(ctx context.Context) func() {
		if err := tr.Settle(ctx, a, b); err != nil {
			w.deps.Log.Printf("world: save trade %d <-> %d: %v", a.ID, b.ID, err)
		}
		return nil
	})
}

// afterFee mirrors the client's F_: what arrives of gold given, after the gift fee (bx).
func afterFee(g int64) int64 { return g - g*tradeGiftPct/100 }

func (w *World) endTrade(t *trade) {
	for _, id := range []int64{t.a.id, t.b.id} {
		if o := w.players[id]; o != nil && o.trade == t {
			o.trade = nil
			w.send(o.conn, map[string]any{"t": "trade", "trade": nil})
		}
	}
}

// sendTrade is the client's hud.trade: {with: {id, name}, mine: {items, gold, ok}, theirs: {...}}.
func (w *World) sendTrade(t *trade) {
	view := func(s *tradeSide) map[string]any {
		items := s.items
		if items == nil {
			items = []item.Item{}
		}
		return map[string]any{"items": items, "gold": s.gold, "ok": s.ok}
	}
	for _, id := range []int64{t.a.id, t.b.id} {
		o, other := w.players[id], (*Player)(nil)
		mine, theirs := t.side(id)
		other = w.players[theirs.id]
		if o == nil || other == nil {
			continue
		}
		w.send(o.conn, map[string]any{"t": "trade", "trade": map[string]any{
			"with": map[string]any{"id": other.char.ID, "name": other.char.Name}, "mine": view(mine), "theirs": view(theirs)}})
	}
}
