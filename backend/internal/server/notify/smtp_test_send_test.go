package notify

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// TestSendSMTPTest_Stages runs the test send through each step of one
// delivery, against the fake server. The result names the step that failed (or
// done), the TLS mode, whether the server signed the client in, and the reply
// code. It never carries a banner or a reply text: the fake's banner and every
// reply carry a marker, and the marker is absent from the result.
func TestSendSMTPTest_Stages(t *testing.T) {
	const marker = "MARKERTEXT"
	pw := admin.NewSMTPSecret("pw")
	const (
		auto     = admin.SecurityAuto
		starttls = admin.SecurityStartTLS
		none     = admin.SecurityNone
	)
	cases := []struct {
		name       string
		c          admin.SMTPConfig
		peer       string
		configure  func(*fakeSMTP)
		lookup     func(string) ([]string, error)
		addr       string // overrides the fake's address when set
		noRootCAs  bool
		wantStage  string
		wantTLS    string
		wantAuth   bool
		wantCode   int
		wantOK     bool
		wantMsgHas string
	}{
		{
			name: "done, STARTTLS, no credentials", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: privateIP,
			wantStage: "done", wantTLS: "starttls", wantOK: true,
		},
		{
			name: "done, signed in", c: admin.SMTPConfig{Port: 587, Security: starttls, User: "u", Password: pw}, peer: privateIP,
			wantStage: "done", wantTLS: "starttls", wantAuth: true, wantOK: true,
		},
		{
			name: "done, implicit TLS", c: admin.SMTPConfig{Port: 465, Security: admin.SecurityTLS}, peer: privateIP,
			configure: func(f *fakeSMTP) { f.implicitTLS = true },
			wantStage: "done", wantTLS: "implicit", wantOK: true,
		},
		{
			// The handshake fails against a plain server: implicit TLS was never
			// reached, so it is not reported.
			name: "implicit TLS to a plain server", c: admin.SMTPConfig{Port: 465, Security: admin.SecurityTLS}, peer: privateIP,
			wantStage: "tls", wantTLS: "none", wantMsgHas: "TLS handshake failed",
		},
		{
			// The handshake holds and the greeting is refused: that is connect.
			name: "greeting refused after implicit TLS", c: admin.SMTPConfig{Port: 465, Security: admin.SecurityTLS}, peer: privateIP,
			configure: func(f *fakeSMTP) { f.implicitTLS = true; f.banner = "554 " + marker },
			wantStage: "connect", wantTLS: "implicit", wantMsgHas: "greeting",
		},
		{
			name: "connect refused", c: admin.SMTPConfig{Port: 587, Security: auto}, addr: "127.0.0.1:1",
			wantStage: "connect", wantTLS: "none", wantMsgHas: "could not connect",
		},
		{
			name: "unresolvable name", c: admin.SMTPConfig{Port: 587, Security: auto},
			lookup: func(host string) ([]string, error) {
				return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
			},
			wantStage: "connect", wantTLS: "none", wantMsgHas: "does not resolve",
		},
		{
			name: "guarded address", c: admin.SMTPConfig{Port: 587, Security: auto}, addr: "169.254.169.254:587",
			wantStage: "connect", wantTLS: "none", wantMsgHas: "not allowed",
		},
		{
			name: "untrusted certificate", c: admin.SMTPConfig{Port: 587, Security: starttls}, peer: privateIP, noRootCAs: true,
			wantStage: "tls", wantTLS: "none", wantMsgHas: "not trusted",
		},
		{
			name: "no STARTTLS, public peer", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: publicIP,
			configure: func(f *fakeSMTP) { f.hideSTARTTLS = true },
			wantStage: "tls", wantTLS: "none", wantMsgHas: "not encrypted",
		},
		{
			name: "535 from AUTH", c: admin.SMTPConfig{Port: 587, Security: starttls, User: "u", Password: pw}, peer: privateIP,
			configure: func(f *fakeSMTP) { f.authAnswer = "535 5.7.8 " + marker },
			wantStage: "auth", wantTLS: "starttls", wantCode: 535, wantMsgHas: "code 535",
		},
		{
			name: "MAIL FROM refused", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: privateIP,
			configure: func(f *fakeSMTP) { f.mailAnswer = "550 5.1.8 " + marker },
			wantStage: "mail_from", wantTLS: "starttls", wantCode: 550,
		},
		{
			name: "RCPT TO refused, a permanent refusal", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: privateIP,
			configure: func(f *fakeSMTP) { f.rcptAnswer = "550 5.1.1 " + marker },
			wantStage: "rcpt", wantTLS: "starttls", wantCode: 550, wantMsgHas: "code 550",
		},
		{
			name: "DATA refused", c: admin.SMTPConfig{Port: 587, Security: auto}, peer: privateIP,
			configure: func(f *fakeSMTP) { f.dataAnswer = "554 " + marker },
			wantStage: "data", wantTLS: "starttls", wantCode: 554,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeSMTP(t, func(f *fakeSMTP) {
				f.banner = "220 " + marker
				if tc.configure != nil {
					tc.configure(f)
				}
			})
			o := modeOpts(t, f, tc.c, tc.peer)
			if tc.addr != "" {
				o.Addr, o.dial = tc.addr, nil
				o.Timeout = 5 * time.Second
			}
			if tc.lookup != nil {
				o.dial, o.lookup = nil, tc.lookup
			}
			if tc.noRootCAs {
				o.RootCAs = nil
			}
			got := smtpTestSend(context.Background(), o, "help@example.test", "someone@example.test", "[Test] subject", "body")

			require.Equal(t, tc.wantStage, got.Stage)
			require.Equal(t, tc.wantTLS, got.TLS)
			require.Equal(t, tc.wantAuth, got.Authenticated)
			require.Equal(t, tc.wantCode, got.Code)
			require.Equal(t, tc.wantOK, got.OK)
			if tc.wantMsgHas != "" {
				require.Contains(t, got.Message, tc.wantMsgHas)
			}
			if tc.wantOK {
				require.Empty(t, got.Message)
			}
			raw, err := json.Marshal(got)
			require.NoError(t, err)
			require.NotContains(t, string(raw), marker, "a banner or a reply text reached the result")
			require.False(t, strings.Contains(got.Message, marker))
		})
	}
}

