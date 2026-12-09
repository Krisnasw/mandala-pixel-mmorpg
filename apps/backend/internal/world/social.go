package world

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Friends and mail reach offline characters, so they live in the database. Store calls run off the
// lock (async); what they return is applied under it, to whoever is still online.

const (
	friendsMax     = 100 // the client's FRIENDS_MAX
	mailPage       = 50  // MAIL_PAGE
	mailItemsMax   = 5   // MAIL_MAX_ITEMS
	mailSubjectMax = 40  // MAIL_SUBJECT_MAX
	mailBodyMax    = 300 // MAIL_BODY_MAX
)

var (
	errFriendSelf   = errors.New("You can't add yourself")
	errFriendListed = errors.New("Already on the list, or a list is full")
	errTryLater     = errors.New("Something went wrong, try again")
	errNoMail       = errors.New("Nothing to claim")
	errMailSubject  = errors.New("Write a subject (up to 40 characters)")
	errMailBody     = errors.New("The letter is too long")
	errMailItems    = errors.New("Up to 5 items per letter")
	errMailSelf     = errors.New("You can't mail yourself")
)

// mailPostage mirrors the client's pV: 30 gold plus 20 per item.
func mailPostage(items int) int64 { return 30 + 20*int64(items) }

// async runs a store call off the lock; the func it returns (if any) runs under the lock.
func (w *World) async(call func(ctx context.Context) func()) {
	if w.deps.Social == nil {
		return
	}
	w.saves.Add(1)
	go func() {
		defer w.saves.Done()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		defer cancel()
		if apply := call(ctx); apply != nil {
			w.mu.Lock()
			defer w.mu.Unlock()
			apply()
		}
	}()
}

// storeFailed reports a store error to the player (if online) and the log.
func (w *World) storeFailed(id int64, what string, err error) {
	w.deps.Log.Printf("world: %s for %d: %v", what, id, err)
	if p := w.players[id]; p != nil {
		w.refuse(p, errTryLater)
	}
}

// friendOp handles {t:"friends", op, id, name}.
func (w *World) friendOp(p *Player, in Input) {
	id, other, st := p.char.ID, in.ID, w.deps.Social
	both := func(err error) func() {
		return func() {
			if err != nil {
				w.storeFailed(id, "friends "+in.Op, err)
				return
			}
			w.refreshFriends(id, false)
			w.refreshFriends(other, false)
		}
	}
	switch in.Op {
	case "list":
		w.refreshFriends(id, false)
	case "add":
		name := strings.TrimSpace(in.Name)
		if name == "" || utf8.RuneCountInString(name) > 20 {
			w.refuse(p, errNoPlayer)
			return
		}
		w.async(func(ctx context.Context) func() {
			c, err := st.CharacterByName(ctx, name)
			changed := false
			if err == nil && c.ID != id {
				changed, err = st.RequestFriend(ctx, id, c.ID, friendsMax, w.deps.Now())
			}
			return func() {
				q := w.players[id]
				switch {
				case errors.Is(err, fault.ErrNotFound):
					if q != nil {
						w.refuse(q, errNoPlayer)
					}
				case err != nil:
					w.storeFailed(id, "friends add", err)
				case c.ID == id:
					if q != nil {
						w.refuse(q, errFriendSelf)
					}
				case !changed:
					if q != nil {
						w.refuse(q, errFriendListed)
					}
				default:
					w.refreshFriends(id, false)
					w.refreshFriends(c.ID, false)
				}
			}
		})
	case "accept":
		w.async(func(ctx context.Context) func() { return both(st.AcceptFriend(ctx, id, other)) })
	case "decline", "remove":
		w.async(func(ctx context.Context) func() { return both(st.RemoveFriend(ctx, id, other)) })
	case "where": // the client travels there itself
		o := w.players[other]
		if o == nil || !slices.Contains(p.friends, other) {
			w.refuse(p, errNoPlayer)
			return
		}
		w.send(p.conn, map[string]any{"t": "fwhere", "zone": o.zone.def.ID, "x": o.x, "y": o.y})
	default:
		w.refuse(p, errNotYet)
	}
}

