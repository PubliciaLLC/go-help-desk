package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// modeOpts is the delivery the configuration builds, aimed at the fake server.
// peer, when set, is the address the connection is made to look as if it
// reached.
func modeOpts(t *testing.T, f *fakeSMTP, c admin.SMTPConfig, peer string) smtpOptions {
	t.Helper()
	o := smtpOptionsFor(c)
	o.Addr, o.RootCAs, o.Timeout = f.addr(), f.pool, 5*time.Second
	if peer != "" {
		o.dial = dialAs(peer)
	}
	return o
}

// TestSecurityModes runs each mode through the same fake server. The table is
// the whole rule: what the client will send, and where, for each mode.
func TestSecurityModes(t *testing.T) {
	const (
		auto     = admin.SecurityAuto
		starttls = admin.SecurityStartTLS
		tlsMode  = admin.SecurityTLS
		none     = admin.SecurityNone
	)
	pw := admin.NewSMTPSecret("pw")
	cases := []struct {
		name         string
		c            admin.SMTPConfig
		peer         string
		implicit     bool // the server speaks TLS from the first byte
		hideSTARTTLS bool
		wantErr      string // "" means delivered
		wantSTARTTLS int
	}{
		{name: "auto, no credentials, private, STARTTLS offered", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: privateIP, wantSTARTTLS: 1},
		{name: "auto, no credentials, public, STARTTLS offered", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: publicIP, wantSTARTTLS: 1},
		{name: "auto, no credentials, public, no STARTTLS", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: publicIP, hideSTARTTLS: true, wantErr: "not encrypted"},
		{name: "auto, password, private, no STARTTLS", c: admin.SMTPConfig{Port: 587, Security: auto, Password: pw, User: "u"}, peer: privateIP, hideSTARTTLS: true, wantErr: "not encrypted"},
		{name: "auto, password, port 465, implicit TLS", c: admin.SMTPConfig{Port: 465, Security: auto, Password: pw, User: "u"}, peer: publicIP, implicit: true},
		{name: "tls on 587, password, implicit TLS", c: admin.SMTPConfig{Port: 587, Security: tlsMode, Password: pw, User: "u"}, peer: publicIP, implicit: true},
		{name: "tls on 587, no credentials, private, implicit TLS", c: admin.SMTPConfig{Port: 587, Security: tlsMode}, peer: privateIP, implicit: true},
		{name: "starttls, no credentials, private, no STARTTLS", c: admin.SMTPConfig{Port: 587, Security: starttls}, peer: privateIP, hideSTARTTLS: true, wantErr: "does not offer STARTTLS"},
		{name: "starttls, no credentials, private, STARTTLS offered", c: admin.SMTPConfig{Port: 587, Security: starttls}, peer: privateIP, wantSTARTTLS: 1},
		{name: "starttls, no credentials, public, STARTTLS offered", c: admin.SMTPConfig{Port: 587, Security: starttls}, peer: publicIP, wantSTARTTLS: 1},
		{name: "none, no credentials, private, STARTTLS offered is not used", c: admin.SMTPConfig{Port: 587, Security: none}, peer: privateIP},
		{name: "none, no credentials, public", c: admin.SMTPConfig{Port: 587, Security: none}, peer: publicIP, wantErr: "not encrypted"},
		{name: "none, password, private", c: admin.SMTPConfig{Port: 587, Security: none, Password: pw, User: "u"}, peer: privateIP, wantErr: "not encrypted"},
		{name: "none, user only, private", c: admin.SMTPConfig{Port: 587, Security: none, User: "u"}, peer: privateIP, wantErr: "not encrypted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSMTP(t, func(f *fakeSMTP) {
				f.implicitTLS = tc.implicit
				f.hideSTARTTLS = tc.hideSTARTTLS
			})
			err := sendMail(context.Background(), modeOpts(t, f, tc.c, tc.peer), "from@example.com", "to@example.com", testMsg)
			delivered, auth, _, plaintextAuth := f.snapshot()
			require.False(t, plaintextAuth, "credentials went out unencrypted")
			require.Equal(t, tc.wantSTARTTLS, f.starttlsCount())
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Zero(t, delivered)
				require.Zero(t, auth)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, delivered)
		})
	}
}

// The post-connect check: the connection reached the address, and it is
// refused before a byte is exchanged. dialAs makes a loopback server look as if
// it were at the address. The refusal before the connect is the Control hook,
// tested in smtp_fixes_test.go, and a name that resolves to a refused address
// then a loopback one is tested there too.
func TestSMTPDialGuard(t *testing.T) {
	for _, ip := range []string{"169.254.169.254", "fe80::1", "100.100.100.200", "fd00:ec2::254", "0.0.0.0", "224.0.0.1", "ff02::1"} {
		t.Run("refused "+ip, func(t *testing.T) {
			f := newFakeSMTP(t, nil)
			c := admin.SMTPConfig{Port: 587, Security: admin.SecurityStartTLS, User: "u", Password: admin.NewSMTPSecret("pw")}
			err := sendMail(context.Background(), modeOpts(t, f, c, ip), "from@example.com", "to@example.com", testMsg)
			require.ErrorContains(t, err, "not allowed")
			delivered, auth, mail, _ := f.snapshot()
			require.Zero(t, delivered)
			require.Zero(t, auth)
			require.Zero(t, mail, "spoke SMTP to a refused address")
		})
	}
	// Loopback, private, and carrier-grade NAT are not refused. Encryption is
	// required to get there, because CGNAT is not a private peer.
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1"} {
		t.Run("allowed "+ip, func(t *testing.T) {
			f := newFakeSMTP(t, nil)
			c := admin.SMTPConfig{Port: 587, Security: admin.SecurityStartTLS, User: "u", Password: admin.NewSMTPSecret("pw")}
			require.NoError(t, sendMail(context.Background(), modeOpts(t, f, c, ip), "from@example.com", "to@example.com", testMsg))
		})
	}
}

