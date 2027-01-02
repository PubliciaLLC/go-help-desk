package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// liveUsers answers GetByIDs as the user service does: a deleted account is
// left out.
type liveUsers struct {
	users []user.User
	err   error
}

func (l liveUsers) GetByIDs(_ context.Context, ids []uuid.UUID) ([]user.User, error) {
	var out []user.User
	for _, u := range l.users {
		for _, id := range ids {
			if u.ID == id {
				out = append(out, u)
			}
		}
	}
	return out, l.err
}

func accountEvent(id uuid.UUID, sso bool) notification.Event {
	return notification.Event{Type: notification.EventAccountCreated,
		Payload: map[string]any{"user_id": id.String(), "sso": sso}}
}

func TestAccountCreatedStep_ReadsTheAccountAtSendTime(t *testing.T) {
	id := uuid.New()
	live := user.User{ID: id, Email: "ada@example.com"}
	disabled, service := live, live
	disabled.Disabled, service.ServiceAccount = true, true
	for _, tc := range []struct {
		name  string
		users []user.User
		sso   bool
		want  []string
	}{
		{name: "live, password", users: []user.User{live}, want: []string{"ada@example.com false"}},
		{name: "live, single sign-on", users: []user.User{live}, sso: true, want: []string{"ada@example.com true"}},
		{name: "deleted", users: nil},
		{name: "disabled", users: []user.User{disabled}},
		{name: "service account", users: []user.User{service}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			step := AccountCreatedStep(liveUsers{users: tc.users}, func(_ context.Context, to string, sso bool) error {
				s := to + " false"
				if sso {
					s = to + " true"
				}
				sent = append(sent, s)
				return nil
			}, TemporaryPasswords{})
			require.NoError(t, step(context.Background(), accountEvent(id, tc.sso)))
			require.Equal(t, tc.want, sent)
		})
	}
}

func TestAccountCreatedStep_Failures(t *testing.T) {
	boom := errors.New("boom")
	send := func(context.Context, string, bool) error { return boom }
	id := uuid.New()
	live := []user.User{{ID: id, Email: "ada@example.com"}}
	require.ErrorIs(t, AccountCreatedStep(liveUsers{err: boom}, send, TemporaryPasswords{})(context.Background(), accountEvent(id, false)), boom, "a failed read is retried")
	require.ErrorIs(t, AccountCreatedStep(liveUsers{users: live}, send, TemporaryPasswords{})(context.Background(), accountEvent(id, false)), boom, "a failed send is retried")
	bad := notification.Event{Type: notification.EventAccountCreated, Payload: map[string]any{"user_id": "nonsense"}}
	require.ErrorIs(t, AccountCreatedStep(liveUsers{}, send, TemporaryPasswords{})(context.Background(), bad), ErrPermanent)
}

func TestVerificationDispatcher_AccountCreated(t *testing.T) {
	ev := accountEvent(uuid.New(), false)
	require.Error(t, NewVerificationDispatcher(nil).Dispatch(context.Background(), ev),
		"a wiring that forgets the step must not settle the row as sent")
	var got []notification.Event
	d := NewVerificationDispatcher(nil).WithAccountCreated(func(_ context.Context, ev notification.Event) error {
		got = append(got, ev)
		return nil
	})
	require.NoError(t, d.Dispatch(context.Background(), ev))
	require.Len(t, got, 1)
}

// Content-free (GHSA-p2wx-wvfr-7h3p): the mail says an account exists and where
// to go. The address is in the To header and nowhere else.
func TestSendAccountCreatedEmail_ContentFreeAndLinksFromConfig(t *testing.T) {
	for _, tc := range []struct {
		sso        bool
		link, says string
	}{
		{link: "https://help.example.com/forgot-password", says: "choose your password"},
		{sso: true, link: "https://help.example.com/login", says: "single sign-on"},
	} {
		addr, received := captureSMTP(t)
		d := dispatcherFor(t, addr)
		d.cfg.BaseURL = "https://help.example.com/"
		require.NoError(t, d.SendAccountCreatedEmail(context.Background(), "ada.lovelace@example.com", tc.sso))

		raw := strings.ReplaceAll(<-received, "=\r\n", "")
		require.Contains(t, raw, tc.link)
		require.Contains(t, raw, tc.says)
		require.Contains(t, raw, "Subject: Your account has been created")
		require.Equal(t, 1, strings.Count(raw, "ada.lovelace"), "the address is only in the To header")
		require.NotContains(t, raw, "token")
	}
}

// With email off the row must not be settled as sent: it fails and is kept, for
// Send again (#876).
func TestAccountMail_IsAnErrorWhenEmailIsOff(t *testing.T) {
	d := brokenDispatcher()
	d.src = fixedSource(offEffective())
	require.ErrorIs(t, d.SendAccountCreatedEmail(context.Background(), "to@example.com", false), ErrPermanent)
	require.ErrorIs(t, d.SendAccountPasswordEmail(context.Background(), "to@example.com", "pw", time.Now()), ErrPermanent)
}

func TestSendAccountPasswordEmail(t *testing.T) {
	addr, received := captureSMTP(t)
	d := dispatcherFor(t, addr)
	d.cfg.BaseURL = "https://help.example.com/"
	expires := time.Date(2027, 1, 15, 14, 5, 0, 0, time.UTC)
	require.NoError(t, d.SendAccountPasswordEmail(context.Background(), "ada.lovelace@example.com", "Secret23456", expires))

	raw := strings.ReplaceAll(<-received, "=\r\n", "")
	require.Contains(t, raw, "Subject: Your account has been created")
	require.Contains(t, raw, "Secret23456")
	require.Contains(t, raw, "https://help.example.com/login")
	require.Contains(t, raw, "stops working on 15 January 2027 at 14:05 UTC.")
	require.Contains(t, raw, "Forgot password")
	require.Contains(t, raw, "use the newest")
	require.Equal(t, 1, strings.Count(raw, "ada.lovelace"), "the address is only in the To header")
}