// refreshFriends sends id their list ({t:"friends", list}); announce also tells online friends they
// came online (the client's presence).
func (w *World) refreshFriends(id int64, announce bool) {
	if w.players[id] == nil {
		return
	}
	w.async(func(ctx context.Context) func() {
		list, err := w.deps.Social.Friends(ctx, id)
		if err != nil {
			w.deps.Log.Printf("world: friends for %d: %v", id, err)
			return nil
		}
		return func() {
			p := w.players[id]
			if p == nil {
				return
			}
			p.friends = p.friends[:0]
			view := make([]map[string]any, 0, len(list))
			for _, f := range list {
				state := "friend"
				switch {
				case !f.Accepted && f.Incoming:
					state = "in"
				case !f.Accepted:
					state = "out"
				default:
					p.friends = append(p.friends, f.ID)
				}
				v := map[string]any{"id": f.ID, "name": f.Name, "level": f.Level, "job": f.Job, "state": state,
					"online": false}
				if o := w.players[f.ID]; o != nil && f.Accepted {
					v["online"], v["level"], v["zone"], v["party"] = true, o.char.Level, o.zone.def.ID, o.party != 0
				}
				view = append(view, v)
			}
			w.send(p.conn, map[string]any{"t": "friends", "list": view})
			if announce {
				w.presence(p, true)
			}
		}
	})
}

// presence tells p's online friends that p came online or went offline.
func (w *World) presence(p *Player, on bool) {
	ids := []int64{p.char.ID}
	msg := map[string]any{"t": "presence", "on": []int64{}, "off": ids}
	if on {
		msg = map[string]any{"t": "presence", "on": ids, "off": []int64{}}
	}
	for _, f := range p.friends {
		if o := w.players[f]; o != nil {
			w.send(o.conn, msg)
		}
	}
}

// mailOp handles {t:"mail", op, id, to, subject, body, items, gold}.
func (w *World) mailOp(p *Player, in Input) {
	id, st := p.char.ID, w.deps.Social
	refresh := func(what string, err error) func() {
		return func() {
			if err != nil {
				w.storeFailed(id, what, err)
				return
			}
			w.refreshMail(id)
		}
	}
	switch in.Op {
	case "list":
		w.refreshMail(id)
	case "read":
		w.async(func(ctx context.Context) func() { return refresh("mail read", st.ReadMail(ctx, id, in.ID)) })
	case "delete":
		w.async(func(ctx context.Context) func() { return refresh("mail delete", st.DeleteMail(ctx, id, in.ID)) })
	case "claim":
		w.claimMail(p, in.ID)
	case "send":
		if err := w.sendMail(p, in); err != nil {
			w.refuse(p, err)
		}
	default:
		w.refuse(p, errNotYet)
	}
}

// refreshMail sends id their mailbox ({t:"mail", unread, list}).
func (w *World) refreshMail(id int64) {
	if w.players[id] == nil {
		return
	}
	w.async(func(ctx context.Context) func() {
		list, err := w.deps.Social.ListMail(ctx, id, mailPage)
		if err != nil {
			w.deps.Log.Printf("world: mail for %d: %v", id, err)
			return nil
		}
		return func() {
			p := w.players[id]
			if p == nil {
				return
			}
			p.mail = list
			unread := 0
			view := make([]map[string]any, 0, len(list))
			for _, m := range list {
				if !m.Read {
					unread++
				}
				items := m.Items
				if len(items) == 0 {
					items = json.RawMessage("[]")
				}
				view = append(view, map[string]any{"id": m.ID, "from": m.FromName, "subject": m.Subject,
					"body": m.Body, "at": m.CreatedAt.UnixMilli(), "gold": m.Gold, "items": items, "read": m.Read,
					"claimed": m.Claimed})
			}
			w.send(p.conn, map[string]any{"t": "mail", "unread": unread, "list": view})
		}
	})
}

