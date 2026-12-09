package item_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// tape replays the random numbers a client call consumed, and fails if Go consumes a different count.
type tape struct {
	t    *testing.T
	vals []float64
}

func (p *tape) Float64() float64 {
	if len(p.vals) == 0 {
		p.t.Fatal("Go consumed more random numbers than the client")
	}
	v := p.vals[0]
	p.vals = p.vals[1:]
	return v
}

func (p *tape) done() {
	if len(p.vals) != 0 {
		p.t.Fatalf("Go consumed %d fewer random numbers than the client", len(p.vals))
	}
}

func rules(t *testing.T) *item.Rules {
	t.Helper()
	var g struct {
		Items *item.Rules `json:"items"`
		Jobs  map[string]struct {
			Name     string `json:"name"`
			Resource string `json:"resource"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(data.GameJSON, &g); err != nil {
		t.Fatal(err)
	}
	if err := g.Items.Init(); err != nil {
		t.Fatal(err)
	}
	jobs = map[string]string{}
	rage = map[string]bool{}
	for id, j := range g.Jobs {
		jobs[id], rage[id] = j.Name, j.Resource == "rage"
	}
	return g.Items
}

var (
	jobs map[string]string
	rage map[string]bool
)

type vectors struct {
	Rolls []struct {
		Tape  []float64          `json:"tape"`
		Base  string             `json:"base"`
		Ilvl  int                `json:"ilvl"`
		Rar   int                `json:"rar"`
		Item  item.Item          `json:"item"`
		Stats map[string]float64 `json:"stats"`
		Price int64              `json:"price"`
	} `json:"rolls"`
	Loots []struct {
		Tape  []float64 `json:"tape"`
		Level int       `json:"level"`
		Elite bool      `json:"elite"`
		Job   string    `json:"job"`
		Out   struct {
			Gold  int64       `json:"gold"`
			Items []item.Item `json:"items"`
		} `json:"out"`
	} `json:"loots"`
	Gear struct {
		Eq    map[string]item.Item `json:"eq"`
		Stats map[string]float64   `json:"stats"`
	} `json:"gear"`
	Checks []struct {
		Item  item.Item `json:"item"`
		Job   string    `json:"job"`
		Level int       `json:"level"`
		Why   string    `json:"why"`
	} `json:"checks"`
	Sell []struct {
		Base  string `json:"base"`
		Price int64  `json:"price"`
	} `json:"sell"`
}

func load(t *testing.T) vectors {
	t.Helper()
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRollMatchesClient(t *testing.T) {
	r, v := rules(t), load(t)
	for i, c := range v.Rolls {
		p := &tape{t: t, vals: c.Tape}
		got := r.Roll(p, c.Base, c.Ilvl, c.Rar)
		p.done()
		if !reflect.DeepEqual(got, c.Item) {
			t.Fatalf("roll %d:\n got %+v\nwant %+v", i, got, c.Item)
		}
		if s := r.Stats(got); !reflect.DeepEqual(s, c.Stats) {
			t.Fatalf("stats %d: got %v want %v", i, s, c.Stats)
		}
		if p := r.SellPrice(got); p != c.Price {
			t.Fatalf("price %d: got %d want %d", i, p, c.Price)
		}
	}
}

func TestLootMatchesClient(t *testing.T) {
	r, v := rules(t), load(t)
	for i, c := range v.Loots {
		p := &tape{t: t, vals: c.Tape}
		got := r.Loot(p, c.Level, c.Elite, c.Job, rage[c.Job], 1, 1)
		p.done()
		if got.Gold != c.Out.Gold || len(got.Items) != len(c.Out.Items) {
			t.Fatalf("loot %d: got %+v want %+v", i, got, c.Out)
		}
		for j := range got.Items {
			if !reflect.DeepEqual(got.Items[j], c.Out.Items[j]) {
				t.Fatalf("loot %d item %d:\n got %+v\nwant %+v", i, j, got.Items[j], c.Out.Items[j])
			}
		}
	}
}

func TestGearAndEquipChecksMatchClient(t *testing.T) {
	r, v := rules(t), load(t)
	if got := r.GearStats(v.Gear.Eq); !reflect.DeepEqual(got, v.Gear.Stats) {
		t.Fatalf("gear stats: got %v want %v", got, v.Gear.Stats)
	}
	name := func(id string) string { return jobs[id] }
	for i, c := range v.Checks {
		if got := r.CanEquip(c.Item, c.Job, c.Level, name); got != c.Why {
			t.Fatalf("check %d: got %q want %q", i, got, c.Why)
		}
	}
	for _, c := range v.Sell {
		if got := r.SellPrice(item.Item{Base: c.Base, Qty: 1}); got != c.Price {
			t.Fatalf("sell %s: got %d want %d", c.Base, got, c.Price)
		}
	}
}

func TestStarterKit(t *testing.T) {
	r := rules(t)
	w, ok, pots := r.StarterKit("knight", 1)
	if !ok || w.Base != "greatsword" || pots.Base != "hp_potion" || pots.Qty != 3 {
		t.Fatalf("kit: %+v %v %+v", w, ok, pots)
	}
}
