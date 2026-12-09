// Package password is the bcrypt adapter for the auth usecase's PasswordHasher port.
package password

import "golang.org/x/crypto/bcrypt"

type Bcrypt struct {
	cost  int
	dummy []byte
}

// NewBcrypt precomputes a dummy hash at the same cost, so a login for an unknown user does the same work.
func NewBcrypt(cost int) (*Bcrypt, error) {
	d, err := bcrypt.GenerateFromPassword([]byte("dummy password"), cost)
	if err != nil {
		return nil, err
	}
	return &Bcrypt{cost: cost, dummy: d}, nil
}

func (b *Bcrypt) Hash(pw string) ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte(pw), b.cost)
}

func (b *Bcrypt) Compare(hash []byte, pw string) bool {
	return bcrypt.CompareHashAndPassword(hash, []byte(pw)) == nil
}

func (b *Bcrypt) Dummy() []byte { return b.dummy }
