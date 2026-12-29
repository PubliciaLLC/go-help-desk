// Package registrationstore implements domain/registration.Store against PostgreSQL via sqlc.
package registrationstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
)

// Store implements registration.Store.
type Store struct{ q *dbgen.Queries }

// New returns a Store backed by the given Queries.
func New(q *dbgen.Queries) *Store { return &Store{q: q} }

func (s *Store) Upsert(ctx context.Context, r registration.PendingRegistration) (registration.PendingRegistration, error) {
	row, err := s.q.UpsertPendingRegistration(ctx, dbgen.UpsertPendingRegistrationParams{
		ID:        r.ID,
		Email:     r.Email,
		ExpiresAt: r.ExpiresAt,
		CreatedAt: r.CreatedAt,
	})
	if err != nil {
		return registration.PendingRegistration{}, fmt.Errorf("upserting pending registration: %w", err)
	}
	return fromRow(row), nil
}

func (s *Store) GetByToken(ctx context.Context, token uuid.UUID) (registration.PendingRegistration, error) {
	row, err := s.q.GetPendingRegistrationByToken(ctx, uuid.NullUUID{UUID: token, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return registration.PendingRegistration{}, registration.ErrNotFound
	}
	if err != nil {
		return registration.PendingRegistration{}, fmt.Errorf("getting pending registration by token: %w", err)
	}
	return fromRow(row), nil
}

func (s *Store) GetByTokenHash(ctx context.Context, hash string) (registration.PendingRegistration, error) {
	row, err := s.q.GetPendingRegistrationByTokenHash(ctx, sql.NullString{String: hash, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return registration.PendingRegistration{}, registration.ErrNotFound
	}
	if err != nil {
		return registration.PendingRegistration{}, fmt.Errorf("getting pending registration by token hash: %w", err)
	}
	return fromRow(row), nil
}

func (s *Store) SetTokenHash(ctx context.Context, id uuid.UUID, hash string) (bool, error) {
	n, err := s.q.SetPendingRegistrationTokenHash(ctx, dbgen.SetPendingRegistrationTokenHashParams{ID: id, TokenHash: sql.NullString{String: hash, Valid: true}})
	if err != nil {
		return false, fmt.Errorf("setting pending registration token hash: %w", err)
	}
	return n > 0, nil
}

func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (registration.PendingRegistration, error) {
	row, err := s.q.GetPendingRegistrationByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return registration.PendingRegistration{}, registration.ErrNotFound
	}
	if err != nil {
		return registration.PendingRegistration{}, fmt.Errorf("getting pending registration: %w", err)
	}
	return fromRow(row), nil
}

func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	return s.q.DeletePendingRegistration(ctx, id)
}

// DeleteExpired removes the rows whose link ran out over a week ago.
func (s *Store) DeleteExpired(ctx context.Context) (int64, error) {
	n, err := s.q.DeleteExpiredPendingRegistrations(ctx)
	if err != nil {
		return 0, fmt.Errorf("deleting expired pending registrations: %w", err)
	}
	return n, nil
}

func fromRow(r dbgen.PendingRegistration) registration.PendingRegistration {
	pr := registration.PendingRegistration{
		ID:        r.ID,
		Email:     r.Email,
		Token:     r.Token.UUID, // uuid.Nil when the row has none
		ExpiresAt: r.ExpiresAt,
		CreatedAt: r.CreatedAt,
	}
	if r.TokenHash.Valid {
		pr.TokenHash = r.TokenHash.String
	}
	return pr
}
