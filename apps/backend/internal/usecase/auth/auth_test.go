package auth

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// memRepos is an in-memory Repos; failSession makes CreateSession fail to test atomicity.
type memRepos struct {
	accounts    map[string]entities.Account
	sessions    map[string]int64
	settings    map[int64]json.RawMessage
	failSession bool
}

func newMem() *memRepos {
	return &memRepos{accounts: map[string]entities.Account{}, sessions: map[string]int64{}, settings: map[int64]json.RawMessage{}}
}

func (m *memRepos) CreateAccount(_ context.Context, u string, h []byte, at time.Time) (entities.Account, error) {
	if _, ok := m.accounts[strings.ToLower(u)]; ok {
		return entities.Account{}, fault.Conflict("Username taken")
	}
	a := entities.Account{ID: int64(len(m.accounts) + 1), Username: u, PasswordHash: h, CreatedAt: at}
	m.accounts[strings.ToLower(u)] = a
	return a, nil
}

func (m *memRepos) AccountByUsername(_ context.Context, u string) (entities.Account, error) {
	a, ok := m.accounts[strings.ToLower(u)]
	if !ok {
		return a, fault.ErrNotFound
	}
	return a, nil
}

func (m *memRepos) AccountSettings(_ context.Context, id int64) (json.RawMessage, error) {
	return m.settings[id], nil
}

func (m *memRepos) SaveAccountSettings(_ context.Context, id int64, v json.RawMessage) error {
	m.settings[id] = v
	return nil
}

func (m *memRepos) CreateSession(_ context.Context, h string, id int64, _ time.Time) error {
	if m.failSession {
		return errors.New("disk full")
	}
	m.sessions[h] = id
	return nil
}

func (m *memRepos) SessionAccountID(_ context.Context, h string) (int64, error) {
	id, ok := m.sessions[h]
	if !ok {
		return 0, fault.ErrNotFound
	}
	return id, nil
}

func (m *memRepos) DeleteSession(_ context.Context, h string) error {
	delete(m.sessions, h)
	return nil
}

// memStore runs Transact on a copy and keeps it only on success, like a real rollback.
type memStore struct{ r *memRepos }

func (s *memStore) Repositories() Repos { return s.r }

func (s *memStore) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	cp := &memRepos{accounts: map[string]entities.Account{}, sessions: map[string]int64{}, settings: s.r.settings,
		failSession: s.r.failSession}
	for k, v := range s.r.accounts {
		cp.accounts[k] = v
	}
	for k, v := range s.r.sessions {
		cp.sessions[k] = v
	}
	if err := fn(ctx, cp); err != nil {
		return err
	}
	s.r.accounts, s.r.sessions = cp.accounts, cp.sessions
	return nil
}

type plainHasher struct{ compares int }

func (h *plainHasher) Hash(pw string) ([]byte, error) { return []byte("h:" + pw), nil }
func (h *plainHasher) Compare(hash []byte, pw string) bool {
	h.compares++
	return string(hash) == "h:"+pw
}
func (h *plainHasher) Dummy() []byte { return []byte("h:\x00") }

func newUC() (*UseCase, *memRepos, *plainHasher) {
	r, h := newMem(), &plainHasher{}
	return New(&memStore{r}, h, func() time.Time { return time.Unix(0, 0) }), r, h
}

func TestRegisterValidation(t *testing.T) {
	cases := []struct {
		name, user, pw string
	}{
		{"short username", "ab", "secret1"},
		{"bad characters", "a b c", "secret1"},
		{"short password", "alice", "123"},
		{"long password", "alice", strings.Repeat("x", 73)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			uc, _, _ := newUC()
			_, err := uc.Register(context.Background(), RegisterInput{Username: c.user, Password: c.pw})
			var ve *fault.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("want validation error, got %v", err)
			}
		})
	}
}

