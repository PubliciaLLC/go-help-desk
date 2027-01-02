package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/lib/pq"
	"github.com/pquerna/otp/totp"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/cannedresponsestore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/customfieldstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/emailtemplatestore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/outboxstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/passwordresetstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ratelimitstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/registrationstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/setupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/siteiconstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/slastore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/tagstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/webauthnstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/cannedresponse"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/passwordreset"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/plugin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/report"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// allScopes is every scope there is, spelled out.
//
// There is no wildcard: a credential that should reach everything lists
// everything. The harness key stands for a fully-authorised caller, so it holds
// the full list — and if a resource is added later, this picks it up while real
// credentials correctly do not.
func allScopes() []string {
	all := auth.All()
	out := make([]string, len(all))
	for i, s := range all {
		out[i] = s.String()
	}
	// users:write and settings:write are no longer offered (keys can't write
	// users, and no route a key reaches asks for settings:write), but a key
	// stored before that still holds them, and the harness key stands for the
	// most privileged one there is. The routes they would have opened refuse it.
	return append(out, "users:write", "settings:write")
}

// harness is a test server wired against a real (rolled-back) DB transaction.
type harness struct {
	// deps is what srv was built from, for a test that builds a second server
	// over the same services with other options.
	deps     server.Deps
	cfg      *config.Config
	srv      *server.Server
	apiKey   string // raw token for the seeded staff user
	adminKey string // raw token for the seeded admin user
	// userKeyRow is the raw token of an API key row for the seeded reporting
	// (RoleUser) user. It opens nothing (C-03: a requester owns no working key)
	// and is sent as a key by exactly one test,
	// TestAPIKeyAuth_RequesterKeyIsRefusedByTheServer. A test that wants "the
	// requester" uses asRequester, which is a session, not this.
	userKeyRow string
	// asRequester is the credential name for "the seeded requester, signed in
	// by session": pass it wherever a helper takes a key (authorize, openMCP,
	// uploadAttachmentAs, ...) and the request carries a cookie session for the
	// requester instead of an Authorization header. Not a secret and not a key;
	// a requester's machine credential is an OAuth client whose service user has
	// role user (TestRequesterOAuthClient_IsStillScopeLimited).
	asRequester string
	staffID     uuid.UUID
	adminID     uuid.UUID
	catID       uuid.UUID
	adminSvc    *admin.Service
	// adminStore is the store under adminSvc, for a test that breaks one read of it.
	adminStore      *adminstore.Store
	groupSvc        *group.Service
	userSvc         *user.Service
	categorySvc     *category.Service
	passkeySvc      *webauthn.Service
	userStore       *userstore.Store
	passkeyStore    webauthn.Store
	customFieldSvc  *customfield.Service
	cannedResponses *cannedresponse.Service
	ticketSvc       *ticket.Service
	ticketStore     *ticketstore.Store
	slaSvc          *sla.Service
	userID          uuid.UUID // the seeded reporting (RoleUser) user
	sessions        *sessionstore.Store
	authStore       *authstore.Store
	auditStore      *auditstore.Store
	tx              *sql.Tx             // the harness transaction, for SQL the generated queries do not offer
	dbtx            dbgen.DBTX          // the connection the stores write on, committed harness or not
	rec             *recorder           // every statement the stores send, nil for a committed harness
	q               *dbgen.Queries      // raw queries on the test transaction, for fixtures the stores won't build
	dispatcher      *sendTimeDispatcher // see newHarnessWith
	attachDir       string              // where uploads land, so a test can check the disk
	verifyMail      *verifyMailbox      // the signup verification links sent, so a test can follow one
	resetMail       *resetMailbox       // the password reset links sent, so a test can follow one
	resetQueue      *lateDispatcher     // where a reset request goes; swap in the real outbox to drive it through the worker
	rateFault       *rateFault          // set its err to make every rate-limit count fail, without touching the transaction
	connections     *connection.Service // the MCP connection service, over the real store (see joiningConnectionTx)
	connAtomic      connection.Atomic   // what connections runs its changes through, for a test that drives the store directly
	sqlDB           *sql.DB             // the pool of a committed harness (nil in the ordinary one): for a test that must hold a row lock of its own
}

// joiningConnectionTx is connection.Atomic for the harness: it runs each change
// in a SAVEPOINT of the harness transaction instead of beginning one.
//
// The production runner (connectionstore.Runner) begins a transaction of its
// own, which on another connection could not see the harness's uncommitted
// rows (testutil.JoiningTxRunner says why). Joining the transaction as is would
// work until the first store fault: Postgres then refuses every statement of
// the transaction until a rollback, so one refused change (a 23503, a unique
// violation) would fail the rest of the test. A savepoint makes the failure
// local, as a real transaction does: the error rolls back to it and the test
// goes on. A change that returns nil is released and stays.
//
// Not exercised by it: commit, and the retry on a deadlock (one connection has
// no cycle to break). connectionstore's own tests cover the runner.
type joiningConnectionTx struct {
	tx  *sql.Tx
	seq atomic.Int64
	// fail, when set, is what every change answers instead of running: a test
	// uses it to show what the server does when connections cannot be deleted.
	fail error
}

func (j *joiningConnectionTx) InTx(ctx context.Context, fn func(connection.Store, audit.Store) error) error {
	if j.fail != nil {
		return j.fail
	}
	name := fmt.Sprintf("conn_tx_%d", j.seq.Add(1))
	if _, err := j.tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		return fmt.Errorf("opening savepoint: %w", err)
	}
	q := dbgen.New(j.tx)
	if err := fn(connectionstore.New(q), auditstore.New(q)); err != nil {
		if _, rbErr := j.tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); rbErr != nil {
			return errors.Join(err, fmt.Errorf("rolling back to savepoint: %w", rbErr))
		}
		// The savepoint outlives ROLLBACK TO; release it so they do not pile up.
		if _, relErr := j.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); relErr != nil {
			return errors.Join(err, fmt.Errorf("releasing savepoint: %w", relErr))
		}
		return err
	}
	if _, err := j.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); err != nil {
		return fmt.Errorf("releasing savepoint: %w", err)
	}
	return nil
}

// harnessReplyTimeout is the time limit on the reply arm of a search in a
// harness; a test that wants the limit to pass sets it and puts it back.
var harnessReplyTimeout = ticketstore.DefaultReplyTimeout

func newHarness(t *testing.T) (*harness, func()) {
	t.Helper()
	// 0 = the credential throttle is off, which is what almost every test
	// wants; see the AuthRateLimitPerMinute comment below.
	return newHarnessWithRateLimit(t, 0)
}

// newHarnessWithRateLimit builds a harness with the credential throttle set to
// a given per-minute limit, so the throttling itself can be exercised.
func newHarnessWithRateLimit(t *testing.T, authRateLimit int) (*harness, func()) {
	t.Helper()
	return newHarnessWith(t, authRateLimit, "")
}

// newHarnessWithThrottle builds a harness with both halves of the credential
// throttle set: the per-minute budget and the delay an over-budget login
// waits. Only the tarpit tests need a delay long enough to measure.
func newHarnessWithThrottle(t *testing.T, authRateLimit int, delay time.Duration) (*harness, func()) {
	t.Helper()
	h, cleanup := newHarnessWith(t, authRateLimit, "")
	h.srv.SetLoginThrottleDelayForTest(delay)
	return h, cleanup
}

// newHarnessWith builds a harness with a scanner address, so a test can tell
// "an address is configured" apart from "a scanner answers" — which is the
// whole difference between reporting scanner health and reporting settings.
func newHarnessWith(t *testing.T, authRateLimit int, clamAVAddr string) (*harness, func()) {
	t.Helper()
	return newHarnessCfg(t, authRateLimit, clamAVAddr, nil)
}

// newHarnessCfg is newHarnessWith with a hook to adjust the config before the
// server is built, for tests about what the configuration itself produces.
func newHarnessCfg(t *testing.T, authRateLimit int, clamAVAddr string, mutate func(*config.Config)) (*harness, func()) {
	t.Helper()
	return newHarnessPasskeys(t, authRateLimit, clamAVAddr, mutate, true)
}

// newHarnessPasskeysOff is a harness started as main.go starts when BASE_URL
// cannot be a relying-party id (#494): no passkey service at all.
func newHarnessPasskeysOff(t *testing.T) (*harness, func()) {
	t.Helper()
	return newHarnessPasskeys(t, 0, "", nil, false)
}

func newHarnessPasskeys(t *testing.T, authRateLimit int, clamAVAddr string, mutate func(*config.Config), passkeysOn bool) (*harness, func()) {
	t.Helper()
	return newHarnessOn(t, testutil.NewDB, authRateLimit, clamAVAddr, mutate, passkeysOn)
}

// newIsolatedHarness is newHarness on a database of its own (#550).
//
// For a test that counts something a rollback does not give back. Tracking
// numbers come from ticket_seq, and a sequence is not transactional: every
// other package's test that creates a ticket moves it, so "the next number is
// this one plus one" is only true where nobody else is drawing.
func newIsolatedHarness(t *testing.T) (*harness, func()) {
	t.Helper()
	return newHarnessOn(t, testutil.NewIsolatedDB, 0, "", nil, true)
}

// newSoleAdminHarness is a harness on a database of its own, for a test about
// the last administrator: on a shared database a committed account from
// elsewhere means the seeded administrator is not the last one.
func newSoleAdminHarness(t *testing.T, passkeys bool) (*harness, func()) {
	t.Helper()
	return newHarnessOn(t, testutil.NewIsolatedDB, 0, "", nil, passkeys)
}

// newCommittedHarness is newIsolatedHarness without the one rolled-back
// transaction: the server runs on the database's connection pool, every write
// commits, and requests may overlap on connections of their own.
//
// For a test about several requests arriving at once. The ordinary harness
// puts everything in one transaction, which is one connection, and requests
// that overlap on it fail with "bad connection" or a lost session. The database
// is the test's own and is dropped at cleanup, so nothing it commits is seen by
// any other test. h.tx is nil.
func newCommittedHarness(t *testing.T) (*harness, func()) {
	t.Helper()
	return newHarnessMode(t, testutil.NewIsolatedDB, 0, "", nil, true, true, nil)
}

func newHarnessOn(t *testing.T, openDB func(*testing.T) (*testutil.DB, func()), authRateLimit int, clamAVAddr string, mutate func(*config.Config), passkeysOn bool) (*harness, func()) {
	t.Helper()
	return newHarnessMode(t, openDB, authRateLimit, clamAVAddr, mutate, passkeysOn, false, nil)
}

