package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
)

func TestModerationState(t *testing.T) {
	ctx := context.Background()
	db := freshDB(t)
	r := account.New(db)
	a, _ := r.CreateAccount(ctx, "Alice", []byte("h"), now)
	if a.Role != "player" || a.Banned || a.Muted || a.Frozen {
		t.Fatalf("a new account is an ordinary player: %+v", a)
	}
	if ok, err := r.SetRole(ctx, "alice", "admin"); err != nil || !ok {
		t.Fatalf("set role: %v %v", ok, err)
	}
	if ok, _ := r.SetRole(ctx, "nobody", "admin"); ok {
		t.Fatal("no such account")
	}
	if _, err := r.SetRole(ctx, "alice", "root"); err == nil {
		t.Fatal("the role is checked by the database")
	}
	if err := r.SetStanding(ctx, a.ID, true, true, false); err != nil {
		t.Fatal(err)
	}
	if err := r.CreateSession(ctx, "tok", a.ID, now); err != nil {
		t.Fatal(err)
	}
	got, _ := r.AccountByID(ctx, a.ID)
	if got.Role != "admin" || !got.Banned || !got.Muted || got.Frozen {
		t.Fatalf("flags: %+v", got)
	}
	if err := r.DeleteAccountSessions(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SessionAccountID(ctx, "tok"); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("a ban ends every session")
	}
	for _, op := range []string{"mute", "kick"} {
		if err := r.AddModLog(ctx, entities.ModLog{ActorID: a.ID, Actor: "Alice", Op: op, Target: "Bob", CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if rows, err := r.ModLog(ctx, 10); err != nil || len(rows) != 2 || rows[0].Op != "kick" {
		t.Fatalf("log newest first: %+v %v", rows, err)
	}
	if _, err := r.AccountByID(ctx, 999); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("unknown id")
	}
}

func TestDeletedCharacterCanBeRestored(t *testing.T) {
	ctx := context.Background()
	db := freshDB(t)
	acc, _ := account.New(db).CreateAccount(ctx, "bob", []byte("h"), now)
	r := game.New(db)
	c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: "Tess", Job: "knight",
		Stage: 1, Appearance: []byte(`{"weapon":0}`), Level: 1, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SaveProgress(ctx, c.ID, entities.CharacterProgress{Level: 9, Exp: 5, Gold: 321, Zone: "eldoria",
		Inventory: []byte(`[{"uid":"a","base":"hp_potion","qty":3}]`)}, now); err != nil {
		t.Fatal(err)
	}
	if id, err := r.CharacterAccount(ctx, "TESS"); err != nil || id != acc.ID {
		t.Fatalf("owner: %v %v", id, err)
	}
	if err := r.DeleteCharacter(ctx, acc.ID+1, c.ID); err != nil { // someone else's: nothing deleted, nothing archived
		t.Fatal(err)
	}
	if _, err := r.RestoreCharacter(ctx, "Tess"); !errors.Is(err, fault.ErrNotFound) {
		t.Fatalf("nothing archived yet: %v", err)
	}
	if err := r.DeleteCharacter(ctx, acc.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CharacterAccount(ctx, "Tess"); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("deleted")
	}
	// A new character may take the name meanwhile; the restore then says so and keeps the archive.
	n, _ := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: "Tess", Job: "mage",
		Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: now})
	if _, err := r.RestoreCharacter(ctx, "tess"); !errors.Is(err, fault.ErrConflict) {
		t.Fatalf("name taken: %v", err)
	}
	if err := r.DeleteCharacter(ctx, acc.ID, n.ID); err != nil {
		t.Fatal(err)
	}
	id, err := r.RestoreCharacter(ctx, "tess") // the newest archive of the name comes back first
	if err != nil || id != acc.ID {
		t.Fatalf("restore: %v %v", id, err)
	}
	if _, err := r.RestoreCharacter(ctx, "tess"); !errors.Is(err, fault.ErrConflict) && !errors.Is(err, fault.ErrNotFound) {
		t.Fatalf("the older archive cannot take the name: %v", err)
	}
	back, err := r.Character(ctx, acc.ID, n.ID)
	if err != nil || back.Job != "mage" {
		t.Fatalf("the newest deletion returns with its id and data: %+v %v", back, err)
	}
}
