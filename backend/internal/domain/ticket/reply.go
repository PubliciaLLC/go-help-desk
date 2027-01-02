package ticket

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// ErrReplyTooLong is returned for a reply longer than MaxReplyLength. It is also
// a validation error (400), with its own code so a client can tell why.
var ErrReplyTooLong = errors.New("reply too long")

// ReplyInput is what a reply is made from. AddGuestReply and AddCopyReplyByLink
// read only TicketID, Body, Format and the two reopen settings: who is writing
// and who is mailed are theirs to decide, not the caller's.
type ReplyInput struct {
	TicketID uuid.UUID
	Body     string
	Format   TextFormat
	// Internal makes the reply a staff-only note.
	Internal bool
	// NotifyCustomer controls whether a ticket-update email is sent to the
	// reporter. It is forced false for internal notes. ReporterEmail is the
	// recipient address; callers are responsible for looking it up.
	NotifyCustomer bool
	ReporterEmail  string
	Actor          Actor

	ReopenWindowDays     int
	ReopenTargetStatusID uuid.UUID

	// Claim is the reply's Idempotency-Key, or nil. It is written as the first
	// statement of the reply's transaction, so it commits with the reply or not
	// at all. A key that is already taken refuses the reply with
	// ErrIdempotencyKeyTaken, before the closed re-check, the reply and the
	// reopen.
	Claim *IdempotencyClaim
}

// AddReply appends a reply to a ticket. If the actor is a user replying to a
// Resolved ticket within the reopen window, the ticket is automatically
// reopened to the configured target status.
func (s *Service) AddReply(ctx context.Context, in ReplyInput) (Reply, error) {
	return s.addReply(ctx, in, nil)
}

// AddGuestReply appends a reply from a guest, who has no account.
//
// The caller has already resolved a token to this ticket, so ownership is
// settled before this is reached — which is why the ownership half of the old
// reply rule is skipped and the lifecycle half is not. A closed ticket is
// closed to the customer who opened it, and the reopen window does not widen
// because the reply arrived by link rather than by login.
//
// The reply has no author. That is the only way AuthorID is NULL, which is what
// lets a reader tell a customer's words from staff's without another column.
//
// A guest reply is never internal and never notifies: the customer is the one
// writing, and mailing them their own message back is noise. Staff see it in
// the thread.
func (s *Service) AddGuestReply(ctx context.Context, in ReplyInput) (Reply, error) {
	return s.addReply(ctx, ReplyInput{
		TicketID:             in.TicketID,
		Body:                 in.Body,
		Format:               in.Format,
		Actor:                Actor{UserID: nil, Role: user.RoleUser},
		ReopenWindowDays:     in.ReopenWindowDays,
		ReopenTargetStatusID: in.ReopenTargetStatusID,
	},
		func(t Ticket, status Status) error {
			return CanGuestUpdate(t, status, in.ReopenWindowDays)
		})
}

// AddCopyReplyByLink appends a reply from a copy recipient that came by its own
// link (WP-11b 2). The row is the one the link names: its tier is what the row
// gives on the ticket, so a read-only copy is refused (ErrForbidden), and the
// reply is the copy's: it names the row, and it is on the copy side. The
// lifecycle is the requester's (a Closed ticket, or a Resolved one past its
// window, takes no reply). A row that is not on this ticket is ErrNotFound.
func (s *Service) AddCopyReplyByLink(ctx context.Context, ccID uuid.UUID, in ReplyInput) (Reply, error) {
	rows, err := s.store.ListCCs(ctx, in.TicketID)
	if err != nil {
		return Reply{}, fmt.Errorf("reading copy recipients: %w", err)
	}
	row, ok := findCC(rows, ccID)
	if !ok {
		return Reply{}, ErrNotFound
	}
	// A link carries no signed-in role, so the row's own tier is all it gives.
	id := row.ID
	actor := Actor{Role: user.RoleUser, CCID: &id, CCTier: EffectiveCCAccess(ccRowOf(row), viewer.Requester)}
	// Mailed exactly as a signed-in copy's reply is (owner ruling S4): the
	// requester is sent it at the address ReplyRecipient gives, and the other
	// copies with them. The door decides nothing here; addReply decides who.
	t, err := s.store.GetByID(ctx, in.TicketID)
	if err != nil {
		return Reply{}, err
	}
	return s.addReply(ctx, ReplyInput{
		TicketID:             in.TicketID,
		Body:                 in.Body,
		Format:               in.Format,
		NotifyCustomer:       true,
		ReporterEmail:        s.ReplyRecipient(ctx, t, actor),
		Actor:                actor,
		ReopenWindowDays:     in.ReopenWindowDays,
		ReopenTargetStatusID: in.ReopenTargetStatusID,
	}, nil)
}

