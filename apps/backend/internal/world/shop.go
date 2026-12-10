package world

import (
	"encoding/json"
	"errors"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// The Game Shop and its Pet Gacha ({t:"shop", op: info|history|draw, n}). The shop sells for Red Diamonds
// only (the client's "rd"); the client has no real-money flow (its second tab is "Coming soon") and none is
// implemented here: never add one. The server owns the odds, prices and history (the client displays them).
// shortcut: Red Diamonds have no source yet: the Depths crystals (the client's "crystals" gathering) are not
// implemented, so the balance stays 0 until they credit shopState.RD; upgrade with the Depths crystals.

const (
	gachaOne    = 1
	gachaTen    = 10
	gachaHist   = 20 // draws kept; the client lists the latest 10
	gachaDivine = 5  // the Divine tier index (the client's T2)
)

var (
	// gachaCost is the price of one and of ten draws: the client's fallbacks while the shop has not answered.
	gachaCost = [2]int64{100, 1000}
	// gachaOdds is the percent chance of each tier per draw (Normal..Divine); the client's text fixes only
	// "Divine 0.05% a draw", the rest is this project's choice. No pity counter ("shop.oddsNote").
	gachaOdds = [6]float64{55, 28, 12, 4, 0.95, 0.05}

	errGachaN       = errors.New("Draw once or ten times")
	errNoRD         = errors.New("Not enough Red Diamonds")
	errShopNoPets   = errors.New("The Pet Gacha has no pets to draw")
	errShopUnknownO = errors.New("Unknown shop operation")
)

type gachaPet struct {
	Tier int    `json:"tier"`
	Kind string `json:"kind"`
}

type gachaDraw struct {
	At   int64      `json:"at"`
	N    int        `json:"n"`
	Free bool       `json:"free"`
	Cost int64      `json:"cost"`
	Res  []gachaPet `json:"res"`
}

// shopState is the saved part (characters.shop): balance, last free day (+1, so 0 is never), history, pets.
type shopState struct {
	RD      int64       `json:"rd"`
	FreeDay int64       `json:"fd"`
	Hist    []gachaDraw `json:"hist"`
}

func (w *World) loadShop(p *Player, raw []byte) {
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p.shop) // a corrupt blob starts empty rather than blocking the join
	}
	p.shop.RD = max(0, p.shop.RD)
}

// grantPets adds drawn pets to the companion list; once it is full the rest come as whistles in the bag
// (the client's "shop.full"). It changes nothing and fails when the bag cannot hold the overflow.
func (w *World) grantPets(p *Player, res []gachaPet) (whistles int, err error) {
	r := w.deps.Data.Comp
	room := max(0, r.MaxPets-len(p.comp.Pets))
	var over []item.Item
	for _, g := range res[min(room, len(res)):] {
		t := min(g.Tier, r.MaxTier)
		over = append(over, item.Item{Base: companion.WhistleBase(r, g.Kind, t), Rar: r.WbRar[t], Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	}
	trial := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&trial, over, newUID); lost > 0 {
		return 0, item.ErrBagFull // shortcut: the client mails whistles when the bag is full too; we refuse the draw instead
	}
	for _, g := range res[:min(room, len(res))] {
		p.comp.Pets = append(p.comp.Pets, r.New(newUID(), g.Kind, g.Tier, w.deps.Rand))
	}
	p.bag = trial
	return len(over), nil
}

func (w *World) shopOp(p *Player, in Input) {
	switch in.Op {
	case "info", "history":
		w.sendShop(p)
	case "draw":
		if err := w.gachaDraw(p, in.N); err != nil {
			w.refuse(p, err)
		}
	default:
		w.refuse(p, errShopUnknownO)
	}
}

func (w *World) gachaFree(p *Player) bool { return p.shop.FreeDay != day(w.nowMs())+1 }

// sendShop is the "shop" message the panel reads: today's free draw, prices, odds and the draw history.
func (w *World) sendShop(p *Player) {
	hist := p.shop.Hist
	if hist == nil {
		hist = []gachaDraw{}
	}
	w.send(p.conn, map[string]any{"t": "shop", "v": map[string]any{
		"free": w.gachaFree(p), "cost": gachaCost, "odds": gachaOdds, "hist": hist, "rd": p.shop.RD}})
}

func (w *World) rollGacha() gachaPet {
	pets := w.deps.Data.Pets
	roll, tier, acc := w.deps.Rand.Float64()*100, 0, 0.0
	for ; tier < len(gachaOdds)-1; tier++ {
		if acc += gachaOdds[tier]; roll < acc {
			break
		}
	}
	kinds := pets.Kinds
	if tier == gachaDivine {
		kinds = pets.Divine
	}
	return gachaPet{tier, kinds[w.deps.Rand.Int64N(int64(len(kinds)))]}
}

// gachaDraw spends Red Diamonds (or today's free single draw), rolls n pets and saves the result in one write.
func (w *World) gachaDraw(p *Player, n int) error {
	if n != gachaOne && n != gachaTen {
		return errGachaN
	}
	if len(w.deps.Data.Pets.Kinds) == 0 || len(w.deps.Data.Pets.Divine) == 0 {
		return errShopNoPets
	}
	cost, free := gachaCost[0], n == gachaOne && w.gachaFree(p)
	if n == gachaTen {
		cost = gachaCost[1]
	}
	if free {
		cost = 0
	}
	if p.shop.RD < cost {
		return errNoRD
	}
	res := make([]gachaPet, n)
	for i := range res {
		res[i] = w.rollGacha()
	}
	bag, err := w.grantPets(p, res)
	if err != nil {
		return err
	}
	p.shop.RD -= cost
	if free {
		p.shop.FreeDay = day(w.nowMs()) + 1
	}
	p.shop.Hist = append([]gachaDraw{{At: w.nowMs(), N: n, Free: free, Cost: cost, Res: res}}, p.shop.Hist...)
	p.shop.Hist = p.shop.Hist[:min(len(p.shop.Hist), gachaHist)]
	w.send(p.conn, map[string]any{"t": "gacha", "res": res, "free": free, "rd": p.shop.RD, "bag": bag})
	w.sendComp(p)
	if bag > 0 {
		w.sendInv(p)
	}
	w.save(p.char.ID, p.progress())
	return nil
}
