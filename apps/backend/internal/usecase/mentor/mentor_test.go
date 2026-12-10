package mentor

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// memRepos is the mentor tables in memory. Transact runs on the same data: these tests are about the rules.
type memRepos struct {
	chars    map[int64]entities.MentorChar
	links    []link
	stats    map[int64]*entities.MentorStats
	saved    map[int64]entities.CharacterProgress
	failSave bool
}

type link struct {
	mentor, apprentice, askedBy int64
	accepted                    bool
}

func (m *memRepos) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	return fn(ctx, m)
}

func (m *memRepos) MentorChar(_ context.Context, id int64) (entities.MentorChar, error) {
	c, ok := m.chars[id]
	if !ok {
		return c, fault.ErrNotFound
	}
	return c, nil
}

func (m *memRepos) MentorCharByName(_ context.Context, name string) (entities.MentorChar, error) {
	for _, c := range m.chars {
		if strings.EqualFold(c.Name, name) {
			return c, nil
		}
	}
	return entities.MentorChar{}, fault.ErrNotFound
}

func (m *memRepos) MentorLinks(_ context.Context, id int64) ([]entities.MentorLink, error) {
	out := []entities.MentorLink{}
	for _, l := range m.links {
		switch id {
		case l.mentor:
			c := m.chars[l.apprentice]
			out = append(out, entities.MentorLink{ID: c.ID, Name: c.Name, Level: c.Level, Incoming: l.askedBy == c.ID, Accepted: l.accepted})
		case l.apprentice:
			c := m.chars[l.mentor]
			out = append(out, entities.MentorLink{ID: c.ID, Name: c.Name, Level: c.Level, Mentor: true, Incoming: l.askedBy == c.ID, Accepted: l.accepted})
		}
	}
	return out, nil
}

func (m *memRepos) AddMentorRequest(_ context.Context, mentor, apprentice, askedBy int64, _ time.Time) (bool, error) {
	for _, l := range m.links {
		if l.mentor == mentor && l.apprentice == apprentice {
			return false, nil
		}
	}
	m.links = append(m.links, link{mentor, apprentice, askedBy, false})
	return true, nil
}

func (m *memRepos) BondMentor(_ context.Context, mentor, apprentice int64, slots int) (bool, error) {
	n := 0
	for _, l := range m.links {
		if l.accepted && l.mentor == mentor {
			n++
		}
		if l.accepted && l.apprentice == apprentice {
			return false, nil
		}
	}
	if n >= slots {
		return false, nil
	}
	found, kept := false, m.links[:0]
	for _, l := range m.links {
		if l.mentor == mentor && l.apprentice == apprentice && !l.accepted {
			l.accepted, found = true, true
		}
		if l.accepted || l.apprentice != apprentice {
			kept = append(kept, l)
		}
	}
	m.links = kept
	return found, nil
}

func (m *memRepos) DropMentorLink(_ context.Context, a, b int64) (found, accepted bool, err error) {
	kept := m.links[:0]
	for _, l := range m.links {
		if l.mentor == a && l.apprentice == b || l.mentor == b && l.apprentice == a {
			found, accepted = true, l.accepted
			continue
		}
		kept = append(kept, l)
	}
	m.links = kept
	return found, accepted, nil
}

func (m *memRepos) st(id int64) *entities.MentorStats {
	if m.stats[id] == nil {
		m.stats[id] = &entities.MentorStats{}
	}
	return m.stats[id]
}

func (m *memRepos) MentorStats(_ context.Context, id int64) (entities.MentorStats, error) {
	return *m.st(id), nil
}

func (m *memRepos) AddMentorStats(_ context.Context, id int64, points, grads int) error {
	s := m.st(id)
	s.Points, s.Earned, s.Graduates = s.Points+points, s.Earned+points, s.Graduates+grads
	return nil
}

func (m *memRepos) SetMentorCooldown(_ context.Context, id, until int64) error {
	m.st(id).CooldownUntil = until
	return nil
}

func (m *memRepos) SpendMentorPoints(_ context.Context, id int64, cost int, sage bool) error {
	s := m.st(id)
	if s.Points < cost {
		return fault.ErrConflict
	}
	s.Points -= cost
	s.Sage = s.Sage || sage
	return nil
}

func (m *memRepos) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	if m.failSave {
		return errors.New("disk full")
	}
	m.saved[id] = p
	return nil
}

var t0 = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)

