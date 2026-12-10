package moderation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// mem is an in-memory Repos: accounts by id, characters by lower-case name.
type mem struct {
	accounts map[int64]*entities.Account
	chars    map[string]int64
	deleted  map[string]int64
	sessions map[int64]bool
	log      []entities.ModLog
	settings map[string]string
}

func (m *mem) Setting(_ context.Context, k string) (string, error) { return m.settings[k], nil }
func (m *mem) SetSetting(_ context.Context, k, v string) error {
	if m.settings == nil {
		m.settings = map[string]string{}
	}
	m.settings[k] = v
	return nil
}

func (m *mem) AccountByID(_ context.Context, id int64) (entities.Account, error) {
	if a := m.accounts[id]; a != nil {
		return *a, nil
	}
	return entities.Account{}, fault.ErrNotFound
}
func (m *mem) AccountByUsername(_ context.Context, u string) (entities.Account, error) {
	for _, a := range m.accounts {
		if strings.EqualFold(a.Username, u) {
			return *a, nil
		}
	}
	return entities.Account{}, fault.ErrNotFound
}
func (m *mem) SetStanding(_ context.Context, id int64, b, mu, f bool) error {
	a := m.accounts[id]
	a.Banned, a.Muted, a.Frozen = b, mu, f
	return nil
}
func (m *mem) SetRole(_ context.Context, u, role string) (bool, error) {
	for _, a := range m.accounts {
		if strings.EqualFold(a.Username, u) {
			a.Role = role
			return true, nil
		}
	}
	return false, nil
}
func (m *mem) DeleteAccountSessions(_ context.Context, id int64) error {
	delete(m.sessions, id)
	return nil
}
func (m *mem) AddModLog(_ context.Context, l entities.ModLog) error {
	m.log = append(m.log, l)
	return nil
}
func (m *mem) ModLog(_ context.Context, n int) ([]entities.ModLog, error) {
	out := slices.Clone(m.log)
	slices.Reverse(out)
	return out[:min(n, len(out))], nil
}
func (m *mem) CharacterAccount(_ context.Context, name string) (int64, error) {
	if id, ok := m.chars[strings.ToLower(name)]; ok {
		return id, nil
	}
	return 0, fault.ErrNotFound
}
func (m *mem) RestoreCharacter(_ context.Context, name string) (int64, error) {
	id, ok := m.deleted[strings.ToLower(name)]
	if !ok {
		return 0, fault.ErrNotFound
	}
	delete(m.deleted, strings.ToLower(name))
	m.chars[strings.ToLower(name)] = id
	return id, nil
}

type store struct{ m *mem }

func (s store) Repositories() Repos { return s.m }
func (s store) Transact(ctx context.Context, fn func(context.Context, Repos) error) error {
	return fn(ctx, s.m)
}

// 1 admin, 2 moderator, 3 and 4 players (Tess, Bran), 5 another admin.
func newUC() (*UseCase, *mem) {
	acc := func(id int64, name, role string) *entities.Account {
		return &entities.Account{ID: id, Username: name, Role: role}
	}
	m := &mem{accounts: map[int64]*entities.Account{1: acc(1, "root", "admin"), 2: acc(2, "mod", "mod"),
		3: acc(3, "tess", "player"), 4: acc(4, "bran", "player"), 5: acc(5, "boss", "admin")},
		chars: map[string]int64{"tess": 3, "bran": 4}, deleted: map[string]int64{"gone": 4}, sessions: map[int64]bool{3: true}}
	return New(store{m}, func() time.Time { return time.Unix(1_700_000_000, 0) }), m
}

func TestWhoMayRunWhat(t *testing.T) {
	uc, _ := newUC()
	ctx := context.Background()
	for _, tc := range []struct {
		actor   int64
		op      string
		allowed bool
	}{
		{3, "mute", false}, {3, "audit", false}, {3, "ban", false}, {3, "nonsense", false},
		{2, "mute", true}, {2, "unmute", true}, {2, "kick", true}, {2, "audit", true},
		{2, "ban", false}, {2, "unban", false}, {2, "freeze", false}, {2, "unfreeze", false}, {2, "restore", false},
		{1, "ban", true}, {1, "unban", true}, {1, "freeze", true}, {1, "unfreeze", true}, {1, "restore", true},
	} {
		arg := "Tess"
		if tc.op == "restore" {
			arg = "Gone"
		}
		_, err := uc.Run(ctx, tc.actor, tc.op, arg)
		if denied := errors.Is(err, ErrDenied); denied == tc.allowed || (tc.allowed && err != nil) {
			t.Errorf("actor %d /%s: allowed=%v err=%v", tc.actor, tc.op, tc.allowed, err)
		}
	}
}

