package admin_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

func boolp(b bool) *bool { return &b }

// smtpCodeOf is the Code of a *SMTPFieldError, or "" for nil. A test that gets
// some other error fails on the message, which is what it should show.
func smtpCodeOf(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		return ""
	}
	var fe *admin.SMTPFieldError
	require.True(t, errors.As(err, &fe), "want a *SMTPFieldError, got %T: %v", err, err)
	return fe.Code
}

var (
	envFull = admin.SMTPEnv{Host: "smtp.env.test", Port: 2525, From: "Help <help@env.test>", User: "envuser", Password: "envpw"}
	stored  = admin.StoredSMTP{
		Host: "mail.stored.test", Port: 465, User: "stuser", From: "help@stored.test",
		Security: admin.SecurityStartTLS, Password: "stpw", PasswordStored: true,
	}
	envConfig = admin.SMTPConfig{
		Host: "smtp.env.test", Port: 2525, User: "envuser", Password: "envpw",
		From: "Help <help@env.test>", Security: admin.SecurityAuto,
	}
	storedConfig = admin.SMTPConfig{
		Host: "mail.stored.test", Port: 465, User: "stuser", Password: "stpw",
		From: "help@stored.test", Security: admin.SecurityStartTLS,
	}
)

// The eight states of the screen (design v2 section 6), plus the partial
// environment, the user-only environment and the stored-but-incomplete cases.
// Each row says the whole resolved state, so a change in any part shows.
func TestEffectiveSMTP(t *testing.T) {
	cases := []struct {
		name string
		env  admin.SMTPEnv
		st   admin.StoredSMTP
		want admin.EffectiveEmail
	}{
		{
			name: "1 no env, no stored, switch absent: none, on but nothing to send",
			want: admin.EffectiveEmail{Source: admin.SourceNone, SwitchOn: true},
		},
		{
			name: "2 no env, no stored, switch off",
			st:   admin.StoredSMTP{Enabled: boolp(false)},
			want: admin.EffectiveEmail{Source: admin.SourceNone, SwitchOn: false},
		},
		{
			name: "5 env, no stored, switch on: environment wins and is on",
			env:  envFull,
			want: admin.EffectiveEmail{Source: admin.SourceEnvironment, Config: envConfig, SwitchOn: true},
		},
		{
			name: "6 env, no stored, switch off",
			env:  envFull,
			st:   admin.StoredSMTP{Enabled: boolp(false)},
			want: admin.EffectiveEmail{Source: admin.SourceEnvironment, Config: envConfig, SwitchOn: false},
		},
		{
			name: "7 env, stored, switch on: stored values are not read, flagged as overridden",
			env:  envFull,
			st:   stored,
			want: admin.EffectiveEmail{Source: admin.SourceEnvironment, Config: envConfig, SwitchOn: true, StoredOverridden: true},
		},
		{
			name: "8 env, stored, switch off",
			env:  envFull,
			st:   admin.StoredSMTP{Host: stored.Host, Enabled: boolp(false)},
			want: admin.EffectiveEmail{Source: admin.SourceEnvironment, Config: envConfig, SwitchOn: false, StoredOverridden: true},
		},
		{
			name: "3 no env, stored, switch on: the screen is the source and is on",
			st:   stored,
			want: admin.EffectiveEmail{Source: admin.SourceSettings, Config: storedConfig, SwitchOn: true},
		},
		{
			name: "4 no env, stored, switch off",
			st:   admin.StoredSMTP{Host: stored.Host, Port: 465, Security: admin.SecurityStartTLS, From: stored.From, Enabled: boolp(false)},
			want: admin.EffectiveEmail{Source: admin.SourceSettings, Config: admin.SMTPConfig{
				Host: "mail.stored.test", Port: 465, From: "help@stored.test", Security: admin.SecurityStartTLS,
			}, SwitchOn: false},
		},
		{
			name: "settings with an unreadable password: no password in config, flagged",
			st:   admin.StoredSMTP{Host: stored.Host, Port: 465, From: stored.From, PasswordStored: true, PasswordUnreadable: true},
			want: admin.EffectiveEmail{Source: admin.SourceSettings, Config: admin.SMTPConfig{
				Host: "mail.stored.test", Port: 465, From: "help@stored.test", Security: admin.SecurityAuto,
			}, SwitchOn: true, PasswordUnreadable: true},
		},
		{
			name: "settings with port 0 and empty security read as 587 and auto",
			st:   admin.StoredSMTP{Host: "mail.stored.test", From: "help@stored.test"},
			want: admin.EffectiveEmail{Source: admin.SourceSettings, Config: admin.SMTPConfig{
				Host: "mail.stored.test", Port: 587, From: "help@stored.test", Security: admin.SecurityAuto,
			}, SwitchOn: true},
		},
		{
			name: "settings host without from: source settings, not configured, off",
			st:   admin.StoredSMTP{Host: "mail.stored.test"},
			want: admin.EffectiveEmail{Source: admin.SourceSettings, Config: admin.SMTPConfig{
				Host: "mail.stored.test", Port: 587, Security: admin.SecurityAuto,
			}, SwitchOn: true},
		},
		{
			name: "environment host only: claims SMTP, incomplete, stored values ignored",
			env:  admin.SMTPEnv{Host: "smtp.env.test", Port: 587},
			st:   stored,
			want: admin.EffectiveEmail{
				Source: admin.SourceEnvironment, SwitchOn: true, EnvIncomplete: []string{"SMTP_FROM"},
				Config:           admin.SMTPConfig{Host: "smtp.env.test", Port: 587, Security: admin.SecurityAuto},
				StoredOverridden: true,
			},
		},
		{
			name: "environment from only: claims SMTP, incomplete, stored values ignored",
			env:  admin.SMTPEnv{From: "help@env.test", Port: 587},
			st:   stored,
			want: admin.EffectiveEmail{
				Source: admin.SourceEnvironment, SwitchOn: true, EnvIncomplete: []string{"SMTP_HOST"},
				Config:           admin.SMTPConfig{From: "help@env.test", Port: 587, Security: admin.SecurityAuto},
				StoredOverridden: true,
			},
		},
		{
			name: "environment user and password only: not claimed, both listed as ignored",
			env:  admin.SMTPEnv{User: "envuser", Password: "envpw", Port: 587},
			want: admin.EffectiveEmail{Source: admin.SourceNone, SwitchOn: true, EnvIgnored: []string{"SMTP_USER", "SMTP_PASSWORD"}},
		},
		{
			name: "environment user only with stored settings: settings used, user listed as ignored",
			env:  admin.SMTPEnv{User: "envuser", Port: 587},
			st:   stored,
			want: admin.EffectiveEmail{Source: admin.SourceSettings, Config: storedConfig, SwitchOn: true, EnvIgnored: []string{"SMTP_USER"}},
		},
		{
			name: "environment port alone is not a claim",
			env:  admin.SMTPEnv{Port: 2525},
			want: admin.EffectiveEmail{Source: admin.SourceNone, SwitchOn: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := admin.EffectiveSMTP(tc.env, tc.st)
			require.Equal(t, tc.want, got)
		})
	}
}

