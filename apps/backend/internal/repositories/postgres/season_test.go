package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/wire"
)

// Ladder scores (add and max), the ranking with the asker pinned, the season paid once by letter, and the
// territory holders, all through the real SQL.
func TestSeasonLaddersAndTerritories(t *testing.T) {
	db := freshDB(t)
	ctx, at := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	r := game.New(db)
	mk := func(user, name string) int64 {
		acc, err := account.New(db).CreateAccount(ctx, user, []byte("h"), at)
		if err != nil {
			t.Fatal(err)
		}
		c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: name, Job: "knight",
			Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a, b, c := mk("u1", "Ann"), mk("u2", "Bo"), mk("u3", "Cy")
	for _, s := range []struct {
		season, ladder string
		id, n          int64
		max            bool
	}{
		{"2026-11", "honor", a, 30, false}, {"2026-11", "honor", a, 20, false}, {"2026-11", "honor", b, 80, false},
		{"2026-11", "honor", c, 5, false}, {"2026-11", "rift", a, 12, true}, {"2026-11", "rift", a, 7, true},
		{"2026-10", "honor", c, 999, false},
	} {
		if err := r.LadderScore(ctx, s.season, s.ladder, s.id, s.n, s.max); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := r.LadderTop(ctx, "2026-11", "honor", c, 2)
	if err != nil || len(rows) != 3 || rows[0].ID != b || rows[0].V != 80 || rows[1].ID != a || rows[1].V != 50 ||
		rows[2].ID != c || rows[2].Rank != 3 || rows[2].Total != 3 || rows[0].Name != "Bo" {
		t.Fatalf("honor: best two and me: %+v %v", rows, err)
	}
	if rows, _ := r.LadderTop(ctx, "2026-11", "rift", 0, 10); len(rows) != 1 || rows[0].V != 12 {
		t.Fatalf("a max ladder keeps the best: %+v", rows)
	}

	uc, err := wire.Season(db)
	if err != nil {
		t.Fatal(err)
	}
	letter := func(ladder string, rank int) entities.Mail {
		return entities.Mail{FromName: "Season", Subject: ladder, Gold: int64(1000 / rank), Items: []byte(`[]`)}
	}
	n, err := uc.Close(ctx, "2026-11", []string{"honor", "rift"}, 2, letter)
	if err != nil || n != 3 {
		t.Fatalf("two on honor, one on rift: %d %v", n, err)
	}
	if n, err := uc.Close(ctx, "2026-11", []string{"honor", "rift"}, 2, letter); err != nil || n != 0 {
		t.Fatalf("a paid season sends nothing: %d %v", n, err)
	}
	if mail, _ := r.ListMail(ctx, b, 10); len(mail) != 1 || mail[0].Gold != 1000 || mail[0].FromID != nil || mail[0].Subject != "honor" {
		t.Fatalf("the winner's letter: %+v", mail)
	}
	if mail, _ := r.ListMail(ctx, c, 10); len(mail) != 0 {
		t.Fatal("third place gets nothing")
	}

	gid := int64(7)
	if _, err := db.Exec(ctx, `INSERT INTO game.guilds (id, name, tag, created_at) VALUES ($1, 'Owls', 'OWL', $2)`, gid, at); err != nil {
		t.Fatal(err)
	}
	for _, tr := range []entities.Territory{{Zone: "x_frostveil", GuildID: gid, Since: 5, Streak: 1}, {Zone: "x_frostveil", GuildID: gid, Since: 5, Streak: 2}} {
		if err := r.SaveTerritory(ctx, tr); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := r.Territories(ctx); err != nil || len(list) != 1 || list[0].Streak != 2 || list[0].GuildID != gid {
		t.Fatalf("territories: %+v %v", list, err)
	}
	if _, err := db.Exec(ctx, `DELETE FROM game.guilds WHERE id = $1`, gid); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.Territories(ctx); len(list) != 0 {
		t.Fatal("a disbanded guild loses its territory")
	}
}
