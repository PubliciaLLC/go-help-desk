package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The doors: the plumbing every surface that files or answers a ticket shares,
// one method each, so that REST and MCP cannot drift. A door takes the viewer
// and the request and returns an answer already shaped for that viewer; the
// handler parses, calls the door and responds, and the MCP layer takes the same
// door as a function (ticket.CreateDoor).

// CreateTicket is the create door. In order:
//
//  1. ticket.ShapeCreate: may this caller file, what of the request may be
//     applied, how it arrived;
//  2. a user behind the credential (the answer says who filed the ticket), and
//     then the Idempotency-Key, when the request carries one: a key that was
//     used for this request answers with the ticket it made (a replay, which
//     spends nothing below), a key used for another request is refused, and a
//     new one is claimed in the create's own transaction;
//  3. the classification (category, type, item) and then the custom field
//     check, so a refusal spends no tracking number and no unit of an
//     on-behalf budget, and the first never depends on the second;
//  4. who the ticket is for, when it is not the caller (ResolveOnBehalf);
//  5. the tracking prefix and the routing;
//  6. the ticket;
//  7. the custom field values, best effort once the ticket exists;
//  8. the ticket shaped for the viewer (ticket.FilterForViewer).
//
// The ticket answered is the one tickets.Create returns, which already carries
// whoever routing assigned: there is no read back (TestCreate_ReadBackCarriesRoutedAssignee
// pins that outcome, not a statement).
//
// A request the caller may not make is refused before it is validated, so what
// the refusal says depends on who asks and not on what was sent.
func (s *Server) CreateTicket(ctx context.Context, v viewer.Viewer, req ticket.CreateRequest) (ticket.CreatedTicket, error) {
	shaped, err := ticket.ShapeCreate(v, req)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}
	if v.UserID == uuid.Nil {
		return ticket.CreatedTicket{}, ErrNoUserIdentity
	}
	r := shaped.Request

	// The lookup comes before everything that spends a budget or reads a setting:
	// a replay is a request that makes nothing, so it takes no on-behalf unit and
	// no copy unit.
	var claim *ticket.IdempotencyClaim
	if r.Key != nil {
		rec, found, err := s.lookupKey(ctx, v.UserID, *r.Key)
		if err != nil {
			return ticket.CreatedTicket{}, err
		}
		if found {
			return s.replayCreate(ctx, v, rec)
		}
		claim = &ticket.IdempotencyClaim{UserID: v.UserID, RequestKey: *r.Key}
	}

	in := ticket.CreateInput{
		Subject:           r.Subject,
		Description:       r.Description,
		DescriptionFormat: r.DescriptionFormat,
		SourceChannel:     shaped.Channel,
		CategoryID:        r.CategoryID,
		TypeID:            r.TypeID,
		ItemID:            r.ItemID,
		Priority:          ticket.Priority(r.Priority),
		Door:              true,
		Requester:         !v.IsStaff(),
		CCStaff:           v.IsStaff(),
		CCs:               r.CCs,
		CCCanReply:        r.CCCanReply != nil && *r.CCCanReply,
		Claim:             claim,
	}

	// The classification before the custom fields, for every caller. A required
	// field is looked up by category, type and item, so asking after the fields
	// of a classification nobody may file under would tell a requester which
	// retired nodes exist and what they hold.
	if err := s.tickets.ValidateClassification(ctx, in); err != nil {
		return ticket.CreatedTicket{}, err
	}
	hasRequired, err := s.customFields.CheckCreation(ctx, v, r.CategoryID, r.TypeID, r.ItemID, r.CustomFields)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}

	if r.ReporterUserID != nil || r.ReporterEmail != nil {
		if err := s.ResolveOnBehalf(ctx, v.UserID, &in, r.ReporterUserID, r.ReporterEmail, r.GuestName, r.GuestPhone); err != nil {
			return ticket.CreatedTicket{}, err
		}
	} else {
		reporter := v.UserID
		in.ReporterUserID = &reporter
	}
	in.TrackingPrefix = s.adminSvc.TicketPrefix(ctx)
	route, err := s.Routing(ctx, in.CategoryID, in.TypeID)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}
	in.AutoAssign = route

	t, err := s.tickets.Create(ctx, in)
	if err != nil {
		// Another request took the key between the lookup and the claim (or was
		// still running when this one claimed): what it made is the answer, or
		// the key was its for another request.
		if errors.Is(err, ticket.ErrIdempotencyKeyTaken) {
			rec, found, lerr := s.lookupKey(ctx, v.UserID, *r.Key)
			if lerr != nil {
				return ticket.CreatedTicket{}, lerr
			}
			if found {
				return s.replayCreate(ctx, v, rec)
			}
		}
		return ticket.CreatedTicket{}, err
	}

	// Best-effort: the ticket exists and is not going to be refused over a field,
	// but only for fields this ticket actually has. What is not written is not
	// silent: each non-empty entry dropped comes back as a warning, with a reason.
	// The ticket is committed, so a client that hangs up now does not lose them.
	fieldsCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backgroundWriteTimeout)
	defer cancel()
	cfWarnings, err := s.customFields.SetCreationValues(fieldsCtx, v, t.ID, t.CategoryID, t.TypeID, t.ItemID, r.CustomFields)
	if err != nil {
		slog.ErrorContext(ctx, "saving custom field values on a new ticket failed; the ticket was created without them",
			"ticket_id", t.ID, "error", err)
		// The values are best-effort, except that a ticket which was to hold a
		// required one must not be answered as filed without it: that is what the
		// required rule is for. Values are bounded, so this is a database fault.
		if hasRequired {
			return ticket.CreatedTicket{}, &FiledIncompleteError{Tracking: t.TrackingNumber}
		}
	}

	shapedTicket, err := ticket.FilterForViewer(v, t)
	if err != nil {
		return ticket.CreatedTicket{}, fmt.Errorf("shaping the created ticket: %w", err)
	}
	warnings := append(shaped.Warnings, customFieldWarnings(cfWarnings)...)
	// No link is mailed while email is off. A failed read is not "no link": the
	// ticket exists, so it is warned, and the error is logged, never returned.
	if in.GuestEmail != nil {
		on, err := s.emailOn(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "reading outgoing email for a new ticket failed; the ticket is warned no_link_sent", "ticket_id", t.ID, "error", err)
		}
		if err != nil || !on {
			warnings = append(warnings, ticket.Warning{Field: "reporter_email", Reason: warnNoLinkSent})
		}
	}
	return ticket.CreatedTicket{Ticket: shapedTicket, Warnings: warnings}, nil
}