// A certificate the system does not trust fails with a fixed sentence, and the
// connection is not used.
func TestSendMail_CertificateFailureIsAFixedSentence(t *testing.T) {
	f := newFakeSMTP(t, nil)
	c := admin.SMTPConfig{Port: 587, Security: admin.SecurityStartTLS, User: "u", Password: admin.NewSMTPSecret("pw")}
	o := modeOpts(t, f, c, "")
	o.RootCAs = nil // the test pool would trust the fake; production uses the system roots
	err := sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg)
	require.EqualError(t, err, "SMTP TLS: the server's certificate is not trusted")
	delivered, auth, _, _ := f.snapshot()
	require.Zero(t, delivered)
	require.Zero(t, auth)
}

// The server's reply text, its banner and the password never reach an error,
// whatever stage fails. The markers are in each place the server or the
// configuration could put them.
func TestSendMail_ErrorsCarryNoBannerReplyOrPassword(t *testing.T) {
	const pwMarker = "PW-MARKER-hunter2"
	c := admin.SMTPConfig{Port: 587, Security: admin.SecurityStartTLS, User: "u", Password: admin.NewSMTPSecret(pwMarker)}
	cases := []struct {
		name  string
		setup func(*fakeSMTP)
		want  string
	}{
		{"banner", func(f *fakeSMTP) { f.banner = "554 BANNER-MARKER go away" }, "SMTP greeting"},
		{"auth reply", func(f *fakeSMTP) { f.authAnswer = "535 5.7.8 AUTH-MARKER bad" }, "SMTP authentication"},
		{"rcpt reply", func(f *fakeSMTP) { f.rcptAnswer = "550 5.7.1 RELAY-MARKER denied" }, "SMTP RCPT TO"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSMTP(t, tc.setup)
			o := modeOpts(t, f, c, "")
			if tc.name == "rcpt reply" {
				o.Password = admin.NewSMTPSecret("")
				o.User = ""
				o.Mode = admin.SecurityNone // plain to a loopback peer: no credentials to protect
			}
			err := sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg)
			require.ErrorContains(t, err, tc.want)
			assertNoLeak(t, err, "BANNER-MARKER", "AUTH-MARKER", "RELAY-MARKER", pwMarker)
			require.NotContains(t, fmt.Sprintf("%+v", o), pwMarker, "the options print the password")
		})
	}
}

// assertNoLeak fails when a marker is in the error as Error, %v or %+v.
func assertNoLeak(t *testing.T, err error, markers ...string) {
	t.Helper()
	require.Error(t, err)
	for _, s := range []string{err.Error(), fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err)} {
		for _, m := range markers {
			require.NotContains(t, s, m)
		}
	}
}

// Through the dispatcher: a send that fails leaves the password in no error
// and no log line, and the configuration prints without it.
func TestEmailDispatcher_PasswordNeverInLogsOrErrors(t *testing.T) {
	const pwMarker = "PW-MARKER-dispatch"
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	f := newFakeSMTP(t, func(f *fakeSMTP) { f.banner = "554 BANNER-MARKER" })
	eff := settingsEffective(t, f.addr(), admin.SecurityStartTLS, admin.NewSMTPSecret(pwMarker))
	d, err := NewEmailDispatcher(testBase(), fixedSource(eff))
	require.NoError(t, err)

	err = d.SendVerificationEmail(context.Background(), "to@example.com", "tok", "https://help.example.com")
	require.Error(t, err)
	assertNoLeak(t, err, pwMarker, "BANNER-MARKER")
	require.NotContains(t, logs.String(), pwMarker)
	require.NotContains(t, fmt.Sprintf("%+v %v", eff, d), pwMarker)
	require.NotContains(t, fmt.Sprintf("%+v", eff.Config), pwMarker)
}

// Rows settled as permanent are the ones retrying cannot fix: an address the
// server says does not exist. Any other 5xx is retried, and its text is not kept.
func TestSendMail_RcptFailureClassesAndNoText(t *testing.T) {
	c := admin.SMTPConfig{Port: 587, Security: admin.SecurityNone, Host: "127.0.0.1"}
	for reply, permanent := range map[string]bool{
		"550 5.1.1 no such user RCPT-MARKER": true,
		"550 5.7.1 relaying denied":          false,
	} {
		f := newFakeSMTP(t, func(f *fakeSMTP) { f.rcptAnswer = reply })
		err := sendMail(context.Background(), modeOpts(t, f, c, ""), "from@example.com", "to@example.com", testMsg)
		require.Error(t, err)
		require.Equal(t, permanent, errors.Is(err, ErrPermanent), reply)
		assertNoLeak(t, err, "RCPT-MARKER", "relaying denied", "no such user")
	}
}