// Configured and On are the one definition every caller reads: a complete
// config from the winning source, and the switch.
func TestEffectiveEmail_ConfiguredAndOn(t *testing.T) {
	cases := []struct {
		name                   string
		e                      admin.EffectiveEmail
		wantConfigured, wantOn bool
	}{
		{name: "none is not configured", e: admin.EffectiveEmail{Source: admin.SourceNone, SwitchOn: true}},
		{name: "environment complete and switched on", e: admin.EffectiveEmail{Source: admin.SourceEnvironment, Config: envConfig, SwitchOn: true}, wantConfigured: true, wantOn: true},
		{name: "environment complete and switched off", e: admin.EffectiveEmail{Source: admin.SourceEnvironment, Config: envConfig}, wantConfigured: true},
		{name: "environment incomplete is not configured even with a host", e: admin.EffectiveEmail{Source: admin.SourceEnvironment, Config: admin.SMTPConfig{Host: "h", Port: 587, Security: admin.SecurityAuto}, SwitchOn: true, EnvIncomplete: []string{"SMTP_FROM"}}},
		{name: "settings without from is not configured", e: admin.EffectiveEmail{Source: admin.SourceSettings, Config: admin.SMTPConfig{Host: "h", Port: 587}, SwitchOn: true}},
		{name: "settings complete and on", e: admin.EffectiveEmail{Source: admin.SourceSettings, Config: storedConfig, SwitchOn: true}, wantConfigured: true, wantOn: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.wantConfigured, tc.e.Configured())
			require.Equal(t, tc.wantOn, tc.e.On())
		})
	}
}