// fixture: mentors 1 and 2 (level 100, 120, accounts 1 and 2), apprentices 3, 4, 5 (levels 10, 40, 69; accounts 3, 4, 5),
// a level 80 character 6 (neither), and 7 who shares account 1 with the first mentor.
func fixture() (*UseCase, *memRepos, *time.Time) {
	m := &memRepos{chars: map[int64]entities.MentorChar{}, stats: map[int64]*entities.MentorStats{}, saved: map[int64]entities.CharacterProgress{}}
	for _, c := range []entities.MentorChar{{ID: 1, AccountID: 1, Name: "Mara", Level: 100, Job: "knight"}, {ID: 2, AccountID: 2, Name: "Orin", Level: 120, Job: "mage"}, {ID: 3, AccountID: 3, Name: "Pip", Level: 10, Job: "ranger"},
		{ID: 4, AccountID: 4, Name: "Quill", Level: 40, Job: "mage"}, {ID: 5, AccountID: 5, Name: "Rue", Level: 69, Job: "cleric"}, {ID: 6, AccountID: 6, Name: "Sol", Level: 80, Job: "knight"}, {ID: 7, AccountID: 1, Name: "Twin", Level: 5, Job: "knight"}} {
		m.chars[c.ID] = c
	}
	now := t0
	return New(m, func() time.Time { return now }), m, &now
}

