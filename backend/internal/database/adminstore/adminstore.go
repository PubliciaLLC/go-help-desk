// Package adminstore implements domain/admin.Store (settings) against PostgreSQL.
package adminstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/dbretry"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Store implements admin.Store, admin.ManyGetter and admin.SPPairStore.
type Store struct {
	q   *dbgen.Queries
	db  *sql.DB     // nil: SetMany and SetSAMLSPPair run on q without a transaction of their own
	key *atrest.Key // nil: a secret setting cannot be written, and a sealed one reads as unreadable
}

// New returns a Store backed by the given Queries.
func New(q *dbgen.Queries) *Store { return &Store{q: q} }

// NewWithDB is New for a store that writes several keys (SetMany), or a SAML
// service-provider pair with its audit entry (SetSAMLSPPair), in one
// transaction of its own. A Store from New runs those on q as it is, which is
// what a test already inside a transaction wants.
func NewWithDB(q *dbgen.Queries, db *sql.DB) *Store { return &Store{q: q, db: db} }

// WithKey returns a Store that seals the secret settings (admin.IsSecretKey)
// under k and opens them. Without a key a secret cannot be written, and a
// sealed one reads as admin.ErrSecretUnreadable. The key is never stored.
func (s *Store) WithKey(k *atrest.Key) *Store {
	c := *s
	c.key = k
	return &c
}

// settingLocation is the associated data a secret setting is sealed with: the
// row it lives in, so a value moved to another key does not open.
func settingLocation(key string) string { return "settings/" + key }

func (s *Store) Get(ctx context.Context, key string) ([]byte, error) {
	row, err := s.q.GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("getting setting %q: %w: %w", key, admin.ErrSettingNotFound, err)
	}
	if err != nil {
		return nil, fmt.Errorf("getting setting %q: %w", key, err)
	}
	out, err := s.reveal(key, row)
	if err != nil {
		return nil, fmt.Errorf("getting setting %q: %w", key, err)
	}
	return out, nil
}

// reveal returns the value a caller sees for a stored value. A secret whose
// stored value is a sealed envelope is opened to the JSON text it was sealed
// from. Anything else (legacy plaintext, or unset) is returned as stored. A
// sealed value that does not open is admin.ErrSecretUnreadable, which carries no
// value.
func (s *Store) reveal(key string, stored []byte) ([]byte, error) {
	if !admin.IsSecretKey(key) {
		return stored, nil
	}
	env, ok := atrest.EnvelopeIn(stored)
	if !ok {
		return stored, nil
	}
	plain, err := atrest.Reveal(s.key, settingLocation(key), env)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", admin.ErrSecretUnreadable, err)
	}
	return []byte(plain), nil
}

// seal returns the JSON to store for value under key. A secret is sealed as the
// JSON text of the value, and the envelope is stored as a JSON string. The
// empty string stays empty, because unset is the empty string everywhere. A
// secret with no key is refused, never stored in clear.
func (s *Store) seal(key string, value []byte) ([]byte, error) {
	if !admin.IsSecretKey(key) || atrest.IsEmptyJSONString(value) {
		return value, nil
	}
	if s.key == nil {
		return nil, fmt.Errorf("setting %q: %w", key, admin.ErrSecretKeyMissing)
	}
	sealed, err := s.key.Seal(settingLocation(key), string(value))
	if err != nil {
		return nil, fmt.Errorf("sealing setting %q: %w", key, err)
	}
	out, err := json.Marshal(sealed)
	if err != nil {
		return nil, fmt.Errorf("encoding sealed setting %q: %w", key, err)
	}
	return out, nil
}

func (s *Store) GetMany(ctx context.Context, keys []string) (map[string][]byte, error) {
	rows, err := s.q.GetSettingsByKeys(ctx, keys)
	if err != nil {
		return nil, fmt.Errorf("getting settings: %w", err)
	}
	return s.revealAll(rows)
}

func (s *Store) Set(ctx context.Context, key string, value []byte) error {
	stored, err := s.seal(key, value)
	if err != nil {
		return err
	}
	return s.q.SetSetting(ctx, dbgen.SetSettingParams{
		Key:   key,
		Value: json.RawMessage(stored),
	})
}

