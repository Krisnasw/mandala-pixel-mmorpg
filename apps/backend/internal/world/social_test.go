package world

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// fakeSocial is the friends and mail store in memory.
type fakeSocial struct {
	mu      sync.Mutex
	names   map[int64]string
	friends map[[2]int64]bool // [from, to] -> accepted
	mail    []entities.Mail
}

func newFakeSocial() *fakeSocial {
	return &fakeSocial{names: map[int64]string{1: "Tess", 2: "Bran"}, friends: map[[2]int64]bool{}}
}

func (f *fakeSocial) CharacterByName(_ context.Context, name string) (entities.CharacterRef, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, n := range f.names {
		if strings.EqualFold(n, name) {
			return entities.CharacterRef{ID: id, Name: n}, nil
		}
	}
	return entities.CharacterRef{}, fault.ErrNotFound
}

func (f *fakeSocial) Friends(_ context.Context, id int64) ([]entities.Friend, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []entities.Friend{}
	for k, ok := range f.friends {
		if k[0] == id {
			out = append(out, entities.Friend{ID: k[1], Name: f.names[k[1]], Level: 1, Accepted: ok})
		} else if k[1] == id {
			out = append(out, entities.Friend{ID: k[0], Name: f.names[k[0]], Level: 1, Accepted: ok, Incoming: true})
		}
	}
	return out, nil
}

func (f *fakeSocial) RequestFriend(_ context.Context, from, to int64, _ int, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ok, has := f.friends[[2]int64{to, from}]; has {
		f.friends[[2]int64{to, from}] = true
		return !ok, nil
	}
	if _, has := f.friends[[2]int64{from, to}]; has {
		return false, nil
	}
	f.friends[[2]int64{from, to}] = false
	return true, nil
}

func (f *fakeSocial) AcceptFriend(_ context.Context, me, from int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, has := f.friends[[2]int64{from, me}]; has {
		f.friends[[2]int64{from, me}] = true
	}
	return nil
}

func (f *fakeSocial) RemoveFriend(_ context.Context, me, other int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.friends, [2]int64{me, other})
	delete(f.friends, [2]int64{other, me})
	return nil
}

