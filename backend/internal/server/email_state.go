package server

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// SMTPEnv is the SMTP part of the environment, as the outgoing-mail reader takes
// it. The password is wrapped, so it cannot print from here on.
func SMTPEnv(cfg *config.Config) admin.SMTPEnv {
	return admin.SMTPEnv{
		Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser,
		Password: admin.NewSMTPSecret(cfg.SMTPPassword), From: cfg.SMTPFrom,
	}
}

// effectiveEmail is the configuration in force and the stored state it came
// from, in one read.
func (s *Server) effectiveEmail(ctx context.Context) (admin.EffectiveEmail, admin.StoredSMTP, error) {
	st, err := s.adminSvc.StoredSMTP(ctx)
	if err != nil {
		return admin.EffectiveEmail{}, admin.StoredSMTP{}, fmt.Errorf("reading outgoing email settings: %w", err)
	}
	return admin.EffectiveSMTP(SMTPEnv(s.cfg), st), st, nil
}

// siteEmailEnabled is the public site's "email_enabled": a failed read answers
// off, so the sign-in page still loads, and the failure is logged.
func (s *Server) siteEmailEnabled(ctx context.Context) bool {
	on, err := s.emailOn(ctx)
	if err != nil {
		logEmailReadFailure(ctx, "reading outgoing email for the site config failed; it is reported off", err)
	}
	return on
}

// logEmailReadFailure says once, at WARN, that the mail state could not be read.
// A request that was cancelled is not logged: the client went away, and the
// public site asks on every page load, so an outage would flood the log.
func logEmailReadFailure(ctx context.Context, msg string, err error) {
	if ctx.Err() != nil {
		return
	}
	slog.WarnContext(ctx, msg, "error", err)
}

// emailOn is the one answer to "will mail be sent". A failed read is returned,
// never read as off or on: the caller decides what that means.
func (s *Server) emailOn(ctx context.Context) (bool, error) {
	eff, _, err := s.effectiveEmail(ctx)
	if err != nil {
		return false, err
	}
	return eff.On(), nil
}
