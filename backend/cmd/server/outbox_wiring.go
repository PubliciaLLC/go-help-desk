package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// emailStartLine is the one line the log says about outgoing mail at start
// (#456, #872). Its warning is the environment's half-set case, and nothing else.
func emailStartLine(cfg *config.Config, eff admin.EffectiveEmail) (msg string, warn bool) {
	switch {
	case eff.Configured() && !eff.SwitchOn:
		return "email switched off: nothing is sent", false
	case eff.Source == admin.SourceSettings && eff.On():
		return "email enabled (saved settings)", false
	}
	return cfg.EmailStatus()
}

// emailChannel is the email channel as the outbox runs it (#872): the off gate
// first, so with mail off no guest link is minted and no copy budget spent.
func emailChannel(mail notify.EmailConfig, send notification.Dispatcher, users notify.StaffUsers, access notify.StaffAccess,
	guest func(context.Context, notification.Event) (notification.Event, bool, error), cc notify.CCMailPrep) notification.Dispatcher {
	return notify.NewEmailOffGate(notify.NewEmailChannel(send, users, access, guest, cc), mail)
}

// verificationChannel is the verification channel behind the same gate: with
// mail off no token is made for a mail that will not be sent.
func verificationChannel(mail notify.EmailConfig, verify func(context.Context, uuid.UUID) error,
	reset func(context.Context, notification.Event) error) notification.Dispatcher {
	return notify.NewEmailOffGate(notify.NewVerificationDispatcher(verify).WithPasswordReset(reset), mail)
}

// welcomeChannel sends the account-created mail (#876). Not behind the off
// gate, which drops a row: with email off the send fails and the row is kept
// for "Send again".
func welcomeChannel(created func(context.Context, notification.Event) error) notification.Dispatcher {
	return notify.NewVerificationDispatcher(nil).WithAccountCreated(created)
}

// outboxChannels are the channels requests queue notifications for (#164).
// "verification" carries the account email that holds a link to follow: signup
// verification (#348) and password reset (#451); nothing else queues for it.
// "welcome" carries the account-created mail (#876), apart so that an import's
// backlog delays neither.
func outboxChannels() []string {
	return []string{"email", "webhook", "verification", notification.ChannelWelcome, notification.ChannelSLA}
}

// outboxSenderMap gives each outbox channel the dispatcher that sends it.
// The keys must be exactly outboxChannels (TestOutboxSenderMap). The
// arguments share one type, so swapping two at the call site compiles and no
// unit test sees it; only a nil is refused, at startup, by checkOutboxWiring.
func outboxSenderMap(guestLink, webhook, verification, welcome, slaRetry notification.Dispatcher) map[string]notification.Dispatcher {
	return map[string]notification.Dispatcher{
		"email":        guestLink,
		"webhook":      webhook,
		"verification": verification,
		// On its own loop, so a large import delays no reset or signup mail.
		notification.ChannelWelcome: welcome,
		notification.ChannelSLA:     slaRetry,
	}
}

// checkOutboxWiring refuses to start when signup verification email could
// never be sent (#361). The outbox dispatcher skips a channel it does not
// list and returns nil, so without "verification" in queued every signup
// would answer 202 and mail nothing, with no error anywhere. A queued channel
// with no sender would have its rows failed by the worker instead.
func checkOutboxWiring(queued []string, senders map[string]notification.Dispatcher) error {
	if !slices.Contains(queued, "verification") {
		return errors.New(`the outbox does not queue the "verification" channel, so signup verification email would never be sent`)
	}
	for _, ch := range queued {
		if senders[ch] == nil {
			return fmt.Errorf("outbox channel %q has no sender", ch)
		}
	}
	return nil
}
