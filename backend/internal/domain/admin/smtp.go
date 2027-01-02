package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Outgoing email (#872). Which SMTP server mail goes through, and whether
// sending is on. The environment always wins: when SMTP_HOST or SMTP_FROM is
// set, stored settings are kept but not in use. Stored settings are used only
// when the environment does not claim SMTP.
//
// Nothing here does I/O. The store runs PlanSMTPSave under its own lock, and
// the Service methods at the bottom of the file hand values to it.

// SMTPSecret is a password. It prints, logs, marshals and wraps as a redaction
// marker in every form Go offers, so a configuration that is formatted, logged
// or put in an error cannot leak it. Reveal is the one way out, and only the
// sender and the sealing store call it.
//
// The password sits behind a function, not a string field. fmt and reflection
// print a function only as an address, even through unexported fields, where a
// string field would be printed in clear. Two secrets are never DeepEqual, which
// is why the tests compare revealed values.
type SMTPSecret struct{ get func() string }

// NewSMTPSecret wraps a password. The empty string is the zero secret.
func NewSMTPSecret(v string) SMTPSecret {
	if v == "" {
		return SMTPSecret{}
	}
	return SMTPSecret{get: func() string { return v }}
}

// Reveal returns the password. Only the sender and the sealing store may call it.
func (s SMTPSecret) Reveal() string {
	if s.get == nil {
		return ""
	}
	return s.get()
}

// IsSet reports whether there is a password at all.
func (s SMTPSecret) IsSet() bool { return s.get != nil }

const redacted = "[redacted]"

func (SMTPSecret) String() string               { return redacted }
func (SMTPSecret) GoString() string             { return redacted }
func (SMTPSecret) Format(f fmt.State, _ rune)   { _, _ = f.Write([]byte(redacted)) }
func (SMTPSecret) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }
func (SMTPSecret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
func (SMTPSecret) LogValue() slog.Value         { return slog.StringValue(redacted) }

// Security is how a connection to the SMTP server is secured.
type Security string

const (
	SecurityAuto     Security = "auto"     // today's rule: port 465 is TLS, otherwise STARTTLS when offered
	SecurityStartTLS Security = "starttls" // STARTTLS is required, even with no credentials
	SecurityTLS      Security = "tls"      // implicit TLS on any port
	SecurityNone     Security = "none"     // plain, and only to a private address, with no credentials
)

// EmailSource says where the effective SMTP settings come from.
type EmailSource string

const (
	SourceNone        EmailSource = "none"
	SourceEnvironment EmailSource = "environment"
	SourceSettings    EmailSource = "settings"
)

// SMTPDefaultPort is the port when none is given.
const SMTPDefaultPort = 587

// SMTPConfig is one complete SMTP configuration, from either source, as the
// sender uses it. It is never a save input: see SMTPSettings.
type SMTPConfig struct {
	Host     string
	Port     int
	User     string
	Password SMTPSecret
	From     string
	Security Security
}

// SMTPSettings is what an administrator saves. It has no password: the password
// travels in its own parameter, so a configuration taken from the environment
// cannot carry SMTP_PASSWORD into a save.
type SMTPSettings struct {
	Host     string
	Port     int
	User     string
	From     string
	Security Security
}

// SMTPEnv is the SMTP part of the environment, as config read it.
type SMTPEnv struct {
	Host     string
	Port     int
	User     string
	Password SMTPSecret
	From     string
}

// StoredSMTP is the SMTP part of the settings table. Enabled is the switch row:
// nil when absent, which means on. PasswordStored reports a stored, non-blank
// password whether or not it opens; PasswordUnreadable means it does not open
// (sealed under another SESSION_SECRET), and then Password is empty.
type StoredSMTP struct {
	Host               string
	Port               int
	User               string
	Password           SMTPSecret
	From               string
	Security           Security
	PasswordStored     bool
	PasswordUnreadable bool
	Enabled            *bool
}

// EffectiveEmail is the one answer to "is email set up, and is it on".
type EffectiveEmail struct {
	Source EmailSource
	Config SMTPConfig // zero when Source is none
	// SwitchOn is the Send email switch. It is on unless its row says off.
	SwitchOn bool
	// EnvIncomplete names the environment variables the environment claims SMTP
	// without: SMTP_HOST, SMTP_FROM, or both. Email is off while any is listed.
	EnvIncomplete []string
	// EnvIgnored names SMTP_USER and SMTP_PASSWORD when they are set but the
	// environment does not claim SMTP, so they are not used.
	EnvIgnored []string
	// StoredOverridden is set when the environment wins and a saved host is
	// also stored: the saved settings are kept, not in use.
	StoredOverridden bool
	// PasswordUnreadable is set when the settings source's password does not open.
	PasswordUnreadable bool
}

// Configured reports whether there is a complete configuration to send with.
func (e EffectiveEmail) Configured() bool {
	return e.Source != SourceNone && len(e.EnvIncomplete) == 0 &&
		e.Config.Host != "" && e.Config.From != ""
}

// On reports whether mail is sent: a complete configuration and the switch on.
// Every caller that asks "is email on" reads this.
func (e EffectiveEmail) On() bool { return e.Configured() && e.SwitchOn }

// EffectiveSMTP decides the source and the configuration. The order is the
// rule: the environment claims SMTP when SMTP_HOST or SMTP_FROM is set (even
// half of them, which turns email off with a note), then stored settings when
// they have a host, then nothing. The switch is read the same way in every case.
func EffectiveSMTP(env SMTPEnv, st StoredSMTP) EffectiveEmail {
	e := EffectiveEmail{SwitchOn: st.Enabled == nil || *st.Enabled}

	if env.Host != "" || env.From != "" {
		e.Source = SourceEnvironment
		e.Config = SMTPConfig{
			Host: env.Host, Port: portOrDefault(env.Port), User: env.User,
			Password: env.Password, From: env.From, Security: SecurityAuto,
		}
		if env.Host == "" {
			e.EnvIncomplete = append(e.EnvIncomplete, "SMTP_HOST")
		}
		if env.From == "" {
			e.EnvIncomplete = append(e.EnvIncomplete, "SMTP_FROM")
		}
		e.StoredOverridden = st.Host != ""
		return e
	}

	if env.User != "" {
		e.EnvIgnored = append(e.EnvIgnored, "SMTP_USER")
	}
	if env.Password.IsSet() {
		e.EnvIgnored = append(e.EnvIgnored, "SMTP_PASSWORD")
	}
	if st.Host != "" {
		e.Source = SourceSettings
		e.Config = SMTPConfig{
			Host: st.Host, Port: portOrDefault(st.Port), User: st.User,
			Password: st.Password, From: st.From, Security: securityOrAuto(st.Security),
		}
		e.PasswordUnreadable = st.PasswordUnreadable
		return e
	}
	e.Source = SourceNone
	return e
}

func portOrDefault(p int) int {
	if p == 0 {
		return SMTPDefaultPort
	}
	return p
}

func securityOrAuto(s Security) Security {
	if s == "" {
		return SecurityAuto
	}
	return s
}

// SMTPFieldError says which field of an SMTP save is wrong, by a stable Code
// (the API's error code) and a sentence for the screen. It never carries a
// password.
type SMTPFieldError struct {
	Field   string
	Code    string
	Message string
}

func (e *SMTPFieldError) Error() string { return e.Field + ": " + e.Message }

func fieldErr(field, code, msg string) error {
	return &SMTPFieldError{Field: field, Code: code, Message: msg}
}

// checkSMTPAddress is the host and port rule. PlanSMTPSave runs it before Rule P,
// so a bad address is answered under its own field and not under Password.
func checkSMTPAddress(host string, port int) error {
	if _, _, err := checkSMTPHost(host); err != nil {
		return err
	}
	if port < 1 || port > 65535 {
		return fieldErr("port", "invalid_smtp_port", "The port must be between 1 and 65535.")
	}
	return nil
}

// ValidateSMTP checks a configuration before it is saved. hasPassword says
// whether a password is in effect (typed now, or kept), which the no-encryption
// rule needs. The first failing field wins, in the order the screen shows them.
// The configuration's own Password is not read here.
func ValidateSMTP(c SMTPConfig, hasPassword bool) error {
	if err := checkSMTPAddress(c.Host, c.Port); err != nil {
		return err
	}
	lit, isLiteral, err := checkSMTPHost(c.Host)
	if err != nil {
		return err
	}
	if _, err := CanonicalSMTPFrom(c.From); err != nil {
		return err
	}
	if utf8.RuneCountInString(c.User) > 255 || containsControl(c.User) {
		return fieldErr("user", "invalid_smtp_user", "The user name is at most 255 characters and has no control characters.")
	}
	switch c.Security {
	case SecurityAuto, SecurityStartTLS, SecurityTLS, SecurityNone:
	default:
		return fieldErr("security", "invalid_smtp_security", "Choose Auto, STARTTLS, TLS or None.")
	}
	if c.Security == SecurityNone {
		if c.User != "" || hasPassword {
			return fieldErr("security", "smtp_credentials_need_tls",
				"A user name or password is never sent unencrypted. Choose Auto, STARTTLS or TLS.")
		}
		if isLiteral && !privateSMTPPeer(lit) {
			return fieldErr("host", "smtp_none_needs_private",
				"Without encryption the server must be on a private network address.")
		}
	}
	return nil
}

// ValidateSMTPPassword checks a password the administrator typed. The empty
// string is valid: it clears the password. A password of only whitespace is
// refused, so a stored password is never blank.
func ValidateSMTPPassword(p string) error {
	if utf8.RuneCountInString(p) > 1024 || strings.ContainsAny(p, "\x00\r\n") {
		return fieldErr("password", "invalid_smtp_password",
			"The password is at most 1024 characters, with no line breaks or NUL characters.")
	}
	if p != "" && strings.TrimSpace(p) == "" {
		return fieldErr("password", "invalid_smtp_password", "The password cannot be only spaces.")
	}
	return nil
}

// checkSMTPHost accepts an IP literal (IPv4, or IPv6 without brackets or zone)
// or a host name of LDH labels, and reports the literal when it is one. A name
// whose last label is all digits, or looks like hex, is refused: those are the
// spellings of IPv4 addresses that netip does not parse (2852039166, 0xa9fea9fe,
// 127.1, 0177.0.0.1), so they must not pass as names.
func checkSMTPHost(h string) (netip.Addr, bool, error) {
	const bad = "invalid_smtp_host"
	const badMsg = "Enter a server name or an IP address, with no scheme, port or path."
	if h == "" || strings.ContainsAny(h, "[]%") {
		return netip.Addr{}, false, fieldErr("host", bad, badMsg)
	}
	if a, err := netip.ParseAddr(h); err == nil {
		if SMTPAddressRefused(a) {
			return a, true, fieldErr("host", "smtp_address_refused", "That address is never used for email (link-local or cloud metadata).")
		}
		return a, true, nil
	}
	if len(h) > 253 {
		return netip.Addr{}, false, fieldErr("host", bad, badMsg)
	}
	labels := strings.Split(h, ".")
	for _, label := range labels {
		if !hostLabel(label) {
			return netip.Addr{}, false, fieldErr("host", bad, badMsg)
		}
	}
	if numericSpelling(labels[len(labels)-1]) {
		return netip.Addr{}, false, fieldErr("host", bad, badMsg)
	}
	return netip.Addr{}, false, nil
}

// numericSpelling: a last label that is all digits, or 0x followed only by hex
// digits (0x7f, 0xa9fea9fe). "0xmail" is a name and is not refused.
func numericSpelling(l string) bool {
	if len(l) >= 2 && (l[:2] == "0x" || l[:2] == "0X") {
		rest := l[2:]
		hex := true
		for i := 0; i < len(rest); i++ {
			c := rest[i]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				hex = false
			}
		}
		if hex {
			return true
		}
	}
	for i := 0; i < len(l); i++ {
		if l[i] < '0' || l[i] > '9' {
			return false
		}
	}
	return len(l) > 0
}

