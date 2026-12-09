// Package skill is the skill book: which skills a character may learn (the client's J4), what learning
// does to the build, and the reset. Tables come from game.json (Rules); data/testdata/client_vectors.json
// holds the client's own answers to the learn check, and the tests replay them.
package skill

import (
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
)

// Def is one class skill.
type Def struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	MaxRank  int      `json:"maxRank"`
	Level    int      `json:"level"`
	Tier     int      `json:"tier"`
	Type     string   `json:"type"` // active, passive
	Requires []string `json:"requires"`
}

// Evolution upgrades a class skill once its parent is learned (the client's y2/pb).
type Evolution struct {
	ID      string `json:"id"`
	Job     string `json:"job"`
	Parent  string `json:"parent"`
	MaxRank int    `json:"maxRank"`
	Mod     Mod    `json:"mod"`
}

// Talent is one talent slot (b5): unlocked at Level, one of Options[job] choices.
type Talent struct {
	Level   int            `json:"level"`
	Options map[string]int `json:"options"`
}

type Rules struct {
	Classes    map[string][]Def `json:"classes"`
	Evolutions []Evolution      `json:"evolutions"`
	Talents    []Talent         `json:"talents"`
	// Points[tier-1][stage-1][level] is how many points that tier grants (the client's v5).
	Points [][][]int `json:"points"`

	byJob map[string]map[string]*Def
	evo   map[string]*Evolution
	tier  map[string]int // skill or evolution id -> tier whose points it spends (the client's Xoe)
}

func (r *Rules) Init() error {
	if len(r.Points) == 0 || len(r.Classes) == 0 {
		return fmt.Errorf("skill rules: missing tables")
	}
	r.byJob, r.evo, r.tier = map[string]map[string]*Def{}, map[string]*Evolution{}, map[string]int{}
	for job, defs := range r.Classes {
		r.byJob[job] = map[string]*Def{}
		for i := range defs {
			d := &defs[i]
			r.byJob[job][d.ID], r.tier[d.ID] = d, d.Tier
		}
	}
	for i := range r.Evolutions {
		e := &r.Evolutions[i]
		r.evo[e.ID] = e
	}
	for _, e := range r.Evolutions {
		r.tier[e.ID] = max(1, r.tier[e.Parent])
	}
	return nil
}

// Build is a character's learned skills and runes, in the client's shape (sent as welcome.build).
type Build struct {
	Skills map[string]int `json:"skills"`
	Runes  Runes          `json:"runes"`
}

type Runes struct {
	Slots []*string        `json:"slots"`
	Lv    map[string]int   `json:"lv"`
	Xp    map[string]int64 `json:"xp"`
}

func NewBuild() Build {
	return Build{Skills: map[string]int{}, Runes: Runes{Slots: []*string{nil}, Lv: map[string]int{}, Xp: map[string]int64{}}}
}

// Normalize fills the maps a stored or partial build may lack.
func (b *Build) Normalize() {
	if b.Skills == nil {
		b.Skills = map[string]int{}
	}
	if b.Runes.Slots == nil {
		b.Runes.Slots = []*string{nil}
	}
	if b.Runes.Lv == nil {
		b.Runes.Lv = map[string]int{}
	}
	if b.Runes.Xp == nil {
		b.Runes.Xp = map[string]int64{}
	}
}

// spent mirrors the client's V8: ranks spent in one tier.
func (r *Rules) spent(b Build, tier int) int {
	n := 0
	for id, rank := range b.Skills {
		if r.tier[id] == tier {
			n += rank
		}
	}
	return n
}

// Free mirrors the client's CC: unspent points of a tier at this level and stage.
func (r *Rules) Free(b Build, level, tier, stage int) int {
	if tier < 1 || tier > len(r.Points) {
		return 0
	}
	byStage := r.Points[tier-1]
	row := byStage[max(1, min(stage, len(byStage)))-1]
	return max(0, row[max(0, min(level, len(row)-1))]-r.spent(b, tier))
}

var talentRe = regexp.MustCompile(`^talent\.(\d)\.(\d)$`)

// CanLearn mirrors the client's J4: "" when the next rank of id may be learned, else why not.
func (r *Rules) CanLearn(job string, level, stage int, b Build, id string) string {
	if strings.HasPrefix(id, "talent.") {
		return r.canPickTalent(job, level, b, id)
	}
	if strings.HasPrefix(id, "awake.") {
		return "Awaken skills at the Ascension panel"
	}
	if e := r.evo[id]; e != nil {
		if e.Job != job {
			return "Not a skill of this job"
		}
		if b.Skills[id] >= e.MaxRank {
			return "Already at maximum rank"
		}
		if b.Skills[e.Parent] > 0 {
			if r.Free(b, level, r.tier[id], stage) < 1 {
				return "No skill points"
			}
			return ""
		}
		return "Learn " + r.byJob[job][e.Parent].Name + " first"
	}
	d := r.byJob[job][id]
	if d == nil {
		return "Not a skill of this job"
	}
	if b.Skills[id] >= d.MaxRank {
		return "Already at maximum rank"
	}
	if level < d.Level {
		return "Requires level " + strconv.Itoa(d.Level)
	}
	if d.Tier > stage {
		return "Requires stage " + strconv.Itoa(d.Tier) + ": finish its class quest"
	}
	for _, req := range d.Requires {
		if b.Skills[req] <= 0 {
			return "Requires " + r.byJob[job][req].Name
		}
	}
	if r.Free(b, level, d.Tier, stage) < 1 {
		return "No skill points"
	}
	return ""
}

// canPickTalent mirrors the client's F8.
func (r *Rules) canPickTalent(job string, level int, b Build, id string) string {
	m := talentRe.FindStringSubmatch(id)
	slot, choice := 0, 0
	if m != nil {
		slot, _ = strconv.Atoi(m[1])
		choice, _ = strconv.Atoi(m[2])
	}
	if slot < 1 || slot > len(r.Talents) {
		return "Unknown talent"
	}
	t := r.Talents[slot-1]
	opts, ok := t.Options[job]
	if !ok {
		opts = 3
	}
	if choice < 1 || choice > opts {
		return "Unknown talent"
	}
	if level < t.Level {
		return "Requires level " + strconv.Itoa(t.Level)
	}
	if b.Skills["talent."+m[1]] == choice {
		return "Already chosen"
	}
	return ""
}

// Learn applies an allowed learn: one more rank, or the talent choice for its slot.
func Learn(b *Build, id string) {
	if m := talentRe.FindStringSubmatch(id); m != nil {
		choice, _ := strconv.Atoi(m[2])
		b.Skills["talent."+m[1]] = choice
		return
	}
	b.Skills[id]++
}

// Reset refunds every skill point: skills and evolutions go, talents and awakenings stay.
func (r *Rules) Reset(b *Build) {
	maps.DeleteFunc(b.Skills, func(id string, _ int) bool { return r.tier[id] > 0 })
}
