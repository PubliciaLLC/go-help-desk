package connection

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// MaxAllowListEntries is the most entries mcp_connection_redirect_hosts may
// hold.
const MaxAllowListEntries = 50

// ErrAllowListUnreadable: the stored allow-list cannot be read or parsed.
// Callers answer "unavailable": an unreadable restriction must never become no
// restriction.
var ErrAllowListUnreadable = errors.New("redirect allow-list unreadable")

// AllowList is the administrator's list of places an app may return to
// (mcp_connection_redirect_hosts), parsed once per request from the setting.
// The zero value is no restriction.
type AllowList struct {
	exact    []string // absolute redirect URIs
	prefixes []string // absolute URIs ending in "/"
	hosts    []string // bare hosts: any https path
	loopback bool     // "localhost": every loopback form
	set      bool     // false: no restriction
}

// ParseAllowList reads the setting's raw JSON. present is false when the
// setting row is absent, which, like [], means no restriction.
//
// Each entry is one of: an absolute redirect URI (an exact match); an absolute
// URI ending in "/" (a prefix); a bare host (any https path on it, compared
// without case); or "localhost" (every loopback form). Any other entry, a value
// that is not a JSON array of strings, or more than MaxAllowListEntries entries
// is ErrAllowListUnreadable. The AllowList returned with that error admits
// nothing, so a caller that ignores the error still fails closed.
func ParseAllowList(raw []byte, present bool) (AllowList, error) {
	if !present {
		return AllowList{}, nil
	}
	unreadable := AllowList{set: true}
	bad := func(why string) (AllowList, error) {
		return unreadable, fmt.Errorf("%w: %s", ErrAllowListUnreadable, why)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	var v any
	if err := dec.Decode(&v); err != nil {
		return bad("not JSON")
	}
	if _, err := dec.Token(); err != io.EOF {
		return bad("trailing data")
	}
	entries, ok := v.([]any)
	if !ok {
		return bad("not an array")
	}
	if len(entries) > MaxAllowListEntries {
		return bad("too many entries")
	}
	var a AllowList
	for _, e := range entries {
		s, ok := e.(string)
		if !ok {
			return bad("entry is not a string")
		}
		switch {
		case strings.Contains(s, "://"):
			if _, err := ParseStoredRedirect(s, ""); err != nil {
				return bad("entry is not a redirect URI")
			}
			if strings.HasSuffix(s, "/") {
				a.prefixes = append(a.prefixes, s)
			} else {
				a.exact = append(a.exact, s)
			}
		case strings.EqualFold(s, "localhost"):
			a.loopback = true
		default:
			h := strings.ToLower(s)
			if !validHost(h) || strings.Contains(h, ":") {
				return bad("entry is not a host")
			}
			a.hosts = append(a.hosts, h)
		}
	}
	a.set = len(entries) > 0
	return a, nil
}

// Admits reports whether r is a place the list lets an app return to. An unset
// list admits everything.
//
// A prefix never admits a URI with a dot segment or an encoded dot or slash in
// its path: "https://x.example/ok/../admin" starts with "https://x.example/ok/"
// and is not under it. A loopback URI entry ignores the port, as matching does.
func (a AllowList) Admits(r Redirect) bool {
	if !a.set {
		return true
	}
	if r.Kind == RedirectLoopback {
		if a.loopback {
			return true
		}
		key := HashKey(r.Raw)
		for _, e := range a.exact {
			if k, ok := loopbackKey(e); ok && k == key {
				return true
			}
		}
		return a.underPrefix(r.Raw)
	}
	// A bare host entry admits the host on any port (r.Host is the hostname only):
	// that is what "a host" means here, and it is documented. An exact URI or a
	// prefix is how an administrator names a port.
	return slices.Contains(a.hosts, r.Host) || slices.Contains(a.exact, r.Raw) || a.underPrefix(r.Raw)
}

func (a AllowList) underPrefix(raw string) bool {
	for _, p := range a.prefixes {
		if strings.HasPrefix(raw, p) && cleanPath(raw) {
			return true
		}
	}
	return false
}

// cleanPath reports whether the path of an absolute URI has no dot segment and
// no encoded dot, slash or backslash.
func cleanPath(raw string) bool {
	_, rest, _ := strings.Cut(raw, "//")
	i := strings.Index(rest, "/")
	if i < 0 {
		return true
	}
	path := rest[i:]
	if j := strings.Index(path, "?"); j >= 0 {
		path = path[:j]
	}
	for _, seg := range strings.Split(path, "/") {
		l := strings.ToLower(seg)
		if seg == "." || seg == ".." || strings.Contains(l, "%2e") || strings.Contains(l, "%2f") || strings.Contains(l, "%5c") {
			return false
		}
	}
	return true
}
