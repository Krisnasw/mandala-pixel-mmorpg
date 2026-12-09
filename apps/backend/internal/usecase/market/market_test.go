package market

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// memRepos is an in-memory Repos; failSale makes recording the sale fail.
type memRepos struct {
	progress map[int64]int64 // gold
	auctions map[int64]bool
	claims   map[int64]int64 // gold
	sales    int
	failSale bool
}

func (m *memRepos) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	m.progress[id] = p.Gold
	return nil
}
func (m *memRepos) LoadMarket(context.Context, int) ([]entities.Auction, []entities.AuctionClaim, []entities.AuctionSale, error) {
	return nil, nil, nil, nil
}
func (m *memRepos) SaveAuction(_ context.Context, a entities.Auction) error {
	m.auctions[a.ID] = true
	return nil
}
func (m *memRepos) DeleteAuction(_ context.Context, id int64) error {
	delete(m.auctions, id)
	return nil
}
func (m *memRepos) SaveClaim(_ context.Context, c entities.AuctionClaim) error {
	m.claims[c.CharacterID] = c.Gold
	return nil
}
func (m *memRepos) AddSale(context.Context, entities.AuctionSale) error {
	if m.failSale {
		return errors.New("disk full")
	}
	m.sales++
	return nil
}

// memStore runs Transact on a copy and keeps it only on success, like a real rollback.
type memStore struct{ r *memRepos }

func (s *memStore) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	cp := &memRepos{progress: maps.Clone(s.r.progress), auctions: maps.Clone(s.r.auctions),
		claims: maps.Clone(s.r.claims), sales: s.r.sales, failSale: s.r.failSale}
	if err := fn(ctx, cp); err != nil {
		return err
	}
	*s.r = *cp
	return nil
}

func TestCommitIsAllOrNothing(t *testing.T) {
	buy := Change{Progress: []Side{{ID: 2, Progress: entities.CharacterProgress{Gold: 700}}}, Delete: 9,
		Claims: []entities.AuctionClaim{{CharacterID: 1, Gold: 240}}, Sale: &entities.AuctionSale{Price: 300}}
	cases := []struct {
		name     string
		change   Change
		failSale bool
		wantErr  bool
		listed   bool // listing 9 still stored
		gold     int64
	}{
		{"a sale saves the buyer, ends the listing, pays the seller", buy, false, false, false, 700},
		{"a failed sale record rolls everything back", buy, true, true, true, 1000},
		{"an empty change is refused", Change{}, false, true, true, 1000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &memRepos{progress: map[int64]int64{2: 1000}, auctions: map[int64]bool{9: true},
				claims: map[int64]int64{}, failSale: c.failSale}
			uc := New(&memStore{r}, time.Now)
			err := uc.Commit(context.Background(), c.change)
			if (err != nil) != c.wantErr || r.auctions[9] != c.listed || r.progress[2] != c.gold {
				t.Fatalf("err %v, listed %v, gold %d", err, r.auctions[9], r.progress[2])
			}
			if !c.wantErr && (r.claims[1] != 240 || r.sales != 1) {
				t.Fatal("the seller's claim and the sale are stored")
			}
		})
	}
}
