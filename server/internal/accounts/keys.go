package accounts

import (
	"context"
	"crypto/sha256"
	"sync"

	"pwb/internal/core"
)

// An API secret is stored like a password, and checking it costs as much CPU. After it was right
// once, its SHA-256 is remembered together with the stored hash it belongs to. The credential is
// still read from the database on every request: a new secret has another hash, and a deleted or
// switched-off key isn't found, so both work at once.
type known struct {
	sync.Mutex
	secrets map[int64]knownSecret
}

type knownSecret struct {
	sum  [sha256.Size]byte
	hash string
}

const maxKnown = 10000 // about 2 MB

func (k *known) check(ctx context.Context, credential int64, secret, hash string) (bool, error) {
	sum := sha256.Sum256([]byte(secret))
	k.Lock()
	have, ok := k.secrets[credential]
	k.Unlock()
	if ok && have.hash == hash && have.sum == sum {
		return true, nil
	}
	right, _, err := Check(ctx, secret, hash)
	if err != nil || !right {
		return false, err
	}
	k.Lock()
	defer k.Unlock()
	if k.secrets == nil || len(k.secrets) >= maxKnown {
		k.secrets = map[int64]knownSecret{}
	}
	k.secrets[credential] = knownSecret{sum, hash}
	return true, nil
}

var secrets known

func byKey(r *core.Request, key, secret string) error {
	if key == "" || secret == "" {
		return core.Unauthorized(core.Detail("Both X-Api-Key and X-Api-Secret headers are required."))
	}
	var id int64
	var hash string
	user, err := scanUser(r.App.DB.QueryRow(r.Ctx(), `SELECT `+userColumns+`, c.id, c.secret_hash FROM user_apicredential c
		JOIN user_user u ON u.id = c.user_id WHERE c.key = $1 AND c.is_active`, core.Printable(key)), &id, &hash)
	if core.NoRows(err) {
		return core.Unauthorized(core.Detail("Invalid API key."))
	}
	if err != nil {
		return err
	}
	right, err := secrets.check(r.Ctx(), id, secret, hash)
	if err != nil {
		return err
	}
	if !right {
		return core.Unauthorized(core.Detail("Invalid API secret."))
	}
	r.User, r.ByKey = user, true
	return nil
}