func TestBanMuteFreezeAndUndo(t *testing.T) {
	uc, m := newUC()
	ctx := context.Background()
	out, err := uc.Run(ctx, 1, "ban", "Tess spamming")
	if err != nil || out.Account != 3 || out.Kick == "" || !m.accounts[3].Banned || m.sessions[3] {
		t.Fatalf("ban: %+v %v banned=%v sessions=%v", out, err, m.accounts[3].Banned, m.sessions[3])
	}
	if st, _ := uc.Standing(ctx, 3); !st.Banned {
		t.Fatal("standing shows the ban")
	}
	if _, err := uc.Run(ctx, 1, "unban", "tess"); err != nil || m.accounts[3].Banned {
		t.Fatalf("unban: %v", err)
	}
	if out, err := uc.Run(ctx, 2, "mute", "Tess"); err != nil || out.Muted == nil || !*out.Muted || !m.accounts[3].Muted || out.Kick != "" {
		t.Fatalf("mute: %+v %v", out, err)
	}
	if out, err := uc.Run(ctx, 2, "unmute", "Tess"); err != nil || *out.Muted || m.accounts[3].Muted {
		t.Fatalf("unmute: %+v %v", out, err)
	}
	if out, err := uc.Run(ctx, 1, "freeze", "Tess"); err != nil || out.Frozen == nil || !*out.Frozen || !m.accounts[3].Frozen {
		t.Fatalf("freeze: %+v %v", out, err)
	}
	if out, err := uc.Run(ctx, 1, "unfreeze", "Tess"); err != nil || *out.Frozen || m.accounts[3].Frozen {
		t.Fatalf("unfreeze: %+v %v", out, err)
	}
	if out, err := uc.Run(ctx, 2, "kick", "tess"); err != nil || out.Kick == "" || out.Account != 3 || m.accounts[3].Banned {
		t.Fatalf("kick: %+v %v", out, err)
	}
}

func TestStaffCannotBeTouchedByAMod(t *testing.T) {
	uc, m := newUC()
	var v *fault.ValidationError
	if _, err := uc.Run(context.Background(), 2, "mute", "root"); !errors.As(err, &v) || m.accounts[1].Muted {
		t.Fatalf("a mod must not mute an admin: %v", err)
	}
	if _, err := uc.Run(context.Background(), 1, "mute", "boss"); err != nil {
		t.Fatalf("an admin may: %v", err)
	}
}

func TestUnknownTargetAndMissingName(t *testing.T) {
	uc, _ := newUC()
	var v *fault.ValidationError
	for _, arg := range []string{"", "Nobody"} {
		if _, err := uc.Run(context.Background(), 1, "ban", arg); !errors.As(err, &v) {
			t.Errorf("ban %q: %v", arg, err)
		}
	}
	if _, err := uc.Run(context.Background(), 1, "ban", "bran"); err != nil { // by character name
		t.Errorf("by name: %v", err)
	}
}

func TestAuditListsNewestFirst(t *testing.T) {
	uc, _ := newUC()
	ctx := context.Background()
	if out, _ := uc.Run(ctx, 2, "audit", ""); len(out.Lines) != 2 || !strings.Contains(out.Lines[1], "Nothing") {
		t.Fatalf("empty log: %v", out.Lines)
	}
	_, _ = uc.Run(ctx, 1, "ban", "Tess cheating")
	_, _ = uc.Run(ctx, 2, "kick", "Bran")
	out, err := uc.Run(ctx, 2, "audit", "")
	if err != nil || len(out.Lines) != 3 || !strings.Contains(out.Lines[1], "mod kick Bran") || !strings.Contains(out.Lines[2], "root ban Tess cheating") {
		t.Fatalf("audit: %v %v", out.Lines, err)
	}
	if !strings.HasPrefix(out.Lines[1], "2023-11-14 22:13") {
		t.Fatalf("time: %q", out.Lines[1])
	}
}

func TestRestore(t *testing.T) {
	uc, m := newUC()
	out, err := uc.Run(context.Background(), 1, "restore", "Gone")
	if err != nil || out.Account != 4 || m.chars["gone"] != 4 || len(m.log) != 1 {
		t.Fatalf("restore: %+v %v", out, err)
	}
	var v *fault.ValidationError
	if _, err := uc.Run(context.Background(), 1, "restore", "Gone"); !errors.As(err, &v) {
		t.Fatalf("nothing left to restore: %v", err)
	}
}

func TestGrantAdmins(t *testing.T) {
	uc, m := newUC()
	n, err := uc.GrantAdmins(context.Background(), []string{" TESS ", "nobody"})
	if err != nil || n != 1 || m.accounts[3].Role != "admin" {
		t.Fatalf("granted %d %v role=%s", n, err, m.accounts[3].Role)
	}
}
