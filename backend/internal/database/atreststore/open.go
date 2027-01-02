// Package atreststore is the start-time guard for secrets at rest. At each start
// it checks that this process's SESSION_SECRET opens the stored secrets, using
// the secret_key_check row, and refuses to start when it does not and something
// would be lost by carrying on. It also seals any secret still stored in clear.
package atreststore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

const (
	// lockKey serialises starts, so replicas that boot together write one canary.
	lockKey = 7706601

	canaryPlain    = "ghd key check"
	canaryLocation = "secret_key_check/canary"
)

// Report says what a start did to the check row and to the stored secrets.
type Report struct {
	KeyID      string   // the key this start runs under
	Created    bool     // the check row did not exist and was written
	Rekeyed    bool     // the row named another key, and no stored value was sealed under it
	Sealed     int      // legacy plaintext secrets this start sealed
	Unreadable []string // locations of secrets sealed under this key that do not open
}

// valueKind says what a stored secret holds.
type valueKind int

const (
	unset     valueKind = iota // the empty string: nothing to seal
	sealed                     // an envelope: check it opens
	plaintext                  // legacy text: seal it
)

// storedValue is one secret as the database holds it. id names its row within
// the location. env is the envelope when the value is sealed, and plain is the
// text to seal when it is legacy plaintext.
type storedValue struct {
	id    string
	kind  valueKind
	env   string
	plain string
}

// location is one kind of stored secret. Its values are sealed with the
// associated data prefix+id, which binds each value to its row. list reads the
// values, under a row lock when lock is true (the read-only verdict passes
// false); write stores a sealed value for one row.
//
// restore stores a plaintext value back, for unseal. discard clears a value that
// cannot be opened, and whatever depends on it, for adopt.
type location struct {
	prefix  string
	list    func(ctx context.Context, q *dbgen.Queries, lock bool) ([]storedValue, error)
	write   func(ctx context.Context, q *dbgen.Queries, id, env string) error
	restore func(ctx context.Context, q *dbgen.Queries, id, plain string) error
	discard func(ctx context.Context, q *dbgen.Queries, id string) error
}

// settingFlags names the enabled flag of each reputation provider whose key is
// a secret. Adoption clears a key and switches its provider off with it: a
// provider is never enabled with no key (service.go, the settings endpoint).
var settingFlags = map[string]string{
	admin.KeyAttachmentReputationVirusTotalKey:   admin.KeyAttachmentReputationVirusTotalEnabled,
	admin.KeyAttachmentReputationMetaDefenderKey: admin.KeyAttachmentReputationMetaDefenderEnabled,
	admin.KeyAttachmentReputationPolySwarmKey:    admin.KeyAttachmentReputationPolySwarmEnabled,
}

// settingsLocations is the write-only settings (admin.SecretKeys). A setting is
// sealed as the JSON text of its value, as adminstore writes it.
func settingsLocations() []location {
	keys := admin.SecretKeys()
	return []location{{
		prefix: "settings/",
		list: func(ctx context.Context, q *dbgen.Queries, lock bool) ([]storedValue, error) {
			read := q.GetSecretSettingsForUpdate
			if !lock {
				read = q.GetSecretSettingsPeek
			}
			rows, err := read(ctx, keys)
			if err != nil {
				return nil, fmt.Errorf("reading stored settings: %w", err)
			}
			out := make([]storedValue, 0, len(rows))
			for _, r := range rows {
				out = append(out, classify(r.Key, []byte(r.Value)))
			}
			return out, nil
		},
		write: func(ctx context.Context, q *dbgen.Queries, id, env string) error {
			raw, err := json.Marshal(env)
			if err != nil {
				return fmt.Errorf("encoding sealed setting: %w", err)
			}
			return q.SetSetting(ctx, dbgen.SetSettingParams{Key: id, Value: raw})
		},
		// plain is the setting's JSON text, as it was sealed.
		restore: func(ctx context.Context, q *dbgen.Queries, id, plain string) error {
			return q.SetSetting(ctx, dbgen.SetSettingParams{Key: id, Value: []byte(plain)})
		},
		discard: func(ctx context.Context, q *dbgen.Queries, id string) error {
			if err := q.SetSetting(ctx, dbgen.SetSettingParams{Key: id, Value: []byte(`""`)}); err != nil {
				return err
			}
			if flag, ok := settingFlags[id]; ok {
				return q.SetSetting(ctx, dbgen.SetSettingParams{Key: flag, Value: []byte("false")})
			}
			return nil
		},
	}}
}

