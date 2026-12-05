package connection

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// An approval re-reads the session it came from after it holds the account's
// row. A recovery or a sign-out that ended the person's sessions first leaves
// nothing to approve from: no connection, no code, no entry, and the request is
// still there unapproved.
func TestApprove_SessionEndedMakesNothing(t *testing.T) {
	e := newEnv(t)
	c := e.register("Claude", webRedirect)
	r := e.authorize(authParams(c, webRedirect))
	e.user.sessionsEnded = true
	e.f.calls = nil

	_, err := e.svc.Approve(ctx, ApproveInput{
		Handle: r.Handle, Binding: r.Binding, UserID: e.user.id, SessionID: "gone",
		ShownRole: e.user.role, Scopes: []string{"tickets:read"},
	})

	if !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("err = %v, want ErrSessionEnded", err)
	}
	if len(e.f.s.grants) != 0 || len(e.auditActions()) != 0 {
		t.Fatalf("grants %d, audit %v: nothing may be made", len(e.f.s.grants), e.auditActions())
	}
	for _, q := range e.f.s.requests {
		if q.userID != nil {
			t.Fatal("the request was approved")
		}
	}
	lock, live := slices.Index(e.f.calls, "LockUser"), slices.Index(e.f.calls, "SessionLive")
	if lock < 0 || live < lock {
		t.Fatalf("calls %v: the session is read after the account's row is held", e.f.calls)
	}
}

// Sign out everywhere with the box, a suspected cloned key and the first second
// factor end the person's sessions and connections together, with one entry.
func TestEndSessionsAndConnections(t *testing.T) {
	for _, tc := range []struct {
		reason string
		actor  bool
	}{
		{ReasonOwnerSignOut, true},
		{ReasonPasskeySuspect, false},
		{ReasonFactorEnrolled, true},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			e := newEnv(t)
			e.approved(webRedirect, "tickets:read")
			e.f.s.audit = nil
			var actor *uuid.UUID
			if tc.actor {
				actor = &e.user.id
			}

			ended, err := e.svc.EndSessionsAndConnections(ctx, actor, e.user.id, tc.reason, nil)

			if err != nil || ended.Connections != 1 || ended.Epoch != 1 {
				t.Fatalf("ended = %+v, err = %v", ended, err)
			}
			if len(e.f.s.grants) != 0 || !e.user.sessionsEnded {
				t.Fatalf("grants %d, sessions ended %v", len(e.f.s.grants), e.user.sessionsEnded)
			}
			for _, q := range e.f.s.requests {
				if q.userID != nil {
					t.Fatal("an approval whose code was not spent survived")
				}
			}
			if len(e.f.s.audit) != 1 {
				t.Fatalf("audit %v", e.auditActions())
			}
			a := e.f.s.audit[0]
			if a.Action != ActionUserRevoked || a.After["connection_reason"] != tc.reason || (a.ActorID != nil) != tc.actor {
				t.Fatalf("entry %+v", a)
			}
		})
	}
}

// Nothing ends unless everything does: a session delete that fails leaves the
// connections, and a connection delete that fails leaves the sessions.
func TestEndSessionsAndConnections_AllOrNothing(t *testing.T) {
	for _, step := range []string{"DeleteGrantsForUser", "EndSessions"} {
		t.Run(step, func(t *testing.T) {
			e := newEnv(t)
			e.approved(webRedirect, "tickets:read")
			e.f.fail[step] = errors.New("refused")

			if _, err := e.svc.EndSessionsAndConnections(ctx, &e.user.id, e.user.id, ReasonOwnerSignOut, nil); err == nil {
				t.Fatal("no error")
			}
			if len(e.f.s.grants) != 1 || e.user.sessionsEnded {
				t.Fatalf("grants %d, sessions ended %v: nothing may change", len(e.f.s.grants), e.user.sessionsEnded)
			}
		})
	}
}

// Only the three reasons; a connection with nothing to delete still ends the
// sessions and writes no entry.
func TestEndSessionsAndConnections_ReasonsAndNothingToDelete(t *testing.T) {
	e := newEnv(t)
	if _, err := e.svc.EndSessionsAndConnections(ctx, nil, e.user.id, ReasonOwner, nil); !errors.Is(err, ErrInvalidReason) {
		t.Fatalf("err = %v, want ErrInvalidReason", err)
	}
	if e.user.sessionsEnded {
		t.Fatal("a refused reason ended the sessions")
	}
	ended, err := e.svc.EndSessionsAndConnections(ctx, nil, e.user.id, ReasonPasskeySuspect, nil)
	if err != nil || ended.Connections != 0 || !e.user.sessionsEnded || len(e.f.s.audit) != 0 {
		t.Fatalf("ended %+v err %v sessions ended %v audit %v", ended, err, e.user.sessionsEnded, e.auditActions())
	}
}

// The first second factor hands its caller a new session, so it ends the
// sessions only while the account still has the epoch of the session asking.
// When a recovery came first (the epoch moved), the asking session is itself
// ended: ErrSessionEnded, and nothing changes, connections included.
func TestEndSessionsAndConnections_FromAStaleEpochChangesNothing(t *testing.T) {
	e := newEnv(t)
	e.approved(webRedirect, "tickets:read")
	e.f.s.audit = nil
	e.user.epoch = 3
	stale, current := int64(2), int64(3)

	if _, err := e.svc.EndSessionsAndConnections(ctx, &e.user.id, e.user.id, ReasonFactorEnrolled, &stale); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("err = %v, want ErrSessionEnded", err)
	}
	if len(e.f.s.grants) != 1 || e.user.sessionsEnded || e.user.epoch != 3 || len(e.f.s.audit) != 0 {
		t.Fatalf("grants %d, sessions ended %v, epoch %d, audit %v: nothing may change",
			len(e.f.s.grants), e.user.sessionsEnded, e.user.epoch, e.auditActions())
	}

	ended, err := e.svc.EndSessionsAndConnections(ctx, &e.user.id, e.user.id, ReasonFactorEnrolled, &current)
	if err != nil || ended.Epoch != 4 || ended.Connections != 1 {
		t.Fatalf("ended %+v err %v", ended, err)
	}
}
