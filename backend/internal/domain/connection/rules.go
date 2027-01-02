// Package connection is the domain of MCP connections (1.3.0): a person
// approves an AI assistant in the browser, and the assistant gets its own
// short-lived, refreshable, revocable token that acts as that person on /mcp
// only. See DESIGN.md, "MCP connections: OAuth authorization code with PKCE".
//
// This file holds the pure rules: no clock, no database, no HTTP. Randomness
// comes from crypto/rand in NewSecret and NewClientID only.
package connection

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

const (
	AccessTTL        = time.Hour
	RefreshTTL       = 30 * 24 * time.Hour
	RefreshGrace     = 10 * time.Second
	GrantTTL         = 90 * 24 * time.Hour
	CodeTTL          = 60 * time.Second
	RequestTTL       = 10 * time.Minute
	MaxGrantsPerUser = 20
	MaxUnusedClients = 1000
	// Live authorization requests (error requests too) one origin may hold: per
	// app, and in all. The origin is the limiter's key (the address, or the /64
	// of an IPv6 one), so one address cannot lock the others out of an app.
	MaxPendingPerOriginClient = 10
	MaxPendingPerOrigin       = 100
	// MaxPendingTotal is a last-resort row bound, not a control: it is far above
	// what any honest desk holds, because a low global cap lets a few addresses
	// pin it and refuse every connection for everyone.
	MaxPendingTotal = 100000
	// maxOriginKey is the longest origin key stored; a longer one is hashed.
	maxOriginKey  = 100
	AccessPrefix  = "ghd_at_"
	RefreshPrefix = "ghd_rt_"
)

// Limits the rules enforce on what a registrant or an app sends.
const (
	maxRedirectBytes = 2000
	maxRedirectURIs  = 10
	maxNameRunes     = 100
	maxSoftwareBytes = 200
	maxStateBytes    = 1024
	challengeLen     = 43 // BASE64URL of a SHA-256
	verifierMin      = 43
	verifierMax      = 128
	clientIDPrefix   = "ghd_pc_"
)

// ResourcePath is where the stored audience of every connection points.
const resourcePath = "/mcp"

var (
	// ErrInvalidRedirect: the URI is not one a connection may return to.
	ErrInvalidRedirect = errors.New("invalid redirect uri")
	// ErrInvalidScope: a help desk scope outside Grantable.
	ErrInvalidScope = errors.New("invalid scope")
	// ErrInvalidTarget: a resource that is not this help desk's /mcp.
	ErrInvalidTarget = errors.New("invalid target")
	// ErrInvalidName: a client name that is empty, too long or holds a control,
	// format or separator character.
	ErrInvalidName = errors.New("invalid client name")
)

// Grantable is every scope a person may grant to an app. A fresh slice each
// call, so no caller can widen it.
func Grantable() []string { return []string{"tickets:read", "tickets:write"} }

// RedirectKind says where a redirect URI sends the browser.
type RedirectKind string

const (
	// RedirectWeb is an https address on another host.
	RedirectWeb RedirectKind = "web"
	// RedirectLoopback is an app on the person's own computer (RFC 8252 7.3).
	RedirectLoopback RedirectKind = "loopback"
)

// Redirect is a vetted redirect URI. Host is lower case; for a loopback URI it
// is always "localhost", whichever of the three loopback spellings was used.
type Redirect struct {
	Raw  string
	Kind RedirectKind
	Host string
}

// ParseRedirect decides whether raw is a redirect URI a connection may use.
//
//   - Never: a fragment, userinfo, a malformed URL, more than 2,000 bytes, any
//     byte outside printable ASCII, a backslash, or a percent sign in the host.
//   - https://host[:port]/path[?query]: kind web. The host must not be the
//     help desk's own (ownHost, compared without port or case).
//   - http://127.0.0.1, http://[::1] or http://localhost, any port: kind
//     loopback. When the help desk itself runs on a loopback address (a dev
//     setup), ownHost carries its port and a loopback URI on that same port is
//     refused: it is the help desk, not an app on the person's computer.
//   - Anything else, private-use schemes and plain http on other hosts
//     included, is refused.
//
// For a new redirect, a registration or an authorization request, it also
// refuses a host the browser reads as a number that is not an address ("1.2.3.4.5",
// "example.0x", "08.1.1.1") and a label that starts with "-", so that a
// registration is never one the matcher cannot read.
func ParseRedirect(raw, ownHost string) (Redirect, error) {
	return parseRedirect(raw, ownHost, maxRedirectBytes, true)
}

