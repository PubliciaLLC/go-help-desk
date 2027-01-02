package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/maintenance"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// The start does not refuse when the stored secrets open under another key. It
// listens with the maintenance answer, waits for `server rotate-secrets` (or
// `adopt-secrets-key`), and then goes on with the same listener. See
// docs/DESIGN.md "Secrets at rest": maintenance mode.

const (
	// keyPollEvery is how often a waiting start asks whether the secrets open.
	keyPollEvery = 5 * time.Second
	// keyBackoffMax caps the wait between polls while the database is failing.
	keyBackoffMax = 60 * time.Second
	// keyCheckTimeout bounds one read of the key check, so a stalled database
	// cannot hold the start.
	keyCheckTimeout = 10 * time.Second
	// keyRemindEvery is how often a waiting start repeats its ERROR line.
	keyRemindEvery = 10 * time.Minute
)

// errStoppedWaiting is what a start returns when it is told to stop while its
// secrets wait. It is a clean stop, not a failure.
var errStoppedWaiting = errors.New("stopped while waiting for the secrets migration")

// gateOpts are the timings and the logger of a start's wait. Production uses
// keyPollEvery and keyRemindEvery. beforeOpen, for tests only, runs after a Ready
// verdict and before the open, to stage a change between the two.
type gateOpts struct {
	poll       time.Duration
	remind     time.Duration
	log        *slog.Logger
	beforeOpen func()
}

// front is the port this process answers on. It starts with the maintenance
// answer and gets the application's handler when the secrets open.
type front struct {
	sw   *server.Switch
	srv  *http.Server
	errc chan error // the result of Serve
}

// newHTTPServer is the server's timeouts, the same in both phases.
func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:      h,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
}

// listenFront binds port and serves h through a switch. The bind is synchronous,
// so a port in use is an error at once.
func listenFront(port int, h http.Handler) (*front, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, fmt.Errorf("http server: %w", err)
	}
	f := &front{sw: server.NewSwitch(h), errc: make(chan error, 1)}
	f.srv = newHTTPServer(f.sw)
	go func() { f.errc <- f.srv.Serve(ln) }()
	return f, nil
}

// secretsGate is the result of a start that may go on: the pool the application
// uses, the open report, and the listener if the start waited on the way.
type secretsGate struct {
	pool  *pgxpool.Pool
	rep   atreststore.Report
	front *front
}

// openSecrets returns when the stored secrets open under key and the application
// pool is open on them. Until then it serves the maintenance answer on the port.
// Only a database that cannot be reached at first contact, a failure of the open
// itself, and a stop are errors. Every other database failure is waited out.
func openSecrets(ctx context.Context, cfg *config.Config, key *atrest.Key, o gateOpts) (g *secretsGate, err error) {
	maint, err := database.NewLimited(ctx, cfg.DatabaseURL, atreststore.MaintenanceAppName, 1)
	if err != nil {
		return nil, fmt.Errorf("connecting to database: %w", err)
	}
	defer maint.Close()
	maintDB := stdlib.OpenDBFromPool(maint)
	w := keyWait{db: maintDB, key: key, poll: o.poll, remind: o.remind, log: o.log}

	var fr *front
	defer func() {
		// Any refusal or stop ends the process, so the port is closed with it.
		if err != nil && fr != nil {
			_ = fr.srv.Close()
		}
	}()

	v, det, err := w.read(ctx)
	if err != nil {
		return nil, fmt.Errorf("checking secrets at rest: %w", err)
	}
	// One backoff serves the retries of the pool open and of the re-read.
	bo := backoff{base: o.poll, max: keyBackoffMax}
	for {
		if v != atreststore.Ready {
			if fr == nil {
				fr, err = listenFront(cfg.HTTPPort, maintenanceHandler(cfg))
				if err != nil {
					return nil, err
				}
			}
			if err = w.untilReady(ctx, v, det, fr.errc); err != nil {
				return nil, err
			}
		}
		if o.beforeOpen != nil {
			o.beforeOpen()
		}

		pool, perr := database.New(ctx, cfg.DatabaseURL, atreststore.ServerAppName)
		if perr != nil {
			delay := bo.fail()
			w.log.Warn("secrets at rest: the database is not reachable; retrying",
				"error_class", errClass(perr), "retry_in", delay.String())
			if err = w.pause(ctx, errcOf(fr), delay); err != nil {
				return nil, err
			}
			continue
		}
		rep, oerr := atreststore.Open(ctx, stdlib.OpenDBFromPool(pool), key)
		if oerr == nil {
			return &secretsGate{pool: pool, rep: rep, front: fr}, nil
		}
		pool.Close()
		if !errors.Is(oerr, atreststore.ErrKeyMismatch) && !errors.Is(oerr, atreststore.ErrCanaryDamaged) &&
			!errors.Is(oerr, atreststore.ErrUnsealed) {
			return nil, fmt.Errorf("checking secrets at rest: %w", oerr)
		}
		// The secrets changed between the verdict and the open. Read the verdict
		// again, waiting out a failing database as the poll does.
		for {
			v, det, err = w.read(ctx)
			if err == nil {
				bo.reset()
				break
			}
			delay := bo.fail()
			w.log.Warn("secrets at rest: the key check could not be read; still waiting",
				"error_class", errClass(err), "retry_in", delay.String())
			if err = w.pause(ctx, errcOf(fr), delay); err != nil {
				return nil, err
			}
		}
	}
}

