package connection

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Bans are the administrator's block-list of apps (DESIGN, #886). A ban is a
// place an app returns to; an app is blocked when any address it registered is
// inside any ban. This file is pure: no clock, no database, no HTTP.

// MatchKind says which addresses a ban covers.
type MatchKind string

const (
	// MatchDomain: the registrable domain and every host under it.
	MatchDomain MatchKind = "domain"
	// MatchHost: exactly this host, any port and path.
	MatchHost MatchKind = "host"
	// MatchPath: this host and a prefix of its plain path, whole segments only.
	MatchPath MatchKind = "path"
	// MatchURI: exactly this address, once canonical.
	MatchURI MatchKind = "uri"
)

// Ban is one block. Value is canonical (see NewBan): a host for domain and host,
// host and plain path joined by "/" for path, the canonical address for uri.
type Ban struct {
	Kind  MatchKind
	Value string
}

// The page code and sentences that show a refusal. The text never says which
// ban matched or repeats the address presented.
const (
	// LoopbackBanWarning is what the dialog says before a loopback uri ban.
	LoopbackBanWarning = "This blocks every app on this computer that returns to this path (on any port). An app can come back by using a different path."
	// PageBlocked is the /connect?error= code for a blocked app.
	PageBlocked = "blocked"
	// BlockedText is the OAuth error description an app hears.
	BlockedText = "this app is blocked by the administrator of this help desk"
	// BlockedPageText is what a person is told at the consent page.
	BlockedPageText = "An administrator of this help desk has blocked this app."
	// BlockedPageAsk is the page's full sentence, with advice to ask.
	BlockedPageAsk = BlockedPageText + " Ask them if you think this is a mistake."
)

var (
	// ErrAppBlocked: the app is blocked by a ban.
	ErrAppBlocked = errors.New(BlockedText)
	// ErrInvalidBan: a value that cannot stand as a ban of its kind.
	ErrInvalidBan = errors.New("invalid ban")
	// ErrLoopbackMatcher: a loopback address takes the uri matcher only.
	ErrLoopbackMatcher = errors.New("a loopback address can be banned by uri only")
)

// sharedHosting are suffixes under which anyone may register a name, that the
// vendored public suffix list does not isolate, so RegistrableDomain gives one
// tenant's name for every tenant. A domain ban on one of them, or on a name
// under one, is refused. Suffixes the list does isolate need no entry: their
// tenants already have their own registrable domain. Company domains that host
// no tenants are not here. The list cannot be complete: a suffix nobody has
// listed is not refused until it is added, so each new tenant suffix must go in
// here when it is found.
var sharedHosting = map[string]bool{
	"amazonaws.com": true, "atlassian.net": true, "azure.com": true,
	"azurecontainerapps.io": true, "b-cdn.net": true, "codesandbox.io": true,
	"devtunnels.ms": true, "fastly.net": true, "force.com": true, "github.dev": true,
	"gitpod.io": true, "glitch.me": true, "googleusercontent.com": true, "gradio.live": true,
	"herokudns.com": true, "koyeb.app": true, "lhr.life": true, "loca.lt": true,
	"modal.run": true, "n8n.cloud": true, "nip.io": true, "qoddiapp.com": true,
	"railway.app": true, "run.app": true, "serveo.net": true, "sharepoint.com": true,
	"sslip.io": true, "stackblitz.io": true, "surge.sh": true, "webcontainer.io": true,
	"wordpress.com": true, "zendesk.com": true,
}

// sharedHost: d is a shared-hosting suffix, compared as a whole name. The caller
// passes the registrable domain, which for a tenant is the suffix itself.
func sharedHost(d string) bool { return sharedHosting[d] }

// RegistrableDomain is the part of a host its owner registered, from the public
// suffix list WITH its private entries, so a tenant of a shared host
// (evil.github.io) is the tenant and not the service. An address, a host that is
// itself a suffix and a single label have none. The caller passes a lower-case
// host.
func RegistrableDomain(host string) string {
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return ""
	}
	return d
}

// address is a presented redirect URI, reduced to what the matchers compare.
type address struct {
	loopback bool
	host     string   // canonical host, no brackets; "localhost" for loopback
	plain    bool     // the raw path is plain (see plainPath); web only
	segs     []string // the segments of a plain path; the path keys come from these
	uri      string   // canonical exact address
}