// CheckReplyText is the body and format rule every reply door shares: what a
// reply says is checked before anything else about it.
func CheckReplyText(body string, format TextFormat) error {
	if err := checkReplyBody(body); err != nil {
		return err
	}
	if err := CheckFreeText("body", body); err != nil {
		return err
	}
	if len(body) > MaxReplyLength {
		return fmt.Errorf("body must be at most %d bytes: %w: %w", MaxReplyLength, ErrReplyTooLong, ErrValidation)
	}
	if _, err := ParseTextFormat(string(format)); err != nil {
		return fmt.Errorf("reply: %w", err)
	}
	return nil
}

// CheckCopyReplyByLink refuses a copy's reply by its link before anything is
// written, for the handler to run before it spends the copy's reply budget (nit
// 2): the body and format are checked as AddCopyReplyByLink checks them (400), and
// the copy row must be on the ticket and able to reply (ErrNotFound and
// ErrForbidden, the generic 404). The tier that may attach is the tier that may
// reply, so CopyUploadActor decides the row. A closed ticket is refused by
// AddCopyReplyByLink itself, after the charge.
func (s *Service) CheckCopyReplyByLink(ctx context.Context, ticketID, ccID uuid.UUID, body string, format TextFormat) error {
	if err := CheckReplyText(body, format); err != nil {
		return err
	}
	_, err := s.CopyUploadActor(ctx, ticketID, ccID)
	return err
}

// ticketAndStatus fetches a ticket and the Status its StatusID names — the
// pair every authorisation check here needs.
func (s *Service) ticketAndStatus(ctx context.Context, ticketID uuid.UUID) (Ticket, Status, error) {
	t, err := s.store.GetByID(ctx, ticketID)
	if err != nil {
		return Ticket{}, Status{}, err
	}
	status, err := s.getStatusByID(ctx, t.StatusID)
	if err != nil {
		return Ticket{}, Status{}, err
	}
	return t, status, nil
}