func TestValidateSMTP(t *testing.T) {
	base := admin.SMTPConfig{Host: "smtp.example.test", Port: 587, From: "help@example.test", Security: admin.SecurityAuto}
	with := func(f func(*admin.SMTPConfig)) admin.SMTPConfig {
		c := base
		f(&c)
		return c
	}
	cases := []struct {
		name        string
		cfg         admin.SMTPConfig
		hasPassword bool
		wantCode    string
	}{
		{name: "valid hostname", cfg: base},
		{name: "valid uppercase hostname is accepted before normalising", cfg: with(func(c *admin.SMTPConfig) { c.Host = "SMTP.Example.TEST" })},
		{name: "valid private IPv4 literal", cfg: with(func(c *admin.SMTPConfig) { c.Host = "10.0.0.25" })},
		{name: "valid ULA IPv6 literal", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fd00::25" })},
		{name: "a name that looks like metadata is a name, refused only when it resolves", cfg: with(func(c *admin.SMTPConfig) { c.Host = "169.254.169.254.example.test" })},
		{name: "host empty", cfg: with(func(c *admin.SMTPConfig) { c.Host = "" }), wantCode: "invalid_smtp_host"},
		{name: "host 254 characters", cfg: with(func(c *admin.SMTPConfig) {
			c.Host = strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 63)
		}), wantCode: "invalid_smtp_host"},
		{name: "host with a scheme", cfg: with(func(c *admin.SMTPConfig) { c.Host = "smtp://smtp.example.test" }), wantCode: "invalid_smtp_host"},
		{name: "host with a port", cfg: with(func(c *admin.SMTPConfig) { c.Host = "smtp.example.test:587" }), wantCode: "invalid_smtp_host"},
		{name: "host with a path", cfg: with(func(c *admin.SMTPConfig) { c.Host = "smtp.example.test/x" }), wantCode: "invalid_smtp_host"},
		{name: "host with an at sign", cfg: with(func(c *admin.SMTPConfig) { c.Host = "user@smtp.example.test" }), wantCode: "invalid_smtp_host"},
		{name: "host with a space", cfg: with(func(c *admin.SMTPConfig) { c.Host = "smtp example.test" }), wantCode: "invalid_smtp_host"},
		{name: "host label starting with a hyphen", cfg: with(func(c *admin.SMTPConfig) { c.Host = "-smtp.example.test" }), wantCode: "invalid_smtp_host"},
		{name: "host label ending with a hyphen", cfg: with(func(c *admin.SMTPConfig) { c.Host = "smtp-.example.test" }), wantCode: "invalid_smtp_host"},
		{name: "host with a trailing dot", cfg: with(func(c *admin.SMTPConfig) { c.Host = "smtp.example.test." }), wantCode: "invalid_smtp_host"},
		{name: "host with an underscore", cfg: with(func(c *admin.SMTPConfig) { c.Host = "smtp_1.example.test" }), wantCode: "invalid_smtp_host"},
		{name: "host label of 64 characters", cfg: with(func(c *admin.SMTPConfig) { c.Host = strings.Repeat("a", 64) + ".example.test" }), wantCode: "invalid_smtp_host"},
		{name: "bracketed IPv6 literal", cfg: with(func(c *admin.SMTPConfig) { c.Host = "[fd00::25]" }), wantCode: "invalid_smtp_host"},
		{name: "IPv6 literal with a zone", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fd00::25%eth0" }), wantCode: "invalid_smtp_host"},
		{name: "IPv4 link-local metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "169.254.169.254" }), wantCode: "smtp_address_refused"},
		{name: "IPv6 link-local refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fe80::1" }), wantCode: "smtp_address_refused"},
		{name: "Alibaba metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "100.100.100.200" }), wantCode: "smtp_address_refused"},
		{name: "AWS IPv6 metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fd00:ec2::254" }), wantCode: "smtp_address_refused"},
		{name: "unspecified IPv4 refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0.0.0.0" }), wantCode: "smtp_address_refused"},
		{name: "multicast refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "224.0.0.1" }), wantCode: "smtp_address_refused"},
		{name: "broadcast refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "255.255.255.255" }), wantCode: "smtp_address_refused"},
		{name: "port 0", cfg: with(func(c *admin.SMTPConfig) { c.Port = 0 }), wantCode: "invalid_smtp_port"},
		{name: "port 65536", cfg: with(func(c *admin.SMTPConfig) { c.Port = 65536 }), wantCode: "invalid_smtp_port"},
		{name: "port 65535", cfg: with(func(c *admin.SMTPConfig) { c.Port = 65535 })},
		{name: "from empty", cfg: with(func(c *admin.SMTPConfig) { c.From = "" }), wantCode: "invalid_smtp_from"},
		{name: "from not an address", cfg: with(func(c *admin.SMTPConfig) { c.From = "not an address" }), wantCode: "invalid_smtp_from"},
		{name: "from with CRLF header injection", cfg: with(func(c *admin.SMTPConfig) { c.From = "a@example.test\r\nBcc: x@example.test" }), wantCode: "invalid_smtp_from"},
		{name: "from with a quoted local part", cfg: with(func(c *admin.SMTPConfig) { c.From = `"a b"@example.test` }), wantCode: "invalid_smtp_from"},
		{name: "from with a display name is allowed", cfg: with(func(c *admin.SMTPConfig) { c.From = "Help Desk <help@example.test>" })},
		{name: "user 256 characters", cfg: with(func(c *admin.SMTPConfig) { c.User = strings.Repeat("u", 256) }), wantCode: "invalid_smtp_user"},
		{name: "user with a control character", cfg: with(func(c *admin.SMTPConfig) { c.User = "u\x01" }), wantCode: "invalid_smtp_user"},
		{name: "security empty", cfg: with(func(c *admin.SMTPConfig) { c.Security = "" }), wantCode: "invalid_smtp_security"},
		{name: "security unknown", cfg: with(func(c *admin.SMTPConfig) { c.Security = "ssl3" }), wantCode: "invalid_smtp_security"},
		{name: "tls on a public name", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityTLS; c.User = "u" }), hasPassword: true},
		{name: "starttls on a public name", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityStartTLS })},
		{name: "none with a user refused", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "10.0.0.25"; c.User = "u" }), wantCode: "smtp_credentials_need_tls"},
		{name: "none with a stored password refused", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "10.0.0.25" }), hasPassword: true, wantCode: "smtp_credentials_need_tls"},
		{name: "none to a private IPv4 with no credentials", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "10.0.0.25" })},
		{name: "none to loopback", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "127.0.0.1" })},
		{name: "none to loopback IPv6", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "::1" })},
		{name: "none to a public IP literal refused", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "8.8.8.8" }), wantCode: "smtp_none_needs_private"},
		{name: "none to CGNAT is not private, refused", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "100.64.0.1" }), wantCode: "smtp_none_needs_private"},
		{name: "none to a host name is checked at send, not at save", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "relay.example.test" })},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.wantCode, smtpCodeOf(t, admin.ValidateSMTP(tc.cfg, tc.hasPassword)))
		})
	}
}