func TestRegisterLoginAuthenticateLogout(t *testing.T) {
	ctx := context.Background()
	uc, _, _ := newUC()
	tok, err := uc.Register(ctx, RegisterInput{Username: " Alice ", Password: "secret1"})
	if err != nil || tok == "" {
		t.Fatalf("register: %q %v", tok, err)
	}
	if _, err := uc.Register(ctx, RegisterInput{Username: "alice", Password: "secret1"}); !errors.Is(err, fault.ErrConflict) {
		t.Fatalf("duplicate username (case-insensitive) must conflict, got %v", err)
	}
	id, err := uc.Authenticate(ctx, tok)
	if err != nil || id != 1 {
		t.Fatalf("authenticate: %d %v", id, err)
	}
	tok2, err := uc.Login(ctx, LoginInput{Username: "ALICE", Password: "secret1"})
	if err != nil || tok2 == tok {
		t.Fatalf("login must issue a new token: %v", err)
	}
	if err := uc.Logout(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Authenticate(ctx, tok); !errors.Is(err, fault.ErrUnauthorized) {
		t.Fatalf("logged-out token must be rejected, got %v", err)
	}
	if _, err := uc.Authenticate(ctx, tok2); err != nil {
		t.Fatal("other sessions survive a logout")
	}
}

func TestLoginFailuresLookAlike(t *testing.T) {
	ctx := context.Background()
	uc, _, h := newUC()
	if _, err := uc.Register(ctx, RegisterInput{Username: "bob", Password: "secret1"}); err != nil {
		t.Fatal(err)
	}
	_, wrongPw := uc.Login(ctx, LoginInput{Username: "bob", Password: "nope123"})
	before := h.compares
	_, unknown := uc.Login(ctx, LoginInput{Username: "nobody", Password: "nope123"})
	if !errors.Is(wrongPw, fault.ErrUnauthorized) || !errors.Is(unknown, fault.ErrUnauthorized) {
		t.Fatalf("both must be unauthorized: %v / %v", wrongPw, unknown)
	}
	if h.compares != before+1 {
		t.Fatal("unknown users must still pay for a hash compare")
	}
}

func TestRegisterIsAtomic(t *testing.T) {
	uc, r, _ := newUC()
	r.failSession = true
	if _, err := uc.Register(context.Background(), RegisterInput{Username: "carol", Password: "secret1"}); err == nil {
		t.Fatal("want error")
	}
	if len(r.accounts) != 0 {
		t.Fatal("a failed session insert must roll back the account")
	}
}

func TestSessionsAreStoredHashed(t *testing.T) {
	uc, r, _ := newUC()
	tok, _ := uc.Register(context.Background(), RegisterInput{Username: "dave", Password: "secret1"})
	if _, raw := r.sessions[tok]; raw || len(r.sessions) != 1 {
		t.Fatal("the raw token must never be stored")
	}
}

func TestSaveSettingsRejectsBadJSON(t *testing.T) {
	uc, _, _ := newUC()
	err := uc.SaveSettings(context.Background(), 1, json.RawMessage(`{nope`))
	var ve *fault.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want validation error, got %v", err)
	}
}

func TestBannedAccountCannotLogIn(t *testing.T) {
	uc, r, _ := newUC()
	ctx := context.Background()
	if _, err := uc.Register(ctx, RegisterInput{Username: "alice", Password: "secret1"}); err != nil {
		t.Fatal(err)
	}
	a := r.accounts["alice"]
	a.Banned = true
	r.accounts["alice"] = a
	var ve *fault.ValidationError
	if _, err := uc.Login(ctx, LoginInput{Username: "alice", Password: "secret1"}); !errors.As(err, &ve) || !strings.Contains(ve.Msg, "banned") {
		t.Fatalf("a banned account is told so: %v", err)
	}
	if _, err := uc.Login(ctx, LoginInput{Username: "alice", Password: "wrong"}); !errors.Is(err, fault.ErrUnauthorized) {
		t.Fatalf("a wrong password still learns nothing: %v", err)
	}
}
