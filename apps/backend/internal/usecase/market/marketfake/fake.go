// Package marketfake is an in-memory market store for tests of the usecase and the world: it keeps the same
// rules as the SQL (conditional updates, claims deleted once, one transaction commits or rolls back whole).
package marketfake

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
)

// State is everything the store holds.
type State struct {
	Listings []entities.Listing
	Claims   []entities.Claim
	Mail     []entities.Mail
	Saved    map[int64]entities.CharacterProgress // the last progress saved per character
	seq      int64
}

// Store is a marketuc.Store. Transact runs on a copy under one lock and keeps it only when the function
// succeeds, like a real rollback. FailSave makes SaveProgress fail; FailTransact makes Transact fail
// before running anything (the store is down).
type Store struct {
	mu           sync.Mutex
	st           State
	FailSave     bool
	FailSaveAt   int // fail only the Nth SaveProgress call (1-based) from now; 0 never
	FailTransact bool
	Gate         chan struct{} // when set, Transact waits for it to close first
	saveCalls    int
}

func New() *Store { return &Store{st: State{Saved: map[int64]entities.CharacterProgress{}}} }

// View copies the state for assertions.
func (s *Store) View() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clone(s.st)
}

func clone(st State) State {
	out := st
	out.Listings = slices.Clone(st.Listings)
	out.Claims = slices.Clone(st.Claims)
	out.Mail = slices.Clone(st.Mail)
	out.Saved = map[int64]entities.CharacterProgress{}
	for k, v := range st.Saved {
		out.Saved[k] = v
	}
	return out
}

// FailNextSave makes the nth SaveProgress call from now on fail (1: the next one).
func (s *Store) FailNextSave(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saveCalls, s.FailSaveAt = 0, n
}