// errcOf returns the listener's serve result, or nil when there is no listener.
func errcOf(fr *front) <-chan error {
	if fr == nil {
		return nil
	}
	return fr.errc
}

func maintenanceHandler(cfg *config.Config) http.Handler {
	return maintenance.Handler(maintenance.Options{HSTS: auth.SecureCookies(cfg.BaseURL)})
}

// keyWait is a start's wait for the secrets to open under key.
type keyWait struct {
	db     *sql.DB
	key    *atrest.Key
	poll   time.Duration
	remind time.Duration
	log    *slog.Logger
	// timeout bounds one read of the key check; zero means keyCheckTimeout.
	timeout time.Duration
	// after is the clock: it returns a channel that fires after d. Nil means
	// time.After. Tests drive the wait with it.
	after func(time.Duration) <-chan time.Time
}

// wait is the clock's channel for d.
func (w keyWait) wait(d time.Duration) <-chan time.Time {
	if w.after != nil {
		return w.after(d)
	}
	return time.After(d)
}

// read is the verdict for key, bounded in time.
func (w keyWait) read(ctx context.Context) (atreststore.Verdict, atreststore.Detail, error) {
	limit := w.timeout
	if limit == 0 {
		limit = keyCheckTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	return atreststore.Check(cctx, w.db, w.key)
}

// untilReady says why the start waits, then polls until the verdict is Ready. It
// returns nil when the secrets open, errStoppedWaiting when the context ends, and
// the server's error when the port stops serving. A failing database is logged
// with its error class only, and retried with a delay that doubles to
// keyBackoffMax and resets after a successful read.
func (w keyWait) untilReady(ctx context.Context, v atreststore.Verdict, d atreststore.Detail, serveErr <-chan error) error {
	w.explain(v, d)
	remind := time.NewTicker(w.remind)
	defer remind.Stop()
	bo := backoff{base: w.poll, max: keyBackoffMax}
	delay := w.poll
	for {
		select {
		case <-ctx.Done():
			return w.stopped()
		case err := <-serveErr:
			return fmt.Errorf("http server: %w", err)
		case <-remind.C:
			w.explain(v, d)
		case <-w.wait(delay):
			nv, nd, err := w.read(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return w.stopped()
				}
				delay = bo.fail()
				w.log.Warn("secrets at rest: the key check could not be read; still waiting",
					"error_class", errClass(err), "retry_in", delay.String())
				continue
			}
			bo.reset()
			delay = w.poll
			if nv == atreststore.Ready {
				w.log.Info("secrets at rest: stored secrets open under this SESSION_SECRET; leaving maintenance mode",
					"key_id", w.key.ID())
				return nil
			}
			v, d = nv, nd
		}
	}
}