// parseAddress vets raw with ParseRedirect (no own host) and canonicalises it.
// Its errors never repeat raw.
func parseAddress(raw string) (address, error) {
	return parseAddressLimit(raw, maxRedirectBytes)
}

// maxBanBytes bounds a uri ban's value, presented or canonical. Canonical form
// can grow a few bytes over the presented address (a "/" for an empty path, a
// host spelled as a number or "localhost"), so a presented address at the
// registration limit must still be bannable and its ban must re-vet to itself.
const maxBanBytes = maxRedirectBytes + 64

// parseAddressLimit is parseAddress with the length limit given.
func parseAddressLimit(raw string, maxLen int) (address, error) {
	if _, err := parseRedirect(raw, "", maxLen, true); err != nil {
		return address{}, err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return address{}, fmt.Errorf("%w: malformed", ErrInvalidRedirect)
	}
	host, err := canonHost(u.Hostname())
	if err != nil {
		return address{}, err
	}
	// The path and query: everything after the authority, "/" when empty.
	rest := raw[strings.Index(raw, "//")+2:]
	pq := ""
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		pq = rest[i:]
	}
	if pq == "" || pq[0] == '?' {
		pq = "/" + pq
	}
	path, query, hasQuery := strings.Cut(pq, "?")
	pq = canonPathQuery(path, query, hasQuery)

	if isLoopback(host) {
		return address{loopback: true, host: "localhost", uri: "http://localhost" + pq}, nil
	}
	port := ""
	if p := u.Port(); p != "" {
		n, _ := strconv.Atoi(p) // ParseRedirect vetted the range
		if n != 443 {
			port = ":" + strconv.Itoa(n)
		}
	}
	bracketed := host
	if strings.Contains(host, ":") {
		bracketed = "[" + host + "]"
	}
	return address{
		host:  host,
		plain: plainPath(path),
		segs:  plainSegs(path),
		uri:   u.Scheme + "://" + bracketed + port + pq,
	}, nil
}

// canonPathQuery is the path and query of an exact address. The path has its
// dot segments removed as the WHATWG URL parser removes them; nothing is
// re-encoded. A query loses trailing "&", and an empty query loses its "?", so
// "?" and "&" alone name the same address.
func canonPathQuery(path, query string, hasQuery bool) string {
	pq := browserPath(path)
	if q := strings.TrimRight(query, "&"); hasQuery && q != "" {
		pq += "?" + q
	}
	return pq
}

// dotSegment says whether a path segment is "." or ".." in any spelling a
// browser takes as one: the literal dots and their %2e forms, any case.
func dotSegment(seg string) (single, double bool) {
	switch strings.ToLower(seg) {
	case ".", "%2e":
		return true, false
	case "..", ".%2e", "%2e.", "%2e%2e":
		return false, true
	}
	return false, false
}

// browserPath removes dot segments from an absolute path as the WHATWG URL
// parser does. No percent-decoding: "%2f" stays inside its segment.
func browserPath(p string) string {
	segs := strings.Split(p, "/")[1:]
	var out []string
	for i, seg := range segs {
		last := i == len(segs)-1
		single, double := dotSegment(seg)
		switch {
		case single:
			if last {
				out = append(out, "")
			}
		case double:
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, seg)
		}
	}
	return "/" + strings.Join(out, "/")
}

// canonHost is a host as a browser reads it: lower case, an IPv6 literal in its
// short form with an IPv4-mapped address shown as IPv4, and a host the browser
// reads as an IPv4 address ("ends in a number", WHATWG) in dotted decimal. Any
// other host is returned lower-cased. The input has no brackets.
func canonHost(h string) (string, error) {
	h = strings.ToLower(h)
	if strings.Contains(h, "%") {
		return "", fmt.Errorf("%w: host", ErrInvalidRedirect)
	}
	if strings.Contains(h, ":") {
		a, err := netip.ParseAddr(h)
		if err != nil {
			return "", fmt.Errorf("%w: host", ErrInvalidRedirect)
		}
		return a.Unmap().String(), nil
	}
	if !endsInNumber(h) {
		return h, nil
	}
	return parseIPv4(h)
}

