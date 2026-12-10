package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/journal"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
)

// profLv is one profession's level and experience (the client's prof[name]).
type profLv struct {
	Lv int `json:"lv"`
	Xp int `json:"xp"`
}

// lifeState is the part of the client's life object the server owns: profession levels, today's energy and
// the dishes being eaten. The rest of the object (home, season, cosmetics...) is sent from the client's
// defaults until its milestone exists.
// shortcut: prof, energy, food, rw, rift, drift, gp, home and season are saved; the other life sub-objects are rebuilt empty on every join.
type lifeState struct {
	Prof   map[string]profLv `json:"prof"`
	Energy struct {
		N   int   `json:"n"`
		Day int64 `json:"day"`
	} `json:"energy"`
	Food map[string]profession.Eaten `json:"food"`
	RW   struct {
		Day int64 `json:"day"`
		WB  int   `json:"wb"`  // world boss rewards taken that day
		Pot int   `json:"pot"` // potion upgrade level
		SD  int64 `json:"sd"`  // day the daily upgrade stones were taken
		// Daily dungeon instance entries (journal.go): used today, whether the player spends them, dungeons cleared once.
		DG      int      `json:"dg"`
		RD      int      `json:"rd"` // raid clears rewarded today (raid.go)
		NoClaim bool     `json:"noclaim"`
		First   []string `json:"first"`
	} `json:"rw"`
	J  journal.State `json:"journal"` // missions, counters, achievements, login streak, codex (journal.go)
	GP gpState       `json:"gp"`      // Guild Points (guildeco.go)

	Home        homeState         `json:"home"`   // furniture, garden, rest (home.go)
	Season      seasonState       `json:"season"` // the season pass (season.go)
	SeasonLogin int64             `json:"sld"`    // day of the last season login credit
	Auras       []string          `json:"auras"`  // glows owned (bought, or from the season pass)
	Titles      []string          `json:"titles"`
	Act         actState          `json:"act"`           // activity points and the blessing (cosmetic.go)
	Cos         cosState          `json:"cos"`           // dyes and boss outfit
	Aura        string            `json:"aura"`          // the glow worn
	AFK         afkState          `json:"afk"`           // Auto AFK (afk.go)
	SE          seState           `json:"se"`            // Server Event tabs (serverevent.go)
	Looks       []string          `json:"looks"`         // armour and helmets worn once: the wardrobe (serverevent.go)
	Tmog        map[string]string `json:"tmog"`          // look worn per slot over the real gear
	TmogOrig    map[string][2]int `json:"tmogo"`         // the creation look of a slot while a wardrobe look hides it
	DM          dmState           `json:"dm"`            // Red Diamonds gathered today (crystal.go)
	SK          int64             `json:"sk"`            // end of the last guild siege joined (life.ev.sk, siege.go)
	Rift        riftSave          `json:"rift"`          // Endless Rift record and paid floors (rift.go)
	Drift       driftSave         `json:"drift"`         // Daily Rift attempt and milestones (rift.go)
	Pro         *proSave          `json:"pro,omitempty"` // the prologue (prologue.go); nil on a character that never had one
}

const (
	maxProfXp = 1_000_000_000 // kDe's cap on stored experience
	lifeCue   = "life"
)

var (
	errNoEnergy    = errors.New("Not enough energy")
	errNoMaterials = errors.New("Not enough materials")
	errUnknownDish = errors.New("Unknown dish")                                            // the client's unknownDish
	errNotFood     = errors.New("Cannot be eaten")                                         // notEaten
	errForgeLevel  = errors.New("Choose the level of the gear: 10 to 200, in steps of 10") // forgeLevel
	errForgePicks  = errors.New("Pick 1 to 5 different sub-stats")
	errForgeItem   = errors.New("That cannot be forged by your class")
	errForgeProofs = errors.New("Offer proofs in tens, up to 200")
)

