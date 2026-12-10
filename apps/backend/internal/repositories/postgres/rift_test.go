package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
)

// The Endless Rift ladder keeps each character's best climb of a week; the Daily Rift board holds one run
// per character per day, and its top letters are sent once.
func TestRiftScores(t *testing.T) {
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
	a, b, c, d := mk("u1", "Ana"), mk("u2", "Bo"), mk("u3", "Cy"), mk("u4", "Di")

	for _, s := range []struct {
		id          int64
		floor, secs int
	}{{a, 10, 300}, {a, 8, 100}, {a, 10, 250}, {a, 10, 400}, {b, 12, 500}, {c, 10, 250}} {
		if err := r.RiftRecord(ctx, 2900, s.id, s.floor, s.secs, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.RiftRecord(ctx, 2899, d, 99, 1, 1); err != nil {
		t.Fatal(err)
	}
	rows, err := r.RiftTop(ctx, 2900, 20)
	if err != nil || len(rows) != 3 {
		t.Fatalf("top: %+v %v", rows, err)
	}
	if rows[0].ID != b || rows[0].V != 12 || rows[1].ID != a || rows[1].V != 10 || rows[1].Secs != 250 || rows[1].Party != 2 || rows[2].ID != c {
		t.Fatalf("best floor wins, then the faster, a worse run never replaces a better: %+v", rows)
	}
	if rows, _ := r.RiftTop(ctx, 2900, 1); len(rows) != 1 || rows[0].Rank != 1 {
		t.Fatalf("limit: %+v", rows)
	}

	for _, s := range []struct {
		id          int64
		waves, secs int
	}{{a, 5, 100}, {b, 9, 300}, {c, 9, 200}, {d, 1, 50}, {a, 15, 10}} {
		if err := r.DriftRecord(ctx, 20000, s.id, s.waves, s.secs); err != nil {
			t.Fatal(err)
		}
	}
	board, err := r.DriftBoard(ctx, 20000, d, 2)
	if err != nil || len(board) != 3 || board[0].ID != c || board[1].ID != b || board[2].ID != d || board[2].Rank != 4 {
		t.Fatalf("board with me pinned: %+v %v", board, err)
	}
	golds, items := []int64{5000, 3000, 2000}, []string{`[{"base":"upgrade_stone","qty":8}]`, `[]`, `[]`}
	for range 2 {
		n, err := r.DriftReward(ctx, 20000, "Daily Rift: rank %s", "Well run.", golds, items)
		if err != nil {
			t.Fatal(err)
		}
		if n != 0 && n != 3 {
			t.Fatalf("rewarded %d", n)
		}
	}
	mail, err := r.ListMail(ctx, c, 10)
	if err != nil || len(mail) != 1 || mail[0].Gold != 5000 || mail[0].Subject != "Daily Rift: rank 1" || string(mail[0].Items) == "[]" {
		t.Fatalf("rank 1 got its letter once: %+v %v", mail, err)
	}
	if mail, _ := r.ListMail(ctx, a, 10); len(mail) != 1 || mail[0].Gold != 2000 {
		t.Fatalf("rank 3 (5 waves): %+v", mail)
	}
	if mail, _ := r.ListMail(ctx, d, 10); len(mail) != 0 {
		t.Fatalf("outside the top three: %+v", mail)
	}
}
