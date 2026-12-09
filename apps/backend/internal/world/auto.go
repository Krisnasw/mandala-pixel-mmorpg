package world

import "encoding/json"

// autoCfgMax bounds the stored settings: the client's full config (40 skills, a bar, filters) is well under it.
const autoCfgMax = 8 << 10

// autoCfg is the auto-hunt settings the welcome carries. The client uses them as sent (no defaults filled in),
// so they must be complete: a bare {} leaves "attack" unset and the hunter walks up to monsters without swinging.
// shortcut: kept for the session only (zone changes keep it, a new login starts from the defaults); persist
// with the character when settings need to survive a relog.
func (w *World) autoCfg(p *Player) json.RawMessage {
	if p.autoCfg != nil {
		return p.autoCfg
	}
	return w.deps.Data.Auto
}

// autoCfgValid accepts a settings object the client's welcome handler can read back: it indexes skillList and bar.
func autoCfgValid(raw json.RawMessage) bool {
	if len(raw) == 0 || len(raw) > autoCfgMax {
		return false
	}
	var c struct {
		Attack    *bool             `json:"attack"`
		SkillList []json.RawMessage `json:"skillList"`
		Bar       []json.RawMessage `json:"bar"`
	}
	return json.Unmarshal(raw, &c) == nil && c.Attack != nil && c.SkillList != nil && c.Bar != nil
}
