package character

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

var nameRe = regexp.MustCompile(`^[\p{L}\p{N}_ ]{2,16}$`)

const maxAppearanceBytes = 4 << 10

type CreateInput struct {
	AccountID  int64
	Name       string
	Job        string
	Appearance json.RawMessage
}

func (in *CreateInput) validate(classes Classes) error {
	in.Name = strings.TrimSpace(in.Name)
	if !nameRe.MatchString(in.Name) {
		return fault.Invalid("Name must be 2-16 letters or digits")
	}
	if !classes.HasJob(in.Job) {
		return fault.Invalid("Pick a class")
	}
	if len(in.Appearance) > maxAppearanceBytes {
		return fault.Invalid("Invalid appearance")
	}
	if len(in.Appearance) == 0 || !json.Valid(in.Appearance) {
		in.Appearance = json.RawMessage(`{}`)
	}
	return nil
}

// Create makes a level 1 character. The per-account limit is checked before the insert; two
// concurrent creates may both pass it, which only matters for a player racing their own tabs.
func (uc *UseCase) Create(ctx context.Context, in CreateInput) (View, error) {
	if err := in.validate(uc.classes); err != nil {
		return View{}, err
	}
	n, err := uc.repos.CountCharacters(ctx, in.AccountID)
	if err != nil {
		return View{}, err
	}
	if n >= MaxPerAccount {
		return View{}, fault.Invalid("Character limit reached")
	}
	inv, eq, err := uc.classes.StarterGear(in.Job, weaponOf(in.Appearance))
	if err != nil {
		return View{}, err
	}
	c, err := uc.repos.CreateCharacter(ctx, entities.Character{
		AccountID: in.AccountID, UUID: uuid.New(), Name: in.Name, Job: in.Job, Stage: 1,
		Appearance: in.Appearance, Level: 1, Inventory: inv, Equipment: eq, CreatedAt: uc.now(),
	})
	if err != nil {
		return View{}, err
	}
	return toView(c), nil
}

// weaponOf reads the weapon choice ("weapon": index) the creation screen stores in the appearance.
func weaponOf(appearance json.RawMessage) int {
	var ap struct {
		Weapon json.Number `json:"weapon"`
	}
	if json.Unmarshal(appearance, &ap) != nil {
		return 0
	}
	n, _ := ap.Weapon.Int64()
	return max(0, int(n))
}
