package notify

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

var testMsg = []byte("Subject: x\r\n\r\nbody")

const (
	publicIP  = "203.0.113.9" // TEST-NET-3: never private
	privateIP = "10.1.2.3"
)

func TestUsesImplicitTLS(t *testing.T) {
	for port, want := range map[int]bool{465: true, 587: false, 25: false, 2525: false, 0: false} {
		require.Equal(t, want, usesImplicitTLS(port), "port %d", port)
	}
}

func TestIsPrivateIP(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1":          true,
		"::1":                true,
		"10.0.0.1":           true,
		"172.16.0.1":         true,
		"172.31.255.255":     true,
		"172.15.255.255":     false,
		"172.32.0.1":         false,
		"192.168.1.1":        true,
		"192.169.0.1":        false,
		"fc00::1":            true,
		"fd12:3456::1":       true,
		"fe80::1":            false,
		"2001:db8::1":        false,
		"8.8.8.8":            false,
		"169.254.1.1":        false,
		"::ffff:10.0.0.1":    true,
		"::ffff:203.0.113.9": false,
		"100.64.0.1":         false, // carrier-grade NAT is not RFC 1918
	}
	for ip, want := range cases {
		require.Equal(t, want, isPrivateIP(net.ParseIP(ip)), ip)
	}
	require.False(t, isPrivateIP(nil))
}

func TestSMTPOptionsFor_PortDecidesImplicitTLS(t *testing.T) {
	o := smtpOptionsFor(admin.SMTPConfig{Host: "mail.example.com", Port: 465, Security: admin.SecurityAuto,
		User: "u", Password: admin.NewSMTPSecret("p")})
	require.True(t, o.Implicit)
	require.Equal(t, "mail.example.com:465", o.Addr)
	require.Equal(t, "u", o.User)
	require.Equal(t, "p", o.Password.Reveal())

	o = smtpOptionsFor(admin.SMTPConfig{Host: "mail.example.com", Port: 587, Security: admin.SecurityAuto})
	require.False(t, o.Implicit)
	require.Equal(t, "mail.example.com:587", o.Addr)
}

// The mode decides implicit TLS, not the port, except in auto.
func TestSMTPOptionsFor_ModeDecidesImplicitTLS(t *testing.T) {
	for _, tc := range []struct {
		mode admin.Security
		port int
		want bool
	}{
		{admin.SecurityTLS, 587, true},
		{admin.SecurityTLS, 465, true},
		{admin.SecurityStartTLS, 465, false},
		{admin.SecurityNone, 465, false},
		{admin.SecurityAuto, 465, true},
		{admin.SecurityAuto, 587, false},
	} {
		require.Equal(t, tc.want, smtpOptionsFor(admin.SMTPConfig{Host: "h", Port: tc.port, Security: tc.mode}).Implicit,
			"%s on %d", tc.mode, tc.port)
	}
}

// Every row of the rule. The server is always on loopback; dialAs makes the
// client see it as a public or a private address.
func TestSendMail_TLSRule(t *testing.T) {
	cases := []struct {
		name         string
		password     string // "" means no password
		userOnly     bool   // a user name with no password
		implicit     bool
		hideSTARTTLS bool
		peer         string
		wantErr      string // "" means delivered
	}{
		// Password set: TLS always, wherever the server is.
		{name: "password, public, STARTTLS", password: "pw", peer: publicIP},
		{name: "password, private, STARTTLS", password: "pw", peer: privateIP},
		{name: "password, loopback, STARTTLS", password: "pw", peer: "127.0.0.1"},
		{name: "password, public, no STARTTLS", password: "pw", peer: publicIP, hideSTARTTLS: true, wantErr: "STARTTLS"},
		{name: "password, private, no STARTTLS", password: "pw", peer: privateIP, hideSTARTTLS: true, wantErr: "STARTTLS"},
		{name: "password, loopback, no STARTTLS", password: "pw", peer: "127.0.0.1", hideSTARTTLS: true, wantErr: "STARTTLS"},
		{name: "password, public, implicit TLS (465)", password: "pw", implicit: true, peer: publicIP},
		{name: "password, private, implicit TLS (465)", password: "pw", implicit: true, peer: privateIP},

		// No password: plain allowed to a private address only.
		{name: "no password, private, no STARTTLS", peer: privateIP, hideSTARTTLS: true},
		{name: "no password, loopback, no STARTTLS", peer: "127.0.0.1", hideSTARTTLS: true},
		{name: "no password, public, no STARTTLS", peer: publicIP, hideSTARTTLS: true, wantErr: "STARTTLS"},

		// A user name is a credential too: AUTH PLAIN sends it in the clear, and
		// "no password" must not be read as "nothing to protect".
		{name: "user only, private, no STARTTLS", userOnly: true, peer: privateIP, hideSTARTTLS: true, wantErr: "STARTTLS"},
		{name: "user only, loopback, no STARTTLS", userOnly: true, peer: "127.0.0.1", hideSTARTTLS: true, wantErr: "STARTTLS"},
		{name: "user only, public, no STARTTLS", userOnly: true, peer: publicIP, hideSTARTTLS: true, wantErr: "STARTTLS"},
		{name: "user only, private, STARTTLS", userOnly: true, peer: privateIP},
		{name: "user only, private, implicit TLS (465)", userOnly: true, implicit: true, peer: privateIP},
		{name: "no password, public, STARTTLS", peer: publicIP},
		{name: "no password, private, STARTTLS", peer: privateIP},
		{name: "no password, public, implicit TLS (465)", implicit: true, peer: publicIP},
		{name: "no password, private, implicit TLS (465)", implicit: true, peer: privateIP},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newFakeSMTP(t, func(f *fakeSMTP) {
				f.implicitTLS = tc.implicit
				f.hideSTARTTLS = tc.hideSTARTTLS
			})
			opts := smtpOptions{
				Addr: srv.addr(), Password: admin.NewSMTPSecret(tc.password), Implicit: tc.implicit,
				Timeout: 5 * time.Second, RootCAs: srv.pool, dial: dialAs(tc.peer),
			}
			if tc.password != "" || tc.userOnly {
				opts.User = "user"
			}
			err := sendMail(context.Background(), opts, "from@example.com", "to@example.com", testMsg)

			delivered, auth, _, plaintextAuth := srv.snapshot()
			require.False(t, plaintextAuth, "credentials were sent on an unencrypted connection")
			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				require.Zero(t, delivered, "a refused send still delivered")
				require.Zero(t, auth, "a refused send still authenticated")
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, delivered)
			if tc.password != "" || tc.userOnly {
				require.Equal(t, 1, auth)
			}
		})
	}
}

