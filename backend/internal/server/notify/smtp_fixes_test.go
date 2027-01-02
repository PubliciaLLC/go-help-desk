package notify

import (
	"bytes"
	"context"
	"log/slog"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// An IPv6 host is spelled bare or in brackets in the environment, and both must
// dial: the bracketed form is what SMTP_HOST=[::1] has always meant.
func TestSMTPOptionsFor_BareAndBracketedIPv6(t *testing.T) {
	for _, host := range []string{"::1", "[::1]", "fd12::25", "[fd12::25]"} {
		o := smtpOptionsFor(admin.SMTPConfig{Host: host, Port: 587, Security: admin.SecurityAuto})
		want := "[" + host + "]:587"
		if host[0] == '[' {
			want = host + ":587"
		}
		require.Equal(t, want, o.Addr, host)
	}
	require.Equal(t, "mail.example.com:587",
		smtpOptionsFor(admin.SMTPConfig{Host: "mail.example.com", Port: 587}).Addr, "a name is unchanged")
}

// A send to the IPv6 loopback, in both spellings, delivers end to end.
func TestSendMail_IPv6LoopbackBothSpellings(t *testing.T) {
	ln, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback on this machine:", err)
	}
	_ = ln.Close()
	for _, host := range []string{"::1", "[::1]"} {
		t.Run(host, func(t *testing.T) {
			f := newFakeSMTPOn(t, "[::1]:0", func(f *fakeSMTP) { f.hideSTARTTLS = true })
			port := f.ln.Addr().(*net.TCPAddr).Port
			o := smtpOptionsFor(admin.SMTPConfig{Host: host, Port: port, Security: admin.SecurityAuto})
			o.Timeout, o.RootCAs = 5*time.Second, f.pool
			require.NoError(t, sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg))
			delivered, _, _, _ := f.snapshot()
			require.Equal(t, 1, delivered)
		})
	}
}

// The password must not reach a log at AUTH, even at Debug: the send is traced
// with the secret's redacted form only.
func TestSendMail_PasswordNeverLoggedAtAuth(t *testing.T) {
	const pw = "PW-MARKER-auth-log"
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	f := newFakeSMTP(t, func(f *fakeSMTP) { f.authAnswer = "535 5.7.8 AUTH-LOG-MARKER bad" })
	c := admin.SMTPConfig{Port: 587, Security: admin.SecurityStartTLS, User: "u", Password: admin.NewSMTPSecret(pw)}
	err := sendMail(context.Background(), modeOpts(t, f, c, ""), "from@example.com", "to@example.com", testMsg)
	require.ErrorContains(t, err, "SMTP authentication")
	assertNoLeak(t, err, pw, "AUTH-LOG-MARKER")
	require.NotContains(t, logs.String(), pw)
	require.NotContains(t, logs.String(), "AUTH-LOG-MARKER")
}

// The reply text of MAIL FROM and DATA never reaches an error, as with RCPT TO.
func TestSendMail_MailAndDataReplyTextNeverInErrors(t *testing.T) {
	c := admin.SMTPConfig{Port: 587, Security: admin.SecurityStartTLS, User: "u", Password: admin.NewSMTPSecret("pw")}
	cases := []struct {
		name  string
		setup func(*fakeSMTP)
		stage string
	}{
		{"MAIL FROM", func(f *fakeSMTP) { f.mailAnswer = "550 5.7.1 MAILFROM-MARKER" }, "SMTP MAIL FROM"},
		{"DATA", func(f *fakeSMTP) { f.dataAnswer = "554 DATA-MARKER no" }, "SMTP DATA"},
		{"after the message", func(f *fakeSMTP) { f.queuedAnswer = "554 QUEUED-MARKER no" }, "SMTP DATA"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSMTP(t, tc.setup)
			err := sendMail(context.Background(), modeOpts(t, f, c, ""), "from@example.com", "to@example.com", testMsg)
			require.ErrorContains(t, err, tc.stage)
			assertNoLeak(t, err, "MAILFROM-MARKER", "DATA-MARKER", "QUEUED-MARKER")
		})
	}
}

