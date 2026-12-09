package market_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market/marketfake"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

const (
	ann = int64(1) // sells
	ben = int64(2) // buys
)

func setup(t *testing.T) (*marketuc.UseCase, *marketfake.Store, *clock, *gamedata.Data) {
	t.Helper()
	gd, err := gamedata.Load(data.GameJSON)
	if err != nil {
		t.Fatal(err)
	}
	st, c := marketfake.New(), &clock{time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	return marketuc.New(st, gd.Market, c.now), st, c, gd
}

func ore(qty int) item.Item {
	return item.Item{UID: "bag-1", Base: "iron_ore", Ilvl: 1, Aff: []item.Affix{}, Qty: qty}
}

func prog(gold int64) entities.CharacterProgress {
	return entities.CharacterProgress{Level: 1, Gold: gold, Zone: "eldoria", Stage: 1}
}

// list lists qty iron ore for price as Ann and returns the listing.
func list(t *testing.T, uc *marketuc.UseCase, qty int, price int64) marketuc.Listing {
	t.Helper()
	l, err := uc.List(context.Background(), marketuc.ListInput{Seller: ann, SellerName: "Ann", Item: ore(qty), Price: price, Hours: 24, Progress: prog(10)})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestListValidatesAndSavesTogether(t *testing.T) {
	uc, st, c, gd := setup(t)
	floor := gd.Market.Floor(ore(1))
	bound := ore(1)
	bound.Bd = 1
	cases := []struct {
		name    string
		it      item.Item
		price   int64
		hours   int
		failing bool
		want    string // text of the refusal, "" for a listing
	}{
		{"ok", ore(3), floor * 3, 24, false, ""},
		{"under the minimum", ore(3), floor*3 - 1, 24, false, "Minimum price for this item: "},
		{"free", ore(1), 0, 24, false, "Price must be between 1 and"},
		{"over the highest", ore(1), gd.Market.Ceiling(ore(1)) + 1, 24, false, "Highest price for this item: "},
		{"bound", bound, floor, 24, false, "Bound items cannot be sold"},
		{"hours", ore(1), floor, 7, false, "Listings last 12, 24 or 48 hours"},
		{"unknown item", item.Item{Base: "nope", Qty: 1}, 5, 24, false, "Item not found in your bag"},
		{"a failed save rolls the listing back", ore(1), floor, 24, true, "disk full"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(st.View().Listings)
			st.FailSave = tc.failing
			defer func() { st.FailSave = false }()
			l, err := uc.List(context.Background(), marketuc.ListInput{Seller: ann, SellerName: "Ann", Item: tc.it, Price: tc.price, Hours: tc.hours, Progress: prog(77)})
			v := st.View()
			if tc.want == "" {
				if err != nil || len(v.Listings) != before+1 || v.Saved[ann].Gold != 77 {
					t.Fatalf("listed and saved the seller: %v, %d listings, saved %+v", err, len(v.Listings), v.Saved[ann])
				}
				if !l.Mine || l.Item.Qty != 3 || !l.Expires.Equal(c.t.Add(24*time.Hour)) {
					t.Fatalf("view %+v", l)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(v.Listings) != before {
				t.Fatalf("want refusal %q, got %v (%d listings)", tc.want, err, len(v.Listings))
			}
		})
	}
}

func TestListLimitIsTwenty(t *testing.T) {
	uc, st, _, gd := setup(t)
	floor := gd.Market.Floor(ore(1))
	for i := 0; i < 20; i++ {
		list(t, uc, 1, floor)
	}
	_, err := uc.List(context.Background(), marketuc.ListInput{Seller: ann, SellerName: "Ann", Item: ore(1), Price: floor, Hours: 12, Progress: prog(1)})
	if !errors.Is(err, fault.ErrConflict) || err.Error() != "You can have at most 20 listings" {
		t.Fatalf("the 21st listing is refused: %v", err)
	}
	if len(st.View().Listings) != 20 {
		t.Fatal("and not stored")
	}
}

func TestBuyMovesMoneyAndItemInOneTransaction(t *testing.T) {
	uc, st, c, _ := setup(t)
	ctx := context.Background()
	l := list(t, uc, 5, 1000)
	buy := func(price int64, p entities.CharacterProgress) (marketuc.Sale, error) {
		return uc.Buy(ctx, marketuc.BuyInput{Buyer: ben, BuyerName: "Ben", ListingID: l.ID, Price: price, Progress: p})
	}

	for _, tc := range []struct {
		name string
		do   func() error
	}{
		{"price changed", func() error { _, err := buy(999, prog(1)); return err }},
		{"own listing", func() error {
			_, err := uc.Buy(ctx, marketuc.BuyInput{Buyer: ann, BuyerName: "Ann", ListingID: l.ID, Price: 1000, Progress: prog(1)})
			return err
		}},
		{"unknown listing", func() error {
			_, err := uc.Buy(ctx, marketuc.BuyInput{Buyer: ben, BuyerName: "Ben", ListingID: 999, Price: 1000, Progress: prog(1)})
			return err
		}},
	} {
		if err := tc.do(); err == nil || err.Error() != "That listing is no longer available" {
			t.Fatalf("%s: %v", tc.name, err)
		}
	}
	if _, ok := st.View().Saved[ben]; ok || len(st.View().Claims) != 0 {
		t.Fatal("refused purchases save and queue nothing")
	}

	st.FailSave = true
	if _, err := buy(1000, prog(5)); err == nil {
		t.Fatal("a failed save fails the purchase")
	}
	st.FailSave = false
	if v := st.View(); v.Listings[0].Status != "active" || len(v.Claims) != 0 || len(v.Mail) != 0 {
		t.Fatalf("and rolls the sale back whole: %+v", v)
	}

	sale, err := buy(1000, prog(5))
	if err != nil {
		t.Fatal(err)
	}
	v := st.View()
	if sale.Tax != 200 || sale.Net != 800 || sale.Item.Qty != 5 || sale.Claim.Item == nil {
		t.Fatalf("sale %+v", sale)
	}
	if v.Listings[0].Status != "sold" || *v.Listings[0].BuyerID != ben || v.Saved[ben].Gold != 5 {
		t.Fatalf("sold to Ben, who is saved with the price paid: %+v", v)
	}
	var sellerGold, buyerItems int
	for _, cl := range v.Claims {
		switch {
		case cl.CharacterID == ann && cl.Gold == 800 && len(cl.Item) == 0:
			sellerGold++
		case cl.CharacterID == ben && cl.Gold == 0 && len(cl.Item) > 0:
			buyerItems++
		}
	}
	if sellerGold != 1 || buyerItems != 1 || len(v.Claims) != 2 {
		t.Fatalf("the seller's 800 and Ben's item wait as claims: %+v", v.Claims)
	}
	m := v.Mail[0]
	if m.ToID != ann || m.FromName != "Auction House" || m.Subject != "Sold: Iron Ore ×5" ||
		m.Body != "Ben bought your Iron Ore ×5 for 1000 gold. Market tax (20%): 200 gold. You receive 800 gold: collect it at any banker." {
		t.Fatalf("letter %+v", m)
	}
	if _, err := buy(1000, prog(0)); err == nil || err.Error() != "That listing is no longer available" {
		t.Fatalf("a listing sells once: %v", err)
	}
	// An expired listing cannot be bought even before the sweep closes it.
	l2 := list(t, uc, 1, 500)
	c.t = c.t.Add(25 * time.Hour)
	if _, err := uc.Buy(ctx, marketuc.BuyInput{Buyer: ben, BuyerName: "Ben", ListingID: l2.ID, Price: 500, Progress: prog(0)}); err == nil {
		t.Fatal("an expired listing is gone")
	}
}

func TestCancelGivesTheItemBackAsAClaim(t *testing.T) {
	uc, st, _, _ := setup(t)
	ctx := context.Background()
	l := list(t, uc, 2, 400)
	if _, err := uc.Cancel(ctx, ben, l.ID); err == nil || err.Error() != "Unknown listing" {
		t.Fatalf("only the seller cancels: %v", err)
	}
	if _, err := uc.Cancel(ctx, ann, 999); err == nil || err.Error() != "Unknown listing" {
		t.Fatalf("no such listing: %v", err)
	}
	c, err := uc.Cancel(ctx, ann, l.ID)
	if err != nil || c.Item == nil || c.Item.Qty != 2 || c.Item.Base != "iron_ore" {
		t.Fatalf("cancel: %+v %v", c, err)
	}
	if v := st.View(); v.Listings[0].Status != "cancelled" || len(v.Claims) != 1 || v.Claims[0].CharacterID != ann {
		t.Fatalf("closed, and the item waits for Ann: %+v", v)
	}
	if _, err := uc.Cancel(ctx, ann, l.ID); err == nil || err.Error() != "That listing is no longer available" {
		t.Fatalf("a closed listing: %v", err)
	}
}

func TestCollectDeletesClaimsAndSavesOnce(t *testing.T) {
	uc, st, _, _ := setup(t)
	ctx := context.Background()
	l := list(t, uc, 1, 600)
	if _, err := uc.Buy(ctx, marketuc.BuyInput{Buyer: ben, BuyerName: "Ben", ListingID: l.ID, Price: 600, Progress: prog(0)}); err != nil {
		t.Fatal(err)
	}
	claims, err := uc.Claims(ctx, ann)
	if err != nil || len(claims) != 1 || claims[0].Gold != 480 {
		t.Fatalf("Ann's claims: %+v %v", claims, err)
	}
	ids := []int64{claims[0].ID}

	st.FailSave = true
	if err := uc.Collect(ctx, marketuc.CollectInput{Char: ann, IDs: ids, Progress: prog(490)}); err == nil || len(st.View().Claims) != 2 {
		t.Fatalf("a failed save keeps the claims: %v", err)
	}
	st.FailSave = false
	if err := uc.Collect(ctx, marketuc.CollectInput{Char: ben, IDs: ids, Progress: prog(1)}); err == nil {
		t.Fatal("nobody collects another's claims")
	}
	if err := uc.Collect(ctx, marketuc.CollectInput{Char: ann, IDs: ids, Progress: prog(490)}); err != nil || st.View().Saved[ann].Gold != 490 {
		t.Fatalf("collected and saved: %v", err)
	}
	err = uc.Collect(ctx, marketuc.CollectInput{Char: ann, IDs: ids, Progress: prog(970)})
	if !errors.Is(err, fault.ErrConflict) || st.View().Saved[ann].Gold != 490 {
		t.Fatalf("a claim pays once: %v", err)
	}
	if err := uc.Collect(ctx, marketuc.CollectInput{Char: ann, Progress: prog(1)}); err == nil {
		t.Fatal("nothing to collect")
	}
}

func TestExpiredListingsBecomeClaims(t *testing.T) {
	uc, st, c, _ := setup(t)
	ctx := context.Background()
	list(t, uc, 4, 800)
	if cl, _ := uc.Claims(ctx, ann); len(cl) != 0 {
		t.Fatal("still on sale")
	}
	c.t = c.t.Add(24*time.Hour + time.Second)
	page, err := uc.Search(ctx, ben, marketuc.DefaultQuery)
	if err != nil || page.Total != 0 {
		t.Fatalf("an ended listing is not offered: %+v %v", page, err)
	}
	cl, err := uc.Claims(ctx, ann)
	if err != nil || len(cl) != 1 || cl[0].Item == nil || cl[0].Item.Qty != 4 {
		t.Fatalf("its item is Ann's to collect: %+v %v", cl, err)
	}
	if n, _ := uc.Sweep(ctx); n != 0 || len(st.View().Claims) != 1 {
		t.Fatal("a listing expires once")
	}
	h, _ := uc.History(ctx, ann)
	if len(h) != 1 || h[0].Status != "expired" || !h[0].Sold {
		t.Fatalf("history: %+v", h)
	}
}

func TestSearchFiltersSortsAndPages(t *testing.T) {
	uc, _, c, gd := setup(t)
	ctx := context.Background()
	floor := gd.Market.Floor(ore(1))
	for i := 0; i < 35; i++ {
		c.t = c.t.Add(time.Second)
		seller := 100 + int64(i%3) // a seller holds at most 20 listings
		if _, err := uc.List(ctx, marketuc.ListInput{Seller: seller, SellerName: "Seller", Item: ore(1), Price: floor + int64(i), Hours: 24, Progress: prog(1)}); err != nil {
			t.Fatal(err)
		}
	}
	potion := item.Item{UID: "p", Base: "hp_potion", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}
	if _, err := uc.List(ctx, marketuc.ListInput{Seller: ben, SellerName: "Ben", Item: potion, Price: gd.Market.Floor(potion) + 3, Hours: 48, Progress: prog(1)}); err != nil {
		t.Fatal(err)
	}
	page, _ := uc.Search(ctx, ben, marketuc.Query{Sort: "price_asc"})
	if page.Total != 36 || len(page.List) != 30 || page.List[0].Price != gd.Market.Floor(potion)+3 && page.List[0].Price != floor {
		t.Fatalf("page 0: %d total, %d rows", page.Total, len(page.List))
	}
	if page2, _ := uc.Search(ctx, ben, marketuc.Query{Sort: "price_asc", Page: 1}); len(page2.List) != 6 || page2.Page != 1 {
		t.Fatalf("page 1: %d rows", len(page2.List))
	}
	cases := []struct {
		name string
		q    marketuc.Query
		want int
		mine int
	}{
		{"text is a case-insensitive substring of the name", marketuc.Query{Text: "IRON ore"}, 30, 0},
		{"text and category", marketuc.Query{Text: "health", Cat: "potion"}, 1, 1},
		{"category only", marketuc.Query{Cat: "material"}, 30, 0},
		{"no match", marketuc.Query{Text: "zzz"}, 0, 0},
		{"rarity", marketuc.Query{MinRar: 1}, 0, 0},
		{"mine", marketuc.Query{Mine: true}, 1, 1},
		{"a bad sort falls back", marketuc.Query{Sort: "bogus"}, 30, -1},
	}
	for _, tc := range cases {
		page, err := uc.Search(ctx, ben, tc.q)
		mine := 0
		for _, l := range page.List {
			if l.Mine {
				mine++
			}
		}
		if err != nil || len(page.List) != tc.want || (tc.mine >= 0 && mine != tc.mine) {
			t.Errorf("%s: %d rows (%d mine), want %d (%d): %v", tc.name, len(page.List), mine, tc.want, tc.mine, err)
		}
	}
	desc, _ := uc.Search(ctx, ben, marketuc.Query{Cat: "material", Sort: "price_desc"})
	if desc.List[0].Price != floor+34 {
		t.Fatalf("price_desc starts at the dearest: %d", desc.List[0].Price)
	}
	newest, _ := uc.Search(ctx, ben, marketuc.Query{Cat: "material", Sort: "newest"})
	if newest.List[0].Price != floor+34 {
		t.Fatalf("newest first: %d", newest.List[0].Price)
	}
	ending, _ := uc.Search(ctx, ben, marketuc.Query{Sort: "ending"})
	if ending.List[0].Seller != "Seller" || ending.List[0].Item.UID == "" || ending.List[0].Price != floor {
		t.Fatalf("ending first: %+v", ending.List[0])
	}
	long := strings.Repeat("a", 60)
	if got := (marketuc.Query{Text: long}).Normalize().Text; got != long[:40] {
		t.Fatal("search text is cut to 40 characters")
	}
}

func TestFairStatsAndHistory(t *testing.T) {
	uc, st, c, gd := setup(t)
	ctx := context.Background()
	floor := gd.Market.Floor(ore(1))
	f, err := uc.Fair(ctx, ore(10))
	if err != nil || f.N != 0 || f.Fair != 3*floor || f.Floor != floor || f.Ceiling != gd.Market.Ceiling(ore(1)) || f.Rare {
		t.Fatalf("no sales: fair is 3x the floor, per unit: %+v %v", f, err)
	}
	for i, price := range []int64{floor * 2 * 2, floor * 4 * 2} { // 2 ore each time: floor*2 and floor*4 per unit
		c.t = c.t.Add(time.Minute)
		l, err := uc.List(ctx, marketuc.ListInput{Seller: ann, SellerName: "Ann", Item: ore(2), Price: price, Hours: 12, Progress: prog(1)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := uc.Buy(ctx, marketuc.BuyInput{Buyer: ben, BuyerName: "Ben", ListingID: l.ID, Price: price, Progress: prog(0)}); err != nil {
			t.Fatalf("sale %d: %v", i, err)
		}
	}
	f, _ = uc.Fair(ctx, ore(1))
	if f.N != 2 || f.Avg != floor*3 || f.Fair != floor*3 {
		t.Fatalf("fair is the average sale per unit: %+v", f)
	}
	s, _ := uc.Stats(ctx)
	if want := (floor*4*20/100 + floor*8*20/100); s.Total != want || s.Week != want {
		t.Fatalf("tax collected: %+v want %d", s, want)
	}
	c.t = c.t.Add(8 * 24 * time.Hour)
	if s, _ := uc.Stats(ctx); s.Week != 0 || s.Total == 0 {
		t.Fatalf("the week window moves: %+v", s)
	}
	seller, _ := uc.History(ctx, ann)
	buyer, _ := uc.History(ctx, ben)
	if len(seller) != 2 || !seller[0].Sold || seller[0].Status != "sold" || seller[0].Other != "Ben" || seller[0].Qty != 2 {
		t.Fatalf("seller rows: %+v", seller)
	}
	if len(buyer) != 2 || buyer[0].Sold || buyer[0].Other != "Ann" || buyer[0].Price != floor*8 {
		t.Fatalf("buyer rows: %+v", buyer)
	}
	_ = st
}

func TestRefundPutsItBackAsClaims(t *testing.T) {
	uc, st, _, _ := setup(t)
	ctx := context.Background()
	if err := uc.Refund(ctx, ann, 250, []item.Item{ore(3), ore(1)}); err != nil {
		t.Fatal(err)
	}
	cl, _ := uc.Claims(ctx, ann)
	gold, items := int64(0), 0
	for _, c := range cl {
		gold += c.Gold
		if c.Item != nil {
			items++
		}
	}
	if gold != 250 || items != 2 || len(st.View().Claims) != 3 {
		t.Fatalf("claims: %+v", cl)
	}
}
