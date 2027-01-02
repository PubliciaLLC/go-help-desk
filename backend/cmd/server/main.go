package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/gob"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/sessions"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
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
	"github.com/publiciallc/go-help-desk/backend/internal/database/replyindex"
	"github.com/publiciallc/go-help-desk/backend/internal/database/reputationstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/rolefill"
	"github.com/publiciallc/go-help-desk/backend/internal/database/sessionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/setupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/siteiconstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/slastore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/tagstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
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
	"github.com/publiciallc/go-help-desk/backend/internal/domain/passwordreset"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/plugin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/report"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/tag"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
	"github.com/publiciallc/go-help-desk/backend/internal/ui"
	"github.com/publiciallc/go-help-desk/backend/internal/updatecheck"
)

func main() {
	// Before anything else: a command line the binary does not understand must not
	// start a server (see serverArgsProblem).
	if msg := serverArgsProblem(os.Args[1:]); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(2)
	}
	// One subcommand, handled before run() so it never starts a server or a
	// sweep. Everything else is the server, which keeps `docker run <image>`
	// meaning what it has always meant.
	if len(os.Args) > 1 && os.Args[1] == "reset-factors" {
		var email string
		if len(os.Args) > 2 {
			email = os.Args[2]
		}
		if err := resetFactors(context.Background(), email); err != nil {
			slog.Error("reset-factors", "error", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "prepare-reply-search" {
		// Interruptible: the fill and the build resume where they stopped.
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		code := prepareReplySearchCommand(ctx, os.Args[2:], os.Stdout)
		stop()
		os.Exit(code)
	}
	if len(os.Args) > 1 && slices.Contains(secretsSubcommands, os.Args[1]) {
		// Operator commands on the secrets at rest: one run, then exit, so a
		// refused or failed change never starts a server (see secrets.go).
		if err := secretsCommand(context.Background(), os.Args[1], os.Args[2:], processIO()); err != nil {
			slog.Error(os.Args[1], "error", err)
			os.Exit(secretsExitCode(err))
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "email-twins" {
		// It never migrates: it runs on the new image against the old database,
		// before the upgrade. With no argument it only lists, and exit 1 means an
		// upgrade would be refused; rename and retire change one named account
		// each, as a dry run unless --confirm is given.
		exit, err := emailTwinsCommand(context.Background(), os.Args[2:], os.Stdout)
		if err != nil {
			slog.Error("email-twins", "error", err)
			os.Exit(2)
		}
		os.Exit(exit)
	}
	if len(os.Args) > 1 && os.Args[1] == "saml-signing-off" {
		if err := samlSigningOff(context.Background(), os.Stdout); err != nil {
			slog.Error("saml-signing-off", "error", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "unlock" {
		var email string
		if len(os.Args) > 2 {
			email = os.Args[2]
		}
		if err := unlock(context.Background(), email, os.Stdout); err != nil {
			slog.Error("unlock", "error", err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		// Not log.Fatalf. run() installs a slog JSON handler as the default,
		// which also routes the stdlib log package — and Go's stdlib-log
		// bridge emits at INFO. A container that refuses to start was
		// therefore reporting the reason at level INFO, where log-based
		// alerting does not look for it.
		//
		// slog.Error works on both sides of that setup: before run() has
		// configured a handler it writes text to stderr, afterwards JSON to
		// stdout. Either way the level is right.
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

// slaSweepInterval is how often the breach sweep runs. Policy targets are
// integer minutes (response_target_min / resolution_target_min), and the
// sweep stamps the time a breach was DETECTED rather than the deadline
// instant, so this interval is exactly the stamp's worst-case error. One
// minute keeps that error at the same granularity as the targets themselves:
// 30s would double the query load for sub-minute precision no target can
// express, and 5m would let a 15-minute critical response target report a
// breach up to 33% late. Not configurable — DESIGN.md names no setting for
// it, and the candidate query's own age prefilter keeps the load bounded
// regardless of interval.
const slaSweepInterval = time.Minute

// runSLASweepTick runs one breach-sweep pass if and only if enabled(ctx)
// reports the SLA feature on — read fresh on every call, not decided once at
// boot, per gatedSLA's doc comment in sla_wiring.go. ran reports whether
// sweep was actually invoked, so a disabled tick can be told apart from an
// enabled tick that swept zero candidates.
//
// Extracted out of the goroutine in run() so this gating is unit-testable
// (see sla_wiring_test.go) without booting a database or an HTTP server:
// enabled and sweep are both narrow function values, not the concrete
// admin.Service / sla.Service types.
func runSLASweepTick(
	ctx context.Context,
	enabled func(ctx context.Context) bool,
	sweep func(ctx context.Context, now time.Time) (sla.SweepResult, error),
	now time.Time,
) (ran bool, res sla.SweepResult, err error) {
	if !enabled(ctx) {
		return false, sla.SweepResult{}, nil
	}
	res, err = sweep(ctx, now)
	return true, res, err
}

// schedulerContext is the context every scheduled job runs under: ctx, made
// cancellable, and stamped once with the door "system" so the audit entries the
// jobs write say so. ctx itself is not stamped: a write that nobody gave a door
// to stays NULL in the trail and is never mistaken for the scheduler's.
func schedulerContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithCancel(audit.WithProvenance(ctx, audit.Provenance{Via: audit.ViaSystem}))
}

// autoCloseBatch is the page size for the auto-close sweep. Resolved tickets
// past the reopen window flip to Closed on each tick.
const autoCloseBatch = 500

// autoCloseTick closes one page of Resolved tickets past the reopen window. The
// window is read here, every tick, never cached: it is "as configured at the
// time the sweep runs". When it cannot be read nothing is closed, because Closed
// is terminal and a guess could close tickets still inside the window.
func autoCloseTick(
	ctx context.Context,
	log *slog.Logger,
	window func(ctx context.Context) (int, error),
	autoClose func(ctx context.Context, reopenWindowDays, limit int) (int, error),
) {
	days, err := window(ctx)
	if err != nil {
		log.WarnContext(ctx, "reading the reopen window failed; skipping this auto-close tick", "error", err)
		return
	}
	n, err := autoClose(ctx, days, autoCloseBatch)
	if err != nil {
		log.WarnContext(ctx, "auto-closing resolved tickets failed", "closed", n, "error", err)
	}
	if n > 0 {
		log.InfoContext(ctx, "auto-closed resolved tickets", "count", n, "reopen_window_days", days)
	}
}

// secretsKey derives the at-rest key from SESSION_SECRET. It touches no
// database, so run calls it before the migrations: a secret too short for the
// key stops the start with the schema untouched.
func secretsKey(cfg *config.Config) (*atrest.Key, error) {
	key, err := atrest.DeriveKey(cfg.SessionSecret)
	if err != nil {
		return nil, fmt.Errorf("deriving secrets key: %w", err)
	}
	return key, nil
}

func run(ctx context.Context) error {
	// ── Config ────────────────────────────────────────────────────────────────
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// ── Logger ────────────────────────────────────────────────────────────────
	var logLevel slog.Level
	if err := logLevel.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		// Before SetDefault below, so this goes to slog's default handler
		// (text, stderr) — which is fine, and keeps the level honest.
		slog.Warn("invalid LOG_LEVEL, defaulting to info", "value", cfg.LogLevel)
		logLevel = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel})))

	// APP_ENV is set but has no effect; the message helps developers understand that.
	_, appEnvSet := os.LookupEnv("APP_ENV")
	if msg, shouldLog := appEnvNotice(appEnvSet); shouldLog {
		slog.Info(msg)
	}

	// Uploads are refused (503) while this directory cannot be written or its
	// disk is almost full, and the admin panel says so; everything else runs. The check repeats on
	// every upload, so fixing it needs no restart.
	if err := server.CheckAttachmentDir(cfg.AttachmentDir); err != nil {
		slog.Warn("attachment uploads are disabled until ATTACHMENT_DIR is fixed",
			"dir", cfg.AttachmentDir, "error", err)
	}

	// A copied .env.example starts cleanly and is entirely forgeable: the
	// example SESSION_SECRET is 47 characters, so the 32-character minimum
	// does not catch it. Refusing to boot would be hostile to anyone kicking
	// the tyres, so this is loud instead — at ERROR, repeated, and surfaced to
	// administrators in the UI via /api/v1/admin/security-warnings.
	emitInsecureWarning(slog.Default(), cfg.InsecureSecrets())

	// ── Secrets key ───────────────────────────────────────────────────────────
	// After the logger, so a refusal is a JSON ERROR line like every other
	// fatal start, and before the database is touched: a SESSION_SECRET too
	// short for the key stops the start with the schema as it was.
	atKey, err := secretsKey(cfg)
	if err != nil {
		return err
	}

	// ── Database ─────────────────────────────────────────────────────────────
	// Run migrations before opening the pool so the schema is always current.
	migrated, err := database.MigrateNotify(ctx, database.MigrateURL(cfg.DatabaseURL), func(m database.Migration) {
		slog.Info(fmt.Sprintf("migrating the database from %d to %d; this can take minutes, do not stop the server", m.From, m.To),
			"from", m.From, "to", m.To)
	})
	if err != nil {
		return fmt.Errorf("running migrations: %w", err)
	}
	slog.Info(migrated.String(), "from", migrated.From, "to", migrated.To)

	// ── Secrets at rest ────────────────────────────────────────────────────────
	// Before any store or worker. Until the stored secrets open under this key,
	// the port answers the maintenance page and nothing else starts (see
	// secretsgate.go). Then the application pool is open on them.
	gate, err := openSecrets(ctx, cfg, atKey, gateOpts{poll: keyPollEvery, remind: keyRemindEvery, log: slog.Default()})
	if err != nil {
		if errors.Is(err, errStoppedWaiting) {
			return nil
		}
		return err
	}
	pool := gate.pool
	defer pool.Close()
	door := gate.front
	atRep := gate.rep

	sqlDB, q, err := openDatabase(ctx, cfg, gate)
	if err != nil {
		return err
	}

	svc, err := buildServices(ctx, cfg, atKey, atRep, sqlDB, q)
	if err != nil {
		return err
	}
	defer svc.closeLookups()

	stopSweep, workerDone, err := startWorkers(ctx, cfg, svc)
	if err != nil {
		return err
	}
	defer stopSweep()
	srv, mux := svc.srv, svc.mux

	// ── Listener ──────────────────────────────────────────────────────────────
	// A start that waited in maintenance keeps the listener it opened then and
	// hands it the application. Any other start listens now.
	if door == nil {
		door, err = listenFront(cfg.HTTPPort, mux)
		if err != nil {
			return err
		}
	} else {
		door.sw.Set(mux)
	}

	// ── Graceful shutdown ─────────────────────────────────────────────────────
	shutdownDone := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		shutdownDone <- stopServing(shutdownCtx, door.srv, workerDone)
	}()

	// The origin guard locks out an install whose BASE_URL is not the address
	// people type, and nothing in the application can fix that, so the log says
	// what it accepts (DESIGN: API hardening -> One request policy).
	emitOriginLine(slog.Default(), srv.AcceptedOrigin(), cfg.BaseURL)

	slog.Info("go-help-desk listening", "port", cfg.HTTPPort)
	if err := <-door.errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}

	return <-shutdownDone
}

// services is what buildServices makes and the rest of run uses.
type services struct {
	adminSvc        *admin.Service
	auStore         *auditstore.Store
	closeLookups    func()
	connectionSvc   *connection.Service
	dispatcher      *notify.OutboxDispatcher
	emailDisp       *notify.EmailDispatcher
	groupSvc        *group.Service
	mailConfig      func(context.Context) (admin.EffectiveEmail, error)
	mux             *http.ServeMux
	outboxStore     *outboxstore.Store
	rateLimitStore  *ratelimitstore.Store
	regStore        *registrationstore.Store
	registrationSvc *registration.Service
	sessionStore    *sessionstore.Store
	slaSweeper      *sla.Service
	sqlDB           *sql.DB
	srv             *server.Server
	tStore          *ticketstore.Store
	ticketSvc       *ticket.Service
	userSvc         *user.Service
	webhookDisp     *notify.WebhookDispatcher
	// outboxWorker is set by startWorkers. The dispatchers that wake it are
	// built before it exists.
	outboxWorker *notify.Worker
}

// openDatabase wraps the pool the secrets gate opened, says what the gate found,
// and puts the JWT signing key, which is stored in the database, into cfg.
func openDatabase(ctx context.Context, cfg *config.Config, gate *secretsGate) (*sql.DB, *dbgen.Queries, error) {
	atRep := gate.rep

	// sqlc requires a database/sql-compatible interface; wrap the pgxpool.
	sqlDB := stdlib.OpenDBFromPool(gate.pool)
	q := dbgen.New(sqlDB)
	if atRep.Created {
		slog.Info("secrets at rest: key check written", "key_id", atRep.KeyID)
	}
	if atRep.Rekeyed {
		slog.Warn("stored secrets key changed; no stored secrets were affected", "key_id", atRep.KeyID)
	}
	if atRep.Sealed > 0 {
		slog.Info("secrets at rest: stored secrets sealed", "count", atRep.Sealed)
	}
	if len(atRep.Unreadable) > 0 {
		slog.Warn("secrets at rest: stored secrets cannot be read and read as unset",
			"count", len(atRep.Unreadable), "locations", atRep.Unreadable)
	}

	// ── JWT Secret ─────────────────────────────────────────────────────────────
	// Resolve the JWT signing key. If cfg.JWTSecret is 32+ bytes, use it as-is.
	// Otherwise, generate a random 32-byte key, store it in the database
	// (insert-if-absent), and use that. After resolution, cfg.JWTSecret holds
	// the effective key.
	secretStore := database.NewSecretStore(q)
	jwtSecret, source, discarded, err := resolveJWTSecret(ctx, cfg.JWTSecret, secretStore, rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("resolving jwt signing key: %w", err)
	}
	if discarded {
		slog.Warn("JWT_SECRET is an example value from the repository and was ignored; using a generated key instead")
	}
	cfg.JWTSecret = jwtSecret
	if source == "database" {
		slog.Info("jwt signing key: using generated key stored in the database (JWT_SECRET unset or under 32 bytes)")
	}
	return sqlDB, q, nil
}

// buildServices makes the stores, the domain services, the HTTP server and its
// mux. Nothing it makes is running yet. The caller calls closeLookups.
func buildServices(ctx context.Context, cfg *config.Config, atKey *atrest.Key, atRep atreststore.Report,
	sqlDB *sql.DB, q *dbgen.Queries) (built *services, err error) {
	svc := &services{}

	// ── Stores ────────────────────────────────────────────────────────────────
	uStore := userstore.NewWithDB(q, sqlDB).WithKey(atKey)
	tStore := ticketstore.NewWithDB(q, sqlDB)
	cStore := categorystore.NewWithDB(q, sqlDB)
	gStore := groupstore.NewWithDB(q, sqlDB)
	aStore := adminstore.NewWithDB(q, sqlDB).WithKey(atKey)
	auStore := auditstore.New(q)
	slStore := slastore.New(q)
	authStore := authstore.NewWithDB(q, sqlDB).WithKey(atKey)
	cfStore := customfieldstore.New(q, sqlDB)
	regStore := registrationstore.New(q)
	crStore := cannedresponsestore.New(q)
	repStore := reputationstore.New(q)
	rateLimitStore := ratelimitstore.New(q)

	// ── Domain services ───────────────────────────────────────────────────────
	tagStore := tagstore.New(q)

	// adminSvc supplies the deadline after which an old password hash is
	// refused at sign-in (#453).
	adminSvc := admin.NewService(aStore)
	userSvc := user.NewService(uStore, auth.KeyCeiling, user.WithAuditStore(auStore), user.WithPasswordExpiry(adminSvc))
	categorySvc := category.NewService(cStore)
	groupSvc := group.NewService(gStore)
	tagSvc := tag.NewService(tagStore)

	// Say so when attachments are not being scanned.
	//
	// An unset address is a supported configuration and not an error, so this
	// is a warning rather than a refusal to boot. It is here because the
	// alternative is silence: Docker Compose used to hardcode the address, so
	// an operator who upgrades past the change that made the scanner opt-in
	// (#297) has scanning switched off by a file they never edited, on an
	// instance where it had been running. Nothing else tells them — the admin
	// panel reports it, but only to somebody who goes and looks.
	//
	// Emitted here rather than beside the secrets warning above, which is
	// where it used to be, because up there the only address available is the
	// environment's. The saved setting takes precedence over it, so a warning
	// that only read the environment told an instance scanning through the
	// setting that its uploads were accepted unchecked — false, at every boot.
	// A warning that cries wolf about malware is worse than none, because the
	// next real one gets ignored. Found by the pre-merge gate on #303.
	//
	// The same shape as the secrets warning: what is true, what it costs, and
	// what to do about it.
	emitScanWarning(slog.Default(), cfg.ClamAVAddr, adminSvc.AttachmentScanAddress(ctx))
	customFieldSvc := customfield.NewService(cfStore)
	cannedResponseSvc := cannedresponse.NewService(crStore)

	// slaPolicySvc is always created so the admin blade can manage policies
	// regardless of whether SLA enforcement is active.
	slaPolicySvc := sla.NewService(slStore, nil)

	// slaSvc is always wired into the ticket service now — never nil. What
	// used to gate it (cfg.SLAEnabled, decided once here at boot) and what
	// actually governs the feature (adminSvc.SLAEnabled, the Settings-page
	// toggle DESIGN.md documents as the real switch) used to be two
	// independent gates: an admin turning the UI toggle on, with the env var
	// at its default of false, attached no records and ran no sweep until the
	// process was restarted. gatedSLA closes that gap by checking the DB
	// setting live, on every call, so main.go no longer decides this at all.
	// See gatedSLA's doc comment in sla_wiring.go.
	//
	// loggingSLA still wraps the outside, so a real failure from the inner
	// sla.Service (as opposed to gatedSLA's own no-op when the feature is
	// off) is still reported — the ticket service treats these as non-fatal
	// and drops them, and domain code does not log, so without this wrapper
	// they would vanish entirely.
	slaSvc := ticket.SLAService(newLoggingSLA(newGatedSLA(sla.NewService(slStore, nil), adminSvc, slog.Default()), slog.Default()))

	// SLA_ENABLED is a startup-time convenience only: DESIGN.md documents it
	// as a way to pre-enable the feature so a fresh instance works from first
	// boot, without an admin needing to find the Settings toggle first. It
	// only ever turns the DB setting ON; it never turns it off, so it can
	// never override an admin's own choice to enable the feature via the UI
	// (or, for that matter, a previous run's pre-enable) with an unset or
	// false env var on a later boot.
	if cfg.SLAEnabled {
		if err := adminSvc.SetBool(ctx, admin.KeySLAEnabled, true); err != nil {
			return nil, fmt.Errorf("pre-enabling SLA tracking: %w", err)
		}
	}

	// ── Notifications ─────────────────────────────────────────────────────────
	// Outgoing mail reads its configuration on every send (#872): the
	// environment when it sets SMTP, else the settings saved on the screen, and
	// the Send email switch. Nothing is cached here.
	mailConfig := adminSvc.EffectiveEmailSource(server.SMTPEnv(cfg))
	emailDisp, err := notify.NewEmailDispatcher(cfg, mailConfig)
	if err != nil {
		return nil, fmt.Errorf("initialising email dispatcher: %w", err)
	}
	// The admin's edited templates (#158), read at send time. One primary-key
	// lookup per mail and no cache, so several replicas agree. A template that
	// no longer validates after an upgrade is named here and never blocks
	// startup: the mail that uses it fails visibly, and one click reverts it.
	emailTemplates := emailtemplatestore.NewWithDB(sqlDB)
	emailDisp.WithTemplates(emailTemplates, adminSvc)
	notify.WarnBrokenTemplates(ctx, emailTemplates, slog.Default())
	// Said once at startup so "why did nobody get an email" has an answer in
	// the log (#456). Half a configuration is a warning, not a quiet off.
	if eff, err := mailConfig(ctx); err != nil {
		slog.Warn("outgoing email settings could not be read at start", "error", err)
	} else if msg, warn := emailStartLine(cfg, eff); warn {
		slog.Warn(msg)
	} else {
		slog.Info(msg)
	}
	// Requests queue notifications in the outbox and return; outboxWorker,
	// started once the server exists, sends them (#164). The worker needs the
	// server for the send-time guest-link step, and the ticket service needs a
	// dispatcher before the server can be built, hence the late assignment.
	outboxStore := outboxstore.NewWithDB(sqlDB)
	// Each subscribed hook gets its own queued, retried delivery (#448); the
	// worker below sends them.
	webhookDisp := notify.NewWebhookDispatcher(authStore, notify.WebhookQueue{
		Outbox: outboxStore, Hooks: authStore, History: authStore,
		Wake: func() {
			if svc.outboxWorker != nil {
				svc.outboxWorker.Wake()
			}
		},
	}, cfg.BaseURL, slog.Default())
	dispatcher := notify.NewOutboxDispatcher(outboxStore, outboxChannels(), func() {
		if svc.outboxWorker != nil {
			svc.outboxWorker.Wake()
		}
	})

	// ── Registration service ──────────────────────────────────────────────────
	// Verification email goes through the outbox too (#348): signup does the
	// same work for a new address and a taken one, and sending is decided off
	// the request.
	registrationSvc := registration.NewService(regStore, userSvc, emailDisp, dispatcher, cfg.BaseURL)

	// ── Password reset (#451) ─────────────────────────────────────────────────
	// "Forgot password" queues its request on the same outbox channel as signup
	// verification; the send-time step is the server's (SendPasswordReset), wired
	// below once it exists. The link's host is BASE_URL, never the request's.
	passwordResetSvc := passwordreset.NewService(passwordresetstore.NewWithDB(q, sqlDB), userSvc, emailDisp, dispatcher, auStore,
		adminSvc.ReadSAMLEnabled, cfg.BaseURL, slog.Default())

	// ── Plugin registry ───────────────────────────────────────────────────────
	pluginRegistry := plugin.NewRegistry()

	// ── Ticket service ────────────────────────────────────────────────────────
	// txRunner groups each composite ticket write — the ticket row, its status
	// history, its audit entry — into a single transaction, and writes the
	// outbox rows for the change's event in that same transaction (#506). The
	// staff fan-out (#441) happens in the worker, on the change's email row
	// (see outboxSenders below), not on the request.
	txRunner := txrunner.New(sqlDB, outboxChannels(), func() {
		if svc.outboxWorker != nil {
			svc.outboxWorker.Wake()
		}
	})
	lookups, closeLookups, err := openTicketLookups(ctx, cfg.DatabaseURL, atKey)
	if err != nil {
		return nil, err
	}
	defer func() {
		// run closes them once it has the services; a failed build closes them here.
		if built == nil {
			closeLookups()
		}
	}()
	// The dispatcher is for what is not a change to a ticket: the guest's link
	// resend.
	ticketSvc := ticket.NewService(tStore, tStore, dispatcher, auStore, txRunner, slaSvc)
	// The SLA sweep stamps what it finds and raises its event in one
	// transaction through the same runner (#670), so it is built here, after
	// txRunner. The policy service above never sweeps.
	slaSweeper := sla.NewService(slStore, txRunner)
	// The SLA re-match a priority change makes is gated on the same live
	// toggle as AttachPolicy (#443). It is read inside the ticket's transaction,
	// so it comes from the lookups.
	ticketSvc.SetSLAEnabled(slaToggle(lookups.Admin, slog.Default()))
	// The ticket service needs the dispatcher and the dispatcher's redelivery
	// needs the ticket service: this closes the loop.
	webhookDisp.SetSource(server.NewWebhookEventSource(ticketSvc))
	if err := ticketSvc.LoadSystemStatuses(ctx); err != nil {
		return nil, fmt.Errorf("loading system statuses: %w", err)
	}

	// ── Auth helpers ──────────────────────────────────────────────────────────
	// Session cookies carry SessionData as gob, so the concrete type must be
	// registered before any session is written or read. Done here, in the
	// wiring, rather than in a package init() — CLAUDE.md forbids init() with
	// side effects, and a global registry mutated at import time is exactly
	// the kind of action-at-a-distance that rule exists to prevent.
	gob.Register(auth.SessionData{})
	// Two derived keys, not one raw secret: the second encrypts the cookie, so
	// session contents are no longer readable by whoever holds it.
	sessionHashKey, sessionBlockKey, err := auth.DeriveSessionKeys(cfg.SessionSecret)
	if err != nil {
		return nil, fmt.Errorf("deriving session keys: %w", err)
	}
	// Server-side sessions, not a cookie store. The cookie carries an opaque
	// id and the state lives in Postgres, which is what lets a session be
	// revoked: disable, role change, MFA reset and logout all become a DELETE
	// that takes effect on the next request, rather than waiting out the
	// cookie's lifetime.
	//
	// Seven days rather than thirty. Revocation is the real fix, but a shorter
	// absolute lifetime bounds the case nobody noticed. There is no idle
	// timeout: refreshing it would mean re-saving on every request.
	sessionStore := sessionstore.New(q, sessionHashKey, sessionBlockKey, &sessions.Options{
		Path:     "/",
		MaxAge:   int(auth.SessionLifetime.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   auth.SecureCookies(cfg.BaseURL),
	}).WithDB(sqlDB)

	apiKeyLookup := server.APIKeyLookup(authStore, userSvc)

	// ── HTTP server ───────────────────────────────────────────────────────────
	// Passkeys. The relying party is derived from BASE_URL: a credential is
	// bound to its origin, so that setting decides whether passkey
	// authentication works at all rather than only how links are built. An
	// unusable value turns passkeys off with a warning instead of stopping
	// startup (#494); see configurePasskeys.
	passkeyStore := webauthnstore.NewWithDB(q, sqlDB)
	passkeySvc, passkeyReason := configurePasskeys(cfg.BaseURL, adminSvc.SiteName(ctx), slog.Default())

	// MCP connections. The issuer is BASE_URL's origin with its default
	// port dropped (server.Issuer, not canonicalOrigin); "" when BASE_URL cannot
	// be an issuer, in which case connections stay off whatever the setting says.
	issuer, _ := server.Issuer(cfg.BaseURL)
	connectionSvc := connection.NewService(connectionstore.New(q), connectionstore.NewRunner(sqlDB),
		connection.Config{Issuer: issuer}, time.Now)

	srv, err := server.New(
		server.Deps{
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
			Plugins:         pluginRegistry,
			APIKeyLookup:    apiKeyLookup,
			OAuthClients:    authStore,
			AuthStore:       authStore,
			Registration:    registrationSvc,
			CannedResponses: cannedResponseSvc,
			Reports:         report.NewService(tStore),
		},
		// The verdict cache. The provider and the API key are not passed:
		// both are settings an operator can change while this process runs,
		// so they are read per request. The Budget that holds the counters is
		// built inside New and lives as long as the server, which is the half
		// that must not be per request.
		server.WithReputationLookup(repStore),
		server.WithAuditStore(auStore),
		server.WithRateLimitStore(rateLimitStore),
		server.WithTicketLookups(lookups),
		server.WithPasskeysUnavailable(passkeyReason),
		server.WithEmailHealth(outboxStore),
		server.WithEmailTemplates(emailTemplates, emailDisp),
		server.WithSiteIcons(siteiconstore.NewWithDB(sqlDB)),
		server.WithWebhookRedeliverer(webhookDisp),
		server.WithPasswordReset(passwordResetSvc),
		server.WithSetupStore(setupstore.New(q, sqlDB)),
		server.WithConnections(connectionSvc),
	)
	if err != nil {
		return nil, fmt.Errorf("building server: %w", err)
	}

	// What the start found about the stored secrets, for the security warnings.
	srv.SetSecretsAtRest(atRep)

	srv.InitSAML(ctx)
	if err := srv.InitOIDC(ctx); err != nil {
		slog.Warn("OIDC initialization failed at startup", "error", err)
	}

	// ── MCP server (mounted under /mcp) ───────────────────────────────────────
	// srv supplies the doors (create, reply, follow-up, list, view): the tools
	// call the functions REST's handlers call, so MCP applies the same rules as the
	// REST API rather than a second copy of them. The prefix, on-behalf and
	// routing arguments are the doors' now and are not passed.
	mcpSrv := mcp.New(ticketSvc, srv, categorySvc).
		WithCustomFields(customFieldSvc)

	// Wrapped, never bare: Handler() authenticates nothing on its own, and the
	// root mux sits outside srv's middleware chain. Mounted directly, every MCP
	// tool was reachable with no credentials.
	mcpHandler := srv.ProtectMCP(mcpSrv.Handler())
	// NewRootMux holds the paths (/mcp and /mcp/, /api/, /health, the OAuth and
	// discovery endpoints, the SPA); the tests build the same mux.
	mux := server.NewRootMux(srv, mcpHandler, server.NewSPAHandler(ui.FS(), srv.ShellHead, cfg.BaseURL))

	*svc = services{
		adminSvc:        adminSvc,
		auStore:         auStore,
		closeLookups:    closeLookups,
		connectionSvc:   connectionSvc,
		dispatcher:      dispatcher,
		emailDisp:       emailDisp,
		groupSvc:        groupSvc,
		mailConfig:      mailConfig,
		mux:             mux,
		outboxStore:     outboxStore,
		rateLimitStore:  rateLimitStore,
		regStore:        regStore,
		registrationSvc: registrationSvc,
		sessionStore:    sessionStore,
		slaSweeper:      slaSweeper,
		sqlDB:           sqlDB,
		srv:             srv,
		tStore:          tStore,
		ticketSvc:       ticketSvc,
		userSvc:         userSvc,
		webhookDisp:     webhookDisp,
	}
	return svc, nil
}

// startWorkers starts the background jobs, all on the scheduler's context. The
// caller calls stopSweep; workerDone closes when the outbox worker has stopped.
func startWorkers(ctx context.Context, cfg *config.Config, svc *services) (stopSweep context.CancelFunc, workerDone chan struct{}, err error) {
	adminSvc := svc.adminSvc
	auStore := svc.auStore
	connectionSvc := svc.connectionSvc
	dispatcher := svc.dispatcher
	emailDisp := svc.emailDisp
	groupSvc := svc.groupSvc
	mailConfig := svc.mailConfig
	outboxStore := svc.outboxStore
	rateLimitStore := svc.rateLimitStore
	regStore := svc.regStore
	registrationSvc := svc.registrationSvc
	sessionStore := svc.sessionStore
	slaSweeper := svc.slaSweeper
	sqlDB := svc.sqlDB
	srv := svc.srv
	tStore := svc.tStore
	ticketSvc := svc.ticketSvc
	userSvc := svc.userSvc
	webhookDisp := svc.webhookDisp
	var outboxWorker *notify.Worker

	// Expired rows stop authenticating the moment they expire — GetSession
	// filters on expires_at — so this is housekeeping, not a security control.
	// Without it the table grows by one row per login forever, and the OIDC
	// login redirect writes a row per cookieless hit before anyone has
	// authenticated at all.
	sweepCtx, stopSweep := schedulerContext(ctx)

	// The outbox worker. Only the email channel carries guest links, so only
	// it gets the send-time step that creates them. Rows still queued at
	// shutdown stay queued and are sent after the next start.
	outboxSenders := outboxSenderMap(
		// A staff row gets its address here, at send time (#441).
		// A change's row is split here, first, into the requester's mail and
		// one mail per staff member (#506); every other row goes on to be sent.
		notify.NewChangeSplitter(
			emailChannel(mailConfig, emailDisp, userSvc, srv, srv.PrepareGuestLink, srv.PrepareCCMail),
			outboxStore, func() { outboxWorker.Wake() },
			userSvc, groupSvc, tStore, adminSvc.StaffEmailOverrides, slog.Default()),
		webhookDisp,
		verificationChannel(mailConfig, registrationSvc.SendVerification, srv.SendPasswordReset,
			notify.AccountCreatedStep(userSvc, emailDisp.SendAccountCreatedEmail)),
		slaRetry{admin: adminSvc, ensure: ticketSvc.EnsureSLARecord},
	)
	if err := checkOutboxWiring(dispatcher.Channels(), outboxSenders); err != nil {
		stopSweep()
		return nil, nil, fmt.Errorf("wiring the notification outbox: %w", err)
	}
	outboxWorker = notify.NewWorker(outboxStore, outboxSenders, slog.Default())
	svc.outboxWorker = outboxWorker
	workerDone = make(chan struct{})
	go func() {
		defer close(workerDone)
		outboxWorker.Run(sweepCtx)
	}()
	// The opt-in weekly release check (#170). Does nothing, and makes no
	// request, unless an administrator turned update_check_enabled on.
	go updatecheck.New(adminSvc, slog.Default()).Run(sweepCtx)
	// Fills the search column of the replies that existed before migration 000062
	// and builds its indexes, in the background, so an upgrade of a large
	// database does not hold up the first request. Returns once reply search is
	// ready, which on a database that is already prepared is at once. Until then
	// searches skip replies and the page says so.
	go replyindex.New(sqlDB, slog.Default()).Run(sweepCtx)
	// Stamps the role of every audit entry written before migration 000098, in
	// batches, so the upgrade itself is instant. Normal start only: a process in
	// maintenance (its secrets waiting for rotate-secrets) never gets here.
	go rolefill.New(sqlDB, slog.Default()).Run(sweepCtx)
	go tick(sweepCtx, time.Hour, func() {
		// SAML's metadata refresh, then OIDC's retry
		// while its provider is not loaded. Each bounded by its fetch
		// timeout.
		srv.RefreshSSO(sweepCtx)
		// A closed ticket collects a guest token per mail sent on it
		// and nothing else deletes the expired ones (#625).
		if n, err := ticketSvc.SweepExpiredGuestTokens(sweepCtx); err != nil {
			slog.WarnContext(sweepCtx, "sweeping expired guest tokens failed", "error", err)
		} else if n > 0 {
			slog.InfoContext(sweepCtx, "swept expired guest tokens", "count", n)
		}
		sweepIdempotencyKeys(sweepCtx, slog.Default(), ticketSvc.SweepExpiredIdempotencyKeys)
		if n, err := regStore.DeleteExpired(sweepCtx); err != nil {
			slog.WarnContext(sweepCtx, "sweeping expired pending registrations failed", "error", err)
		} else if n > 0 {
			slog.InfoContext(sweepCtx, "swept expired pending registrations", "count", n)
		}
	})

	// Breach stamps are facts about time passing, so like session expiry they
	// cannot be computed on read: a ticket nobody touches still breaches.
	// See DESIGN.md → SLA Tracking → Breach Evaluation.
	//
	// Always started — never gated on cfg.SLAEnabled — because whether the
	// sweep actually does anything on a given tick is decided live, inside
	// runSLASweepTick, by the same admin Settings toggle everything else SLA
	// now reads (see slaSvc's wiring above). Gating the goroutine itself on
	// the env var was the other half of the two-disconnected-gates bug: an
	// admin enabling SLA tracking only through the Settings UI got a sweep
	// that never ran until the process was restarted with SLA_ENABLED=true.
	go tick(sweepCtx, slaSweepInterval, func() {
		ran, res, err := runSLASweepTick(sweepCtx,
			func(ctx context.Context) bool {
				enabled, err := adminSvc.SLAEnabled(ctx)
				if err != nil {
					// Fail safe: skip this tick rather than sweep
					// against a setting read that just failed, but
					// log it — see admin.Service.SLAEnabled and #216.
					slog.WarnContext(ctx, "reading SLA enabled setting failed; skipping this sweep tick", "error", err)
					return false
				}
				return enabled
			},
			func(ctx context.Context, now time.Time) (sla.SweepResult, error) {
				// sla_alerts_enabled is read per tick; a failed read
				// skips the tick (sweepSLA) rather than stamp silently.
				return sweepSLA(ctx, adminSvc.SLAAlertsEnabled,
					func(ctx context.Context, now time.Time, announce bool) (sla.SweepResult, error) {
						return slaSweeper.SweepBreaches(ctx, tStore, now, announce)
					}, now)
			}, time.Now())
		if !ran {
			return
		}
		if err != nil {
			// Partial failures are joined; res is still meaningful.
			slog.WarnContext(sweepCtx, "sweeping SLA crossings failed", "error", err,
				"evaluated", res.Evaluated, "stamped", res.Stamped,
				"announced", res.Announced, "stale", res.Stale)
		}
		logSLASweep(sweepCtx, slog.Default(), res)
	})

	// Resolved tickets past the reopen window flip to Closed here, not on read:
	// DESIGN.md → Ticket Lifecycle → Auto-close scheduling. Five minutes because
	// the window is denominated in days; the interval is not a setting.
	go tick(sweepCtx, 5*time.Minute, func() {
		autoCloseTick(sweepCtx, slog.Default(), adminSvc.ReopenWindowDays, ticketSvc.AutoClose)
	})

	// Rate-limit counters whose window has ended (#621). A key used again is
	// replaced in place, so this only removes the ones nobody came back to, which
	// for an address typed into the sign-in form is most of them. Every five
	// minutes and not hourly: most windows are an hour or less, and the rows that
	// matter for size are the one-minute sign-in ones.
	go tick(sweepCtx, 5*time.Minute, func() {
		n, err := rateLimitStore.DeleteExpired(sweepCtx, time.Now())
		if err != nil {
			slog.WarnContext(sweepCtx, "sweeping expired rate limit counters failed", "removed", n, "error", err)
		}
	})

	// Expired sessions. Every five minutes for the same reason: a sign-in that was
	// started and left is a row with ten minutes to live, and anyone can make one.
	go tick(sweepCtx, 5*time.Minute, func() {
		n, err := sessionStore.DeleteExpired(sweepCtx)
		if err != nil {
			slog.WarnContext(sweepCtx, "sweeping expired sessions failed", "removed", n, "error", err)
		} else if n > 0 {
			slog.InfoContext(sweepCtx, "swept expired sessions", "count", n)
		}
	})

	// Expired MCP connection rows: requests, tokens, connections, clients. Its
	// own goroutine, like the rate-limit sweep above and the session
	// sweep. Expiry is
	// enforced when a row is read, so this is housekeeping.
	go runConnectionCleanup(sweepCtx, slog.Default(), connectionCleanupEvery, connectionCleanupTimeout, connectionSvc)

	// Say what the OAuth rate limits are keyed by, once, when connections are on.
	srv.LogConnectionsNotice(ctx, slog.Default())

	// The audit-log retention sweep (#129, #331): see runAuditRetention.
	emitAuditRetentionLog(slog.Default(), adminSvc.AuditRetentionDays(sweepCtx))
	go runAuditRetention(sweepCtx, slog.Default(), auditRetentionFirstRun, auditRetentionEvery,
		adminSvc.AuditRetentionDays, auStore.DeleteOlderThan)

	return stopSweep, workerDone, nil
}

// stopServing lets requests and the notification in progress finish, for as long
// as ctx allows. A row the worker had claimed and not settled would otherwise
// wait out its ten-minute lease and might be sent twice.
func stopServing(ctx context.Context, srv *http.Server, workerDone <-chan struct{}) error {
	err := srv.Shutdown(ctx)
	if errors.Is(err, context.DeadlineExceeded) {
		// An open /mcp/sse stream lasts as long as its client, so Shutdown never
		// sees it finish. Closing it is an ordinary stop, not a failure.
		slog.Info("closing the connections still open at shutdown")
		err = srv.Close()
	}
	select {
	case <-workerDone:
	case <-ctx.Done():
		// An open stream uses up ctx, leaving both cases ready, and select
		// would pick either: look again before saying the worker is still busy.
		select {
		case <-workerDone:
		default:
			slog.Warn("stopped with a notification still being sent; it is retried after its lease")
		}
	}
	return err
}

// emitOriginLine says at startup which origin browser requests are accepted
// from, or that BASE_URL has none. Separated from run() so the text can be
// tested without a config or a database.
func emitOriginLine(log *slog.Logger, accepted, baseURL string) {
	if accepted != "" {
		log.Info("browser requests are accepted only from " + accepted + " (BASE_URL); requests from any other origin are refused")
		return
	}
	log.Warn("BASE_URL has no usable origin: every request that carries an Origin header is refused", "base_url", baseURL)
}

// sessionSecretStepsURL is the documentation section on changing SESSION_SECRET
// (#891). The website provides it: docs/getting-started.html, with
// id="change-session-secret".
const sessionSecretStepsURL = "https://gohelpdesk.org/docs/getting-started#change-session-secret"

// insecureImpact is what each example value really exposes (#891).
var insecureImpact = map[string]string{
	"SESSION_SECRET": "anyone who knows SESSION_SECRET can forge sign-in sessions, and anyone with a copy of the database can read the secrets stored in it",
	"JWT_SECRET":     "anyone who knows JWT_SECRET can forge OAuth access tokens",
}

// emitInsecureWarning logs the ERROR for example secrets, if there are any. The
// fix for SESSION_SECRET says what changing it takes: keep the old value, and
// if secrets are saved in the database the server waits for `server rotate-secrets`.
func emitInsecureWarning(log *slog.Logger, insecure []string) {
	if len(insecure) == 0 {
		return
	}
	var impacts []string
	for _, name := range insecure {
		if s, ok := insecureImpact[name]; ok {
			impacts = append(impacts, s)
		}
	}
	impact := strings.Join(impacts, "; ")
	fix := "generate real values with: openssl rand -base64 32"
	if slices.Contains(insecure, "SESSION_SECRET") {
		fix = "generate real values with: openssl rand -base64 32; keep the old SESSION_SECRET: if any secret is saved in the database, changing it needs `server rotate-secrets --confirm` with the old value: " + sessionSecretStepsURL
	}
	log.Error("INSECURE CONFIGURATION: example secrets are in use",
		"secrets", insecure,
		"impact", impact,
		"fix", fix)
}

// emitScanWarning says whether this instance is scanning attachments, and on
// arm64 what turning it on costs. Separated from run() so it can be tested
// without a config or a database.
func emitScanWarning(log *slog.Logger, envAddr, settingAddr string) {
	// The precedence is Server.scannerAt's (the saved address, else CLAMAV_ADDR), and it is copied rather than
	// re-decided: if these two ever disagree the warning is wrong again,
	// which is the defect this replaced.
	addr := settingAddr
	if addr == "" {
		addr = envAddr
	}
	if addr == "" {
		// Only the environment variable is named, though the saved
		// attachment_scan_address would also do it: that key is reachable
		// through the settings API and has no field on the settings screen,
		// so telling somebody to go and set it there sends them looking for a
		// control that is not written yet. One false instruction replaced by
		// another is not a fix.
		attrs := []any{
			"impact", "uploaded files are accepted without being checked for malware",
			"fix", "point CLAMAV_ADDR at a ClamAV daemon, for example tcp://clamav:3310",
		}
		if runtime.GOARCH == "arm64" {
			attrs = append(attrs,
				"note", "clamav/clamav is published for linux/amd64 only, so on this architecture it runs under emulation")
		}
		log.Warn("attachment scanning is OFF: no scanner address is configured", attrs...)
		return
	}
	if runtime.GOARCH == "arm64" {
		log.Info("attachment scanning is on, running under emulation on this architecture",
			"scanner", addr,
			"why", "clamav/clamav is published for linux/amd64 only")
	}
}

// appEnvNotice returns a message and a flag indicating whether to log it.
// The message is returned whenever APP_ENV is present in the environment,
// whatever its value. Setting APP_ENV is harmless
// but has no effect; the message helps developers understand that.
func appEnvNotice(set bool) (string, bool) {
	// Takes whether the variable is present in the environment, not the
	// config value: Config.AppEnv defaults to "production", so the value
	// cannot tell "unset" from "set to production".
	if !set {
		return "", false
	}
	return "APP_ENV is set but has no effect; it is ignored", true
}

// connectionCleanupEvery is how often the MCP connection housekeeping runs. Not
// a setting.
const connectionCleanupEvery = 10 * time.Minute

// connectionCleanupTimeout is the most one cleanup pass may take. A statement
// that hangs must not stop the housekeeping for good: the pass is cut off and
// the next tick runs again.
const connectionCleanupTimeout = 2 * time.Minute

// connectionCleaner is what runConnectionCleanup needs of connection.Service.
type connectionCleaner interface {
	Cleanup(ctx context.Context) error
}

// tick runs fn once per interval, not at start, until ctx is done. A run that
// outlasts the interval delays the next one; two never overlap.
func tick(ctx context.Context, every time.Duration, fn func()) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn()
		}
	}
}

// runConnectionCleanup calls Cleanup every `every` until ctx is done, with no
// run at start: the first pass is one interval after boot. Each pass gets
// `timeout` and no more. Cleanup runs each of its statements whatever the
// others do and returns the failures joined; each one is logged at WARN on its
// own so the log names the statement.
func runConnectionCleanup(ctx context.Context, log *slog.Logger, every, timeout time.Duration, c connectionCleaner) {
	tick(ctx, every, func() {
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		err := c.Cleanup(runCtx)
		cancel()
		if err == nil {
			return
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			for _, e := range joined.Unwrap() {
				log.WarnContext(ctx, "cleaning up MCP connections failed", "error", e)
			}
			return
		}
		log.WarnContext(ctx, "cleaning up MCP connections failed", "error", err)
	})
}