// A certificate the system does not trust is refused on implicit TLS too: the
// tls mode on any port, and auto on 465. Neither may skip verification.
func TestSendMail_UntrustedCertificateOnImplicitTLS(t *testing.T) {
	pw := admin.NewSMTPSecret("pw")
	for name, c := range map[string]admin.SMTPConfig{
		"tls mode on 587": {Port: 587, Security: admin.SecurityTLS, Password: pw, User: "u"},
		"auto on 465":     {Port: 465, Security: admin.SecurityAuto, Password: pw, User: "u"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeSMTP(t, func(f *fakeSMTP) { f.implicitTLS = true })
			o := modeOpts(t, f, c, "")
			o.RootCAs = nil
			err := sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg)
			require.EqualError(t, err, "SMTP TLS: the server's certificate is not trusted")
			delivered, auth, _, _ := f.snapshot()
			require.Zero(t, delivered)
			require.Zero(t, auth)
		})
	}
}

// A 454 answer to STARTTLS is a reply the server gave, named by its code. It is
// not a TLS failure.
func TestSendMail_STARTTLSRefusedIsNamedByItsCode(t *testing.T) {
	f := newFakeSMTP(t, func(f *fakeSMTP) { f.starttlsAnswer = "454 4.7.0 STARTTLS-MARKER try later" })
	c := admin.SMTPConfig{Port: 587, Security: admin.SecurityStartTLS, User: "u", Password: admin.NewSMTPSecret("pw")}
	err := sendMail(context.Background(), modeOpts(t, f, c, ""), "from@example.com", "to@example.com", testMsg)
	require.EqualError(t, err, "SMTP STARTTLS: the server replied with code 454")
	assertNoLeak(t, err, "STARTTLS-MARKER")
}

// A black-hole address with a tiny timeout gives up at the timeout, and the
// send reports that it could not connect.
func TestSendMail_DialTimeoutIsBounded(t *testing.T) {
	c := admin.SMTPConfig{Host: "10.255.255.1", Port: 587, Security: admin.SecurityNone}
	o := smtpOptionsFor(c)
	o.Timeout = 50 * time.Millisecond
	start := time.Now()
	err := sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg)
	require.Error(t, err)
	require.Less(t, time.Since(start), 5*time.Second)
	require.Contains(t, []error{errSMTPConnect, errSMTPRefused}, err)
}

// A name that resolves to a link-local address and then to loopback dials
// loopback: the refused address is never connected to, and the next is tried.
// lookup stands in for the resolver, which the test cannot make answer.
func TestSendMail_NameResolvingToLinkLocalThenLoopbackDialsLoopback(t *testing.T) {
	f := newFakeSMTP(t, func(f *fakeSMTP) { f.hideSTARTTLS = true })
	port := f.ln.Addr().(*net.TCPAddr).Port
	o := smtpOptionsFor(admin.SMTPConfig{Host: "mail.example.test", Port: port, Security: admin.SecurityAuto})
	o.Timeout = 5 * time.Second
	o.lookup = func(string) ([]string, error) { return []string{"169.254.1.1", "127.0.0.1"}, nil }
	require.NoError(t, sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg))
	delivered, _, _, _ := f.snapshot()
	require.Equal(t, 1, delivered)
}

// The guard acts before the connect. A refused address answers at once, with no
// SYN, so the answer does not depend on the port being open (no port oracle).
func TestDialGuard_RefusesBeforeTheConnect(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    admin.SMTPConfig
		addr string
	}{
		{"tls mode to a metadata address", admin.SMTPConfig{Port: 465, Security: admin.SecurityTLS}, "169.254.169.254"},
		{"plain mode to a metadata address", admin.SMTPConfig{Port: 587, Security: admin.SecurityNone}, "169.254.169.254"},
		{"closed port", admin.SMTPConfig{Port: 1, Security: admin.SecurityNone}, "169.254.169.254"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := smtpOptionsFor(tc.c)
			o.Addr = net.JoinHostPort(tc.addr, strconv.Itoa(tc.c.Port))
			o.Timeout = 5 * time.Second
			start := time.Now()
			err := sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg)
			require.ErrorIs(t, err, errSMTPRefused)
			require.Less(t, time.Since(start), 2*time.Second, "it connected before refusing")
		})
	}
}

