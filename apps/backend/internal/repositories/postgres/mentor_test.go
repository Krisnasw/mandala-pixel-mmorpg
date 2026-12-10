package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/mentor"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/wire"
)

// The mentor tables and the usecase on them: a bond made through the real SQL survives, and the SQL itself
// keeps two apprentices per mentor and one mentor per apprentice.
func TestMentorBondsAndPoints(t *testing.T) {
	db := freshDB(t)
	ctx, at := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	r := game.New(db)
	mk := func(user, name string, level int) int64 {
		acc, err := account.New(db).CreateAccount(ctx, user, []byte("h"), at)
		if err != nil {
			t.Fatal(err)
		}
		c, err := r.CreateCharacter(ctx, entities.Character{AccountID: acc.ID, UUID: uuid.New(), Name: name, Job: "knight",
			Stage: 1, Appearance: []byte(`{}`), Level: 1, CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `UPDATE game.characters SET level = $2 WHERE id = $1`, c.ID, level); err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	m1, a1, a2, a3 := mk("u1", "Mara", 100), mk("u2", "Pip", 10), mk("u3", "Quill", 40), mk("u4", "Rue", 50)

	// SQL guards: a mentor's third apprentice and an apprentice's second mentor are not bonded.
	m2 := mk("u5", "Orin", 120)
	for _, a := range []int64{a1, a2, a3} {
		if ok, err := r.AddMentorRequest(ctx, m1, a, a, at); !ok || err != nil {
			t.Fatalf("request: %v %v", ok, err)
		}
	}
	if ok, _ := r.AddMentorRequest(ctx, m1, a1, a1, at); ok {
		t.Fatal("a pair has one row")
	}
	for i, a := range []int64{a1, a2, a3} {
		ok, err := r.BondMentor(ctx, m1, a, 2)
		if err != nil || ok != (i < 2) {
			t.Fatalf("bond %d: %v %v", i, ok, err)
		}
	}
	if _, err := r.AddMentorRequest(ctx, m2, a1, a1, at); err != nil {
		t.Fatal(err)
	}
	if ok, _ := r.BondMentor(ctx, m2, a1, 2); ok {
		t.Fatal("one mentor at a time")
	}

	links, err := r.MentorLinks(ctx, a1)
	if err != nil || len(links) != 2 || links[0].ID != m1 || !links[0].Mentor || !links[0].Accepted || links[1].Accepted {
		t.Fatalf("apprentice side: %+v %v", links, err)
	}
	links, _ = r.MentorLinks(ctx, m1)
	if len(links) != 3 || links[0].Mentor || links[0].Name != "Pip" && links[0].Name != "Quill" && links[0].Name != "Rue" {
		t.Fatalf("mentor side: %+v", links)
	}

	// Points: earned counts only gains, spending needs enough.
	if err := r.AddMentorStats(ctx, m1, 6, 1); err != nil {
		t.Fatal(err)
	}
	if err := r.SpendMentorPoints(ctx, m1, 7, false); !errors.Is(err, fault.ErrConflict) {
		t.Fatalf("overspend: %v", err)
	}
	if err := r.SpendMentorPoints(ctx, m1, 5, true); err != nil {
		t.Fatal(err)
	}
	if s, _ := r.MentorStats(ctx, m1); s.Points != 1 || s.Earned != 6 || s.Graduates != 1 || !s.Sage {
		t.Fatalf("stats: %+v", s)
	}
	if s, err := r.MentorStats(ctx, a1); err != nil || s != (entities.MentorStats{}) {
		t.Fatalf("a character with none: %+v %v", s, err)
	}

	// The usecase on the real store: Pip levels to 70 and graduates; ending a bond sets the wait.
	uc, err := wire.Mentor(db)
	if err != nil {
		t.Fatal(err)
	}
	evs, err := uc.Levelled(ctx, a1, 59, 70)
	if err != nil || len(evs) != 2 || !evs[1].Graduated {
		t.Fatalf("levelled: %+v %v", evs, err)
	}
	if s, _ := r.MentorStats(ctx, m1); s.Points != 1+mentor.MilestonePoints+mentor.GraduatePoints || s.Graduates != 2 {
		t.Fatalf("after graduating: %+v", s)
	}
	if links, _ := r.MentorLinks(ctx, a1); len(links) != 1 { // m2's pending request is all that is left
		t.Fatalf("graduated: %+v", links)
	}
	e, err := uc.Remove(ctx, m1, a2)
	if err != nil || !e.Bond || !e.Waiting {
		t.Fatalf("end: %+v %v", e, err)
	}
	if s, _ := r.MentorStats(ctx, a2); s.CooldownUntil <= time.Now().UnixMilli() {
		t.Fatalf("the wait: %+v", s)
	}
}
