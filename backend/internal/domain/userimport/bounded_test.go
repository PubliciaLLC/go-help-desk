package userimport

import (
	"context"
	"testing"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// stuckAudit is a write that waits on a lock: it returns only when its context
// ends.
type stuckAudit struct{ audit.Store }

func (stuckAudit) Create(ctx context.Context, _ audit.Entry) error {
	<-ctx.Done()
	return ctx.Err()
}

// A create or a summary write that never comes back is given up on, so a chunk
// always ends, even though its writes are detached from the request.
func TestChunk_StuckWritesAreBounded(t *testing.T) {
	f := newFixture()
	f.accounts.stuck = true
	s := f.service()
	s.d.Audit = stuckAudit{}
	s.d.OpTimeout = 20 * time.Millisecond

	done := make(chan ChunkResult, 1)
	go func() {
		res, err := s.Chunk(context.Background(), chunk(user.PasswordNone, rowsN(2)...))
		if err != nil {
			t.Error(err)
		}
		done <- res
	}()
	select {
	case res := <-done:
		if res.Counts.Errors != 2 || res.Rows[0].Reason != ReasonFailed {
			t.Fatalf("result = %+v", res)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the chunk never ended")
	}
}

// The settings reads before the rows are bounded too.
func TestChunk_SettingsReadsHaveADeadline(t *testing.T) {
	f := newFixture()
	f.emailOn = true
	s := f.service()
	var without []string
	seen := func(name string) func(context.Context) (bool, error) {
		return func(ctx context.Context) (bool, error) {
			if _, ok := ctx.Deadline(); !ok {
				without = append(without, name)
			}
			return name != "saml", nil
		}
	}
	s.d.SAMLRequired, s.d.EmailOn = seen("saml"), seen("email")
	in := chunk(user.PasswordGenerated, rowsN(1)...)
	in.Notify = true
	if _, err := s.Chunk(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if len(without) != 0 {
		t.Errorf("read with no deadline: %v", without)
	}
}
