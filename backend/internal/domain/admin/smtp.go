package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
// Nothing here does I/O. The dispatcher, the routes and the screen read and
// write through the Service methods at the bottom of the file.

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

// SMTPConfig is one complete SMTP configuration, from either source. Password
// is the password in effect: it is never returned to a client.
type SMTPConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
	Security Security
}

// SMTPEnv is the SMTP part of the environment, as config read it.
type SMTPEnv struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
}

// StoredSMTP is the SMTP part of the settings table. Enabled is the switch row:
// nil when absent, which means on. PasswordStored reports a stored, non-empty
// password whether or not it opens; PasswordUnreadable means it does not open
// (sealed under another SESSION_SECRET), and then Password is empty.
type StoredSMTP struct {
	Host               string
	Port               int
	User               string
	Password           string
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
	if env.Password != "" {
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

// ValidateSMTP checks a configuration before it is saved. hasPassword says
// whether a password is in effect (typed now, or kept), which the no-encryption
// rule needs. The first failing field wins, in the order the screen shows them.
func ValidateSMTP(c SMTPConfig, hasPassword bool) error {
	lit, isLiteral, err := checkSMTPHost(c.Host)
	if err != nil {
		return err
	}
	if c.Port < 1 || c.Port > 65535 {
		return fieldErr("port", "invalid_smtp_port", "The port must be between 1 and 65535.")
	}
	if err := checkSMTPFrom(c.From); err != nil {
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
// string is valid: it clears the password.
func ValidateSMTPPassword(p string) error {
	if utf8.RuneCountInString(p) > 1024 || strings.ContainsAny(p, "\x00\r\n") {
		return fieldErr("password", "invalid_smtp_password",
			"The password is at most 1024 characters, with no line breaks or NUL characters.")
	}
	return nil
}

// checkSMTPHost accepts an IP literal (IPv4, or IPv6 without brackets or zone)
// or a host name of LDH labels, and reports the literal when it is one.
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
	for _, label := range strings.Split(h, ".") {
		if !validLabel(label) {
			return netip.Addr{}, false, fieldErr("host", bad, badMsg)
		}
	}
	return netip.Addr{}, false, nil
}

// validLabel: 1 to 63 letters, digits or hyphens, not starting or ending with a
// hyphen. Capitals are accepted here; the save lowercases the host first.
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

// checkSMTPFrom: a mailbox, with an optional display name, no line breaks, at
// most 254 characters of address, and not a quoted local part.
func checkSMTPFrom(f string) error {
	const msg = "Enter a sender address such as help@example.com, with an optional name."
	a, err := mail.ParseAddress(f)
	if err != nil || strings.ContainsAny(f, "\r\n") || len(a.Address) > 254 || !plainLocalPart(a.Address) {
		return fieldErr("from", "invalid_smtp_from", msg)
	}
	return nil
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

func containsControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

// privateSMTPPeer is the address a security-none send may go to: loopback or a
// private range. Carrier-grade NAT is not private here, as it is not for sends.
func privateSMTPPeer(a netip.Addr) bool {
	a = a.Unmap()
	return a.IsLoopback() || a.IsPrivate()
}

// SMTPAddressRefused reports the addresses no SMTP server lives on, and which
// are never dialled, whatever the configuration says: link-local (which holds
// the cloud metadata services), unspecified, multicast, broadcast, and the two
// metadata addresses outside link-local. The dial guard (notify) reads this too.
func SMTPAddressRefused(a netip.Addr) bool {
	a = a.Unmap()
	switch {
	case a.IsLinkLocalUnicast(), a.IsLinkLocalMulticast(), a.IsUnspecified(), a.IsMulticast():
		return true
	case a == netip.MustParseAddr("255.255.255.255"),
		a == netip.MustParseAddr("100.100.100.200"),
		a == netip.MustParseAddr("fd00:ec2::254"):
		return true
	}
	return false
}

// ResolveSMTPPassword decides the password a save stores (Rule P). given is the
// password the form sent, or nil when the form sent none. A nil result keeps
// the stored row. A password given is taken as it is, and "" clears it. With no
// password given, the stored one is kept only when the host is the same host it
// was entered for, so a changed host cannot receive it.
func ResolveSMTPPassword(storedHost string, passwordStored bool, newHost string, given *string) (*string, error) {
	if given != nil {
		return given, nil
	}
	if passwordStored && !strings.EqualFold(strings.TrimSpace(storedHost), strings.TrimSpace(newHost)) {
		return nil, fieldErr("password", "smtp_password_required",
			"The saved password is only sent to the server it was entered for. Enter it again for the new server.")
	}
	return nil, nil
}

// SMTPStore is what a Store implements to write the outgoing-mail settings with
// their audit entry in one transaction. The caller has validated the values
// (Service does). Like SPPairStore, a separate interface: only the database
// store can make the write atomic.
type SMTPStore interface {
	SetSMTP(ctx context.Context, cfg SMTPConfig, password *string, e audit.Entry) error
	ClearSMTP(ctx context.Context, e audit.Entry) error
	SetSMTPEnabled(ctx context.Context, on bool, e audit.Entry) error
}

// smtpKeys is the six configuration rows (not the switch), as ClearSMTP removes them.
var smtpKeys = []string{KeySMTPHost, KeySMTPPort, KeySMTPUser, KeySMTPFrom, KeySMTPSecurity, KeySMTPPassword}

// StoredSMTP reads the saved outgoing-mail settings. A password that does not
// open is not an error: it is reported in PasswordUnreadable.
func (s *Service) StoredSMTP(ctx context.Context) (StoredSMTP, error) {
	snap, err := s.Snapshot(ctx, KeySMTPHost, KeySMTPPort, KeySMTPUser, KeySMTPFrom, KeySMTPSecurity, KeySMTPEnabled)
	if err != nil {
		return StoredSMTP{}, fmt.Errorf("reading outgoing email settings: %w", err)
	}
	var st StoredSMTP
	var security string
	if err := decodeSet(snap.vals[KeySMTPHost], &st.Host); err != nil {
		return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPHost, err)
	}
	if err := decodeSet(snap.vals[KeySMTPPort], &st.Port); err != nil {
		return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPPort, err)
	}
	if err := decodeSet(snap.vals[KeySMTPUser], &st.User); err != nil {
		return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPUser, err)
	}
	if err := decodeSet(snap.vals[KeySMTPFrom], &st.From); err != nil {
		return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPFrom, err)
	}
	if err := decodeSet(snap.vals[KeySMTPSecurity], &security); err != nil {
		return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPSecurity, err)
	}
	st.Security = Security(security)
	if raw := snap.vals[KeySMTPEnabled]; raw != nil {
		var on bool
		if err := json.Unmarshal(raw, &on); err != nil {
			return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPEnabled, err)
		}
		st.Enabled = &on
	}

	// The password is read on its own: an unreadable one is a state to report,
	// not a failed read, and it must not be mistaken for an unset one.
	raw, err := s.store.Get(ctx, KeySMTPPassword)
	switch {
	case errors.Is(err, ErrSecretUnreadable):
		st.PasswordStored, st.PasswordUnreadable = true, true
	case errors.Is(err, ErrSettingNotFound):
	case err != nil:
		return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPPassword, err)
	default:
		var p string
		if err := json.Unmarshal(raw, &p); err != nil {
			return StoredSMTP{}, fmt.Errorf("reading %s: %w", KeySMTPPassword, err)
		}
		st.Password = p
		st.PasswordStored = strings.TrimSpace(p) != ""
	}
	return st, nil
}

