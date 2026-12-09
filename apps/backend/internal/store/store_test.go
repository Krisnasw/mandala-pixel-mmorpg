package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAccountsAndSessions(t *testing.T) {
	s := open(t)
	tok, err := s.Register("Alice", "secret1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Register("alice", "other12"); !errors.Is(err, ErrTaken) {
		t.Fatalf("usernames must be case-insensitively unique, got %v", err)
	}
	if _, err := s.Login("alice", "wrong"); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := s.Login("nobody", "secret1"); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("unknown user: %v", err)
	}
	uid, err := s.UserForToken(tok)
	if err != nil || uid == 0 {
		t.Fatalf("token lookup: %v", err)
	}
	if err := s.Logout(tok); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserForToken(tok); !errors.Is(err, ErrNotFound) {
		t.Fatal("logged-out token must stop working")
	}
}

func TestCharactersBelongToTheirOwner(t *testing.T) {
	s := open(t)
	ta, _ := s.Register("owner", "secret1")
	tb, _ := s.Register("intruder", "secret1")
	a, _ := s.UserForToken(ta)
	b, _ := s.UserForToken(tb)
	c, err := s.CreateCharacter(a, "Arin", "knight", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateCharacter(b, "arin", "mage", nil); !errors.Is(err, ErrTaken) {
		t.Fatalf("character names must be unique: %v", err)
	}
	if _, err := s.Character(b, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("another user must not load my character")
	}
	_ = s.DeleteCharacter(b, c.ID)
	if _, err := s.Character(a, c.ID); err != nil {
		t.Fatal("another user must not delete my character")
	}
	c.Level, c.Exp, c.Zone, c.X, c.Y = 3, 42, "eldoria", 100.5, 200.25
	if err := s.SaveProgress(c); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Character(a, c.ID)
	if got.Level != 3 || got.Exp != 42 || !got.HasPos || got.X != 100.5 || got.Y != 200.25 {
		t.Fatalf("progress not saved: %+v", got)
	}
}
