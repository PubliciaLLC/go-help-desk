package main

import (
	"context"
	"database/sql"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/cannedresponsestore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/customfieldstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ratelimitstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/registrationstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/replyindex"
	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/slastore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/tagstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/webauthnstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/cannedresponse"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/plugin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/report"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// TestRun_ReopeningRepliesDoNotFreezeTheServer starts the real server and lines
// up as many ticket transactions as its pool has connections, each holding one,
// before any of them reads a setting. Each one that then needs a second
// connection of the same pool waits for the others for ever. The table lock is
// what makes the overlap certain, and the client timeout is what ends a failure.
func TestRun_ReopeningRepliesDoNotFreezeTheServer(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	port := freePort(t)
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("BASE_URL", "http://127.0.0.1")
	t.Setenv("HTTP_PORT", strconv.Itoa(port))
	t.Setenv("SESSION_SECRET", gateSecretA)
	t.Setenv("ATTACHMENT_DIR", t.TempDir())
	setSetting(t, db, admin.KeyGuestSubmissionEnabled, `true`)
	setSetting(t, db, admin.KeyTicketCCEnabled, `true`)
	setSetting(t, db, admin.KeyGuestCCEnabled, `true`)
	setSetting(t, db, admin.KeyTicketCCGuestAddsPerDay, `1000`)

	poolCfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	n := int(poolCfg.MaxConns) // what database.New opens
	cat := seedCategory(t, db)
	links := make([]string, n)
	for i := range links {
		links[i] = seedGuestTicket(t, db, cat)
	}

	errCh := make(chan error, 1)
	go func() { errCh <- run(ctx) }()
	waitForStatus(t, port, "/health", http.StatusOK, 60*time.Second)
	// The start's index build holds connections of the pool too. It would keep
	// the last transaction from lining up, and the build on tickets would meet
	// the table lock below. The number index is the last one built.
	require.Eventually(t, func() bool {
		var built bool
		err := db.QueryRowContext(ctx, `SELECT COALESCE((SELECT indisvalid FROM pg_index WHERE indexrelid = to_regclass($1)), false)`,
			replyindex.NumberIndex).Scan(&built)
		return err == nil && built
	}, 60*time.Second, 50*time.Millisecond, "the search indexes were never built")

	for _, tc := range []struct{ name, path, body string }{
		// The SLA toggle, read by every reopen.
		{"replies that reopen", "/api/v1/guest/replies", `{"body":"still broken"}`},
		// The copy limits, budgets, accounts and guest switches.
		{"copies added", "/api/v1/guest/ccs", `{"emails":["copy-%d@example.test"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lock, err := db.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = lock.Rollback() }()
			// Blocks FOR UPDATE and every write on tickets, and no plain read.
			_, err = lock.Exec(`LOCK TABLE tickets IN EXCLUSIVE MODE`)
			require.NoError(t, err)

			answers := make(chan string, n)
			for i, link := range links {
				// An address of its own each: one may be copied three times a day.
				body := strings.ReplaceAll(tc.body, "%d", strconv.Itoa(i))
				go func() { answers <- postAsGuest(port, tc.path, link, body) }()
			}
			require.Eventually(t, func() bool { return lockWaiters(t, db) == n }, 10*time.Second, 20*time.Millisecond,
				"%d transactions never overlapped", n)
			require.NoError(t, lock.Rollback())
			for range links {
				require.Regexp(t, `^20\d$`, <-answers)
			}
		})
	}

	cancel()
	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(60 * time.Second):
		t.Fatal("run did not stop after the context was cancelled")
	}
}

// TestTicketTransactions_NeverWaitForTheirOwnPool runs every ticket operation
// that reads or spends something mid-transaction on a pool of one connection.
// One that asks that pool for a second connection can never get it, so it fails
// at its deadline.
func TestTicketTransactions_NeverWaitForTheirOwnPool(t *testing.T) {
	dsn := startDSN(t)
	db := openSQL(t, dsn) // seeds and prepares; not the pool under test
	ctx := context.Background()
	key := gateKey(t, gateSecretA)

	pool, err := database.NewLimited(ctx, dsn, "go-help-desk-test", 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	one := stdlib.OpenDBFromPool(pool)
	q := dbgen.New(one)
	lookups, closeLookups, err := openTicketLookups(ctx, dsn, key)
	require.NoError(t, err)
	t.Cleanup(closeLookups)

	au, ts := auditstore.New(q), ticketstore.NewWithDB(q, one)
	testutil.UseSecretsKey(t, db, key)
	adminSvc := admin.NewService(adminstore.NewWithDB(q, one).WithKey(key))
	users := user.NewService(userstore.NewWithDB(q, one).WithKey(key), auth.KeyCeiling)
	groups := group.NewService(groupstore.NewWithDB(q, one))
	fields := customfield.NewService(customfieldstore.New(q, one))
	slaSvc := newGatedSLA(sla.NewService(slastore.New(q), nil), adminSvc, slog.Default())
	svc := ticket.NewService(ts, ts, notification.Noop{}, au, txrunner.New(one, nil, nil), slaSvc)
	require.NoError(t, svc.LoadSystemStatuses(ctx))
	svc.SetSLAEnabled(slaToggle(lookups.Admin, slog.Default()))
	// Only the ticket service's wiring is under test; the rest is there because
	// New requires it.
	authSt := authstore.New(q).WithKey(key)
	_, err = server.New(server.Deps{
		Config:          &config.Config{BaseURL: "http://127.0.0.1", SessionSecret: gateSecretA, JWTSecret: gateSecretA},
		Sessions:        sessionstore.New(q, []byte(gateSecretA), nil, &sessions.Options{}),
		Users:           users,
		Tickets:         svc,
		Categories:      category.NewService(categorystore.NewWithDB(q, one)),
		PasskeyStore:    webauthnstore.NewWithDB(q, one),
		Groups:          groups,
		Tags:            tag.NewService(tagstore.New(q)),
		Admin:           adminSvc,
		CustomFields:    fields,
		SLAPolicies:     sla.NewService(slastore.New(q), nil),
		Plugins:         plugin.NewRegistry(),
		APIKeyLookup:    server.APIKeyLookup(authSt, users),
		OAuthClients:    authSt,
		AuthStore:       authSt,
		Registration:    registration.NewService(registrationstore.New(q), users, nil, nil, "http://127.0.0.1"),
		CannedResponses: cannedresponse.NewService(cannedresponsestore.New(q)),
		Reports:         report.NewService(ts),
	}, server.WithRateLimitStore(ratelimitstore.New(q)), server.WithTicketLookups(lookups))
	require.NoError(t, err)

	setSetting(t, db, admin.KeyClosedReopenPolicy, `"staff_admin"`)
	setSetting(t, db, admin.KeyTicketCCEnabled, `true`)
	setSetting(t, db, admin.KeyTicketScopeEnforced, `true`)
	setSetting(t, db, admin.KeySLAEnabled, `true`)
	cat := seedCategory(t, db)
	requester, agent := seedUser(t, db, "user"), seedUser(t, db, "staff")
	other := seedUser(t, db, "user")
	asRequester := ticket.Actor{UserID: &requester.ID, Role: user.RoleUser}
	asAgent := ticket.Actor{UserID: &agent.ID, Role: user.RoleStaff}
	statusNew := statusID(t, db, ticket.StatusNameNew)

	// in gives a ticket of requester's in the named status.
	in := func(t *testing.T, status string) uuid.UUID { return seedTicket(t, db, cat, requester.ID, status) }
	copied := func(t *testing.T, id uuid.UUID, u user.User) uuid.UUID {
		cc := uuid.New()
		_, err := db.Exec(`INSERT INTO ticket_ccs (id, ticket_id, email, user_id, added_by, can_reply, staff_grant)
			VALUES ($1, $2, $3, $4, 'staff', true, true)`, cc, id, u.Email, u.ID)
		require.NoError(t, err)
		return cc
	}

	for _, tc := range []struct {
		name string
		do   func(ctx context.Context, t *testing.T) error
	}{
		{"requester's reply reopens", func(ctx context.Context, t *testing.T) error {
			_, err := svc.AddReply(ctx, ticket.ReplyInput{
				TicketID:             in(t, "Resolved"),
				Body:                 "again",
				Format:               ticket.TextFormatPlain,
				Actor:                asRequester,
				ReopenWindowDays:     7,
				ReopenTargetStatusID: statusNew,
			})
			return err
		}},
		{"guest's reply reopens", func(ctx context.Context, t *testing.T) error {
			_, err := svc.AddGuestReply(ctx, ticket.ReplyInput{
				TicketID:             in(t, "Resolved"),
				Body:                 "again",
				Format:               ticket.TextFormatPlain,
				ReopenWindowDays:     7,
				ReopenTargetStatusID: statusNew,
			})
			return err
		}},
		{"priority change", func(ctx context.Context, t *testing.T) error {
			_, err := svc.ChangePriority(ctx, in(t, "New"), ticket.PriorityHigh, asAgent)
			return err
		}},
		{"status out of Closed", func(ctx context.Context, t *testing.T) error {
			_, err := svc.UpdateStatus(ctx, in(t, "Closed"), statusNew, asAgent)
			return err
		}},
		{"patch out of Closed", func(ctx context.Context, t *testing.T) error {
			_, err := svc.Update(ctx, in(t, "Closed"), ticket.Patch{StatusID: &statusNew}, asAgent)
			return err
		}},
		{"reopen from Closed", func(ctx context.Context, t *testing.T) error {
			_, err := svc.Reopen(ctx, in(t, "Closed"), statusNew, asAgent)
			return err
		}},
		{"resolve from Closed", func(ctx context.Context, t *testing.T) error {
			_, err := svc.Resolve(ctx, in(t, "Closed"), "done", asAgent)
			return err
		}},
		{"duplicate from Closed", func(ctx context.Context, t *testing.T) error {
			v := viewer.Viewer{Kind: viewer.Staff, UserID: agent.ID}
			_, err := svc.ResolveAsDuplicate(ctx, v, in(t, "Closed"), in(t, "New"), "", asAgent)
			return err
		}},
		{"create with a copy", func(ctx context.Context, t *testing.T) error {
			_, err := svc.Create(ctx, ticket.CreateInput{Subject: "s", Description: "d", DescriptionFormat: ticket.TextFormatPlain,
				SourceChannel: ticket.ChannelWeb, CategoryID: cat, Priority: ticket.PriorityLow,
				ReporterUserID: &requester.ID, CCs: []string{other.Email}})
			return err
		}},
		{"requester adds a copy", func(ctx context.Context, t *testing.T) error {
			_, err := svc.AddCCs(ctx, in(t, "New"), []string{other.Email}, true, asRequester)
			return err
		}},
		{"staff copies staff", func(ctx context.Context, t *testing.T) error {
			_, err := svc.AddCCs(ctx, in(t, "New"), []string{agent.Email}, true, asAgent)
			return err
		}},
		{"copy removed", func(ctx context.Context, t *testing.T) error {
			id := in(t, "New")
			return svc.RemoveCC(ctx, id, copied(t, id, agent), asAgent)
		}},
		{"requester changed on a ticket with copies", func(ctx context.Context, t *testing.T) error {
			id := in(t, "New")
			copied(t, id, agent)
			_, err := svc.ChangeRequester(ctx, id, ticket.Requester{UserID: &other.ID}, asAgent, false)
			return err
		}},
		{"requester changed and mailed, on a ticket with copies", func(ctx context.Context, t *testing.T) error {
			id := in(t, "New")
			copied(t, id, agent)
			_, err := svc.ChangeRequester(ctx, id, ticket.Requester{UserID: &other.ID}, asAgent, true)
			return err
		}},
		// Every sign-in by OIDC or SAML, signup verification and password reset.
		{"copies converted on proof of an address", func(ctx context.Context, _ *testing.T) error {
			_, err := svc.ConvertEmailOnlyCCs(ctx, other.ID, other.Email, ticket.ConvertedByOIDC)
			return err
		}},
		// Not a ticket operation, the same mistake: an administrator's change.
		{"custom field made staff only", func(ctx context.Context, t *testing.T) error {
			def := uuid.New()
			_, err := db.Exec(`INSERT INTO custom_field_defs (id, name, field_type) VALUES ($1, $2, 'text')`, def, def.String())
			require.NoError(t, err)
			yes := true
			_, err = fields.PatchFieldDef(ctx, def, customfield.FieldDefPatch{StaffOnly: &yes}, &agent.ID)
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			require.NoError(t, tc.do(ctx, t))
		})
	}
}

func setSetting(t *testing.T, db *sql.DB, key, value string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, value)
	require.NoError(t, err)
}

func statusID(t *testing.T, db *sql.DB, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, db.QueryRow(`SELECT id FROM statuses WHERE name = $1`, name).Scan(&id))
	return id
}

func seedCategory(t *testing.T, db *sql.DB) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.Exec(`INSERT INTO categories (id, name) VALUES ($1, 'Lookups')`, id)
	require.NoError(t, err)
	return id
}

func seedUser(t *testing.T, db *sql.DB, role string) user.User {
	t.Helper()
	u := user.User{ID: uuid.New()}
	u.Email = u.ID.String() + "@example.test"
	_, err := db.Exec(`INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Pat', $3)`, u.ID, u.Email, role)
	require.NoError(t, err)
	return u
}

func seedTicket(t *testing.T, db *sql.DB, cat, reporter uuid.UUID, status string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.Exec(`INSERT INTO tickets (id, tracking_number, subject, description, description_format, source_channel, category_id, priority, status_id,
			reporter_user_id, resolved_at, closed_at)
		VALUES ($1, $1::uuid::text, 's', 'd', 'plain', 'web', $2, 'low', $3, $4,
			CASE WHEN $5 IN ('Resolved', 'Closed') THEN now() END, CASE WHEN $5 = 'Closed' THEN now() END)`,
		id, cat, statusID(t, db, status), reporter, status)
	require.NoError(t, err)
	return id
}

// seedGuestTicket is a Resolved ticket of a guest's, and the raw token of its link.
func seedGuestTicket(t *testing.T, db *sql.DB, cat uuid.UUID) string {
	t.Helper()
	id := uuid.New()
	_, err := db.Exec(`INSERT INTO tickets (id, tracking_number, subject, description, description_format, source_channel, category_id, priority, status_id,
			guest_email, guest_name, resolved_at)
		VALUES ($1, $1::uuid::text, 's', 'd', 'plain', 'web', $2, 'low', $3, $1::uuid::text || '@example.test', 'Ada', now())`,
		id, cat, statusID(t, db, ticket.StatusNameResolved))
	require.NoError(t, err)
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO guest_access_tokens (id, ticket_id, token_hash, expires_at)
		VALUES ($1, $2, $3, now() + interval '1 day')`, uuid.New(), id, hashed)
	require.NoError(t, err)
	return raw
}

// postAsGuest is the status of one guest write, or the error that ended it.
func postAsGuest(port int, path, link, body string) string {
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+path, strings.NewReader(body))
	if err != nil {
		return err.Error()
	}
	req.Header.Set("Authorization", "Guest "+link)
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return err.Error()
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		text, _ := io.ReadAll(resp.Body)
		return strconv.Itoa(resp.StatusCode) + " " + string(text)
	}
	return strconv.Itoa(resp.StatusCode)
}

// lockWaiters counts the connections waiting for a lock on this database.
func lockWaiters(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n))
	return n
}