func temporaryEvent(id uuid.UUID) notification.Event {
	ev := accountEvent(id, false)
	ev.Payload["temporary_password"] = true
	return ev
}

// A generate row is decided when it is sent.
func TestAccountCreatedStep_TemporaryPassword(t *testing.T) {
	id := uuid.New()
	pending := user.User{ID: id, Email: "ada@example.com", Role: user.RoleUser, FirstPasswordAllowed: true}
	chosen, disabled, admin := pending, pending, pending
	chosen.FirstPasswordAllowed = false
	disabled.Disabled = true
	admin.Role = user.RoleAdmin
	for _, tc := range []struct {
		name  string
		users []user.User
		saml  bool
		want  []string
	}{
		{name: "pending", users: []user.User{pending}, want: []string{"password ada@example.com"}},
		{name: "has chosen a password since", users: []user.User{chosen}},
		{name: "disabled", users: []user.User{disabled}},
		{name: "deleted"},
		{name: "SAML now required", users: []user.User{pending}, saml: true, want: []string{"sso ada@example.com"}},
		{name: "SAML required but an administrator", users: []user.User{admin}, saml: true, want: []string{"password ada@example.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []string
			step := AccountCreatedStep(liveUsers{users: tc.users},
				func(_ context.Context, to string, sso bool) error {
					require.True(t, sso)
					sent = append(sent, "sso "+to)
					return nil
				},
				TemporaryPasswords{
					SAMLRequired: func(context.Context) (bool, error) { return tc.saml, nil },
					Issue: func(ctx context.Context, u user.User, send func(context.Context, string, time.Time) error) error {
						return send(ctx, "pw", time.Now())
					},
					Send: func(_ context.Context, to, _ string, _ time.Time) error {
						sent = append(sent, "password "+to)
						return nil
					},
				})
			require.NoError(t, step(context.Background(), temporaryEvent(id)))
			require.Equal(t, tc.want, sent)
		})
	}
}

// The mail queued by an address change is kept when the account is disabled, so
// that it can be sent again once it is enabled.
func TestAccountCreatedStep_AddressChangedWhileDisabledIsKept(t *testing.T) {
	id := uuid.New()
	disabled := user.User{ID: id, Email: "ada@example.com", Disabled: true, FirstPasswordAllowed: true}
	ev := temporaryEvent(id)
	ev.Payload["address_changed"] = true
	step := AccountCreatedStep(liveUsers{users: []user.User{disabled}}, nil, TemporaryPasswords{})
	require.ErrorIs(t, step(context.Background(), ev), ErrPermanent)
}

func TestAccountCreatedStep_TemporaryPasswordFailuresAreRetried(t *testing.T) {
	boom := errors.New("boom")
	id := uuid.New()
	users := liveUsers{users: []user.User{{ID: id, Email: "ada@example.com", FirstPasswordAllowed: true}}}
	step := AccountCreatedStep(users, nil, TemporaryPasswords{
		SAMLRequired: func(context.Context) (bool, error) { return false, boom },
	})
	require.ErrorIs(t, step(context.Background(), temporaryEvent(id)), boom)
	step = AccountCreatedStep(users, nil, TemporaryPasswords{
		SAMLRequired: func(context.Context) (bool, error) { return false, nil },
		Issue:        func(context.Context, user.User, func(context.Context, string, time.Time) error) error { return boom },
	})
	require.ErrorIs(t, step(context.Background(), temporaryEvent(id)), boom)
}

// A welcome backlog, even one stuck in a send, holds up no reset or signup
// mail: each channel is claimed and sent on its own loop.
func TestWorker_WelcomeMailDoesNotDelayVerification(t *testing.T) {
	store := newFakeOutbox()
	ctx := context.Background()
	for range 20 {
		body, err := encodeEvent(accountEvent(uuid.New(), false))
		require.NoError(t, err)
		require.NoError(t, store.Enqueue(ctx, uuid.New(), notification.ChannelWelcome, body))
	}
	release := make(chan struct{})
	reset := make(chan struct{})
	w := newTestWorker(store, map[string]notification.Dispatcher{
		notification.ChannelWelcome:      dispatchFunc(func(context.Context, notification.Event) error { <-release; return nil }),
		notification.ChannelVerification: dispatchFunc(func(context.Context, notification.Event) error { close(reset); return nil }),
	})
	body, err := encodeEvent(resetEvent())
	require.NoError(t, err)
	require.NoError(t, store.Enqueue(ctx, uuid.New(), notification.ChannelVerification, body))

	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.Run(runCtx); close(done) }()
	defer func() { stop(); close(release); <-done }()
	select {
	case <-reset:
	case <-time.After(5 * time.Second):
		t.Fatal("the reset mail waited behind the welcome mail")
	}
}

// Welcome mail rides out a relay that is down exactly as ticket mail does
// (#876): the same attempts, about a day.
func TestWorker_WelcomeMailRetriesLikeTicketMail(t *testing.T) {
	w := NewWorker(newFakeOutbox(), nil, quietLog())
	require.Equal(t, w.maxAttempts("email"), w.maxAttempts(notification.ChannelWelcome))
	require.Equal(t, w.EmailAttempts, w.maxAttempts(notification.ChannelWelcome))
	require.Greater(t, w.maxAttempts(notification.ChannelWelcome), w.maxAttempts(notification.ChannelVerification))
}

type dispatchFunc func(context.Context, notification.Event) error

func (f dispatchFunc) Dispatch(ctx context.Context, ev notification.Event) error { return f(ctx, ev) }