// pause waits d between two tries of a failing step. It returns early, with the
// stop or the server's error, when one of them comes first.
func (w keyWait) pause(ctx context.Context, serveErr <-chan error, d time.Duration) error {
	select {
	case <-ctx.Done():
		return w.stopped()
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-w.wait(d):
		return nil
	}
}

// stopped logs the clean stop of a start that was waiting, and returns it.
func (w keyWait) stopped() error {
	w.log.Info("stopping while waiting for the secrets migration")
	return errStoppedWaiting
}

// explain writes the ERROR line for a wait: the safety line first, then the
// command to run, and the key ids. It never names a secret or a value, and no
// HTTP answer carries it.
func (w keyWait) explain(v atreststore.Verdict, d atreststore.Detail) {
	switch {
	case v == atreststore.WaitRotation && d.CheckRow:
		w.log.Error("secrets at rest: stored secrets are sealed under another key; this process waits in maintenance mode",
			"verdict", v.String(), "stored_key_id", d.StoredKeyID, "key_id", d.CurrentKeyID,
			"fix", "If SESSION_SECRET was changed by mistake, set it back and restart. "+
				"To change it on purpose, run `server rotate-secrets --confirm` and give it the old SESSION_SECRET at its prompt or with --previous-secret-file; never put the old value in .env. "+
				"Run `server adopt-secrets-key` only if the old key is lost: it discards every value that does not open under this SESSION_SECRET, "+
				"so never run it from a node whose SESSION_SECRET is out of date.")
	case v == atreststore.WaitRotation:
		w.log.Error("secrets at rest: stored secrets are sealed under another key and there is no check row; this process waits in maintenance mode",
			"verdict", v.String(), "stored_key_id", d.StoredKeyID, "key_id", d.CurrentKeyID,
			"fix", "If SESSION_SECRET was changed by mistake, set it back and restart. "+
				"There is no check row, so the rotation command cannot run here: run `server adopt-secrets-key` only if the old key is lost, "+
				"and never from a node whose SESSION_SECRET is out of date.")
	case v == atreststore.WaitUnsealed:
		w.log.Error("secrets at rest: the stored secrets were unsealed for a rollback and are not sealed under any key; this process waits in maintenance mode",
			"verdict", v.String(), "key_id", d.CurrentKeyID,
			"fix", "when the rollback is over, run `server adopt-secrets-key` with this SESSION_SECRET: it seals the stored values under it and discards nothing. "+
				"Until then this process seals nothing, so it can be started and stopped safely.")
	case v == atreststore.WaitDamaged:
		w.log.Error("secrets at rest: the check row does not open under this SESSION_SECRET; this process waits in maintenance mode",
			"verdict", v.String(), "key_id", d.CurrentKeyID,
			"fix", "restore the database from a backup, or run `server adopt-secrets-key` only if the old key is lost")
	}
}

// backoff is the delay between tries of a failing step: base after the first
// failure, doubling to max, and back to base after a success (reset).
type backoff struct {
	base, max, cur time.Duration
}

// fail records a failure and returns the delay before the next try.
func (b *backoff) fail() time.Duration {
	if b.cur == 0 {
		b.cur = b.base
	} else {
		b.cur *= 2
		if b.cur > b.max {
			b.cur = b.max
		}
	}
	return b.cur
}

// reset records a success.
func (b *backoff) reset() { b.cur = 0 }

// errClass names the kind of a failure for a log line, without its text: the
// text of a driver error carries the host, port, user and database name.
func errClass(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return fmt.Sprintf("%T sqlstate=%s", pe, pe.Code)
	}
	inner := err
	for u := errors.Unwrap(inner); u != nil; u = errors.Unwrap(u) {
		inner = u
	}
	return fmt.Sprintf("%T", inner)
}