// hostLabel is a label of a server name: letters, digits, hyphens, and an
// underscore inside the label, which docker-compose service names use
// (mail_relay). A label never starts or ends with a hyphen or an underscore.
func hostLabel(l string) bool {
	if len(l) < 1 || len(l) > 63 || l[0] == '-' || l[0] == '_' || l[len(l)-1] == '-' || l[len(l)-1] == '_' {
		return false
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// validLabel: 1 to 63 letters, digits or hyphens, not starting or ending with a
// hyphen. The sender's domain uses this stricter form.
func validLabel(l string) bool {
	if len(l) < 1 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
		return false
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// maxDisplayName bounds the sender's display name, in characters.
const maxDisplayName = 100

// CanonicalSMTPFrom checks the sender and returns the form it is stored in: the
// canonical mailbox, with its display name when it has one. It refuses what a
// header could be made to misread: control and format characters (line
// separators, bidi overrides), group syntax, comments, domain literals and
// domains that are not host names, quoted local parts, and display names longer
// than maxDisplayName.
func CanonicalSMTPFrom(f string) (string, error) {
	const msg = "Enter a sender address such as help@example.com, with an optional name."
	bad := func() (string, error) { return "", fieldErr("from", "invalid_smtp_from", msg) }
	if f == "" || strings.ContainsAny(f, "\r\n") {
		return bad()
	}
	if hasBadRunes(f) {
		return bad()
	}
	if hasUnquotedSpecials(f) {
		return bad()
	}
	a, err := mail.ParseAddress(f)
	if err != nil || len(a.Address) > 254 || utf8.RuneCountInString(a.Name) > maxDisplayName {
		return bad()
	}
	// The name is checked after RFC 2047 decoding: an encoded word can carry a
	// control or bidi character that the raw input does not show.
	if hasBadRunes(a.Name) {
		return bad()
	}
	if !plainLocalPart(a.Address) || !validDomain(a.Address) {
		return bad()
	}
	if a.Name == "" {
		return a.Address, nil
	}
	return a.String(), nil
}

// hasBadRunes reports control, format and line-separator characters: what a
// header could be made to misread.
func hasBadRunes(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) {
			return true
		}
	}
	return false
}

// hasUnquotedSpecials reports comment, group and domain-literal characters that
// are outside a quoted string.
func hasUnquotedSpecials(f string) bool {
	inQuote := false
	for i := 0; i < len(f); i++ {
		c := f[i]
		switch {
		case inQuote && c == '\\':
			i++
		case c == '"':
			inQuote = !inQuote
		case !inQuote && strings.IndexByte("()[]:;", c) >= 0:
			return true
		}
	}
	return false
}

// plainLocalPart: the part before the last @ is a dot-atom (RFC 5322 atext
// separated by single dots), so no quoted string and no spaces.
func plainLocalPart(addr string) bool {
	at := strings.LastIndex(addr, "@")
	if at < 1 {
		return false
	}
	local := addr[:at]
	if strings.HasPrefix(local, ".") || strings.HasSuffix(local, ".") || strings.Contains(local, "..") {
		return false
	}
	for i := 0; i < len(local); i++ {
		c := local[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || strings.IndexByte("!#$%&'*+-/=?^_`{|}~", c) >= 0 {
			continue
		}
		return false
	}
	return true
}

// validDomain: the part after the last @ is a host name of LDH labels, not an
// address literal and not ending in an all-numeric label.
func validDomain(addr string) bool {
	d := addr[strings.LastIndex(addr, "@")+1:]
	if d == "" || len(d) > 253 {
		return false
	}
	labels := strings.Split(d, ".")
	for _, l := range labels {
		if !validLabel(l) {
			return false
		}
	}
	return !numericSpelling(labels[len(labels)-1])
}

func containsControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

// privateSMTPPeer is the address a security-none send may go to: loopback or a
// private range. Carrier-grade NAT is not private here, as it is not for sends.
func privateSMTPPeer(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate()
}

// smtpRefusedPrefixes are address ranges no SMTP server lives in and the dial
// guard never dials: link-local (which holds the metadata addresses), this
// network, site-local, and Teredo, whose embedded addresses are obfuscated.
// The 6to4 range is listed for the link-local addresses it embeds.
var smtpRefusedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("fec0::/10"),
	netip.MustParsePrefix("2001::/32"),      // Teredo
	netip.MustParsePrefix("2002:a9fe::/32"), // 6to4 of 169.254.0.0/16
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 local-use: no embedded address to judge
}

// smtpRefusedAddrs are single addresses of cloud metadata services.
var smtpRefusedAddrs = []netip.Addr{
	netip.MustParseAddr("255.255.255.255"),
	netip.MustParseAddr("100.100.100.200"), // Alibaba
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IPv6
	netip.MustParseAddr("fd20:ce::254"),    // GCP IPv6
	netip.MustParseAddr("168.63.129.16"),   // Azure WireServer
	netip.MustParseAddr("192.0.0.192"),     // OCI
}

var (
	nat64Prefix      = netip.MustParsePrefix("64:ff9b::/96")
	ipv4CompatPrefix = netip.MustParsePrefix("::/96")
	ipv6Loopback     = netip.MustParseAddr("::1")
	ipv6Unspecified  = netip.MustParseAddr("::")
)

// SMTPAddressRefused reports the addresses no SMTP server lives on, and which
// are never dialled, whatever the configuration says. It covers link-local,
// unspecified, multicast, broadcast, this-network, site-local, Teredo, the cloud
// metadata addresses, and any address that embeds one of those as IPv4: the
// NAT64 well-known prefix (64:ff9b::/96) and the IPv4-compatible prefix (::/96)
// are judged by the embedded IPv4 address, recursively. A v4-mapped IPv6 address
// is judged as its IPv4 address. The dial guard (notify) reads this too.
func SMTPAddressRefused(a netip.Addr) bool {
	a = a.Unmap()
	switch {
	case a.IsLinkLocalUnicast(), a.IsLinkLocalMulticast(), a.IsUnspecified(), a.IsMulticast():
		return true
	}
	for _, p := range smtpRefusedPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	for _, r := range smtpRefusedAddrs {
		if a == r {
			return true
		}
	}
	if nat64Prefix.Contains(a) || (ipv4CompatPrefix.Contains(a) && a != ipv6Loopback && a != ipv6Unspecified) {
		b := a.As16()
		return SMTPAddressRefused(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
	}
	return false
}

// asciiLower lowercases ASCII letters and nothing else. Rule P compares hosts
// with it, not with Unicode folding, which would make a look-alike name equal.
// strings.ToLower gives the same result for every host that can be stored,
// because a stored host is ASCII (hostLabel refuses anything else); the difference
// is only for non-ASCII input, which is refused before any comparison.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// ResolveSMTPPassword decides the password a save stores (Rule P). given is the
// password the form sent, or nil when it sent none. A given password is taken
// as it is, and "" clears it. With none given, the stored one is kept only when
// the server is the one it was entered for: the same host and the same port,
// compared ASCII-only. Any other server (a different host or a different port,
// which is a different listener) is refused, so a stored password is never sent
// to a server it was not entered for.
//
// For the dispatcher (PR2): while the settings source is in use, a password
// requires security Auto or STARTTLS, never None; ValidateSMTP already refuses
// None with a password, and the dispatcher must keep that rule on every send.
func ResolveSMTPPassword(cur StoredSMTP, host string, port int, given *SMTPSecret) (*SMTPSecret, error) {
	if given != nil {
		return given, nil
	}
	sameServer := asciiLower(strings.TrimSpace(cur.Host)) == asciiLower(strings.TrimSpace(host)) &&
		portOrDefault(cur.Port) == portOrDefault(port)
	if cur.PasswordStored && !sameServer {
		return nil, fieldErr("password", "smtp_password_required",
			"The saved password is only sent to the server it was entered for. Enter it again for the new server.")
	}
	return nil, nil
}

// SMTPWrite is what a save writes: the normalised settings, and the password
// row to write (nil keeps the stored row as it is).
type SMTPWrite struct {
	Settings SMTPSettings
	Password *SMTPSecret
}

// PlanSMTPSave is the whole save decision, pure: the password format, the
// normalisation (ASCII-lowercased host, trimmed sender, canonical sender), Rule
// P against the stored state, and the field and cross-field rules. The store
// calls it with the stored state read under its lock, so the decision and the
// write see the same rows.
func PlanSMTPSave(cur StoredSMTP, s SMTPSettings, password *SMTPSecret) (SMTPWrite, error) {
	norm := SMTPSettings{
		Host: asciiLower(strings.TrimSpace(s.Host)), Port: s.Port, User: s.User,
		From: strings.TrimSpace(s.From), Security: s.Security,
	}
	if err := checkSMTPAddress(norm.Host, norm.Port); err != nil {
		return SMTPWrite{}, err
	}
	if password != nil {
		if err := ValidateSMTPPassword(password.Reveal()); err != nil {
			return SMTPWrite{}, err
		}
	}
	from, err := CanonicalSMTPFrom(norm.From)
	if err != nil {
		return SMTPWrite{}, err
	}
	norm.From = from
	resolved, err := ResolveSMTPPassword(cur, norm.Host, norm.Port, password)
	if err != nil {
		return SMTPWrite{}, err
	}
	hasPassword := cur.PasswordStored
	if resolved != nil {
		hasPassword = resolved.IsSet()
	}
	cfg := SMTPConfig{Host: norm.Host, Port: norm.Port, User: norm.User, From: norm.From, Security: norm.Security}
	if err := ValidateSMTP(cfg, hasPassword); err != nil {
		return SMTPWrite{}, err
	}
	return SMTPWrite{Settings: norm, Password: resolved}, nil
}

// DecodeStoredSMTP builds the stored state from the rows of one read. rows holds
// each present key's JSON value; the password is absent from rows when it does
// not open, and passwordUnreadable says so.
func DecodeStoredSMTP(rows map[string][]byte, passwordUnreadable bool) (StoredSMTP, error) {
	var st StoredSMTP
	var security string
	for _, step := range []struct {
		key string
		dst any
	}{
		{KeySMTPHost, &st.Host}, {KeySMTPPort, &st.Port}, {KeySMTPUser, &st.User},
		{KeySMTPFrom, &st.From}, {KeySMTPSecurity, &security},
	} {
		if raw, ok := rows[step.key]; ok {
			if err := json.Unmarshal(raw, step.dst); err != nil {
				return StoredSMTP{}, fmt.Errorf("reading %s: %w", step.key, err)
			}
		}
	}
	st.Security = Security(security)
	if raw, ok := rows[KeySMTPEnabled]; ok {
		var on bool
		if err := json.Unmarshal(raw, &on); err != nil {
			return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPEnabled, err)
		}
		st.Enabled = &on
	}
	switch {
	case passwordUnreadable:
		st.PasswordStored, st.PasswordUnreadable = true, true
	default:
		if raw, ok := rows[KeySMTPPassword]; ok {
			var p string
			if err := json.Unmarshal(raw, &p); err != nil {
				return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPPassword, err)
			}
			st.Password = NewSMTPSecret(p)
			st.PasswordStored = strings.TrimSpace(p) != ""
		}
	}
	return st, nil
}

