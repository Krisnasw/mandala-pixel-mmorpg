// Package store persists accounts, sessions and characters in SQLite (pure Go driver, no cgo, no server).
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

var (
	ErrTaken    = errors.New("taken")
	ErrNotFound = errors.New("not found")
	ErrBadLogin = errors.New("bad login")
)

type Store struct{ db *sql.DB }

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy"), bcrypt.DefaultCost)

type Character struct {
	ID         int64           `json:"id"`
	UUID       string          `json:"uuid"`
	Name       string          `json:"name"`
	Job        string          `json:"job"`
	Stage      int             `json:"stage"`
	Level      int             `json:"level"`
	Exp        int64           `json:"-"`
	Appearance json.RawMessage `json:"appearance"`
	AFK        any             `json:"afk"`
	UserID     int64           `json:"-"`
	Zone       string          `json:"-"`
	X, Y       float64         `json:"-"`
	HasPos     bool            `json:"-"`
}

const schema = `
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  pw_hash BLOB NOT NULL,
  settings TEXT,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS characters (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  uuid TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  job TEXT NOT NULL,
  stage INTEGER NOT NULL DEFAULT 1,
  level INTEGER NOT NULL DEFAULT 1,
  exp INTEGER NOT NULL DEFAULT 0,
  appearance TEXT NOT NULL DEFAULT '{}',
  zone TEXT NOT NULL DEFAULT '',
  x REAL, y REAL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS characters_user ON characters(user_id);
`

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite has one writer; a single connection avoids SQLITE_BUSY between our own goroutines
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Sessions are stored as SHA-256 of the token so a leaked database does not leak live sessions.
func hashToken(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

func (s *Store) newSession(userID int64) (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash, user_id, created_at) VALUES (?, ?, ?)`, hashToken(tok), userID, time.Now().Unix())
	return tok, err
}

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func (s *Store) Register(username, password string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	res, err := s.db.Exec(`INSERT INTO users(username, pw_hash, created_at) VALUES (?, ?, ?)`, username, h, time.Now().Unix())
	if isUnique(err) {
		return "", ErrTaken
	} else if err != nil {
		return "", err
	}
	id, _ := res.LastInsertId()
	return s.newSession(id)
}

func (s *Store) Login(username, password string) (string, error) {
	var id int64
	var h []byte
	err := s.db.QueryRow(`SELECT id, pw_hash FROM users WHERE username = ?`, username).Scan(&id, &h)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password)) // unknown users cost the same time as wrong passwords
		return "", ErrBadLogin
	} else if err != nil {
		return "", err
	}
	if bcrypt.CompareHashAndPassword(h, []byte(password)) != nil {
		return "", ErrBadLogin
	}
	return s.newSession(id)
}

func (s *Store) Logout(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// UserForToken returns the user id for a session token, or ErrNotFound.
func (s *Store) UserForToken(token string) (int64, error) {
	if token == "" {
		return 0, ErrNotFound
	}
	var id int64
	err := s.db.QueryRow(`SELECT user_id FROM sessions WHERE token_hash = ?`, hashToken(token)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

func (s *Store) Settings(userID int64) (json.RawMessage, error) {
	var v sql.NullString
	err := s.db.QueryRow(`SELECT settings FROM users WHERE id = ?`, userID).Scan(&v)
	if err != nil || !v.Valid {
		return nil, err
	}
	return json.RawMessage(v.String), nil
}

func (s *Store) SaveSettings(userID int64, v json.RawMessage) error {
	_, err := s.db.Exec(`UPDATE users SET settings = ? WHERE id = ?`, string(v), userID)
	return err
}

const charCols = `id, user_id, uuid, name, job, stage, level, exp, appearance, zone, x, y`

func scanChar(row interface{ Scan(...any) error }) (Character, error) {
	var c Character
	var ap string
	var x, y sql.NullFloat64
	err := row.Scan(&c.ID, &c.UserID, &c.UUID, &c.Name, &c.Job, &c.Stage, &c.Level, &c.Exp, &ap, &c.Zone, &x, &y)
	c.Appearance = json.RawMessage(ap)
	c.X, c.Y, c.HasPos = x.Float64, y.Float64, x.Valid && y.Valid
	return c, err
}

func (s *Store) Characters(userID int64) ([]Character, error) {
	rows, err := s.db.Query(`SELECT `+charCols+` FROM characters WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Character{}
	for rows.Next() {
		c, err := scanChar(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Character returns a character only if it belongs to userID.
func (s *Store) Character(userID, id int64) (Character, error) {
	c, err := scanChar(s.db.QueryRow(`SELECT `+charCols+` FROM characters WHERE id = ? AND user_id = ?`, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (s *Store) CountCharacters(userID int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM characters WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

func (s *Store) CreateCharacter(userID int64, name, job string, appearance json.RawMessage) (Character, error) {
	if len(appearance) == 0 || !json.Valid(appearance) {
		appearance = json.RawMessage(`{}`)
	}
	res, err := s.db.Exec(`INSERT INTO characters(user_id, uuid, name, job, appearance, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		userID, uuid.NewString(), name, job, string(appearance), time.Now().Unix())
	if isUnique(err) {
		return Character{}, ErrTaken
	} else if err != nil {
		return Character{}, err
	}
	id, _ := res.LastInsertId()
	return s.Character(userID, id)
}

func (s *Store) DeleteCharacter(userID, id int64) error {
	_, err := s.db.Exec(`DELETE FROM characters WHERE id = ? AND user_id = ?`, id, userID)
	return err
}

// SaveProgress stores where a character is and how far it has levelled.
func (s *Store) SaveProgress(c Character) error {
	_, err := s.db.Exec(`UPDATE characters SET level = ?, exp = ?, zone = ?, x = ?, y = ? WHERE id = ?`,
		c.Level, c.Exp, c.Zone, c.X, c.Y, c.ID)
	return err
}
