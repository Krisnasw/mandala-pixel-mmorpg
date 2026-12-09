package bank

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// memRepos is an in-memory Repos; failBank makes saving the bank fail.
type memRepos struct {
	gold     map[int64]int64 // carried
	banked   map[int64]int64
	failBank bool
}

func (m *memRepos) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	m.gold[id] = p.Gold
	return nil
}
func (m *memRepos) SaveBank(_ context.Context, id int64, b entities.Bank) error {
	if m.failBank {
		return errors.New("disk full")
	}
	m.banked[id] = b.Gold
	return nil
}

// memStore runs Transact on a copy and keeps it only on success, like a real rollback.
type memStore struct{ r *memRepos }

func (s *memStore) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	cp := &memRepos{gold: map[int64]int64{}, banked: map[int64]int64{}, failBank: s.r.failBank}
	for k, v := range s.r.gold {
		cp.gold[k] = v
	}
	for k, v := range s.r.banked {
		cp.banked[k] = v
	}
	if err := fn(ctx, cp); err != nil {
		return err
	}
	*s.r = *cp
	return nil
}

func TestCommitIsAllOrNothing(t *testing.T) {
	move := Change{ID: 1, Progress: entities.CharacterProgress{Gold: 600}, Bank: entities.Bank{Gold: 400}}
	cases := []struct {
		name     string
		change   Change
		failBank bool
		wantErr  bool
		carried  int64
		banked   int64
	}{
		{"bag and bank are saved together", move, false, false, 600, 400},
		{"a failed bank write rolls the bag back", move, true, true, 1000, 0},
		{"an empty change is refused", Change{}, false, true, 1000, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &memRepos{gold: map[int64]int64{1: 1000}, banked: map[int64]int64{}, failBank: c.failBank}
			err := New(&memStore{r}, time.Now).Commit(context.Background(), c.change)
			if (err != nil) != c.wantErr || r.gold[1] != c.carried || r.banked[1] != c.banked {
				t.Fatalf("err %v, carried %d, banked %d", err, r.gold[1], r.banked[1])
			}
		})
	}
}