// SMTPStore is what a Store implements to read and write the outgoing-mail
// settings. Every write is one transaction that takes the outgoing-mail lock,
// reads the stored state under it, and decides with PlanSMTPSave. ReadSMTP reads
// the whole state in one statement. A separate interface because only the
// database store can make these atomic.
type SMTPStore interface {
	ReadSMTP(ctx context.Context) (StoredSMTP, error)
	SaveSMTP(ctx context.Context, s SMTPSettings, password *SMTPSecret, build SaveAudit) error
	ClearSMTP(ctx context.Context, build StateAudit) error
	SetSMTPEnabled(ctx context.Context, on bool, build StateAudit) error
}

// SaveAudit builds the audit entry of a save. The store calls it inside the
// save's transaction, with the state it read under the lock and the write it
// decided on, so the entry can only describe the state the save replaced.
type SaveAudit func(before StoredSMTP, after SMTPWrite) audit.Entry

// StateAudit builds the audit entry of a clear or a switch, from the state read
// under the lock.
type StateAudit func(before StoredSMTP) audit.Entry

func (s *Service) smtpStore() (SMTPStore, error) {
	w, ok := s.store.(SMTPStore)
	if !ok {
		return nil, errors.New("the settings store cannot read and write outgoing email atomically")
	}
	return w, nil
}

