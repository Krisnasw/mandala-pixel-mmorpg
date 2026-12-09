package mail

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// memRepos is an in-memory Repos; failSave makes SaveProgress fail to test atomicity.
type memRepos struct {
	mail     []entities.Mail
	saved    map[int64]entities.CharacterProgress
	failSave bool
}

func (m *memRepos) SendMail(_ context.Context, l entities.Mail) error {
	l.ID = int64(len(m.mail) + 1)
	m.mail = append(m.mail, l)
	return nil
}

func (m *memRepos) ClaimMail(_ context.Context, to, id int64) (entities.Mail, error) {
	for i := range m.mail {
		if l := &m.mail[i]; l.ID == id && l.ToID == to && !l.Claimed {
			l.Claimed = true
			return *l, nil
		}
	}
	return entities.Mail{}, fault.ErrNotFound
}

func (m *memRepos) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	if m.failSave {
		return errors.New("disk full")
	}
	m.saved[id] = p
	return nil
}

// memStore runs Transact on a copy and keeps it only on success, like a real rollback.
type memStore struct{ r *memRepos }

func (s *memStore) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	cp := &memRepos{mail: append([]entities.Mail(nil), s.r.mail...), saved: map[int64]entities.CharacterProgress{},
		failSave: s.r.failSave}
	for k, v := range s.r.saved {
		cp.saved[k] = v
	}
	if err := fn(ctx, cp); err != nil {
		return err
	}
	s.r.mail, s.r.saved = cp.mail, cp.saved
	return nil
}

func newUC() (*UseCase, *memRepos) {
	r := &memRepos{saved: map[int64]entities.CharacterProgress{}}
	return New(&memStore{r}, func() time.Time { return time.Unix(0, 0) }), r
}

func TestSendStoresLetterAndSenderTogether(t *testing.T) {
	from := int64(1)
	letter := entities.Mail{ToID: 2, FromID: &from, Subject: "hi", Gold: 95}
	cases := []struct {
		name     string
		m        entities.Mail
		failSave bool
		wantErr  bool
		wantMail int
	}{
		{"both saved", letter, false, false, 1},
		{"a failed save drops the letter", letter, true, true, 0},
		{"no sender", entities.Mail{ToID: 2, Subject: "hi"}, false, true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			uc, r := newUC()
			r.failSave = c.failSave
			err := uc.Send(context.Background(), c.m, entities.CharacterProgress{Gold: 850})
			if (err != nil) != c.wantErr || len(r.mail) != c.wantMail {
				t.Fatalf("err %v, %d letters", err, len(r.mail))
			}
			if _, saved := r.saved[1]; saved != (c.wantMail == 1) {
				t.Fatal("the sender is saved exactly when the letter is")
			}
		})
	}
}

func TestClaimMarksAndSavesTogether(t *testing.T) {
	ctx := context.Background()
	uc, r := newUC()
	from := int64(1)
	_ = r.SendMail(ctx, entities.Mail{ToID: 2, FromID: &from, Gold: 95})

	r.failSave = true
	if err := uc.Claim(ctx, 2, 1, entities.CharacterProgress{Gold: 95}); err == nil || r.mail[0].Claimed {
		t.Fatal("a failed save leaves the letter unclaimed")
	}
	r.failSave = false
	if err := uc.Claim(ctx, 2, 1, entities.CharacterProgress{Gold: 95}); err != nil || !r.mail[0].Claimed ||
		r.saved[2].Gold != 95 {
		t.Fatalf("claimed and saved: %v", err)
	}
	if err := uc.Claim(ctx, 2, 1, entities.CharacterProgress{Gold: 190}); !errors.Is(err, fault.ErrNotFound) ||
		r.saved[2].Gold != 95 {
		t.Fatal("a second claim is refused and saves nothing")
	}
}
