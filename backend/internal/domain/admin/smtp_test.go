package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

func boolp(b bool) *bool { return &b }

// requireEffective compares two resolved states. A password is compared by what
// it reveals; the secret values themselves are not comparable.
func requireEffective(t *testing.T, want, got admin.EffectiveEmail) {
	t.Helper()
	require.Equal(t, want.Config.Password.Reveal(), got.Config.Password.Reveal())
	want.Config.Password, got.Config.Password = admin.SMTPSecret{}, admin.SMTPSecret{}
	require.Equal(t, want, got)
}

func sec(s string) admin.SMTPSecret { return admin.NewSMTPSecret(s) }

func secp(s string) *admin.SMTPSecret { v := admin.NewSMTPSecret(s); return &v }

// smtpCodeOf is the Code of a *SMTPFieldError, or "" for nil.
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
	envFull = admin.SMTPEnv{Host: "smtp.env.test", Port: 2525, From: "Help <help@env.test>", User: "envuser", Password: sec("envpw")}
	stored  = admin.StoredSMTP{
		Host: "mail.stored.test", Port: 465, User: "stuser", From: "help@stored.test",
		Security: admin.SecurityStartTLS, Password: sec("stpw"), PasswordStored: true,
	}
	envConfig = admin.SMTPConfig{
		Host: "smtp.env.test", Port: 2525, User: "envuser", Password: sec("envpw"),
		From: "Help <help@env.test>", Security: admin.SecurityAuto,
	}
	storedConfig = admin.SMTPConfig{
		Host: "mail.stored.test", Port: 465, User: "stuser", Password: sec("stpw"),
		From: "help@stored.test", Security: admin.SecurityStartTLS,
	}
)

// The eight states of the screen (design v2 section 6), plus the partial
// environment, the user-only environment and the stored-but-incomplete cases.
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
			name: "settings source never uses the environment password (M05)",
			env:  admin.SMTPEnv{Password: sec("envpw"), Port: 587},
			st:   admin.StoredSMTP{Host: "mail.stored.test", From: "help@stored.test"},
			want: admin.EffectiveEmail{Source: admin.SourceSettings, Config: admin.SMTPConfig{
				Host: "mail.stored.test", Port: 587, From: "help@stored.test", Security: admin.SecurityAuto,
			}, SwitchOn: true, EnvIgnored: []string{"SMTP_PASSWORD"}},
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
			env:  admin.SMTPEnv{User: "envuser", Password: sec("envpw"), Port: 587},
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
			requireEffective(t, tc.want, admin.EffectiveSMTP(tc.env, tc.st))
		})
	}
}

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

// recorder captures what testify writes when an assertion fails: the diff is
// the thing that must not show a password.
type recorder struct{ msgs []string }

func (r *recorder) Errorf(format string, args ...any) {
	r.msgs = append(r.msgs, fmt.Sprintf(format, args...))
}

// holder hides its configuration behind unexported fields, the shape that made
// fmt print a password through an unexported secret field before the fix.
type holder struct{ cfg admin.SMTPConfig }