// loadLife reads the stored life state; anything out of range starts over at its default (the client's kDe)
// rather than blocking the join. Dishes already worn off are dropped.
func (w *World) loadLife(p *Player, raw []byte) {
	l := lifeState{}
	l.Energy.N = profession.EnergyMax // the client's default when nothing was spent
	l.GP = newGP()
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &l)
	}
	rules := w.deps.Data.Life
	clean := map[string]profLv{}
	for _, name := range rules.Profs {
		v := l.Prof[name]
		if v.Lv < 1 || v.Lv > profession.MaxLevel {
			v.Lv = 1
		}
		if v.Xp < 0 || v.Xp > maxProfXp {
			v.Xp = 0
		}
		clean[name] = v
	}
	l.Prof = clean
	if l.Energy.N < 0 || l.Energy.N > profession.EnergyMax {
		l.Energy.N, l.Energy.Day = profession.EnergyMax, 0
	}
	food := map[string]profession.Eaten{}
	now := w.nowMs()
	for kind, e := range l.Food {
		if _, ok := rules.Foods[kind]; ok && e.T >= 1 && e.T <= len(rules.Foods[kind].V) && e.Until > now {
			food[kind] = e
		}
	}
	l.Food = food
	if l.GP.B == nil {
		l.GP.B = map[string]int{}
	}
	w.cleanHome(&l.Home)
	l.Auras, l.Titles = slices.DeleteFunc(slices.Clone(l.Auras), func(s string) bool { return s == "" }), slices.Clone(l.Titles)
	if l.Auras == nil {
		l.Auras = []string{}
	}
	if l.Titles == nil {
		l.Titles = []string{}
	}
	p.life = l
	w.seasonSync(p)
	p.loadCosmetics(&rules.Cosmetics)
	w.loadSE(p)
	p.refreshFood(rules, now)
}

// refreshFood recomputes the stat buffs of the dishes still active.
func (p *Player) refreshFood(rules *profession.Rules, now int64) {
	p.buffs = rules.Buffs(p.life.Food, now)
}

// applyFood adds the dish buffs to freshly computed stats (the client's lDe): flat for atk, matk, maxHp and
// def, a percent on the move multiplier for drinks.
func (p *Player) applyFood() {
	for _, b := range p.buffs {
		if b.Mul {
			p.stats.MoveMul *= 1 + b.V/100
		} else if f := statField(&p.stats, b.Stat); f != nil {
			*f += b.V
		}
	}
}

// sendLife sends the whole life object: the client's defaults with the server-owned parts filled in.
func (w *World) sendLife(p *Player) {
	var out map[string]any
	if json.Unmarshal(w.deps.Data.Life.Empty, &out) != nil {
		return
	}
	out["prof"], out["energy"], out["food"], out["gp"] = p.life.Prof, p.life.Energy, p.life.Food, p.life.GP
	out["afk"] = p.life.AFK
	out["dm"] = map[string]any{"day": p.life.DM.Day, "g": p.life.DM.G, "fd": max(0, p.shop.FreeDay-1)}
	if ev, ok := out["ev"].(map[string]any); ok {
		ev["sk"] = p.life.SK
	}
	if p.life.Pro != nil {
		out["pro"] = p.life.Pro
	}
	out["home"], out["season"], out["auras"], out["titles"] = p.life.Home, p.life.Season, p.life.Auras, p.life.Titles
	out["act"], out["cos"], out["aura"] = p.life.Act, p.life.Cos, p.life.Aura
	out["se"], out["looks"], out["tmog"] = p.life.SE, p.life.Looks, p.life.Tmog
	if rw, ok := out["rw"].(map[string]any); ok { // rw: day counters, dungeon entries and the rift record (rift.go)
		rw["day"], rw["wb"], rw["pot"] = p.life.RW.Day, p.life.RW.WB, p.life.RW.Pot
		rw["rd"] = p.life.RW.RD
		w.rwFill(p, rw)
		w.riftFill(p, out)
	}
	w.send(p.conn, map[string]any{"t": "life", "life": out})
}