// warnNoLinkSent is the reason for a ticket filed for an address with no account
// while email is off: the ticket is a guest's, and no link was mailed at creation (#858).
const warnNoLinkSent = "no_link_sent"

// warnNotifyNotSent is the reason for a change that asked to mail the new
// requester and could not (email off, or a guest while guest submission is off),
// so the change was made and no mail was queued (#1124).
const warnNotifyNotSent = "notify_not_sent"

// The door's guarantee as a surface takes it.
var _ ticket.CreateDoor = (*Server)(nil).CreateTicket

// AddReply is the reply door, for the ticket t that the caller resolved and
// authorised (REST's requireTicketAccess, MCP's ticket lookup). In order:
//
//  1. may the viewer open t at all (tickets.Access, which also finds a copy
//     recipient's row). Refused as the gate refuses it: a belt for the day a
//     surface hands the door a ticket it did not check. A Guest viewer opens
//     nothing here (a guest link has its own routes), so it is refused here too,
//     and not told it has no user identity;
//  2. a copy recipient is shaped as a copy (tickets.CopyViewer, P1) before
//     anything below reads the viewer, so a staff member who reaches t only as a
//     copy cannot write as staff whichever surface handed the door the viewer.
//     A no-op for every other persona;
//  3. ticket.ShapeReply: may this caller reply, say it internally or silently,
//     and has it said anything, and then the Idempotency-Key, when the request
//     carries one, as the create door treats it (a replay, a refusal or a claim
//     in the reply's transaction); it comes before the copy row's hourly charge,
//     so a replay spends none;
//  4. for a signed-in copy recipient (not staff): the body rules
//     (ticket.CheckReplyText), then the copy row's hourly charge (cc-reply). A
//     refused body or a read-only copy spends nothing, and nothing is stored;
//  5. a user behind the credential (a reply is written by somebody);
//  6. for the ticket's own requester (not staff, not a copy): the body rules,
//     then the ticket's hourly charge (requester-reply, #558). A refused shape,
//     body or identity spends nothing, and nothing is stored;
//  7. who the requester is mailed at (ReplyRecipient), when anyone is;
//  8. the reopen window and the status a reopen goes to;
//  9. the reply (tickets.AddReply), which reopens a Resolved ticket a requester
//     answers inside the window;
//  10. the author's name, so the answer names who wrote it as the list does;
//  11. the reply shaped for the viewer (ticket.ReplyFor).
func (s *Server) AddReply(ctx context.Context, v viewer.Viewer, t ticket.Ticket, req ticket.ReplyRequest) (ticket.ReplyResult, error) {
	acc, err := s.tickets.Access(ctx, v, t)
	if err != nil {
		return ticket.ReplyResult{}, err
	}
	if !acc.Open {
		return ticket.ReplyResult{}, ticketstore.TicketNotFoundError(t.ID.String())
	}
	v = s.tickets.CopyViewer(ctx, v, acc)
	shaped, err := ticket.ShapeReply(v, req)
	if err != nil {
		return ticket.ReplyResult{}, err
	}
	// A credential with no user behind it is refused below, with the answer it
	// always had; the key is looked at only for a caller with an account.
	var claim *ticket.IdempotencyClaim
	if k := shaped.Request.Key; k != nil && v.UserID != uuid.Nil {
		rec, found, err := s.lookupKey(ctx, v.UserID, *k)
		if err != nil {
			return ticket.ReplyResult{}, err
		}
		if found {
			return s.replayReply(ctx, v, t, rec)
		}
		claim = &ticket.IdempotencyClaim{UserID: v.UserID, RequestKey: *k}
	}
	// A signed-in copy's reply is charged the copy row's hour as its link's is
	// (S1). It is charged after ShapeReply and the body rules, so a refused body
	// or a read-only copy spends nothing, and it is refused before anything is
	// stored.
	if v.CC != nil && !v.IsStaff() {
		if err := ticket.CheckReplyText(shaped.Request.Body, shaped.Request.Format); err != nil {
			return ticket.ReplyResult{}, err
		}
		if err := s.chargeCopyReply(ctx, v.CC.RowID); err != nil {
			return ticket.ReplyResult{}, err
		}
	}
	// A copy recipient's reply is written with its copy row and its side: the
	// viewer carries the row and tier (P1), and ActorOf turns them into the actor.
	actor, ok := ticket.ActorOf(v)
	if !ok {
		return ticket.ReplyResult{}, ErrNoUserIdentity
	}
	// The requester's own reply (not staff, not a copy) is charged the ticket's
	// hour (#558), after the shape, the body rules and the identity, so a refused
	// reply spends nothing, and before anything is stored.
	if !v.IsStaff() && v.CC == nil {
		if err := ticket.CheckReplyText(shaped.Request.Body, shaped.Request.Format); err != nil {
			return ticket.ReplyResult{}, err
		}
		if err := s.chargeRequesterReply(ctx, t.ID); err != nil {
			return ticket.ReplyResult{}, err
		}
	}
	r := shaped.Request

	var reporterEmail string
	if shaped.Notify {
		reporterEmail = s.tickets.ReplyRecipient(ctx, t, actor)
	}
	reopenDays, err := s.adminSvc.ReopenWindowDays(ctx)
	if err != nil {
		return ticket.ReplyResult{}, err
	}
	reopenStatusID, err := s.reopenTargetStatusID(ctx)
	if err != nil {
		return ticket.ReplyResult{}, err
	}
	reply, err := s.tickets.AddReply(ctx, ticket.ReplyInput{
		Claim:                claim,
		TicketID:             t.ID,
		Body:                 r.Body,
		Format:               r.Format,
		Internal:             r.Internal,
		NotifyCustomer:       shaped.Notify,
		ReporterEmail:        reporterEmail,
		Actor:                actor,
		ReopenWindowDays:     reopenDays,
		ReopenTargetStatusID: reopenStatusID,
	})
	if err != nil {
		// As in the create door: what the request that holds the key made is the
		// answer.
		if errors.Is(err, ticket.ErrIdempotencyKeyTaken) {
			rec, found, lerr := s.lookupKey(ctx, v.UserID, *r.Key)
			if lerr != nil {
				return ticket.ReplyResult{}, lerr
			}
			if found {
				return s.replayReply(ctx, v, t, rec)
			}
		}
		return ticket.ReplyResult{}, err
	}
	// The list names the author; so does the reply it was just created as. A
	// failed lookup leaves the name empty rather than failing a reply that is
	// already stored.
	if u, err := s.users.GetByID(ctx, *actor.UserID); err == nil {
		reply.AuthorName = u.DisplayName
	}
	return ticket.ReplyResult{Reply: ticket.ReplyFor(v, reply), Warnings: shaped.Warnings}, nil
}

