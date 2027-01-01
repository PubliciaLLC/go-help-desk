package testutil

// Writes of an sla_records row that a test needs to set a scene. The server
// records a resolution together with the first response, and stamps breaches
// through StampSLACrossings; neither can set one of these columns on its own.

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// MarkSLAResolved records a resolution on the record, with the elapsed reading
// frozen at it, and stamps no breach.
func MarkSLAResolved(t testing.TB, db dbgen.DBTX, recordID uuid.UUID, at time.Time, elapsedSeconds int64) {
	t.Helper()
	execOne(t, db, `UPDATE sla_records SET resolved_at = $2, resolution_elapsed_at_met_seconds = $3 WHERE id = $1`,
		recordID, at, elapsedSeconds)
}

// MarkSLABreached stamps the breach columns given (nil leaves one alone),
// keeping a stamp that is already there.
func MarkSLABreached(t testing.TB, db dbgen.DBTX, recordID uuid.UUID, response, resolution *time.Time) {
	t.Helper()
	execOne(t, db, `UPDATE sla_records SET response_breached_at = COALESCE(response_breached_at, $2),
		resolution_breached_at = COALESCE(resolution_breached_at, $3) WHERE id = $1`,
		recordID, response, resolution)
}

// execOne runs a write that must hit exactly one row, so a setup that names the
// wrong row fails here rather than in whatever it was setting up.
func execOne(t testing.TB, db dbgen.DBTX, query string, args ...any) {
	t.Helper()
	res, err := db.ExecContext(context.Background(), query, args...)
	if err != nil {
		t.Fatalf("setting up a row: %v", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("setting up a row: %d rows changed (err %v)", n, err)
	}
}