// The password is a secret everywhere it can be printed, logged, marshalled,
// wrapped in an error, or shown in an assertion diff. The marker must never
// appear; only Reveal returns it.
func TestSMTPSecret_NeverPrints(t *testing.T) {
	const marker = "hunter2-LEAK-872"
	s := sec(marker)
	cfg := admin.SMTPConfig{Host: "h.example.test", Port: 587, From: "f@example.test", Security: admin.SecurityAuto, Password: s}
	env := admin.SMTPEnv{Host: "h.example.test", From: "f@example.test", Password: s}
	eff := admin.EffectiveSMTP(env, admin.StoredSMTP{Host: "h.example.test", From: "f@example.test", Password: s, PasswordStored: true})
	st := admin.StoredSMTP{Host: "h", Password: s, PasswordStored: true}
	h := holder{cfg: cfg}

	var logBuf bytes.Buffer
	slog.New(slog.NewTextHandler(&logBuf, nil)).Info("sending", "cfg", cfg, "env", env, "eff", eff, "pw", s, "st", st,
		"holder", h, "ptr", &h, "any", slog.Any("secret", s), "list", []holder{h}, "map", map[string]holder{"k": h})
	js, err := json.Marshal(struct {
		C admin.SMTPConfig
		E admin.SMTPEnv
		P admin.SMTPSecret
	}{cfg, env, s})
	require.NoError(t, err)
	fmtErr := fmt.Errorf("sending through %v with %+v: %w", cfg, env, errors.New("refused"))
	holderErr := fmt.Errorf("holder %v and %+v and %#v", h, &h, []holder{h})

	outputs := []string{
		fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg),
		fmt.Sprintf("%v", env), fmt.Sprintf("%+v", env), fmt.Sprintf("%#v", env),
		fmt.Sprintf("%v", eff), fmt.Sprintf("%+v", eff), fmt.Sprintf("%#v", eff),
		fmt.Sprintf("%v", st), fmt.Sprintf("%+v", st), fmt.Sprintf("%#v", st),
		fmt.Sprintf("%v", s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s), fmt.Sprintf("%s", s), fmt.Sprintf("%q", s),
		fmt.Sprint(s), fmt.Sprintf("%x", s), s.String(), s.GoString(),
		// Behind unexported fields: the holder shapes.
		fmt.Sprintf("%v", h), fmt.Sprintf("%+v", h), fmt.Sprintf("%#v", h),
		fmt.Sprintf("%v", &h), fmt.Sprintf("%+v", &h), fmt.Sprintf("%#v", &h),
		fmt.Sprintf("%v", []holder{h}), fmt.Sprintf("%#v", []holder{h}),
		fmt.Sprintf("%v", map[string]holder{"k": h}), fmt.Sprintf("%#v", map[string]holder{"k": h}),
		fmt.Sprintf("%v", struct{ Inner holder }{h}), fmt.Sprintf("%+v", struct{ Inner *holder }{&h}),
		logBuf.String(), string(js), fmtErr.Error(), holderErr.Error(),
	}
	for _, o := range outputs {
		require.NotContains(t, o, marker)
	}
	b, err := s.MarshalText()
	require.NoError(t, err)
	require.NotContains(t, string(b), marker)
	require.Equal(t, "[redacted]", s.String(), "String() called directly is redacted")

	// A failing assertion prints its diff through testify, which dumps values
	// reflectively. The diff must not carry the password.
	rec := &recorder{}
	assert.Equal(rec, holder{cfg: admin.SMTPConfig{Password: sec(marker)}}, holder{cfg: admin.SMTPConfig{Password: sec("other")}})
	assert.Equal(rec, cfg, admin.SMTPConfig{Password: sec("other")})
	require.NotEmpty(t, rec.msgs, "the assertions must fail, or the diff was not produced")
	for _, m := range rec.msgs {
		require.NotContains(t, m, marker)
	}

	require.Equal(t, marker, s.Reveal())
	require.True(t, s.IsSet())
	require.False(t, admin.SMTPSecret{}.IsSet())
	require.Equal(t, "", admin.SMTPSecret{}.Reveal())
}

