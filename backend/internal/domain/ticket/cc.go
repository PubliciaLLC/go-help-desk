package ticket

import (
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// This file holds the rules for copy recipients (CCs) that need no database:
// what an address may be, what a copy may do on a ticket, who may remove one,
// and who gets which copy of a mail. The store and the doors call these.

// maxCCAddressOctets is the longest address the ticket_ccs column accepts.
const maxCCAddressOctets = 254

// CCTier is what a copy recipient may do on one ticket. The tiers are ordered:
// a higher tier does everything a lower one does.
type CCTier int

const (
	// CCRead reads the public replies. No reply, no attachment.
	CCRead CCTier = iota
	// CCReply reads the public replies, and replies and attaches as the
	// requester's side does.
	CCReply
	// CCReplyNotes is CCReply, and also reads the internal notes.
	CCReplyNotes
)

func (t CCTier) String() string {
	switch t {
	case CCRead:
		return "read"
	case CCReply:
		return "reply"
	case CCReplyNotes:
		return "reply_notes"
	}
	return fmt.Sprintf("CCTier(%d)", int(t))
}

// CCAddedBy records who created a copy row. It is never changed.
type CCAddedBy string

const (
	AddedByRequester CCAddedBy = "requester"
	AddedByStaff     CCAddedBy = "staff"
)

// CCRow holds the stored facts of one ticket_ccs row that decide its tier and
// who may remove it. The tier is computed from these each time it is used.
type CCRow struct {
	// Linked is true when user_id is set: the row names an account.
	Linked     bool
	AddedBy    CCAddedBy
	CanReply   bool
	StaffGrant bool
}

// LinkedCC is the copy row on a ticket that names an account, with the facts
// its tier is computed from. It is found only for a live, enabled account that
// is not a service account (S16): a deleted or disabled account's row is inert.
type LinkedCC struct {
	ID  uuid.UUID
	Row CCRow
}

// EffectiveCCAccess is the tier of a copy row for a viewer of the given kind.
//
// The base tier is CCReply when the row may reply, else CCRead. A staff grant
// on a linked row adds CCReplyNotes, but only while the person is acting as
// staff or an administrator. The acting kind is the viewer's, not the account's
// stored role, so a staff account reached as the CC persona (out of scope) gets
// the requester's tier, and a promotion or demotion takes effect at once.
func EffectiveCCAccess(row CCRow, acting viewer.Kind) CCTier {
	tier := CCRead
	if row.CanReply {
		tier = CCReply
	}
	if row.Linked && row.StaffGrant && (acting == viewer.Staff || acting == viewer.Admin) {
		tier = CCReplyNotes
	}
	return tier
}

// CCRefusal names why an address may not be copied. CCAccepted is the zero
// value, so a verdict with no refusal is the accepted one.
type CCRefusal int

const (
	CCAccepted CCRefusal = iota
	// CCRefusedInvalid: malformed, a display name, over 254 octets, a retired
	// .invalid address, or the help desk's own sending address.
	CCRefusedInvalid
	// CCRefusedIsRequester: the address is the requester's own.
	CCRefusedIsRequester
	// CCRefusedOptedOut: the copy was removed on this ticket and the requester
	// side may not add it back. Staff may.
	CCRefusedOptedOut
	// CCRefusedService: the address belongs to a service account, live or
	// deleted. A service account's mailbox is an integration, never a copy.
	CCRefusedService
	// CCRefusedNoAccount: no live account holds the address and the guest
	// position does not allow email-only copies.
	CCRefusedNoAccount
)

// CCAddInput is one address being added to one ticket, with the facts the
// rules read. The caller loads them; this function does no I/O.
type CCAddInput struct {
	Address string
	// Holder is the account holding Address in any state, or nil when no
	// account does. A deleted holder counts as no account (O2).
	Holder *user.User
	// RequesterEmail is the requester's own address, or "" for none.
	RequesterEmail string
	// SenderAddress is the help desk's sending address, which may not be a copy.
	SenderAddress string
	// OptedOut is true when this address has an opt-out on this ticket.
	OptedOut bool
	// StaffSide is true when staff or an administrator make the add.
	StaffSide bool
	// EmailOnlyOK is true when the guest position allows email-only copies.
	EmailOnlyOK bool
}

// CCAddVerdict is the decision for one address.
type CCAddVerdict struct {
	// Email is the normalised address. It is "" when the address is invalid.
	Email string
	// UserID is set when the row links to an account. nil means email-only.
	UserID *uuid.UUID
	// ClearOptOut is true when a staff add accepts an address that had an
	// opt-out, so the caller removes the opt-out.
	ClearOptOut bool
	Refusal     CCRefusal
}

// CheckCCAdd decides whether one address may be added as a copy. The checks run
// in this order, and the first failure decides:
//
//  1. the address is valid, is not the sender's, and is not retired;
//  2. it is not the requester's own address;
//  3. no service account holds it, live or deleted;
//  4. an opt-out stops the requester's side (staff clear it);
//  5. a live account of any role links the row (N1); a disabled account links
//     too, and is inert at use;
//  6. otherwise the row is email-only, which needs the guest position.
func CheckCCAdd(in CCAddInput) CCAddVerdict {
	email, err := normaliseCCAddress(in.Address)
	if err != nil {
		return CCAddVerdict{Refusal: CCRefusedInvalid}
	}
	if email == strings.ToLower(in.SenderAddress) {
		return CCAddVerdict{Refusal: CCRefusedInvalid}
	}
	if in.RequesterEmail != "" && email == strings.ToLower(in.RequesterEmail) {
		return CCAddVerdict{Refusal: CCRefusedIsRequester}
	}
	if in.Holder != nil && in.Holder.ServiceAccount {
		return CCAddVerdict{Refusal: CCRefusedService}
	}
	if in.OptedOut && !in.StaffSide {
		return CCAddVerdict{Refusal: CCRefusedOptedOut}
	}
	v := CCAddVerdict{Email: email, ClearOptOut: in.OptedOut && in.StaffSide}
	if in.Holder != nil && in.Holder.DeletedAt == nil {
		id := in.Holder.ID
		v.UserID = &id
		return v
	}
	if !in.EmailOnlyOK {
		return CCAddVerdict{Refusal: CCRefusedNoAccount}
	}
	return v
}

// normaliseCCAddress lower-cases and checks an address. It is the account
// rule (no display name, ASCII) plus the column's length, and it refuses a
// retired .invalid address.
func normaliseCCAddress(s string) (string, error) {
	email, err := user.ValidateEmail(s)
	if err != nil {
		return "", fmt.Errorf("normalising copy address: %w", err)
	}
	if len(email) > maxCCAddressOctets {
		return "", fmt.Errorf("normalising copy address: longer than %d octets", maxCCAddressOctets)
	}
	// A retired account's address is deleted-<id>@invalid (the top-level domain
	// itself), and RFC 2606 reserves .invalid for the rest.
	domain := email[strings.LastIndex(email, "@")+1:]
	if domain == "invalid" || strings.HasSuffix(domain, ".invalid") {
		return "", fmt.Errorf("normalising copy address: retired address")
	}
	return email, nil
}

// CCRemover says who is removing a copy row.
type CCRemover int

const (
	// RemoveByStaff is staff or an administrator in scope. The zero value is
	// not a remover, so an unset field removes nothing.
	RemoveByStaff CCRemover = iota + 1
	// RemoveByRequester is the requester's side, signed in or by link.
	RemoveByRequester
	// RemoveByCopy is a copy recipient. It may remove only its own row.
	RemoveByCopy
)

// CCMayRemove reports whether a copy row may be removed. self is true when the
// remover is the copy this row names (Remove me).
func CCMayRemove(by CCRemover, row CCRow, self bool) bool {
	switch by {
	case RemoveByStaff:
		return true
	case RemoveByRequester:
		return row.AddedBy == AddedByRequester
	case RemoveByCopy:
		return self
	}
	return false
}

// MailTo is who a copy of a mail goes to. The lower value wins when one address
// would be mailed more than once, so staff come first.
type MailTo int

const (
	MailStaff MailTo = iota + 1
	MailRequester
	MailCopy
)

// MailTarget is one intended recipient of a mail.
type MailTarget struct {
	Address string
	To      MailTo
}

// MailChange is the change a mail is about.
type MailChange struct {
	// Internal is true for an internal note. No copy is mailed about one.
	Internal bool
	// NotifyCustomer is the reply's notify_customer flag. Off mails no copy (S17).
	NotifyCustomer bool
	// WriterAddress is the address of whoever made the change, which is not mailed.
	WriterAddress string
}

// CCMailSet filters the intended recipients of one change. It drops every copy
// when the change is internal or does not notify the customer, drops the
// writer, and keeps one mail per address, the one with the highest priority.
// It returns the survivors in priority order, or nil when none remain.
func CCMailSet(c MailChange, targets []MailTarget) []MailTarget {
	sorted := make([]MailTarget, 0, len(targets))
	for _, to := range []MailTo{MailStaff, MailRequester, MailCopy} {
		for _, t := range targets {
			if t.To == to {
				sorted = append(sorted, t)
			}
		}
	}
	writer := strings.ToLower(c.WriterAddress)
	seen := make(map[string]bool, len(sorted))
	var out []MailTarget
	for _, t := range sorted {
		key := strings.ToLower(t.Address)
		if seen[key] || (writer != "" && key == writer) {
			continue
		}
		if t.To == MailCopy && (c.Internal || !c.NotifyCustomer) {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	return out
}
