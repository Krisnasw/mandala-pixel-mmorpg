package postgres_test

import (
	"context"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
)

func TestSettings(t *testing.T) {
	r := game.New(freshDB(t))
	ctx := context.Background()
	if v, err := r.Setting(ctx, "world_events"); v != "" || err != nil {
		t.Fatalf("unset: %q %v", v, err)
	}
	for _, v := range []string{"off", "on"} {
		if err := r.SetSetting(ctx, "world_events", v); err != nil {
			t.Fatal(err)
		}
		if got, _ := r.Setting(ctx, "world_events"); got != v {
			t.Fatalf("got %q want %q", got, v)
		}
	}
}
