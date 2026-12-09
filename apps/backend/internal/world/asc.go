package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// ascState is the client's ascension blob (sC). Only the path is used here; the rest is kept as the
// client sent it so a save never drops it.
// shortcut: mastery, awakening and loadouts are stored but not applied, until their milestone.
type ascState struct {
	Path     string         `json:"path"`
	Mastery  map[string]int `json:"mastery"`
	Extra    int            `json:"extra"`
	Loadouts []any          `json:"loadouts"`
	Awake    []string       `json:"awake"`
}

var errUnknownPath = errors.New("Unknown path")

func (w *World) loadAsc(p *Player, raw []byte) {
	p.asc = ascState{Mastery: map[string]int{}, Loadouts: make([]any, 0), Awake: []string{}}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p.asc) // a corrupt blob starts empty rather than blocking the join
	}
	if p.asc.Mastery == nil {
		p.asc.Mastery = map[string]int{}
	}
	if p.asc.Awake == nil {
		p.asc.Awake = []string{}
	}
	if p.asc.Loadouts == nil {
		p.asc.Loadouts = make([]any, 0)
	}
	if w.deps.Data.Abilities.Asc.Path(p.asc.Path, p.char.Job) == nil { // the client's v7e drops foreign paths
		p.asc.Path = ""
	}
}

func (w *World) sendAsc(p *Player) {
	w.send(p.conn, map[string]any{"t": "asc", "asc": p.asc, "ult": math.Floor(p.ult)})
}

// ascOp handles {t:"asc", op:"path", id}: choosing or changing a path needs level 70 and the third
// class stage (the client's H_e: level >= yo && stage >= j4).
func (w *World) ascOp(p *Player, in Input) {
	a := &w.deps.Data.Abilities.Asc
	err := func() error {
		switch in.Op {
		case "path":
			if p.char.Level < a.Level || p.char.Stage < a.Stage {
				return fmt.Errorf("Ascension opens at level %d after the class trial", a.Level)
			}
			if a.Path(in.Key, p.char.Job) == nil {
				return errUnknownPath
			}
			p.asc.Path = in.Key
			p.recalcStats(w.deps.Data)
			w.sendStats(p)
			w.sendAsc(p)
			w.save(p.char.ID, p.progress())
			return nil
		}
		return errNotYet // shortcut: mastery, awaken, mreset and loadouts come with awakening
	}()
	if err != nil {
		w.refuse(p, err)
	}
}

// applyAsc adds the path bonus to freshly computed stats (the client's _R, after gear).
func (p *Player) applyAsc(d *gamedata.Data) {
	a := &d.Abilities.Asc
	a.Apply(a.Path(p.asc.Path, p.char.Job), p.char.Level, func(k string) *float64 {
		switch k {
		case "moveMul":
			return &p.stats.MoveMul
		case "atkIntervalMs":
			return &p.stats.AtkIntervalMs
		case "runeCost":
			return &p.stats.RuneCost
		case "range":
			return &p.stats.Range
		}
		return statField(&p.stats, k)
	})
}

// gainUlt charges the ultimate gauge once a path is chosen (the client shows it from level 70).
func (w *World) gainUlt(p *Player, n float64) {
	a := &w.deps.Data.Abilities.Asc
	if p.asc.Path == "" || p.char.Level < a.Level || p.ult >= a.UltMax {
		return
	}
	before := math.Floor(p.ult)
	p.ult = math.Min(a.UltMax, p.ult+n)
	if math.Floor(p.ult) != before {
		w.send(p.conn, map[string]any{"t": "ult", "v": math.Floor(p.ult)})
	}
}
