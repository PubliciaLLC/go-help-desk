package userstore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The CSV import (#876): every account of a file in one transaction, with a
// fixed number of statements however many rows it has.

// HoldersByEmail: see the ListAddressHolders query.
func (s *Store) HoldersByEmail(ctx context.Context, emails []string) (map[string]user.Holder, error) {
	rows, err := s.q.ListAddressHolders(ctx, emails)
	if err != nil {
		return nil, fmt.Errorf("listing address holders: %w", err)
	}
	out := make(map[string]user.Holder, len(rows))
	for _, r := range rows {
		out[r.Email] = user.HolderLive
		if r.Deleted {
			out[r.Email] = user.HolderDeleted
		}
	}
	return out, nil
}

// ImportUsers: see user.Store. users must be sorted by address, which is the
// order the locks are taken in.
func (s *Store) ImportUsers(ctx context.Context, users []user.User, finish user.ImportFinish) ([]user.Imported, error) {
	var out []user.Imported
	err := database.InTxRetry(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		out = make([]user.Imported, len(users)) // nothing of a rerun's last attempt
		if err := importGroup(ctx, q, users, out); err != nil {
			return err
		}
		mail, entries, err := finish(out)
		if err != nil {
			return err
		}
		if err := enqueueAll(ctx, q, mail); err != nil {
			return err
		}
		if err := auditstore.New(q).CreateBatch(ctx, entries); err != nil {
			return fmt.Errorf("auditing the import: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// importGroup creates users in the transaction q runs in and fills out, which is
// parallel to them. The releases and the insert are one savepoint: when the
// database refuses the insert for what a row holds, both are undone and each half
// is tried on its own, down to the rows it refuses. So a refused row releases no
// address, and every other row is created. Any other failure is returned, and is
// never split.
func importGroup(ctx context.Context, q *dbgen.Queries, users []user.User, out []user.Imported) error {
	if len(users) == 0 {
		return nil
	}
	if err := q.SavepointImport(ctx); err != nil {
		return fmt.Errorf("setting a savepoint: %w", err)
	}
	p := dbgen.CreateImportedUsersParams{CreatedAt: users[0].CreatedAt}
	for _, u := range users {
		p.Ids = append(p.Ids, u.ID)
		p.Emails = append(p.Emails, u.Email)
		p.DisplayNames = append(p.DisplayNames, u.DisplayName)
		p.Roles = append(p.Roles, string(u.Role))
		p.FirstPasswordAllowed = append(p.FirstPasswordAllowed, u.FirstPasswordAllowed)
	}
	released, err := q.ReleaseDeletedUserEmails(ctx, p.Emails)
	if err != nil {
		return fmt.Errorf("releasing deleted addresses: %w", err)
	}
	made, err := q.CreateImportedUsers(ctx, p)
	if err != nil {
		var refused *pgconn.PgError
		// Class 22 is a value the database cannot take, class 23 a constraint.
		if !errors.As(err, &refused) || !(strings.HasPrefix(refused.Code, "22") || strings.HasPrefix(refused.Code, "23")) {
			return fmt.Errorf("creating imported users: %w", err)
		}
		if err := q.RollbackImportGroup(ctx); err != nil {
			return fmt.Errorf("rolling back to the savepoint: %w", err)
		}
		if err := q.ReleaseImportGroup(ctx); err != nil {
			return fmt.Errorf("releasing the savepoint: %w", err)
		}
		if len(users) == 1 {
			out[0] = user.Imported{UserID: users[0].ID, Outcome: user.ImportRejected,
				SQLState: refused.Code, Constraint: refused.ConstraintName}
			return nil
		}
		half := len(users) / 2
		if err := importGroup(ctx, q, users[:half], out[:half]); err != nil {
			return err
		}
		return importGroup(ctx, q, users[half:], out[half:])
	}
	if err := q.ReleaseImportGroup(ctx); err != nil {
		return fmt.Errorf("releasing the savepoint: %w", err)
	}

	created := make(map[uuid.UUID]bool, len(made))
	for _, id := range made {
		created[id] = true
	}
	gaveUp := make(map[string][]uuid.UUID, len(released))
	for _, r := range released {
		gaveUp[r.Email] = append(gaveUp[r.Email], r.ID)
	}
	for i, u := range users {
		out[i] = user.Imported{UserID: u.ID, Outcome: user.ImportExists}
		if !created[u.ID] {
			continue
		}
		out[i].Outcome = user.ImportCreated
		if ids := gaveUp[u.Email]; len(ids) > 0 {
			out[i].Outcome, out[i].Released = user.ImportReleased, ids
			delete(gaveUp, u.Email)
		}
	}
	// A released address whose new account was not made would leave the deleted
	// account renamed for nothing. The release locks out every other writer of
	// that address, so this cannot happen; if it does, nothing is committed.
	if len(gaveUp) > 0 {
		return errors.New("an address was released and its account was not created")
	}
	return nil
}

// enqueueAll queues the mail, one statement a channel.
func enqueueAll(ctx context.Context, q *dbgen.Queries, rows []notification.NewRow) error {
	byChannel := map[string]*dbgen.EnqueueNotificationsParams{}
	for _, r := range rows {
		p := byChannel[r.Channel]
		if p == nil {
			p = &dbgen.EnqueueNotificationsParams{Channel: r.Channel,
				DelaySeconds: int32(notification.QueueDelay(r.Channel) / time.Second)}
			byChannel[r.Channel] = p
		}
		p.Ids = append(p.Ids, r.ID)
		p.Events = append(p.Events, string(r.Event))
	}
	for channel, p := range byChannel {
		if err := q.EnqueueNotifications(ctx, *p); err != nil {
			return fmt.Errorf("queueing %s notifications: %w", channel, err)
		}
	}
	return nil
}
