package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/auth"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	tok, err := h.auth.Register(r.Context(), auth.RegisterInput{Username: c.Username, Password: c.Password})
	if err != nil {
		h.writeError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"token": tok})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if !decode(w, r, &c) {
		return
	}
	tok, err := h.auth.Login(r.Context(), auth.LoginInput{Username: c.Username, Password: c.Password})
	if errors.Is(err, fault.ErrUnauthorized) {
		fail(w, http.StatusUnauthorized, "Invalid username or password")
		return
	} else if err != nil {
		h.writeError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"token": tok})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if err := h.auth.Logout(r.Context(), bearer(r)); err != nil {
		h.writeError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}

// account answers the client's account panel; linked logins (Google) are not supported yet.
func (h *Handler) account(w http.ResponseWriter, _ *http.Request, _ int64) {
	reply(w, http.StatusOK, map[string]any{"hasPassword": true, "google": nil, "googleEnabled": false})
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request, accountID int64) {
	v, err := h.auth.Settings(r.Context(), accountID)
	if err != nil {
		h.writeError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"gameSaved": v != nil, "game": v})
}

func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request, accountID int64) {
	var body struct {
		Game json.RawMessage `json:"game"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := h.auth.SaveSettings(r.Context(), accountID, body.Game); err != nil {
		h.writeError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}
