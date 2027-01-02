// Package setupstore writes everything first-run setup creates in one
// transaction, under a lock, so two requests at the same moment make one
// administrator (C-16).
package setupstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// ErrAlreadyConfigured is a setup that found a user. Any row counts, disabled
// and deleted accounts included: setup never reopens.
var ErrAlreadyConfigured = errors.New("setup has already been completed")

// DefaultCategoryName is what the first category is called when setup was not
// given a name: obviously replaceable rather than clever.
const DefaultCategoryName = "General"

// FirstAdmin is what setup creates. The administrator arrives complete, with
// its password already hashed: the hash is the slow part and must not be made
// while the lock is held.
type FirstAdmin struct {
	User user.User
	// CategoryName names the first category, made only when none exists. Blank
	// is not an error: DefaultCategoryName.
	CategoryName string
	// UpdateCheck is the answer to "Check weekly for new releases" (#170).
	UpdateCheck bool
	// MCPConnections is whether a fresh install starts with MCP connections on
	//: the caller sets it when BASE_URL is one an assistant can be sent to.
	// False leaves the switch off, which is also what no row means.
	MCPConnections bool
	// CCSwitches is whether a fresh install with email configured starts with
	// copy recipients on: the ticket switch and the guest one (1.3.0). False
	// writes neither, so both stay absent (off), because turning either on
	// without email is refused.
	CCSwitches bool
}

// Store is the setup store.
type Store struct {
	q  *dbgen.Queries
	db *sql.DB
}

// New returns a Store. With a nil db it runs on q as it is, which is the test
// harness's one rolled-back transaction (see database.InTx).
func New(q *dbgen.Queries, db *sql.DB) *Store { return &Store{q: q, db: db} }

// Run creates the first category (only if there is none), the three settings
// setup writes and the administrator, in one transaction. The advisory lock is
// taken first, so a second request waits for the first to commit, finds a user
// and gets ErrAlreadyConfigured. A failure writes nothing.
func (s *Store) Run(ctx context.Context, in FirstAdmin) error {
	return database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		if err := q.LockFirstRunSetup(ctx); err != nil {
			return fmt.Errorf("locking setup: %w", err)
		}
		found, err := q.AnyUserExists(ctx)
		if err != nil {
			return fmt.Errorf("checking for users: %w", err)
		}
		if found {
			return ErrAlreadyConfigured
		}

		has, err := q.AnyCategoryExists(ctx)
		if err != nil {
			return fmt.Errorf("checking for categories: %w", err)
		}
		if !has {
			name := in.CategoryName
			if name == "" {
				name = DefaultCategoryName
			}
			if err := q.CreateCategory(ctx, dbgen.CreateCategoryParams{
				ID: uuid.New(), Name: name, SortOrder: 0, Active: true,
			}); err != nil {
				return fmt.Errorf("creating the first category: %w", err)
			}
		}

		// The same encoding admin.Service.SetBool writes.
		written := map[string]bool{
			admin.KeyUpdateCheckEnabled: in.UpdateCheck,
			// The 1.3.0 question was asked on this screen, so the post-upgrade
			// wizard must not ask it again.
			admin.KeyPostUpgrade130Seen: true,
			// On for a fresh install when BASE_URL allows it; an upgrade has no
			// setup and no row, which reads as off.
			admin.KeyMCPConnectionsEnabled: in.MCPConnections,
			// On for a fresh install. An upgrade has no row, which is off, so a
			// SAML set-up that works keeps working until its operator turns it on.
			admin.KeySAMLSignRequests: true,
		}
		if in.CCSwitches {
			written[admin.KeyTicketCCEnabled] = true
			written[admin.KeyGuestCCEnabled] = true
		}
		for key, v := range written {
			if err := q.SetSetting(ctx, dbgen.SetSettingParams{Key: key, Value: []byte(strconv.FormatBool(v))}); err != nil {
				return fmt.Errorf("writing setting %q: %w", key, err)
			}
		}

		u := in.User
		n, err := q.CreateUser(ctx, dbgen.CreateUserParams{
			ID: u.ID, Email: u.Email, DisplayName: u.DisplayName, Role: string(u.Role),
			PasswordHash: u.PasswordHash, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt,
		})
		if err != nil {
			return fmt.Errorf("creating the administrator: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("creating the administrator: %w", user.ErrEmailTaken)
		}
		return nil
	})
}
