// Package api serves the client's HTTP endpoints (/api/*) and the realtime socket (/ws).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/store"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/world"
)

const (
	maxChars    = 4
	maxBody     = 64 << 10
	maxWSFrame  = 64 << 10
	joinTimeout = 10 * time.Second
)

var (
	usernameRe = regexp.MustCompile(`^\w{3,20}$`)
	charNameRe = regexp.MustCompile(`^[\p{L}\p{N}_ ]{2,16}$`)
)

type Server struct {
	store *store.Store
	world *world.World
	data  *game.Data
}

func New(st *store.Store, w *world.World, d *game.Data) http.Handler {
	s := &Server{store: st, world: w, data: d}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]any{}) })
	mux.HandleFunc("POST /api/register", s.register)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/account", s.authed(s.account))
	mux.HandleFunc("GET /api/settings", s.authed(s.getSettings))
	mux.HandleFunc("PUT /api/settings", s.authed(s.putSettings))
	mux.HandleFunc("GET /api/characters", s.authed(s.listCharacters))
	mux.HandleFunc("POST /api/characters", s.authed(s.createCharacter))
	mux.HandleFunc("POST /api/characters/delete", s.authed(s.deleteCharacter))
	mux.HandleFunc("POST /api/characters/afk/stop", s.authed(func(w http.ResponseWriter, r *http.Request, _ int64) {
		reply(w, 200, map[string]any{"afk": nil})
	}))
	mux.HandleFunc("POST /api/clienterr", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]any{}) })
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "Not implemented yet") })
	mux.HandleFunc("GET /ws", s.socket)
	return mux
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]any{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		fail(w, 400, "Invalid request")
		return false
	}
	return true
}

func bearer(r *http.Request) string {
	t, _ := strings.CutPrefix(r.Header.Get("authorization"), "Bearer ")
	return t
}

func (s *Server) authed(h func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uid, err := s.store.UserForToken(bearer(r))
		if errors.Is(err, store.ErrNotFound) {
			fail(w, 401, "Please sign in again")
			return
		} else if err != nil {
			s.internal(w, err)
			return
		}
		h(w, r, uid)
	}
}

func (s *Server) internal(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	fail(w, 500, "Server error")
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	c.Username = strings.TrimSpace(c.Username)
	if !usernameRe.MatchString(c.Username) {
		fail(w, 400, "Username must be 3-20 letters, digits or _")
		return
	}
	if len(c.Password) < 6 || len(c.Password) > 72 { // bcrypt only uses the first 72 bytes
		fail(w, 400, "Password must be 6-72 characters")
		return
	}
	tok, err := s.store.Register(c.Username, c.Password)
	if errors.Is(err, store.ErrTaken) {
		fail(w, 409, "Username taken")
		return
	} else if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{"token": tok})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	tok, err := s.store.Login(strings.TrimSpace(c.Username), c.Password)
	if errors.Is(err, store.ErrBadLogin) {
		fail(w, 401, "Invalid username or password")
		return
	} else if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{"token": tok})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Logout(bearer(r)); err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{})
}

func (s *Server) account(w http.ResponseWriter, r *http.Request, _ int64) {
	reply(w, 200, map[string]any{"hasPassword": true, "google": nil, "googleEnabled": false})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request, uid int64) {
	v, err := s.store.Settings(uid)
	if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{"gameSaved": v != nil, "game": v})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request, uid int64) {
	var body struct {
		Game json.RawMessage `json:"game"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := s.store.SaveSettings(uid, body.Game); err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{})
}

func (s *Server) listCharacters(w http.ResponseWriter, r *http.Request, uid int64) {
	cs, err := s.store.Characters(uid)
	if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{"characters": cs, "max": maxChars, "prologue": false})
}

func (s *Server) createCharacter(w http.ResponseWriter, r *http.Request, uid int64) {
	var body struct {
		Name       string          `json:"name"`
		Job        string          `json:"job"`
		Appearance json.RawMessage `json:"appearance"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if !charNameRe.MatchString(body.Name) {
		fail(w, 400, "Name must be 2-16 letters or digits")
		return
	}
	if s.data.Jobs[body.Job] == nil {
		fail(w, 400, "Pick a class")
		return
	}
	if n, err := s.store.CountCharacters(uid); err != nil {
		s.internal(w, err)
		return
	} else if n >= maxChars {
		fail(w, 400, "Character limit reached")
		return
	}
	c, err := s.store.CreateCharacter(uid, body.Name, body.Job, body.Appearance)
	if errors.Is(err, store.ErrTaken) {
		fail(w, 409, "Name taken")
		return
	} else if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{"character": c})
}

func (s *Server) deleteCharacter(w http.ResponseWriter, r *http.Request, uid int64) {
	var body struct {
		ID int64 `json:"id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := s.store.DeleteCharacter(uid, body.ID); err != nil {
		s.internal(w, err)
		return
	}
	reply(w, 200, map[string]any{})
}

// wsConn adapts a websocket to world.Conn: sends go through a buffered queue drained by one writer.
type wsConn struct {
	c      *websocket.Conn
	out    chan []byte
	ctx    context.Context
	cancel context.CancelFunc
}

func (c *wsConn) Send(msg []byte) bool {
	select {
	case c.out <- msg:
		return true
	case <-c.ctx.Done():
		return true
	default:
		return false
	}
}

func (c *wsConn) Close(reason string) {
	b, _ := json.Marshal(map[string]any{"t": "kick", "reason": reason})
	select { // best effort: the kick tells the client to stop reconnecting and show why
	case c.out <- b:
	default:
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		c.c.Close(websocket.StatusNormalClosure, "")
		c.cancel()
	}()
}

func (c *wsConn) writer() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case b := <-c.out:
			ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
			err := c.c.Write(ctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				c.cancel()
				return
			}
		}
	}
}

func (s *Server) socket(w http.ResponseWriter, r *http.Request) {
	// Auth is the token inside the "join" message, never a cookie, so a cross-site page cannot ride a
	// session; the origin check is therefore not what protects this socket.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	c.SetReadLimit(maxWSFrame)
	ctx, cancel := context.WithCancel(context.Background())
	conn := &wsConn{c: c, out: make(chan []byte, 512), ctx: ctx, cancel: cancel}
	go conn.writer()
	defer cancel()

	var player *world.Player
	defer func() {
		if player != nil {
			s.world.Leave(player)
		}
	}()
	for {
		readCtx := ctx
		var stopTimer context.CancelFunc = func() {}
		if player == nil {
			readCtx, stopTimer = context.WithTimeout(ctx, joinTimeout)
		}
		_, data, err := c.Read(readCtx)
		stopTimer()
		if err != nil {
			c.CloseNow()
			return
		}
		if player == nil {
			player = s.join(conn, data)
			continue
		}
		var in world.Input
		if json.Unmarshal(data, &in) == nil {
			s.world.Handle(player, in)
		}
	}
}

func (s *Server) join(conn *wsConn, data []byte) *world.Player {
	var j struct {
		T           string `json:"t"`
		Token       string `json:"token"`
		CharacterID int64  `json:"characterId"`
	}
	if json.Unmarshal(data, &j) != nil || j.T != "join" {
		return nil
	}
	uid, err := s.store.UserForToken(j.Token)
	if err != nil {
		conn.Close("Session expired, please sign in again.")
		return nil
	}
	ch, err := s.store.Character(uid, j.CharacterID)
	if err != nil {
		conn.Close("Character not found.")
		return nil
	}
	return s.world.Join(conn, ch)
}