// newHarnessWrapped is newHarness with the ticket service's transaction runner
// passed through wrap, so a test can make a COMMIT report an unknown outcome.
func newHarnessWrapped(t *testing.T, wrap func(ticket.Atomic) ticket.Atomic) (*harness, func()) {
	t.Helper()
	return newHarnessMode(t, testutil.NewDB, 0, "", nil, true, false, wrap)
}

func newHarnessMode(t *testing.T, openDB func(*testing.T) (*testutil.DB, func()), authRateLimit int, clamAVAddr string, mutate func(*config.Config), passkeysOn bool, committed bool, wrap func(ticket.Atomic) ticket.Atomic) (*harness, func()) {
	t.Helper()
	db, closeDB := openDB(t)
	var (
		q        *dbgen.Queries
		tx       *sql.Tx
		rollback = func() {}
		// adminDB lets the settings store write the SAML pair and its audit
		// entry in a transaction of its own; the harness transaction is the
		// transaction otherwise.
		adminDB *sql.DB
		rec     *recorder
	)
	if committed {
		q, adminDB = db.Queries, db.SQL
	} else {
		_, tx, rollback = testutil.TxQueriesTx(t, db)
		// Every store sits on the recorder, so a test can count what one request
		// costs across all of them (h.rec). It forwards each statement unchanged.
		rec = &recorder{DBTX: tx}
		q = dbgen.New(rec)
	}

	ctx := context.Background()

	// Migration 000052 stores the staff-email overrides as off when it runs
	// against a database that already has users, and the suite can be pointed at
	// one (CLAUDE.md: the development database). Every test starts from the
	// unset state; the delete rolls back with the rest.
	if !committed {
		_, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key LIKE 'staff_email_%_override'`)
		require.NoError(t, err)
	}

	// The secrets check row names the harness key, as a start writes it, so the
	// stores below may seal under it (database.SealSecret). Rolled back with the
	// rest when the harness is a transaction.
	if committed {
		testutil.UseSecretsKey(t, db.SQL, harnessAtRestKey(t))
	} else {
		testutil.UseSecretsKey(t, tx, harnessAtRestKey(t))
	}

	// Stores
	uStore := userstore.New(q).WithKey(harnessAtRestKey(t))
	if committed {
		// As production: the store begins its own transactions.
		uStore = userstore.NewWithDB(q, adminDB).WithKey(harnessAtRestKey(t))
	}
	tStore := ticketstore.New(q).WithReplyLimits(ticketstore.DefaultReplyCap, harnessReplyTimeout)
	cStore := categorystore.New(q)
	gStore := groupstore.New(q)
	aStore := adminstore.NewWithDB(q, adminDB).WithKey(harnessAtRestKey(t))
	auStore := auditstore.New(q)
	authSt := authstore.New(q).WithKey(harnessAtRestKey(t))
	cfStore := customfieldstore.New(q, nil)
	tagSt := tagstore.New(q)
	crStore := cannedresponsestore.New(q)
	slStore := slastore.New(q)

	// Services
	// bcrypt at the production cost dominates this suite's runtime — ~140s of
	// 152s under -race, hashing passwords no assertion depends on.
	userSvc := user.NewService(uStore, auth.KeyCeiling, user.WithBcryptCost(bcrypt.MinCost), user.WithAuditStore(auStore))
	categorySvc := category.NewService(cStore)
	groupSvc := group.NewService(gStore)
	// The ordinary harness cannot run the three outgoing-mail writes in their own
	// transaction (PR 1 refuses that), so they run on the harness's queries.
	var adminBacking admin.Store = aStore
	if !committed {
		adminBacking = joiningSMTP{Store: aStore, q: q}
	}
	adminSvc := admin.NewService(adminBacking)
	tagSvc := tag.NewService(tagSt)
	customFieldSvc := customfield.NewService(cfStore)
	cannedResponseSvc := cannedresponse.NewService(crStore)
	// slaPolicySvc is always wired into the ticket service here, unlike
	// production's cfg.SLAEnabled gate: AttachPolicy/RecordFirstResponse/
	// RecordResolved are no-ops for a ticket with no matching policy, so this
	// changes nothing for the tests that never create one, and it is what
	// lets an SLA test create a policy and then see the record a real ticket
	// creation attaches to it.
	slaPolicySvc := sla.NewService(slStore, nil)
	// No channel actually sends in tests, but the send-time guest-link step
	// runs as soon as an event is dispatched, standing in for the outbox
	// worker (#164): tests that check a guest link rotates, or that the
	// resend budget is charged, see it happen the moment the request returns.
	// Bound to the server once it exists; the ticket service needs a
	// dispatcher before then.
	dispatcher := &sendTimeDispatcher{next: notification.Noop{}}
	// Joins the harness transaction rather than beginning a second one; see
	// testutil.JoiningTxRunner for why a real runner cannot work here.
	var txr ticket.Atomic = testutil.NewJoiningTxRunner(q, dispatcher)
	if wrap != nil {
		txr = wrap(txr)
	}
	ticketSvc := ticket.NewService(tStore, tStore, dispatcher, auStore, txr, slaPolicySvc)
	require.NoError(t, ticketSvc.LoadSystemStatuses(ctx))

	// Seed an admin user.
	adminUser, err := userSvc.Create(ctx, user.CreateUserInput{
		Email:       "admin@test.local",
		DisplayName: "Admin",
		Role:        user.RoleAdmin,
		Password:    "password",
	})
	require.NoError(t, err)

	// Seed a staff user + API key.
	staffUser, err := userSvc.Create(ctx, user.CreateUserInput{
		Email:       "staff@test.local",
		DisplayName: "Staff",
		Role:        user.RoleStaff,
		Password:    "password",
	})
	require.NoError(t, err)

	rawToken, hashedToken, err := auth.GenerateToken()
	require.NoError(t, err)
	apiKey := auth.APIKey{
		ID:          uuid.New(),
		Name:        "test-key",
		HashedToken: hashedToken,
		UserID:      staffUser.ID,
		Scopes:      allScopes(),
		CreatedAt:   time.Now(),
	}
	require.NoError(t, authSt.CreateAPIKey(ctx, apiKey, user.RoleStaff))

	// Seed an admin API key.
	adminRawToken, adminHashedToken, err := auth.GenerateToken()
	require.NoError(t, err)
	adminAPIKey := auth.APIKey{
		ID:          uuid.New(),
		Name:        "admin-test-key",
		HashedToken: adminHashedToken,
		UserID:      adminUser.ID,
		Scopes:      allScopes(),
		CreatedAt:   time.Now(),
	}
	require.NoError(t, authSt.CreateAPIKey(ctx, adminAPIKey, user.RoleAdmin))

	// Seed a reporting (RoleUser) user + API key.
	reportingUser, err := userSvc.Create(ctx, user.CreateUserInput{
		Email:       "user@test.local",
		DisplayName: "Reporting User",
		Role:        user.RoleUser,
		Password:    "password",
	})
	require.NoError(t, err)

	userRawToken, userHashedToken, err := auth.GenerateToken()
	require.NoError(t, err)
	userAPIKey := auth.APIKey{
		ID:          uuid.New(),
		Name:        "user-test-key",
		HashedToken: userHashedToken,
		UserID:      reportingUser.ID,
		Scopes:      allScopes(),
		CreatedAt:   time.Now(),
	}
	// Written with SQL of its own: authstore.CreateAPIKey refuses a requester as
	// an owner (C-03), and this key is the fixture of the tests that prove what
	// a requester's key can and cannot reach (the keys that predate the rule and
	// migration 000072 are why that is still asked).
	{
		var exec func(ctx context.Context, q string, args ...any) (sql.Result, error)
		if tx != nil {
			exec = tx.ExecContext
		} else {
			exec = adminDB.ExecContext
		}
		_, err := exec(ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)`, userAPIKey.ID, userAPIKey.Name, userAPIKey.HashedToken, userAPIKey.UserID, pq.Array(userAPIKey.Scopes), userAPIKey.CreatedAt)
		require.NoError(t, err)
	}

	// Seed a category.
	cat, err := categorySvc.CreateCategory(ctx, "General", "", 1)
	require.NoError(t, err)

	// API key lookup closure.
	apiKeyLookup := server.APIKeyLookup(authSt, userSvc)

	cfg := &config.Config{
		SessionSecret: "test-session-secret-32-bytes-long!",
		JWTSecret:     "test-jwt-secret",
		// Production requires BASE_URL, and TOTP enrolment over HTTP uses it as
		// the issuer. http:// on purpose: an https base URL would set Secure on the session cookie,
		// which httptest's plaintext requests would then drop.
		BaseURL:    "http://localhost:8080",
		ClamAVAddr: clamAVAddr,
		// Without this, AttachmentDir is "" and uploads land in
		// filepath.Join("", "tickets", …) — relative to the package
		// directory. Every attachment test then wrote a real file into the
		// source tree, and a review caught them committed. t.TempDir is
		// removed when the test ends.
		AttachmentDir: t.TempDir(),
		// 0 disables the credential throttle. This suite logs in hundreds of
		// times from one address in a few seconds, which is not an attack;
		// TestAuthRateLimit covers the limiter with it switched on.
		AuthRateLimitPerMinute: authRateLimit,
		// The token endpoint's production default. The OAuth endpoints'
		// other budgets are fixed, so this is the only one a test could
		// have left at zero, which would switch it off.
		OAuthRateLimitPerMinute: 600,
		// The tarpit's duration, not its existence: the queueing and the
		// bound still apply at 1ms, and the suite does not spend a second per
		// over-budget login proving that time passes.
		// TestLoginTarpit_SlowsAnOverBudgetAccount sets a measurable one.
		AuthThrottleDelay: time.Millisecond,
	}
	if mutate != nil {
		mutate(cfg)
	}
	// Derived exactly as main.go does, so tests exercise the real store rather
	// than a shape production never uses.
	sessionHashKey, sessionBlockKey, err := auth.DeriveSessionKeys(cfg.SessionSecret)
	require.NoError(t, err)
	// Session cookies carry SessionData as gob. cmd/server registers it the
	// same way; there is no init() doing it behind anyone's back.
	gob.Register(auth.SessionData{})
	// The real store, not a cookie store: revocation is the reason sessions
	// moved server-side, and a cookie store cannot exercise it. It shares the
	// harness transaction, so session rows roll back with everything else.
	sessionStore := sessionstore.New(q, sessionHashKey, sessionBlockKey, &sessions.Options{
		Path:     "/",
		MaxAge:   86400 * 7,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})

	passkeySvc, passkeyStore := testPasskeys(q)
	srvOpts := []server.Option{server.WithAuditStore(auStore)}
	if !passkeysOn {
		passkeySvc = nil
		srvOpts = append(srvOpts, server.WithPasskeysUnavailable(passkeysOffReason))
	}
	verifyMail := &verifyMailbox{}
	// Verification email is sent at once, through the same channel the outbox
	// worker uses, so a test can follow the link straight after signing up.
	// Its dispatcher needs the service, hence the late assignment.
	verifyNow := &lateDispatcher{}
	registrationSvc := registration.NewService(registrationstore.New(q), userSvc, verifyMail, verifyNow, "https://help.example.com")
	verifyNow.Dispatcher = notify.NewVerificationDispatcher(registrationSvc.SendVerification)
	// The same for "forgot password" (#451): sent at once through the channel
	// the worker uses, with the send-time step the server provides.
	resetMail := &resetMailbox{}
	resetNow := &lateDispatcher{}
	resetSvc := passwordreset.NewService(passwordresetstore.New(q), userSvc, resetMail, resetNow, auStore,
		adminSvc.ReadSAMLEnabled, "https://help.example.com", nil)
	srvOpts = append(srvOpts, server.WithPasswordReset(resetSvc))
	// The real webhook dispatcher over the harness transaction, so Redeliver
	// writes a real outbox row a test can read.
	webhookDisp := notify.NewWebhookDispatcher(authSt, notify.WebhookQueue{Outbox: outboxstore.New(q), Hooks: authSt, History: authSt, Source: server.NewWebhookEventSource(ticketSvc)}, "https://help.example.com", nil)
	srvOpts = append(srvOpts, server.WithWebhookRedeliverer(webhookDisp))
	srvOpts = append(srvOpts, server.WithEmailHealth(outboxstore.New(q)))
	// Over the harness transaction, so counts roll back with the test.
	// Through rateFault, which is transparent until a test sets its err.
	rateFault := &rateFault{Store: ratelimitstore.New(q)}
	srvOpts = append(srvOpts, server.WithRateLimitStore(rateFault))
	// The MCP connection service over the real store. In the ordinary
	// harness its changes join the harness transaction in savepoints; in the
	// committed one they use the production runner on the pool. The issuer is
	// the one main builds (server.Issuer), not a trimmed BASE_URL: they differ
	// for a default port or capitals, and a harness that disagreed with
	// production would test the wrong string.
	var connAtomic connection.Atomic
	if committed {
		connAtomic = connectionstore.NewRunner(db.SQL)
	} else {
		connAtomic = &joiningConnectionTx{tx: tx}
	}
	issuer, _ := server.Issuer(cfg.BaseURL)
	connSvc := connection.NewService(connectionstore.New(q), connAtomic,
		connection.Config{Issuer: issuer}, time.Now)
	srvOpts = append(srvOpts, server.WithConnections(connSvc))
	// The template editor (#158) over the harness transaction, so a test's
	// saves roll back with it. The dispatcher is the real one: SMTP is off
	// unless a test sets it, and preview needs none.
	tmplStore := emailtemplatestore.New(q)
	emailDisp, err := notify.NewEmailDispatcher(cfg, adminSvc.EffectiveEmailSource(server.SMTPEnv(cfg)))
	require.NoError(t, err)
	emailDisp.WithTemplates(tmplStore, adminSvc)
	srvOpts = append(srvOpts, server.WithEmailTemplates(tmplStore, emailDisp))
	// The site icon (#708), over the harness transaction as well.
	srvOpts = append(srvOpts, server.WithSiteIcons(siteiconstore.New(q)))
	// First-run setup, in the harness transaction like everything else.
	srvOpts = append(srvOpts, server.WithSetupStore(setupstore.New(q, adminDB)))
	deps := server.Deps{
		Config:          cfg,
		Sessions:        sessionStore,
		Users:           userSvc,
		Tickets:         ticketSvc,
		Categories:      categorySvc,
		Passkeys:        passkeySvc,
		PasskeyStore:    passkeyStore,
		Groups:          groupSvc,
		Tags:            tagSvc,
		Admin:           adminSvc,
		CustomFields:    customFieldSvc,
		SLAPolicies:     slaPolicySvc,
		Plugins:         plugin.NewRegistry(),
		APIKeyLookup:    apiKeyLookup,
		OAuthClients:    authSt,
		AuthStore:       authSt,
		Registration:    registrationSvc,
		CannedResponses: cannedResponseSvc,
		Reports:         report.NewService(tStore),
	}
	srv, err := server.New(deps, srvOpts...)
	require.NoError(t, err)

	dispatcher.prepare = srv.PrepareGuestLink
	srv.SetSAMLMetadataClientForTest(testTLSClient())
	srv.SetOIDCHTTPClientForTest(testTLSClient())
	resetNow.Dispatcher = notify.NewVerificationDispatcher(registrationSvc.SendVerification).
		WithPasswordReset(srv.SendPasswordReset)
	var conn dbgen.DBTX = db.SQL
	if !committed {
		conn = tx
	}
	h := &harness{
		deps:            deps,
		cfg:             cfg,
		dbtx:            conn,
		verifyMail:      verifyMail,
		resetMail:       resetMail,
		resetQueue:      resetNow,
		dispatcher:      dispatcher,
		srv:             srv,
		q:               q,
		tx:              tx,
		rec:             rec,
		slaSvc:          slaPolicySvc,
		apiKey:          rawToken,
		adminKey:        adminRawToken,
		userKeyRow:      userRawToken,
		asRequester:     "session:requester",
		staffID:         staffUser.ID,
		adminID:         adminUser.ID,
		catID:           cat.ID,
		adminSvc:        adminSvc,
		adminStore:      aStore,
		groupSvc:        groupSvc,
		userSvc:         userSvc,
		categorySvc:     categorySvc,
		passkeySvc:      passkeySvc,
		userStore:       uStore,
		passkeyStore:    passkeyStore,
		customFieldSvc:  customFieldSvc,
		cannedResponses: cannedResponseSvc,
		ticketSvc:       ticketSvc,
		ticketStore:     tStore,
		userID:          reportingUser.ID,
		sessions:        sessionStore,
		authStore:       authSt,
		rateFault:       rateFault,
		connections:     connSvc,
		connAtomic:      connAtomic,
		sqlDB:           adminDB,
		auditStore:      auStore,
		attachDir:       cfg.AttachmentDir,
	}
	cleanup := func() {
		rollback()
		closeDB()
	}
	return h, cleanup
}

