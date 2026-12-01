package connection

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Errors the Service returns. A handler maps each to the answer DESIGN gives it;
// none carries a secret.
var (
	// Registration.
	ErrInvalidClientMetadata = errors.New("invalid client metadata")
	ErrRedirectNotAllowed    = errors.New("redirect uri outside the allow-list")

	// The consent page.
	ErrRequestNotFound    = errors.New("authorization request not found")
	ErrOtherBrowser       = errors.New("authorization request belongs to another browser")
	ErrRoleChanged        = errors.New("role changed since the page was shown")
	ErrTooManyConnections = errors.New("too many connections")
	ErrUserNotEligible    = errors.New("person cannot approve connections")
	// ErrSessionEnded: the session the approval was made from was ended (a
	// recovery, a sign-out everywhere) before the approval could take the
	// account's row.
	ErrSessionEnded = errors.New("the approving session has ended")

	// The token endpoint.
	ErrUnknownClient = errors.New("unknown client")
	ErrInvalidReason = errors.New("invalid revocation reason")
)

// The codes of /connect?error=<code>: errors shown on the page and never
// redirected.
const (
	PageUnavailable    = "unavailable"
	PageRateLimited    = "rate_limited"
	PageUnknownApp     = "unknown_app"
	PageBadRedirect    = "bad_redirect"
	PageInvalidRequest = "invalid_request"
)

// The errors an app may hear at its redirect URI.
const (
	errUnsupportedResponseType = "unsupported_response_type"
	errInvalidRequest          = "invalid_request"
	errInvalidScope            = "invalid_scope"
	errInvalidTarget           = "invalid_target"
)

// Config is what the Service knows about the help desk it serves.
type Config struct {
	// Issuer is the origin of BASE_URL (canonicalOrigin, no trailing slash). It
	// is the "iss" of every authorization response and the base of the stored
	// audience, and its host is the one a redirect URI may not use.
	Issuer string
}

// Service is the connection domain. It holds the store for single statements,
// Atomic for everything that must commit together with its audit entry, and a
// clock, passed in.
type Service struct {
	store   Store
	atomic  Atomic
	issuer  string
	ownHost string
	now     func() time.Time
}

// NewService builds the Service. now is the clock for every instant the Service
// writes or compares.
func NewService(store Store, atomic Atomic, cfg Config, now func() time.Time) *Service {
	s := &Service{store: store, atomic: atomic, issuer: strings.TrimSuffix(cfg.Issuer, "/"), now: now}
	if u, err := url.Parse(s.issuer); err == nil {
		s.ownHost = u.Host // with its port: a loopback help desk refuses a loopback redirect on its own port
	}
	return s
}

// Issuer is the help desk's issuer, as configured.
func (s *Service) Issuer() string { return s.issuer }

// RegistrationInput is a registration as the app sent it, after JSON decoding.
type RegistrationInput struct {
	Name            *string
	RedirectURIs    []string
	SoftwareID      *string
	SoftwareVersion *string
	Allow           AllowList
}

