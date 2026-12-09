package skill

import "math"

// AwakenKind mirrors the client's j8: which awakening a skill gets, from its shape.
func (r *AbilityRules) AwakenKind(a *Ability) string {
	if k := r.AwakenKinds[a.ID]; k != "" {
		return k
	}
	selfStatus := false
	allyBarrier := false
	for _, s := range a.Status {
		selfStatus = selfStatus || s.On == "self"
		allyBarrier = allyBarrier || (s.ID == "barrier" && s.On == "allies")
	}
	switch {
	case a.Move != "":
		return "afterimage"
	case a.Field != nil:
		return "field"
	case a.Hit != nil && a.Hit.Cone != 0:
		return "cone"
	case a.Hit != nil && (a.Hit.Aoe != 0 || a.Hit.AoeSelf != 0):
		return "aftershock"
	case a.Hit != nil:
		return "ripple"
	case a.Barrier != 0 && a.Heal == 0 && allyBarrier:
		return "bastion"
	case a.Heal != 0 && a.HealOn == "allies":
		return "hymn"
	case a.Heal != 0 || a.Barrier != 0:
		return "chorus"
	case selfStatus:
		return "share"
	}
	return "echo"
}

// boostStatuses mirrors the client's doe: stronger, longer blessings on the caster's side.
func boostStatuses(list []StatusApply, pow, aux, durMul float64) []StatusApply {
	out := make([]StatusApply, len(list))
	for i, s := range list {
		if s.Pow != nil && s.On != "enemy" {
			p := *s.Pow + pow
			s.Pow = &p
			s.Aux += aux
			if durMul != 1 {
				s.DurMul = or1(s.DurMul) * durMul
			}
		}
		out[i] = s
	}
	return out
}

func or1(v float64) float64 {
	if v == 0 {
		return 1
	}
	return v
}

func orV(v, d float64) float64 {
	if v == 0 {
		return d
	}
	return v
}

// Awaken mirrors the client's IR: the awakened form of an (already evolved) skill.
// shortcut: litany's cleanse-all is not applied (no cleanse yet).
func (r *AbilityRules) Awaken(e Ability) Ability {
	t := e
	cloneHit := func() *Hit { h := *e.Hit; return &h }
	switch r.AwakenKind(&e) {
	case "sanctum":
		t.Status = append(boostStatuses(e.Status, 0.1, 0, 1), StatusApply{ID: "barrier", On: "allies", DurMul: 0.8})
		t.Barrier = 0.4
	case "litany":
		t.Radius = math.Round(orV(e.Radius, 200) * 1.2)
	case "radiance":
		f := *e.Field
		f.R, f.Heal = math.Round(f.R*1.3), 0.15
		t.Field = &f
	case "renewal":
		t.Status = boostStatuses(e.Status, 0, 0.15, 1.5)
	case "afterimage":
		t.Field = &Field{Kind: "zone", At: "self", R: 70, Ms: 600, EveryMs: 500, Hit: &Hit{Mul: 1.6}}
	case "field":
		f := *e.Field
		f.R, f.Ms = math.Round(f.R*1.25), math.Round(f.Ms*1.5)
		t.Field = &f
	case "cone":
		h := cloneHit()
		h.MaxTargets = int(orV(float64(h.MaxTargets), 3)) * 2
		h.Mul *= 1.15
		t.Hit = h
		t.Status = append(append([]StatusApply{}, e.Status...), StatusApply{ID: "bleed", On: "enemy"})
	case "aftershock":
		h := cloneHit()
		at, r0 := "target", e.Hit.Aoe
		if e.Hit.Aoe != 0 {
			h.Aoe = math.Round(e.Hit.Aoe * 1.35)
		} else {
			h.AoeSelf = math.Round(e.Hit.AoeSelf * 1.35)
		}
		if e.Hit.AoeSelf != 0 {
			at = "self"
		}
		if r0 == 0 {
			r0 = e.Hit.AoeSelf
		}
		t.Hit = h
		t.Field = &Field{Kind: "zone", At: at, R: math.Round(r0 * 1.1), Ms: 2500, EveryMs: 500,
			Hit: &Hit{Mul: e.Hit.Mul * 0.2, Magic: e.Hit.Magic}}
	case "ripple":
		h := cloneHit()
		h.Mul *= 1.3
		h.Splash = math.Max(h.Splash, 60)
		h.SplashMul = math.Max(h.SplashMul, 0.6)
		t.Hit = h
	case "bastion":
		t.Barrier = e.Barrier * 1.3
		t.CdMs = math.Round(e.CdMs * 0.8)
		t.Radius = math.Round(orV(e.Radius, 200) * 1.15)
	case "hymn":
		t.Heal = e.Heal * 1.25
		t.Radius = math.Round(orV(e.Radius, 200) * 1.2)
	case "chorus":
		t.HealOn = "allies"
		t.Radius = math.Max(e.Radius, 200)
		if e.Heal != 0 {
			t.Heal = e.Heal * 0.8
		}
	case "share":
		t.Status = make([]StatusApply, len(e.Status))
		for i, s := range e.Status {
			if s.On == "self" {
				s.On = "allies"
			}
			t.Status[i] = s
		}
		t.Radius = math.Max(e.Radius, 200)
	default:
		t.CdMs = math.Round(e.CdMs * 0.7)
	}
	return t
}

// AwakenGold mirrors the client's coe: the gold an awakening costs at a character level.
func AwakenGold(level int) int64 {
	l := float64(level)
	return int64(math.Round(250 * l * (1 + l/100)))
}