// The door's guarantee as a surface takes it.
var _ ticket.ReplyDoor = (*Server)(nil).AddReply

// idempotentReplayedHeader is set, to "true", on the answer of a request that
// the Idempotency-Key replayed. A first answer carries no such header.
const idempotentReplayedHeader = "Idempotent-Replayed"

// readIdempotencyKey reads the Idempotency-Key header of a create or a reply:
// absent is "" with ok; exactly one value of 1 to 128 visible ASCII characters
// is that value; anything else (empty, longer, another character, the header
// sent twice) is answered 400 invalid_idempotency_key and ok is false. It runs
// before the body is read.
func readIdempotencyKey(w http.ResponseWriter, r *http.Request) (key string, ok bool) {
	values := r.Header.Values("Idempotency-Key")
	switch {
	case len(values) == 0:
		return "", true
	case len(values) > 1 || !ticket.ValidIdempotencyKey(values[0]):
		Error(w, http.StatusBadRequest, "invalid_idempotency_key", ticket.ErrInvalidIdempotencyKey.Error())
		return "", false
	}
	return values[0], true
}

// idempotencyRequestKey is the RequestKey of a request that carried key, nil
// when it carried none. request is what the handler decoded, hashed as JSON, so
// the order and spacing the client wrote do not count.
func idempotencyRequestKey(scope, key string, ticketID uuid.UUID, request any) (*ticket.RequestKey, error) {
	if key == "" {
		return nil, nil
	}
	rk, err := ticket.NewRequestKey(scope, key, ticketID, request)
	if err != nil {
		return nil, err
	}
	return &rk, nil
}