// webhookLocations is the signing secret of each webhook. The secret is stored
// as text, not JSON, and is sealed with the hook's id as its location.
func webhookLocations() []location {
	return []location{{
		prefix: "webhook_configs.secret/",
		list: func(ctx context.Context, q *dbgen.Queries, lock bool) ([]storedValue, error) {
			var rows []dbgen.GetWebhookSecretsForUpdateRow
			var err error
			if lock {
				rows, err = q.GetWebhookSecretsForUpdate(ctx)
			} else {
				var unlocked []dbgen.GetWebhookSecretsPeekRow
				unlocked, err = q.GetWebhookSecretsPeek(ctx)
				for _, r := range unlocked {
					rows = append(rows, dbgen.GetWebhookSecretsForUpdateRow(r))
				}
			}
			if err != nil {
				return nil, fmt.Errorf("reading stored webhook secrets: %w", err)
			}
			out := make([]storedValue, 0, len(rows))
			for _, r := range rows {
				out = append(out, classifyText(r.ID.String(), r.Secret))
			}
			return out, nil
		},
		write: func(ctx context.Context, q *dbgen.Queries, id, env string) error {
			return setWebhookSecret(ctx, q, id, env)
		},
		restore: func(ctx context.Context, q *dbgen.Queries, id, plain string) error {
			return setWebhookSecret(ctx, q, id, plain)
		},
		discard: func(ctx context.Context, q *dbgen.Queries, id string) error {
			uid, err := uuid.Parse(id)
			if err != nil {
				return fmt.Errorf("parsing webhook id: %w", err)
			}
			n, err := q.DisableUnreadableWebhook(ctx, uid)
			if err != nil {
				return err
			}
			if n != 1 {
				return fmt.Errorf("webhook %s was not updated", id)
			}
			return nil
		},
	}}
}

// setWebhookSecret stores the secret column of one hook, sealed or plain.
func setWebhookSecret(ctx context.Context, q *dbgen.Queries, id, value string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("parsing webhook id: %w", err)
	}
	n, err := q.SetWebhookSecret(ctx, dbgen.SetWebhookSecretParams{ID: uid, Secret: value})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("webhook %s was not updated", id)
	}
	return nil
}

// usersLocations is the TOTP secret of each account. The secret is sealed with
// the account's id as its location. Its fingerprint is not touched: it was
// taken over the plaintext when the secret was written.
func usersLocations() []location {
	return []location{{
		prefix: "users.mfa_secret/",
		list: func(ctx context.Context, q *dbgen.Queries, lock bool) ([]storedValue, error) {
			var rows []dbgen.GetUserMFASecretsForUpdateRow
			var err error
			if lock {
				rows, err = q.GetUserMFASecretsForUpdate(ctx)
			} else {
				var unlocked []dbgen.GetUserMFASecretsPeekRow
				unlocked, err = q.GetUserMFASecretsPeek(ctx)
				for _, r := range unlocked {
					rows = append(rows, dbgen.GetUserMFASecretsForUpdateRow(r))
				}
			}
			if err != nil {
				return nil, fmt.Errorf("reading stored TOTP secrets: %w", err)
			}
			out := make([]storedValue, 0, len(rows))
			for _, r := range rows {
				out = append(out, classifyText(r.ID.String(), r.MfaSecret))
			}
			return out, nil
		},
		write: func(ctx context.Context, q *dbgen.Queries, id, env string) error {
			return setUserMFASecret(ctx, q, id, env)
		},
		restore: func(ctx context.Context, q *dbgen.Queries, id, plain string) error {
			return setUserMFASecret(ctx, q, id, plain)
		},
		discard: func(ctx context.Context, q *dbgen.Queries, id string) error {
			uid, err := uuid.Parse(id)
			if err != nil {
				return fmt.Errorf("parsing user id: %w", err)
			}
			n, err := q.ClearUnreadableMFA(ctx, uid)
			if err != nil {
				return err
			}
			if n != 1 {
				return fmt.Errorf("user %s was not updated", id)
			}
			return nil
		},
	}}
}

