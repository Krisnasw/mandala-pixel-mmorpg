package trade

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// memRepos is an in-memory Repos; failFor makes saving that character fail.
type memRepos struct {
	saved   map[int64]entities.CharacterProgress
	failFor int64
}

func (m *memRepos) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	if id == m.failFor {
		return errors.New("disk full")
	}
	m.saved[id] = p
	return nil
}

// memStore runs Transact on a copy and keeps it only on success, like a real rollback.
type memStore struct{ r *memRepos }

func (s *memStore) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	cp := &memRepos{saved: maps.Clone(s.r.saved), failFor: s.r.failFor}
	if err := fn(ctx, cp); err != nil {
		return err
	}
	s.r.saved = cp.saved
	return nil
}

func TestSettleSavesBothOrNeither(t *testing.T) {
	a := Side{ID: 1, Progress: entities.CharacterProgress{Gold: 905}}
	b := Side{ID: 2, Progress: entities.CharacterProgress{Gold: 0}}
	cases := []struct {
		name    string
		a, b    Side
		failFor int64
		want    int
	}{
		{"both saved", a, b, 0, 2},
		{"the second save fails, the first is rolled back", a, b, 2, 0},
		{"a trade with yourself", a, a, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &memRepos{saved: map[int64]entities.CharacterProgress{}, failFor: c.failFor}
			uc := New(&memStore{r}, func() time.Time { return time.Unix(0, 0) })
			err := uc.Settle(context.Background(), c.a, c.b)
			if (err == nil) != (c.want == 2) || len(r.saved) != c.want {
				t.Fatalf("err %v, %d saved", err, len(r.saved))
			}
		})
	}
}
