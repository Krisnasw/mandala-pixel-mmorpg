package market_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

func rules(t *testing.T) *market.Rules {
	t.Helper()
	gd, err := gamedata.Load(data.GameJSON)
	if err != nil {
		t.Fatal(err)
	}
	return gd.Market
}

// TestPricingMatchesClient replays the client's own answers (Rq, Wq, MRe, sL, eV) on gear of every rarity
// and one stack of every other catalog item.
func TestPricingMatchesClient(t *testing.T) {
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Market []struct {
			Item  item.Item `json:"item"`
			Tier  int       `json:"tier"`
			Floor int64     `json:"floor"`
			Ceil  int64     `json:"ceil"`
			Rare  bool      `json:"rare"`
			Cat   *string   `json:"cat"`
		} `json:"market"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Market) < 500 {
		t.Fatalf("expected the client's market vectors, got %d", len(v.Market))
	}
	r := rules(t)
	for i, c := range v.Market {
		if got := r.Tier(c.Item); got != c.Tier {
			t.Fatalf("%d %+v: tier %d, client %d", i, c.Item, got, c.Tier)
		}
		if got := r.Floor(c.Item); got != c.Floor {
			t.Fatalf("%d %+v: floor %d, client %d", i, c.Item, got, c.Floor)
		}
		if got := r.Ceiling(c.Item); got != c.Ceil {
			t.Fatalf("%d %+v: ceiling %d, client %d", i, c.Item, got, c.Ceil)
		}
		if got := r.Rare(c.Item); got != c.Rare {
			t.Fatalf("%d %+v: rare %v, client %v", i, c.Item, got, c.Rare)
		}
		want := ""
		if c.Cat != nil {
			want = *c.Cat
		}
		if got := r.Category(c.Item.Base); got != want {
			t.Fatalf("%d %s: category %q, client %q", i, c.Item.Base, got, want)
		}
	}
}

func TestPriceLimitsScaleWithTheStack(t *testing.T) {
	r := rules(t)
	one := item.Item{Base: "iron_ore", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}
	cases := []struct {
		name     string
		qty      int
		price    int64
		wantText string
	}{
		{"floor of one", 1, r.Floor(one), ""},
		{"free is refused", 1, 0, "Price must be between 1 and"},
		{"under the floor", 1, r.Floor(one) - 1, "Minimum price for this item:"},
		{"the floor scales with qty", 10, r.Floor(one)*10 - 1, "Minimum price for this item:"},
		{"the floor times qty", 10, r.Floor(one) * 10, ""},
		{"over the ceiling", 1, r.Ceiling(one) + 1, "Highest price for this item:"},
		{"the ceiling times qty", 10, r.Ceiling(one) * 10, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			it := one
			it.Qty = c.qty
			got := r.CheckPrice(it, c.price)
			if c.wantText == "" && got != "" || c.wantText != "" && (len(got) < len(c.wantText) || got[:len(c.wantText)] != c.wantText) {
				t.Fatalf("CheckPrice(x%d, %d) = %q, want %q", c.qty, c.price, got, c.wantText)
			}
		})
	}
	big := item.Item{Base: "iron_ore", Qty: 999}
	if hi := r.MaxPrice(big); hi != min(market.MaxPrice, r.Ceiling(big)*999) {
		t.Fatalf("max price is capped at %d, got %d", market.MaxPrice, hi)
	}
}

func TestTaxAndText(t *testing.T) {
	for _, c := range []struct{ price, tax int64 }{{0, 0}, {1, 0}, {4, 0}, {5, 1}, {99, 19}, {1000, 200}, {100_000_000, 20_000_000}} {
		if got := market.Tax(c.price); got != c.tax {
			t.Errorf("Tax(%d) = %d, want %d", c.price, got, c.tax)
		}
	}
	r := rules(t)
	if got := r.Label(item.Item{Base: "longsword", Up: 3, Qty: 2}); got != "+3 Longsword and Kite Shield ×2" {
		t.Fatalf("label %q", got)
	}
	if got := market.TrimText("  abc  "); got != "abc" {
		t.Fatalf("trim %q", got)
	}
	if got := market.TrimText(strings.Repeat("é", 60)); len([]rune(got)) != market.NameMax {
		t.Fatalf("search text is cut to %d characters", market.NameMax)
	}
	if market.ValidHours(13) || !market.ValidHours(48) || market.ValidSort("x") || !market.ValidSort("ending") {
		t.Fatal("hours and sorts")
	}
	if bases := r.Bases("", ""); bases != nil {
		t.Fatal("no filter means every base")
	}
	hp := r.Bases("HEALTH", "potion")
	if len(hp) == 0 {
		t.Fatalf("text and category narrow the catalog: %v", hp)
	}
	if none := r.Bases("zzzz", ""); none == nil || len(none) != 0 {
		t.Fatalf("no match is empty, not nil: %v", none)
	}
}