// Register records an app, or finds the one it already is. Identical metadata
// (loopback ports ignored) is one client: created is false and nothing is
// written. Errors: ErrInvalidClientMetadata (name, software fields),
// ErrInvalidRedirect, ErrRedirectNotAllowed. There is no cap error: at
// MaxUnusedClients the oldest never-used client is evicted to make room.
func (s *Service) Register(ctx context.Context, in RegistrationInput) (Client, bool, error) {
	if n := len(in.RedirectURIs); n < 1 || n > maxRedirectURIs {
		return Client{}, false, fmt.Errorf("%w: between 1 and %d redirect URIs", ErrInvalidRedirect, maxRedirectURIs)
	}
	for _, u := range in.RedirectURIs {
		r, err := ParseRedirect(u, s.ownHost)
		if err != nil {
			return Client{}, false, err
		}
		if !in.Allow.Admits(r) {
			return Client{}, false, ErrRedirectNotAllowed
		}
	}
	var name *string
	if in.Name != nil {
		n, err := ValidName(*in.Name)
		if err != nil {
			return Client{}, false, fmt.Errorf("%w: %w", ErrInvalidClientMetadata, err)
		}
		name = &n
	}
	swID, err := softwareField(in.SoftwareID)
	if err != nil {
		return Client{}, false, err
	}
	swVer, err := softwareField(in.SoftwareVersion)
	if err != nil {
		return Client{}, false, err
	}

	hash := MetadataHash(name, in.RedirectURIs, swID, swVer)
	c, found, err := s.store.ClientByMetadataHash(ctx, hash)
	if err != nil {
		return Client{}, false, fmt.Errorf("finding client: %w", err)
	}
	if found {
		return c, false, nil
	}

	clientID, err := NewClientID()
	if err != nil {
		return Client{}, false, err
	}
	// Outside a transaction: a unique violation aborts one.
	nc := NewClient{
		ID: uuid.New(), ClientID: clientID, MetadataHash: hash, Name: name,
		RedirectURIs: in.RedirectURIs, SoftwareID: swID, SoftwareVersion: swVer,
	}
	err = s.store.InsertClient(ctx, nc, MaxUnusedClients)
	switch {
	case errors.Is(err, ErrClientExists):
		// A concurrent identical registration won: it is the client.
		c, found, err := s.store.ClientByMetadataHash(ctx, hash)
		if err != nil || !found {
			return Client{}, false, fmt.Errorf("finding client after a concurrent registration: %w", errors.Join(err, ErrClientExists))
		}
		return c, false, nil
	case err != nil:
		return Client{}, false, fmt.Errorf("registering client: %w", err)
	}
	c, found, err = s.store.ClientByMetadataHash(ctx, hash)
	if err != nil || !found {
		return Client{}, false, fmt.Errorf("reading registered client: %w", errors.Join(err, ErrNotFound))
	}
	return c, true, nil
}

// softwareField keeps software_id and software_version: at most 200 bytes, the
// same characters a name may hold, an empty one counted as absent.
func softwareField(v *string) (*string, error) {
	if v == nil || *v == "" {
		return nil, nil
	}
	if len(*v) > maxSoftwareBytes || !validText(*v) {
		return nil, fmt.Errorf("%w: software id or version", ErrInvalidClientMetadata)
	}
	return v, nil
}

// Client finds a registered app by its public client id (ErrUnknownClient).
func (s *Service) Client(ctx context.Context, clientID string) (Client, error) {
	if !validClientID(clientID) {
		return Client{}, ErrUnknownClient
	}
	c, found, err := s.store.ClientByClientID(ctx, clientID)
	if err != nil {
		return Client{}, fmt.Errorf("finding client: %w", err)
	}
	if !found {
		return Client{}, ErrUnknownClient
	}
	return c, nil
}

// AuthorizeInput is an authorization request's parameters, as the endpoint read
// them. An absent parameter is "".
type AuthorizeInput struct {
	ClientID            string
	RedirectURI         string
	ResponseType        string
	CodeChallenge       string
	CodeChallengeMethod string
	State               string
	Scope               string
	Resource            string
	HasRequestObject    bool // request or request_uri was present
	Repeated            bool // any parameter was repeated
	// OriginKey is who is asking: the rate limiter's key for the request (the
	// address, or the /64 of an IPv6 one). The pending caps count by it. A
	// handler that sends none puts everyone in one bucket, which limits and
	// never lets anybody past.
	OriginKey string
	Allow     AllowList
}

// ResultKind says what an authorize request came to. Authorize never answers
// with a redirect: every error that is not a page is an error request.
type ResultKind int

const (
	// ResultPage: send the browser to /connect?error=PageError. Never a redirect.
	ResultPage ResultKind = iota + 1
	// ResultErrorRequest: an error request was stored; set the binding cookie
	// and go to /connect?request=Handle.
	ResultErrorRequest
	// ResultPending: a pending request was stored; the same, to consent.
	ResultPending
)