// lookupKey reads the claim of a request's Idempotency-Key for the account it
// acts as. found with a nil error: an earlier request with this key made this
// request's thing (the hash matches). found with ticket.ErrIdempotencyKeyReused:
// the key was used for another request. Not found: the key is new.
func (s *Server) lookupKey(ctx context.Context, account uuid.UUID, k ticket.RequestKey) (ticket.IdempotencyRecord, bool, error) {
	rec, found, err := s.tickets.GetIdempotencyKey(ctx, account, k.Scope, k.Key)
	if err != nil {
		return ticket.IdempotencyRecord{}, false, fmt.Errorf("reading the idempotency key: %w", err)
	}
	if found && rec.Hash != k.Hash {
		return ticket.IdempotencyRecord{}, true, ticket.ErrIdempotencyKeyReused
	}
	return rec, found, nil
}

// replayCreate answers a create with the ticket an earlier request with the same
// key made, as it is now and shaped for the caller now. It writes, audits,
// announces and mails nothing, and carries no warnings (they were the first
// answer's). The caller must still be able to open the ticket: a replay does not
// hand back what a GET would refuse, and a ticket that is gone is as not found.
func (s *Server) replayCreate(ctx context.Context, v viewer.Viewer, rec ticket.IdempotencyRecord) (ticket.CreatedTicket, error) {
	t, err := s.tickets.GetByID(ctx, rec.TicketID)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}
	acc, err := s.tickets.Access(ctx, v, t)
	if err != nil {
		return ticket.CreatedTicket{}, err
	}
	if !acc.Open {
		return ticket.CreatedTicket{}, ticketstore.TicketNotFoundError(t.ID.String())
	}
	shaped, err := ticket.FilterForViewer(v, t)
	if err != nil {
		return ticket.CreatedTicket{}, fmt.Errorf("shaping the replayed ticket: %w", err)
	}
	return ticket.CreatedTicket{Ticket: shaped, Replayed: true}, nil
}

// replayReply is replayCreate for a reply: the reply an earlier request with the
// same key wrote, as it is now, shaped for the viewer (which is the one the
// reply door shaped, a copy's included). A reply the viewer cannot hold (an
// internal note, for somebody who may no longer read the notes) is not found.
func (s *Server) replayReply(ctx context.Context, v viewer.Viewer, t ticket.Ticket, rec ticket.IdempotencyRecord) (ticket.ReplyResult, error) {
	if rec.ReplyID == nil {
		return ticket.ReplyResult{}, fmt.Errorf("the idempotency key of ticket %s holds no reply", rec.TicketID)
	}
	reply, err := s.tickets.GetReplyByID(ctx, *rec.ReplyID)
	if err != nil {
		return ticket.ReplyResult{}, err
	}
	out := ticket.ReplyFor(v, reply)
	if reply.TicketID != t.ID || out == nil {
		return ticket.ReplyResult{}, ticketstore.TicketNotFoundError(t.ID.String())
	}
	return ticket.ReplyResult{Reply: out, Replayed: true}, nil
}