func (f *fakeSocial) ListMail(_ context.Context, to int64, _ int) ([]entities.Mail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []entities.Mail{}
	for _, m := range f.mail {
		if m.ToID == to {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeSocial) SendMail(_ context.Context, m entities.Mail) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m.ID = int64(len(f.mail) + 1)
	f.mail = append(f.mail, m)
	return nil
}

func (f *fakeSocial) find(to, id int64) *entities.Mail {
	i := slices.IndexFunc(f.mail, func(m entities.Mail) bool { return m.ID == id && m.ToID == to })
	if i < 0 {
		return nil
	}
	return &f.mail[i]
}

func (f *fakeSocial) ReadMail(_ context.Context, to, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m := f.find(to, id); m != nil {
		m.Read = true
	}
	return nil
}

func (f *fakeSocial) ClaimMail(_ context.Context, to, id int64) (entities.Mail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.find(to, id)
	if m == nil || m.Claimed {
		return entities.Mail{}, fault.ErrNotFound
	}
	m.Claimed, m.Read = true, true
	return *m, nil
}

func (f *fakeSocial) UnclaimMail(_ context.Context, to, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m := f.find(to, id); m != nil {
		m.Claimed = false
	}
	return nil
}

func (f *fakeSocial) DeleteMail(_ context.Context, to, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mail = slices.DeleteFunc(f.mail, func(m entities.Mail) bool { return m.ID == id && m.ToID == to && m.Claimed })
	return nil
}

func twoOnline(t *testing.T) (*World, *Player, *Player, *fakeConn, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	w.deps.Social = newFakeSocial()
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	b := w.Join(cb, c2)
	w.saves.Wait()
	return w, a, b, ca, cb
}

func friendState(c *fakeConn, id int64) (string, bool) {
	for _, f := range c.last("friends")["list"].([]any) {
		f := f.(map[string]any)
		if f["id"] == float64(id) {
			return f["state"].(string), f["online"].(bool)
		}
	}
	return "", false
}

func TestFriendRequestAcceptWhereAndPresence(t *testing.T) {
	w, a, b, ca, cb := twoOnline(t)
	w.Handle(a, Input{T: "friends", Op: "add", Name: "tess"})
	w.saves.Wait()
	if ca.last("no")["why"] != errFriendSelf.Error() {
		t.Fatal("no self friend")
	}
	w.Handle(a, Input{T: "friends", Op: "add", Name: "bran"})
	w.saves.Wait()
	if s, _ := friendState(cb, a.char.ID); s != "in" {
		t.Fatalf("Bran sees the request: %v", cb.last("friends"))
	}
	if s, _ := friendState(ca, b.char.ID); s != "out" {
		t.Fatal("Tess sees her sent request")
	}
	w.Handle(b, Input{T: "friends", Op: "accept", ID: a.char.ID})
	w.saves.Wait()
	if s, on := friendState(ca, b.char.ID); s != "friend" || !on {
		t.Fatal("friends, and Bran is online")
	}
	w.Handle(a, Input{T: "friends", Op: "where", ID: b.char.ID})
	if ca.last("fwhere")["zone"] != b.zone.def.ID {
		t.Fatal("where gives the friend's spot")
	}
	w.Leave(b)
	if off := ca.last("presence")["off"].([]any); len(off) != 1 || off[0] != float64(b.char.ID) {
		t.Fatal("logging off tells friends")
	}
}

func TestMailSendAndClaim(t *testing.T) {
	w, a, b, ca, cb := twoOnline(t)
	w.mu.Lock()
	a.bag, b.bag = item.Bag{Eq: map[string]item.Item{}}, item.Bag{Eq: map[string]item.Item{}}
	w.deps.Data.Items.Add(&a.bag, []item.Item{{Base: "hp_potion", Qty: 4}}, newUID)
	a.char.Gold, b.char.Gold = 1000, 0
	uid := a.bag.Inv[0].UID
	w.mu.Unlock()

	w.Handle(a, Input{T: "mail", Op: "send", To: "Bran", Subject: "", Items: []string{uid}})
	if ca.last("no")["why"] != errMailSubject.Error() {
		t.Fatal("a subject is required")
	}
	w.Handle(a, Input{T: "mail", Op: "send", To: "Bran", Subject: "gift", Body: "for you", Items: []string{uid}, Gold: 100})
	w.saves.Wait()
	if a.char.Gold != 1000-100-50 || a.bag.CountBase("hp_potion") != 0 {
		t.Fatalf("gold, postage and the potions leave Tess: %d %v", a.char.Gold, ca.last("no"))
	}
	box := cb.last("mail")
	if box["unread"] != 1.0 {
		t.Fatalf("Bran has a letter: %v", box)
	}
	letter := box["list"].([]any)[0].(map[string]any)
	if letter["gold"] != 95.0 || letter["from"] != "Tess" {
		t.Fatalf("95 gold arrives after the 5%% fee: %v", letter)
	}
	id := int64(letter["id"].(float64))
	w.Handle(b, Input{T: "mail", Op: "claim", ID: id})
	w.saves.Wait()
	if b.char.Gold != 95 || b.bag.CountBase("hp_potion") != 4 {
		t.Fatalf("Bran claims the gold and potions: %d %d", b.char.Gold, b.bag.CountBase("hp_potion"))
	}
	w.Handle(b, Input{T: "mail", Op: "claim", ID: id})
	w.saves.Wait()
	if cb.last("no")["why"] != errNoMail.Error() || b.char.Gold != 95 {
		t.Fatal("claimed only once")
	}
	var items []item.Item
	_ = json.Unmarshal(w.deps.Social.(*fakeSocial).mail[0].Items, &items)
	if len(items) != 1 || items[0].Qty != 4 {
		t.Fatal("the letter carried the stack")
	}
}