func (s *Store) Transact(ctx context.Context, fn func(context.Context, marketuc.Repos) error) error {
	if s.Gate != nil {
		<-s.Gate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.FailTransact {
		return errors.New("store down")
	}
	tx := &repos{st: clone(s.st), s: s}
	tx.st.seq = s.st.seq
	if err := fn(ctx, tx); err != nil {
		return err
	}
	s.st = tx.st
	return nil
}

// Repositories is the pool: every call is its own one-statement transaction.
func (s *Store) Repositories() marketuc.Repos { return &pool{s: s} }

type pool struct{ s *Store }

func (p *pool) run(fn func(r marketuc.Repos) error) error {
	return p.s.Transact(context.Background(), func(_ context.Context, r marketuc.Repos) error { return fn(r) })
}

type repos struct {
	st State
	s  *Store
}

func (r *repos) next() int64 { r.st.seq++; return r.st.seq }

func (r *repos) InsertListing(_ context.Context, l entities.Listing, maxActive int) (entities.Listing, error) {
	n := 0
	for _, o := range r.st.Listings {
		if o.SellerID == l.SellerID && o.Status == "active" {
			n++
		}
	}
	if n >= maxActive {
		return l, fault.ErrConflict
	}
	l.ID, l.Status = r.next(), "active"
	r.st.Listings = append(r.st.Listings, l)
	return l, nil
}

func (r *repos) find(id int64) *entities.Listing {
	if i := slices.IndexFunc(r.st.Listings, func(l entities.Listing) bool { return l.ID == id }); i >= 0 {
		return &r.st.Listings[i]
	}
	return nil
}

func (r *repos) Listing(_ context.Context, id int64) (entities.Listing, error) {
	if l := r.find(id); l != nil {
		return *l, nil
	}
	return entities.Listing{}, fault.ErrNotFound
}

func (r *repos) SellListing(_ context.Context, id, buyer int64, buyerName string, price int64, at time.Time) (entities.Listing, error) {
	l := r.find(id)
	if l == nil || l.Status != "active" || l.Price != price || !l.ExpiresAt.After(at) || l.SellerID == buyer {
		return entities.Listing{}, fault.ErrNotFound
	}
	l.Status, l.BuyerID, l.BuyerName, l.ClosedAt = "sold", &buyer, buyerName, &at
	return *l, nil
}

func (r *repos) CancelListing(_ context.Context, id, seller int64, at time.Time) (entities.Listing, error) {
	l := r.find(id)
	if l == nil || l.Status != "active" || l.SellerID != seller {
		return entities.Listing{}, fault.ErrNotFound
	}
	l.Status, l.ClosedAt = "cancelled", &at
	return *l, nil
}

func (r *repos) ExpireListings(_ context.Context, at time.Time) (int, error) {
	n := 0
	for i := range r.st.Listings {
		l := &r.st.Listings[i]
		if l.Status == "active" && !l.ExpiresAt.After(at) {
			l.Status, l.ClosedAt = "expired", &at
			id := l.ID
			r.st.Claims = append(r.st.Claims, entities.Claim{ID: r.next(), CharacterID: l.SellerID, Item: l.Item, ListingID: &id, CreatedAt: at})
			n++
		}
	}
	return n, nil
}

func (r *repos) SearchListings(_ context.Context, f entities.ListingFilter) ([]entities.Listing, int, error) {
	var out []entities.Listing
	for _, l := range r.st.Listings {
		switch {
		case l.Status != "active" || !l.ExpiresAt.After(f.Now):
		case f.SellerID != 0 && l.SellerID != f.SellerID:
		case f.Bases != nil && !slices.Contains(f.Bases, l.Base):
		case int(l.Rar) < f.MinRar:
		default:
			out = append(out, l)
		}
	}
	slices.SortFunc(out, func(a, b entities.Listing) int {
		switch f.Sort {
		case "price_desc":
			return int(b.Price - a.Price)
		case "newest":
			return int(b.ID - a.ID)
		case "ending":
			return a.ExpiresAt.Compare(b.ExpiresAt)
		}
		if a.Price != b.Price {
			return int(a.Price - b.Price)
		}
		return int(a.ID - b.ID)
	})
	total := len(out)
	out = out[min(f.Offset, total):]
	return out[:min(f.Limit, len(out))], total, nil
}

func (r *repos) ListingEvents(_ context.Context, char int64, limit int) ([]entities.ListingEvent, error) {
	var out []entities.ListingEvent
	for _, l := range r.st.Listings {
		at := l.CreatedAt
		if l.ClosedAt != nil {
			at = *l.ClosedAt
		}
		switch {
		case l.SellerID == char:
			other := ""
			if l.Status == "sold" {
				other = l.BuyerName
			}
			out = append(out, entities.ListingEvent{ID: l.ID, Base: l.Base, Rar: l.Rar, Qty: l.Qty, Price: l.Price, Status: l.Status, Seller: true, Other: other, At: at})
		case l.BuyerID != nil && *l.BuyerID == char && l.Status == "sold":
			out = append(out, entities.ListingEvent{ID: l.ID, Base: l.Base, Rar: l.Rar, Qty: l.Qty, Price: l.Price, Status: l.Status, Other: l.SellerName, At: at})
		}
	}
	slices.SortFunc(out, func(a, b entities.ListingEvent) int { return b.At.Compare(a.At) })
	return out[:min(limit, len(out))], nil
}

func (r *repos) RecentSales(_ context.Context, base string, limit int) (int, float64, error) {
	var sold []entities.Listing
	for _, l := range r.st.Listings {
		if l.Base == base && l.Status == "sold" {
			sold = append(sold, l)
		}
	}
	slices.SortFunc(sold, func(a, b entities.Listing) int { return b.ClosedAt.Compare(*a.ClosedAt) })
	sold = sold[:min(limit, len(sold))]
	sum := 0.0
	for _, l := range sold {
		sum += float64(l.Price) / float64(l.Qty)
	}
	if len(sold) == 0 {
		return 0, 0, nil
	}
	return len(sold), sum / float64(len(sold)), nil
}

func (r *repos) TaxTotals(_ context.Context, pct int, since time.Time) (total, recent int64, err error) {
	for _, l := range r.st.Listings {
		if l.Status == "sold" {
			t := l.Price * int64(pct) / 100
			total += t
			if !l.ClosedAt.Before(since) {
				recent += t
			}
		}
	}
	return total, recent, nil
}

func (r *repos) AddClaim(_ context.Context, c entities.Claim) (entities.Claim, error) {
	c.ID = r.next()
	r.st.Claims = append(r.st.Claims, c)
	return c, nil
}

func (r *repos) Claims(_ context.Context, char int64) ([]entities.Claim, error) {
	out := []entities.Claim{}
	for _, c := range r.st.Claims {
		if c.CharacterID == char {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *repos) TakeClaims(_ context.Context, char int64, ids []int64) ([]entities.Claim, error) {
	out := []entities.Claim{}
	r.st.Claims = slices.DeleteFunc(r.st.Claims, func(c entities.Claim) bool {
		if c.CharacterID == char && slices.Contains(ids, c.ID) {
			out = append(out, c)
			return true
		}
		return false
	})
	return out, nil
}

func (r *repos) SendMail(_ context.Context, m entities.Mail) error {
	m.ID = r.next()
	r.st.Mail = append(r.st.Mail, m)
	return nil
}

func (r *repos) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	r.s.saveCalls++
	if r.s.FailSave || r.s.FailSaveAt != 0 && r.s.saveCalls == r.s.FailSaveAt {
		return errors.New("disk full")
	}
	r.st.Saved[id] = p
	return nil
}

// The pool's calls are single transactions on the same state.
func (p *pool) InsertListing(ctx context.Context, l entities.Listing, n int) (out entities.Listing, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.InsertListing(ctx, l, n); return })
	return
}
func (p *pool) Listing(ctx context.Context, id int64) (out entities.Listing, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.Listing(ctx, id); return })
	return
}
func (p *pool) SellListing(ctx context.Context, id, b int64, bn string, price int64, at time.Time) (out entities.Listing, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.SellListing(ctx, id, b, bn, price, at); return })
	return
}
func (p *pool) CancelListing(ctx context.Context, id, s int64, at time.Time) (out entities.Listing, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.CancelListing(ctx, id, s, at); return })
	return
}
func (p *pool) ExpireListings(ctx context.Context, at time.Time) (n int, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { n, e = r.ExpireListings(ctx, at); return })
	return
}
func (p *pool) SearchListings(ctx context.Context, f entities.ListingFilter) (out []entities.Listing, total int, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, total, e = r.SearchListings(ctx, f); return })
	return
}
func (p *pool) ListingEvents(ctx context.Context, c int64, n int) (out []entities.ListingEvent, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.ListingEvents(ctx, c, n); return })
	return
}
func (p *pool) RecentSales(ctx context.Context, base string, n int) (c int, avg float64, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { c, avg, e = r.RecentSales(ctx, base, n); return })
	return
}
func (p *pool) TaxTotals(ctx context.Context, pct int, since time.Time) (t, rc int64, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { t, rc, e = r.TaxTotals(ctx, pct, since); return })
	return
}
func (p *pool) AddClaim(ctx context.Context, c entities.Claim) (out entities.Claim, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.AddClaim(ctx, c); return })
	return
}
func (p *pool) Claims(ctx context.Context, c int64) (out []entities.Claim, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.Claims(ctx, c); return })
	return
}
func (p *pool) TakeClaims(ctx context.Context, c int64, ids []int64) (out []entities.Claim, err error) {
	err = p.run(func(r marketuc.Repos) (e error) { out, e = r.TakeClaims(ctx, c, ids); return })
	return
}
func (p *pool) SendMail(ctx context.Context, m entities.Mail) error {
	return p.run(func(r marketuc.Repos) error { return r.SendMail(ctx, m) })
}
func (p *pool) SaveProgress(ctx context.Context, id int64, pr entities.CharacterProgress, at time.Time) error {
	return p.run(func(r marketuc.Repos) error { return r.SaveProgress(ctx, id, pr, at) })
}
