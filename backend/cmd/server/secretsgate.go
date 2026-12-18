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
	// keyCheckTimeout bounds one poll, so a stuck database cannot stall the wait.
	keyCheckTimeout = 10 * time.Second
	// keyRemindEvery is how often a waiting start repeats its ERROR line.
	keyRemindEvery = 10 * time.Minute
)

// gateOpts are the timings and the logger of a start's wait. Production uses
// keyPollEvery and keyRemindEvery; the tests shorten them.
type gateOpts struct {
	poll   time.Duration
	remind time.Duration
	log    *slog.Logger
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
// pool is open on them. Until then it serves the maintenance answer on the
// port. Only a database that cannot be reached at first contact, and a context
// that ends, are errors.
func openSecrets(ctx context.Context, cfg *config.Config, key *atrest.Key, o gateOpts) (g *secretsGate, err error) {
	maint, err := database.NewLimited(ctx, cfg.DatabaseURL, atreststore.MaintenanceAppName, 1)
	if err != nil {
		return nil, fmt.Errorf("connecting to database: %w", err)
	}
	defer maint.Close()
	maintDB := stdlib.OpenDBFromPool(maint)

	var fr *front
	defer func() {
		// Any refusal ends the process, so the port is closed with it.
		if err != nil && fr != nil {
			_ = fr.srv.Close()
		}
	}()

	v, det, err := atreststore.Check(ctx, maintDB, key)
	if err != nil {
		return nil, fmt.Errorf("checking secrets at rest: %w", err)
	}
	for {
		if v != atreststore.Ready {
			if fr == nil {
				fr, err = listenFront(cfg.HTTPPort, maintenanceHandler(cfg))
				if err != nil {
					return nil, err
				}
			}
			w := keyWait{db: maintDB, key: key, poll: o.poll, remind: o.remind, log: o.log}
			if err = w.untilReady(ctx, v, det, fr.errc); err != nil {
				return nil, err
			}
		}

		pool, perr := database.New(ctx, cfg.DatabaseURL, atreststore.ServerAppName)
		if perr != nil {
			return nil, fmt.Errorf("connecting to database: %w", perr)
		}
		rep, oerr := atreststore.Open(ctx, stdlib.OpenDBFromPool(pool), key)
		if oerr == nil {
			return &secretsGate{pool: pool, rep: rep, front: fr}, nil
		}
		pool.Close()
		if !errors.Is(oerr, atreststore.ErrKeyMismatch) && !errors.Is(oerr, atreststore.ErrCanaryDamaged) {
			return nil, fmt.Errorf("checking secrets at rest: %w", oerr)
		}
		// The secrets changed between the verdict and the open, so wait again.
		v, det, err = atreststore.Check(ctx, maintDB, key)
		if err != nil {
			return nil, fmt.Errorf("checking secrets at rest: %w", err)
		}
	}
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
}

// untilReady says why the start waits, then polls until the verdict is Ready. It
// returns nil when the secrets open. It returns the context's error when the
// context ends, and the server's error when the port stops serving. A database
// error while polling is logged and waited out.
func (w keyWait) untilReady(ctx context.Context, v atreststore.Verdict, d atreststore.Detail, serveErr <-chan error) error {
	w.explain(v, d)
	poll := time.NewTicker(w.poll)
	defer poll.Stop()
	remind := time.NewTicker(w.remind)
	defer remind.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-serveErr:
			return fmt.Errorf("http server: %w", err)
		case <-remind.C:
			w.explain(v, d)
		case <-poll.C:
			cctx, cancel := context.WithTimeout(ctx, keyCheckTimeout)
			nv, nd, err := atreststore.Check(cctx, w.db, w.key)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				w.log.Warn("secrets at rest: could not read the key check; still waiting", "error", err)
				continue
			}
			if nv == atreststore.Ready {
				w.log.Info("secrets at rest: stored secrets open under this SESSION_SECRET; leaving maintenance mode",
					"key_id", w.key.ID())
				return nil
			}
			v, d = nv, nd
		}
	}
}

// explain writes the ERROR line for a wait: the two key ids and the command to
// run. It never names a secret or a value, and no HTTP answer carries it.
func (w keyWait) explain(v atreststore.Verdict, d atreststore.Detail) {
	switch {
	case v == atreststore.WaitRotation && d.CheckRow:
		w.log.Error("secrets at rest: stored secrets are sealed under another key; this process waits in maintenance mode",
			"verdict", v.String(), "stored_key_id", d.StoredKeyID, "key_id", d.CurrentKeyID,
			"fix", "run `server rotate-secrets --confirm` with the old SESSION_SECRET, or `server adopt-secrets-key` if it is lost")
	case v == atreststore.WaitRotation:
		w.log.Error("secrets at rest: stored secrets are sealed under another key and there is no check row; this process waits in maintenance mode",
			"verdict", v.String(), "stored_key_id", d.StoredKeyID, "key_id", d.CurrentKeyID,
			"fix", "run `server adopt-secrets-key`, which lists what it would discard first")
	case v == atreststore.WaitDamaged:
		w.log.Error("secrets at rest: the check row does not open under this SESSION_SECRET; this process waits in maintenance mode",
			"verdict", v.String(), "key_id", d.CurrentKeyID,
			"fix", "restore the database from a backup, or run `server adopt-secrets-key`")
	}
}
