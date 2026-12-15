package ticket

import (
	"context"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// What a reply may say and whom it tells, decided once for every door that
// accepts one (REST and MCP), as ShapeCreate does for a create.

// ReplyRequest is what a caller asks a reply for, whichever door it came by. It
// is the request as made: ShapeReply decides what of it may be applied.
type ReplyRequest struct {
	Body   string
	Format TextFormat
	// Internal is a note to colleagues: staff only, never mailed.
	Internal bool
	// NotifyCustomer is the raw "notify_customer" member: nil when the request
	// did not send one, which is true. False is a silent reply, which is staff's.
	NotifyCustomer *bool
	// Key is the Idempotency-Key the surface read, with the hash of this request,
	// nil when the request carried none.
	Key *RequestKey
}

// ShapedReply is a request after ShapeReply: what was asked for (Request), whether
// the requester is told by mail (Notify) and what was changed on the way, said
// (Warnings).
type ShapedReply struct {
	Request  ReplyRequest
	Notify   bool
	Warnings []Warning
}

// ReplyResult is a reply's answer: the reply as the caller may see it (ReplyFor),
// and what was not applied. Reply holds the viewer-shaped reply.
type ReplyResult struct {
	Reply    any
	Warnings []Warning
	// Replayed says the answer is the reply an earlier request with the same
	// Idempotency-Key made, read now.
	Replayed bool
}

// MarshalJSON writes the reply's own keys with "warnings" among them, when there
// are any, and the reply as it always was when there are none. A nil Reply (one
// the viewer cannot hold) is the empty object: the door has refused it before
// writing, so this is not reached, but if it ever is the answer is the warnings
// alone and not an error, which a handler would turn into a 500 after the write.
func (r ReplyResult) MarshalJSON() ([]byte, error) {
	reply := r.Reply
	if reply == nil {
		reply = struct{}{}
	}
	return withWarnings(reply, r.Warnings)
}

// ReplyDoor is the reply door as a surface takes it: REST's handler calls it and
// the MCP layer can take one without importing the server. The caller resolved
// and authorised this ticket; the door still refuses one the viewer may not open.
type ReplyDoor func(ctx context.Context, v viewer.Viewer, t Ticket, req ReplyRequest) (ReplyResult, error)

// FollowUpDoor is the follow-up door as a surface takes it. The caller resolved
// and authorised this ticket (the closed one); the door still refuses one the
// viewer may not open. The answer is the new ticket as the caller may see it
// (FilterForViewer).
type FollowUpDoor func(ctx context.Context, v viewer.Viewer, t Ticket) (any, error)

// ShapeReply decides what of a reply request the viewer may apply. It is pure.
// In order:
//
//  1. the capability to reply at all;
//  2. an internal note, which is staff's (a refusal, never a quiet public reply);
//  3. a silent reply (notify_customer false), which is staff's too: anybody
//     else's is sent with notify_customer true, and said;
//  4. a body that says something.
//
// Authorisation comes before validation, so a caller who may not do this learns
// nothing from the shape of the request. addReply asks the blank body again, so
// a path that does not come through here gets the same answer.
func ShapeReply(v viewer.Viewer, req ReplyRequest) (ShapedReply, error) {
	if err := capability.Require(v, capability.TicketReplyPublic); err != nil {
		return ShapedReply{}, err
	}
	// A copy recipient reaches the ticket as a requester, so the requester's rules
	// are its rules; its tier adds two refusals of its own (§2.7a). A read-only
	// copy writes nothing, and a copy never writes an internal note.
	if v.CC != nil {
		if v.CC.Access == viewer.CCRead {
			return ShapedReply{}, copyReadOnly
		}
		if req.Internal {
			return ShapedReply{}, copyNoInternal
		}
	}
	if req.Internal {
		if err := capability.Require(v, capability.TicketReplyInternal); err != nil {
			return ShapedReply{}, err
		}
	}
	out := ShapedReply{Request: req, Notify: true}
	if req.NotifyCustomer != nil && !*req.NotifyCustomer {
		if capability.Allowed(v, capability.TicketReplySilent) {
			out.Notify = false
		} else {
			out.Warnings = append(out.Warnings, Warning{Field: "notify_customer", Reason: ReasonNotOffered})
		}
	}
	// An internal note is never mailed, whatever was asked.
	if req.Internal {
		out.Notify = false
	}
	if err := checkReplyBody(req.Body); err != nil {
		return ShapedReply{}, err
	}
	return out, nil
}

// The two refusals a copy recipient gets from the reply door. They are
// capability refusals, so they answer errors.Is(capability.ErrForbidden) and a
// 403 with their own words.
var (
	copyReadOnly = capability.Refusal{Cap: capability.TicketReplyPublic, Err: capability.ErrForbidden,
		Msg: "you were copied on this ticket to read it"}
	copyNoInternal = capability.Refusal{Cap: capability.TicketReplyInternal, Err: capability.ErrForbidden,
		Msg: "only staff can post internal notes"}
)

// checkReplyBody is the rule a reply's body must meet whichever door it came by.
func checkReplyBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return refusedInput("body is required")
	}
	return nil
}
