package webauthn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	lib "github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
)

// challengeTTL is how long a staged challenge stays usable.
//
// It expires on a deadline from when it was minted and does NOT slide forward
// on use. A challenge left sitting in a long-lived session is a replay window
// that stays open as long as the tab does, and "it is refreshed whenever they
// touch it" is how a window stays open forever. Five minutes is generous for
// somebody tapping a key they are already holding.
const challengeTTL = 5 * time.Minute

// ErrChallengeExpired is a ceremony finished too long after it began.
var ErrChallengeExpired = errors.New("this request took too long; start again")

// ErrNoCredentials is an assertion attempted by an account that has none.
var ErrNoCredentials = errors.New("this account has no passkey registered")

// Service runs the two WebAuthn ceremonies. It owns no storage; the caller
// stages the challenge and persists the credential.
//
// The ceremonies themselves are github.com/go-webauthn/webauthn's, not ours.
// Registration and assertion have many ways to be subtly wrong and being
// exactly right about them is the whole value of the feature, so the only
// thing written here is the part that is specific to this application.
type Service struct {
	w *lib.WebAuthn
}

// NewService builds the relying party from the instance's own base URL.
//
// baseURL is what the browser sees, so it decides the relying-party id and
// the acceptable origin. A credential is bound to that origin: change the
// instance's domain and every registered credential stops working and every
// user re-registers. That makes BASE_URL part of whether passkeys work rather
// than only how links are built, which is why a wrong one is refused here
// rather than defaulted: a default would produce credentials that silently
// never verify.
//
// Refused does NOT mean the process stops. This used to be fatal at startup,
// and that was reversed on purpose (#494): go-webauthn rejects an IP address
// and a single-label host (localhost is accepted, 127.0.0.1 is not) and a
// non-ASCII host, which is exactly what many LAN installs upgraded from 1.2
// use as BASE_URL. Passkeys are an optional second factor, so the caller
// (cmd/server) runs without them and tells administrators why, rather than
// taking the whole help desk down. Nothing here changes: the error is still
// returned and nothing is defaulted.
func NewService(baseURL, siteName string) (*Service, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("BASE_URL %q is not a URL passkeys can be bound to", baseURL)
	}
	if siteName == "" {
		siteName = "Go Help Desk"
	}
	w, err := lib.New(&lib.Config{
		RPID:          u.Hostname(),
		RPDisplayName: siteName,
		// Scheme and port included: an origin is not a hostname, and a
		// mismatch here is how a ceremony fails in a way nobody can read.
		RPOrigins: []string{u.Scheme + "://" + u.Host},
	})
	if err != nil {
		return nil, fmt.Errorf("configuring passkeys: %w", err)
	}
	return &Service{w: w}, nil
}

// Account is what the ceremonies need to know about a person. The caller
// supplies it; this package does not read the user table.
type Account struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	Credentials []Credential
}

// Staged is a challenge waiting to be answered, held by the caller in the
// session and never written to the account.
//
// ExpiresAt is set once, when the challenge is minted. Finish checks it, so a
// ceremony that sat in an abandoned tab cannot be completed later.
type Staged struct {
	Session   lib.SessionData
	ExpiresAt time.Time
}

func (s Staged) expired(now time.Time) bool { return now.After(s.ExpiresAt) }

// Encode renders a staged challenge for the session, and Decode reads it back.
//
// The caller holds it as an opaque string so that internal/domain/auth — which
// the session store, the middleware and every handler import — does not have
// to know the WebAuthn library's types.
func (s Staged) Encode() (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("staging challenge: %w", err)
	}
	return string(b), nil
}

// DecodeStaged reads back what Encode wrote. An empty or unreadable value is
// "no ceremony is in progress", which is a refusal rather than an error worth
// showing: it means the browser is answering a challenge this session never
// issued.
func DecodeStaged(v string) (Staged, error) {
	if v == "" {
		return Staged{}, ErrNoChallenge
	}
	var st Staged
	if err := json.Unmarshal([]byte(v), &st); err != nil {
		return Staged{}, ErrNoChallenge
	}
	return st, nil
}

// ErrNoChallenge is an answer to a challenge this session never issued.
var ErrNoChallenge = errors.New("no passkey request is in progress; start again")