// do sends a request to the test server and returns the response.
func (h *harness) do(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Authorization", "ApiKey "+h.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// doAsAdmin sends a request authenticated as the seeded admin user.
func (h *harness) doAsAdmin(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Authorization", "ApiKey "+h.adminKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// doWithBearer sends a request carrying an OAuth client-credentials token.
func (h *harness) doWithBearer(t *testing.T, token, path string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// doWithCookie sends a request carrying a raw Set-Cookie value as its Cookie.
func (h *harness) doWithCookie(t *testing.T, cookie, path string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Cookie", cookie)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// oauthToken runs the client-credentials grant and returns the access token.
func (h *harness) oauthToken(t *testing.T, clientID, clientSecret string) string {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, json.NewEncoder(&buf).Encode(map[string]any{
		"grant_type": "client_credentials", "client_id": clientID, "client_secret": clientSecret,
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/token", &buf)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, "token grant failed: %s", rr.Body.String())
	var out struct {
		AccessToken string `json:"access_token"`
	}
	require.NoError(t, json.NewDecoder(rr.Body).Decode(&out))
	require.NotEmpty(t, out.AccessToken)
	return out.AccessToken
}

// authorize makes req carry the credential a test names by key.
//
// A requester can no longer own a working API key (C-03: APIKeyAuth refuses a
// key whose owner's role may hold none), but the suite is full of requesters
// calling the API and MCP. Those tests name h.asRequester, which signs the
// request in as the requester's session. Every other value is sent as a key.
func (h *harness) authorize(t *testing.T, req *http.Request, key string) {
	t.Helper()
	h.authorizeHeader(t, req.Header, key)
}

// authorizeHeader is authorize for a client that builds its headers apart from
// the request.
func (h *harness) authorizeHeader(t *testing.T, hdr http.Header, key string) {
	t.Helper()
	if key != h.asRequester {
		hdr.Set("Authorization", "ApiKey "+key)
		return
	}
	// A session of its own for every request: some routes end the session they
	// were called with and issue another, which a key never did.
	hdr.Set("Cookie", h.sessionCookieFor(t, auth.SessionData{UserID: h.userID, Role: user.RoleUser, MFAPassed: true}))
}

// doAsUser sends a request authenticated as the seeded reporting (RoleUser) user.
func (h *harness) doAsUser(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	h.authorize(t, req, h.asRequester)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// doAs sends a request using a session-style actor injected via a custom header
// (we inject the actor directly by using a special test helper request).
// doUnauthWithHeaders is doUnauth with extra request headers, for asserting
// that forwarding headers buy a caller nothing.
func (h *harness) doUnauthWithHeaders(t *testing.T, method, path string, body any, headers map[string]string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// doUnauthWithCookie sends a request carrying one cookie and no other
// credential, which is how a browser actually reaches a session-only route.
func (h *harness) doUnauthWithCookie(t *testing.T, method, path string, c *http.Cookie) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.AddCookie(c)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

func (h *harness) doUnauth(t *testing.T, method, path string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

func decodeJSON(t *testing.T, r *http.Response, dst any) {
	t.Helper()
	require.NoError(t, json.NewDecoder(r.Body).Decode(dst))
}

// ── Health ───────────────────────────────────────────────────────────────────

func TestHealth(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.do(t, http.MethodGet, "/health", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
}

// ── Tickets ──────────────────────────────────────────────────────────────────

func TestCreateTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Printer broken",
		"description": "It won't print",
		"category_id": h.catID.String(),
		"priority":    "high",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var tk ticket.Ticket
	decodeJSON(t, resp, &tk)
	require.Equal(t, "Printer broken", tk.Subject)
	require.NotEqual(t, uuid.Nil, tk.ID)
	require.NotEmpty(t, string(tk.TrackingNumber))
}

func TestCreateTicket_MissingSubject(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"description": "No subject",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// TestCreateTicket_DescriptionTooLong guards against the description
// exceeding tickets.search_vector's underlying tsvector size limit (~1MB) —
// and confirms the resulting validation error surfaces as 400, not 500
// (ticket.ErrValidation must reach the handler's error-mapping check).
func TestCreateTicket_DescriptionTooLong(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Printer broken",
		"description": strings.Repeat("a", ticket.MaxDescriptionLength+1),
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestCreateTicket_SubjectTooLong(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     strings.Repeat("a", ticket.MaxSubjectLength+1),
		"description": "Body",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestCreateTicket_Unauthenticated(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// Guest submission is off by default — should get 401.
	resp := h.doUnauth(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Help",
		"description": "Need help",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestGetTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// Create a ticket first.
	createResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Get me",
		"description": "Details",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created ticket.Ticket
	decodeJSON(t, createResp, &created)

	// Fetch by UUID.
	getResp := h.do(t, http.MethodGet, "/api/v1/tickets/"+created.ID.String(), nil)
	require.Equal(t, http.StatusOK, getResp.StatusCode)
	var got ticket.Ticket
	decodeJSON(t, getResp, &got)
	require.Equal(t, created.ID, got.ID)

	// Fetch by tracking number.
	tnResp := h.do(t, http.MethodGet, "/api/v1/tickets/"+string(created.TrackingNumber), nil)
	require.Equal(t, http.StatusOK, tnResp.StatusCode)
}

func TestGetTicket_NotFound(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.do(t, http.MethodGet, "/api/v1/tickets/"+uuid.New().String(), nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestAddReply(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Reply test",
		"description": "Details",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, createResp, &tk)

	replyResp := h.do(t, http.MethodPost, fmt.Sprintf("/api/v1/tickets/%s/replies", tk.ID), map[string]any{
		"body": "Working on it.",
	})
	require.Equal(t, http.StatusCreated, replyResp.StatusCode)

	listResp := h.do(t, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/replies", tk.ID), nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var replies []ticket.Reply
	decodeJSON(t, listResp, &replies)
	require.Len(t, replies, 1)
	require.Equal(t, "Working on it.", replies[0].Body)
}

func TestAddReply_EmptyBody(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Empty reply test",
		"description": "Details",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, createResp, &tk)

	resp := h.do(t, http.MethodPost, fmt.Sprintf("/api/v1/tickets/%s/replies", tk.ID), map[string]any{
		"body": "   ",
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestResolveTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Resolve me",
		"description": "Details",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, createResp, &tk)

	resolveResp := h.do(t, http.MethodPost, fmt.Sprintf("/api/v1/tickets/%s/resolve", tk.ID), map[string]any{
		"notes": "Fixed it.",
	})
	require.Equal(t, http.StatusOK, resolveResp.StatusCode)

	var resolved ticket.Ticket
	decodeJSON(t, resolveResp, &resolved)
	require.NotNil(t, resolved.ResolvedAt)
}

// ── List tickets: admin scopes + scoped dashboard counts ─────────────────────

func TestListTickets_AdminScopes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// Three tickets: one created by staff (stays assigned to nobody),
	// one created by admin (also unassigned), and one created by staff and
	// then reassigned to admin via PATCH.
	for _, subject := range []string{"staff ticket A", "admin ticket B"} {
		var resp *http.Response
		if subject == "admin ticket B" {
			resp = h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets", map[string]any{
				"subject":     subject,
				"description": "x",
				"category_id": h.catID.String(),
			})
		} else {
			resp = h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
				"subject":     subject,
				"description": "x",
				"category_id": h.catID.String(),
			})
		}
		require.Equal(t, http.StatusCreated, resp.StatusCode)
	}
	assignResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "reassigned to admin",
		"description": "x",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, assignResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, assignResp, &tk)
	patch := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+tk.ID.String(), map[string]any{
		"assignee_user_id": h.adminID.String(),
	})
	require.Equal(t, http.StatusOK, patch.StatusCode)

	t.Run("scope=all returns every ticket", func(t *testing.T) {
		resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets?scope=all", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var tickets []ticket.Ticket
		decodeJSON(t, resp, &tickets)
		require.Len(t, tickets, 3)
	})

	t.Run("scope=unassigned excludes assigned tickets", func(t *testing.T) {
		resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets?scope=unassigned", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var tickets []ticket.Ticket
		decodeJSON(t, resp, &tickets)
		require.Len(t, tickets, 2)
		for _, tk := range tickets {
			require.Nil(t, tk.AssigneeUserID)
			require.Nil(t, tk.AssigneeGroupID)
		}
	})

	t.Run("default scope returns only tickets assigned to the admin", func(t *testing.T) {
		resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets", nil)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var tickets []ticket.Ticket
		decodeJSON(t, resp, &tickets)
		require.Len(t, tickets, 1)
		require.NotNil(t, tickets[0].AssigneeUserID)
		require.Equal(t, h.adminID, *tickets[0].AssigneeUserID)
	})

	t.Run("staff cannot use admin-only scopes", func(t *testing.T) {
		resp := h.do(t, http.MethodGet, "/api/v1/tickets?scope=all", nil)
		require.Equal(t, http.StatusForbidden, resp.StatusCode)
		resp = h.do(t, http.MethodGet, "/api/v1/tickets?scope=unassigned", nil)
		require.Equal(t, http.StatusForbidden, resp.StatusCode)
	})
}

func TestListStatuses_DashboardCountsScopedByRole(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// Create two unassigned tickets as staff, then assign one to staff.
	var first ticket.Ticket
	for i, subject := range []string{"alpha", "beta"} {
		resp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
			"subject":     subject,
			"description": "x",
			"category_id": h.catID.String(),
		})
		require.Equal(t, http.StatusCreated, resp.StatusCode)
		if i == 0 {
			decodeJSON(t, resp, &first)
		}
	}
	patch := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+first.ID.String(), map[string]any{
		"assignee_user_id": h.staffID.String(),
	})
	require.Equal(t, http.StatusOK, patch.StatusCode)

	// Admin sees the global count (both tickets).
	adminResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/statuses", nil)
	require.Equal(t, http.StatusOK, adminResp.StatusCode)
	var adminStatuses []ticket.Status
	decodeJSON(t, adminResp, &adminStatuses)
	adminNew := findStatus(t, adminStatuses, ticket.StatusNameNew)
	require.Equal(t, int64(2), adminNew.TicketCount)

	// Staff sees only their assigned count (1).
	staffResp := h.do(t, http.MethodGet, "/api/v1/statuses", nil)
	require.Equal(t, http.StatusOK, staffResp.StatusCode)
	var staffStatuses []ticket.Status
	decodeJSON(t, staffResp, &staffStatuses)
	staffNew := findStatus(t, staffStatuses, ticket.StatusNameNew)
	require.Equal(t, int64(1), staffNew.TicketCount)
}

func findStatus(t *testing.T, statuses []ticket.Status, name string) ticket.Status {
	t.Helper()
	for _, s := range statuses {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("status %q not found", name)
	return ticket.Status{}
}

// ── Auth: require role ────────────────────────────────────────────────────────

func TestAdminRoute_RequiresAuth(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodGet, "/api/v1/admin/users", nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestAdminRoute_StaffForbidden(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// The harness API key belongs to a staff user — admin routes should 403.
	resp := h.do(t, http.MethodGet, "/api/v1/admin/users", nil)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}

// ── Statuses ─────────────────────────────────────────────────────────────────

func TestListStatuses_Seeded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// /admin/statuses requires admin; swap to an admin API key.
	// For simplicity, use the local login path to get a session isn't practical
	// here — instead we test via the ticket service's ListStatuses exposed on
	// the ticket handler by checking that the seeded statuses are reachable via
	// the public harness.  A dedicated admin-key harness would be needed for
	// full coverage; that is left as a future integration test.
	//
	// For now, verify the seeded statuses are present through the ticket store
	// indirectly: creating a ticket succeeds (it requires the "New" status to exist).
	resp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Status seed check",
		"description": "If New status missing, this 500s",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
}

// ── Admin: users ──────────────────────────────────────────────────────────────

func TestListUsers_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/users", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var users []user.User
	decodeJSON(t, resp, &users)
	require.GreaterOrEqual(t, len(users), 2) // admin + staff seeded in harness
}

func TestCreateUser_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":        "newuser@example.com",
		"display_name": "New User",
		"role":         "user",
		"password":     "password123",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var u user.User
	decodeJSON(t, resp, &u)
	require.NotEqual(t, uuid.Nil, u.ID)
	require.Equal(t, "newuser@example.com", u.Email)
}

func TestGetUser_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodGet, fmt.Sprintf("/api/v1/admin/users/%s", h.staffID), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var u user.User
	decodeJSON(t, resp, &u)
	require.Equal(t, h.staffID, u.ID)
}

func TestUpdateUser_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	newName := "Staff Renamed"
	resp := h.doAsAdminSession(t, http.MethodPatch, fmt.Sprintf("/api/v1/admin/users/%s", h.staffID), map[string]any{
		"display_name": newName,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var u user.User
	decodeJSON(t, resp, &u)
	require.Equal(t, newName, u.DisplayName)
}

func TestDeleteUser_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// Create a user to delete.
	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":        "todelete@example.com",
		"display_name": "To Delete",
		"role":         "user",
		"password":     "password123",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created user.User
	decodeJSON(t, createResp, &created)

	resp := h.doAsAdminSession(t, http.MethodDelete, fmt.Sprintf("/api/v1/admin/users/%s", created.ID), nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
}

// ── Admin: categories ─────────────────────────────────────────────────────────

func TestListCategories_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/categories", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var cats []map[string]any
	decodeJSON(t, resp, &cats)
	require.GreaterOrEqual(t, len(cats), 1) // "General" seeded in harness
}

func TestCreateCategory_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/categories", map[string]any{
		"name":       "Networking",
		"sort_order": 2,
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var cat map[string]any
	decodeJSON(t, resp, &cat)
	require.Equal(t, "Networking", cat["name"])
}

func TestCreateType_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodPost,
		fmt.Sprintf("/api/v1/admin/categories/%s/types", h.catID),
		map[string]any{"name": "Hardware", "sort_order": 1})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
}