// claimMail moves a letter's gold and items into the bag. The store marks it claimed first, so it is
// never handed out twice; if the items no longer fit, the claim is undone.
func (w *World) claimMail(p *Player, mailID int64) {
	i := slices.IndexFunc(p.mail, func(m entities.Mail) bool { return m.ID == mailID })
	if i < 0 || p.mail[i].Claimed {
		w.refuse(p, errNoMail)
		return
	}
	id, st := p.char.ID, w.deps.Social
	w.async(func(ctx context.Context) func() {
		m, err := st.ClaimMail(ctx, id, mailID)
		return func() {
			switch {
			case errors.Is(err, fault.ErrNotFound):
				if q := w.players[id]; q != nil {
					w.refuse(q, errNoMail)
				}
				return
			case err != nil:
				w.storeFailed(id, "mail claim", err)
				return
			}
			q := w.players[id]
			var items []item.Item
			_ = json.Unmarshal(m.Items, &items)
			var bag item.Bag
			lost := 0
			if q != nil {
				bag = q.bag.Clone()
				_, lost = w.deps.Data.Items.Add(&bag, items, newUID)
			}
			if q == nil || lost > 0 {
				w.async(func(ctx context.Context) func() {
					if err := st.UnclaimMail(ctx, id, mailID); err != nil {
						w.deps.Log.Printf("world: unclaim mail %d: %v", mailID, err)
					}
					return nil
				})
				if q != nil {
					w.refuse(q, item.ErrBagFull)
				}
				return
			}
			q.bag = bag
			q.char.Gold += m.Gold
			w.sendInv(q)
			w.save(id, q.progress())
			w.refreshMail(id)
		}
	})
}

// sendMail checks a letter, finds the recipient, then takes the items, gold and postage and stores it.
// shortcut: the sender's bag and the letter are saved separately, so a crash between the two can lose
// or keep the attachments; upgrade by saving both in one transaction.
func (w *World) sendMail(p *Player, in Input) error {
	to := strings.TrimSpace(in.To)
	subject := strings.TrimSpace(in.Subject)
	switch {
	case to == "" || utf8.RuneCountInString(to) > 20:
		return errNoPlayer
	case strings.EqualFold(to, p.char.Name):
		return errMailSelf
	case subject == "" || utf8.RuneCountInString(subject) > mailSubjectMax:
		return errMailSubject
	case utf8.RuneCountInString(in.Body) > mailBodyMax:
		return errMailBody
	case len(in.Items) > mailItemsMax:
		return errMailItems
	case in.Gold < 0 || in.Gold > tradeMaxGold:
		return errNoGold
	}
	uids := slices.Compact(slices.Sorted(slices.Values(in.Items)))
	// take reports what the letter would carry, on a copy of the bag.
	take := func(q *Player) (item.Bag, []item.Item, error) {
		bag := q.bag.Clone()
		out := []item.Item{}
		for _, uid := range uids {
			it, ok := bag.Peek(uid)
			switch {
			case !ok:
				return bag, nil, item.ErrNoItem
			case it.Bd != 0:
				return bag, nil, errBoundItem
			}
			got, err := bag.Take(uid, it.Qty)
			if err != nil {
				return bag, nil, err
			}
			out = append(out, got)
		}
		if q.char.Gold < in.Gold+mailPostage(len(out)) {
			return bag, nil, errNoGold
		}
		return bag, out, nil
	}
	if _, _, err := take(p); err != nil {
		return err
	}
	id, st := p.char.ID, w.deps.Social
	w.async(func(ctx context.Context) func() {
		c, err := st.CharacterByName(ctx, to)
		return func() {
			q := w.players[id]
			switch {
			case q == nil:
				return
			case errors.Is(err, fault.ErrNotFound):
				w.refuse(q, errNoPlayer)
				return
			case err != nil:
				w.storeFailed(id, "mail lookup", err)
				return
			case c.ID == id:
				w.refuse(q, errMailSelf)
				return
			}
			bag, items, err := take(q) // the bag may have changed while the name was looked up
			if err != nil {
				w.refuse(q, err)
				return
			}
			cost := in.Gold + mailPostage(len(items))
			q.bag, q.char.Gold = bag, q.char.Gold-cost
			w.sendInv(q)
			raw, _ := json.Marshal(items)
			from := id
			m := entities.Mail{ToID: c.ID, FromID: &from, FromName: q.char.Name, Subject: subject, Body: in.Body,
				Gold: afterFee(in.Gold), Items: raw, CreatedAt: w.deps.Now()}
			w.async(func(ctx context.Context) func() {
				err := st.SendMail(ctx, m)
				return func() {
					q := w.players[id]
					if err != nil {
						w.deps.Log.Printf("world: send mail from %d: %v", id, err)
						if q == nil {
							return // shortcut: an offline sender's refund is lost; see sendMail
						}
						w.deps.Data.Items.Add(&q.bag, items, newUID)
						q.char.Gold += cost
						w.sendInv(q)
						w.refuse(q, errTryLater)
						return
					}
					if q != nil {
						w.sys(q, "", "Mail sent to "+c.Name)
						w.save(id, q.progress())
					}
					w.refreshMail(c.ID)
				}
			})
		}
	})
	return nil
}
