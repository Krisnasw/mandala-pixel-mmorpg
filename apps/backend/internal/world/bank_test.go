package world

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	bankuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/bank"
)

// fakeBank is the bank usecase in memory.
type fakeBank struct {
	mu   sync.Mutex
	last map[int64]bankuc.Change
}

func (f *fakeBank) Commit(_ context.Context, c bankuc.Change) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last[c.ID] = c
	return nil
}

func bankPlayer(t *testing.T) (*World, *fakeBank, *Player, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	store := &fakeBank{last: map[int64]bankuc.Change{}}
	w.deps.Bank = store
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.mu.Lock()
	p.bag = item.Bag{Eq: map[string]item.Item{}}
	w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: "hp_potion", Qty: 5}}, newUID)
	p.char.Gold = 1000
	w.mu.Unlock()
	return w, store, p, conn
}

func TestBankItems(t *testing.T) {
	w, store, p, conn := bankPlayer(t)
	uid := p.bag.Inv[0].UID
	w.Handle(p, Input{T: "eco", Op: "deposit", UID: "nope"})
	if conn.last("no")["why"] != item.ErrNoItem.Error() {
		t.Fatal("unknown item refused")
	}
	w.Handle(p, Input{T: "eco", Op: "deposit", UID: uid, Qty: 2})
	if p.bag.CountBase("hp_potion") != 3 || len(p.bank.items) != 1 || p.bank.items[0].Qty != 2 {
		t.Fatalf("2 potions banked: %+v", p.bank)
	}
	if b := conn.last("bank")["bank"].(map[string]any); len(b["items"].([]any)) != 1 {
		t.Fatalf("the client is told: %v", b)
	}
	w.Handle(p, Input{T: "eco", Op: "deposit", UID: uid}) // no qty: the whole stack
	if len(p.bag.Inv) != 0 || p.bank.items[0].Qty != 5 {
		t.Fatalf("the rest stacks onto the banked one: %+v", p.bank.items)
	}
	w.Handle(p, Input{T: "eco", Op: "withdraw", UID: p.bank.items[0].UID, Qty: 99}) // more than held: all of it
	if p.bag.CountBase("hp_potion") != 5 || len(p.bank.items) != 0 {
		t.Fatal("withdrawn")
	}
	w.saves.Wait()
	if c := store.last[p.char.ID]; c.Bank.Gold != 0 || string(c.Bank.Items) != "[]" || c.Progress.Gold != 1000 {
		t.Fatalf("bag and bank saved together: %+v", c)
	}
	w.Handle(p, Input{T: "eco", Op: "banklog"})
	rows := conn.last("banklog")["rows"].([]any)
	if len(rows) != 3 || rows[0].(map[string]any)["op"] != "withdraw" ||
		rows[2].(map[string]any)["detail"].(map[string]any)["qty"] != 2.0 {
		t.Fatalf("history, newest first: %v", rows)
	}
}

func TestBankFullAndBagFull(t *testing.T) {
	w, _, p, conn := bankPlayer(t)
	w.mu.Lock()
	for range bankSize {
		p.bank.items = append(p.bank.items, item.Item{UID: newUID(), Base: "longsword", Qty: 1})
	}
	w.mu.Unlock()
	w.Handle(p, Input{T: "eco", Op: "deposit", UID: p.bag.Inv[0].UID, Qty: 1})
	if conn.last("no")["why"] != errBankFull.Error() || p.bag.CountBase("hp_potion") != 5 || len(p.bank.items) != bankSize {
		t.Fatal("a full bank refuses and changes nothing")
	}
	w.mu.Lock()
	p.bag.Inv = nil
	for range w.deps.Data.Items.BagSize {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "longsword", Qty: 1})
	}
	w.mu.Unlock()
	w.Handle(p, Input{T: "eco", Op: "withdraw", UID: p.bank.items[0].UID})
	if conn.last("no")["why"] != item.ErrBagFull.Error() || len(p.bank.items) != bankSize {
		t.Fatal("a full bag refuses and the item stays in the bank")
	}
}

func TestBankGold(t *testing.T) {
	w, store, p, conn := bankPlayer(t)
	cases := []struct {
		op      string
		n       int64
		err     error
		gold    int64 // carried
		stored  int64
		storeAt int64
	}{
		{"depgold", 0, item.ErrBadAmount, 1000, 0, 0},
		{"depgold", 1001, errNoGold, 1000, 0, 0},
		{"depgold", 400, nil, 600, 400, 400},
		{"wdgold", 500, errBankLow, 600, 400, 400},
		{"wdgold", 150, nil, 750, 250, 250},
		{"wdgold", -5, item.ErrBadAmount, 750, 250, 250},
	}
	for _, c := range cases {
		conn.msgs = nil
		w.Handle(p, Input{T: "eco", Op: c.op, Gold: c.n})
		no := conn.last("no")
		if (c.err == nil) != (no == nil) || (no != nil && no["why"] != c.err.Error()) ||
			p.char.Gold != c.gold || p.bank.gold != c.stored {
			t.Fatalf("%s %d: %v, carried %d, stored %d", c.op, c.n, no, p.char.Gold, p.bank.gold)
		}
	}
	w.saves.Wait()
	if c := store.last[p.char.ID]; c.Bank.Gold != 250 || c.Progress.Gold != 750 {
		t.Fatalf("gold saved on both sides: %+v", c)
	}
	w.mu.Lock()
	p.char.Gold, p.bank.gold = 10, bankGoldMax-5
	w.mu.Unlock()
	w.Handle(p, Input{T: "eco", Op: "depgold", Gold: 6})
	if conn.last("no")["why"] != errBankGold.Error() || p.bank.gold != bankGoldMax-5 {
		t.Fatal("the bank holds at most 1,000,000,000 gold")
	}
	w.Handle(p, Input{T: "eco", Op: "depgold", Gold: 5})
	if p.bank.gold != bankGoldMax {
		t.Fatal("up to the limit is fine")
	}
}

func TestBankComesBackAtJoin(t *testing.T) {
	w, _, p, _ := bankPlayer(t)
	w.Handle(p, Input{T: "eco", Op: "deposit", UID: p.bag.Inv[0].UID, Qty: 3})
	w.Handle(p, Input{T: "eco", Op: "depgold", Gold: 70})
	w.saves.Wait()
	c := w.deps.Bank.(*fakeBank).last[p.char.ID]
	w.Leave(p)

	ch := p.char
	ch.BankGold = c.Bank.Gold
	ch.BankItems, ch.BankLog = c.Bank.Items, c.Bank.Log
	conn := &fakeConn{}
	q := w.Join(conn, ch)
	wel := conn.last("welcome")["bank"].(map[string]any)
	if wel["gold"] != 70.0 || len(wel["items"].([]any)) != 1 || len(q.bank.log) != 2 {
		t.Fatalf("welcome carries the bank: %v", wel)
	}
	var it []item.Item
	if json.Unmarshal(c.Bank.Items, &it) != nil || it[0].Qty != 3 {
		t.Fatal("stored items decode")
	}
	var _ entities.Bank = c.Bank
}