// tickFood drops dishes that wore off and refreshes stats when one did.
func (w *World) tickFood(p *Player, now int64) {
	changed := false
	for kind, e := range p.life.Food {
		if e.Until <= now {
			delete(p.life.Food, kind)
			changed = true
		}
	}
	if !changed {
		return
	}
	p.refreshFood(w.deps.Data.Life, now)
	p.recalcStats(w.deps.Data)
	w.sendStats(p)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

// energyLeft is the energy the player has now (the client's sx).
func (p *Player) energyLeft(now int64) int {
	return profession.EnergyLeft(p.life.Energy.N, p.life.Energy.Day, now)
}

// gainProf adds profession experience and levels up (the client's level loop over K$).
func (p *Player) gainProf(prof string, xp int) {
	v := p.life.Prof[prof]
	v.Lv, v.Xp = profession.AddXP(v.Lv, v.Xp, xp)
	p.life.Prof[prof] = v
}

func (w *World) refuseLife(p *Player, err error) {
	w.send(p.conn, map[string]any{"t": "no", "why": err.Error(), "a": lifeCue}) // "a" ties it to the client's pending cook/forge
}

// lifeOp handles {t:"life", op}: "cook" (food, tier), "forge" (base, ilvl, stats, proofs) and "fish" (no params).
func (w *World) lifeOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "cook":
		err = w.cook(p, in.Food, in.Tier)
	case "forge":
		err = w.forge(p, in)
	case "fish":
		err = w.fish(p)
	case "home":
		err = w.homeEnter(p, in.Name)
	case "leave":
		err = w.homeLeave(p)
	case "place":
		err = w.homePlace(p, in)
	case "pickup":
		err = w.homePickup(p, in)
	case "rest":
		err = w.homeRest(p)
	case "plant":
		err = w.homePlant(p, in)
	case "harvest":
		err = w.homeHarvest(p, in)
	case "buy":
		err = w.homeBuy(p, in.Base)
	case "claim":
		err = w.seasonClaim(p, in.Level)
	case "dye", "undye", "buydye", "wear", "aura", "buyaura", "bless", "reroll":
		err = w.cosOp(p, in)
	case "dgclaim":
		w.dgClaim(p, in.On)
	case "se", "look":
		err = w.seOp(p, in)
	default:
		err = errNotUsable
	}
	if err != nil {
		w.refuseLife(p, err)
	}
}

