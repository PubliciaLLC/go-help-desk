package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/stretchr/testify/require"
)

// fakeInnerSLA is a ticket.SLAService double that counts calls and can be
// told to fail, so a test can tell "gatedSLA short-circuited" from "gatedSLA
// delegated and the inner call happened to fail".
type fakeInnerSLA struct {
	attachCalls, firstResponseCalls, resolvedCalls int
	err                                            error
}

func (f *fakeInnerSLA) AttachPolicy(context.Context, ticket.SLATx, ticket.Ticket) error {
	f.attachCalls++
	return f.err
}

func (f *fakeInnerSLA) RecordFirstResponse(context.Context, ticket.SLATx, ticket.Ticket, time.Time) error {
	f.firstResponseCalls++
	return f.err
}

func (f *fakeInnerSLA) RecordResolved(context.Context, ticket.SLATx, ticket.Ticket, time.Time) error {
	f.resolvedCalls++
	return f.err
}

// mutableEnabler is a slaEnabler whose answer can change between calls,
// standing in for the live admin-settings read gatedSLA does against
// adminSvc.SLAEnabled. Its whole point is that flipping `on` takes effect on
// the very next call, with no reconstruction of gatedSLA — that is what
// "checked live, not decided once at boot" means. err, when set, is what
// SLAEnabled returns instead, standing in for a transient store failure.
type mutableEnabler struct {
	on  bool
	err error
}

func (m *mutableEnabler) SLAEnabled(context.Context) (bool, error) { return m.on, m.err }

// ── gatedSLA ──────────────────────────────────────────────────────────────────

// The core regression for #2, narrowed by #216: with the feature off,
// AttachPolicy is a no-op that never reaches the inner service — the shape of
// the bug where an admin's Settings-page toggle attached no records and ran
// no sweep. RecordFirstResponse/RecordResolved are deliberately NOT part of
// this any more (#216): they always delegate, toggle or not, because writing
// a fact onto an sla_records row that already exists is always safe, and
// gating it used to silently drop the fact instead of deferring it.
func TestGatedSLA_AttachPolicyNoOpsWhenDisabled(t *testing.T) {
	inner := &fakeInnerSLA{}
	admin := &mutableEnabler{on: false}
	g := newGatedSLA(inner, admin)

	require.NoError(t, g.AttachPolicy(context.Background(), nil, ticket.Ticket{ID: uuid.New()}))

	require.Zero(t, inner.attachCalls, "the inner service must not be called while disabled")
}

// TestGatedSLA_RecordMethodsAlwaysDelegateRegardlessOfToggle pins #216: unlike
// AttachPolicy, RecordFirstResponse/RecordResolved must reach the inner
// service whether the toggle is on or off, since a record they'd write onto
// only exists because the toggle was on when the ticket was created.
func TestGatedSLA_RecordMethodsAlwaysDelegateRegardlessOfToggle(t *testing.T) {
	for _, on := range []bool{true, false} {
		t.Run(map[bool]string{true: "toggle on", false: "toggle off"}[on], func(t *testing.T) {
			inner := &fakeInnerSLA{}
			admin := &mutableEnabler{on: on}
			g := newGatedSLA(inner, admin)

			require.NoError(t, g.RecordFirstResponse(context.Background(), nil, ticket.Ticket{ID: uuid.New()}, time.Now()))
			require.NoError(t, g.RecordResolved(context.Background(), nil, ticket.Ticket{ID: uuid.New()}, time.Now()))

			require.Equal(t, 1, inner.firstResponseCalls, "RecordFirstResponse must always delegate")
			require.Equal(t, 1, inner.resolvedCalls, "RecordResolved must always delegate")
		})
	}
}

// The other half: enabled, AttachPolicy delegates and the inner error (or
// success) passes through unchanged.
func TestGatedSLA_DelegatesWhenEnabled(t *testing.T) {
	inner := &fakeInnerSLA{}
	admin := &mutableEnabler{on: true}
	g := newGatedSLA(inner, admin)

	require.NoError(t, g.AttachPolicy(context.Background(), nil, ticket.Ticket{ID: uuid.New()}))
	require.NoError(t, g.RecordFirstResponse(context.Background(), nil, ticket.Ticket{ID: uuid.New()}, time.Now()))
	require.NoError(t, g.RecordResolved(context.Background(), nil, ticket.Ticket{ID: uuid.New()}, time.Now()))

	require.Equal(t, 1, inner.attachCalls)
	require.Equal(t, 1, inner.firstResponseCalls)
	require.Equal(t, 1, inner.resolvedCalls)

	inner.err = errors.New("boom")
	require.ErrorIs(t, g.RecordResolved(context.Background(), nil, ticket.Ticket{ID: uuid.New()}, time.Now()), inner.err,
		"a real failure from the inner service must still surface")
}