// addReply is the one reply path. authorize replaces the default ownership
// check when non-nil; everything after it — the reopen, the write, the audit,
// the dispatch — is shared, so a guest reply cannot drift from a user's.
func (s *Service) addReply(ctx context.Context, in ReplyInput, authorize func(Ticket, Status) error) (Reply, error) {
	ticketID, body, format, actor := in.TicketID, in.Body, in.Format, in.Actor
	internal, notifyCustomer, reporterEmail := in.Internal, in.NotifyCustomer, in.ReporterEmail
	reopenWindowDays, reopenTargetStatusID := in.ReopenWindowDays, in.ReopenTargetStatusID

	// A reply says something, for every door: ShapeReply asks it first for the
	// ones that come through it, and this is the one for those that do not (the
	// guest link) and for a door that forgets.
	if err := CheckReplyText(body, format); err != nil {
		return Reply{}, err
	}
	t, err := s.store.GetByID(ctx, ticketID)
	if err != nil {
		return Reply{}, err
	}

	currentStatus, err := s.getStatusByID(ctx, t.StatusID)
	if err != nil {
		return Reply{}, err
	}

	// The persona the actor reaches the ticket as decides the rule (CanAccessUpdate):
	// a copy is judged by its tier, a requester by the reporter, staff by nothing.
	check := func(t Ticket, status Status) error {
		return CanAccessUpdate(t, replyAccess(t, actor), status, reopenWindowDays)
	}
	if authorize != nil {
		check = authorize
	}
	if err := check(t, currentStatus); err != nil {
		return Reply{}, fmt.Errorf("cannot reply to ticket: %w", err)
	}

	// Internal notes are never sent to customers.
	if internal {
		notifyCustomer = false
		reporterEmail = ""
	}

	reply := Reply{
		ID:             uuid.New(),
		TicketID:       ticketID,
		AuthorID:       actor.UserID,
		Body:           body,
		BodyFormat:     format,
		Internal:       internal,
		NotifyCustomer: notifyCustomer,
		CreatedAt:      time.Now(),
		CCID:           actor.CCID,
		ByCC:           actor.CCID != nil,
	}
	// Where a reopen would move the ticket. Read for every requester-side reply,
	// because whether this one reopens is decided on the locked row below, where
	// nothing may read outside the transaction. A failure matters only if it
	// does. The full Status, not the id: the target can be Pending, and
	// applyStatusTimestamps needs its name.
	var target Status
	var targetErr error
	if actor.RequesterSide(t) {
		target, targetErr = s.getStatusByID(ctx, reopenTargetStatusID)
	}

	// The reply and, when it triggers one, the reopen commit together. Before
	// this the reply could persist while the reopen failed, leaving the ticket
	// Resolved with a user reply sitting under it.
	// Mark the event for a guest link if and only if the reply will be mailed
	// to the guest. The link itself is created when the mail is sent (#164),
	// by IssueGuestLink under the ticket's row lock.
	//
	// reporterEmail is the address this reply will be mailed to, and it is
	// empty in three cases that all used to rotate anyway: an internal note, a
	// staff reply with notify_customer off, and — worst — the guest's own
	// reply, which passes "" because mailing customers their own words back is
	// noise. Each minted a token that reached nobody and killed the one the
	// guest was holding, so replying, the single thing a guest comes back to
	// do, locked them out of their own ticket.
	//
	// Rotation once ran here on autocommit, a DELETE and an INSERT after the
	// reply had landed, and two concurrent replies interleaved into two live
	// tokens. It moved into this transaction, and since #164 to the send,
	// where it holds the ticket's row lock for the same reason.
	//
	// The honest limit: a send rotates before it knows whether the mail got
	// through, so a failed send leaves the old link dead until the retry
	// succeeds. The outbox retries, and /resend mints another.
	var guestLink bool
	rotateFor := t.GuestEmail != nil && *t.GuestEmail != "" && reporterEmail != ""

	// t and guestLink are rewritten inside the closure, so each attempt starts
	// from the values decided above and not from what the attempt that was
	// rolled back left in them.
	t0 := t

	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		t, guestLink = t0, false
		// The Idempotency-Key is the first write: a key that is already taken
		// refuses the reply before the closed re-check and the reopen, and a reply
		// that does not commit takes the key with it.
		if err := claim(ctx, st, in.Claim, ticketID, &reply.ID); err != nil {
			return err
		}
		// A requester's reply is decided AGAIN here, on the locked row (#349).
		// The check above read the ticket without a lock, and the insert below
		// takes none unless the reply reopens, so a close that committed in
		// between used to land the reply on a Closed ticket — contradicting
		// "Closed is read-only for requesters". The lock also orders this
		// against the close: whichever commits first, the other sees it.
		// Staff are not asked; they may annotate a closed ticket.
		lockedByRequester, err := s.refuseRequesterOnClosed(ctx, st, ticketID, actor, reopenWindowDays)
		if err != nil {
			return fmt.Errorf("cannot reply to ticket: %w", err)
		}
		// A public staff reply is the first response for the SLA (DESIGN.md; #221:
		// an internal note is not one). The row is locked before the reply is
		// inserted: the insert takes a key-share lock on it, so two replies that
		// upgraded afterwards would deadlock. Under the lock no re-match can
		// replace the record before it is written.
		staffResponse := s.sla != nil && !internal && !actor.RequesterSide(t)
		var responded Ticket
		if staffResponse {
			if responded, err = st.GetByIDForUpdate(ctx, ticketID); err != nil {
				return fmt.Errorf("locking ticket for the first response: %w", err)
			}
		}
		// Auto-reopen: a requester's reply to a Resolved ticket within the
		// window, decided on the locked row and nowhere else, so a Resolve or a
		// reopen that committed after the read above is seen.
		reopens := actor.RequesterSide(t) && lockedByRequester.StatusID == s.sys.resolvedID
		if reopens && targetErr != nil {
			// An unresolvable configured status arrives here as uuid.Nil: say what
			// is wrong rather than fail the status_id foreign key as a 500.
			if reopenTargetStatusID == uuid.Nil {
				return fmt.Errorf("no valid reopen target status is configured: %w", ErrValidation)
			}
			return targetErr
		}
		if actor.requesterRole() {
			t = lockedByRequester
		}
		if err := st.CreateReply(ctx, reply); err != nil {
			return fmt.Errorf("creating reply: %w", err)
		}
		if staffResponse {
			if err := s.sla.RecordFirstResponse(ctx, st, responded, reply.CreatedAt); err != nil {
				return fmt.Errorf("recording SLA first response: %w", err)
			}
		}
		// Who wrote, when, and which reply: never the text (the allow-list in
		// audit.Redact keeps it that way). Same transaction as the reply, so
		// there is no reply without its entry. A guest has no id, so no actor.
		action := AuditActionReplyAdded
		if internal {
			action = AuditActionNoteAdded
		}
		if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", ticketID, action, nil,
			map[string]any{"reply_id": reply.ID, "internal": internal})); err != nil {
			return fmt.Errorf("auditing reply: %w", err)
		}
		if rotateFor {
			guestLink = hasGuestRecipient(t)
		}
		if reopens {
			now := time.Now() // under the row lock, like ChangePriority's
			// Audited, so /history and /audit agree about whether the ticket was
			// open (#326). Not a forced reopen: the ticket was Resolved, and this is
			// the only reopen a requester has.
			if t, err = s.moveStatus(ctx, st, au, t, target, actor, now, "", "reopened"); err != nil {
				return err
			}
			// The reopen is part of this reply's event, not an event of its own:
			// the reply that reopens is one change (#506). No recipient of its own
			// either; the reply's decides who is mailed.
			ch.Raise(s.statusEvent(t, s.sys.resolvedID, target, actor, now))
			if t, err = s.finishReopenInTx(ctx, st, au, ch, t, actor, now); err != nil {
				return err
			}
		}

		// The reply's own part of the event. reporter_email is only populated when
		// notifyCustomer is true; the email dispatcher skips sending when the
		// address is empty.
		//
		// Recipient and TrackingNumber are the same two values again, carried
		// separately from Payload because they are the only ones an email may use.
		// reporterEmail is looked up from the ticket's own row by the caller, and t
		// is a row read from the store — under FOR UPDATE on the reopen path,
		// plainly otherwise. Either way it is the record, not request text, which
		// is the property that matters here.
		//
		// A staff-only note is its own kind, so a webhook subscribed to
		// ticket.replied sees customer-visible replies only (#448). It has no
		// email: reporterEmail is blank for a note.
		replyKind := notification.EventTicketReplied
		if internal {
			replyKind = notification.EventTicketNoteAdded
		}
		ev := raiseOn(t, actor, time.Now())
		ev.Kinds = []notification.EventType{replyKind}
		ev.Recipient = reporterEmail
		ev.GuestLink = guestLink
		// Copy recipients (#696, owner ruling S4): copies hear what the requester
		// hears, and nothing else. A public reply by staff or by a copy names every
		// copy, and the splitter mails them only when the requester is mailed too
		// (notify_customer off mails none), leaving out the copy who wrote the
		// reply. The requester's own reply names none: no copy is mailed about it.
		if !internal && (actor.CCID != nil || !isRequester(t, actor)) {
			if err := copiesOf(ctx, st, t, actor, &ev); err != nil {
				return err
			}
		}
		// A public reply by the requester is what staff mail is for (#441).
		// The requester is whoever filed the ticket, not whoever holds the
		// user role: a staff member replying on a ticket they filed is the
		// requester replying, and one replying on somebody else's is not. A
		// guest has no account and no id, and is always the requester.
		// An internal note is staff talking to staff.
		//
		// A reply that reopened the ticket is still the requester replying: the
		// change carries both kinds, and staff mail gives each person one mail
		// (#506).
		ev.FromRequester = !internal && isRequester(t, actor)
		ev.Payload = map[string]any{
			"reporter_email": reporterEmail, // used by dispatcher to set To address
			"TrackingNumber": string(t.TrackingNumber),
			"Subject":        t.Subject,
			"internal":       internal,
			"reply_id":       reply.ID,
		}
		// An internal note's body does not go in the event.
		//
		// Blanking reporter_email keeps it out of the customer's email, but
		// the webhook dispatcher marshals this whole event and POSTs it to
		// every subscriber. A credential holding only webhooks:write —
		// refused tickets:read — could register a URL and receive the body
		// of every staff-only note on the instance. Scopes are supposed to
		// narrow, and that one widened.
		//
		// The flag stays so a legitimate subscriber can tell the two apart,
		// which it previously could not.
		if !internal {
			ev.Payload["ReplyBody"] = body
		}
		ch.Raise(ev)
		return nil
	}); err != nil {
		return Reply{}, err
	}

	return reply, nil
}

