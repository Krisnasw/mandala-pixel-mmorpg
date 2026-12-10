package world

import (
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	monsterIDBase   = 1 << 30 // monster ids never collide with character ids
	playerRadius    = 10      // the client's collision half-size
	corpseMs        = 3000    // how long a dead monster stays visible
	idleWanderSpeed = 0.4     // fraction of a monster's speed while wandering
	returnSpeed     = 1.6     // fraction of its speed while walking home after a leash break
	reachSlack      = 12      // extra reach so a hit at the edge of range is not lost to rounding
	monsterCritPct  = 5
	monsterCritDmg  = 1.5
)

type monsterState int

const (
	idle monsterState = iota
	chase
	returning
	dead
)

type monster struct {
	id               int64
	def              *gamedata.Monster
	area             gamedata.SpawnArea
	stage            int           // a dungeon run's stage + 1; 0 elsewhere
	swings           int           // attacks made: steps through a boss's pattern
	world            bool          // a world boss
	event            bool          // a world event mob (wevent.go): no respawn, gone after its corpse fades
	owner            int64         // a boss add: the boss that called it (0 for everyone else)
	fightAt          int64         // when this fight began (first chase tick); 0 while not fighting
	enraged          bool          // the boss's enrage timer ran out (boss.go)
	dmg              map[int64]int // world boss: damage dealt by each character this life
	x, y             float64
	homeX, homeY     float64
	dir              int
	hp               int
	state            monsterState
	target           int64
	wanderX, wanderY float64
	nextWander       int64
	nextAttack       int64
	windupUntil      int64
	hideAt           int64
	respawnAt        int64
	visible          bool
	moved, moving    bool
	hpDirty          bool
	fx               effects
}

func (m *monster) alive() bool { return m.state != dead }

func (m *monster) dropTarget() {
	if m.state == chase {
		m.state, m.target, m.windupUntil = returning, 0, 0
	}
}

func (z *zone) spawn(m *monster) {
	m.x, m.y = z.randomPoint(m.area)
	m.homeX, m.homeY = m.x, m.y
	m.wanderX, m.wanderY = m.x, m.y
	m.hp, m.state, m.target, m.visible = m.def.HP, idle, 0, true
	m.windupUntil, m.nextAttack = 0, 0
	m.fx, m.dmg, m.fightAt, m.enraged = effects{}, nil, 0, false
	m.moved, m.hpDirty = true, true // viewers that never saw it die get its new place and full HP
}

func (z *zone) tickMonster(m *monster, now int64, dt float64) {
	m.moving = false
	if m.alive() {
		z.tickMonsterEffects(m, now)
		if m.fx.stunned() {
			return
		}
		if f := m.fx.byID("fear"); f != nil && m.state != dead {
			z.flee(m, f.src, dt)
			return
		}
	}
	if m.event && z.tickEventMob(m, now, dt) {
		return
	}
	switch m.state {
	case dead:
		if m.visible && now >= m.hideAt {
			m.visible = false
		}
		if m.owner != 0 && now >= m.hideAt { // a boss add is gone for good
			delete(z.monsters, m.id)
		} else if now >= m.respawnAt {
			z.spawn(m)
		}
	case idle:
		z.idle(m, now, dt)
	case returning:
		m.hp, m.hpDirty = m.def.HP, true // a leash break resets the fight
		z.resetFight(m)
		z.walk(m, m.homeX, m.homeY, m.def.Speed*returnSpeed*dt)
		if math.Hypot(m.x-m.homeX, m.y-m.homeY) < 2 {
			m.state, m.nextWander = idle, now+2000
		}
	case chase:
		z.chase(m, now, dt)
	}
}

func (z *zone) idle(m *monster, now int64, dt float64) {
	if m.def.Aggro > 0 {
		if p := z.nearestPlayer(m.x, m.y, m.def.Aggro); p != nil {
			m.state, m.target = chase, p.char.ID
			return
		}
	}
	if now >= m.nextWander {
		m.wanderX, m.wanderY = z.randomPoint(m.area)
		m.nextWander = now + 3000 + z.w.deps.Rand.Int64N(5000)
	}
	z.walk(m, m.wanderX, m.wanderY, m.def.Speed*idleWanderSpeed*dt)
}