// TestSendSMTPTest_RefusedBeforeAnyBytes pins that a refused peer is never
// spoken to: the result is connect, with no code, and the fake sees no command.
func TestSendSMTPTest_RefusedBeforeAnyBytes(t *testing.T) {
	f := newFakeSMTP(t, nil)
	o := modeOpts(t, f, admin.SMTPConfig{Port: 587, Security: admin.SecurityAuto}, "")
	o.dial = dialAs("169.254.169.254")
	got := smtpTestSend(context.Background(), o, "help@example.test", "someone@example.test", "[Test] s", "b")
	require.False(t, got.OK)
	require.Equal(t, "connect", got.Stage)
	require.Equal(t, 0, got.Code)
	delivered, auth, mail, _ := f.snapshot()
	require.Zero(t, delivered+auth+mail)
}

// TestSendSMTPTest_GuardedAddressIsRefusedFirst: the guard refuses a metadata
// address before any connection is made (the Control hook), and the result is
// the fixed sentence, at once.
func TestSendSMTPTest_GuardedAddressIsRefusedFirst(t *testing.T) {
	c := admin.SMTPConfig{Host: "169.254.169.254", Port: 587, From: "help@example.test", Security: admin.SecurityAuto}
	start := time.Now()
	got := (&EmailDispatcher{}).SendSMTPTest(context.Background(), c, "someone@example.test")
	require.False(t, got.OK)
	require.Equal(t, "connect", got.Stage)
	require.Equal(t, errSMTPRefused.Error(), got.Message)
	require.Less(t, time.Since(start), 2*time.Second)
}

// TestSendSMTPTest_MalformedSenderIsAFixedSentence: a sender the message builder
// refuses fails at mail_from with a fixed sentence, never the parser's text, and
// nothing is dialled.
func TestSendSMTPTest_MalformedSenderIsAFixedSentence(t *testing.T) {
	for _, from := range []string{"a@example.test, b@corp.test", "Help Desk help@example.test"} {
		o := smtpOptions{Addr: "127.0.0.1:1", Timeout: time.Second, dial: func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("a refused sender must not dial")
			return nil, nil
		}}
		got := smtpTestSend(context.Background(), o, from, "someone@example.test", "[Test] s", "b")
		require.False(t, got.OK)
		require.Equal(t, "mail_from", got.Stage, from)
		require.NotContains(t, got.Message, "invalid sender", from)
		require.NotContains(t, got.Message, "mail:", from)
		require.Equal(t, "The sender or recipient address is not valid for this server.", got.Message)
	}
}
