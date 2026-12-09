// Package quest is the quest log: who may take which quest (the client's J2), objective progress, turn-in
// rewards, reputation and the class stage that class quests unlock (Nd). The quest list comes from
// game.json; data/testdata/client_vectors.json holds the client's own answers to the accept check.
package quest

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type Objective struct {
	Kind    string  `json:"kind"` // talk, visit, kill, loot, collect, discover, clear, boss
	NPC     string  `json:"npc"`
	Zone    string  `json:"zone"`
	Mob     string  `json:"mob"`
	Item    string  `json:"item"`
	Dungeon string  `json:"dungeon"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	R       float64 `json:"r"`
	N       int     `json:"n"`
	Chance  float64 `json:"chance"`
	Label   string  `json:"label"`
}

// Pair is the client's [key, amount] tuple (reward items and reputation, required reputation).
type Pair struct {
	Key string
	N   int
}

func (p *Pair) UnmarshalJSON(b []byte) error {
	var raw [2]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw[0], &p.Key); err != nil {
		return err
	}
	return json.Unmarshal(raw[1], &p.N)
}

type Reward struct {
	Exp   int64  `json:"exp"`
	Gold  int64  `json:"gold"`
	Items []Pair `json:"items"`
	Rep   []Pair `json:"rep"`
}

type Def struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Type       string      `json:"type"`
	Zone       string      `json:"zone"`
	Giver      string      `json:"giver"`
	Level      int         `json:"level"`
	Prereq     []string    `json:"prereq"`
	Repeat     string      `json:"repeat"` // once, day, always
	Job        string      `json:"job"`
	Stage      int         `json:"stage"`
	Rep        *Pair       `json:"rep"` // [faction, tier index] required
	Objectives []Objective `json:"objectives"`
	Reward     Reward      `json:"reward"`
}

// GiverID mirrors the client's tf: the NPC that hands the quest out and takes it back.
func (d *Def) GiverID() string {
	if d.Giver != "" {
		return d.Giver
	}
	return "lorekeeper:" + d.Zone
}

type Rules struct {
	MaxActive int               `json:"maxActive"` // the client's mx
	DailyMax  int               `json:"dailyMax"`  // nf
	RepTiers  []RepTier         `json:"repTiers"`  // zl
	RepCap    int               `json:"repCap"`    // I_
	Factions  map[string]string `json:"factions"`  // D_: id -> name
	List      []Def             `json:"list"`      // em

	byID map[string]*Def
}

type RepTier struct {
	Name string `json:"name"`
	At   int    `json:"at"`
}

func (r *Rules) Init() error {
	if len(r.List) == 0 || r.MaxActive == 0 || len(r.RepTiers) == 0 {
		return fmt.Errorf("quest rules: missing tables")
	}
	r.byID = make(map[string]*Def, len(r.List))
	for i := range r.List {
		r.byID[r.List[i].ID] = &r.List[i]
	}
	return nil
}

func (r *Rules) Def(id string) *Def { return r.byID[id] }

// State is a character's quest log, in the client's shape (sent as quests.q).
type State struct {
	Active map[string]*Active `json:"active"`
	Done   map[string]Done    `json:"done"`
	Hist   []Hist             `json:"hist"`
	Fs     []string           `json:"fs"`
}

type Active struct {
	P  []int `json:"p"`
	At int64 `json:"at"`
}

type Done struct {
	N   int   `json:"n"`
	Day int64 `json:"day"`
}

type Hist struct {
	ID string `json:"id"`
	At int64  `json:"at"`
}

const histMax = 50 // the client's jce

func NewState() State {
	return State{Active: map[string]*Active{}, Done: map[string]Done{}, Hist: []Hist{}, Fs: []string{}}
}

// Normalize fills missing maps and drops quests or progress the current quest list doesn't know.
func (r *Rules) Normalize(s *State) {
	if s.Active == nil {
		s.Active = map[string]*Active{}
	}
	if s.Done == nil {
		s.Done = map[string]Done{}
	}
	if s.Hist == nil {
		s.Hist = []Hist{}
	}
	if s.Fs == nil {
		s.Fs = []string{}
	}
	for id, a := range s.Active {
		d := r.byID[id]
		if d == nil || a == nil {
			delete(s.Active, id)
			continue
		}
		p := make([]int, len(d.Objectives))
		for i := range p {
			if i < len(a.P) {
				p[i] = max(0, min(a.P[i], d.Objectives[i].N))
			}
		}
		a.P = p
	}
}

// Day mirrors the client's Eq: the UTC day number of a time in ms.
func Day(ms int64) int64 { return int64(math.Floor(float64(ms) / 86_400_000)) }

// RepTier mirrors the client's ow.
func (r *Rules) RepTier(points int) int {
	t := 0
	for t+1 < len(r.RepTiers) && points >= r.RepTiers[t+1].At {
		t++
	}
	return t
}

func (r *Rules) dailiesLeft(s State, now int64) int {
	n := 0
	for id, d := range s.Done {
		if q := r.byID[id]; q != nil && q.Type == "daily" && d.Day == Day(now) {
			n++
		}
	}
	return max(0, r.DailyMax-n)
}

// CanAccept mirrors the client's J2: "" when the quest may be taken, else why not.
func (r *Rules) CanAccept(q *Def, s State, level int, rep map[string]int, now int64, job string) string {
	if s.Active[q.ID] != nil {
		return "You already have this quest"
	}
	if q.Job != "" && job != q.Job {
		return "Only for another class"
	}
	if len(s.Active) >= r.MaxActive {
		return "You can have at most " + strconv.Itoa(r.MaxActive) + " quests at once"
	}
	if level < q.Level {
		return "Requires level " + strconv.Itoa(q.Level)
	}
	for _, id := range q.Prereq {
		if _, ok := s.Done[id]; !ok {
			name := id
			if p := r.byID[id]; p != nil {
				name = p.Name
			}
			return `First complete "` + name + `"`
		}
	}
	if q.Rep != nil && r.RepTier(rep[q.Rep.Key]) < q.Rep.N {
		f := r.Factions[q.Rep.Key]
		if f == "" {
			f = q.Rep.Key
		}
		return "Requires " + r.RepTiers[q.Rep.N].Name + " reputation with " + f
	}
	d, done := s.Done[q.ID]
	if done && q.Repeat == "once" {
		return "Already completed"
	}
	if done && q.Repeat == "day" && d.Day >= Day(now) {
		return "Completed today: available again after midnight (UTC)"
	}
	if q.Type == "daily" && r.dailiesLeft(s, now) == 0 {
		return "You have completed all " + strconv.Itoa(r.DailyMax) + " daily quests for today: more after midnight (UTC)"
	}
	return ""
}

func (r *Rules) Accept(s *State, q *Def, now int64) {
	s.Active[q.ID] = &Active{P: make([]int, len(q.Objectives)), At: now}
}

// Advance adds gain(objective) to every unfinished objective of every active quest and returns the
// quests that changed.
func (r *Rules) Advance(s *State, gain func(o *Objective) int) []string {
	var changed []string
	for id, a := range s.Active {
		q := r.byID[id]
		moved := false
		for i := range q.Objectives {
			o := &q.Objectives[i]
			if a.P[i] >= o.N {
				continue
			}
			if g := gain(o); g > 0 {
				a.P[i], moved = min(o.N, a.P[i]+g), true
			}
		}
		if moved {
			changed = append(changed, id)
		}
	}
	return changed
}

// Ready mirrors the client's DP: every objective met.
func (r *Rules) Ready(s State, q *Def) bool {
	a := s.Active[q.ID]
	if a == nil {
		return false
	}
	for i, o := range q.Objectives {
		if a.P[i] < o.N {
			return false
		}
	}
	return true
}

// TurnIn closes a ready quest and returns its reward. "always" quests pay reputation only (the client's
// X9 hides their EXP and gold).
func (r *Rules) TurnIn(s *State, q *Def, now int64) Reward {
	delete(s.Active, q.ID)
	s.Done[q.ID] = Done{N: s.Done[q.ID].N + 1, Day: Day(now)}
	s.Hist = append([]Hist{{ID: q.ID, At: now}}, s.Hist...)
	if len(s.Hist) > histMax {
		s.Hist = s.Hist[:histMax]
	}
	rw := q.Reward
	if q.Repeat == "always" {
		rw.Exp, rw.Gold, rw.Items = 0, 0, nil
	}
	return rw
}

// AddRep applies reputation, capped like the client (I_).
func (r *Rules) AddRep(rep map[string]int, gains []Pair) {
	for _, g := range gains {
		rep[g.Key] = min(r.RepCap, rep[g.Key]+g.N)
	}
}

// Stage mirrors the client's Nd: 1 plus each consecutive class trial (prog_<job>_2, _3, ...) completed.
func Stage(job string, s State, stages int) int {
	t := 1
	for t < stages {
		if _, ok := s.Done["prog_"+job+"_"+strconv.Itoa(t+1)]; !ok {
			break
		}
		t++
	}
	return t
}

// IsTrial reports whether a quest is a class trial (it raises the stage when done).
func IsTrial(id string) bool { return strings.HasPrefix(id, "prog_") }
