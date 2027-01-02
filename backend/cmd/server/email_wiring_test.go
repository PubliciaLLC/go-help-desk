package main

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// Every SMTP field of the environment reaches the outgoing-mail reader, the
// password included.
func TestSMTPEnv_CarriesEveryField(t *testing.T) {
	cfg := &config.Config{SMTPHost: "mail.example.com", SMTPPort: 2525, SMTPUser: "u",
		SMTPPassword: "pw-from-env", SMTPFrom: "h@example.com"}
	e := server.SMTPEnv(cfg)
	require.Equal(t, "mail.example.com", e.Host)
	require.Equal(t, 2525, e.Port)
	require.Equal(t, "u", e.User)
	require.Equal(t, "pw-from-env", e.Password.Reveal())
	require.Equal(t, "h@example.com", e.From)
}

// fixedMail answers every read with one state.
func fixedMail(e admin.EffectiveEmail) notify.EmailConfig {
	return func(context.Context) (admin.EffectiveEmail, error) { return e, nil }
}

func switchedOff() admin.EffectiveEmail {
	off := false
	return admin.EffectiveSMTP(admin.SMTPEnv{Host: "mail.example.com", From: "h@example.com"}, admin.StoredSMTP{Enabled: &off})
}

func switchedOn() admin.EffectiveEmail {
	return admin.EffectiveSMTP(admin.SMTPEnv{Host: "mail.example.com", From: "h@example.com"}, admin.StoredSMTP{})
}

// countSender counts what reaches the sender.
type countSender struct{ n int }

func (c *countSender) Dispatch(context.Context, notification.Event) error { c.n++; return nil }

// With the switch off, the email channel mints no guest link, spends no copy
// budget and sends nothing. With it on, each step runs once.
func TestEmailChannel_SwitchOffMintsNothingAndSendsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		eff  admin.EffectiveEmail
		want int
	}{"off": {switchedOff(), 0}, "on": {switchedOn(), 1}} {
		t.Run(name, func(t *testing.T) {
			sender := &countSender{}
			var guest, cc int
			ch := emailChannel(fixedMail(tc.eff), sender, nil, nil,
				func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
					guest++
					return ev, true, nil
				},
				func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
					cc++
					return ev, true, nil
				})
			// A requester's row takes the guest-link step; a copy's row takes the
			// copy step. Each is one of the two steps the off gate must keep from running.
			ev := notification.Event{Type: notification.EventTicketLinked, TicketID: uuid.New(),
				GuestLink: true, Recipient: "guest@example.com"}
			require.NoError(t, ch.Dispatch(context.Background(), ev))
			copyRow := notification.Event{Type: notification.EventTicketReplied, TicketID: uuid.New(),
				CCMail: []uuid.UUID{uuid.New()}}
			require.NoError(t, ch.Dispatch(context.Background(), copyRow))
			require.Equal(t, tc.want, guest, "guest links minted")
			require.Equal(t, tc.want, cc, "copy steps run")
			require.Equal(t, 2*tc.want, sender.n, "sent")
		})
	}
}

// The verification channel is gated before its step, with the switch off.
func TestVerificationChannel_GatedWhileOff(t *testing.T) {
	ev := notification.Event{Type: notification.EventRegistrationVerify,
		Payload: map[string]any{"pending_id": uuid.NewString()}}
	for name, tc := range map[string]struct {
		eff  admin.EffectiveEmail
		want int
	}{"off": {switchedOff(), 0}, "on": {switchedOn(), 1}} {
		t.Run(name, func(t *testing.T) {
			var steps int
			ch := verificationChannel(fixedMail(tc.eff),
				func(context.Context, uuid.UUID) error { steps++; return nil }, nil, nil)
			require.NoError(t, ch.Dispatch(context.Background(), ev))
			require.Equal(t, tc.want, steps)
		})
	}
}

// #876: the account-created step is wired behind the same gate, so a row queued
// while mail was on is dropped, unsent, once it is off.
func TestVerificationChannel_AccountCreatedIsGated(t *testing.T) {
	ev := notification.Event{Type: notification.EventAccountCreated,
		Payload: map[string]any{"user_id": uuid.NewString(), "sso": false}}
	for name, tc := range map[string]struct {
		eff  admin.EffectiveEmail
		want int
	}{"off": {switchedOff(), 0}, "on": {switchedOn(), 1}} {
		t.Run(name, func(t *testing.T) {
			var steps int
			ch := verificationChannel(fixedMail(tc.eff), nil, nil,
				func(context.Context, notification.Event) error { steps++; return nil })
			require.NoError(t, ch.Dispatch(context.Background(), ev))
			require.Equal(t, tc.want, steps)
		})
	}
}