func TestCreateItem_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// Create type first.
	typeResp := h.doAsAdmin(t, http.MethodPost,
		fmt.Sprintf("/api/v1/admin/categories/%s/types", h.catID),
		map[string]any{"name": "Software", "sort_order": 1})
	require.Equal(t, http.StatusCreated, typeResp.StatusCode)
	var tp map[string]any
	decodeJSON(t, typeResp, &tp)

	resp := h.doAsAdmin(t, http.MethodPost,
		fmt.Sprintf("/api/v1/admin/categories/%s/types/%s/items", h.catID, tp["id"]),
		map[string]any{"name": "Windows", "sort_order": 1})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
}

// ── Admin: statuses ───────────────────────────────────────────────────────────

func TestListStatuses_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var statuses []map[string]any
	decodeJSON(t, resp, &statuses)
	require.GreaterOrEqual(t, len(statuses), 3) // New, Resolved, Closed at minimum
}

func TestCreateStatus_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// "In Progress" collides with a seeded default status of that name
	// (migration 000001) — use a name no default status has.
	resp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Escalated",
		"sort_order": 10,
		"color":      "#ff9900",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var st map[string]any
	decodeJSON(t, resp, &st)
	require.Equal(t, "Escalated", st["name"])
}

// TestCreateStatus_TrimsNameInResponse pins #285: AddStatus trims the name it
// stores, but handleCreateStatus used to serialize its own pre-call copy of
// the request body — which was never trimmed — so a name with trailing
// whitespace came back untrimmed in the 201 response body while the stored
// row (and the next GET) disagreed with it. handleCreateStatus now echoes
// AddStatus's own returned Status instead.
func TestCreateStatus_TrimsNameInResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Awaiting Parts  ",
		"sort_order": 10,
		"color":      "#ff9900",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var st map[string]any
	decodeJSON(t, resp, &st)
	require.Equal(t, "Awaiting Parts", st["name"], "the response body must echo the trimmed name, not the untrimmed request body")

	listResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var statuses []map[string]any
	decodeJSON(t, listResp, &statuses)
	var found bool
	for _, s := range statuses {
		if s["id"] == st["id"] {
			found = true
			require.Equal(t, "Awaiting Parts", s["name"])
		}
	}
	require.True(t, found, "the created status must be listed")
}