// CreateFollowUp is the follow-up door: the way forward from the Closed ticket
// orig, a new ticket that starts open and links back to the closed one (#349).
// The caller resolved and authorised orig. In order:
//
//  1. may the viewer open orig at all (ticket.CanView), refused as the gate
//     refuses it. Without it a follow-up of a ticket out of scope would answer
//     with that ticket's subject and description. A Guest viewer is refused here
//     (its routes are /guest/*), and not told it has no user identity;
//  2. the capability (a copy's CC cell is Refused; CanView has already answered
//     it 404, and a viewer that cannot open orig is told nothing more);
//  3. a user behind the credential;
//  4. the requester's branch or the staff branch. A requester follows up their
//     OWN closed ticket and holds to what they could set on a normal create:
//     what they may see of its classification is kept, and the category, type
//     and item must still be open. Staff and administrators copy more. Which
//     rule applies, and who may, is the service's: the viewer decides which
//     method will accept the actor. The door returns the service's refusal and
//     handleError writes it (a validation refusal is a 400);
//  5. the ticket shaped for the viewer (ticket.FilterForViewer). The service
//     returns the ticket as routed, so the answer carries whoever routing
//     assigned and there is no read back.
func (s *Server) CreateFollowUp(ctx context.Context, v viewer.Viewer, orig ticket.Ticket) (any, error) {
	if !ticket.CanView(orig, v) {
		return nil, ticketstore.TicketNotFoundError(orig.ID.String())
	}
	if err := capability.Require(v, capability.TicketFollowUp); err != nil {
		return nil, err
	}
	actor, ok := ticket.ActorOf(v)
	if !ok {
		return nil, ErrNoUserIdentity
	}
	// The channel is how this request arrived, never the original's (which may
	// have been a phone call) and never chosen by the caller: a create's rule,
	// with nothing sent to refuse.
	channel, _ := ticket.ChannelFor(false, v.Machine, v.Via, nil, false)
	prefix := s.adminSvc.TicketPrefix(ctx)

	// The follow-up copies what the requester was allowed to choose of the closed
	// ticket's classification (see followUpKeep), and is routed on that.
	var (
		t   ticket.Ticket
		err error
	)
	if v.Kind == viewer.Requester {
		keep, kerr := s.followUpKeep(ctx, orig, v.Levels)
		if kerr != nil {
			return nil, kerr
		}
		var routed *uuid.UUID
		if keep.Types {
			routed = orig.TypeID
		}
		route, rerr := s.Routing(ctx, orig.CategoryID, routed)
		if rerr != nil {
			return nil, rerr
		}
		t, err = s.tickets.CreateRequesterFollowUpKeeping(ctx, orig.ID, prefix, channel, actor,
			keep, s.requesterClassificationOpen, route...)
	} else {
		// The routing lookup comes first: a fault in it refuses the follow-up
		// before anything is spent.
		route, rerr := s.Routing(ctx, orig.CategoryID, orig.TypeID)
		if rerr != nil {
			return nil, rerr
		}
		// A follow-up of a guest ticket mails that address a new link on a staff
		// member's say-so, as reporter_email does (#290): it takes a unit of the
		// same hourly budget. Refused before the create; a follow-up the service
		// would refuse anyway (not closed) spends nothing.
		if orig.GuestEmail != nil && s.tickets.IsClosed(orig) {
			if err := s.chargeGuestFollowUp(ctx, *actor.UserID); err != nil {
				return nil, err
			}
		}
		t, err = s.tickets.CreateFollowUp(ctx, orig.ID, prefix, channel, actor, route...)
	}
	if err != nil {
		return nil, err
	}
	out, err := ticket.FilterForViewer(v, t)
	if err != nil {
		return nil, fmt.Errorf("shaping the follow-up: %w", err)
	}
	return out, nil
}

// The door's guarantee as a surface takes it.
var _ ticket.FollowUpDoor = (*Server)(nil).CreateFollowUp

// ticketThread is a ticket with its conversation around it, as the view door
// answers when it is asked for one. Each member is left out when it is empty.
type ticketThread struct {
	ticketView
	Replies      any                     `json:"replies,omitempty"`
	Links        []ticket.TicketLink     `json:"links,omitempty"`
	CustomFields []customfield.ValueView `json:"custom_fields,omitempty"`
}

// TicketView is the view door: the ticket t as the viewer may read it. In order:
//
//  1. ticketViews: the SLA status, can_reopen and the quarantine marker, for
//     staff and administrators only;
//  2. the record a restart replaced, for the page's "SLA restarted" badge: the
//     one-ticket read only, so a list never pays for it;
//  3. who the ticket is for (staff's line);
//  4. whether a closed ticket already has a follow-up (#625), judged by what the
//     viewer may open;
//  5. with a thread, the conversation (ticket.RepliesFor), the links
//     (ticket.LinksFor) and the held custom field values (customfield.ValuesFor),
//     each shaped for the viewer;
//  6. the whole cut to the viewer's keys (ticket.FilterForViewer).
//
// The caller has already decided that the viewer may open t.
func (s *Server) TicketView(ctx context.Context, v viewer.Viewer, t ticket.Ticket, withThread bool) (any, error) {
	actor := actorOfViewer(v)
	views, err := s.ticketViews(ctx, []ticket.Ticket{t}, actor)
	if err != nil {
		return nil, err
	}
	tv := views[0]
	if tv.SLA != nil {
		earlier, err := s.slaPolicies.Earlier(ctx, t)
		if err != nil {
			return nil, err
		}
		tv.SLA.Earlier = earlier
	}
	// The Requester line is staff's. A requester's answer is filtered anyway (it
	// is not on their allowed list); not building it for them avoids the lookup.
	tv.Requester = s.requesterFor(ctx, actor, t)
	if s.tickets.IsClosed(t) {
		if tv.FollowUp, err = s.tickets.FollowUpOf(ctx, t.ID,
			func(target ticket.Ticket) (bool, error) { return ticket.CanView(target, v), nil }); err != nil {
			return nil, err
		}
	}
	var x any = tv
	if withThread {
		th := ticketThread{ticketView: tv}
		if th, err = s.addThread(ctx, v, t, th); err != nil {
			return nil, err
		}
		x = th
	}
	out, err := ticket.FilterForViewer(v, x)
	if err != nil {
		return nil, fmt.Errorf("shaping the ticket: %w", err)
	}
	return out, nil
}