// captureMail is a minimal SMTP server: it accepts one message and reports it.
func captureMail(t *testing.T) (port int, got chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	got = make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		r := bufio.NewReader(conn)
		say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		say("220 test ESMTP")
		var msg strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					say("250 queued")
					continue
				}
				msg.WriteString(line)
				continue
			}
			switch strings.ToUpper(strings.Fields(line + " x")[0]) {
			case "EHLO", "HELO":
				say("250 test")
			case "DATA":
				say("354 go")
				inData = true
			case "QUIT":
				say("221 bye")
				got <- msg.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
}

// With the switch on, a verification mail reaches a real server through the
// real dispatcher, configured from the environment.
func TestVerificationMail_ArrivesWhenSwitchedOn(t *testing.T) {
	port, got := captureMail(t)
	cfg := &config.Config{SMTPHost: "127.0.0.1", SMTPPort: port, SMTPFrom: "helpdesk@example.com",
		BaseURL: "https://help.example.com"}
	src := fixedMail(admin.EffectiveSMTP(server.SMTPEnv(cfg), admin.StoredSMTP{}))
	disp, err := notify.NewEmailDispatcher(cfg, src)
	require.NoError(t, err)
	ch := verificationChannel(src, func(ctx context.Context, _ uuid.UUID) error {
		return disp.SendVerificationEmail(ctx, "to@example.com", "tok", cfg.BaseURL)
	}, nil, nil)
	ev := notification.Event{Type: notification.EventRegistrationVerify,
		Payload: map[string]any{"pending_id": uuid.NewString()}}
	require.NoError(t, ch.Dispatch(context.Background(), ev))
	select {
	case msg := <-got:
		require.Contains(t, msg, "To: <to@example.com>")
		require.Contains(t, msg, "tok")
	case <-time.After(10 * time.Second):
		t.Fatal("no mail reached the server")
	}
}

// TestEmailStartLine: the one line the log says about outgoing mail at start.
func TestEmailStartLine(t *testing.T) {
	both := &config.Config{SMTPHost: "mail.example.com", SMTPFrom: "h@example.com"}
	none := &config.Config{}
	hostOnly := &config.Config{SMTPHost: "mail.example.com"}
	fromOnly := &config.Config{SMTPFrom: "h@example.com"}
	off := false
	saved := admin.StoredSMTP{Host: "mail.example.com", From: "h@example.com"}
	savedOff := admin.StoredSMTP{Host: "mail.example.com", From: "h@example.com", Enabled: &off}
	cases := []struct {
		name string
		cfg  *config.Config
		eff  admin.EffectiveEmail
		msg  string
		warn bool
	}{
		{"environment on", both, admin.EffectiveSMTP(server.SMTPEnv(both), admin.StoredSMTP{}),
			"email enabled", false},
		{"environment switched off", both, admin.EffectiveSMTP(server.SMTPEnv(both), admin.StoredSMTP{Enabled: &off}),
			"email switched off: nothing is sent", false},
		{"saved settings on", none, admin.EffectiveSMTP(admin.SMTPEnv{}, saved),
			"email enabled (saved settings)", false},
		{"saved settings switched off", none, admin.EffectiveSMTP(admin.SMTPEnv{}, savedOff),
			"email switched off: nothing is sent", false},
		{"nothing set up", none, admin.EffectiveSMTP(admin.SMTPEnv{}, admin.StoredSMTP{}),
			"email disabled: SMTP_HOST and SMTP_FROM are not set", false},
		{"half set: host only", hostOnly, admin.EffectiveSMTP(server.SMTPEnv(hostOnly), admin.StoredSMTP{}),
			"email disabled: SMTP_HOST is set but SMTP_FROM is not", true},
		{"half set: from only", fromOnly, admin.EffectiveSMTP(server.SMTPEnv(fromOnly), admin.StoredSMTP{}),
			"email disabled: SMTP_FROM is set but SMTP_HOST is not", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			msg, warn := emailStartLine(c.cfg, c.eff)
			if msg != c.msg || warn != c.warn {
				t.Fatalf("emailStartLine() = %q, %v; want %q, %v", msg, warn, c.msg, c.warn)
			}
		})
	}
}