// decodeSet decodes a row into dst. An absent row (nil) leaves dst at its zero value.
func decodeSet[T any](raw []byte, dst *T) error {
	if raw == nil {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

// SetSMTP saves the outgoing-mail configuration and its audit entry in one
// transaction. The host is lowercased and the sender trimmed first. A nil
// password keeps the stored one; a non-nil one replaces it ("" clears it). The
// caller applies Rule P (ResolveSMTPPassword) and the environment check first.
func (s *Service) SetSMTP(ctx context.Context, cfg SMTPConfig, password *string, e audit.Entry) error {
	w, ok := s.store.(SMTPStore)
	if !ok {
		return errors.New("the settings store cannot write outgoing email atomically")
	}
	cfg.Host = strings.ToLower(strings.TrimSpace(cfg.Host))
	cfg.From = strings.TrimSpace(cfg.From)
	if password != nil {
		if err := ValidateSMTPPassword(*password); err != nil {
			return err
		}
	}
	hasPassword := false
	if password != nil {
		hasPassword = *password != ""
	} else {
		st, err := s.StoredSMTP(ctx)
		if err != nil {
			return err
		}
		hasPassword = st.PasswordStored
	}
	if err := ValidateSMTP(cfg, hasPassword); err != nil {
		return err
	}
	return w.SetSMTP(ctx, cfg, password, e)
}

// ClearSMTP removes the six configuration rows, the password with them, and
// keeps the switch as it is. It is allowed while the environment wins: it is
// housekeeping, and the environment does not read these rows.
func (s *Service) ClearSMTP(ctx context.Context, e audit.Entry) error {
	w, ok := s.store.(SMTPStore)
	if !ok {
		return errors.New("the settings store cannot clear outgoing email atomically")
	}
	return w.ClearSMTP(ctx, e)
}

// SetSMTPEnabled writes the Send email switch and its audit entry in one transaction.
func (s *Service) SetSMTPEnabled(ctx context.Context, on bool, e audit.Entry) error {
	w, ok := s.store.(SMTPStore)
	if !ok {
		return errors.New("the settings store cannot write the sending switch atomically")
	}
	return w.SetSMTPEnabled(ctx, on, e)
}