func TestValidateSMTPPassword(t *testing.T) {
	cases := []struct {
		name     string
		password string
		wantCode string
	}{
		{name: "empty clears", password: ""},
		{name: "1024 characters", password: strings.Repeat("p", 1024)},
		{name: "1025 characters", password: strings.Repeat("p", 1025), wantCode: "invalid_smtp_password"},
		{name: "NUL", password: "a\x00b", wantCode: "invalid_smtp_password"},
		{name: "CR", password: "a\rb", wantCode: "invalid_smtp_password"},
		{name: "LF", password: "a\nb", wantCode: "invalid_smtp_password"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.wantCode, smtpCodeOf(t, admin.ValidateSMTPPassword(tc.password)))
		})
	}
}

// Rule P: a password saved for one host is sent only to that host. A save or a
// test that names a different host and no password is refused while a password
// is stored; a typed password, including "" to clear, is always taken as given.
func TestResolveSMTPPassword(t *testing.T) {
	pw := func(s string) *string { return &s }
	cases := []struct {
		name           string
		storedHost     string
		passwordStored bool
		newHost        string
		given          *string
		want           *string
		wantCode       string
	}{
		{name: "same host, no password key: keep the row", storedHost: "mail.a.test", passwordStored: true, newHost: "mail.a.test"},
		{name: "same host in another case and with spaces: keep", storedHost: "mail.a.test", passwordStored: true, newHost: "  MAIL.a.test "},
		{name: "new host, no password key, password stored: refused", storedHost: "mail.a.test", passwordStored: true, newHost: "mail.b.test", wantCode: "smtp_password_required"},
		{name: "new host, no password key, password stored but unreadable: refused", storedHost: "mail.a.test", passwordStored: true, newHost: "mail.b.test", wantCode: "smtp_password_required"},
		{name: "new host, no password stored at all: nothing to send, keep", storedHost: "", passwordStored: false, newHost: "mail.b.test"},
		{name: "new host with a typed password: the typed one", storedHost: "mail.a.test", passwordStored: true, newHost: "mail.b.test", given: pw("new"), want: pw("new")},
		{name: "same host with a typed password: the typed one", storedHost: "mail.a.test", passwordStored: true, newHost: "mail.a.test", given: pw("new"), want: pw("new")},
		{name: "empty password key clears it", storedHost: "mail.a.test", passwordStored: true, newHost: "mail.a.test", given: pw(""), want: pw("")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := admin.ResolveSMTPPassword(tc.storedHost, tc.passwordStored, tc.newHost, tc.given)
			require.Equal(t, tc.wantCode, smtpCodeOf(t, err))
			require.Equal(t, tc.want, got)
		})
	}
}