// TestCreateStatus_ReportsActiveInResponse pins #284: the 201 body from
// POST /admin/statuses must say active:true, and the row it created must
// agree when read back. Fixed as a side effect of #285: handleCreateStatus
// now serializes AddStatus's own returned Status (which sets Active: true)
// instead of its own pre-call copy, and the stored row is active via the
// statuses.active DEFAULT TRUE column (migration 000007) — CreateStatus's
// INSERT does not mention the column at all. The two sources agreeing is
// coincidental rather than guaranteed, which is exactly what this test pins:
// a later change to either one alone would be caught here.
func TestCreateStatus_ReportsActiveInResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Reports Active",
		"sort_order": 12,
		"color":      "#33cc33",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var st map[string]any
	decodeJSON(t, resp, &st)
	require.Equal(t, true, st["active"], "the 201 body must report active:true")

	listResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var statuses []map[string]any
	decodeJSON(t, listResp, &statuses)
	var found bool
	for _, s := range statuses {
		if s["id"] == st["id"] {
			found = true
			require.Equal(t, true, s["active"], "the stored row must also be active")
		}
	}
	require.True(t, found, "the created status must be listed")
}

// TestUpdateStatus_TrimsNameInResponse is TestCreateStatus_TrimsNameInResponse's
// PATCH counterpart, pinning the same #285 fix in SaveStatus/handleUpdateStatus.
func TestUpdateStatus_TrimsNameInResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Awaiting Vendor",
		"sort_order": 11,
		"color":      "#aabbcc",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created map[string]any
	decodeJSON(t, createResp, &created)

	resp := h.doAsAdminSession(t, http.MethodPatch, fmt.Sprintf("/api/v1/admin/statuses/%s", created["id"]),
		map[string]any{"name": "Awaiting Vendor Parts  "})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var st map[string]any
	decodeJSON(t, resp, &st)
	require.Equal(t, "Awaiting Vendor Parts", st["name"], "the response body must echo the trimmed name, not the untrimmed request body")
}

// TestCreateStatus_DuplicateName_ReturnsConflict pins #278: statuses.name is
// TEXT NOT NULL UNIQUE (statuses_name_key), and before AddStatus/CreateStatus
// mapped the violation to ticket.ErrStatusNameTaken, creating a status with a
// name that already exists (a seeded default, or one created moments before)
// fell through handleError unrecognized and came back as a 500 rather than
// the 409 an admin retyping an existing name should see.
func TestCreateStatus_DuplicateName_ReturnsConflict(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// "In Progress" collides with a seeded default status of that name
	// (migration 000001).
	resp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "In Progress",
		"sort_order": 14,
		"color":      "#ff9900",
	})
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	var errBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, resp, &errBody)
	require.Equal(t, "status_name_taken", errBody.Error.Code)
}

// TestCreateStatus_EmptyName_ReturnsBadRequest pins the other half of #278:
// NOT NULL alone doesn't reject "", so an empty name was accepted unvalidated
// before AddStatus started checking it.
func TestCreateStatus_EmptyName_ReturnsBadRequest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "   ",
		"sort_order": 15,
		"color":      "#ff9900",
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestDeleteStatus_Custom_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// "Pending" collides with a seeded default status of that name
	// (migration 000001) — use a name no default status has.
	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Awaiting Vendor",
		"sort_order": 11,
		"color":      "#aabbcc",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var st map[string]any
	decodeJSON(t, createResp, &st)

	resp := h.doAsAdminSession(t, http.MethodDelete,
		fmt.Sprintf("/api/v1/admin/statuses/%s", st["id"]), nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
}

// TestDeleteStatus_System_AsAdmin pins #269: DELETE on a system status
// (New, Resolved, Closed) has no inline handler guard the way rename and
// deactivate do, so before RemoveStatus wrapped its refusal in
// ticket.ErrSystemStatusImmutable this reached handleError as a bare,
// unrecognized error and came back as a 500 internal_error rather than a
// clean, expected refusal.
func TestDeleteStatus_System_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	listResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var statuses []map[string]any
	decodeJSON(t, listResp, &statuses)

	for _, name := range []string{ticket.StatusNameNew, ticket.StatusNameResolved, ticket.StatusNameClosed} {
		t.Run(name, func(t *testing.T) {
			var id string
			for _, st := range statuses {
				if st["name"] == name {
					id = st["id"].(string)
				}
			}
			require.NotEmpty(t, id, "seeded system status %q must exist", name)

			resp := h.doAsAdminSession(t, http.MethodDelete,
				fmt.Sprintf("/api/v1/admin/statuses/%s", id), nil)
			require.Equal(t, http.StatusForbidden, resp.StatusCode)
			var errBody struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			decodeJSON(t, resp, &errBody)
			require.Equal(t, "forbidden", errBody.Error.Code)
			require.Contains(t, errBody.Error.Message, "cannot be deleted")
		})
	}
}

// TestDeleteStatus_UnknownID_Returns404 pins #273: getStatusByID used to
// return a bare, untyped error on a miss, so RemoveStatus's failure fell
// through handleError's switch unmatched and came back as a 500 rather than
// the 404 an admin deleting an already-deleted (or mistyped) status id
// should see.
func TestDeleteStatus_UnknownID_Returns404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdminSession(t, http.MethodDelete,
		fmt.Sprintf("/api/v1/admin/statuses/%s", uuid.New()), nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
	var errBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, resp, &errBody)
	require.Equal(t, "not_found", errBody.Error.Code)
}

// TestDeleteStatus_InUse_ReturnsConflict pins #275: a custom status that a
// ticket currently has was still refused with a bare, unrecognized error
// before RemoveStatus wrapped it in ticket.ErrStatusInUse, so this fell
// through handleError's switch and came back as a 500 rather than the 409
// (with the "deactivate instead" guidance) that a conflicting, expected
// refusal should surface as.
func TestDeleteStatus_InUse_ReturnsConflict(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Awaiting Parts In Use",
		"sort_order": 12,
		"color":      "#112233",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var st map[string]any
	decodeJSON(t, createResp, &st)

	ticketResp := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "needs the part",
		"description": "x",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, ticketResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, ticketResp, &tk)

	patchResp := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+tk.ID.String(), map[string]any{
		"status_id": st["id"],
	})
	require.Equal(t, http.StatusOK, patchResp.StatusCode)

	resp := h.doAsAdminSession(t, http.MethodDelete,
		fmt.Sprintf("/api/v1/admin/statuses/%s", st["id"]), nil)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	var errBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, resp, &errBody)
	require.Equal(t, "status_in_use", errBody.Error.Code)
	require.Contains(t, errBody.Error.Message, "1 ticket(s)")
	require.Contains(t, errBody.Error.Message, "deactivate")
}

// TestDeleteStatus_HistoryReferenced_ReturnsConflict pins #275's other
// remaining refusal in the same function: zero tickets are currently in the
// status, but a past transition through it still blocks the hard delete
// (ticket_status_history has no ON DELETE action on the status foreign key).
// Before wrapping this in ticket.ErrStatusInUse it fell through to a 500
// exactly like the in-use case above.
func TestDeleteStatus_HistoryReferenced_ReturnsConflict(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Awaiting Parts History",
		"sort_order": 13,
		"color":      "#334455",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var st map[string]any
	decodeJSON(t, createResp, &st)

	ticketResp := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "passed through the status",
		"description": "x",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, ticketResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, ticketResp, &tk)

	// Transition into the custom status, then out of it again, so the
	// current count is zero but a history row still references it.
	patchIn := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+tk.ID.String(), map[string]any{
		"status_id": st["id"],
	})
	require.Equal(t, http.StatusOK, patchIn.StatusCode)

	patchOut := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+tk.ID.String(), map[string]any{
		"status_id": statusIDNamed(t, h, ticket.StatusNameResolved).String(),
	})
	require.Equal(t, http.StatusOK, patchOut.StatusCode)

	resp := h.doAsAdminSession(t, http.MethodDelete,
		fmt.Sprintf("/api/v1/admin/statuses/%s", st["id"]), nil)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	var errBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, resp, &errBody)
	require.Equal(t, "status_in_use", errBody.Error.Code)
	// Two history rows reference the custom status: the transition into it
	// (to_status_id) and the transition out of it (from_status_id) — the
	// count query matches either column (see CountStatusHistoryByStatus).
	require.Contains(t, errBody.Error.Message, "2 past ticket transition(s)")
	require.Contains(t, errBody.Error.Message, "deactivate")
}

// TestUpdateStatus_SystemStatusCannotBeRenamed pins #263: renaming a system
// status broke the next server restart (LoadSystemStatuses looks them up by
// name), so the admin API now refuses the rename outright rather than
// writing it.
func TestUpdateStatus_SystemStatusCannotBeRenamed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	listResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var statuses []map[string]any
	decodeJSON(t, listResp, &statuses)

	for _, name := range []string{ticket.StatusNameNew, ticket.StatusNameResolved, ticket.StatusNameClosed} {
		t.Run(name, func(t *testing.T) {
			var id string
			for _, st := range statuses {
				if st["name"] == name {
					id = st["id"].(string)
				}
			}
			require.NotEmpty(t, id, "seeded system status %q must exist", name)

			resp := h.doAsAdminSession(t, http.MethodPatch,
				fmt.Sprintf("/api/v1/admin/statuses/%s", id), map[string]any{"name": "Done"})
			require.Equal(t, http.StatusForbidden, resp.StatusCode)
			var errBody struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			decodeJSON(t, resp, &errBody)
			require.Equal(t, "forbidden", errBody.Error.Code)
			require.Contains(t, errBody.Error.Message, "cannot be renamed")

			// The name must be unchanged.
			getResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
			require.Equal(t, http.StatusOK, getResp.StatusCode)
			var after []map[string]any
			decodeJSON(t, getResp, &after)
			var stillNamed bool
			for _, st := range after {
				if st["id"] == id && st["name"] == name {
					stillNamed = true
				}
			}
			require.True(t, stillNamed, "system status %q must keep its name", name)
		})
	}

	// The "restart" from the issue's reproduction: LoadSystemStatuses must
	// still find New/Resolved/Closed by name after every refused rename.
	require.NoError(t, h.ticketSvc.LoadSystemStatuses(ctx))
}

