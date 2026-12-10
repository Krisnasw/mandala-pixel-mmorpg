package handler

import (
	"encoding/json"
	"net/http"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/character"
)

// characterJSON is the select-screen shape the client bundle reads.
type characterJSON struct {
	ID         int64           `json:"id"`
	UUID       string          `json:"uuid"`
	Name       string          `json:"name"`
	Job        string          `json:"job"`
	Stage      int             `json:"stage"`
	Level      int             `json:"level"`
	Appearance json.RawMessage `json:"appearance"`
	Zone       string          `json:"zone"`
	LastPlayed int64           `json:"lastPlayed"`
	AFK        any             `json:"afk"`
}

func toCharacterJSON(v character.View) characterJSON {
	return characterJSON{ID: v.ID, UUID: v.UUID, Name: v.Name, Job: v.Job, Stage: v.Stage, Level: v.Level,
		Appearance: v.Appearance, Zone: v.Zone, LastPlayed: v.LastPlayed}
}

func (h *Handler) listCharacters(w http.ResponseWriter, r *http.Request, accountID int64) {
	vs, err := h.chars.List(r.Context(), accountID)
	if err != nil {
		h.writeError(w, err)
		return
	}
	out := make([]characterJSON, len(vs))
	for i, v := range vs {
		out[i] = toCharacterJSON(v)
	}
	reply(w, http.StatusOK, map[string]any{"characters": out, "max": character.MaxPerAccount, "prologue": true})
}

func (h *Handler) createCharacter(w http.ResponseWriter, r *http.Request, accountID int64) {
	var body struct {
		Name       string          `json:"name"`
		Job        string          `json:"job"`
		Appearance json.RawMessage `json:"appearance"`
		Skip       bool            `json:"skip"`
	}
	if !decode(w, r, &body) {
		return
	}
	v, err := h.chars.Create(r.Context(), character.CreateInput{AccountID: accountID, Name: body.Name, Job: body.Job,
		Appearance: body.Appearance, Skip: body.Skip})
	if err != nil {
		h.writeError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"character": toCharacterJSON(v)})
}

func (h *Handler) deleteCharacter(w http.ResponseWriter, r *http.Request, accountID int64) {
	var body struct {
		ID int64 `json:"id"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := h.chars.Delete(r.Context(), accountID, body.ID); err != nil {
		h.writeError(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{})
}
