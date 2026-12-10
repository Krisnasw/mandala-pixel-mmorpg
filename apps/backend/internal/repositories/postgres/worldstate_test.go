package postgres_test

import (
	"context"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
)

// Saved parties, runs and the world event round-trip as JSON, per kind; a second save replaces the first; delete drops it.
func TestWorldState(t *testing.T) {
	db := freshDB(t)
	ctx := context.Background()
	r := game.New(db)
	for _, s := range []struct {
		kind string
		id   int64
		data string
	}{{"party", 1, `{"leader":7}`}, {"party", 2, `{"leader":8}`}, {"run", 1, `{"stage":2}`}, {"wevent", 1, `{"at":5}`}} {
		if err := r.SaveState(ctx, s.kind, s.id, []byte(s.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SaveState(ctx, "party", 1, []byte(`{"leader":9}`)); err != nil {
		t.Fatal(err)
	}
	ps, err := r.LoadState(ctx, "party")
	if err != nil || len(ps) != 2 || ps[0].ID != 1 || string(ps[0].Data) != `{"leader": 9}` {
		t.Fatalf("parties: %+v %v", ps, err)
	}
	if err := r.DeleteState(ctx, "party", 2); err != nil {
		t.Fatal(err)
	}
	ps, _ = r.LoadState(ctx, "party")
	rs, _ := r.LoadState(ctx, "run")
	if len(ps) != 1 || len(rs) != 1 || rs[0].ID != 1 {
		t.Fatalf("after delete: %+v %+v", ps, rs)
	}
}