// setUserMFASecret stores the TOTP secret of one account, sealed or plain. The
// fingerprint is not touched: it was taken over the plaintext.
func setUserMFASecret(ctx context.Context, q *dbgen.Queries, id, value string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("parsing user id: %w", err)
	}
	n, err := q.SetUserMFASecret(ctx, dbgen.SetUserMFASecretParams{ID: uid, MfaSecret: value})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("user %s was not updated", id)
	}
	return nil
}

// allLocations is every stored secret the start seals and checks.
func allLocations() []location {
	locs := settingsLocations()
	locs = append(locs, webhookLocations()...)
	return append(locs, usersLocations()...)
}

// classifyText says what a stored text secret holds.
func classifyText(id, stored string) storedValue {
	switch {
	case stored == "":
		return storedValue{id: id, kind: unset}
	case atrest.IsSealed(stored):
		return storedValue{id: id, kind: sealed, env: stored}
	default:
		return storedValue{id: id, kind: plaintext, plain: stored}
	}
}

// classify says what a stored setting holds.
func classify(id string, raw []byte) storedValue {
	if env, ok := atrest.EnvelopeIn(raw); ok {
		return storedValue{id: id, kind: sealed, env: env}
	}
	if atrest.IsEmptyJSONString(raw) {
		return storedValue{id: id, kind: unset}
	}
	return storedValue{id: id, kind: plaintext, plain: string(raw)}
}

// Open checks the check row against key and, when nothing would be lost,
// brings the row up to date. It then seals every legacy plaintext secret. It
// runs in one transaction under an advisory lock. It refuses, and writes
// nothing, when the row does not open under key, or when a stored value is
// sealed under another key.
func Open(ctx context.Context, db *sql.DB, key *atrest.Key) (Report, error) {
	return open(ctx, db, key, allLocations())
}

// open is Open with the locations to check and seal.
func open(ctx context.Context, db *sql.DB, key *atrest.Key, locs []location) (Report, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Report{}, fmt.Errorf("beginning secrets check: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
		return Report{}, fmt.Errorf("locking secrets check: %w", err)
	}

	q := dbgen.New(tx)
	// The check row before any stored value, as every writer of one does.
	if err := lockCheck(ctx, q); err != nil {
		return Report{}, err
	}
	j, err := judge(ctx, q, key, locs, true)
	if err != nil {
		return Report{}, err
	}
	switch j.verdict {
	case WaitRotation:
		return Report{}, mismatchError(j.detail.StoredKeyID, key.ID())
	case WaitDamaged:
		return Report{}, canaryDamagedError()
	case WaitUnsealed:
		return Report{}, unsealedError()
	}

	rep := Report{KeyID: key.ID()}
	if !j.rowOurs {
		canary, err := key.Seal(canaryLocation, canaryPlain)
		if err != nil {
			return Report{}, fmt.Errorf("sealing key check canary: %w", err)
		}
		if j.hasRow {
			err = q.RekeySecretKeyCheck(ctx, dbgen.RekeySecretKeyCheckParams{KeyID: key.ID(), Canary: canary})
			rep.Rekeyed = true
		} else {
			err = q.InsertSecretKeyCheck(ctx, dbgen.InsertSecretKeyCheckParams{KeyID: key.ID(), Canary: canary})
			rep.Created = true
		}
		if err != nil {
			return Report{}, fmt.Errorf("writing secret key check: %w", err)
		}
	}

	if err := sealLocations(ctx, q, key, locs, &rep); err != nil {
		return Report{}, err
	}
	if rep.Sealed > 0 {
		if err := recordSealed(ctx, q, rep.Sealed); err != nil {
			return Report{}, err
		}
	}
	return rep, commit(tx)
}

