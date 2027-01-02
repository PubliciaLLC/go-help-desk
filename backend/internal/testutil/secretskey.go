package testutil

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// UseSecretsKey makes the database's secret key check name key, as a start does
// (atreststore.Open), so a sealed write under key is allowed
// (database.SealSecret). Without it a sealed write is refused: a store that
// seals with no check row stores under no key nothing checks. Call it first in
// the test's transaction, or on the isolated database before the test writes.
//
// The canary text is the one atreststore writes. testutil cannot import
// atreststore (its own tests import testutil), so the two are kept equal here.
func UseSecretsKey(t testing.TB, db dbgen.DBTX, key *atrest.Key) {
	t.Helper()
	canary, err := key.Seal("secret_key_check/canary", "ghd key check")
	if err != nil {
		t.Fatalf("sealing key check canary: %v", err)
	}
	execOne(t, db, `INSERT INTO secret_key_check (id, key_id, canary) VALUES (true, $1, $2)
		ON CONFLICT (id) DO UPDATE SET key_id = EXCLUDED.key_id, canary = EXCLUDED.canary`,
		key.ID(), canary)
}
