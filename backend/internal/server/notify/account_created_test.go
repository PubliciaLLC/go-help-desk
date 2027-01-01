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
			})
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
	require.ErrorIs(t, AccountCreatedStep(liveUsers{err: boom}, send)(context.Background(), accountEvent(id, false)), boom, "a failed read is retried")
	require.ErrorIs(t, AccountCreatedStep(liveUsers{users: live}, send)(context.Background(), accountEvent(id, false)), boom, "a failed send is retried")
	bad := notification.Event{Type: notification.EventAccountCreated, Payload: map[string]any{"user_id": "nonsense"}}
	require.ErrorIs(t, AccountCreatedStep(liveUsers{}, send)(context.Background(), bad), ErrPermanent)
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

func TestSendAccountCreatedEmail_SendsNothingWhenEmailIsOff(t *testing.T) {
	d := brokenDispatcher()
	d.src = fixedSource(offEffective())
	require.NoError(t, d.SendAccountCreatedEmail(context.Background(), "to@example.com", false))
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