// sealLocations seals each legacy plaintext secret under key and records each
// sealed value under key that does not open. Values sealed under another key
// never reach here: the foreign check refused the start first.
func sealLocations(ctx context.Context, q *dbgen.Queries, key *atrest.Key, locs []location, rep *Report) error {
	for _, l := range locs {
		vals, err := l.list(ctx, q, true)
		if err != nil {
			return err
		}
		for _, v := range vals {
			loc := l.prefix + v.id
			switch v.kind {
			case sealed:
				if _, err := key.Open(loc, v.env); err != nil {
					rep.Unreadable = append(rep.Unreadable, loc)
				}
			case plaintext:
				env, err := key.Seal(loc, v.plain)
				if err != nil {
					return fmt.Errorf("sealing %s: %w", loc, err)
				}
				if err := l.write(ctx, q, v.id, env); err != nil {
					return fmt.Errorf("storing sealed %s: %w", loc, err)
				}
				rep.Sealed++
			}
		}
	}
	return nil
}

func commit(tx *sql.Tx) error {
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing secrets check: %w", err)
	}
	return nil
}

// unsealedError is the refusal for the unseal marker. Nothing is sealed under
// any key, so there is nothing to open: the start waits for adoption, which
// seals the plaintext under the key it is given and discards nothing.
func unsealedError() error {
	return verdictError{kind: ErrUnsealed, msg: "the stored secrets were unsealed for a rollback and are not sealed under any key. " +
		"Nothing was changed. This process waits in maintenance mode and seals nothing. To run this release with its secrets " +
		"sealed, run `server adopt-secrets-key` with the SESSION_SECRET; it discards nothing. Only that command clears the marker"}
}

// canaryDamagedError is the refusal for a check row that names this key and
// does not open under it. A failure means the row was changed or damaged, not
// that the secret is wrong: a wrong secret is the key id comparison.
func canaryDamagedError() error {
	return verdictError{kind: ErrCanaryDamaged, msg: "the secret_key_check row does not open under this SESSION_SECRET: " +
		"it was changed or damaged. Nothing was changed. Restore the database from a backup, " +
		"or run `server adopt-secrets-key` (it lists what it would discard first)"}
}

// foreignKeyID returns the key id of the first stored value sealed under a key
// other than current. Values that are not v1 envelopes are not counted: they are
// unreadable, not sealed under another key, and must not block a start forever.
func foreignKeyID(ctx context.Context, q *dbgen.Queries, current string, locs []location, locked bool) (string, bool, error) {
	for _, l := range locs {
		vals, err := l.list(ctx, q, locked)
		if err != nil {
			return "", false, err
		}
		for _, v := range vals {
			if v.kind != sealed {
				continue
			}
			if id, ok := atrest.KeyIDOf(v.env); ok && id != current {
				return id, true, nil
			}
		}
	}
	return "", false, nil
}

// mismatchError names the two key ids, never a secret. It is the message an
// operator reads on a refused start, so it names the commands that fix it.
func mismatchError(stored, current string) error {
	return verdictError{kind: ErrKeyMismatch, msg: fmt.Sprintf("SESSION_SECRET does not open this database's stored secrets "+
		"(stored key id %s, this SESSION_SECRET's key id %s). Nothing was changed. "+
		"If SESSION_SECRET was changed by mistake, set it back. To change it on purpose, run "+
		"`server rotate-secrets --confirm` and give it the old SESSION_SECRET at its prompt or with "+
		"--previous-secret-file; the old value never goes in .env. Waiting servers start by themselves "+
		"once it has run. If the old value is lost, run `server adopt-secrets-key`, which discards "+
		"the stored secrets that cannot be read (it lists them first)",
		stored, current)}
}