// tinker is the workshop: make n pieces of a recipe (the client's Fde, at most 99, capped by the bag).
func (w *World) tinker(p *Player, recipe string, n int) error {
	rc, ok := w.deps.Data.Life.Recipes[recipe]
	if !ok {
		return errNotUsable
	}
	if n < 1 || n > profession.WorkshopMax {
		return item.ErrBadAmount
	}
	n = min(n, rc.WorkshopMakes(p.bag.CountBase))
	if n < 1 {
		return errNoMaterials
	}
	trial := p.bag.Clone()
	if trial.TakeBase(rc.Mat, n*rc.Per) != nil || rc.Add != nil && trial.TakeBase(rc.Add.Mat, n*rc.Add.Per) != nil {
		return errNoMaterials
	}
	if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{{Base: rc.Out, Ilvl: 1, Aff: []item.Affix{}, Qty: n}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	w.track(p, "craft", 1)
	w.save(p.char.ID, p.progress())
	return nil
}

// cook turns 5 herbs and 5 fish of a tier into one dish (the client's ox), anywhere.
func (w *World) cook(p *Player, food string, tier int) error {
	d := w.deps.Data
	f, ok := d.Life.Foods[food]
	if !ok || tier < 1 || tier > len(f.V) {
		return errUnknownDish
	}
	trial := p.bag.Clone()
	for _, m := range d.Life.CookCosts(tier) {
		if trial.TakeBase(m.Base, m.Qty) != nil {
			return errNoMaterials
		}
	}
	dish := []item.Item{{Base: profession.DishID(food, tier), Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}
	added, lost := d.Items.Add(&trial, dish, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	w.sendInv(p)
	w.track(p, "cook", 1)
	w.save(p.char.ID, p.progress())
	return nil
}

// eat consumes one dish and starts its 30-minute buff (the client's Q$ and lDe); an active dish of the
// same kind is replaced.
func (w *World) eat(p *Player, uid string) error {
	it, ok := p.bag.Peek(uid)
	if !ok {
		return item.ErrNoItem
	}
	kind, tier, ok := w.deps.Data.Life.Dish(it.Base)
	if !ok {
		return errNotFood
	}
	if _, err := p.bag.Take(uid, 1); err != nil {
		return err
	}
	now := w.nowMs()
	p.life.Food[kind] = profession.Eaten{T: tier, Until: now + profession.FoodMs}
	p.refreshFood(w.deps.Data.Life, now)
	p.recalcStats(w.deps.Data)
	p.hpDirty = true
	w.sendStats(p)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// forge makes a piece of gear from materials and gold: the rarity rolls by smithing level and proofs, the
// requested sub-stats hold half the time (the client's dDe, hDe, fDe).
func (w *World) forge(p *Player, in Input) error {
	d := w.deps.Data
	rules, items := d.Life, d.Items
	step := rules.Step(in.Ilvl)
	switch {
	case step == nil:
		return errForgeLevel
	case !profession.Forgeable(items, in.Base, p.char.Job):
		return errForgeItem
	case !profession.ValidPicks(items.StatKeys, in.Stats):
		return errForgePicks
	case in.Proofs < 0 || in.Proofs > profession.ProofMax*profession.ProofStep || in.Proofs%profession.ProofStep != 0:
		return errForgeProofs
	case p.char.Gold < step.Gold:
		return errNoGold
	}
	trial := p.bag.Clone()
	for _, m := range step.Mats {
		if trial.TakeBase(m.Base, m.Qty) != nil {
			return errNoMaterials
		}
	}
	if in.Proofs > 0 && trial.TakeBase(rules.Proof, in.Proofs) != nil {
		return fmt.Errorf("Needs %d %s", in.Proofs, items.Def(rules.Proof).Name)
	}
	smith := p.life.Prof["smithing"].Lv
	rng := w.deps.Rand.Float64
	rar := profession.PickRarity(smith, rng(), profession.ProofBonus(in.Proofs))
	stats, kept := profession.PickStats(items.StatKeys, in.Stats, profession.Slots(rar), rng)
	aff := make([]item.Affix, len(stats))
	for i, s := range stats {
		aff[i] = profession.Affix(items, s, step.Ilvl, rar, rng)
	}
	made := items.Assemble(in.Base, rar, step.Ilvl, aff)
	added, lost := items.Add(&trial, []item.Item{made}, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag, p.char.Gold = trial, p.char.Gold-step.Gold
	p.gainProf("smithing", profession.SmithXP(step.Ilvl, rar))
	held := 0
	for _, k := range kept {
		if k {
			held++
		}
	}
	rname := rarityName(rar)
	text := fmt.Sprintf("You forged a %s %s.", rname, items.Def(in.Base).Name)
	text += fmt.Sprintf(" Sub-stats: %d of your %d picks held; the other slots rolled at random.", held, len(in.Stats))
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	w.sys(p, "upgrade_ok", text)
	w.track(p, "forge", 1)
	w.sendInv(p)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// rarityName is the client's Gs table.
func rarityName(rar int) string {
	names := []string{"Common", "Uncommon", "Rare", "Epic", "Legendary", "Mythic", "Divine"}
	if rar < 0 || rar >= len(names) {
		return ""
	}
	return names[rar]
}

// gateText is the client's gateMine/gateHerb/gateFish message.
func gateText(prof string, need, tier, have int, mat string) error {
	verb := map[string]string{"mining": "mine", "herbalism": "gather", "fishing": "catch"}[prof]
	title := strings.ToUpper(prof[:1]) + prof[1:]
	return fmt.Errorf("Requires %s level %d to %s %s (tier %d). Your %s is level %d.", title, need, verb, mat, tier, title, have)
}