// chase follows the target and attacks with a wind-up; a player who steps out of reach during the
// wind-up dodges the hit.
func (z *zone) chase(m *monster, now int64, dt float64) {
	p := z.players[m.target]
	if p == nil || !p.alive() || math.Hypot(m.x-m.homeX, m.y-m.homeY) > m.def.Leash || z.inTown(p.x, p.y) {
		m.dropTarget()
		return
	}
	z.enrageCheck(m, now)
	atk := m.def.AttackAt(float64(m.hp)/float64(max(1, m.def.HP)), m.swings)
	reach := atk.Range + playerRadius
	dist := math.Hypot(p.x-m.x, p.y-m.y)
	switch {
	case m.windupUntil != 0:
		if now < m.windupUntil {
			return
		}
		m.windupUntil, m.nextAttack = 0, now+int64(float64(m.def.IntervalMs)*m.fx.intervalMul())
		m.swings++
		if atk.Adds != nil { // a summon calls monsters in instead of hitting
			z.spawnAdds(m, atk.Adds, now)
			return
		}
		if dist <= reach+reachSlack {
			hit := combat.Roll(combat.Attack{Atk: m.def.Atk * m.fx.atkMul() * p.fx.takeMul(""), Mul: atk.Mul, CritPct: monsterCritPct, CritDmg: monsterCritDmg},
				p.stats.Def*p.fx.defMul(), z.w.deps.Rand)
			z.event(m.id, evAttack, p.char.ID)
			if z.w.deps.Rand.Float64()*100 < math.Min(maxDodge, p.stats.Dodge+p.fx.sum("evasion", 100)) {
				hit = combat.Hit{Flags: combat.FlagMiss} // dodged: the client floats "miss"
				z.damage(p.char.ID, hit, m.id)
				return
			}
			var extra int
			hit.Amount, extra = z.w.absorb(p, hit.Amount)
			hit.Flags |= extra
			z.damage(p.char.ID, hit, m.id)
			z.hurtPlayer(p, hit.Amount, now)
			if th := p.fx.sum("thorns", 1); th > 0 && p.alive() { // thorns send part of a melee blow back
				if back := int(math.Round(float64(hit.Amount) * th)); back > 0 {
					z.damage(m.id, combat.Hit{Amount: back}, p.char.ID)
					z.hurtMonster(m, p, back, now)
				}
			}
		}
	case dist <= reach:
		if now >= m.nextAttack {
			m.windupUntil = now + int64(atk.WindupMs)
		}
	default:
		z.walk(m, p.x, p.y, m.def.Speed*dt*m.fx.moveMul())
	}
}

func (z *zone) walk(m *monster, tx, ty, dist float64) {
	x, y, d, moved := movement.Toward(z.def, m.x, m.y, tx, ty, dist)
	if !moved || (z.inTown(x, y) && !z.inTown(m.x, m.y)) { // towns are safe: monsters stop at the edge
		return
	}
	m.x, m.y, m.moved, m.moving = x, y, true, true
	if d >= 0 {
		m.dir = d
	}
}

// randomPoint picks a walkable pixel inside a spawn area (its centre when none is found).
func (z *zone) randomPoint(a gamedata.SpawnArea) (float64, float64) {
	cx, cy := gamedata.TileCenter(a.TX), gamedata.TileCenter(a.TY)
	r := float64(a.R * gamedata.TileSize)
	for range 30 {
		ang, d := z.w.deps.Rand.Float64()*2*math.Pi, math.Sqrt(z.w.deps.Rand.Float64())*r
		x, y := movement.Round2(cx+math.Cos(ang)*d), movement.Round2(cy+math.Sin(ang)*d)
		if !z.def.Blocked(x, y) && !z.inTown(x, y) {
			return x, y
		}
	}
	// Unlucky rolls (or an area mostly inside a town, as two of Eldoria's are): take the first allowed
	// tile of the area instead of its centre, so a monster never appears in town.
	if x, y, ok := z.def.FirstOpenTile(a, func(x, y float64) bool { return !z.inTown(x, y) }); ok {
		return x, y
	}
	return cx, cy
}