// addThread fills a ticket's conversation, links and held custom field values
// for v.
func (s *Server) addThread(ctx context.Context, v viewer.Viewer, t ticket.Ticket, th ticketThread) (ticketThread, error) {
	replies, err := s.tickets.ListReplies(ctx, t.ID)
	if err != nil {
		return th, err
	}
	if shaped := ticket.RepliesFor(v, replies); !emptyList(shaped) {
		th.Replies = shaped
	}
	// Links are staff data on every surface: LinksFor gives anybody else none,
	// and staff in scope only the links whose other end they may open. A fault
	// reading an end is returned, never read as "not visible".
	links, err := s.tickets.ListLinks(ctx, t.ID)
	if err != nil {
		return th, err
	}
	th.Links, err = ticket.LinksFor(v, links, func(id uuid.UUID) (bool, error) {
		if id == t.ID {
			return true, nil
		}
		other, err := s.tickets.GetByID(ctx, id)
		if errors.Is(err, ticket.ErrNotFound) {
			return false, nil // an end that is not there is not one they can open
		}
		if err != nil {
			return false, err
		}
		return ticket.CanView(other, v), nil
	})
	if err != nil {
		return th, err
	}
	th.CustomFields, err = s.customFields.ValuesFor(ctx, v,
		customfield.Facts{TicketID: t.ID, CategoryID: t.CategoryID, TypeID: t.TypeID, ItemID: t.ItemID})
	return th, err
}

// emptyList is whether v is no list or an empty one.
func emptyList(v any) bool {
	rv := reflect.ValueOf(v)
	return !rv.IsValid() || (rv.Kind() == reflect.Slice && rv.Len() == 0)
}

// listsPerAccount is how many ticket lists one account may have running at once;
// the next one waits. The pool can be as small as four connections, and a wide
// text search holds one for as long as its ranking takes.
// Past listsWaiting, or listWait, the answer is ticket.ErrListTimeout: together
// with the list's own limit that is well inside the server's WriteTimeout.
//
// What acts for a person (a key, an OAuth client, an MCP connection) has a turn
// of its own, as it has its own write budget (actorBucket), so it cannot use up
// the ones the person's browser needs. One, so that both together still leave a
// connection of the smallest pool.
const (
	listsPerAccount        = 2
	machineListsPerAccount = 1
	listsWaiting           = 20
	listWait               = 10 * time.Second
)

func (s *Server) listTurnsFor(v viewer.Viewer) *turns {
	if v.Machine {
		return s.machineListTurns
	}
	return s.listTurns
}