// The six SMTP configuration rows and the switch are the screen's, not the
// generic settings form's: PATCH refuses them, and the dump shows the password
// only as a flag, to a session.
func TestSettingPolicy_SMTPRows(t *testing.T) {
	for _, k := range []string{admin.KeySMTPHost, admin.KeySMTPPort, admin.KeySMTPUser, admin.KeySMTPFrom, admin.KeySMTPSecurity, admin.KeySMTPEnabled} {
		p, ok := admin.Policy(k)
		require.True(t, ok, k)
		require.Equal(t, admin.WriterRoute, p.Writer, k)
		require.Equal(t, admin.DumpHidden, p.Dump, k)
		require.True(t, admin.IsServerKeptKey(k), "%s must be refused by PATCH", k)
	}
	p, ok := admin.Policy(admin.KeySMTPPassword)
	require.True(t, ok)
	require.Equal(t, admin.WriterRoute, p.Writer)
	require.Equal(t, admin.DumpFlag, p.Dump, "the password is write-only: the dump says only whether it is set")
	require.True(t, p.SessionRead, "a machine credential is not told whether a password is set")
	require.True(t, admin.IsSecretKey(admin.KeySMTPPassword), "the password is sealed at rest")
	require.Contains(t, admin.SecretKeys(), admin.KeySMTPPassword)
}