// Audit actions for a reply and an internal note. They name the event and
// carry no text: the entry says who wrote and when, and the words stay in the
// conversation, which has its own visibility rules. Not the webhook events
// ticket.replied / ticket.note_added (#448), which are a separate vocabulary.
const (
	AuditActionReplyAdded = "reply_added"
	AuditActionNoteAdded  = "note_added"
)

// isRequester reports whether actor is the person who filed t: its reporter,
// or the guest (no id, user role) the ticket was filed for.
func isRequester(t Ticket, actor Actor) bool {
	if actor.CCID != nil {
		return true
	}
	if actor.UserID == nil {
		return actor.RequesterSide(t)
	}
	return t.ReporterUserID != nil && *t.ReporterUserID == *actor.UserID
}

// copiesOf names on ev the copies a change mails (owner ruling S4): every copy on
// the ticket, except the one that made the change, which is named as CCWriter.
// A copy acting as itself also sets CCFromCopy (SF-1): a staff member who holds a
// copy row is named as CCWriter but made the change as staff, so it does not.
// Call it where the requester's mail is set up, so that a copy is mailed exactly
// when the requester is; the splitter decides whether that mail goes out.
func copiesOf(ctx context.Context, st Store, t Ticket, actor Actor, ev *notification.Event) error {
	rows, err := st.ListCCs(ctx, t.ID)
	if err != nil {
		return fmt.Errorf("reading copy recipients for the change: %w", err)
	}
	if actor.CCID != nil {
		ev.CCFromCopy = true
	}
	for _, r := range rows {
		if isWriterRow(r, actor) {
			ev.CCWriter = r.ID
			continue
		}
		ev.CCMail = append(ev.CCMail, r.ID)
	}
	return nil
}