// ListTickets is the list door: GET /tickets and MCP's list_tickets as one
// function of the viewer and the query. q is the query string (REST's, or MCP's
// arguments written as one); def is the scope the surface reads an absent
// `scope` as (REST: mine; MCP: visible). In order:
//
//  1. the filter, parsed (ticket.ParseListFilter);
//  2. the filter checked against the viewer (Filter.AllowedForViewer), which is
//     where a requester is refused a filter that reads what they are never sent;
//  3. the SLA setting, read only when the request uses SLA, and only here: a
//     listing that does not touch it costs no read, and an empty list would
//     read as "nothing is breached";
//  4. what the viewer may see (ticket.TicketVisibility);
//  5. the scope (ticket.ParseScope; one that names none is a 400);
//  6. the queue it names and whether the viewer may open it (ticket.ResolveQueue,
//     which includes the refusal of a group a scoped staff member is not in);
//  7. the page asked for, by the surface's own default and maximum (pageValues);
//  8. the tickets and, when the reply search ran to the end, the reply each one
//     matched through.
//
// The answer is the tickets as stored: the surface shapes them for the viewer
// (writeTickets for REST).
func (s *Server) ListTickets(ctx context.Context, v viewer.Viewer, q url.Values, def ticket.Scope) (ticket.Listing, error) {
	f, err := ticket.ParseListFilter(q)
	if err != nil {
		return ticket.Listing{}, err
	}
	if err := f.AllowedForViewer(v); err != nil {
		return ticket.Listing{}, err
	}

	// Checked after the viewer, so a requester asking for sla is told it is not
	// theirs to use, and not that the feature is off.
	if f.SLA != "" || f.Sort == ticket.SortSLA {
		on, err := s.adminSvc.SLAEnabled(ctx)
		if err != nil {
			return ticket.Listing{}, err
		}
		if !on {
			return ticket.Listing{}, &ticket.FilterError{Kind: ticket.FilterInvalid, Msg: "SLA tracking is off"}
		}
	}

	f.Visibility = ticket.TicketVisibility(v)
	// The picker's copied arm is a requester's (design 2.8): with no reach, or
	// for anybody else, relation answers the caller's own tickets.
	if f.Visibility == ticket.VisibilityReporter {
		f.Copies = v.CopyReach
	}
	scope, err := ticket.ParseScope(q.Get("scope"), def)
	if err != nil {
		return ticket.Listing{}, err
	}
	if f.Queue, err = ticket.ResolveQueue(scope, f, v, s.availableQueueOpen(ctx, v)); err != nil {
		return ticket.Listing{}, err
	}

	defLimit, maxLimit := pageLimitsFor(v)
	if f.Limit, f.Offset, err = pageValues(q, defLimit, maxLimit); err != nil {
		return ticket.Listing{}, err
	}
	f.ActorID = v.UserID
	f.IncludeInternal = v.IsStaff()

	// From here on the request holds a database connection for as long as the
	// search takes, so one account gets listsPerAccount at once.
	done, err := s.listTurnsFor(v).take(ctx, v.UserID)
	if errors.Is(err, errNoTurn) {
		return ticket.Listing{}, ticket.ErrListTimeout
	}
	if err != nil {
		return ticket.Listing{}, err
	}
	defer done()
	res, err := s.tickets.ListFilteredWithMeta(ctx, f)
	if err != nil {
		return ticket.Listing{}, err
	}
	out := ticket.Listing{ListResult: res, Filter: f}

	// The excerpt of the reply each ticket matched through, for the page only,
	// and only when the reply arm ran: a page chosen without it must not look as
	// if it had been. f carries IncludeInternal from the viewer, and the query
	// applies it again, so a requester is never given a note.
	if res.Replies.ExcerptsApply() && len(res.Tickets) > 0 {
		ids := make([]uuid.UUID, len(res.Tickets))
		for i, t := range res.Tickets {
			ids[i] = t.ID
		}
		if out.Matches, err = s.tickets.ReplyMatches(ctx, f, ids); err != nil {
			return ticket.Listing{}, err
		}
	}
	return out, nil
}

// The door's guarantee as a surface takes it.
var _ ticket.ListDoor = (*Server)(nil).ListTickets

// availableQueueOpen is whether the viewer may open the Available queue
// (scope=unassigned): administrators always, staff while available_queue_roles
// lists staff, nobody else. The same answer /me gives.
func (s *Server) availableQueueOpen(ctx context.Context, v viewer.Viewer) bool {
	switch v.Kind {
	case viewer.Admin:
		return true
	case viewer.Staff:
		return s.adminSvc.AvailableQueueAllowed(ctx, string(user.RoleStaff))
	}
	return false
}

// actorOfViewer is the actor the view helpers (ticketViews, requesterFor) take,
// for a viewer: nil for anybody who is not staff or an administrator, which is
// what those helpers do for anybody else. The role is the viewer's kind and not
// the account's row, so a session that is not fully signed in has none.
func actorOfViewer(v viewer.Viewer) *authmw.Actor {
	switch v.Kind {
	case viewer.Admin:
		return &authmw.Actor{UserID: v.UserID, Role: user.RoleAdmin}
	case viewer.Staff:
		return &authmw.Actor{UserID: v.UserID, Role: user.RoleStaff}
	}
	return nil
}

// customFieldWarnings turns the custom field package's warnings into the answer's
// (ticket does not import customfield). Field is the request member they came
// from; field_id and reason are what they always were.
func customFieldWarnings(ws []customfield.Warning) []ticket.Warning {
	out := make([]ticket.Warning, len(ws))
	for i, w := range ws {
		field := w.Field
		if field == "" {
			field = "custom_fields"
		}
		out[i] = ticket.Warning{Field: field, FieldID: w.FieldID, Reason: string(w.Reason)}
	}
	return out
}

