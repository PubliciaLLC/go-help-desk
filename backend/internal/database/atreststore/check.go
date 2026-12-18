package atreststore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// Verdict says whether a process holding one SESSION_SECRET may start on the
// stored secrets. A process that may not start waits in maintenance mode.
type Verdict int

const (
	// Ready means Open succeeds: there is no check row and nothing sealed under
	// another key, or the row names this key and its canary opens, or the row
	// names another key with nothing sealed under it (Open re-keys it).
	Ready Verdict = iota
	// WaitRotation means stored values are sealed under another key, so the
	// secrets are waiting for `server rotate-secrets` or `adopt-secrets-key`.
	WaitRotation
	// WaitDamaged means the check row names this key and its canary does not
	// open: the row was changed or damaged.
	WaitDamaged
)

// String names the verdict for a log line.
func (v Verdict) String() string {
	switch v {
	case Ready:
		return "ready"
	case WaitRotation:
		return "waiting-for-rotation"
	case WaitDamaged:
		return "waiting-damaged-check"
	}
	return fmt.Sprintf("verdict(%d)", int(v))
}

// Detail names the key ids behind a verdict. It is for the log only: no HTTP
// answer and no page may carry it.
type Detail struct {
	StoredKeyID  string // the key the stored secrets (or the check row) name
	CurrentKeyID string // the key this process holds
	CheckRow     bool   // a check row exists, so rotate-secrets has something to work from
}

// Sentinels for the refusals Open makes. Their messages are the operator's
// text; the sentinel lets a caller tell the two apart without matching text.
var (
	// ErrKeyMismatch means stored values are sealed under a key other than this one.
	ErrKeyMismatch = errors.New("stored secrets are sealed under another key")
	// ErrCanaryDamaged means the check row names this key but does not open under it.
	ErrCanaryDamaged = errors.New("the secret_key_check row does not open under this key")
)

// verdictError is an Open refusal: its text is the operator's message, and it
// matches its sentinel with errors.Is.
type verdictError struct {
	kind error
	msg  string
}

func (e verdictError) Error() string { return e.msg }
func (e verdictError) Unwrap() error { return e.kind }

// judgement is what judge read. rowOurs means the check row names this key and
// its canary opened, so nothing needs writing.
type judgement struct {
	verdict Verdict
	detail  Detail
	hasRow  bool
	rowOurs bool
}

// Check reports the verdict for key. It runs in a read-only transaction, so it
// writes nothing, and it takes no row locks: a writer holding a stored secret's
// row does not delay it. The transaction is repeatable-read, so the verdict is
// one consistent view of the secrets. The caller bounds it with ctx.
func Check(ctx context.Context, db *sql.DB, key *atrest.Key) (Verdict, Detail, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return 0, Detail{}, fmt.Errorf("beginning secrets check: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	j, err := judge(ctx, dbgen.New(tx), key, allLocations(), false)
	if err != nil {
		return 0, Detail{}, err
	}
	return j.verdict, j.detail, nil
}

// judge is the start decision, shared by Check and Open. It writes nothing. The
// locked reads are for Open, which holds the start lock and goes on to write;
// Check passes false and reads without row locks.
func judge(ctx context.Context, q *dbgen.Queries, key *atrest.Key, locs []location, locked bool) (judgement, error) {
	stored, err := q.GetSecretKeyCheck(ctx)
	hasRow := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return judgement{}, fmt.Errorf("reading secret key check: %w", err)
	}
	cur := Detail{CurrentKeyID: key.ID(), CheckRow: hasRow}

	if !hasRow || stored.KeyID != key.ID() {
		foreign, found, err := foreignKeyID(ctx, q, key.ID(), locs, locked)
		if err != nil {
			return judgement{}, err
		}
		if found {
			named := foreign
			if hasRow {
				named = stored.KeyID
			}
			return judgement{verdict: WaitRotation, detail: Detail{StoredKeyID: named, CurrentKeyID: key.ID(), CheckRow: hasRow}, hasRow: hasRow}, nil
		}
		return judgement{verdict: Ready, detail: cur, hasRow: hasRow}, nil
	}

	cur.StoredKeyID = stored.KeyID
	if !canaryOpens(key, stored.Canary) {
		return judgement{verdict: WaitDamaged, detail: cur, hasRow: true}, nil
	}
	return judgement{verdict: Ready, detail: cur, hasRow: true, rowOurs: true}, nil
}

// canaryOpens reports whether the canary opens under key as the canary text.
func canaryOpens(key *atrest.Key, canary string) bool {
	got, err := key.Open(canaryLocation, canary)
	return err == nil && got == canaryPlain
}
