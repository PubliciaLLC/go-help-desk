package user

import (
	"context"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

type deadlineAudit struct {
	audit.Store
	bounded bool
}

func (a *deadlineAudit) Create(ctx context.Context, _ audit.Entry) error {
	_, a.bounded = ctx.Deadline()
	return nil
}

// A user audit write is detached from its caller, and still has a time limit of
// its own, so one stuck on a lock cannot hold the caller for ever.
func TestWriteAuditEntry_HasADeadline(t *testing.T) {
	a := &deadlineAudit{}
	(&Service{audit: a}).writeAuditEntry(context.Background(), audit.Entry{})
	if !a.bounded {
		t.Fatal("the audit write had no deadline")
	}
}