// noUserIdentityMessage is what a credential with no person behind it is told.
const noUserIdentityMessage = "this credential has no user identity, so it cannot be recorded as having acted on a ticket"

// wordsError is an error that carries the words a surface says to its caller. The
// Refusal method is the contract MCP reads (interface{ Refusal() string }), so a
// door's refusals reach an MCP caller in their own words and not as "create
// ticket failed".
type wordsError string

func (r wordsError) Error() string   { return string(r) }
func (r wordsError) Refusal() string { return string(r) }

// ErrNoUserIdentity is a viewer with no account behind it: an OAuth client
// carries a credential and nobody to record. 403 user_identity_required.
var ErrNoUserIdentity error = wordsError(noUserIdentityMessage)

// FiledIncompleteError is a ticket that exists without a value it was to hold.
// The words name the ticket so that nobody files it twice.
type FiledIncompleteError struct{ Tracking ticket.TrackingNumber }

func (e *FiledIncompleteError) Error() string {
	return "the ticket " + string(e.Tracking) + " was filed but its custom field values could not be saved; check it before filing again"
}

// Refusal is the words, for the surfaces that read them (see wordsError).
func (e *FiledIncompleteError) Refusal() string { return e.Error() }

// chargeCopyReply spends one of the copy row's replies in the hour (cc-reply),
// the budget a copy's link reply is charged. A refusal is the door's 429, with
// the time left in the window.
func (s *Server) chargeCopyReply(ctx context.Context, ccID uuid.UUID) error {
	t, err := s.ccReplyLimiter.Take(ctx, ccID.String())
	if err != nil {
		return fmt.Errorf("charging a copy's reply: %w", err)
	}
	if !t.Allowed {
		// The words are REST's own sentence for this code (tooManyAttempts); MCP
		// reads them through Refusal, as it does for every rate limit.
		return &OnBehalfError{Status: http.StatusTooManyRequests, Code: "rate_limited",
			Message: "too many attempts; please wait and try again", RetryAfter: t.RetryAfter}
	}
	return nil
}

// chargeRequesterReply spends one of the ticket's requester replies in the hour
// (requester-reply, #558). A refusal is the door's 429, with the time left in the
// window; MCP reads the words through Refusal.
func (s *Server) chargeRequesterReply(ctx context.Context, ticketID uuid.UUID) error {
	t, err := s.requesterReplyLimiter.Take(ctx, ticketID.String())
	if err != nil {
		return fmt.Errorf("charging a requester's reply: %w", err)
	}
	if !t.Allowed {
		return &OnBehalfError{Status: http.StatusTooManyRequests, Code: "rate_limited",
			Message: "too many attempts; please wait and try again", RetryAfter: t.RetryAfter}
	}
	return nil
}

// chargeGuestFollowUp spends one of the staff member's on-behalf units in the
// hour, for a follow-up that mails a guest address (D3). The refusal is the
// same shape as reporter_email's; MCP reads its words through Refusal.
func (s *Server) chargeGuestFollowUp(ctx context.Context, actorID uuid.UUID) error {
	t, err := s.onBehalfMailLimiter.Take(ctx, actorID.String())
	if err != nil {
		return fmt.Errorf("charging a guest follow-up: %w", err)
	}
	if !t.Allowed {
		return &OnBehalfError{Status: http.StatusTooManyRequests, Code: "rate_limited",
			Message: "too many tickets filed for a guest address; please wait and try again", RetryAfter: t.RetryAfter}
	}
	return nil
}

// writeDoorError answers a refusal from a door: the ones a door has that
// handleError does not know (no user identity, a refusal to file on someone's
// behalf, a ticket filed without its required values), then handleError.
func writeDoorError(w http.ResponseWriter, err error) {
	var onBehalf *OnBehalfError
	var incomplete *FiledIncompleteError
	switch {
	case errors.Is(err, ErrNoUserIdentity):
		Error(w, http.StatusForbidden, "user_identity_required", noUserIdentityMessage)
	case errors.Is(err, ticket.ErrInvalidIdempotencyKey):
		Error(w, http.StatusBadRequest, "invalid_idempotency_key", err.Error())
	case errors.Is(err, ticket.ErrIdempotencyKeyReused):
		Error(w, http.StatusUnprocessableEntity, "idempotency_key_reused", err.Error())
	case errors.As(err, &onBehalf) && onBehalf.Status == http.StatusTooManyRequests:
		tooManyAttempts(w, onBehalf.RetryAfter)
	case errors.As(err, &onBehalf):
		Error(w, onBehalf.Status, onBehalf.Code, onBehalf.Message)
	case errors.As(err, &incomplete):
		Error(w, http.StatusInternalServerError, "internal_error", incomplete.Error())
	default:
		handleError(w, err)
	}
}