// SetMany writes every value, and the audit entry when there is one, in one
// transaction: all or none.
func (s *Store) SetMany(ctx context.Context, values map[string][]byte, entry *audit.Entry) error {
	// Sorted so two saves lock rows in one order (the SAML pair stays
	// certificate first, as in SetSAMLSPPair).
	keys := slices.Sorted(maps.Keys(values))
	// Sealed before the transaction, so a missing secrets key writes nothing.
	stored := make([][]byte, len(keys))
	for i, k := range keys {
		v, err := s.seal(k, values[k])
		if err != nil {
			return err
		}
		stored[i] = v
	}
	return s.inTx(ctx, func(q *dbgen.Queries) error {
		for i, k := range keys {
			if err := q.SetSetting(ctx, dbgen.SetSettingParams{Key: k, Value: stored[i]}); err != nil {
				return fmt.Errorf("saving setting %q: %w", k, err)
			}
		}
		if entry != nil {
			if err := auditstore.New(q).Create(ctx, *entry); err != nil {
				return fmt.Errorf("writing audit entry: %w", err)
			}
		}
		return nil
	})
}

func (s *Store) List(ctx context.Context) (map[string][]byte, error) {
	rows, err := s.q.ListSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing settings: %w", err)
	}
	return s.revealAll(rows)
}

// revealAll opens every row for a listing. A secret that does not open is left
// out, so it reads as unset, and the start-time report says why.
func (s *Store) revealAll(rows []dbgen.Setting) (map[string][]byte, error) {
	out := make(map[string][]byte, len(rows))
	for _, r := range rows {
		v, err := s.reveal(r.Key, []byte(r.Value))
		if errors.Is(err, admin.ErrSecretUnreadable) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("reading setting %q: %w", r.Key, err)
		}
		out[r.Key] = v
	}
	return out, nil
}

// errYield rolls a conditional pair write back: somebody stored a certificate
// or a key first.
var errYield = errors.New("an SP certificate or key is already stored")

// SetSAMLSPPair writes the SAML service-provider certificate and key and the
// audit entry that says so in one transaction: the pair is not there without
// its entry, nor the entry without its pair. It reports whether it wrote.
//
// With ifAbsent, each row is written only if it is still empty, and the whole
// write is abandoned (false, no error, no entry) when either is not. The
// conflicting row's lock is the gate (see SetSettingIfEmpty), so two servers
// saving at once cannot both write: the second waits for the first, finds its
// rows filled and yields. Without ifAbsent the pair replaces whatever is there.
func (s *Store) SetSAMLSPPair(ctx context.Context, certPEM, keyPEM string, ifAbsent bool, e audit.Entry) (bool, error) {
	cert, _ := json.Marshal(certPEM)
	plainKey, _ := json.Marshal(keyPEM)
	key, err := s.seal(admin.KeySAMLKeyPEM, plainKey)
	if err != nil {
		return false, fmt.Errorf("storing the SAML SP certificate and key: %w", err)
	}
	write := func(q *dbgen.Queries, k string, v []byte) error {
		if !ifAbsent {
			return q.SetSetting(ctx, dbgen.SetSettingParams{Key: k, Value: v})
		}
		n, err := q.SetSettingIfEmpty(ctx, dbgen.SetSettingIfEmptyParams{Key: k, Value: v})
		if err != nil {
			return err
		}
		if n == 0 {
			return errYield
		}
		return nil
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		// Certificate first, always, so two writers take the same lock first.
		if err := write(q, admin.KeySAMLCertPEM, cert); err != nil {
			return err
		}
		if err := write(q, admin.KeySAMLKeyPEM, key); err != nil {
			return err
		}
		if err := auditstore.New(q).Create(ctx, e); err != nil {
			return fmt.Errorf("writing audit entry: %w", err)
		}
		return nil
	})
	if errors.Is(err, errYield) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("storing the SAML SP certificate and key: %w", err)
	}
	return true, nil
}

// inTx runs fn in one transaction, run again when Postgres aborts it to break a
// lock cycle (dbretry has the rules), so fn must not keep state between calls.
func (s *Store) inTx(ctx context.Context, fn func(q *dbgen.Queries) error) error {
	if s.db == nil {
		return fn(s.q)
	}
	return dbretry.Do(ctx, nil, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("beginning transaction: %w", err)
		}
		defer func() { _ = tx.Rollback() }() // a no-op once committed
		if err := fn(s.q.WithTx(tx)); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing: %w", err)
		}
		return nil
	})
}