// AuthorizeResult is the answer to Authorize. Handle and Binding are the raw
// values, shown once: the handle goes in the address, the binding in the cookie.
type AuthorizeResult struct {
	Kind      ResultKind
	PageError string
	Handle    string
	Binding   string
}

// Authorize validates an authorization request in RFC 6749 4.1.2.1 order and
// stores it. It never redirects (an app's error is an error request the person
// reads and clicks through), never marks a client used, and answers a store
// fault as an error and everything else as a result.
func (s *Service) Authorize(ctx context.Context, in AuthorizeInput) (AuthorizeResult, error) {
	page := func(code string) (AuthorizeResult, error) {
		return AuthorizeResult{Kind: ResultPage, PageError: code}, nil
	}
	if !validClientID(in.ClientID) {
		return page(PageUnknownApp)
	}
	c, found, err := s.store.ClientByClientID(ctx, in.ClientID)
	if err != nil {
		return AuthorizeResult{}, fmt.Errorf("finding client: %w", err)
	}
	if !found {
		return page(PageUnknownApp)
	}

	target, ok := s.resolveRedirect(c, in.RedirectURI, in.Allow)
	if !ok {
		return page(PageBadRedirect)
	}
	if in.Repeated {
		return page(PageInvalidRequest)
	}

	// Errors an app may hear.
	var (
		appErr string
		scopes []string
		res    string
	)
	switch {
	case in.ResponseType != "code":
		appErr = errUnsupportedResponseType
	case in.HasRequestObject:
		appErr = errInvalidRequest
	case in.CodeChallengeMethod != "S256" || !validChallenge(in.CodeChallenge):
		appErr = errInvalidRequest
	case !validState(in.State):
		appErr = errInvalidRequest
	}
	if appErr == "" {
		if scopes, err = Scopes(in.Scope); err != nil {
			appErr = errInvalidScope
		}
	}
	if appErr == "" {
		if res, err = Resource(s.issuer, in.Resource); err != nil {
			appErr = errInvalidTarget
		}
	}

	var state *string
	if in.State != "" && validState(in.State) {
		state = &in.State
	}
	handle, handleHash, err := NewSecret("")
	if err != nil {
		return AuthorizeResult{}, err
	}
	binding, bindingHash, err := NewSecret("")
	if err != nil {
		return AuthorizeResult{}, err
	}
	req := NewRequest{
		ID: uuid.New(), HandleHash: handleHash, BindingHash: bindingHash, ClientRowID: c.ID,
		OriginKey: originKey(in.OriginKey), RedirectURI: target, RedirectSent: in.RedirectURI != "", State: state,
		TTL: RequestTTL,
	}

	if appErr != "" {
		// Nobody is sent anywhere: the error is a row, and the person clicks the
		// link the consent page builds from it. No client is trusted with an
		// automatic redirect, however many codes it has had exchanged: anyone can
		// register a client and approve it with their own account, and an
		// automatic redirect would make this endpoint an open redirector.
		req.ErrorCode = &appErr
		return s.storeRequest(ctx, req, ResultErrorRequest, handle, binding)
	}
	req.CodeChallenge = &in.CodeChallenge
	req.Scopes = scopes
	req.Resource = &res
	return s.storeRequest(ctx, req, ResultPending, handle, binding)
}

