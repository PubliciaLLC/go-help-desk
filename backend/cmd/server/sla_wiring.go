package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// loggingSLA reports SLA bookkeeping failures.
//
// The ticket service treats these as non-fatal and discards them: a failure to
// record an SLA timestamp must not fail the resolution it describes. Discarded
// silently, though, a transient database error leaves sla_records.resolved_at
// NULL for good, and the breach evaluator later reports a breach the ticket
// never committed — with nothing anywhere explaining why.
//
// It lives here rather than in the domain because CLAUDE.md puts logging at
// the boundary: domain code returns errors and does not log them. This is the
// boundary, so the wrapper reports what the domain deliberately drops.
type loggingSLA struct {
	inner ticket.SLAService
	log   *slog.Logger
}

func newLoggingSLA(inner ticket.SLAService, log *slog.Logger) ticket.SLAService {
	return &loggingSLA{inner: inner, log: log}
}

func (l *loggingSLA) AttachPolicy(ctx context.Context, t ticket.Ticket) error {
	if err := l.inner.AttachPolicy(ctx, t); err != nil {
		l.log.WarnContext(ctx, "attaching SLA policy failed; it is retried in the background",
			"ticket_id", t.ID, "error", err)
		return err
	}
	return nil
}

func (l *loggingSLA) RecordFirstResponse(ctx context.Context, t ticket.Ticket, at time.Time) error {
	if err := l.inner.RecordFirstResponse(ctx, t, at); err != nil {
		l.log.WarnContext(ctx, "recording SLA first response failed; the ticket may report a false breach",
			"ticket_id", t.ID, "error", err)
		return err
	}
	return nil
}

func (l *loggingSLA) RecordResolved(ctx context.Context, t ticket.Ticket, at time.Time) error {
	if err := l.inner.RecordResolved(ctx, t, at); err != nil {
		l.log.WarnContext(ctx, "recording SLA resolution failed; the ticket may report a false breach",
			"ticket_id", t.ID, "error", err)
		return err
	}
	return nil
}

// slaRetry sends the outbox's "sla" channel: every new ticket queues a row, so
// an SLA record that could not be written is written later (#1054).
type slaRetry struct {
	admin  slaEnabler
	ensure func(context.Context, uuid.UUID) error
}

// Dispatch does nothing with SLA tracking off. A switch that cannot be read is
// an error, so the worker tries again.
func (r slaRetry) Dispatch(ctx context.Context, ev notification.Event) error {
	enabled, err := r.admin.SLAEnabled(ctx)
	if err != nil {
		return fmt.Errorf("reading the SLA switch: %w", err)
	}
	if !enabled {
		return nil
	}
	return r.ensure(ctx, ev.TicketID)
}

// slaEnabler is the one method gatedSLA needs from admin.Service. Declared
// narrowly here, rather than importing admin.Service's whole surface into
// this tiny gate, and satisfied by *admin.Service without either package
// naming the other.
type slaEnabler interface {
	SLAEnabled(ctx context.Context) (bool, error)
}

// gatedSLA reads the SLA feature toggle LIVE, from the same admin-settings
// row the ticket-view indicator and the admin UI already read (see
// admin.Service.SLAEnabled and internal/server/ticket_view.go), instead of a
// value decided once at process boot from the SLA_ENABLED env var.
//
// Before this wrapper existed, ticket.Service's whole SLA wiring was either
// nil or non-nil for the life of the process, chosen once from cfg.SLAEnabled
// in run(). The admin Settings-page toggle is a separate, DB-backed setting
// that DESIGN.md documents as THE feature switch — SLA_ENABLED is described
// there only as a way to pre-enable it at startup — so an admin turning that
// toggle on attached no SLA records, ran no breach sweep, and showed no
// indicator until the process was restarted with SLA_ENABLED=true. The
// default deployment path (env var unset, admin enables via the UI) left the
// feature completely and silently dead. gatedSLA is what main.go now always
// wires in, so every call — AttachPolicy on ticket creation,
// RecordFirstResponse/RecordResolved on reply/resolve — checks the DB setting
// at the moment it runs and the feature turns on and off with the toggle
// alone. The breach sweep goroutine in run() reads the same setting on its
// own each tick, for the same reason.
type gatedSLA struct {
	inner ticket.SLAService
	admin slaEnabler
	log   *slog.Logger
}

func newGatedSLA(inner ticket.SLAService, admin slaEnabler, log *slog.Logger) ticket.SLAService {
	if log == nil {
		log = slog.Default()
	}
	return &gatedSLA{inner: inner, admin: admin, log: log}
}

