package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// What SAML and OIDC share at the handler: the answer to a refused sign-in, the
// re-authentication check, and the bound on what a log line may hold. The
// protocol halves (the assertion and the ID token) stay apart.

// loginRefused sends a browser that came back from the identity provider to
// the login page with one of our own fixed codes, never anything from the
// request. The page turns the code into text; JSON here was shown raw (#401).
func loginRefused(w http.ResponseWriter, r *http.Request, code string) {
	http.Redirect(w, r, "/login?error="+url.QueryEscape(code), http.StatusSeeOther)
}

// ssoFault ends a sign-in that failed for a reason that is not the person's:
// one ERROR line, with the error capped like anything else a log line holds, and
// the login page's own "something went wrong". A browser is following the
// identity provider here, so a JSON 500 would be shown raw (#401). provider is
// "SAML" or "OIDC".
func ssoFault(w http.ResponseWriter, r *http.Request, provider string, err error) {
	slog.Error(provider+" sign-in failed", "error", capLogText(err.Error()))
	loginRefused(w, r, "internal_error")
}

// ssoRefusalCode is the one table that turns a refusal from the upsert into the
// code the login page shows, for both providers. ok is false for anything that
// is not a refusal: a fault, which the caller logs and answers as internal_error.
//
// malformed is the only thing the providers disagree on: the code for a
// sign-in with no subject, which is the token's fault for OIDC
// ("invalid_id_token") and the assertion's for SAML ("invalid_assertion").
//
// The order is the order the OIDC callback has always tested, so a refusal that
// wraps two sentinels is answered the same whichever provider it came from.
func ssoRefusalCode(err error, malformed string) (code string, ok bool) {
	switch {
	case errors.Is(err, user.ErrUserDisabled):
		return "account_disabled", true
	case errors.Is(err, user.ErrAccountLinkRefused), errors.Is(err, user.ErrSAMLRelinkNeedsProof):
		// Fail closed until the SAML hand-over parks the prompt (the next change).
		return "account_link_refused", true
	case errors.Is(err, user.ErrSubjectRequired):
		return malformed, true
	case errors.Is(err, user.ErrEmailRequired):
		return "email_not_verified", true
	case errors.Is(err, user.ErrValidation):
		// The name claims are refused where the claims are read, so a validation
		// refusal here is the address.
		return "invalid_email", true
	case errors.Is(err, user.ErrDomainNotAllowed):
		return "domain_not_allowed", true
	case errors.Is(err, user.ErrEmailTaken):
		// Somebody else here already holds the address the identity provider
		// sends. An administrator's problem to resolve, not a fault.
		return "email_taken", true
	}
	return "", false
}

// reauthRefusal holds a sign-in that was started as a re-authentication (C-02)
// to what it is for: the provider must say it asked the person just now, and it
// must be the account the browser is already signed in as. It returns the code
// of the refusal, "" when the sign-in may go on, or an error when the lookup
// failed (a fault, not a refusal).
//
// Decided before the account is provisioned or updated: a refused
// re-authentication writes nothing, and the session the person holds keeps its
// content. known looks the provider's subject up among the accounts bound to it;
// a subject nobody holds would be provisioned, so it is another account too.
// held is the account the browser is signed in as, uuid.Nil when none is.
func reauthRefusal(ctx context.Context, held uuid.UUID, authnAt, now time.Time, known func(context.Context) (user.User, error)) (string, error) {
	if !auth.SSOFresh(authnAt, now) {
		return "reauth_not_proved", nil
	}
	if held == uuid.Nil {
		return "", nil
	}
	u, err := known(ctx)
	switch {
	case errors.Is(err, user.ErrNotFound):
		return "reauth_wrong_account", nil
	case err != nil:
		return "", err
	case u.ID != held:
		return "reauth_wrong_account", nil
	}
	return "", nil
}

// logTextMax is how much of a text somebody else chose may reach a log line.
// An unauthenticated caller can have the identity provider's error text, an XML
// parser's message or a token's contents put in front of us, up to the size of a
// request; the log keeps the first part.
const logTextMax = 200

// capLogText makes s safe to put in a log line: valid UTF-8, no control
// characters, and at most logTextMax bytes of the text followed by an ellipsis
// when it was cut. The result is at most logTextMax plus the three bytes of the
// ellipsis. A cut never splits a character.
func capLogText(s string) string {
	s = strings.ToValidUTF8(s, "?")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	if len(s) > logTextMax {
		s = strings.ToValidUTF8(s[:logTextMax], "") + "…"
	}
	return s
}