// TestUpdateStatus_SystemStatusOtherFieldsStillEditable pins that the #263
// guard is scoped to the name field alone, and that resending the unchanged
// name (an idempotent PATCH echoing the resource) is not treated as a rename.
func TestUpdateStatus_SystemStatusOtherFieldsStillEditable(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	listResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var statuses []map[string]any
	decodeJSON(t, listResp, &statuses)
	var id string
	for _, st := range statuses {
		if st["name"] == ticket.StatusNameResolved {
			id = st["id"].(string)
		}
	}
	require.NotEmpty(t, id)

	resp := h.doAsAdminSession(t, http.MethodPatch, fmt.Sprintf("/api/v1/admin/statuses/%s", id), map[string]any{
		"name":       ticket.StatusNameResolved,
		"color":      "#123456",
		"sort_order": 97,
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var st map[string]any
	decodeJSON(t, resp, &st)
	require.Equal(t, ticket.StatusNameResolved, st["name"])
	require.Equal(t, "#123456", st["color"])
	require.EqualValues(t, 97, st["sort_order"])
}

// TestUpdateStatus_CombinedRenameAndDeactivate_RefusesDeactivateFirst pins
// the #272 finding: a single PATCH that both renames and deactivates a
// system status is invalid two different ways at once. handleUpdateStatus
// applies the name to the in-memory struct unconditionally and only then
// checks Active inline (the rename check that used to run first was removed
// by #269 in favor of SaveStatus's own refusal), so the caller sees 403
// "cannot be deactivated" rather than "cannot be renamed" — the reverse of
// what this same request got before #269's refactor. Both are a clean 403;
// this only pins which message wins now.
func TestUpdateStatus_CombinedRenameAndDeactivate_RefusesDeactivateFirst(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	listResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var statuses []map[string]any
	decodeJSON(t, listResp, &statuses)
	var id string
	for _, st := range statuses {
		if st["name"] == ticket.StatusNameClosed {
			id = st["id"].(string)
		}
	}
	require.NotEmpty(t, id)

	resp := h.doAsAdminSession(t, http.MethodPatch, fmt.Sprintf("/api/v1/admin/statuses/%s", id),
		map[string]any{"name": "Done", "active": false})
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	var errBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, resp, &errBody)
	require.Equal(t, "forbidden", errBody.Error.Code)
	require.Contains(t, errBody.Error.Message, "cannot be deactivated")

	// The name must be unchanged: the request never reached SaveStatus.
	getResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, getResp.StatusCode)
	var after []map[string]any
	decodeJSON(t, getResp, &after)
	var stillNamed bool
	for _, st := range after {
		if st["id"] == id && st["name"] == ticket.StatusNameClosed {
			stillNamed = true
		}
	}
	require.True(t, stillNamed, "system status must keep its name after the combined request is refused")
}

// TestUpdateStatus_CustomStatusCanBeRenamed pins that the #263 refusal does
// not spread to custom statuses, which remain freely renamable.
func TestUpdateStatus_CustomStatusCanBeRenamed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Awaiting Vendor",
		"sort_order": 12,
		"color":      "#aabbcc",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created map[string]any
	decodeJSON(t, createResp, &created)

	resp := h.doAsAdminSession(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/admin/statuses/%s", created["id"]),
		map[string]any{"name": "Awaiting Supplier"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var st map[string]any
	decodeJSON(t, resp, &st)
	require.Equal(t, "Awaiting Supplier", st["name"])
}

// TestUpdateStatus_RenameToDuplicateName_ReturnsConflict pins #278's other
// half: renaming a status to a name that collides with another status's hits
// the same statuses_name_key constraint CreateStatus does, and before
// SaveStatus/UpdateStatus mapped it to ticket.ErrStatusNameTaken it fell
// through handleError unrecognized and came back as a 500.
func TestUpdateStatus_RenameToDuplicateName_ReturnsConflict(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{
		"name":       "Awaiting Approval",
		"sort_order": 16,
		"color":      "#aabbcc",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created map[string]any
	decodeJSON(t, createResp, &created)

	// "Pending" collides with a seeded default status of that name
	// (migration 000001).
	resp := h.doAsAdminSession(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/admin/statuses/%s", created["id"]),
		map[string]any{"name": "Pending"})
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	var errBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, resp, &errBody)
	require.Equal(t, "status_name_taken", errBody.Error.Code)
}

// TestUpdateStatus_PendingIsRenamable_ByDesign is a decision pin, the shape
// CLAUDE.md describes for ticket.Service.Close: Pending is a seeded *custom*
// status (ticket.StatusNamePending), not a system one, so the #263 guard does
// not cover it. See DESIGN.md → SLA Tracking → Timer Mechanics for why this is
// accepted rather than "fixed" — renaming Pending only stops future SLA
// pauses, a mild and reversible consequence, whereas protecting it would need
// a special case keyed on the string "Pending".
func TestUpdateStatus_PendingIsRenamable_ByDesign(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	listResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, listResp.StatusCode)
	var statuses []map[string]any
	decodeJSON(t, listResp, &statuses)
	var id string
	for _, st := range statuses {
		if st["name"] == ticket.StatusNamePending {
			id = st["id"].(string)
		}
	}
	require.NotEmpty(t, id, "seeded Pending status must exist")

	resp := h.doAsAdminSession(t, http.MethodPatch,
		fmt.Sprintf("/api/v1/admin/statuses/%s", id), map[string]any{"name": "Waiting on customer"})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var st map[string]any
	decodeJSON(t, resp, &st)
	require.Equal(t, "Waiting on customer", st["name"])
}

// ── Admin: settings ───────────────────────────────────────────────────────────

func TestGetSettings_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/settings", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var settings map[string]any
	decodeJSON(t, resp, &settings)
	// May be empty if no settings have been set yet — just verify 200.
}

func TestUpdateSettings_AsAdmin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"reopen_window_days": 14,
	})
	require.Equal(t, http.StatusNoContent, resp.StatusCode)

	// Verify the value was stored.
	getResp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/settings", nil)
	require.Equal(t, http.StatusOK, getResp.StatusCode)
	var settings map[string]any
	decodeJSON(t, getResp, &settings)
	require.Contains(t, settings, "reopen_window_days")
}

// ── Me ────────────────────────────────────────────────────────────────────────

func TestGetMe_AsStaff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.do(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var u user.User
	decodeJSON(t, resp, &u)
	require.Equal(t, h.staffID, u.ID)
}

// Through a signed-in session, not the harness API key: changing your own
// password is refused to machine credentials, because a credential acts at its
// owner's identity and must not be able to become them. The assertions are
// unchanged — only how the caller authenticates.
func TestChangePassword_AsStaff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	sess := loggedIn(t, h)
	res, body := sess.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password", "new_password": "newpassword123",
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

func TestChangePassword_TooShort(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	sess := loggedIn(t, h)
	res, _ := sess.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password", "new_password": "short",
	})
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
}

// ── Auth ──────────────────────────────────────────────────────────────────────

func TestLocalLogin_Valid(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "password",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body map[string]any
	decodeJSON(t, resp, &body)
	require.NotNil(t, body["user"])
	mfaNeeded, _ := body["mfa_needed"].(bool)
	require.False(t, mfaNeeded)
}

func TestLocalLogin_WrongPassword(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "wrongpassword",
	})
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

// An overlong password is an ordinary wrong password: the server does not
// refuse it earlier. Bcrypt silently uses only the first 72 bytes and
// compares. A long password that happens to match the first 72 bytes of
// the stored password succeeds; otherwise it is an ordinary mismatch.
func TestLocalLogin_AnOverlongPasswordIsAnOrdinaryWrongPassword(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// Both wrong passwords — one short, one overlong — get the same 401 response
	// with the same error code and message.
	wrongResp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "wrongpass",
	})
	defer wrongResp.Body.Close()

	overlongResp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": strings.Repeat("x", 200),
	})
	defer overlongResp.Body.Close()

	require.Equal(t, http.StatusUnauthorized, wrongResp.StatusCode)
	require.Equal(t, http.StatusUnauthorized, overlongResp.StatusCode)

	var wrongBody, overlongBody struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, wrongResp, &wrongBody)
	decodeJSON(t, overlongResp, &overlongBody)
	require.Equal(t, wrongBody.Error.Code, overlongBody.Error.Code,
		"both wrong passwords must return the same error code")
	require.Equal(t, wrongBody.Error.Message, overlongBody.Error.Message,
		"both wrong passwords must return the same error message")

	// Test that an overlong password whose first 72 bytes match signs in.
	// Since staff@test.local was seeded with "password" (8 bytes), we create
	// a new user with exactly 72 bytes, then try to log in with that password
	// plus 100 extra bytes. Login truncates at 72, so it should match.
	fullPassword := strings.Repeat("a", 72)
	createResp := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email":        "test72@example.com",
		"display_name": "Test 72 Byte",
		"role":         "user",
		"password":     fullPassword,
	})
	defer createResp.Body.Close()
	require.Equal(t, http.StatusCreated, createResp.StatusCode)

	// Log in with the 72-byte password plus 100 extra bytes; should succeed
	// because bcrypt truncates and the first 72 bytes match.
	signInResp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "test72@example.com",
		"password": fullPassword + strings.Repeat("x", 100),
	})
	defer signInResp.Body.Close()
	require.Equal(t, http.StatusOK, signInResp.StatusCode,
		"an overlong password whose first 72 bytes match must sign in")
}

func TestLogout(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/logout", nil)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
}

// ── Setup ─────────────────────────────────────────────────────────────────────

// newBareHarness builds a test server with no seeded users, for testing the
// first-run setup flow.
//
// On a database of its own (#543). /setup counts every row in users, and the
// database package's tests commit real users to the shared one; a transaction
// that is rolled back says nothing about rows other connections committed.
func newBareHarness(t *testing.T) (*harness, func()) {
	t.Helper()
	h, _, cleanup := newBareHarnessMode(t, false, nil)
	return h, cleanup
}

// newBareHarnessCfg is newBareHarness with a hook to adjust the config, for the
// setup token.
func newBareHarnessCfg(t *testing.T, mutate func(*config.Config)) (*harness, func()) {
	t.Helper()
	h, _, cleanup := newBareHarnessMode(t, false, mutate)
	return h, cleanup
}