// isWriterRow is whether copy row r is the one the actor made the change as: the
// copy the actor signed in as or came by a link to, or the row that names the
// actor's own account (a staff member or user who also holds a copy, acting in
// their own persona).
func isWriterRow(r CCRecord, actor Actor) bool {
	if actor.CCID != nil && *actor.CCID == r.ID {
		return true
	}
	return actor.UserID != nil && r.UserID.Valid && r.UserID.UUID == *actor.UserID
}

// replyAccess is the persona an actor writes a reply as, for CanAccessUpdate.
// It mirrors the ownership rule the reply door applied before copies existed:
// staff and administrators are not asked, and anybody else must be the reporter.
// A copy is its own persona with its tier, whatever role its account holds.
func replyAccess(t Ticket, actor Actor) Access {
	switch {
	case actor.CCID != nil:
		return Access{Open: true, Persona: capability.CC, CCRowID: *actor.CCID, CCAccess: actor.CCTier}
	case actor.Role == user.RoleAdmin:
		return Access{Open: true, Persona: capability.Admin}
	case actor.Role == user.RoleStaff:
		return Access{Open: true, Persona: capability.Staff}
	case actor.UserID != nil && t.ReporterUserID != nil && *actor.UserID == *t.ReporterUserID:
		return Access{Open: true, Persona: capability.Requester}
	}
	return Access{}
}