// The regression #2 is actually about: flipping the SAME underlying setting
// changes gatedSLA's behaviour on its very next call, with no restart and no
// reconstruction — proving the check is live, not a value baked in at
// construction the way cfg.SLAEnabled used to be.
func TestGatedSLA_ReadsTheSettingLiveNotOnceAtConstruction(t *testing.T) {
	inner := &fakeInnerSLA{}
	admin := &mutableEnabler{on: false}
	g := newGatedSLA(inner, admin)

	require.NoError(t, g.AttachPolicy(context.Background(), nil, ticket.Ticket{ID: uuid.New()}))
	require.Zero(t, inner.attachCalls, "starts disabled: no-op")

	// An admin flips the Settings-page toggle on. Nothing about g is rebuilt.
	admin.on = true

	require.NoError(t, g.AttachPolicy(context.Background(), nil, ticket.Ticket{ID: uuid.New()}))
	require.Equal(t, 1, inner.attachCalls, "the very next call must pick up the toggle with no restart")

	// And flipping it back off stops it again, just as live.
	admin.on = false
	require.NoError(t, g.AttachPolicy(context.Background(), nil, ticket.Ticket{ID: uuid.New()}))
	require.Equal(t, 1, inner.attachCalls, "turning the toggle back off must take effect immediately too")
}

// A switch that cannot be read is not "off": the ticket would commit with no
// record and nothing would ever write it (#1163). The error refuses the ticket.
func TestGatedSLA_AttachPolicyFailsWhenTheSwitchCannotBeRead(t *testing.T) {
	inner := &fakeInnerSLA{}
	boom := errors.New("connection reset by peer")
	g := newGatedSLA(inner, &mutableEnabler{on: true, err: boom})

	require.ErrorIs(t, g.AttachPolicy(context.Background(), nil, ticket.Ticket{ID: uuid.New()}), boom)
	require.Zero(t, inner.attachCalls, "nothing may be attached on a switch nobody could read")
}

// ── runSLASweepTick ───────────────────────────────────────────────────────────

// The breach-sweep goroutine used to be gated on cfg.SLAEnabled at startup —
// the other half of the same #2 bug. runSLASweepTick is what it now calls on
// every tick, reading the same live setting gatedSLA does.
func TestRunSLASweepTick_SkipsSweepWhenDisabled(t *testing.T) {
	sweptCalls := 0
	ran, res, err := runSLASweepTick(context.Background(),
		func(context.Context) bool { return false },
		func(context.Context, time.Time) (sla.SweepResult, error) {
			sweptCalls++
			return sla.SweepResult{Evaluated: 5, Stamped: 5}, nil
		},
		time.Now(),
	)

	require.NoError(t, err)
	require.False(t, ran, "a disabled tick must report that it did not run")
	require.Equal(t, sla.SweepResult{}, res)
	require.Zero(t, sweptCalls, "the sweep must never be invoked while the feature is off")
}

func TestRunSLASweepTick_RunsAndPropagatesWhenEnabled(t *testing.T) {
	want := sla.SweepResult{Evaluated: 3, Stamped: 1}
	now := time.Now()
	var gotNow time.Time

	ran, res, err := runSLASweepTick(context.Background(),
		func(context.Context) bool { return true },
		func(_ context.Context, n time.Time) (sla.SweepResult, error) {
			gotNow = n
			return want, nil
		},
		now,
	)

	require.NoError(t, err)
	require.True(t, ran)
	require.Equal(t, want, res)
	require.True(t, gotNow.Equal(now), "the sweep must run against the tick's own now, not recompute it")
}

func TestRunSLASweepTick_PropagatesSweepError(t *testing.T) {
	boom := errors.New("db unavailable")
	ran, _, err := runSLASweepTick(context.Background(),
		func(context.Context) bool { return true },
		func(context.Context, time.Time) (sla.SweepResult, error) { return sla.SweepResult{}, boom },
		time.Now(),
	)

	require.True(t, ran, "a sweep that ran and failed is still \"ran\", so its error gets logged, not swallowed")
	require.ErrorIs(t, err, boom)
}