func TestAskRefusals(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		me   int64
		ask  string
		want string
	}{
		{"nobody", 1, "Ghost", "No such player"},
		{"yourself", 1, "mara", "You cannot be your own mentor"},
		{"own account", 1, "Twin", "You cannot mentor a character of your own account"},
		{"two mentors", 1, "Orin", "A mentor must be level 100 or higher and the apprentice level 69 or lower"},
		{"mid level", 3, "Sol", "A mentor must be level 100 or higher and the apprentice level 69 or lower"},
		{"two apprentices", 3, "Quill", "A mentor must be level 100 or higher and the apprentice level 69 or lower"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			uc, _, _ := fixture()
			if _, err := uc.Ask(ctx, c.me, c.ask); err == nil || err.Error() != c.want {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestBondLifecycle(t *testing.T) {
	ctx := context.Background()
	uc, m, now := fixture()

	// An apprentice asks, the mentor accepts.
	a, err := uc.Ask(ctx, 3, "Mara")
	if err != nil || a.AsMentor || a.Bonded || len(m.links) != 1 {
		t.Fatalf("ask: %+v %v", a, err)
	}
	if _, err := uc.Ask(ctx, 3, "Mara"); !errors.Is(err, ErrAsked) {
		t.Fatalf("asking twice: %v", err)
	}
	if _, err := uc.Accept(ctx, 3, 1); !errors.Is(err, ErrNotListed) {
		t.Fatalf("the asker cannot accept their own request: %v", err)
	}
	b, err := uc.Accept(ctx, 1, 3)
	if err != nil || !b.Bonded || !b.AsMentor {
		t.Fatalf("accept: %+v %v", b, err)
	}
	mentor, apprentice := b.Pair()
	if mentor.ID != 1 || apprentice.ID != 3 {
		t.Fatalf("pair: %v %v", mentor, apprentice)
	}

	// An apprentice has one mentor; a mentor two apprentices.
	if _, err := uc.Ask(ctx, 3, "Orin"); err == nil || err.Error() != "You already have a mentor" {
		t.Fatalf("second mentor: %v", err)
	}
	if _, err := uc.Ask(ctx, 2, "Pip"); err == nil || err.Error() != "The apprentice already has a mentor" {
		t.Fatalf("offering to a bonded apprentice: %v", err)
	}
	if _, err := uc.Ask(ctx, 1, "Quill"); err != nil { // the mentor offers
		t.Fatal(err)
	}
	if _, err := uc.Accept(ctx, 4, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Ask(ctx, 1, "Rue"); err == nil || err.Error() != "You already guide 2 apprentices" {
		t.Fatalf("a third apprentice: %v", err)
	}
	if _, err := uc.Ask(ctx, 5, "Mara"); err == nil || err.Error() != "The mentor already guides 2 apprentices" {
		t.Fatalf("asking a full mentor: %v", err)
	}

	// Ending a bond early makes the apprentice wait a day.
	e, err := uc.Remove(ctx, 1, 3)
	if err != nil || !e.Bond || !e.Waiting {
		t.Fatalf("end: %+v %v", e, err)
	}
	if _, err := uc.Ask(ctx, 3, "Orin"); err == nil || err.Error() != "You must wait before taking a new mentor" {
		t.Fatalf("waiting: %v", err)
	}
	if _, err := uc.Ask(ctx, 2, "Pip"); err == nil || err.Error() != "The apprentice must wait before taking a new mentor" {
		t.Fatalf("offering to a waiting apprentice: %v", err)
	}
	*now = now.Add(24 * time.Hour)
	if _, err := uc.Ask(ctx, 3, "Orin"); err != nil {
		t.Fatalf("after the wait: %v", err)
	}
	if _, err := uc.Remove(ctx, 3, 2); err != nil { // cancel
		t.Fatal(err)
	}
	if _, err := uc.Remove(ctx, 3, 2); !errors.Is(err, ErrNotListed) {
		t.Fatalf("removing nothing: %v", err)
	}
}

func TestAnswerWithAnAsk(t *testing.T) {
	ctx := context.Background()
	uc, _, _ := fixture()
	if _, err := uc.Ask(ctx, 1, "Pip"); err != nil {
		t.Fatal(err)
	}
	a, err := uc.Ask(ctx, 3, "Mara") // they asked first: this accepts
	if err != nil || !a.Bonded {
		t.Fatalf("%+v %v", a, err)
	}
	v, _ := uc.List(ctx, 3)
	if len(v.Links) != 1 || !v.Links[0].Accepted || !v.Links[0].Mentor {
		t.Fatalf("list: %+v", v.Links)
	}
}

func TestAcceptingDropsOtherRequests(t *testing.T) {
	ctx := context.Background()
	uc, m, _ := fixture()
	_, _ = uc.Ask(ctx, 1, "Pip")
	_, _ = uc.Ask(ctx, 2, "Pip")
	if _, err := uc.Accept(ctx, 3, 1); err != nil {
		t.Fatal(err)
	}
	if len(m.links) != 1 {
		t.Fatalf("the other offer is dropped: %v", m.links)
	}
}

func TestMilestonesAndGraduation(t *testing.T) {
	ctx := context.Background()
	uc, m, _ := fixture()
	if evs, err := uc.Levelled(ctx, 3, 10, 30); err != nil || len(evs) != 0 {
		t.Fatalf("no mentor, no points: %v %v", evs, err)
	}
	_, _ = uc.Ask(ctx, 3, "Mara")
	_, _ = uc.Accept(ctx, 1, 3)

	evs, err := uc.Levelled(ctx, 3, 18, 41) // passes 20, 30, 40
	if err != nil || len(evs) != 3 || evs[0].Level != 20 || evs[2].Level != 40 || m.st(1).Points != 3*MilestonePoints {
		t.Fatalf("milestones: %+v %v %+v", evs, err, m.st(1))
	}
	if evs, _ := uc.Levelled(ctx, 3, 41, 42); len(evs) != 0 {
		t.Fatal("only every 10th level pays")
	}
	evs, err = uc.Levelled(ctx, 3, 59, 71) // 60, then graduation at 70
	if err != nil || len(evs) != 2 || !evs[1].Graduated || evs[1].Level != GraduateLevel {
		t.Fatalf("graduation: %+v %v", evs, err)
	}
	if s := m.st(1); s.Points != 3+1+GraduatePoints || s.Earned != s.Points || s.Graduates != 1 {
		t.Fatalf("stats: %+v", s)
	}
	if len(m.links) != 0 {
		t.Fatal("graduating ends the bond")
	}
	if m.st(3).CooldownUntil != 0 {
		t.Fatal("graduating is not an early end")
	}
	if evs, _ := uc.Levelled(ctx, 3, 70, 80); len(evs) != 0 {
		t.Fatal("nothing after graduation")
	}
}

func TestBuySpendsPointsWithTheBag(t *testing.T) {
	ctx := context.Background()
	uc, m, _ := fixture()
	_ = m.AddMentorStats(ctx, 1, 6, 0)
	if err := uc.Buy(ctx, 1, 7, false, entities.CharacterProgress{Gold: 1}); !errors.Is(err, ErrPoints) || len(m.saved) != 0 {
		t.Fatalf("short: %v", err)
	}
	if err := uc.Buy(ctx, 1, 6, true, entities.CharacterProgress{Gold: 9}); err != nil {
		t.Fatal(err)
	}
	if s := m.st(1); s.Points != 0 || !s.Sage || s.Earned != 6 || m.saved[1].Gold != 9 {
		t.Fatalf("%+v %+v", s, m.saved)
	}
}