// The clear error names the cause, so the admin warning can show it.
func TestSendMail_PasswordWithoutSTARTTLSSaysWhy(t *testing.T) {
	srv := newFakeSMTP(t, func(f *fakeSMTP) { f.hideSTARTTLS = true })
	err := sendMail(context.Background(), smtpOptions{Addr: srv.addr(), User: "u", Password: admin.NewSMTPSecret("p"), Timeout: 5 * time.Second, RootCAs: srv.pool},
		"from@example.com", "to@example.com", testMsg)
	require.EqualError(t, err, "SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send")
}

func TestSendMail_PublicServerWithoutSTARTTLSSaysWhy(t *testing.T) {
	srv := newFakeSMTP(t, func(f *fakeSMTP) { f.hideSTARTTLS = true })
	err := sendMail(context.Background(), smtpOptions{Addr: srv.addr(), Timeout: 5 * time.Second, RootCAs: srv.pool, dial: dialAs(publicIP)},
		"from@example.com", "to@example.com", testMsg)
	require.EqualError(t, err, "SMTP server does not offer STARTTLS, and the connection is not encrypted, to an address that is not private: refusing to send")
}

// AUTH is often advertised only after STARTTLS, so it is checked after it.
// A relay that never offers it fails the send instead of sending anonymously.
func TestSendMail_UserSetButNoAUTHFails(t *testing.T) {
	srv := newFakeSMTP(t, func(f *fakeSMTP) { f.hideAUTH = true })
	err := sendMail(context.Background(), smtpOptions{Addr: srv.addr(), User: "u", Password: admin.NewSMTPSecret("p"), Timeout: 5 * time.Second, RootCAs: srv.pool},
		"from@example.com", "to@example.com", testMsg)
	require.EqualError(t, err, "SMTP server does not offer AUTH but a user name is set")
	delivered, auth, mail, _ := srv.snapshot()
	require.Zero(t, delivered)
	require.Zero(t, auth)
	require.Zero(t, mail, "went on to MAIL FROM after refusing")
}

// No user: nothing to authenticate, so a server with no AUTH is fine.
func TestSendMail_NoUserNoAUTHDelivers(t *testing.T) {
	srv := newFakeSMTP(t, func(f *fakeSMTP) { f.hideAUTH = true })
	err := sendMail(context.Background(), smtpOptions{Addr: srv.addr(), Timeout: 5 * time.Second, RootCAs: srv.pool},
		"from@example.com", "to@example.com", testMsg)
	require.NoError(t, err)
	delivered, _, _, _ := srv.snapshot()
	require.Equal(t, 1, delivered)
}

// Port 465 against a server that talks plain SMTP must fail at the handshake,
// not hang until the timeout (it used to hang: the client waited for a banner
// the server was waiting for the client to prompt).
func TestSendMail_ImplicitTLSAgainstAPlainServerFailsFast(t *testing.T) {
	srv := newFakeSMTP(t, nil) // speaks plain SMTP
	start := time.Now()
	err := sendMail(context.Background(), smtpOptions{Addr: srv.addr(), Implicit: true, Timeout: 5 * time.Second, RootCAs: srv.pool},
		"from@example.com", "to@example.com", testMsg)
	require.Error(t, err)
	require.Less(t, time.Since(start), 3*time.Second)
	delivered, _, _, _ := srv.snapshot()
	require.Zero(t, delivered)
}

// A certificate the client does not trust is not talked to. The test hook only
// adds a root; without it the self-signed certificate must be refused.
func TestSendMail_UntrustedCertificateIsRefused(t *testing.T) {
	srv := newFakeSMTP(t, nil)
	err := sendMail(context.Background(), smtpOptions{Addr: srv.addr(), User: "u", Password: admin.NewSMTPSecret("p"), Timeout: 5 * time.Second},
		"from@example.com", "to@example.com", testMsg)
	require.EqualError(t, err, "SMTP TLS: the server's certificate is not trusted")
	delivered, auth, _, _ := srv.snapshot()
	require.Zero(t, delivered)
	require.Zero(t, auth)
}