// Same behaviour, this time proving it end to end through the real
// gatedSLA stack and a live admin.Service-shaped setting, rather
// than a hand-rolled function value: flipping the DB setting is what makes
// AttachPolicy AND the sweep tick start working, together, with cfg.SLAEnabled
// never touched at all. RecordFirstResponse/RecordResolved are asserted
// separately below (#216 stopped gating them on this same toggle).
func TestSLAFullyActivatesFromTheDBSettingAloneNoEnvVar(t *testing.T) {
	inner := &fakeInnerSLA{}
	toggle := &mutableEnabler{on: false} // cfg.SLAEnabled is never set anywhere in this test
	svc := newGatedSLA(inner, toggle)
	enabledFn := func(ctx context.Context) bool {
		on, _ := toggle.SLAEnabled(ctx)
		return on
	}

	tk := ticket.Ticket{ID: uuid.New()}
	require.NoError(t, svc.AttachPolicy(context.Background(), nil, tk))
	ran, _, err := runSLASweepTick(context.Background(), enabledFn,
		func(context.Context, time.Time) (sla.SweepResult, error) { return sla.SweepResult{}, nil }, time.Now())
	require.NoError(t, err)
	require.False(t, ran)
	require.Zero(t, inner.attachCalls, "AttachPolicy must not run before the admin turns the feature on")

	// The admin turns SLA tracking on via Settings — the only thing this
	// bundle wires it to. No env var, no restart, no rebuilding svc.
	toggle.on = true

	require.NoError(t, svc.AttachPolicy(context.Background(), nil, tk))
	ran, _, err = runSLASweepTick(context.Background(), enabledFn,
		func(context.Context, time.Time) (sla.SweepResult, error) { return sla.SweepResult{}, nil }, time.Now())
	require.NoError(t, err)

	require.True(t, ran, "the sweep must run once the DB setting alone says enabled")
	require.Equal(t, 1, inner.attachCalls)

	// #216: RecordFirstResponse/RecordResolved always delegate, toggle or
	// not — proven here with the toggle back off, so this is not just the
	// enabled-path coincidentally passing.
	toggle.on = false
	require.NoError(t, svc.RecordFirstResponse(context.Background(), nil, tk, time.Now()))
	require.NoError(t, svc.RecordResolved(context.Background(), nil, tk, time.Now()))
	require.Equal(t, 1, inner.firstResponseCalls)
	require.Equal(t, 1, inner.resolvedCalls)
}

// resolveTx is a ticket transaction holding one SLA record, and records the
// resolution write made to it.
type resolveTx struct {
	ticket.SLATx
	elapsed, target int64
}

func (r *resolveTx) CurrentSLARecordForUpdate(context.Context, uuid.UUID) (*ticket.SLARecordState, error) {
	return &ticket.SLARecordState{ID: uuid.New(), PolicyID: uuid.New()}, nil
}

func (r *resolveTx) SLAPolicyTargets(context.Context, uuid.UUID) (int, int, error) {
	return 30, 60, nil
}

func (r *resolveTx) SetSLAResolvedAndFirstResponse(_ context.Context, _ uuid.UUID, _ time.Time, elapsed, target, _ int64) error {
	r.elapsed, r.target = elapsed, target
	return nil
}

// TestSLAToggleOff_StillRecordsALateResolution pins #236: a late resolution is
// written, with the reading that stamps its breach, through gatedSLA and the
// real sla.Service with the toggle off. The stamp is a fact about lateness, not
// gated on the indicator's visibility.
func TestSLAToggleOff_StillRecordsALateResolution(t *testing.T) {
	g := newGatedSLA(sla.NewService(nil, nil), &mutableEnabler{on: false})
	createdAt := time.Now().Add(-2 * time.Hour)
	tx := &resolveTx{}

	require.NoError(t, g.RecordResolved(context.Background(), tx,
		ticket.Ticket{ID: uuid.New(), CreatedAt: createdAt}, createdAt.Add(90*time.Minute)))

	require.EqualValues(t, 90*60, tx.elapsed)
	require.EqualValues(t, 60*60, tx.target)
}

// discardLogger is a *slog.Logger that writes nowhere, for tests that need a
// non-nil logger but do not care what it says.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