// ParseStoredRedirect is ParseRedirect without the hostname refusals. It reads a
// redirect stored before they existed, and an allow-list entry, so that an
// upgrade never makes a stored list or a stored redirect unreadable. A stored
// host that ParseRedirect now refuses still fails in the matcher, which refuses
// it as a ban and fails closed on it.
func ParseStoredRedirect(raw, ownHost string) (Redirect, error) {
	return parseRedirect(raw, ownHost, maxRedirectBytes, false)
}

// parseRedirect is the shared rule. The matcher reads a presented address with
// the registration limit; a canonical ban value can be longer, so it is read
// with a larger limit by the caller.
func parseRedirect(raw, ownHost string, maxLen int, strictHosts bool) (Redirect, error) {
	bad := func(why string) (Redirect, error) {
		return Redirect{}, fmt.Errorf("%w: %s", ErrInvalidRedirect, why)
	}
	if raw == "" {
		return bad("empty")
	}
	if len(raw) > maxLen {
		return bad("too long")
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x21 || raw[i] > 0x7e {
			return bad("character outside printable ASCII")
		}
	}
	if strings.ContainsAny(raw, `#\`) {
		return bad("fragment or backslash")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return bad("malformed")
	}
	if u.Opaque != "" || u.User != nil || u.Host == "" || strings.HasSuffix(u.Host, ":") {
		return bad("no plain host")
	}
	if strings.Contains(authorityOf(raw), "%") {
		return bad("percent-encoded host")
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return bad("port")
		}
	}
	host := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "https":
		if !validHost(host) {
			return bad("host")
		}
		if strictHosts {
			if !labelsOK(host) {
				return bad("host")
			}
			if _, err := canonHost(host); err != nil {
				return bad("host") // a host the browser reads as a number that is not one
			}
		}
		if own := hostnameOf(ownHost); own != "" && host == own {
			return bad("the help desk's own host")
		}
		return Redirect{Raw: raw, Kind: RedirectWeb, Host: host}, nil
	case "http":
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return bad("plain http is for loopback only")
		}
		if isLoopbackHost(hostnameOf(ownHost)) && effectivePort(u.Port()) == effectivePort(portOf(ownHost)) {
			return bad("the help desk's own address") // a dev help desk on http://localhost:8080
		}
		return Redirect{Raw: raw, Kind: RedirectLoopback, Host: "localhost"}, nil
	}
	return bad("scheme")
}

func isLoopbackHost(h string) bool { return h == "localhost" || h == "127.0.0.1" || h == "::1" }

// portOf is the port of a "host:port" string, "" when there is none.
func portOf(h string) string {
	if _, port, err := net.SplitHostPort(strings.TrimSpace(h)); err == nil {
		return port
	}
	return ""
}

// effectivePort is port, or 80, the port of plain http, when it is absent.
func effectivePort(p string) string {
	if p == "" {
		return "80"
	}
	return p
}

// authorityOf is the part of raw between "//" and the first "/" or "?".
func authorityOf(raw string) string {
	_, rest, ok := strings.Cut(raw, "//")
	if !ok {
		return ""
	}
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		return rest[:i]
	}
	return rest
}

// hostnameOf is the lower-case host of a "host" or "host:port" string.
func hostnameOf(h string) string {
	h = strings.TrimSpace(h)
	if name, _, err := net.SplitHostPort(h); err == nil {
		h = name
	}
	return strings.ToLower(strings.Trim(h, "[]"))
}

// labelsOK: no label of a DNS name starts with "-".
func labelsOK(h string) bool {
	for _, label := range strings.Split(h, ".") {
		if strings.HasPrefix(label, "-") {
			return false
		}
	}
	return true
}

// validHost accepts a DNS name or IPv4 address in ASCII, and an IPv6 literal.
func validHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if strings.Contains(h, ":") {
		return net.ParseIP(h) != nil
	}
	if strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") || strings.HasPrefix(h, "-") || strings.Contains(h, "..") {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '.', c == '-':
		default:
			return false
		}
	}
	return true
}

// loopbackKey is a loopback URI with its port taken out: scheme, host, path and
// query are what must still match (RFC 8252 7.3). ok is false for anything that
// is not a valid loopback URI.
func loopbackKey(raw string) (string, bool) {
	r, err := ParseRedirect(raw, "")
	if err != nil || r.Kind != RedirectLoopback {
		return "", false
	}
	u, _ := url.Parse(raw)
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	rest := raw[strings.Index(raw, "//")+2:]
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		rest = rest[i:]
	} else {
		rest = ""
	}
	return "http://" + host + rest, true
}

// Matches finds the registered URI that presented stands for: an exact match,
// or, for a loopback URI, one that differs only in its port. It returns the
// registered URI. The caller keeps the presented one, port and all, as the
// place to send the browser.
func Matches(registered []string, presented string) (string, bool) {
	if presented == "" {
		return "", false
	}
	if i := slices.Index(registered, presented); i >= 0 {
		return registered[i], true
	}
	pk, ok := loopbackKey(presented)
	if !ok {
		return "", false
	}
	for _, r := range registered {
		if rk, ok := loopbackKey(r); ok && rk == pk {
			return r, true
		}
	}
	return "", false
}

// HashKey is the form of a redirect URI that identifies a client: a loopback
// URI without its port (an app that picks a random port each run is one
// client), anything else as it is.
func HashKey(uri string) string {
	if k, ok := loopbackKey(uri); ok {
		return k
	}
	return uri
}

// Scopes reads the space-separated scope of an authorize request.
//
// tickets:read and tickets:write are kept, write implies read, and strings that
// are not help desk scopes at all (openid, offline_access, anything unknown)
// are ignored. A help desk scope outside Grantable, such as settings:write, is
// ErrInvalidScope. Nothing left means both.
func Scopes(raw string) ([]string, error) {
	read, write, seen, err := parseScopes(raw)
	if err != nil {
		return nil, err
	}
	if !seen {
		return Grantable(), nil
	}
	return scopeSet(read, write), nil
}

// parseScopes is the reading Scopes and a refresh's narrowing share. seen is
// false when no grantable scope was named.
func parseScopes(raw string) (read, write, seen bool, err error) {
	for _, f := range strings.Fields(raw) {
		if _, perr := auth.ParseScope(f); perr != nil {
			continue // not a help desk scope: ignored
		}
		switch f {
		case "tickets:read":
			read = true
		case "tickets:write":
			write = true
		default:
			return false, false, false, fmt.Errorf("%w: %s", ErrInvalidScope, f)
		}
	}
	return read, write, read || write, nil
}

// scopeSet is the grantable scopes for a read flag and a write flag, in
// Grantable order; write implies read.
func scopeSet(read, write bool) []string {
	var out []string
	if read || write {
		out = append(out, "tickets:read")
	}
	if write {
		out = append(out, "tickets:write")
	}
	return out
}

// Resource turns the resource a request named into the one stored audience,
// issuer + "/mcp". It accepts the issuer, /mcp, /mcp/ and /mcp/sse, with case
// in scheme and host ignored and the default port dropped, and an absent
// resource. Anything else is ErrInvalidTarget.
func Resource(issuer, presented string) (string, error) {
	stored := strings.TrimSuffix(issuer, "/") + resourcePath
	if presented == "" {
		return stored, nil
	}
	bad := fmt.Errorf("%w", ErrInvalidTarget)
	u, err := url.Parse(presented)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || strings.Contains(presented, "#") {
		return "", bad
	}
	want, err := url.Parse(issuer)
	if err != nil || originOf(u) != originOf(want) {
		return "", bad
	}
	switch u.EscapedPath() {
	case "", "/", "/mcp", "/mcp/", "/mcp/sse":
		return stored, nil
	}
	return "", bad
}

// originOf is scheme://host[:port] in lower case with the default port dropped.
func originOf(u *url.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		host += ":" + port
	}
	return scheme + "://" + host
}

// VerifyPKCE reports whether BASE64URL(SHA256(verifier)) equals challenge, in
// constant time. A verifier outside RFC 7636's 43 to 128 unreserved characters
// never verifies.
func VerifyPKCE(challenge, verifier string) bool {
	if len(verifier) < verifierMin || len(verifier) > verifierMax {
		return false
	}
	for i := 0; i < len(verifier); i++ {
		c := verifier[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '.', c == '_', c == '~':
		default:
			return false
		}
	}
	sum := sha256.Sum256([]byte(verifier))
	want := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(want), []byte(challenge)) == 1
}

// validChallenge reports whether c is shaped like a S256 challenge.
func validChallenge(c string) bool {
	if len(c) != challengeLen {
		return false
	}
	for i := 0; i < len(c); i++ {
		b := c[i]
		switch {
		case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9', b == '-', b == '_':
		default:
			return false
		}
	}
	return true
}

// NewSecret makes prefix + 32 random bytes in unpadded base64url, and its
// SHA-256 (hex), which is all that is stored. The prefix is part of what is
// hashed: HashSecret(raw) is the lookup key. An empty prefix is a code, a
// handle or a binding.
func NewSecret(prefix string) (raw, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", fmt.Errorf("generating secret: %w", err)
	}
	raw = prefix + base64.RawURLEncoding.EncodeToString(b)
	return raw, HashSecret(raw), nil
}

// HashSecret is the SHA-256 (hex) of a token, code, handle or binding value as
// it was handed out.
func HashSecret(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// NewClientID makes a public client id: "ghd_pc_" and 32 lower-case hex digits.
// It is public, not a secret.
func NewClientID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating client id: %w", err)
	}
	return clientIDPrefix + hex.EncodeToString(b), nil
}

// validText is the one character rule for everything a registrant types that a
// page or a list shows back (names, software_id, software_version): valid UTF-8,
// no NUL, none of Unicode general category Cc, Cf, Zl or Zp (controls,
// zero-width and bidirectional marks, line and paragraph separators), and no
// space but U+0020. Those are how one app dresses as another on a consent page.
func validText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == 0 || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) ||
			(unicode.Is(unicode.Zs, r) && r != ' ') {
			return false
		}
	}
	return true
}

// inked reports whether a character can be seen on its own: a letter, digit,
// mark of punctuation or symbol that is not one of the few that draw nothing.
func inked(r rune) bool {
	return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S) &&
		!unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) && r != 0x2800
}

// ValidName trims a client's name and checks it: 1 to 100 characters, all
// passing validText, at least one of them visible.
func ValidName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !validText(s) {
		return "", fmt.Errorf("%w: not valid text (UTF-8, no control, format, separator or special space characters)", ErrInvalidName)
	}
	if !strings.ContainsFunc(s, inked) {
		return "", fmt.Errorf("%w: nothing visible in it", ErrInvalidName)
	}
	if n := utf8.RuneCountInString(s); n < 1 || n > maxNameRunes {
		return "", fmt.Errorf("%w: length", ErrInvalidName)
	}
	return s, nil
}

// validClientID reports whether id is shaped like one this help desk hands out:
// "ghd_pc_" and 32 lower-case hex digits. Anything else is an unknown client and
// never reaches a query.
func validClientID(id string) bool {
	if len(id) != len(clientIDPrefix)+32 || !strings.HasPrefix(id, clientIDPrefix) {
		return false
	}
	for i := len(clientIDPrefix); i < len(id); i++ {
		c := id[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// MetadataHash is the key that makes one registration one client: the SHA-256
// (hex) of the canonical metadata. The redirect URIs go in as HashKey forms
// (loopback ports out), sorted and without repeats, so the order a client lists
// them in, and the port it picked this run, do not matter.
func MetadataHash(name *string, uris []string, swID, swVer *string) string {
	keys := make([]string, 0, len(uris))
	for _, u := range uris {
		keys = append(keys, HashKey(u))
	}
	sort.Strings(keys)
	keys = slices.Compact(keys)
	b, _ := json.Marshal(struct {
		N *string  `json:"n"`
		U []string `json:"u"`
		S *string  `json:"s"`
		V *string  `json:"v"`
	}{name, keys, swID, swVer})
	return HashSecret(string(b))
}

// RedirectTo appends params to uri, with ? or & as uri needs. Values are
// escaped. It is how every authorization response is built.
func RedirectTo(uri string, params url.Values) string {
	if len(params) == 0 {
		return uri
	}
	sep := "&"
	switch {
	case !strings.Contains(uri, "?"):
		sep = "?"
	case strings.HasSuffix(uri, "?"), strings.HasSuffix(uri, "&"):
		sep = ""
	}
	return uri + sep + params.Encode()
}