// validState reports whether a state is one the store can keep and the app can
// be sent back: at most 1,024 bytes, valid UTF-8, no NUL. One that is not is
// treated as an over-long one: an invalid_request, and never echoed.
func validState(s string) bool {
	return len(s) <= maxStateBytes && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// originKey is the key as stored: as sent, unless it is too long or not text
// the database takes, when its hash stands in (still one bucket per origin).
func originKey(k string) string {
	if len(k) > maxOriginKey || !utf8.ValidString(k) || strings.ContainsRune(k, 0) {
		return HashSecret(k)
	}
	return k
}

func (s *Service) storeRequest(ctx context.Context, r NewRequest, kind ResultKind, handle, binding string) (AuthorizeResult, error) {
	ok, err := s.store.InsertRequest(ctx, r, RequestCaps{
		PerOriginClient: MaxPendingPerOriginClient, PerOrigin: MaxPendingPerOrigin, Total: MaxPendingTotal,
	})
	if errors.Is(err, ErrClientGone) {
		// The client was cleaned up or evicted since it was read: it is unknown.
		return AuthorizeResult{Kind: ResultPage, PageError: PageUnknownApp}, nil
	}
	if err != nil {
		return AuthorizeResult{}, fmt.Errorf("storing authorization request: %w", err)
	}
	if !ok {
		return AuthorizeResult{Kind: ResultPage, PageError: PageRateLimited}, nil
	}
	return AuthorizeResult{Kind: kind, Handle: handle, Binding: binding}, nil
}

// resolveRedirect is the redirect URI a request will use: the presented one
// when it matches a registered URI, the registered one when none was presented
// and exactly one is registered. It must also parse (the help desk's own host
// is refused) and be on the allow-list.
func (s *Service) resolveRedirect(c Client, presented string, allow AllowList) (string, bool) {
	var target string
	switch {
	case presented == "" && len(c.RedirectURIs) == 1:
		target = c.RedirectURIs[0]
	case presented == "":
		return "", false
	default:
		if _, ok := Matches(c.RedirectURIs, presented); !ok {
			return "", false
		}
		target = presented
	}
	r, err := ParseRedirect(target, s.ownHost)
	if err != nil || !allow.Admits(r) {
		return "", false
	}
	return target, true
}

// View is what the consent page shows besides the request itself.
type View struct {
	// FirstSeen: nobody has connected this app to this help desk before.
	FirstSeen bool
	// ExistingConnections is how many connections the person already holds to
	// this app, when Lookup was given a person.
	ExistingConnections int
}

// findRequest reads a live request by handle and binding, telling "someone
// else's browser" (the handle is live, the binding is not this one) from "not
// found".
func findRequest(ctx context.Context, st Store, handle, binding string) (Request, error) {
	hh := HashSecret(handle)
	r, found, err := st.ConnectRequest(ctx, hh, HashSecret(binding))
	if err != nil {
		return Request{}, fmt.Errorf("reading authorization request: %w", err)
	}
	if !found {
		return Request{}, whyNoRequest(ctx, st, hh)
	}
	return requestOf(r), nil
}

// whyNoRequest is why a request could not be used: ErrOtherBrowser when the handle is
// live but the binding is not this browser's, else ErrRequestNotFound.
func whyNoRequest(ctx context.Context, st Store, handleHash string) error {
	exists, err := st.RequestHandleExists(ctx, handleHash)
	if err != nil {
		return fmt.Errorf("checking authorization request: %w", err)
	}
	if exists {
		return ErrOtherBrowser
	}
	return ErrRequestNotFound
}

// Lookup is the consent page's read: the live request the handle and the
// binding name, and, for a pending request, whether the app is new here and how
// many connections userID (the zero UUID: nobody) already holds to it.
func (s *Service) Lookup(ctx context.Context, handle, binding string, userID uuid.UUID) (Request, View, error) {
	r, err := findRequest(ctx, s.store, handle, binding)
	if err != nil {
		return Request{}, View{}, err
	}
	if r.ErrorCode != nil {
		return r, View{}, nil
	}
	var v View
	if v.FirstSeen, err = s.store.ClientFirstSeen(ctx, r.Client.ID); err != nil {
		return Request{}, View{}, fmt.Errorf("checking first use: %w", err)
	}
	if userID != uuid.Nil {
		n, err := s.store.CountGrantsForUserClient(ctx, userID, r.Client.ID)
		if err != nil {
			return Request{}, View{}, fmt.Errorf("counting connections: %w", err)
		}
		v.ExistingConnections = int(n)
	}
	return r, v, nil
}

// ApproveInput is a person's Allow.
type ApproveInput struct {
	Handle, Binding string
	UserID          uuid.UUID
	// SessionID is the session the person approved from, as the middleware
	// authenticated it. The approval re-reads it under the account's row.
	SessionID string
	// ShownRole is the role the page showed. The person approved the wording
	// for that role.
	ShownRole user.Role
	// Scopes is what the person chose; it must be within what the app asked.
	Scopes []string
	// DisconnectOlder also deletes the person's other connections to this app.
	DisconnectOlder bool
	Allow           AllowList
}

// Approve is the whole of "Allow": one transaction that locks the person,
// checks the request, the role, the scopes and the allow-list, makes the
// connection and the single-use code, marks the app used and audits it. It
// returns where to send the browser. Errors: ErrRequestNotFound,
// ErrOtherBrowser, ErrUserNotEligible, ErrSessionEnded, ErrRoleChanged,
// ErrInvalidScope, ErrRedirectNotAllowed, ErrTooManyConnections.
//
// The session is checked again after the row is locked: every change that ends
// a person's connections ends their sessions in the same transaction, under the
// same row, so an approval that queued behind one finds its session gone and
// makes nothing. Without that check it would make a connection right after the
// recovery that was meant to end it.
func (s *Service) Approve(ctx context.Context, in ApproveInput) (string, error) {
	chosen, err := chosenScopes(in.Scopes)
	if err != nil {
		return "", err
	}
	code, codeHash, err := NewSecret("")
	if err != nil {
		return "", err
	}
	var redirect string
	err = s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		locked, found, err := st.LockUser(ctx, in.UserID)
		if err != nil {
			return fmt.Errorf("locking person: %w", err)
		}
		if !found {
			return ErrUserNotEligible
		}
		live, err := st.SessionLive(ctx, in.SessionID, in.UserID)
		if err != nil {
			return fmt.Errorf("checking the approving session: %w", err)
		}
		if !live {
			return ErrSessionEnded
		}
		role := user.Role(locked.Role)
		r, err := findRequest(ctx, st, in.Handle, in.Binding)
		if err != nil {
			return err
		}
		if r.ErrorCode != nil {
			return ErrRequestNotFound // an error request is dismissed, never approved
		}
		if role != in.ShownRole {
			return ErrRoleChanged
		}
		for _, sc := range chosen {
			if !contains(r.Scopes, sc) {
				return fmt.Errorf("%w: more than the app asked for", ErrInvalidScope)
			}
		}
		red, err := ParseRedirect(r.RedirectURI, s.ownHost)
		if err != nil || !in.Allow.Admits(red) {
			return ErrRedirectNotAllowed
		}

		now := s.now()
		if in.DisconnectOlder {
			old, err := st.DeleteGrantsForUserClient(ctx, in.UserID, r.Client.ID)
			if err != nil {
				return fmt.Errorf("replacing older connections: %w", err)
			}
			for _, d := range old {
				state := grantState(r.Client, redirectOf(d.RedirectURI), d.Scopes, in.UserID)
				if err := au.Create(ctx, revokedEntry(now, in.UserID, d.ID, state, ReasonReplaced)); err != nil {
					return fmt.Errorf("auditing replaced connection: %w", err)
				}
			}
		}
		g := NewGrant{
			ID: uuid.New(), UserID: in.UserID, ClientRowID: r.Client.ID, Scopes: chosen,
			Resource: r.Resource, RedirectURI: r.RedirectURI, TTL: GrantTTL,
		}
		ok, err := st.InsertGrant(ctx, g, MaxGrantsPerUser)
		if err != nil {
			return fmt.Errorf("creating connection: %w", err)
		}
		if !ok {
			return ErrTooManyConnections
		}
		ok, err = st.ApproveRequest(ctx, Approval{
			HandleHash: HashSecret(in.Handle), BindingHash: HashSecret(in.Binding),
			UserID: in.UserID, GrantID: g.ID, Scopes: chosen,
			CodeHash: codeHash, CodeTTL: CodeTTL,
		})
		if err != nil {
			return fmt.Errorf("approving request: %w", err)
		}
		if !ok {
			return ErrRequestNotFound
		}
		if err := st.MarkClientUsed(ctx, r.Client.ID); err != nil {
			return fmt.Errorf("marking client used: %w", err)
		}
		state := grantState(r.Client, red, chosen, in.UserID)
		if err := au.Create(ctx, approvedEntry(now, in.UserID, g.ID, state)); err != nil {
			return fmt.Errorf("auditing approval: %w", err)
		}

		p := url.Values{"code": {code}, "iss": {s.issuer}}
		if r.State != nil {
			p.Set("state", *r.State)
		}
		redirect = RedirectTo(r.RedirectURI, p)
		return nil
	})
	if err != nil {
		return "", err
	}
	return redirect, nil
}

