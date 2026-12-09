package market

import (
	"context"
	"fmt"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
)

// Search runs the query for char and returns the page with the character's claims. The query is
// normalised first (see Query.Normalize); the page is the one actually run.
func (uc *UseCase) Search(ctx context.Context, char int64, q Query) (Page, error) {
	if err := uc.sweep(ctx); err != nil {
		return Page{}, err
	}
	q = q.Normalize()
	f := entities.ListingFilter{MinRar: q.MinRar, Sort: q.Sort, Limit: domain.PageSize, Offset: q.Page * domain.PageSize, Now: uc.now()}
	if q.Mine {
		f.SellerID = char
	} else {
		f.Bases = uc.rules.Bases(q.Text, q.Cat)
	}
	repos := uc.store.Repositories()
	rows, total, err := repos.SearchListings(ctx, f)
	if err != nil {
		return Page{}, err
	}
	page := Page{List: make([]Listing, 0, len(rows)), Total: total, Page: q.Page}
	for _, r := range rows {
		v, err := listingView(r, char)
		if err != nil {
			return Page{}, err
		}
		page.List = append(page.List, v)
	}
	claims, err := repos.Claims(ctx, char)
	if err != nil {
		return Page{}, fmt.Errorf("claims: %w", err)
	}
	for _, c := range claims {
		page.Claims.Gold += c.Gold
		if len(c.Item) > 0 {
			page.Claims.Items++
		}
	}
	return page, nil
}
