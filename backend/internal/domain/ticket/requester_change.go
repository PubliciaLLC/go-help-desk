package ticket

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Requester is who a ticket is for (#857): an account (UserID) or a guest
// (GuestEmail, with GuestName required and GuestPhone optional). Exactly one of
// UserID and GuestEmail is set.
type Requester struct {
	UserID     *uuid.UUID
	GuestEmail *string // lower case, as user.ValidateEmail returns it
	GuestName  string
	GuestPhone string
}

// requesterOf reads who a ticket is for from its four requester columns.
func requesterOf(t Ticket) Requester {
	return Requester{UserID: t.ReporterUserID, GuestEmail: t.GuestEmail, GuestName: t.GuestName, GuestPhone: t.GuestPhone}
}

// validate is ErrValidation unless exactly one of the two shapes is given. A
// guest's address is normalised here, so the stored address is the one
// user.ValidateEmail accepts, whoever called. Name and phone are free text: a
// NUL is refused, as it is at create.
func (r Requester) validate() (Requester, error) {
	switch {
	case r.UserID != nil && r.GuestEmail != nil:
		return Requester{}, fmt.Errorf("%w: a requester is an account or a guest, not both", ErrValidation)
	case r.UserID != nil:
		return Requester{UserID: r.UserID}, nil
	case r.GuestEmail == nil:
		return Requester{}, fmt.Errorf("%w: a requester is an account or a guest", ErrValidation)
	}
	email, err := user.ValidateEmail(*r.GuestEmail)
	if err != nil {
		return Requester{}, fmt.Errorf("guest email: %s: %w", err, ErrValidation)
	}
	name := strings.TrimSpace(r.GuestName)
	if name == "" {
		return Requester{}, fmt.Errorf("%w: guest name is required with a guest address", ErrValidation)
	}
	if err := CheckFreeText("guest name", name); err != nil {
		return Requester{}, err
	}
	phone := strings.TrimSpace(r.GuestPhone)
	if err := CheckFreeText("guest phone", phone); err != nil {
		return Requester{}, err
	}
	return Requester{GuestEmail: &email, GuestName: name, GuestPhone: phone}, nil
}

// same reports whether two requesters are the same person for a change: the
// same account, or the same address with the same name and phone. Only the
// address's case is ignored, as the stored address is lower case already.
func (r Requester) same(o Requester) bool {
	if r.UserID != nil || o.UserID != nil {
		return r.UserID != nil && o.UserID != nil && *r.UserID == *o.UserID
	}
	return r.GuestEmail != nil && o.GuestEmail != nil &&
		strings.EqualFold(*r.GuestEmail, *o.GuestEmail) &&
		r.GuestName == o.GuestName && r.GuestPhone == o.GuestPhone
}

// kind is "account" or "guest": the audit's vocabulary for a requester. Never
// an address or a name.
func (r Requester) kind() string {
	if r.UserID != nil {
		return "account"
	}
	return "guest"
}