// endsInNumber: the last label is decimal digits, or 0x and hex digits, however
// many (WHATWG). A label that is all digits and too long for a number still ends
// in one, and is refused by parseIPv4.
func endsInNumber(h string) bool {
	last := h[strings.LastIndexByte(h, '.')+1:]
	if hex, ok := strings.CutPrefix(last, "0x"); ok {
		return allIn(hex, "0123456789abcdef")
	}
	return last != "" && allIn(last, "0123456789")
}

// allIn reports whether s is made only of the bytes in set (true for "").
func allIn(s, set string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !strings.ContainsRune(set, r) }) < 0
}

// parseIPv4 reads a host as the WHATWG IPv4 parser does: up to four parts, each
// decimal, octal (leading 0) or hex (0x), the last filling the remaining bytes.
func parseIPv4(h string) (string, error) {
	bad := fmt.Errorf("%w: host", ErrInvalidRedirect)
	parts := strings.Split(h, ".")
	if len(parts) > 4 {
		return "", bad
	}
	nums := make([]uint64, len(parts))
	for i, p := range parts {
		n, err := ipv4Part(p)
		if err != nil {
			return "", bad
		}
		nums[i] = n
	}
	last := len(nums) - 1
	for _, n := range nums[:last] {
		if n > 255 {
			return "", bad
		}
	}
	if nums[last] >= 1<<(8*(5-len(nums))) {
		return "", bad
	}
	var ip uint32
	for i, n := range nums[:last] {
		ip += uint32(n) << (8 * (3 - i))
	}
	ip += uint32(nums[last])
	return netip.AddrFrom4([4]byte{byte(ip >> 24), byte(ip >> 16), byte(ip >> 8), byte(ip)}).String(), nil
}

// ipv4Part is one part of parseIPv4.
func ipv4Part(p string) (uint64, error) {
	if p == "" {
		return 0, errors.New("empty part")
	}
	radix := 10
	switch {
	case len(p) >= 2 && p[:2] == "0x":
		radix, p = 16, p[2:]
	case len(p) >= 2 && p[0] == '0':
		radix, p = 8, p[1:]
	}
	if p == "" {
		return 0, nil
	}
	return strconv.ParseUint(p, radix, 64)
}

// isLoopback: localhost, or an address in 127/8 or ::1 (canonical host).
func isLoopback(h string) bool {
	if h == "localhost" {
		return true
	}
	a, err := netip.ParseAddr(h)
	return err == nil && a.IsLoopback()
}

// isIP: a canonical host that is an address.
func isIP(h string) bool {
	_, err := netip.ParseAddr(h)
	return err == nil
}

