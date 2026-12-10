// Package handler is the transport: the client's HTTP endpoints (/api/*) and the realtime socket (/ws).
// Each endpoint decodes the request, calls one usecase method and maps its view to the JSON the client
// bundle reads. Business rules live below, in internal/usecase and internal/domain.
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/ratelimit"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/auth"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/character"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/moderation"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/world"
)

const maxBody = 64 << 10

// Auth is what the handlers need from the auth usecase.
type Auth interface {
	Register(ctx context.Context, in auth.RegisterInput) (string, error)
	Login(ctx context.Context, in auth.LoginInput) (string, error)
	Logout(ctx context.Context, token string) error
	Authenticate(ctx context.Context, token string) (int64, error)
	Settings(ctx context.Context, accountID int64) (json.RawMessage, error)
	SaveSettings(ctx context.Context, accountID int64, v json.RawMessage) error
}

// Characters is what the handlers need from the character usecase.
type Characters interface {
	List(ctx context.Context, accountID int64) ([]character.View, error)
	Create(ctx context.Context, in character.CreateInput) (character.View, error)
	Delete(ctx context.Context, accountID, id int64) error
	ForPlay(ctx context.Context, accountID, id int64) (character.PlayView, error)
}

// Moderation is what the socket needs to know about an account before it plays.
type Moderation interface {
	Standing(ctx context.Context, accountID int64) (moderation.Standing, error)
}

// World is the realtime world the socket feeds.
type World interface {
	Join(c world.Conn, ch world.Character) *world.Player
	Leave(p *world.Player)
	Release(ctx context.Context, id int64) bool // true: the stored row may have changed, read it again
	Handle(p *world.Player, in world.Input)
}

// Logger reports unexpected errors; it never receives request bodies or tokens.
type Logger interface {
	Printf(format string, args ...any)
}

type Handler struct {
	auth  Auth
	chars Characters
	mod   Moderation
	world World
	log   Logger
	ctx   context.Context // the server's lifetime; sockets end with it

	loginLimit, registerLimit *ratelimit.Limiter // attempts per client IP
}

func New(ctx context.Context, a Auth, c Characters, m Moderation, w World, l Logger) *Handler {
	login, register := newLimits()
	return &Handler{auth: a, chars: c, mod: m, world: w, log: l, ctx: ctx, loginLimit: login, registerLimit: register}
}

// Routes mounts every endpoint the client calls.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/config", ok)
	mux.HandleFunc("POST /api/register", limited(h.registerLimit, h.register))
	mux.HandleFunc("POST /api/login", limited(h.loginLimit, h.login))
	mux.HandleFunc("POST /api/logout", h.logout)
	mux.HandleFunc("GET /api/account", h.authed(h.account))
	mux.HandleFunc("GET /api/settings", h.authed(h.getSettings))
	mux.HandleFunc("PUT /api/settings", h.authed(h.putSettings))
	mux.HandleFunc("GET /api/characters", h.authed(h.listCharacters))
	mux.HandleFunc("POST /api/characters", h.authed(h.createCharacter))
	mux.HandleFunc("POST /api/characters/delete", h.authed(h.deleteCharacter))
	mux.HandleFunc("POST /api/characters/afk/stop", h.authed(func(w http.ResponseWriter, _ *http.Request, _ int64) {
		reply(w, http.StatusOK, map[string]any{"afk": nil})
	}))
	mux.HandleFunc("POST /api/clienterr", ok)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		fail(w, http.StatusNotFound, "Not implemented yet")
	})
	mux.HandleFunc("GET /ws", h.socket)
	return mux
}

func ok(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusOK, map[string]any{}) }

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]any{"error": msg})
}

// writeError is the one place a usecase error becomes an HTTP status and a player-facing message.
func (h *Handler) writeError(w http.ResponseWriter, err error) {
	var ve *fault.ValidationError
	switch {
	case errors.As(err, &ve):
		fail(w, http.StatusBadRequest, ve.Msg)
	case errors.Is(err, fault.ErrConflict):
		fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, fault.ErrUnauthorized):
		fail(w, http.StatusUnauthorized, "Please sign in again")
	case errors.Is(err, fault.ErrNotFound):
		fail(w, http.StatusNotFound, "Not found")
	default:
		h.log.Printf("handler: %v", err)
		fail(w, http.StatusInternalServerError, "Server error")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "Invalid request")
		return false
	}
	return true
}

func bearer(r *http.Request) string {
	t, _ := strings.CutPrefix(r.Header.Get("authorization"), "Bearer ")
	return t
}

func (h *Handler) authed(next func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := h.auth.Authenticate(r.Context(), bearer(r))
		if err != nil {
			h.writeError(w, err)
			return
		}
		next(w, r, id)
	}
}
