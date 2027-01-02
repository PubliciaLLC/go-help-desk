package notify

import (
	"context"
	"errors"
	"net"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// fixedSource answers every read with one state.
func fixedSource(e admin.EffectiveEmail) EmailConfig {
	return func(context.Context) (admin.EffectiveEmail, error) { return e, nil }
}

// settingsEffective is the effective configuration the settings source gives
// for a fake server at addr, with the switch on.
func settingsEffective(t *testing.T, addr string, sec admin.Security, pw admin.SMTPSecret) admin.EffectiveEmail {
	t.Helper()
	host, portStr, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	return admin.EffectiveSMTP(admin.SMTPEnv{}, admin.StoredSMTP{
		Host: host, Port: port, From: "helpdesk@example.com", Security: sec,
		User: "", Password: pw, PasswordStored: pw.IsSet(),
	})
}

// A state with the switch off, or with nothing set up, is not on.
func offEffective() admin.EffectiveEmail {
	off := false
	return admin.EffectiveSMTP(admin.SMTPEnv{}, admin.StoredSMTP{Host: "mail.example.com", From: "h@example.com", Enabled: &off})
}

// The dispatcher reads the configuration on every send: a change made between
// two sends is the one the second send uses. Nothing is cached.
func TestEmailDispatcher_ReadsSourcePerSend(t *testing.T) {
	ctx := context.Background()
	addrA, gotA := captureSMTP(t)
	addrB, gotB := captureSMTP(t)
	cur := settingsEffective(t, addrA, admin.SecurityAuto, admin.SMTPSecret{})
	reads := 0
	d, err := NewEmailDispatcher(testBase(), func(context.Context) (admin.EffectiveEmail, error) {
		reads++
		return cur, nil
	})
	require.NoError(t, err)

	require.NoError(t, d.SendVerificationEmail(ctx, "to@example.com", "tok", "https://help.example.com"))
	<-gotA

	cur = settingsEffective(t, addrB, admin.SecurityAuto, admin.SMTPSecret{})
	require.NoError(t, d.SendVerificationEmail(ctx, "to@example.com", "tok", "https://help.example.com"))
	<-gotB
	require.Equal(t, 2, reads, "one read per send")
}

// With sending switched off the dispatcher sends nothing and retries nothing.
func TestEmailDispatcher_SwitchedOffSendsNothing(t *testing.T) {
	d, err := NewEmailDispatcher(testBase(), fixedSource(offEffective()))
	require.NoError(t, err)
	require.NoError(t, d.Dispatch(context.Background(), sampleEvent()))
	require.NoError(t, d.SendVerificationEmail(context.Background(), "to@example.com", "tok", "https://help.example.com"))
}

// Templates are parsed when the dispatcher is built, whatever the state at
// that moment: a dispatcher started with email off can send once it is on.
func TestEmailDispatcher_TemplatesParsedWhenStartedOff(t *testing.T) {
	addr, got := captureSMTP(t)
	cur := offEffective()
	d, err := NewEmailDispatcher(testBase(), func(context.Context) (admin.EffectiveEmail, error) { return cur, nil })
	require.NoError(t, err)
	require.NotNil(t, d.templates)

	cur = settingsEffective(t, addr, admin.SecurityAuto, admin.SMTPSecret{})
	require.NoError(t, d.SendVerificationEmail(context.Background(), "to@example.com", "tok", "https://help.example.com"))
	<-got
}

// A configuration that cannot be read is an error, which the worker retries,
// and it is never taken for "off".
func TestEmailDispatcher_SourceErrorIsRetried(t *testing.T) {
	boom := errors.New("database unavailable")
	d, err := NewEmailDispatcher(testBase(), func(context.Context) (admin.EffectiveEmail, error) {
		return admin.EffectiveEmail{}, boom
	})
	require.NoError(t, err)
	err = d.SendVerificationEmail(context.Background(), "to@example.com", "tok", "https://help.example.com")
	require.ErrorIs(t, err, boom)
	require.NotErrorIs(t, err, ErrPermanent)
	err = d.Dispatch(context.Background(), sampleEvent())
	require.ErrorIs(t, err, boom)
	require.NotErrorIs(t, err, ErrPermanent)
	require.ErrorIs(t, d.SendTest(context.Background(), "to@example.com", Preview{Subject: "s", Body: "b"}), boom)
}

// A password stored under another SESSION_SECRET fails the send. It does not
// fall back to anonymous delivery.
func TestEmailDispatcher_PasswordUnreadableFailsNotAnonymous(t *testing.T) {
	addr, got := captureSMTP(t)
	eff := settingsEffective(t, addr, admin.SecurityAuto, admin.SMTPSecret{})
	eff.PasswordUnreadable = true
	d, err := NewEmailDispatcher(testBase(), fixedSource(eff))
	require.NoError(t, err)
	err = d.SendVerificationEmail(context.Background(), "to@example.com", "tok", "https://help.example.com")
	require.ErrorIs(t, err, ErrSMTPPasswordUnreadable)
	require.NotErrorIs(t, err, ErrPermanent)
	select {
	case <-got:
		t.Fatal("a message was sent without the stored password")
	default:
	}
}

// Only a complete configuration can send the template test, and the switch
// does not matter to it: the admin is mailing themselves on purpose.
func TestEmailDispatcher_SendTestIgnoresTheSwitch(t *testing.T) {
	addr, got := captureSMTP(t)
	eff := settingsEffective(t, addr, admin.SecurityAuto, admin.SMTPSecret{})
	eff.SwitchOn = false
	d, err := NewEmailDispatcher(testBase(), fixedSource(eff))
	require.NoError(t, err)
	require.NoError(t, d.SendTest(context.Background(), "to@example.com", Preview{Subject: "s", Body: "b"}))
	<-got

	require.ErrorIs(t, mustDispatcher(t, admin.EffectiveEmail{}).SendTest(context.Background(), "to@example.com", Preview{}), ErrEmailNotConfigured)
}

func mustDispatcher(t *testing.T, e admin.EffectiveEmail) *EmailDispatcher {
	t.Helper()
	d, err := NewEmailDispatcher(testBase(), fixedSource(e))
	require.NoError(t, err)
	return d
}

// smtpOf is the configuration the dispatcher reads now, for a test that sends
// straight through send.
func smtpOf(t *testing.T, d *EmailDispatcher) admin.SMTPConfig {
	t.Helper()
	eff, err := readEffective(context.Background(), d.src)
	require.NoError(t, err)
	return eff.Config
}

// onEffective is a complete environment configuration with the switch on.
func onEffective() admin.EffectiveEmail {
	return admin.EffectiveSMTP(admin.SMTPEnv{Host: "smtp.example.com", From: "desk@example.com"}, admin.StoredSMTP{})
}

// The template test send with an unreadable password fails and sends nothing.
func TestEmailDispatcher_SendTestUnreadablePasswordFails(t *testing.T) {
	addr, got := captureSMTP(t)
	eff := settingsEffective(t, addr, admin.SecurityAuto, admin.SMTPSecret{})
	eff.PasswordUnreadable = true
	d, err := NewEmailDispatcher(testBase(), fixedSource(eff))
	require.NoError(t, err)
	require.ErrorIs(t, d.SendTest(context.Background(), "to@example.com", Preview{Subject: "s", Body: "b"}), ErrSMTPPasswordUnreadable)
	select {
	case <-got:
		t.Fatal("a test was sent without the stored password")
	default:
	}
}

// A failed read is the same error through the dispatcher: one message, and the
// type the template handler answers with a fixed 500.
func TestEmailDispatcher_SettingsReadErrorIsTyped(t *testing.T) {
	boom := errors.New("reading outgoing email settings: database unavailable")
	d, err := NewEmailDispatcher(testBase(), func(context.Context) (admin.EffectiveEmail, error) {
		return admin.EffectiveEmail{}, boom
	})
	require.NoError(t, err)
	err = d.SendTest(context.Background(), "to@example.com", Preview{Subject: "s", Body: "b"})
	require.EqualError(t, err, boom.Error())
	var rd SettingsReadError
	require.ErrorAs(t, err, &rd)
}
