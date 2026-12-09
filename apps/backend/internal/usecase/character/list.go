package character

import "context"

// List returns the account's characters in creation order.
func (uc *UseCase) List(ctx context.Context, accountID int64) ([]View, error) {
	rows, err := uc.repos.ListCharacters(ctx, accountID)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(rows))
	for i, r := range rows {
		out[i] = toView(r)
	}
	return out, nil
}

// Delete removes one of the account's characters; another account's id is a silent no-op.
func (uc *UseCase) Delete(ctx context.Context, accountID, id int64) error {
	return uc.repos.DeleteCharacter(ctx, accountID, id)
}

// ForPlay loads a character the account owns for entering the world (fault.ErrNotFound otherwise).
func (uc *UseCase) ForPlay(ctx context.Context, accountID, id int64) (PlayView, error) {
	c, err := uc.repos.Character(ctx, accountID, id)
	if err != nil {
		return PlayView{}, err
	}
	return toPlayView(c), nil
}