// The stored and environment passwords are the only ones; the save input has
// no password field at all, so a configuration cannot carry one into a save.
func TestCanonicalSMTPFrom(t *testing.T) {
	long := strings.Repeat("n", 100)
	cases := []struct {
		name     string
		in       string
		wantAddr string
		wantName string
		wantCode string
	}{
		{name: "plain address", in: "help@example.test", wantAddr: "help@example.test"},
		{name: "surrounding spaces are trimmed", in: "  help@example.test  ", wantAddr: "help@example.test"},
		{name: "display name", in: "Help Desk <help@example.test>", wantAddr: "help@example.test", wantName: "Help Desk"},
		{name: "display name of 100 characters", in: long + " <help@example.test>", wantAddr: "help@example.test", wantName: long},
		{name: "display name of 101 characters", in: strings.Repeat("n", 101) + " <help@example.test>", wantCode: "invalid_smtp_from"},
		{name: "empty", in: "", wantCode: "invalid_smtp_from"},
		{name: "not an address", in: "not an address", wantCode: "invalid_smtp_from"},
		{name: "CRLF header injection", in: "a@example.test\r\nBcc: x@example.test", wantCode: "invalid_smtp_from"},
		{name: "vertical tab", in: "help\x0b@example.test", wantCode: "invalid_smtp_from"},
		{name: "NUL", in: "help\x00@example.test", wantCode: "invalid_smtp_from"},
		{name: "line separator U+2028 in the name", in: "Help  <help@example.test>", wantCode: "invalid_smtp_from"},
		{name: "next line U+0085 in the name", in: "Help\u0085 <help@example.test>", wantCode: "invalid_smtp_from"},
		{name: "bidi override U+202E in the name", in: "Help‮ <help@example.test>", wantCode: "invalid_smtp_from"},
		{name: "group syntax", in: "undisclosed:help@example.test;", wantCode: "invalid_smtp_from"},
		{name: "comment", in: "help@example.test (desk)", wantCode: "invalid_smtp_from"},
		{name: "domain literal", in: "help@[10.0.0.1]", wantCode: "invalid_smtp_from"},
		{name: "junk domain with an underscore", in: "help@a_b.test", wantCode: "invalid_smtp_from"},
		{name: "RFC 2047 encoded bidi override (q)", in: "=?utf-8?q?=E2=80=AEevil?= <a@b.co>", wantCode: "invalid_smtp_from"},
		{name: "RFC 2047 encoded NUL (q)", in: "=?utf-8?q?=00?= <a@b.co>", wantCode: "invalid_smtp_from"},
		{name: "RFC 2047 encoded bidi override (b)", in: "=?utf-8?b?4oCu?= <a@b.co>", wantCode: "invalid_smtp_from"},
		{name: "RFC 2047 encoded line separator", in: "=?utf-8?q?=E2=80=A8x?= <a@b.co>", wantCode: "invalid_smtp_from"},
		{name: "RFC 2047 encoded plain text is accepted", in: "=?utf-8?q?Caf=C3=A9?= <help@example.test>", wantAddr: "help@example.test", wantName: "Café"},
		{name: "domain label starting with a hyphen", in: "help@-a.test", wantCode: "invalid_smtp_from"},
		{name: "numeric top label", in: "help@example.123", wantCode: "invalid_smtp_from"},
		{name: "quoted local part", in: `"a b"@example.test`, wantCode: "invalid_smtp_from"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := admin.CanonicalSMTPFrom(tc.in)
			require.Equal(t, tc.wantCode, smtpCodeOf(t, err))
			if tc.wantCode != "" {
				return
			}
			require.NotContains(t, got, "\r")
			require.NotContains(t, got, "\n")
			addr, name := parsedFrom(t, got)
			require.Equal(t, tc.wantAddr, addr)
			require.Equal(t, tc.wantName, name)
		})
	}
}