func (g *gatedSLA) AttachPolicy(ctx context.Context, t ticket.Ticket) error {
	enabled, err := g.admin.SLAEnabled(ctx)
	if err != nil {
		// Fail safe rather than silently: a transient read failure must not
		// attach a policy nobody confirmed is wanted, but it also must not
		// vanish the way `v, _ := ...` did before #216 — logged here, at the
		// boundary, since CLAUDE.md keeps domain code (admin.Service) from
		// logging it itself.
		g.log.WarnContext(ctx, "reading SLA enabled setting failed; treating SLA as disabled for this ticket",
			"ticket_id", t.ID, "error", err)
		return nil
	}
	if !enabled {
		return nil
	}
	return g.inner.AttachPolicy(ctx, t)
}

// RecordFirstResponse and RecordResolved are NOT gated on the toggle (#216).
// Unlike AttachPolicy (which must not create a new record while the feature
// is off), a record here is being written onto an sla_records row that only
// exists because the toggle was ON when the ticket was created — writing a
// fact onto an existing record is always safe. Gating these silently DROPPED
// the fact instead of deferring it: if staff replied to or resolved a ticket
// during an off period, first_response_at/resolved_at were never written, and
// flipping the toggle back on left the ticket looking still-unresolved to the
// next sweep tick, which then stamped a false breach that never clears.
//
// #236: #217/#228 later folded breach-stamping INTO these same methods, so
// with the toggle off, a late reply or late resolution now DOES stamp a
// breach right here, at record time — this is intentional, not a gap this
// wrapper needs to close. A breach stamp is an objective fact about what
// already happened (the ticket WAS late), independent of whether an admin
// currently has the SLA indicator toggled on for display; the toggle governs
// whether SLA tracking is visible and whether new records get created, never
// whether a fact already in progress gets recorded truthfully. The sweep
// (gated separately, in cmd/server/main.go's runSLASweepTick) stays off while
// the toggle is off for a different reason entirely: it is a periodic
// RE-EVALUATION of records still outstanding, and there is no point spending
// a query re-checking records for a feature nobody can currently see the
// result of — not because a breach must never be stamped while the toggle is
// off, which is no longer true (and, per these two methods, never fully was).
func (g *gatedSLA) RecordFirstResponse(ctx context.Context, t ticket.Ticket, at time.Time) error {
	return g.inner.RecordFirstResponse(ctx, t, at)
}

func (g *gatedSLA) RecordResolved(ctx context.Context, t ticket.Ticket, at time.Time) error {
	return g.inner.RecordResolved(ctx, t, at)
}

// sweepSLA is one tick's sweep: it reads sla_alerts_enabled now, never cached,
// and hands it to the sweep as whether to announce (#670). The sweep stamps
// either way. A failed read returns the error without sweeping, so the tick is
// skipped and nothing is stamped silently because a setting could not be read;
// the caller logs it, as domain code does not.
func sweepSLA(
	ctx context.Context,
	alertsEnabled func(ctx context.Context) (bool, error),
	sweep func(ctx context.Context, now time.Time, announce bool) (sla.SweepResult, error),
	now time.Time,
) (sla.SweepResult, error) {
	announce, err := alertsEnabled(ctx)
	if err != nil {
		return sla.SweepResult{}, fmt.Errorf("reading SLA alerts setting, skipping this sweep tick: %w", err)
	}
	return sweep(ctx, now, announce)
}

// logSLASweep is the one line a pass logs, with the counts, when it stamped
// anything. Never one line per ticket: a backlog of a thousand tickets stamped
// silently is one line saying how many.
func logSLASweep(ctx context.Context, log *slog.Logger, res sla.SweepResult) {
	if res.Stamped == 0 && res.Announced == 0 && res.Stale == 0 {
		return
	}
	log.InfoContext(ctx, "swept SLA crossings",
		"evaluated", res.Evaluated, "stamped", res.Stamped, "announced", res.Announced, "stale", res.Stale)
}

// slaToggle returns the reader ticket.Service.SetSLAEnabled takes: the same
// live admin-settings read gatedSLA does, for the SLA re-match a priority
// change makes (#443b). A failed read counts as off, as in
// gatedSLA.AttachPolicy, and is logged here because domain code does not log.
func slaToggle(admin slaEnabler, log *slog.Logger) func(context.Context) bool {
	if log == nil {
		log = slog.Default()
	}
	return func(ctx context.Context) bool {
		enabled, err := admin.SLAEnabled(ctx)
		if err != nil {
			log.WarnContext(ctx, "reading SLA enabled setting failed; treating SLA as disabled for this priority change",
				"error", err)
			return false
		}
		return enabled
	}
}
