package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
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
	for len(p.asc.Loadouts) < loadoutSlots { // the client lists every slot, empty ones as null
		p.asc.Loadouts = append(p.asc.Loadouts, nil)
	}
	if w.deps.Data.Abilities.Asc.Path(p.asc.Path, p.char.Job) == nil { // the client's v7e drops foreign paths
		p.asc.Path = ""
	}
}

func (w *World) sendAsc(p *Player) {
	w.send(p.conn, map[string]any{"t": "asc", "asc": p.asc, "ult": math.Floor(p.ult)})
}

// ascOp handles {t:"asc", op}: "path" (id) needs level 70 and the third class stage (the client's H_e:
// level >= yo && stage >= j4); "mastery" (stat) spends a point; "mreset" buys the points back.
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
			w.ascChanged(p)
			return nil
		case "mastery":
			return w.addMastery(p, in.Stat)
		case "mreset":
			spent := skill.MasterySpent(p.asc.Mastery)
			if spent == 0 {
				return errNothingToReset
			}
			price := skill.MasteryResetGold(spent)
			if p.char.Gold < price {
				return errNoGold
			}
			p.char.Gold -= price
			p.asc.Mastery = map[string]int{}
			w.ascChanged(p)
			w.sendInv(p)
			return nil
		case "awaken":
			return w.awaken(p, in.Key)
		case "save":
			return w.saveLoadout(p, in.Slot2, in.Name)
		case "load":
			return w.loadLoadout(p, in.Slot2)
		}
		return errNotYet
	}()
	if err != nil {
		w.refuse(p, err)
	}
}

var (
	errNothingToReset = errors.New("Nothing to reset")
	errNoMasteryPoint = errors.New("No mastery points left")
	errMasteryCapped  = errors.New("This stat is at its cap for now")
	errUnknownStat    = errors.New("Unknown stat")
)

// addMastery spends one point on a stat (the client's mastery button: points left, stat under its cap).
func (w *World) addMastery(p *Player, stat string) error {
	a := &w.deps.Data.Abilities.Asc
	switch {
	case p.char.Level < a.Level:
		return fmt.Errorf("Mastery opens at level %d", a.Level)
	case !slices.Contains(a.MasteryStats, stat):
		return errUnknownStat
	case a.MasteryPoints(p.char.Level, p.asc.Extra)-skill.MasterySpent(p.asc.Mastery) < 1:
		return errNoMasteryPoint
	case p.asc.Mastery[stat] >= a.MasteryCap(p.char.Level):
		return errMasteryCapped
	}
	p.asc.Mastery[stat]++
	w.ascChanged(p)
	return nil
}

// ascChanged recomputes stats and sends and saves the ascension after a change.
func (w *World) ascChanged(p *Player) {
	p.recalcStats(w.deps.Data)
	w.sendStats(p)
	w.sendAsc(p)
	w.save(p.char.ID, p.progress())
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
	a.ApplyMastery(p.asc.Mastery, func(k string) *float64 { return statField(&p.stats, k) })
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

var errAwake = errors.New("Already awakened")

// awaken mirrors the client's awakening card: an active class skill at max rank, of a stage reached,
// for 10 essences of that stage and the level's gold (gC). The awakened form replaces the skill (IR).
func (w *World) awaken(p *Player, id string) error {
	d := w.deps.Data
	i := slices.IndexFunc(d.Skills.Classes[p.char.Job], func(s skill.Def) bool { return s.ID == id && s.Type == "active" })
	if i < 0 {
		return errNoSkill
	}
	def := d.Skills.Classes[p.char.Job][i]
	essence, need := fmt.Sprintf("essence_%d", def.Tier), d.Abilities.AwakenCost.Essence
	gold := skill.AwakenGold(p.char.Level)
	switch {
	case p.char.Level < d.Abilities.Asc.Level:
		return fmt.Errorf("Awakening opens at level %d", d.Abilities.Asc.Level)
	case slices.Contains(p.asc.Awake, id):
		return errAwake
	case def.Tier > p.char.Stage:
		return fmt.Errorf("Reach class stage %d first", def.Tier)
	case p.build.Skills[id] < def.MaxRank:
		return fmt.Errorf("Raise it to rank %d first", def.MaxRank)
	case p.bag.CountBase(essence) < need:
		return fmt.Errorf("Needs %d %s", need, d.Items.Def(essence).Name)
	case p.char.Gold < gold:
		return errNoGold
	}
	if err := p.bag.TakeBase(essence, need); err != nil {
		return err
	}
	p.char.Gold -= gold
	p.asc.Awake = append(p.asc.Awake, id)
	w.sendInv(p)
	w.sendAsc(p)
	w.save(p.char.ID, p.progress())
	return nil
}
