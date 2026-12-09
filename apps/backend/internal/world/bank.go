package world

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	bankuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/bank"
)

// The personal bank (the client's bank tab, {t:"eco"} ops deposit, withdraw, depgold, wdgold, banklog). It is
// per character and loaded with it at join, so a move is decided under the lock. Each move is one change
// (the bank usecase) that saves the bag, gold and bank together, queued behind the character's other writes.
// shortcut: no banker proximity check (the client only offers the panel at a banker), as the market;
// a change whose transaction fails is logged and stays applied in memory until the next periodic save.

const (
	bankSize    = 60            // BANK_SIZE: item slots
	bankGoldMax = 1_000_000_000 // BANK_GOLD_MAX
	bankLogKept = 50
)

var (
	errBankFull = errors.New("The bank is full (60 slots)")
	errBankGold = errors.New("The bank cannot hold that much gold")
	errBankLow  = errors.New("The bank does not hold that much")
)

// bankOps are the {t:"eco"} ops the bank answers; "market" is what the panel sends when it opens.
var bankOps = map[string]bool{"market": true, "deposit": true, "withdraw": true, "depgold": true, "wdgold": true, "banklog": true}

// bankStore commits a bag and bank change (the bank usecase).
type bankStore interface {
	Commit(ctx context.Context, c bankuc.Change) error
}

type bank struct {
	gold  int64
	items []item.Item
	log   []bankEntry // newest first
}

// bankEntry is one history row, as the client reads it: {op, at, detail: {base, qty} | {gold}}.
type bankEntry struct {
	Op     string         `json:"op"`
	At     int64          `json:"at"`
	Detail map[string]any `json:"detail"`
}

func loadBank(ch Character) bank {
	b := bank{gold: ch.BankGold, items: []item.Item{}}
	if len(ch.BankItems) > 0 {
		_ = json.Unmarshal(ch.BankItems, &b.items)
	}
	if len(ch.BankLog) > 0 {
		_ = json.Unmarshal(ch.BankLog, &b.log)
	}
	return b
}

func (b bank) view() map[string]any { return map[string]any{"items": b.items, "gold": b.gold} }

func (w *World) bankOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "deposit":
		err = w.bankMoveItem(p, in, true)
	case "withdraw":
		err = w.bankMoveItem(p, in, false)
	case "depgold":
		err = w.bankMoveGold(p, in.Gold, true)
	case "wdgold":
		err = w.bankMoveGold(p, in.Gold, false)
	case "banklog":
		rows := p.bank.log
		if rows == nil {
			rows = []bankEntry{}
		}
		w.send(p.conn, map[string]any{"t": "banklog", "rows": rows})
		return
	}
	if err != nil {
		w.refuse(p, err)
	}
	w.send(p.conn, map[string]any{"t": "bank", "bank": p.bank.view()}) // also what "market" asks for
}

// bankRules is the bag rules with the bank's size, so Add stacks by the same rules as the bag.
func (w *World) bankRules() *item.Rules {
	r := *w.deps.Data.Items
	r.BagSize = bankSize
	return &r
}

// bankMoveItem moves qty of a stack (the whole stack when qty is absent) between bag and bank, or not at all.
func (w *World) bankMoveItem(p *Player, in Input, deposit bool) error {
	src, dst, rules, full := p.bag.Inv, p.bank.items, w.bankRules(), errBankFull
	if !deposit {
		src, dst, rules, full = dst, src, w.deps.Data.Items, item.ErrBagFull
	}
	from := item.Bag{Inv: slices.Clone(src)} // work on copies: the move is all or nothing
	to := item.Bag{Inv: slices.Clone(dst)}
	it, ok := from.Peek(in.UID)
	if !ok {
		return item.ErrNoItem
	}
	qty := it.Qty
	if in.Qty > 0 {
		qty = min(in.Qty, it.Qty)
	}
	got, err := from.Take(in.UID, qty)
	if err != nil {
		return err
	}
	if _, lost := rules.Add(&to, []item.Item{got}, newUID); lost > 0 {
		return full
	}
	op := "withdraw"
	if deposit {
		p.bag.Inv, p.bank.items, op = from.Inv, to.Inv, "deposit"
	} else {
		p.bank.items, p.bag.Inv = from.Inv, to.Inv
	}
	w.bankLog(p, op, map[string]any{"base": got.Base, "qty": got.Qty})
	w.sendInv(p)
	w.commitBank(p)
	return nil
}

func (w *World) bankMoveGold(p *Player, n int64, deposit bool) error {
	switch {
	case n < 1:
		return item.ErrBadAmount
	case deposit && n > p.char.Gold:
		return errNoGold
	case deposit && p.bank.gold+n > bankGoldMax:
		return errBankGold
	case !deposit && n > p.bank.gold:
		return errBankLow
	}
	op, sign := "wdgold", int64(-1)
	if deposit {
		op, sign = "depgold", 1
	}
	p.char.Gold -= sign * n
	p.bank.gold += sign * n
	w.bankLog(p, op, map[string]any{"gold": n})
	w.sendInv(p)
	w.commitBank(p)
	return nil
}

func (w *World) bankLog(p *Player, op string, detail map[string]any) {
	p.bank.log = append([]bankEntry{{Op: op, At: w.nowMs(), Detail: detail}}, p.bank.log...)
	if len(p.bank.log) > bankLogKept {
		p.bank.log = p.bank.log[:bankLogKept]
	}
}

// commitBank saves the bag, gold and bank together (call under the lock, right after the move).
func (w *World) commitBank(p *Player) {
	if w.deps.Bank == nil {
		w.save(p.char.ID, p.progress())
		return
	}
	items, _ := json.Marshal(p.bank.items)
	log, _ := json.Marshal(p.bank.log)
	c := bankuc.Change{ID: p.char.ID, Progress: p.progress(), Bank: entities.Bank{Gold: p.bank.gold, Items: items, Log: log}}
	w.persistChar(c.ID, func(ctx context.Context) func() {
		if err := w.deps.Bank.Commit(ctx, c); err != nil {
			w.deps.Log.Printf("world: bank for %d: %v", c.ID, err)
		}
		return nil
	})
}
