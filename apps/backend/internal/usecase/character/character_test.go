package character

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

type memRepos struct{ rows []entities.Character }

func (m *memRepos) ListCharacters(_ context.Context, acc int64) ([]entities.Character, error) {
	var out []entities.Character
	for _, r := range m.rows {
		if r.AccountID == acc {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRepos) Character(_ context.Context, acc, id int64) (entities.Character, error) {
	for _, r := range m.rows {
		if r.ID == id && r.AccountID == acc {
			return r, nil
		}
	}
	return entities.Character{}, fault.ErrNotFound
}

func (m *memRepos) CountCharacters(ctx context.Context, acc int64) (int, error) {
	l, _ := m.ListCharacters(ctx, acc)
	return len(l), nil
}

func (m *memRepos) CreateCharacter(_ context.Context, c entities.Character) (entities.Character, error) {
	c.ID = int64(len(m.rows) + 1)
	m.rows = append(m.rows, c)
	return c, nil
}

func (m *memRepos) DeleteCharacter(_ context.Context, acc, id int64) error {
	for i, r := range m.rows {
		if r.ID == id && r.AccountID == acc {
			m.rows = append(m.rows[:i], m.rows[i+1:]...)
		}
	}
	return nil
}

type jobs map[string]bool

func (j jobs) HasJob(id string) bool { return j[id] }

func (j jobs) StarterGear(job string, weapon int) (json.RawMessage, json.RawMessage, error) {
	return json.RawMessage(`[{"base":"hp_potion","qty":3}]`), json.RawMessage(`{"weapon":{"base":"w` + strconv.Itoa(weapon) + `"}}`), nil
}

func newUC() (*UseCase, *memRepos) {
	r := &memRepos{}
	return New(r, jobs{"knight": true}, func() time.Time { return time.Unix(0, 0) }), r
}

func TestCreateValidation(t *testing.T) {
	cases := []struct {
		name string
		in   CreateInput
	}{
		{"name too short", CreateInput{AccountID: 1, Name: "A", Job: "knight"}},
		{"name with symbols", CreateInput{AccountID: 1, Name: "<script>", Job: "knight"}},
		{"unknown class", CreateInput{AccountID: 1, Name: "Tess", Job: "warrior"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			uc, _ := newUC()
			_, err := uc.Create(context.Background(), c.in)
			var ve *fault.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("want validation error, got %v", err)
			}
		})
	}
}

func TestCreateDefaultsAndLimit(t *testing.T) {
	ctx := context.Background()
	uc, _ := newUC()
	v, err := uc.Create(ctx, CreateInput{AccountID: 1, Name: " Tess ", Job: "knight", Appearance: json.RawMessage(`nope`)})
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "Tess" || v.Level != 1 || v.Stage != 1 || string(v.Appearance) != "{}" || v.UUID == "" {
		t.Fatalf("bad defaults: %+v", v)
	}
	if pv, _ := uc.ForPlay(ctx, 1, v.ID); string(pv.Equipment) != `{"weapon":{"base":"w0"}}` || len(pv.Inventory) == 0 {
		t.Fatalf("new characters get their starter gear: %s %s", pv.Inventory, pv.Equipment)
	}
	v2, _ := uc.Create(ctx, CreateInput{AccountID: 3, Name: "Axe", Job: "knight", Appearance: json.RawMessage(`{"weapon":1}`)})
	if pv, _ := uc.ForPlay(ctx, 3, v2.ID); string(pv.Equipment) != `{"weapon":{"base":"w1"}}` {
		t.Fatalf("the starter weapon follows the chosen weapon: %s", pv.Equipment)
	}
	for i := 1; i < MaxPerAccount; i++ {
		if _, err := uc.Create(ctx, CreateInput{AccountID: 1, Name: "Alt" + string(rune('A'+i)), Job: "knight"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := uc.Create(ctx, CreateInput{AccountID: 1, Name: "OneTooMany", Job: "knight"}); err == nil {
		t.Fatal("limit must be enforced")
	}
	if _, err := uc.Create(ctx, CreateInput{AccountID: 2, Name: "Other", Job: "knight"}); err != nil {
		t.Fatal("the limit is per account")
	}
}

func TestForPlayChecksOwnerAndPosition(t *testing.T) {
	ctx := context.Background()
	uc, r := newUC()
	v, _ := uc.Create(ctx, CreateInput{AccountID: 1, Name: "Tess", Job: "knight"})
	if _, err := uc.ForPlay(ctx, 2, v.ID); !errors.Is(err, fault.ErrNotFound) {
		t.Fatal("another account must not load this character")
	}
	pv, _ := uc.ForPlay(ctx, 1, v.ID)
	if pv.HasPos {
		t.Fatal("a new character has no saved position")
	}
	x, y := 10.5, 20.25
	r.rows[0].PosX, r.rows[0].PosY = &x, &y
	pv, _ = uc.ForPlay(ctx, 1, v.ID)
	if !pv.HasPos || pv.X != x || pv.Y != y {
		t.Fatalf("saved position not loaded: %+v", pv)
	}
}
