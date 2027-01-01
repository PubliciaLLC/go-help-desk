package notify

import (
	"context"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// NewEmailOffGate drops a row, settled unsent, while mail is not on: the switch
// is off, or nothing is set up (#872). It is the outermost step of the email
// channel and of the verification channel, so with mail off no guest link is
// minted, no copy budget is spent and no token is made for mail that will not
// be sent. A read that fails is returned, so the worker retries the row.
func NewEmailOffGate(next notification.Dispatcher, src EmailConfig) notification.Dispatcher {
	return emailOffGate{next: next, src: src}
}

type emailOffGate struct {
	next notification.Dispatcher
	src  EmailConfig
}

func (g emailOffGate) Dispatch(ctx context.Context, ev notification.Event) error {
	eff, err := readEffective(ctx, g.src)
	if err != nil {
		return err
	}
	if !eff.On() {
		return nil
	}
	// Checked before anything is minted: a row that cannot be sent is retried,
	// and no guest link is rotated for mail that cannot go out.
	if eff.PasswordUnreadable {
		return ErrSMTPPasswordUnreadable
	}
	return g.next.Dispatch(ctx, ev)
}
