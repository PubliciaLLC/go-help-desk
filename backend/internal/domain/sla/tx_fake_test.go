package sla_test

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// writableStore is an SLA fake that also takes the writes a ticket transaction
// makes.
type writableStore interface {
	sla.Store
	FindPolicy(context.Context, ticket.Priority, uuid.UUID) (*sla.Policy, error)
	CreateRecord(context.Context, sla.Record) error
	SetFirstResponse(context.Context, uuid.UUID, time.Time, int64, int64) error
	SetResolvedAndFirstResponse(context.Context, uuid.UUID, time.Time, int64, int64, int64) error
}

// storeTx is a ticket transaction's SLA writes over a fake store.
type storeTx struct{ s writableStore }

func txOf(s writableStore) ticket.SLATx { return storeTx{s} }

func (t storeTx) MatchSLAPolicy(ctx context.Context, p ticket.Priority, categoryID uuid.UUID) (*uuid.UUID, error) {
	policy, err := t.s.FindPolicy(ctx, p, categoryID)
	if err != nil || policy == nil {
		return nil, err
	}
	return &policy.ID, nil
}

func (t storeTx) SLAPolicyTargets(ctx context.Context, id uuid.UUID) (int, int, error) {
	p, err := t.s.GetPolicy(ctx, id)
	return p.ResponseTargetMin, p.ResolutionTargetMin, err
}

func (t storeTx) CurrentSLARecordForUpdate(ctx context.Context, ticketID uuid.UUID) (*ticket.SLARecordState, error) {
	r, err := t.s.GetRecord(ctx, ticketID)
	if errors.Is(err, sla.ErrNoRecord) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ticket.SLARecordState{
		ID: r.ID, PolicyID: r.PolicyID, StartedAt: r.StartedAt, PausedSecondsAtStart: r.PausedSecondsAtStart,
		Facts: ticket.SLAFacts{FirstResponseAt: r.FirstResponseAt, ResolvedAt: r.ResolvedAt},
	}, nil
}

func (t storeTx) StartSLARecord(ctx context.Context, r ticket.SLARecordStart) error {
	return t.s.CreateRecord(ctx, sla.Record{ID: r.ID, TicketID: r.TicketID, PolicyID: r.PolicyID})
}

func (t storeTx) SetSLAFirstResponse(ctx context.Context, id uuid.UUID, at time.Time, elapsed, target int64) error {
	return t.s.SetFirstResponse(ctx, id, at, elapsed, target)
}

func (t storeTx) SetSLAResolvedAndFirstResponse(ctx context.Context, id uuid.UUID, at time.Time, elapsed, resolutionTarget, responseTarget int64) error {
	return t.s.SetResolvedAndFirstResponse(ctx, id, at, elapsed, resolutionTarget, responseTarget)
}