// chosenScopes is what the person ticked, as a set in Grantable order with
// write implying read; none, or anything not grantable, is ErrInvalidScope.
func chosenScopes(in []string) ([]string, error) {
	var read, write bool
	for _, sc := range in {
		switch sc {
		case "tickets:read":
			read = true
		case "tickets:write":
			write = true
		default:
			return nil, fmt.Errorf("%w: not a grantable scope", ErrInvalidScope)
		}
	}
	if !read && !write {
		return nil, fmt.Errorf("%w: none chosen", ErrInvalidScope)
	}
	return scopeSet(read, write), nil
}

func contains(set []string, v string) bool {
	for _, s := range set {
		if s == v {
			return true
		}
	}
	return false
}

// Deny deletes the request and returns the refusal the app hears: the redirect
// URI with error=access_denied, state and iss. The person chose it, so it is a
// redirect for any client, because the request it answers was vetted and the
// redirect URI matched exactly when it was stored, and it is still on the
// allow-list (read again here: a request made before an administrator narrowed
// the list sends no click to an address it now refuses). Errors:
// ErrRequestNotFound (an error request too: it is dismissed by following its
// link, never denied), ErrOtherBrowser, ErrRedirectNotAllowed (the request is
// left to expire).
func (s *Service) Deny(ctx context.Context, handle, binding string, allow AllowList) (string, error) {
	r, err := findRequest(ctx, s.store, handle, binding)
	if err != nil {
		return "", err
	}
	if r.ErrorCode != nil {
		return "", ErrRequestNotFound
	}
	if red, err := ParseRedirect(r.RedirectURI, s.ownHost); err != nil || !allow.Admits(red) {
		return "", ErrRedirectNotAllowed
	}
	hh := HashSecret(handle)
	d, found, err := s.store.DeleteConnectRequest(ctx, hh, HashSecret(binding))
	if err != nil {
		return "", fmt.Errorf("denying request: %w", err)
	}
	if !found {
		return "", whyNoRequest(ctx, s.store, hh)
	}
	p := url.Values{"error": {"access_denied"}, "iss": {s.issuer}}
	if d.State != nil {
		p.Set("state", *d.State)
	}
	return RedirectTo(d.RedirectURI, p), nil
}

// LookupToken finds the live access token raw and its owner, for the request
// that presented it. A string that is not an access token, an unknown one, an
// expired one, and one whose owner is disabled, deleted or a service account
// are all ErrNotFound: the Service decides, so no caller can forget to.
func (s *Service) LookupToken(ctx context.Context, raw string) (TokenOwner, error) {
	if !strings.HasPrefix(raw, AccessPrefix) {
		return TokenOwner{}, ErrNotFound
	}
	t, found, err := s.store.LookupToken(ctx, HashSecret(raw))
	if err != nil {
		return TokenOwner{}, fmt.Errorf("looking up token: %w", err)
	}
	if !found || t.Disabled || t.Deleted || t.ServiceAccount {
		return TokenOwner{}, ErrNotFound
	}
	return t, nil
}

// Touch records that a connection was just used.
func (s *Service) Touch(ctx context.Context, grantID uuid.UUID) error {
	if err := s.store.TouchGrant(ctx, grantID); err != nil {
		return fmt.Errorf("touching connection: %w", err)
	}
	return nil
}