// newCommittedBareHarness is newBareHarness without the rolled-back
// transaction: every write commits and requests may overlap on connections of
// their own, as setup's race needs. The database is the test's own and is
// dropped at cleanup. The *sql.DB is returned so a test can count what
// was committed.
func newCommittedBareHarness(t *testing.T) (*harness, *sql.DB, func()) {
	t.Helper()
	return newBareHarnessMode(t, true, nil)
}

func newBareHarnessMode(t *testing.T, committed bool, mutate func(*config.Config)) (*harness, *sql.DB, func()) {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	var (
		q        *dbgen.Queries
		tx       *sql.Tx
		rollback = func() {}
		// setupDB is what the setup store opens its transaction on: nil in the
		// rolled-back harness, where the one transaction is the transaction.
		setupDB *sql.DB
	)
	if committed {
		q, setupDB = db.Queries, db.SQL
	} else {
		q, tx, rollback = testutil.TxQueriesTx(t, db)
	}

	ctx := context.Background()

	// The check row the harness keys name, as a start writes it (see newHarnessMode).
	if committed {
		testutil.UseSecretsKey(t, db.SQL, harnessAtRestKey(t))
	} else {
		testutil.UseSecretsKey(t, tx, harnessAtRestKey(t))
	}

	uStore := userstore.New(q).WithKey(harnessAtRestKey(t))
	tStore := ticketstore.New(q)
	cStore := categorystore.New(q)
	gStore := groupstore.New(q)
	aStore := adminstore.New(q).WithKey(harnessAtRestKey(t))
	auStore := auditstore.New(q)
	authSt := authstore.New(q).WithKey(harnessAtRestKey(t))
	cfStore := customfieldstore.New(q, nil)
	tagSt := tagstore.New(q)
	crStore := cannedresponsestore.New(q)

	// bcrypt at the production cost dominates this suite's runtime — ~140s of
	// 152s under -race, hashing passwords no assertion depends on.
	userSvc := user.NewService(uStore, auth.KeyCeiling, user.WithBcryptCost(bcrypt.MinCost))
	categorySvc := category.NewService(cStore)
	groupSvc := group.NewService(gStore)
	// The ordinary harness cannot run the three outgoing-mail writes in their own
	// transaction (PR 1 refuses that), so they run on the harness's queries.
	var adminBacking admin.Store = aStore
	if !committed {
		adminBacking = joiningSMTP{Store: aStore, q: q}
	}
	adminSvc := admin.NewService(adminBacking)
	tagSvc := tag.NewService(tagSt)
	customFieldSvc := customfield.NewService(cfStore)
	cannedResponseSvc := cannedresponse.NewService(crStore)
	dispatcher := notification.Noop{}
	// Joins the harness transaction rather than beginning a second one; see
	// testutil.JoiningTxRunner for why a real runner cannot work here.
	ticketSvc := ticket.NewService(tStore, tStore, dispatcher, auStore, testutil.NewJoiningTxRunner(q, dispatcher), nil)
	require.NoError(t, ticketSvc.LoadSystemStatuses(ctx))

	apiKeyLookup := server.APIKeyLookup(authSt, userSvc)

	cfg := &config.Config{
		SessionSecret: "test-session-secret-32-bytes-long!",
		JWTSecret:     "test-jwt-secret",
	}
	if mutate != nil {
		mutate(cfg)
	}
	// Derived exactly as main.go does, so tests exercise the real store rather
	// than a shape production never uses.
	sessionHashKey, sessionBlockKey, err := auth.DeriveSessionKeys(cfg.SessionSecret)
	require.NoError(t, err)
	// Session cookies carry SessionData as gob. cmd/server registers it the
	// same way; there is no init() doing it behind anyone's back.
	gob.Register(auth.SessionData{})
	sessionStore := sessionstore.New(q, sessionHashKey, sessionBlockKey, &sessions.Options{
		Path: "/", MaxAge: 86400 * 7, HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})

	passkeySvc, passkeyStore := testPasskeys(q)
	deps := server.Deps{
		Config:          cfg,
		Sessions:        sessionStore,
		Users:           userSvc,
		Tickets:         ticketSvc,
		Categories:      categorySvc,
		Passkeys:        passkeySvc,
		PasskeyStore:    passkeyStore,
		Groups:          groupSvc,
		Tags:            tagSvc,
		Admin:           adminSvc,
		CustomFields:    customFieldSvc,
		SLAPolicies:     sla.NewService(slastore.New(q), nil),
		Plugins:         plugin.NewRegistry(),
		APIKeyLookup:    apiKeyLookup,
		OAuthClients:    authSt,
		AuthStore:       authSt,
		Registration:    registration.NewService(registrationstore.New(q), userSvc, nil, nil, "https://help.example.com"),
		CannedResponses: cannedResponseSvc,
		Reports:         report.NewService(tStore),
	}
	srv, err := server.New(deps, server.WithAuditStore(auStore), server.WithSetupStore(setupstore.New(q, setupDB)))
	require.NoError(t, err)

	h := &harness{srv: srv}
	cleanup := func() {
		rollback()
		closeDB()
	}
	return h, db.SQL, cleanup
}

func TestSetupStatus_Needed(t *testing.T) {
	h, cleanup := newBareHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodGet, "/api/v1/setup/status", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body struct {
		Needed bool `json:"needed"`
	}
	decodeJSON(t, resp, &body)
	require.True(t, body.Needed)
}

func TestSetupStatus_NotNeeded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodGet, "/api/v1/setup/status", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body struct {
		Needed bool `json:"needed"`
	}
	decodeJSON(t, resp, &body)
	require.False(t, body.Needed)
}

func TestSetup_CreatesAdmin(t *testing.T) {
	h, cleanup := newBareHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
		"email":        "admin@example.com",
		"display_name": "Admin",
		"password":     "correct-horse-battery",
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var u user.User
	decodeJSON(t, resp, &u)
	require.Equal(t, "admin@example.com", u.Email)
	require.Equal(t, user.RoleAdmin, u.Role)
	require.Empty(t, u.PasswordHash) // never expose the hash
}

func TestSetup_BlockedWhenUsersExist(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
		"email":        "another@example.com",
		"display_name": "Another",
		"password":     "password",
	})
	require.Equal(t, http.StatusConflict, resp.StatusCode)
}

func TestSetup_MissingFields(t *testing.T) {
	h, cleanup := newBareHarness(t)
	defer cleanup()

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
		"email": "admin@example.com",
		// missing display_name and password
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

// enrollMFA gives the account an authenticator app in the database, so the user
// ends up with MFAEnabled=true in the DB. It has no session effects: it is the
// state a finished enrolment leaves, without the enrolment flow.
func enrollMFA(t *testing.T, ctx context.Context, db dbgen.DBTX, id uuid.UUID) {
	t.Helper()
	setTOTP(t, ctx, db, id)
}

// setTOTP writes a fresh TOTP secret for the account, enabled, and returns it.
func setTOTP(t *testing.T, ctx context.Context, db dbgen.DBTX, id uuid.UUID) string {
	t.Helper()
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "test", AccountName: "test@test.local"})
	require.NoError(t, err)
	testutil.SetUserTOTP(t, db, harnessAtRestKey(t), id, key.Secret(), true)
	return key.Secret()
}

// freshTOTPCode returns a code for secret that the account has not used yet
// (S-21): the current step, unless the account last accepted that step or a
// later one, in which case the next step. A test that needs a third code in
// one window fails here instead of being given one: restructure the test.
func freshTOTPCode(t *testing.T, h *harness, secret string) string {
	t.Helper()
	var last sql.NullInt64
	var err error
	if h.tx != nil {
		err = h.tx.QueryRowContext(context.Background(),
			`SELECT totp_last_step FROM users WHERE mfa_fp = $1 AND deleted_at IS NULL LIMIT 1`, auth.TOTPFingerprint(secret)).Scan(&last)
	} else {
		err = h.sqlDB.QueryRowContext(context.Background(),
			`SELECT totp_last_step FROM users WHERE mfa_fp = $1 AND deleted_at IS NULL LIMIT 1`, auth.TOTPFingerprint(secret)).Scan(&last)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("reading the last TOTP step: %v", err)
	}
	now := time.Now().Unix() / 30
	step := now
	if last.Valid && last.Int64 >= now {
		step = last.Int64 + 1
	}
	require.LessOrEqual(t, step, now+1, "a third code in one window: the test must be restructured")
	code, err := totp.GenerateCode(secret, time.Unix(step*30, 0))
	require.NoError(t, err)
	return code
}

// ── MFA Enable vs Require ─────────────────────────────────────────────────────

// World B: the setting being off does not excuse a holder. The account holds a
// factor, so the password sign-in asks for it; nothing is owed to enrol.
func TestLocalLogin_MFADisabled_HolderIsStillAskedForTheFactor(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// The account holds a factor while the global MFA setting is disabled.
	enrollMFA(t, ctx, h.dbtx, h.staffID)

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "password",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body map[string]any
	decodeJSON(t, resp, &body)
	require.True(t, body["mfa_needed"].(bool))
	require.False(t, body["mfa_enrollment_needed"].(bool))
}

func TestLocalLogin_MFAOptIn_NotEnrolled_Passes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// Global enabled, but role not in enforced list → opt-in; unenrolled passes.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "password",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body map[string]any
	decodeJSON(t, resp, &body)
	require.False(t, body["mfa_needed"].(bool))
	require.False(t, body["mfa_enrollment_needed"].(bool))
}

func TestLocalLogin_MFARequired_NotEnrolled_DemandsEnrollment(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// Global enabled AND staff role enforced → unenrolled staff must enroll.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, []byte(`["staff","admin"]`)))

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "password",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body map[string]any
	decodeJSON(t, resp, &body)
	require.False(t, body["mfa_needed"].(bool))
	require.True(t, body["mfa_enrollment_needed"].(bool))
}

func TestLocalLogin_MFARequired_RoleNotEnforced_Passes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// Only admin role enforced → staff user is unaffected.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, []byte(`["admin"]`)))

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "password",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body map[string]any
	decodeJSON(t, resp, &body)
	require.False(t, body["mfa_needed"].(bool))
	require.False(t, body["mfa_enrollment_needed"].(bool))
}

func TestLocalLogin_MFAEnrolled_DemandsVerification(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// Global enabled and user enrolled → mfa_needed (verify flow).
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	enrollMFA(t, ctx, h.dbtx, h.staffID)

	resp := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email":    "staff@test.local",
		"password": "password",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body map[string]any
	decodeJSON(t, resp, &body)
	require.True(t, body["mfa_needed"].(bool))
	require.False(t, body["mfa_enrollment_needed"].(bool))
}