// The Control hook itself: a refused address is an error, and an allowed one is not.
func TestRefuseControl(t *testing.T) {
	require.ErrorIs(t, refuseControl("tcp", "169.254.169.254:587", nil), errSMTPRefused)
	require.ErrorIs(t, refuseControl("tcp", "[fe80::1%en0]:587", nil), errSMTPRefused)
	require.ErrorIs(t, refuseControl("tcp", "0.0.0.0:587", nil), errSMTPRefused)
	require.NoError(t, refuseControl("tcp", "127.0.0.1:587", nil))
	require.NoError(t, refuseControl("tcp", "10.0.0.1:587", nil))
}

// A name that does not resolve says so, in its own fixed sentence.
func TestSendMail_DNSFailureSaysTheNameDoesNotResolve(t *testing.T) {
	o := smtpOptionsFor(admin.SMTPConfig{Host: "no-such-host.test", Port: 587, Security: admin.SecurityAuto})
	o.Timeout = 5 * time.Second
	o.lookup = func(string) ([]string, error) {
		return nil, &net.DNSError{Err: "no such host", Name: "no-such-host.test", IsNotFound: true}
	}
	err := sendMail(context.Background(), o, "from@example.com", "to@example.com", testMsg)
	require.EqualError(t, err, "The name does not resolve.")
}

// Plain SMTP is refused with the cause named: the credentials, or the address.
func TestSendMail_PlainRefusalNamesItsCause(t *testing.T) {
	cases := []struct {
		name string
		c    admin.SMTPConfig
		peer string
		want string
	}{
		{"password without user, auto", admin.SMTPConfig{Port: 587, Security: admin.SecurityAuto, Password: admin.NewSMTPSecret("pw")}, privateIP,
			"SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send"},
		{"user, none", admin.SMTPConfig{Port: 587, Security: admin.SecurityNone, User: "u"}, privateIP,
			"the SMTP connection is not encrypted, and a user name or password is set: refusing to send"},
		{"public, auto", admin.SMTPConfig{Port: 587, Security: admin.SecurityAuto}, publicIP,
			"SMTP server does not offer STARTTLS, and the connection is not encrypted, to an address that is not private: refusing to send"},
		{"public, none", admin.SMTPConfig{Port: 587, Security: admin.SecurityNone}, publicIP,
			"the SMTP connection is not encrypted, and the address is not private: refusing to send"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSMTP(t, func(f *fakeSMTP) { f.hideSTARTTLS = true })
			err := sendMail(context.Background(), modeOpts(t, f, tc.c, tc.peer), "from@example.com", "to@example.com", testMsg)
			require.EqualError(t, err, tc.want)
		})
	}
}

// Plain SMTP with a password but no user name: the password is not sent, but it
// is set, so the connection is refused. It is not sent anonymously either.
func TestSendMail_PasswordWithoutUserIsNotSentPlain(t *testing.T) {
	f := newFakeSMTP(t, func(f *fakeSMTP) { f.hideSTARTTLS = true })
	c := admin.SMTPConfig{Port: 587, Security: admin.SecurityAuto, Password: admin.NewSMTPSecret("pw")}
	err := sendMail(context.Background(), modeOpts(t, f, c, privateIP), "from@example.com", "to@example.com", testMsg)
	require.ErrorContains(t, err, "not encrypted")
	delivered, _, mail, plaintextAuth := f.snapshot()
	require.False(t, plaintextAuth)
	require.Zero(t, delivered)
	require.Zero(t, mail)
}
