package gamedata

import (
	"encoding/json"
	"math"
	"strings"
)

// MentorLine is one line of the mentor shop (the client's _re): its cost in Mentor Points and either an item
// to buy or a title to unlock.
type MentorLine struct {
	ID    string
	Name  string
	Cost  int
	Base  string // the item bought, with Qty of it; empty for a title
	Qty   int
	Title string // the journal title unlocked instead
}

func (l *MentorLine) UnmarshalJSON(b []byte) error {
	var v struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Cost  int    `json:"cost"`
		Item  []any  `json:"item"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	l.ID, l.Name, l.Cost, l.Title = v.ID, v.Name, v.Cost, v.Title
	if len(v.Item) == 2 {
		l.Base, _ = v.Item[0].(string)
		n, _ := v.Item[1].(float64)
		l.Qty = int(n)
	}
	return nil
}

// Mentor is the mentor shop's data.
type Mentor struct {
	Shop []MentorLine `json:"shop"`
}

// Line is the shop line with this id, or nil.
func (m *Mentor) Line(id string) *MentorLine {
	for i := range m.Shop {
		if m.Shop[i].ID == id {
			return &m.Shop[i]
		}
	}
	return nil
}

// FactionLine is the client's [base, price, minRank, units] faction shop entry.
type FactionLine struct {
	Base    string
	Price   int64
	MinRank int
	Units   int // the pack size the price is for
}

func (l *FactionLine) UnmarshalJSON(b []byte) error {
	var v []any
	if err := json.Unmarshal(b, &v); err != nil || len(v) < 3 {
		return err
	}
	l.Base, _ = v[0].(string)
	f := func(i int) int {
		if i >= len(v) {
			return 0
		}
		n, _ := v[i].(float64)
		return int(n)
	}
	l.Price, l.MinRank, l.Units = int64(f(1)), f(2), f(3)
	return nil
}

// FactionTier is one purchase of a shop line: the reputation tier it needs, the quantity and its price.
type FactionTier struct {
	I, Rank, Qty int
	Price        int64
}

// FactionShops is the faction shop data: each faction's own region and the town shops of every zone, plus the
// quantity tables of the client's _q.
type FactionShops struct {
	Factions []struct {
		ID     string        `json:"id"`
		Region string        `json:"region"`
		Shop   []FactionLine `json:"shop"`
	} `json:"factions"`
	Zones map[string]struct {
		Faction string        `json:"faction"`
		Shop    []FactionLine `json:"shop"`
	} `json:"zones"`
	Tiers       map[int]int     `json:"tiers"`       // Dce: units per reputation tier for plain goods
	ScrollTiers []int           `json:"scrollTiers"` // Ice: multipliers for scrolls
	Gifts       map[int][][]any `json:"gifts"`       // Sq: items given on first reaching a reputation tier, [base, qty]
}

// Tiers mirrors the client's _q: the purchases a line offers from its minimum rank up, scrolls by their
// multiplier table and everything else by the per-rank units. ranks is how many reputation tiers exist.
func (f *FactionShops) TiersOf(l FactionLine, ranks int) []FactionTier {
	var out []FactionTier
	start := max(1, l.MinRank)
	scroll := strings.HasPrefix(l.Base, "scroll_")
	for rank := start; rank < ranks; rank++ {
		i := rank - start
		if scroll {
			if i >= len(f.ScrollTiers) {
				break
			}
			m := f.ScrollTiers[i]
			out = append(out, FactionTier{I: i, Rank: rank, Qty: max(1, l.Units) * m, Price: l.Price * int64(m)})
			continue
		}
		u := f.Tiers[rank]
		if u == 0 {
			break
		}
		out = append(out, FactionTier{I: i, Rank: rank, Qty: u,
			Price: int64(math.Round(float64(l.Price) / float64(max(1, l.Units)) * float64(u)))})
	}
	return out
}
