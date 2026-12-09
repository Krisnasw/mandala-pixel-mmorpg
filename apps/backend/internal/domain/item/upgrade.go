package item

import "math"

// Gear upgrades, scrolls and dismantling, ported from the client bundle (names in comments). These are
// small tuning tables the bundle defines inline; they are not in game.json.
// shortcut: hand-ported (no extract hook), re-check them when the client bundle is replaced.

const (
	MaxUpgrade       = 10  // MAX_UPGRADE (up_1)
	DailyStones      = 10  // L5: stones in the daily gift
	HighScrollLevel  = 90  // HIGH_SCROLL_BOSS_LEVEL (tA): bosses from here can drop Dark and Light scrolls
	HighScrollChance = 0.2 // HIGH_SCROLL_DROP (mLe)
	StoneItem        = "upgrade_stone"
	ScrapItem        = "gear_scrap" // Pc
)

// UpgradeChance is UPGRADE_CHANCE (bB): percent success of the attempt that takes an item from +i.
var UpgradeChance = [MaxUpgrade]float64{100, 95, 90, 80, 70, 60, 50, 40, 30, 20}

// DepthScrollDrop is DEPTH_SCROLL_DROP (M3): the chance of an element scroll per kill in the Depths.
var DepthScrollDrop = map[string]float64{"normal": 0.005, "elite": 0.1, "boss": 1}

// BossScroll is BOSS_SCROLL (gO): the scroll a dungeon difficulty or a world boss gives.
var BossScroll = map[string]string{"normal": "scroll_advanced", "hard": "scroll_advanced",
	"nightmare": "scroll_rare", "armageddon": "scroll_rare", "world": "scroll_rare"}

var elementScrolls = []string{"scroll_fire", "scroll_water", "scroll_lightning", "scroll_earth", "scroll_wind"} // ELEMENT_SCROLLS (kT)

// runeElements is the client's zu, the order weighted picks walk.
var runeElements = []string{"fire", "water", "lightning", "earth", "wind", "dark", "light"}

type scrollRule struct {
	fixed          string // a scroll of one element
	xpDup, bonusXp int64
	preferNew      bool
}

// scrolls is the client's y0e: what each scroll gives a rune.
var scrolls = map[string]scrollRule{
	"scroll_fire": {fixed: "fire", xpDup: 60}, "scroll_water": {fixed: "water", xpDup: 60},
	"scroll_lightning": {fixed: "lightning", xpDup: 60}, "scroll_earth": {fixed: "earth", xpDup: 60},
	"scroll_wind": {fixed: "wind", xpDup: 60}, "scroll_dark": {fixed: "dark", xpDup: 60},
	"scroll_light":    {fixed: "light", xpDup: 60},
	"scroll_random":   {xpDup: 60},
	"scroll_advanced": {xpDup: 150, bonusXp: 60},
	"scroll_rare":     {xpDup: 300, bonusXp: 120, preferNew: true},
}

// IsScroll reports whether base is a rune scroll the server can read.
func IsScroll(base string) bool { _, ok := scrolls[base]; return ok }

// ScrollElement is the fixed element of a Dark or Light scroll ("" for the others).
func ScrollElement(base string) string { return scrolls[base].fixed }

// ScrollRead is the result of reading one scroll (the client's lLe).
type ScrollRead struct {
	El    string
	IsNew bool
	Xp    int64
}

// ReadScroll mirrors lLe: pick the element and the experience; owned says whether a rune is already known.
func ReadScroll(rng Rand, base string, owned func(string) bool) (ScrollRead, bool) {
	s, ok := scrolls[base]
	if !ok {
		return ScrollRead{}, false
	}
	pool := []string{s.fixed}
	if s.fixed == "" {
		pool = runeElements[:5]
		if s.preferNew {
			var fresh []string
			for _, e := range pool {
				if !owned(e) {
					fresh = append(fresh, e)
				}
			}
			if len(fresh) > 0 {
				pool = fresh
			}
		}
	}
	el := pool[len(pool)-1]
	o := rng.Float64() * float64(len(pool)) // every weight is 1
	for _, e := range pool {
		if o--; o < 0 {
			el = e
			break
		}
	}
	r := ScrollRead{El: el, IsNew: !owned(el)}
	if r.IsNew {
		r.Xp = s.bonusXp
	} else {
		r.Xp = s.xpDup
	}
	return r, true
}

// RollDepthScroll mirrors bBe: an element scroll with the kill kind's chance (a boss always drops one).
func RollDepthScroll(rng Rand, kind string, rate float64) (Item, bool) {
	chance := 1.0
	if kind != "boss" {
		chance = math.Min(1, DepthScrollDrop[kind]*rate)
	}
	if rng.Float64() >= chance {
		return Item{}, false
	}
	return plain(elementScrolls[int(math.Floor(rng.Float64()*float64(len(elementScrolls))))], 1), true
}

// Gold by item level band: the client's fB.
var goldBands = []struct {
	UpTo     int
	From, To float64
}{{30, 5000, 50000}, {60, 10000, 60000}, {90, 15000, 80000}, {120, 20000, 200000}, {150, 35000, 350000}, {200, 50000, 550000}}

// UpgradeCost mirrors Hz (Mle for gold, xle and vle for stones): the cost of taking an item from +up to +up+1.
func UpgradeCost(up, ilvl int) (gold int64, stones int) {
	e := up + 1
	t := goldBands[len(goldBands)-1]
	for _, b := range goldBands {
		if ilvl <= b.UpTo {
			t = b
			break
		}
	}
	if e <= 1 {
		gold = int64(jsRound(t.From / 2))
	} else {
		gold = int64(jsRound((t.From+(t.To-t.From)*float64(min(10, e)-2)/8)/1000) * 1000)
	}
	tier := 10
	if e <= 4 {
		tier = 1
	} else if e <= 7 {
		tier = 4
	}
	return gold, tier * max(1, ilvl/10)
}

// Scrap mirrors g_: the Gear Scrap an item dismantles into.
func Scrap(it Item) int { return 1 + max(0, it.Ilvl)/20 }

// DungeonStones mirrors ece: the upgrade stones a dungeon boss kill gives, by its level.
func DungeonStones(level int) int { return 3 + max(0, level)/25 }