// ── Canned responses ─────────────────────────────────────────────────────────

func TestAdminCreateCannedResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/canned-responses", map[string]any{
		"name":       "Greeting",
		"body":       "Hello, thanks for reaching out.",
		"sort_order": 1,
	})
	require.Equal(t, http.StatusCreated, resp.StatusCode)

	var cr cannedresponse.CannedResponse
	decodeJSON(t, resp, &cr)
	require.NotEqual(t, uuid.Nil, cr.ID)
	require.Equal(t, "Greeting", cr.Name)
	require.Equal(t, "Hello, thanks for reaching out.", cr.Body)
	require.Nil(t, cr.CategoryID)
	require.Nil(t, cr.TypeID)
	require.Equal(t, 1, cr.SortOrder)
	require.False(t, cr.CreatedAt.IsZero(), "created_at should be the DB-assigned timestamp, not a zero value")
}

func TestAdminCreateCannedResponse_TypeRequiresCategory(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/canned-responses", map[string]any{
		"name":    "Bad scope",
		"body":    "This should fail.",
		"type_id": uuid.New().String(),
	})
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestAdminListCannedResponses(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for _, name := range []string{"First", "Second"} {
		resp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/canned-responses", map[string]any{
			"name": name,
			"body": "Body for " + name,
		})
		require.Equal(t, http.StatusCreated, resp.StatusCode)
	}

	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/canned-responses", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var crs []cannedresponse.CannedResponse
	decodeJSON(t, resp, &crs)
	require.Len(t, crs, 2)
}

func TestAdminUpdateCannedResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/canned-responses", map[string]any{
		"name": "Original",
		"body": "Original body",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created cannedresponse.CannedResponse
	decodeJSON(t, createResp, &created)

	updateResp := h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/canned-responses/"+created.ID.String(), map[string]any{
		"name":       "Updated",
		"body":       "Updated body",
		"sort_order": 5,
	})
	require.Equal(t, http.StatusOK, updateResp.StatusCode)

	var updated cannedresponse.CannedResponse
	decodeJSON(t, updateResp, &updated)
	require.Equal(t, created.ID, updated.ID)
	require.Equal(t, "Updated", updated.Name)
	require.Equal(t, "Updated body", updated.Body)
	require.Equal(t, 5, updated.SortOrder)
	require.Equal(t, created.CreatedAt, updated.CreatedAt, "created_at must be preserved, not zeroed, across an update")

	// Confirm the change persisted.
	got, err := h.cannedResponses.Get(context.Background(), created.ID)
	require.NoError(t, err)
	require.Equal(t, "Updated", got.Name)
}

// TestAdminUpdateCannedResponse_NotFound guards against a real bug: an UPDATE
// whose WHERE clause matches no row succeeds silently at the SQL level, so
// without an existence check a PATCH to a nonexistent id previously returned
// 200 with a fabricated response body instead of 404.
func TestAdminUpdateCannedResponse_NotFound(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/canned-responses/"+uuid.New().String(), map[string]any{
		"name": "Ghost",
		"body": "Body",
	})
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
}

func TestAdminDeleteCannedResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/canned-responses", map[string]any{
		"name": "To delete",
		"body": "Body",
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var created cannedresponse.CannedResponse
	decodeJSON(t, createResp, &created)

	deleteResp := h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/canned-responses/"+created.ID.String(), nil)
	require.Equal(t, http.StatusNoContent, deleteResp.StatusCode)

	_, err := h.cannedResponses.Get(context.Background(), created.ID)
	require.Error(t, err)
}

func TestCannedResponses_StaffForbidden(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	// The harness API key belongs to a staff user — admin routes should 403.
	resp := h.do(t, http.MethodPost, "/api/v1/admin/canned-responses", map[string]any{
		"name": "Nope",
		"body": "Should not be allowed",
	})
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
}

func TestListTicketCannedResponses_ScopeFiltering(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	// A second category, distinct from the ticket's category.
	otherCat, err := h.categorySvc.CreateCategory(ctx, "Other", "", 2)
	require.NoError(t, err)

	// Global response — should always be available.
	global, err := h.cannedResponses.Create(ctx, "Global", "Global body", nil, nil, 0)
	require.NoError(t, err)

	// Scoped to the ticket's category — should be available.
	matching, err := h.cannedResponses.Create(ctx, "Matching category", "Matching body", &h.catID, nil, 0)
	require.NoError(t, err)

	// Scoped to a different category — should NOT be available.
	_, err = h.cannedResponses.Create(ctx, "Other category", "Other body", &otherCat.ID, nil, 0)
	require.NoError(t, err)

	// Create a ticket in h.catID.
	createResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Scope filter test",
		"description": "Details",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, createResp, &tk)

	resp := h.do(t, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/canned-responses", tk.ID), nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var crs []cannedresponse.CannedResponse
	decodeJSON(t, resp, &crs)
	gotIDs := make(map[uuid.UUID]bool)
	for _, cr := range crs {
		gotIDs[cr.ID] = true
	}
	require.Len(t, crs, 2)
	require.True(t, gotIDs[global.ID])
	require.True(t, gotIDs[matching.ID])
}

// TestListTicketCannedResponses_UserForbidden confirms the reporting user
// (RoleUser) cannot reach the staff/admin-only picker endpoint for a ticket
// that is not theirs. The ticket here is reported by staff, not by this
// user, so requireTicketAccess's visibility gate refuses the request before
// the route's own staff/admin role check is ever reached — 404, not 403;
// see #174.
func TestListTicketCannedResponses_UserForbidden(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "User forbidden test",
		"description": "Details",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, createResp, &tk)

	resp := h.doAsUser(t, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/canned-responses", tk.ID), nil)
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
}

// TestListTicketCannedResponses_UserForbiddenOnOwnTicket pins the role check
// the test above no longer reaches: the picker is staff/admin-only even for
// a reporter who owns the ticket outright, so requireTicketAccess's
// visibility gate passes here and the picker's own role check is what
// refuses the request.
func TestListTicketCannedResponses_UserForbiddenOnOwnTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	createResp := h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "My own ticket",
		"description": "Details",
		"category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var tk ticket.Ticket
	decodeJSON(t, createResp, &tk)

	resp := h.doAsUser(t, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/canned-responses", tk.ID), nil)
	require.Equal(t, http.StatusForbidden, resp.StatusCode,
		"the picker is staff/admin-only even on the reporter's own ticket")
}

// TestListTicketCannedResponses_TypeScopeFiltering covers the category+type
// scope level at the HTTP layer (TestListTicketCannedResponses_ScopeFiltering
// above only covers global vs. category-only).
func TestListTicketCannedResponses_TypeScopeFiltering(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	typeA, err := h.categorySvc.CreateType(ctx, h.catID, "Type A", "", 1)
	require.NoError(t, err)
	typeB, err := h.categorySvc.CreateType(ctx, h.catID, "Type B", "", 2)
	require.NoError(t, err)

	// Scoped to the ticket's category AND type A — should be available for a
	// type-A ticket, excluded for a type-B ticket.
	typeAScoped, err := h.cannedResponses.Create(ctx, "Type A only", "Body", &h.catID, &typeA.ID, 0)
	require.NoError(t, err)

	// Create a ticket in category h.catID, type A.
	createResp := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Type scope filter test",
		"description": "Details",
		"category_id": h.catID.String(),
		"type_id":     typeA.ID.String(),
	})
	require.Equal(t, http.StatusCreated, createResp.StatusCode)
	var tkA ticket.Ticket
	decodeJSON(t, createResp, &tkA)

	respA := h.do(t, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/canned-responses", tkA.ID), nil)
	require.Equal(t, http.StatusOK, respA.StatusCode)
	var crsA []cannedresponse.CannedResponse
	decodeJSON(t, respA, &crsA)
	idsA := make(map[uuid.UUID]bool)
	for _, cr := range crsA {
		idsA[cr.ID] = true
	}
	require.True(t, idsA[typeAScoped.ID], "type-A-scoped response should appear for a type-A ticket")

	// A second ticket in the same category but type B should NOT see it.
	createRespB := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject":     "Type scope filter test B",
		"description": "Details",
		"category_id": h.catID.String(),
		"type_id":     typeB.ID.String(),
	})
	require.Equal(t, http.StatusCreated, createRespB.StatusCode)
	var tkB ticket.Ticket
	decodeJSON(t, createRespB, &tkB)

	respB := h.do(t, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/canned-responses", tkB.ID), nil)
	require.Equal(t, http.StatusOK, respB.StatusCode)
	var crsB []cannedresponse.CannedResponse
	decodeJSON(t, respB, &crsB)
	for _, cr := range crsB {
		require.NotEqual(t, typeAScoped.ID, cr.ID, "type-A-scoped response must not appear for a type-B ticket")
	}
}

// testPasskeys builds the passkey service and store the server needs. A fixed
// https base URL rather than the harness's own: a relying party is bound to an
// origin, and the ceremonies are not exercised here — the handlers that are
// have their own tests.
func testPasskeys(q *dbgen.Queries) (*webauthn.Service, webauthn.Store) {
	svc, err := webauthn.NewService("https://help.test.local", "Go Help Desk")
	if err != nil {
		panic("configuring test passkeys: " + err.Error())
	}
	return svc, webauthnstore.New(q)
}

// passkeyFor is a stored credential for tests that need one to exist. The
// ceremonies are not exercised here; the fields are what the table keeps.
func passkeyFor(userID uuid.UUID, credID string) webauthn.Credential {
	return webauthn.Credential{
		UserID:       userID,
		CredentialID: []byte(credID),
		PublicKey:    []byte("cose-public-key"),
		Transports:   []string{"usb"},
		Name:         "Test key",
	}
}

// lateDispatcher is a Dispatcher assigned after it is handed out, for a
// service whose channel needs the service itself.
type lateDispatcher struct{ notification.Dispatcher }

// sendTimeDispatcher runs the send-time guest-link step synchronously, as the
// outbox worker would, then hands the event to next. With record set, it
// instead only records what was queued — what a request does by itself,
// before any worker has run.
type sendTimeDispatcher struct {
	next    notification.Dispatcher
	prepare func(context.Context, notification.Event) (notification.Event, bool, error)
	record  bool
	queued  []notification.Event
	// outbox, when set, receives every event instead: a test that drives the
	// real outbox and worker end to end.
	outbox notification.Dispatcher
}

func (d *sendTimeDispatcher) Dispatch(ctx context.Context, ev notification.Event) error {
	if d.outbox != nil {
		return d.outbox.Dispatch(ctx, ev)
	}
	if d.record {
		d.queued = append(d.queued, ev)
		return nil
	}
	return notify.NewGuestLinkDispatcher(d.next, d.prepare).Dispatch(ctx, ev)
}
