package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

func TestHonorShop(t *testing.T) {
	cases := []struct {
		name    string
		base    string
		honor   int64
		spent   int64
		fill    bool
		wantErr string // "" = bought
	}{
		{"buys a stone", "upgrade_stone", 100, 0, false, ""},
		{"buys gear with what is left", "gl_helm", 500, 100, false, ""},
		{"short of honour", "gl_helm", 399, 0, false, errHonorShort.Error()},
		{"spent honour does not count", "gl_helm", 450, 100, false, errHonorShort.Error()},
		{"unknown item", "excalibur", 9999, 0, false, errNotSold.Error()},
		{"full bag", "gl_ring", 9999, 0, true, item.ErrBagFull.Error()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w, fp, ch := setup(t)
			conn := &fakeConn{}
			p := w.Join(conn, ch)
			p.pvp.Honor, p.pvp.HonorSpent = c.honor, c.spent
			if c.fill {
				p.bag.Inv = nil
				for range w.deps.Data.Items.BagSize {
					p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "longsword", Ilvl: 1, Qty: 1})
				}
			}
			bag := len(p.bag.Inv)
			w.Handle(p, Input{T: "pvp", Op: "buy", Base: c.base})
			no := conn.last("no")
			if c.wantErr != "" {
				if no == nil || no["why"] != c.wantErr {
					t.Fatalf("want refusal %q, got %v", c.wantErr, no)
				}
				if p.pvp.HonorSpent != c.spent || len(p.bag.Inv) != bag {
					t.Fatal("a refused purchase must change nothing")
				}
				return
			}
			if no != nil {
				t.Fatalf("refused: %v", no)
			}
			price := honorShop[c.base]
			if p.pvp.HonorSpent != c.spent+price || p.pvp.Honor != c.honor {
				t.Fatalf("spent %d honor %d", p.pvp.HonorSpent, p.pvp.Honor)
			}
			if len(p.bag.Inv) != bag+1 || p.bag.Inv[bag].Base != c.base {
				t.Fatalf("bag %v", p.bag.Inv)
			}
			w.saves.Wait()
			if s := fp.saves[p.char.ID]; s.HonorSpent != c.spent+price || len(s.Inventory) == 0 {
				t.Fatalf("not saved with the item: %+v", s.HonorSpent)
			}
			if me, _ := conn.last("pvprank")["me"].(map[string]any); me["honor_spent"] != float64(c.spent+price) {
				t.Fatalf("rank me %v", me)
			}
		})
	}
}
