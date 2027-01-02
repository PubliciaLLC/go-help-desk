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
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Store implements admin.Store, admin.ManyGetter, admin.SPPairStore and admin.SMTPStore.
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

// seal returns the JSON to store for value under key, sealed for the
// transaction q runs in (database.SealSecret). A secret is sealed as the JSON
// text of the value, and the envelope is stored as a JSON string. The empty
// string stays empty, because unset is the empty string everywhere. A secret
// with no key, or under a key the check row does not name, is refused, never
// stored in clear or under the wrong key.
func (s *Store) seal(ctx context.Context, q *dbgen.Queries, key string, value []byte) ([]byte, error) {
	if !admin.IsSecretKey(key) || atrest.IsEmptyJSONString(value) {
		return value, nil
	}
	sealed, err := database.SealSecret(ctx, q, s.key, settingLocation(key), string(value))
	if err != nil {
		return nil, fmt.Errorf("setting %q: %w", key, err)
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
	return s.setMany(ctx, map[string][]byte{key: value}, nil, nil)
}

// SetMany writes every value, and the audit entry when there is one, in one
// transaction: all or none.
func (s *Store) SetMany(ctx context.Context, values map[string][]byte, entry *audit.Entry) error {
	return s.setMany(ctx, values, entry, nil)
}

// SetManyKeepingLinks is SetMany that also moves the single sign-on links of a
// renamed provider: the settings and the links change together or not at all.
func (s *Store) SetManyKeepingLinks(ctx context.Context, values map[string][]byte, entry *audit.Entry, k admin.LinksKept, moved audit.Entry) error {
	return s.setMany(ctx, values, entry, func(q *dbgen.Queries) error {
		var n int64
		var err error
		if k.Protocol == "saml" {
			n, err = q.KeepSAMLLinks(ctx, dbgen.KeepSAMLLinksParams{OldProvider: k.From, NewProvider: k.To})
		} else {
			n, err = q.KeepOIDCLinks(ctx, dbgen.KeepOIDCLinksParams{OldProvider: k.From, NewProvider: k.To})
		}
		if err != nil {
			return fmt.Errorf("moving single sign-on links: %w", err)
		}
		e := moved // a retried transaction starts from the entry as given
		e.After = map[string]any{"auth": k.Protocol, "count": n}
		return auditstore.New(q).Create(ctx, e)
	})
}

func (s *Store) setMany(ctx context.Context, values map[string][]byte, entry *audit.Entry, also func(*dbgen.Queries) error) error {
	// Sorted so two saves lock rows in one order (the SAML pair stays
	// certificate first, as in SetSAMLSPPair).
	keys := slices.Sorted(maps.Keys(values))
	return s.inTx(ctx, func(q *dbgen.Queries) error {
		// Sealed inside the transaction, before the first row is written, so a
		// missing or out-of-date key writes nothing.
		stored := make([][]byte, len(keys))
		for i, k := range keys {
			v, err := s.seal(ctx, q, k, values[k])
			if err != nil {
				return err
			}
			stored[i] = v
		}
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
		if also != nil {
			return also(q)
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
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		// Sealed first, inside the transaction: a refused key writes nothing.
		key, err := s.seal(ctx, q, admin.KeySAMLKeyPEM, plainKey)
		if err != nil {
			return fmt.Errorf("storing the SAML SP certificate and key: %w", err)
		}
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
	return database.InTxRetry(ctx, s.db, s.q, fn)
}

// smtpReadKeys are the seven outgoing-mail rows: the configuration, the password
// and the switch, read together by ReadSMTP.
var smtpReadKeys = []string{
	admin.KeySMTPHost, admin.KeySMTPPort, admin.KeySMTPUser, admin.KeySMTPFrom,
	admin.KeySMTPSecurity, admin.KeySMTPPassword, admin.KeySMTPEnabled,
}

// smtpConfigKeys are the six configuration rows ClearSMTP removes. The switch
// is not one of them: it survives a clear.
var smtpConfigKeys = []string{
	admin.KeySMTPHost, admin.KeySMTPPort, admin.KeySMTPUser,
	admin.KeySMTPFrom, admin.KeySMTPSecurity, admin.KeySMTPPassword,
}

// errNoTransaction is what every outgoing-mail write returns from a store that
// cannot run one: a write without its lock would not be atomic with its check.
var errNoTransaction = errors.New("outgoing email writes need a transaction: build the store with NewWithDB")

// readSMTP reads the seven outgoing-mail rows in one statement on q, and reveals
// the password. A password that does not open is reported, not returned, and the
// rest of the state is still read.
func (s *Store) readSMTP(ctx context.Context, q *dbgen.Queries) (admin.StoredSMTP, error) {
	rows, err := q.GetSettingsByKeys(ctx, smtpReadKeys)
	if err != nil {
		return admin.StoredSMTP{}, fmt.Errorf("reading outgoing email settings: %w", err)
	}
	vals := make(map[string][]byte, len(rows))
	unreadable := false
	for _, r := range rows {
		v, err := s.reveal(r.Key, []byte(r.Value))
		if errors.Is(err, admin.ErrSecretUnreadable) {
			if r.Key == admin.KeySMTPPassword {
				unreadable = true
			}
			continue
		}
		if err != nil {
			return admin.StoredSMTP{}, fmt.Errorf("reading outgoing email settings: %w", err)
		}
		vals[r.Key] = v
	}
	return admin.DecodeStoredSMTP(vals, unreadable)
}

// lockSMTP takes the outgoing-mail lock for the rest of the transaction.
func lockSMTP(ctx context.Context, q *dbgen.Queries) error {
	if err := q.LockSMTPSettings(ctx); err != nil {
		return fmt.Errorf("locking outgoing email settings: %w", err)
	}
	return nil
}

// ReadSMTP is the stored outgoing-mail state, read in one statement.
func (s *Store) ReadSMTP(ctx context.Context) (admin.StoredSMTP, error) {
	return s.readSMTP(ctx, s.q)
}

// SaveSMTP saves the outgoing-mail settings and the audit entry in one transaction,
// under the outgoing-mail lock. The stored state is read under the lock and the
// save is decided by admin.PlanSMTPSave on that state, so Rule P and the
// no-encryption rule see the rows the write replaces. A nil password keeps the
// stored row; a non-nil one is sealed and replaces it.
func (s *Store) SaveSMTP(ctx context.Context, in admin.SMTPSettings, password *admin.SMTPSecret, build admin.SaveAudit) error {
	if s.db == nil {
		return errNoTransaction
	}
	if build == nil {
		return errors.New("a save needs an audit entry builder")
	}
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := lockSMTP(ctx, q); err != nil {
			return err
		}
		cur, err := s.readSMTP(ctx, q)
		if err != nil {
			return err
		}
		w, err := admin.PlanSMTPSave(cur, in, password)
		if err != nil {
			return err
		}
		for _, r := range []struct {
			key string
			val any
		}{
			{admin.KeySMTPHost, w.Settings.Host},
			{admin.KeySMTPPort, w.Settings.Port},
			{admin.KeySMTPUser, w.Settings.User},
			{admin.KeySMTPFrom, w.Settings.From},
			{admin.KeySMTPSecurity, string(w.Settings.Security)},
		} {
			if err := s.putRow(ctx, q, r.key, r.val); err != nil {
				return err
			}
		}
		if w.Password != nil {
			if err := s.putRow(ctx, q, admin.KeySMTPPassword, w.Password.Reveal()); err != nil {
				return err
			}
		}
		return s.writeAudit(ctx, q, build(cur, w))
	})
	if err != nil {
		return fmt.Errorf("saving outgoing email settings: %w", err)
	}
	return nil
}

// ClearSMTP removes the configuration rows and the password, and the audit entry
// with them, in one transaction under the lock. The switch row is kept.
func (s *Store) ClearSMTP(ctx context.Context, build admin.StateAudit) error {
	if s.db == nil {
		return errNoTransaction
	}
	if build == nil {
		return errors.New("a clear needs an audit entry builder")
	}
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := lockSMTP(ctx, q); err != nil {
			return err
		}
		cur, err := s.readSMTP(ctx, q)
		if err != nil {
			return err
		}
		if _, err := q.DeleteSettingsByKeys(ctx, smtpConfigKeys); err != nil {
			return fmt.Errorf("removing outgoing email settings: %w", err)
		}
		return s.writeAudit(ctx, q, build(cur))
	})
	if err != nil {
		return fmt.Errorf("clearing outgoing email settings: %w", err)
	}
	return nil
}

