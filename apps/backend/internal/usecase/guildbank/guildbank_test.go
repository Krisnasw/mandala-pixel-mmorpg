package guildbank

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

type memRepos struct {
	gold    map[int64]int64
	bank    int64
	tier    int
	logs    int
	failLog bool
}

func (m *memRepos) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	m.gold[id] = p.Gold
	return nil
}
func (m *memRepos) AddGuildBank(_ context.Context, _, d int64) error { m.bank += d; return nil }
func (m *memRepos) SaveGuildEconomy(_ context.Context, g entities.Guild) error {
	m.tier = g.Tier
	return nil
}
func (m *memRepos) AddGuildLog(context.Context, entities.GuildLog, int) error {
	if m.failLog {
		return errors.New("disk full")
	}
	m.logs++
	return nil
}

// memStore runs Transact on a copy and keeps it only on success, like a real rollback.
type memStore struct{ r *memRepos }

func (s *memStore) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	cp := *s.r
	cp.gold = map[int64]int64{}
	for k, v := range s.r.gold {
		cp.gold[k] = v
	}
	if err := fn(ctx, &cp); err != nil {
		return err
	}
	*s.r = cp
	return nil
}

func TestCommitIsAllOrNothing(t *testing.T) {
	deposit := Change{Progress: &Side{ID: 1, Progress: entities.CharacterProgress{Gold: 400}}, GuildID: 7, Bank: 600, Log: "x deposited 600 gold."}
	cases := []struct {
		name    string
		change  Change
		failLog bool
		wantErr bool
		gold    int64
		bank    int64
	}{
		{"a deposit saves the gold and the bank together", deposit, false, false, 400, 600},
		{"a failed log line rolls the gold and the bank back", deposit, true, true, 1000, 0},
		{"a build spends the bank and sets the tier", Change{GuildID: 7, Bank: -100, Eco: &entities.Guild{ID: 7, Tier: 2}}, false, false, 1000, -100},
		{"an empty change is refused", Change{}, false, true, 1000, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &memRepos{gold: map[int64]int64{1: 1000}, failLog: c.failLog}
			err := New(&memStore{r}, time.Now).Commit(context.Background(), c.change)
			if (err != nil) != c.wantErr || r.gold[1] != c.gold || r.bank != c.bank {
				t.Fatalf("err %v, gold %d, bank %d", err, r.gold[1], r.bank)
			}
		})
	}
}
