package postgres_test

import (
	"context"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
)

// checkLeaderboards runs against the character saved by TestCharactersAndProgress: a level 3 knight with 42 exp,
// 7 gold, 140 honour, rating 1037, mining 3 and the warlord path, alone in its database.
func checkLeaderboards(t *testing.T, r *game.Repository, id int64) {
	t.Helper()
	ctx := context.Background()
	cases := []struct {
		cat, f string
		v, v2  int64
		none   bool
	}{
		{"level", "all", 3, 42, false}, {"level", "knight", 3, 42, false}, {"level", "mage", 0, 0, true},
		{"stage", "knight", 1, 3, false}, {"pvp", "", 1037, 0, false}, {"honor", "", 140, 0, false},
		{"wealth", "", 7, 0, false}, {"life", "mining", 3, 9, false}, {"life", "fishing", 0, 0, true},
	}
	for _, c := range cases {
		rows, err := r.Ranks(ctx, c.cat, c.f, id, 10)
		if err != nil {
			t.Fatalf("%s/%s: %v", c.cat, c.f, err)
		}
		if c.none {
			if len(rows) != 0 {
				t.Fatalf("%s/%s: %+v", c.cat, c.f, rows)
			}
			continue
		}
		if len(rows) != 1 || rows[0].ID != id || rows[0].Rank != 1 || rows[0].Total != 1 || rows[0].V != c.v || rows[0].V2 != c.v2 {
			t.Fatalf("%s/%s: %+v", c.cat, c.f, rows)
		}
	}
	// the asker is returned even beyond the limit
	if rows, err := r.Ranks(ctx, "level", "all", id, 0); err != nil || len(rows) != 1 {
		t.Fatalf("me beyond the limit: %v %v", rows, err)
	}
	for _, bad := range [][2]string{{"gold; DROP TABLE x", ""}, {"level", "x' OR '1'='1"}, {"stage", "all"}, {"life", "cooking"}, {"power", ""}} {
		if _, err := r.Ranks(ctx, bad[0], bad[1], id, 10); err == nil {
			t.Fatalf("%v must be refused", bad)
		}
	}
	card, err := r.RankCard(ctx, id)
	if err != nil || card.Name != "Tess" || card.Path != "warlord" || card.Level != 3 || card.Guild != "" {
		t.Fatalf("card: %+v %v", card, err)
	}
	if _, err := r.RankCard(ctx, id+1000); err == nil {
		t.Fatal("no such character")
	}
}