// BeginRegistration mints a challenge for a new credential.
func (s *Service) BeginRegistration(_ context.Context, a Account) (*protocolCreation, Staged, error) {
	u := newLibUser(a)
	// Naming the keys already held makes the browser refuse a second
	// registration of the same authenticator.
	creation, session, err := s.w.BeginRegistration(u,
		lib.WithExclusions(lib.Credentials(u.WebAuthnCredentials()).CredentialDescriptors()))
	if err != nil {
		return nil, Staged{}, fmt.Errorf("starting registration: %w", err)
	}
	return creation, Staged{Session: *session, ExpiresAt: time.Now().Add(challengeTTL)}, nil
}

// FinishRegistration verifies the attestation and returns the credential to
// store. Nothing is persisted here.
func (s *Service) FinishRegistration(_ context.Context, a Account, staged Staged, r *http.Request) (Credential, error) {
	if staged.expired(time.Now()) {
		return Credential{}, ErrChallengeExpired
	}
	c, err := s.w.FinishRegistration(newLibUser(a), staged.Session, r)
	if err != nil {
		return Credential{}, fmt.Errorf("%w: %s", ErrRegistrationRefused, err)
	}
	return fromLib(a.ID, c), nil
}

// BeginLogin mints a challenge for an assertion.
func (s *Service) BeginLogin(_ context.Context, a Account) (*protocolAssertion, Staged, error) {
	if len(a.Credentials) == 0 {
		return nil, Staged{}, ErrNoCredentials
	}
	assertion, session, err := s.w.BeginLogin(newLibUser(a))
	if err != nil {
		return nil, Staged{}, fmt.Errorf("starting sign-in: %w", err)
	}
	return assertion, Staged{Session: *session, ExpiresAt: time.Now().Add(challengeTTL)}, nil
}

// FinishLogin verifies an assertion and reports which credential answered,
// along with the sign count to record.
//
// A counter that did not advance is refused with ErrCloneSuspected, and the
// credential that answered is returned with it. The library's rule, not ours:
// it flags an asserted count at or below the stored one, except when both are
// zero. Zero forever is what most authenticators report, so that exception is
// what keeps their owners signing in, and a counter that was ever above zero
// and then fails to advance is the case a copy of the key produces (#616b).
//
// The cost is a real person with a buggy counter being refused. That trade was
// made on purpose; see docs/DESIGN.md, Passkeys.
//
// The note on sign_count in migration 000029 ("stored and NOT enforced") is the
// earlier rule. An applied migration is not edited; this is the current one.
func (s *Service) FinishLogin(ctx context.Context, a Account, staged Staged, r *http.Request) (Credential, error) {
	if staged.expired(time.Now()) {
		return Credential{}, ErrChallengeExpired
	}
	if len(a.Credentials) == 0 {
		return Credential{}, ErrNoCredentials
	}
	c, err := s.w.FinishLogin(newLibUser(a), staged.Session, r)
	if err != nil {
		return Credential{}, fmt.Errorf("%w: %s", ErrAssertionRefused, err)
	}
	used := fromLib(a.ID, c)

	for _, known := range a.Credentials {
		if string(known.CredentialID) != string(used.CredentialID) {
			continue
		}
		used.ID = known.ID
		// The library's own verdict, not a comparison of our own.
		//
		// An earlier version of this compared used.SignCount against the
		// stored one and could never fire: UpdateCounter does not write a
		// lower value. When the asserted counter fails to advance it sets
		// CloneWarning and returns, leaving SignCount untouched, so by the
		// time we see the credential the two numbers are equal and the
		// comparison is dead code that reads like a working check. Found by
		// the pre-merge gate on #302.
		if c.Authenticator.CloneWarning {
			return used, ErrCloneSuspected
		}
		break
	}
	return used, nil
}

// ErrCloneSuspected is an assertion whose signature counter did not advance
// past the one on record. FinishLogin returns it together with the credential
// that answered, so the caller can say which key it was.
var ErrCloneSuspected = errors.New("that key's signature counter did not advance")

// ErrRegistrationRefused and ErrAssertionRefused wrap whatever the library
// decided was wrong. The detail is kept for the log and not handed to the
// caller: "your key did not answer correctly" is all a browser can act on,
// and the specifics describe the ceremony rather than anything the person can
// fix.
var (
	ErrRegistrationRefused = errors.New("that key could not be registered")
	ErrAssertionRefused    = errors.New("that key did not answer correctly")
)