// plainPath reports whether an address's raw path is plain: only unreserved
// characters, sub-delims other than ";", and "/" separators, with no "%", no
// "\\", no empty segment ("//") and no "." or ".." segment. A plain path is
// compared segment by segment. Any other path is not compared at all: on a host
// with a path ban it is banned, since no one can say how a server would read it.
// p is the path as presented, starting with "/", before any query.
func plainPath(p string) bool {
	if !strings.HasPrefix(p, "/") || strings.Contains(p, "//") {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !isUnreserved(c) && c != '/' && strings.IndexByte("!$&'()*+,=", c) < 0 {
			return false
		}
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// plainSegs are the segments of a path (as plainPath reads it) without the
// empty one a trailing "/" leaves.
func plainSegs(p string) []string {
	var out []string
	for _, seg := range strings.Split(strings.TrimPrefix(p, "/"), "/") {
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

func isUnreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

// NewBan vets and canonicalises a ban for an administrator to store. On top of
// the form a stored ban must have (see canonBan), it refuses a domain that is not
// a registrable domain (an address, a public suffix, a shared-hosting name or a
// host with no owner). The value returned is one NewBan accepts unchanged: a
// ban that does not re-vet to itself is refused.
func NewBan(kind MatchKind, value string) (Ban, error) {
	b, err := canonBan(kind, value)
	if err != nil {
		return Ban{}, err
	}
	if kind == MatchDomain && (isIP(b.Value) || RegistrableDomain(b.Value) != b.Value || sharedHost(b.Value)) {
		return Ban{}, fmt.Errorf("%w: not a registrable domain", ErrInvalidBan)
	}
	if c, err := canonBan(b.Kind, b.Value); err != nil || c != b {
		return Ban{}, fmt.Errorf("%w: not a fixed point", ErrInvalidBan)
	}
	return b, nil
}

// canonBan is the form of a ban: a known kind, a canonical host that is not a
// loopback name or address (except for uri), a plain path with at least one
// segment, and a uri that is canonical within maxBanBytes. It applies no policy.
func canonBan(kind MatchKind, value string) (Ban, error) {
	switch kind {
	case MatchDomain, MatchHost:
		h, err := hostValue(value)
		if err != nil {
			return Ban{}, err
		}
		if isLoopback(h) {
			return Ban{}, ErrLoopbackMatcher
		}
		return Ban{Kind: kind, Value: h}, nil
	case MatchPath:
		host, rest, ok := strings.Cut(value, "/")
		if !ok || !plainPath("/"+rest) {
			return Ban{}, fmt.Errorf("%w: path", ErrInvalidBan)
		}
		h, err := hostValue(host)
		if err != nil {
			return Ban{}, err
		}
		if isLoopback(h) {
			return Ban{}, ErrLoopbackMatcher
		}
		segs := plainSegs("/" + rest)
		if len(segs) == 0 {
			return Ban{}, fmt.Errorf("%w: path has no segment", ErrInvalidBan)
		}
		return Ban{Kind: kind, Value: h + "/" + strings.Join(segs, "/")}, nil
	case MatchURI:
		a, err := parseAddressLimit(value, maxBanBytes)
		if err != nil {
			return Ban{}, fmt.Errorf("%w: not a redirect address", ErrInvalidBan)
		}
		return Ban{Kind: kind, Value: a.uri}, nil
	}
	return Ban{}, fmt.Errorf("%w: unknown matcher", ErrInvalidBan)
}

// hostValue lower-cases a host and returns its canonical form, or ErrInvalidBan
// when it is not a host a ban can name.
func hostValue(v string) (string, error) {
	v = strings.ToLower(v)
	if !validHost(v) {
		return "", fmt.Errorf("%w: host", ErrInvalidBan)
	}
	h, err := canonHost(v)
	if err != nil {
		return "", fmt.Errorf("%w: host", ErrInvalidBan)
	}
	return h, nil
}

// BanKey identifies one candidate ban: SHA-256 of its kind, a zero byte and its
// canonical value. oauth_app_bans.match_key is the same rule in SQL (PR 2), so
// the form is pinned by TestBanKey_Golden. A check compares keys, so its cost
// does not grow with the number of bans in force (#886 amendment).
type BanKey [32]byte

// Key is the key of a ban. The value must be canonical, as NewBan gives it.
func (b Ban) Key() BanKey {
	return BanKey(sha256.Sum256([]byte(string(b.Kind) + "\x00" + b.Value)))
}

// BanLookup is everything that could ban a set of addresses: the keys of their
// candidate bans, and the hosts presented with a path that is not plain. A path
// that is not plain is banned by any path ban on its host (fail closed).
type BanLookup struct {
	Keys  []BanKey
	Hosts []string
}

// LookupBans vets every address first, so an invalid one is an error and nothing
// is matched. It gives the keys that could ban them.
func LookupBans(redirectURIs ...string) (BanLookup, error) {
	addrs := make([]address, 0, len(redirectURIs))
	for _, raw := range redirectURIs {
		a, err := parseAddress(raw)
		if err != nil {
			return BanLookup{}, err
		}
		addrs = append(addrs, a)
	}
	var l BanLookup
	for _, a := range addrs {
		a.lookup(&l)
	}
	return l, nil
}

// lookup appends the keys of one address: its uri; a loopback address stops
// there. Otherwise its host, then the domain of the host and of each parent
// (a.b.c, b.c, c), then one path key per depth of a plain path. The path keys
// come from one running hash fed with the host and then "/" and each segment,
// and Sum at each depth, so no prefix string is built. A path that is not plain
// has no path key; its host goes in Hosts.
func (a address) lookup(l *BanLookup) {
	l.Keys = append(l.Keys, Ban{MatchURI, a.uri}.Key())
	if a.loopback {
		return
	}
	l.Keys = append(l.Keys, Ban{MatchHost, a.host}.Key())
	for h := a.host; ; {
		l.Keys = append(l.Keys, Ban{MatchDomain, h}.Key())
		i := strings.IndexByte(h, '.')
		if i < 0 {
			break
		}
		h = h[i+1:]
	}
	if !a.plain {
		l.Hosts = append(l.Hosts, a.host)
		return
	}
	run := sha256.New()
	run.Write([]byte("path\x00" + a.host))
	for _, seg := range a.segs {
		run.Write([]byte("/" + seg))
		l.Keys = append(l.Keys, sumKey(run))
	}
}

// sumKey is the hash so far, without changing its state.
func sumKey(h hash.Hash) BanKey {
	var k BanKey
	copy(k[:], h.Sum(nil))
	return k
}

// BanSet is the bans in force, in memory: their keys, and the hosts that carry a
// path ban.
type BanSet struct {
	keys      map[BanKey]bool
	pathHosts map[string]bool
}

// NewBanSet indexes the bans. It does not vet them: a stored ban that is not in
// canonical form has a key no address gives, so it matches nothing.
func NewBanSet(bans ...Ban) BanSet {
	s := BanSet{keys: map[BanKey]bool{}, pathHosts: map[string]bool{}}
	for _, b := range bans {
		s.keys[b.Key()] = true
		if b.Kind == MatchPath {
			h, _, _ := strings.Cut(b.Value, "/")
			s.pathHosts[h] = true
		}
	}
	return s
}

// Blocks reports whether one of the addresses' keys is in force, or one of its
// non-plain paths is on a host with a path ban.
func (s BanSet) Blocks(l BanLookup) bool {
	for _, k := range l.Keys {
		if s.keys[k] {
			return true
		}
	}
	for _, h := range l.Hosts {
		if s.pathHosts[h] {
			return true
		}
	}
	return false
}

// Offer is what one registered address offers an administrator: the domain, host,
// path segments and exact uri that NewBan accepts for it. A field is empty (or nil
// for Path) when the address offers no ban of that kind.
type Offer struct {
	RedirectURI string
	Domain      string
	Host        string
	Path        []string
	URI         string
}

// Offers gives one offer per address, in order. An address that does not parse
// is an error.
func Offers(redirectURIs ...string) ([]Offer, error) {
	out := make([]Offer, 0, len(redirectURIs))
	for _, raw := range redirectURIs {
		a, err := parseAddress(raw)
		if err != nil {
			return nil, err
		}
		o := Offer{RedirectURI: raw}
		if _, err := NewBan(MatchDomain, RegistrableDomain(a.host)); err == nil {
			o.Domain = RegistrableDomain(a.host)
		}
		if _, err := NewBan(MatchHost, a.host); err == nil {
			o.Host = a.host
		}
		if a.plain && len(a.segs) > 0 {
			if _, err := NewBan(MatchPath, a.host+"/"+strings.Join(a.segs, "/")); err == nil {
				o.Path = a.segs
			}
		}
		if _, err := NewBan(MatchURI, a.uri); err == nil {
			o.URI = a.uri
		}
		out = append(out, o)
	}
	return out, nil
}

// ChooseBan is the ban an administrator picks from one address's offer. For a path
// the depth is 1 to the number of segments; for the other kinds it must be 0. The
// browser sends a position, never a value, so every value is derived here. It
// calls NewBan once.
func ChooseBan(redirectURI string, kind MatchKind, depth int) (Ban, error) {
	a, err := parseAddress(redirectURI)
	if err != nil {
		return Ban{}, err
	}
	if kind != MatchPath && depth != 0 {
		return Ban{}, fmt.Errorf("%w: a depth is for a path ban only", ErrInvalidBan)
	}
	if a.loopback && kind != MatchURI {
		return Ban{}, ErrLoopbackMatcher
	}
	switch kind {
	case MatchURI:
		return NewBan(kind, a.uri)
	case MatchDomain:
		return NewBan(kind, RegistrableDomain(a.host))
	case MatchHost:
		return NewBan(kind, a.host)
	case MatchPath:
		if !a.plain || depth < 1 || depth > len(a.segs) {
			return Ban{}, fmt.Errorf("%w: path depth", ErrInvalidBan)
		}
		return NewBan(kind, a.host+"/"+strings.Join(a.segs[:depth], "/"))
	}
	return Ban{}, fmt.Errorf("%w: unknown matcher", ErrInvalidBan)
}