// StoredSMTP reads the saved outgoing-mail settings in one read. A password that
// does not open is not an error: it is reported in PasswordUnreadable.
func (s *Service) StoredSMTP(ctx context.Context) (StoredSMTP, error) {
	w, err := s.smtpStore()
	if err != nil {
		return StoredSMTP{}, err
	}
	return w.ReadSMTP(ctx)
}

// SetSMTP saves the outgoing-mail settings and their audit entry in one
// transaction. password nil keeps the stored one (subject to Rule P, decided
// under the lock); a non-nil one replaces it, and "" clears it.
func (s *Service) SetSMTP(ctx context.Context, in SMTPSettings, password *SMTPSecret, build SaveAudit) error {
	w, err := s.smtpStore()
	if err != nil {
		return err
	}
	return w.SaveSMTP(ctx, in, password, build)
}

// ClearSMTP removes the six configuration rows, the password with them, and
// keeps the switch as it is. It is allowed while the environment wins: it is
// housekeeping, and the environment does not read these rows.
func (s *Service) ClearSMTP(ctx context.Context, build StateAudit) error {
	w, err := s.smtpStore()
	if err != nil {
		return err
	}
	return w.ClearSMTP(ctx, build)
}

// EffectiveEmailSource returns the reader the mail sender calls on every send.
// It reads the stored settings each time, with no cache, and decides with
// EffectiveSMTP against the environment the process started with.
func (s *Service) EffectiveEmailSource(env SMTPEnv) func(context.Context) (EffectiveEmail, error) {
	return func(ctx context.Context) (EffectiveEmail, error) {
		st, err := s.StoredSMTP(ctx)
		if err != nil {
			return EffectiveEmail{}, err
		}
		return EffectiveSMTP(env, st), nil
	}
}

// SetSMTPEnabled writes the Send email switch and its audit entry in one transaction.
func (s *Service) SetSMTPEnabled(ctx context.Context, on bool, build StateAudit) error {
	w, err := s.smtpStore()
	if err != nil {
		return err
	}
	return w.SetSMTPEnabled(ctx, on, build)
}