// SetSMTPEnabled writes the Send email switch and its audit entry in one transaction
// under the lock.
func (s *Store) SetSMTPEnabled(ctx context.Context, on bool, build admin.StateAudit) error {
	if s.db == nil {
		return errNoTransaction
	}
	if build == nil {
		return errors.New("a switch needs an audit entry builder")
	}
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := lockSMTP(ctx, q); err != nil {
			return err
		}
		cur, err := s.readSMTP(ctx, q)
		if err != nil {
			return err
		}
		if err := s.putRow(ctx, q, admin.KeySMTPEnabled, on); err != nil {
			return err
		}
		return s.writeAudit(ctx, q, build(cur))
	})
	if err != nil {
		return fmt.Errorf("saving the sending switch: %w", err)
	}
	return nil
}

// putRow writes one setting as JSON on q, sealing it when its key is secret.
func (s *Store) putRow(ctx context.Context, q *dbgen.Queries, key string, val any) error {
	plain, err := json.Marshal(val)
	if err != nil {
		return fmt.Errorf("encoding setting %q: %w", key, err)
	}
	stored, err := s.seal(ctx, q, key, plain)
	if err != nil {
		return err
	}
	return q.SetSetting(ctx, dbgen.SetSettingParams{Key: key, Value: json.RawMessage(stored)})
}

func (s *Store) writeAudit(ctx context.Context, q *dbgen.Queries, e audit.Entry) error {
	if err := auditstore.New(q).Create(ctx, e); err != nil {
		return fmt.Errorf("writing audit entry: %w", err)
	}
	return nil
}