func parsedFrom(t *testing.T, from string) (addr, name string) {
	t.Helper()
	a, err := mail.ParseAddress(from)
	require.NoError(t, err)
	return a.Address, a.Name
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
		{name: "host with an underscore in a label (docker service name) is accepted", cfg: with(func(c *admin.SMTPConfig) { c.Host = "mail_relay.example.test" })},
		{name: "host with an underscore as a service name", cfg: with(func(c *admin.SMTPConfig) { c.Host = "mail_relay" })},
		{name: "underscore leading a label is refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "_mail.example.test" }), wantCode: "invalid_smtp_host"},
		{name: "underscore trailing a label is refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "mail_.example.test" }), wantCode: "invalid_smtp_host"},
		{name: "a 0x-prefixed label that is not hex is a name", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0xmail" })},
		{name: "0x followed by non-hex in the last label is a name", cfg: with(func(c *admin.SMTPConfig) { c.Host = "mail.0xy" })},
		{name: "0x7f as the last label is refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "mail.0x7f" }), wantCode: "invalid_smtp_host"},
		{name: "bare 0x is refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0x" }), wantCode: "invalid_smtp_host"},
		{name: "all-digit last label is refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "mail.123" }), wantCode: "invalid_smtp_host"},
		{name: "host label of 64 characters", cfg: with(func(c *admin.SMTPConfig) { c.Host = strings.Repeat("a", 64) + ".example.test" }), wantCode: "invalid_smtp_host"},
		{name: "bracketed IPv6 literal", cfg: with(func(c *admin.SMTPConfig) { c.Host = "[fd00::25]" }), wantCode: "invalid_smtp_host"},
		{name: "IPv6 literal with a zone", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fd00::25%eth0" }), wantCode: "invalid_smtp_host"},
		// Numeric spellings of IPv4 that net/netip refuses to parse: the last label is all digits or hex, so they are not host names.
		{name: "decimal integer of 169.254.169.254", cfg: with(func(c *admin.SMTPConfig) { c.Host = "2852039166" }), wantCode: "invalid_smtp_host"},
		{name: "hex integer of 169.254.169.254", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0xa9fea9fe" }), wantCode: "invalid_smtp_host"},
		{name: "octal dotted 169.254.169.254", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0251.0376.0251.0376" }), wantCode: "invalid_smtp_host"},
		{name: "169.254 with a short tail", cfg: with(func(c *admin.SMTPConfig) { c.Host = "169.254.43518" }), wantCode: "invalid_smtp_host"},
		{name: "127.1 shorthand", cfg: with(func(c *admin.SMTPConfig) { c.Host = "127.1" }), wantCode: "invalid_smtp_host"},
		{name: "octal 127.0.0.1", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0177.0.0.1" }), wantCode: "invalid_smtp_host"},
		{name: "out of range 999.999.999.999", cfg: with(func(c *admin.SMTPConfig) { c.Host = "999.999.999.999" }), wantCode: "invalid_smtp_host"},
		{name: "none to a hex integer of 8.8.8.8", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "0x08080808" }), wantCode: "invalid_smtp_host"},
		{name: "IPv4 link-local metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "169.254.169.254" }), wantCode: "smtp_address_refused"},
		{name: "IPv6 link-local refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fe80::1" }), wantCode: "smtp_address_refused"},
		{name: "Alibaba metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "100.100.100.200" }), wantCode: "smtp_address_refused"},
		{name: "AWS IPv6 metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fd00:ec2::254" }), wantCode: "smtp_address_refused"},
		{name: "GCP IPv6 metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fd20:ce::254" }), wantCode: "smtp_address_refused"},
		{name: "Azure WireServer refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "168.63.129.16" }), wantCode: "smtp_address_refused"},
		{name: "OCI metadata refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "192.0.0.192" }), wantCode: "smtp_address_refused"},
		{name: "NAT64 of the metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "64:ff9b::a9fe:a9fe" }), wantCode: "smtp_address_refused"},
		{name: "NAT64 of any link-local refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "64:ff9b::a9fe:1234" }), wantCode: "smtp_address_refused"},
		{name: "6to4 of the metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "2002:a9fe:a9fe::" }), wantCode: "smtp_address_refused"},
		{name: "IPv4-compatible metadata address refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "::169.254.169.254" }), wantCode: "smtp_address_refused"},
		{name: "IPv4-mapped metadata address refused (M08)", cfg: with(func(c *admin.SMTPConfig) { c.Host = "::ffff:169.254.169.254" }), wantCode: "smtp_address_refused"},
		{name: "IPv4-mapped Alibaba metadata refused (Unmap is needed)", cfg: with(func(c *admin.SMTPConfig) { c.Host = "::ffff:100.100.100.200" }), wantCode: "smtp_address_refused"},
		{name: "NAT64 of Alibaba metadata refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "64:ff9b::6464:64c8" }), wantCode: "smtp_address_refused"},
		{name: "NAT64 of Azure WireServer refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "64:ff9b::a83f:8110" }), wantCode: "smtp_address_refused"},
		{name: "NAT64 of OCI metadata refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "64:ff9b::c000:c0" }), wantCode: "smtp_address_refused"},
		{name: "NAT64 of a public address is not refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "64:ff9b::808:808" })},
		{name: "NAT64 local-use prefix refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "64:ff9b:1::1" }), wantCode: "smtp_address_refused"},
		{name: "IPv4-compatible of link-local refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "::a9fe:1" }), wantCode: "smtp_address_refused"},
		{name: "IPv4-compatible of a public address is not refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "::808:808" })},
		{name: "Teredo refused outright", cfg: with(func(c *admin.SMTPConfig) { c.Host = "2001:0:4136:e378:8000:63bf:3fff:fdd2" }), wantCode: "smtp_address_refused"},
		{name: "unspecified IPv6 refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "::" }), wantCode: "smtp_address_refused"},
		{name: "0.0.0.0/8 refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0.1.2.3" }), wantCode: "smtp_address_refused"},
		{name: "site-local fec0::/10 refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "fec0::1" }), wantCode: "smtp_address_refused"},
		{name: "unspecified IPv4 refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "0.0.0.0" }), wantCode: "smtp_address_refused"},
		{name: "multicast refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "224.0.0.1" }), wantCode: "smtp_address_refused"},
		{name: "broadcast refused", cfg: with(func(c *admin.SMTPConfig) { c.Host = "255.255.255.255" }), wantCode: "smtp_address_refused"},
		{name: "port 0", cfg: with(func(c *admin.SMTPConfig) { c.Port = 0 }), wantCode: "invalid_smtp_port"},
		{name: "port 65536", cfg: with(func(c *admin.SMTPConfig) { c.Port = 65536 }), wantCode: "invalid_smtp_port"},
		{name: "port 65535", cfg: with(func(c *admin.SMTPConfig) { c.Port = 65535 })},
		{name: "from empty", cfg: with(func(c *admin.SMTPConfig) { c.From = "" }), wantCode: "invalid_smtp_from"},
		{name: "from with a display name is allowed", cfg: with(func(c *admin.SMTPConfig) { c.From = "Help Desk <help@example.test>" })},
		{name: "user 256 characters", cfg: with(func(c *admin.SMTPConfig) { c.User = strings.Repeat("u", 256) }), wantCode: "invalid_smtp_user"},
		{name: "user with a control character", cfg: with(func(c *admin.SMTPConfig) { c.User = "u\x01" }), wantCode: "invalid_smtp_user"},
		{name: "security empty", cfg: with(func(c *admin.SMTPConfig) { c.Security = "" }), wantCode: "invalid_smtp_security"},
		{name: "security unknown", cfg: with(func(c *admin.SMTPConfig) { c.Security = "ssl3" }), wantCode: "invalid_smtp_security"},
		{name: "tls on a public name", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityTLS; c.User = "u" }), hasPassword: true},
		{name: "starttls on a public name", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityStartTLS })},
		{name: "none with a user refused", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "10.0.0.25"; c.User = "u" }), wantCode: "smtp_credentials_need_tls"},
		{name: "none with a stored password refused (M13)", cfg: with(func(c *admin.SMTPConfig) { c.Security = admin.SecurityNone; c.Host = "10.0.0.25" }), hasPassword: true, wantCode: "smtp_credentials_need_tls"},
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
		{name: "only spaces is refused, so a stored password is never blank", password: "   ", wantCode: "invalid_smtp_password"},
		{name: "spaces inside a password are kept", password: " a b "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.wantCode, smtpCodeOf(t, admin.ValidateSMTPPassword(tc.password)))
		})
	}
}

// Rule P: a password saved for one server (host and port) is sent only to that
// server. A save with no password key that names another host or port is
// refused while a password is stored. Comparison is ASCII case-folding only.
func TestResolveSMTPPassword(t *testing.T) {
	cur := admin.StoredSMTP{Host: "mail.a.test", Port: 587, PasswordStored: true, Password: sec("old")}
	cases := []struct {
		name     string
		cur      admin.StoredSMTP
		host     string
		port     int
		given    *admin.SMTPSecret
		want     *admin.SMTPSecret
		wantCode string
	}{
		{name: "same host and port, no password key: keep the row", cur: cur, host: "mail.a.test", port: 587},
		{name: "same host in ASCII capitals: keep", cur: cur, host: "MAIL.a.TEST", port: 587},
		{name: "a Unicode look-alike of the host is a different host", cur: admin.StoredSMTP{Host: "smtp.example.test", Port: 587, PasswordStored: true}, host: "ſmtp.example.test", port: 587, wantCode: "smtp_password_required"},
		{name: "new host, no password key, password stored: refused", cur: cur, host: "mail.b.test", port: 587, wantCode: "smtp_password_required"},
		{name: "same host, new port, no password key: refused (port is part of Rule P)", cur: cur, host: "mail.a.test", port: 2525, wantCode: "smtp_password_required"},
		{name: "new host, password stored but unreadable: refused", cur: admin.StoredSMTP{Host: "mail.a.test", Port: 587, PasswordStored: true, PasswordUnreadable: true}, host: "mail.b.test", port: 587, wantCode: "smtp_password_required"},
		{name: "new host, no password stored at all: nothing to send, keep", cur: admin.StoredSMTP{}, host: "mail.b.test", port: 587},
		{name: "new host with a typed password: the typed one", cur: cur, host: "mail.b.test", port: 587, given: secp("new"), want: secp("new")},
		{name: "empty password key clears it", cur: cur, host: "mail.a.test", port: 587, given: secp(""), want: secp("")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := admin.ResolveSMTPPassword(tc.cur, tc.host, tc.port, tc.given)
			require.Equal(t, tc.wantCode, smtpCodeOf(t, err))
			if tc.want == nil {
				require.Nil(t, got)
				return
			}
			require.NotNil(t, got)
			require.Equal(t, tc.want.Reveal(), got.Reveal())
		})
	}
}

// PlanSMTPSave is the whole save decision, pure, so the store can run it under
// its lock: normalisation, Rule P, the no-encryption rule and the field rules.
func TestPlanSMTPSave(t *testing.T) {
	cur := admin.StoredSMTP{Host: "mail.a.test", Port: 587, From: "help@a.test", Security: admin.SecurityAuto, PasswordStored: true, Password: sec("old")}
	in := admin.SMTPSettings{Host: "mail.a.test", Port: 587, From: "help@a.test", Security: admin.SecurityAuto}
	cases := []struct {
		name     string
		cur      admin.StoredSMTP
		in       admin.SMTPSettings
		pw       *admin.SMTPSecret
		wantHost string
		wantKeep bool
		wantPW   string
		wantFrom string
		wantCode string
	}{
		{name: "same host, no password key: keep", cur: cur, in: in, wantHost: "mail.a.test", wantKeep: true},
		{name: "host normalised: ASCII capitals and spaces are removed (M20)", cur: cur, in: admin.SMTPSettings{Host: "  MAIL.A.Test ", Port: 587, From: "help@a.test", Security: admin.SecurityAuto}, wantHost: "mail.a.test", wantKeep: true},
		{name: "changed host, no password key: refused", cur: cur, in: admin.SMTPSettings{Host: "evil.example.test", Port: 587, From: "help@a.test", Security: admin.SecurityAuto}, wantCode: "smtp_password_required"},
		{name: "changed host with a typed password: the typed one", cur: cur, in: admin.SMTPSettings{Host: "mail.b.test", Port: 587, From: "help@a.test", Security: admin.SecurityAuto}, pw: secp("new"), wantHost: "mail.b.test", wantPW: "new"},
		{name: "stored password then security none with no password key refused (M13)", cur: cur, in: admin.SMTPSettings{Host: "mail.a.test", Port: 587, From: "help@a.test", Security: admin.SecurityNone}, wantCode: "smtp_credentials_need_tls"},
		{name: "a CRLF password is refused before anything is written (M19)", cur: cur, in: in, pw: secp("a\r\nb"), wantCode: "invalid_smtp_password"},
		{name: "a NUL password is refused (M19)", cur: cur, in: in, pw: secp("a\x00b"), wantCode: "invalid_smtp_password"},
		{name: "a whitespace-only password is refused at save", cur: cur, in: in, pw: secp("   "), wantCode: "invalid_smtp_password"},
		{name: "the planned sender is the canonical form, not the raw input", cur: cur, in: admin.SMTPSettings{Host: "mail.a.test", Port: 587, From: "  Help Desk <help@a.test>  ", Security: admin.SecurityAuto}, wantHost: "mail.a.test", wantKeep: true, wantFrom: `"Help Desk" <help@a.test>`},
		{name: "a sender with a comment is refused", cur: cur, in: admin.SMTPSettings{Host: "mail.a.test", Port: 587, From: "help@a.test (x)", Security: admin.SecurityAuto}, wantCode: "invalid_smtp_from"},
		{name: "unreadable stored password, same host, no key: keep", cur: admin.StoredSMTP{Host: "mail.a.test", Port: 587, From: "help@a.test", PasswordStored: true, PasswordUnreadable: true}, in: in, wantHost: "mail.a.test", wantKeep: true},
		{name: "empty stored, changed host, no key: nothing to refuse", cur: admin.StoredSMTP{}, in: admin.SMTPSettings{Host: "mail.b.test", Port: 587, From: "help@a.test", Security: admin.SecurityAuto}, wantHost: "mail.b.test", wantKeep: true},
		// The address is answered before Rule P, so these are not "password" errors.
		{name: "changed host with port 0: the port, not the password (address first)", cur: cur, in: admin.SMTPSettings{Host: "mail.b.test", Port: 0, From: "help@a.test", Security: admin.SecurityAuto}, wantCode: "invalid_smtp_port"},
		{name: "changed host with port 65536: the port, not the password", cur: cur, in: admin.SMTPSettings{Host: "mail.b.test", Port: 65536, From: "help@a.test", Security: admin.SecurityAuto}, wantCode: "invalid_smtp_port"},
		{name: "changed host, bad host: the host, not the password", cur: cur, in: admin.SMTPSettings{Host: "bad host", Port: 587, From: "help@a.test", Security: admin.SecurityAuto}, wantCode: "invalid_smtp_host"},
		{name: "empty host with a stored password: the host, not the password", cur: cur, in: admin.SMTPSettings{Host: "", Port: 587, From: "help@a.test", Security: admin.SecurityAuto}, wantCode: "invalid_smtp_host"},
		{name: "a bad port with a valid changed host and a typed password: the port", cur: cur, in: admin.SMTPSettings{Host: "mail.b.test", Port: -1, From: "help@a.test", Security: admin.SecurityAuto}, pw: secp("new"), wantCode: "invalid_smtp_port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, err := admin.PlanSMTPSave(tc.cur, tc.in, tc.pw)
			require.Equal(t, tc.wantCode, smtpCodeOf(t, err))
			if tc.wantCode != "" {
				return
			}
			require.Equal(t, tc.wantHost, w.Settings.Host)
			if tc.wantFrom != "" {
				require.Equal(t, tc.wantFrom, w.Settings.From, "the stored sender is the canonical form")
			}
			if tc.wantKeep {
				require.Nil(t, w.Password)
			} else {
				require.NotNil(t, w.Password)
				require.Equal(t, tc.wantPW, w.Password.Reveal())
			}
		})
	}
}

// The six configuration rows and the switch are the screen's, not the generic
// settings form's: PATCH refuses them, and the dump shows the password only as a
// flag, to a session. The route-owned keys are pinned by name below.
func TestSettingPolicy_SMTPRows(t *testing.T) {
	routeKeys := []string{
		admin.KeySAMLSignedRequired, // PUT /admin/saml
		admin.KeySMTPEnabled, admin.KeySMTPFrom, admin.KeySMTPHost,
		admin.KeySMTPPassword, admin.KeySMTPPort, admin.KeySMTPSecurity, admin.KeySMTPUser,
	}
	var route []string
	for _, k := range admin.KnownKeys() {
		if p, _ := admin.Policy(k); p.Writer == admin.WriterRoute {
			route = append(route, k)
		}
	}
	require.Equal(t, routeKeys, route, "the WriterRoute keys are pinned: a new one is a decision")

	for _, k := range routeKeys {
		p, ok := admin.Policy(k)
		require.True(t, ok, k)
		require.True(t, admin.IsServerKeptKey(k), "%s must be refused by PATCH", k)
		if k == admin.KeySMTPPassword {
			require.Equal(t, admin.DumpFlag, p.Dump, "the password is write-only: the dump says only whether it is set")
			require.True(t, p.SessionRead, "a machine credential is not told whether a password is set")
			require.True(t, admin.IsSecretKey(k), "the password is sealed at rest")
			continue
		}
		require.Equal(t, admin.DumpHidden, p.Dump, k)
	}
	require.Contains(t, admin.SecretKeys(), admin.KeySMTPPassword)
}

// smtpReadStore is a store whose saved outgoing-mail state the test changes
// between reads, and which can be made to fail a read.
type smtpReadStore struct {
	*fakeAdminStore
	st    admin.StoredSMTP
	err   error
	reads int
}

func (r *smtpReadStore) ReadSMTP(context.Context) (admin.StoredSMTP, error) {
	r.reads++
	return r.st, r.err
}

func (r *smtpReadStore) SaveSMTP(context.Context, admin.SMTPSettings, *admin.SMTPSecret, admin.SaveAudit) error {
	return errors.New("not used")
}

func (r *smtpReadStore) ClearSMTP(context.Context, admin.StateAudit) error {
	return errors.New("not used")
}

func (r *smtpReadStore) SetSMTPEnabled(context.Context, bool, admin.StateAudit) error {
	return errors.New("not used")
}

// The mail sender's reader reads the saved state on every call, so a change
// between two sends is the one the second send uses, and a failed read is an
// error, never a configuration that says "off".
func TestEffectiveEmailSource_ReadsEveryCall(t *testing.T) {
	store := &smtpReadStore{fakeAdminStore: newFakeAdminStore()}
	svc := admin.NewService(store)
	env := admin.SMTPEnv{}
	read := svc.EffectiveEmailSource(env)

	store.st = admin.StoredSMTP{Host: "mail.example.com", From: "h@example.com"}
	eff, err := read(context.Background())
	require.NoError(t, err)
	require.Equal(t, admin.SourceSettings, eff.Source)
	require.True(t, eff.On())

	store.st = admin.StoredSMTP{Host: "mail.example.com", From: "h@example.com", Enabled: ptrBool(false)}
	eff, err = read(context.Background())
	require.NoError(t, err)
	require.False(t, eff.On(), "the second read sees the switch")
	require.Equal(t, 2, store.reads)

	boom := errors.New("database unavailable")
	store.err = boom
	_, err = read(context.Background())
	require.ErrorIs(t, err, boom)
}

func ptrBool(b bool) *bool { return &b }
