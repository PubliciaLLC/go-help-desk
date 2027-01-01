package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/passwordreset"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// passwordResetAvailable reports whether "forgot password" can work here: the
// feature is wired and the server can send the mail. It is what the request
// endpoint answers 503 on and what /auth/providers reports. A failed read is
// logged and answers no: the answer does not depend on the address, so nothing
// leaks.
func (s *Server) passwordResetAvailable(ctx context.Context) bool {
	if s.passwordReset == nil {
		return false
	}
	on, err := s.emailOn(ctx)
	if err != nil {
		logEmailReadFailure(ctx, "reading outgoing email for forgot password failed; it is reported unavailable", err)
		return false
	}
	return on
}

// forgotPasswordKey is the per-address budget for asking for a reset link. The
// #453 sign-in refusal spends the same one, so the two cannot be alternated to
// double it.
func forgotPasswordKey(r *http.Request) string {
	return "forgot-password:" + ticket.ClientPrefix(authmw.ClientAddr(r))
}

// requestPasswordReset queues a reset request for an address; the one path
// "Forgot password" and the #453 sign-in refusal share. A fault queueing is
// ours, and answering anything but the usual answer would say something about
// the address, so it is logged and the caller's answer stands. It reports
// whether the request was queued, for the one caller (sign-in) that says so.
func (s *Server) requestPasswordReset(ctx context.Context, email string) bool {
	if err := s.passwordReset.Request(ctx, email); err != nil {
		// Nothing to mail, and no fault of ours: not logged, or anyone could
		// fill the log by typing a bad address.
		if errors.Is(err, passwordreset.ErrNotAnAddress) {
			return false
		}
		slog.ErrorContext(ctx, "password reset request could not be queued", "error", err)
		return false
	}
	return true
}

// POST /api/v1/auth/forgot-password — ask for a link to choose a new password.
//
// Always 202 to a well-formed request, whether or not the address has an
// account, and the same work either way: the request queues one event and
// looks nothing up. Whether anything is mailed is decided when it would be sent
// (SendPasswordReset), off the request, as signup does (#348). Anything that
// distinguished the two would make this a way to find out who has an account.
func (s *Server) handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	// Counted per source address, as signup is: there is no account to key on,
	// because whether there is one must not be learned. The per-account limit is
	// on the send, where it costs the requester no information. The budget is
	// spent before the availability read, so a request is limited the same
	// whether or not mail is set up.
	if !allowOrRefuse(r.Context(), w, s.loginLimiter, forgotPasswordKey(r)) {
		return
	}
	if !s.passwordResetAvailable(r.Context()) {
		Error(w, http.StatusServiceUnavailable, "email_not_configured",
			"password reset needs email, and this server cannot send it; ask an administrator to reset your password")
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	s.requestPasswordReset(r.Context(), body.Email)
	JSON(w, http.StatusAccepted, map[string]string{
		"message": "If that address has an account, we have emailed it a link to choose a new password.",
	})
}

// allowOncePerRow charges a send-time budget once per queued row. In the worker
// that is once however many times the row is retried, and a retry skips the
// charge only when an earlier attempt of the row really made it (see
// Limiter.AllowOnce); the attempt number alone cannot say so. Outside the worker
// there is no row and the call is counted.
func allowOncePerRow(ctx context.Context, l *ratelimit.Limiter, key string) (bool, error) {
	if row := notify.RowID(ctx); row != uuid.Nil {
		return l.AllowOnce(ctx, key, row.String())
	}
	return l.Allow(ctx, key)
}

// SendPasswordReset is the send-time step for a password reset (#451), run by
// the verification channel when the worker takes a request off the queue. It
// decides whether the address is to be mailed and mails the link; see
// passwordreset.Service.Send.
//
// The per-account budget is charged here, once per request, not once per
// attempt: charging the retry of a send that failed would refuse it, and the
// request would be dropped with no mail sent (the same defect #164 round 1
// found for guest links). A retry skips the charge only if an earlier attempt
// of the row made it (allowOncePerRow).
func (s *Server) SendPasswordReset(ctx context.Context, ev notification.Event) error {
	if s.passwordReset == nil {
		return errors.New("password reset is not set up")
	}
	// The callback can only say yes or no, so a count that could not be taken is
	// kept aside and returned: the outbox retries an error, where a "no" would
	// drop the request.
	var limitErr error
	err := s.passwordReset.Send(ctx, ev, func(id uuid.UUID) bool {
		ok, err := allowOncePerRow(ctx, s.passwordResetLimiter, id.String())
		if err != nil {
			limitErr = err
			return false
		}
		return ok
	})
	if limitErr != nil {
		return limitErr
	}
	return err
}

// POST /api/v1/auth/reset-password — choose a new password with a mailed link.
//
// Gives the person NO session. They go back to the sign-in page and sign in
// with the new password and, if they have one, their second factor. A link in an
// inbox must not be a way past MFA.
//
// Not gated on email being on: a link already mailed was a promise made while it
// was.
func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	if s.passwordReset == nil {
		Error(w, http.StatusServiceUnavailable, "email_not_configured", "password reset is not available")
		return
	}
	// Counted per source address like the request. A link is 256 random bits, so
	// this is not what protects it; it bounds the bcrypt work an anonymous caller
	// can make the server spend.
	if !allowOrRefuse(r.Context(), w, s.loginLimiter, "reset-password:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}
	var body struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	res, err := s.passwordReset.Reset(r.Context(), body.Token, body.Password)
	switch {
	case err == nil:
		// The reset has committed. A copy converts only for the address the
		// link was mailed to, and only while it is still the account's.
		s.convertCopies(r.Context(), res.UserID, res.ProvedAddress, ticket.ConvertedByPasswordReset)
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, passwordreset.ErrPasswordTooShort):
		Error(w, http.StatusBadRequest, "password_too_short", err.Error())
	case errors.Is(err, passwordreset.ErrPasswordTooLong):
		Error(w, http.StatusBadRequest, "password_too_long", err.Error())
	case errors.Is(err, passwordreset.ErrTokenInvalid):
		Error(w, http.StatusUnprocessableEntity, "token_invalid",
			"this link is invalid, has expired or has already been used; ask for a new one")
	default:
		handleError(w, err)
	}
}
