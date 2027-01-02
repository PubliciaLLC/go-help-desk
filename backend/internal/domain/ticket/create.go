package ticket

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// CreateInput is the data needed to open a new ticket.
type CreateInput struct {
	Subject     string
	Description string
	// DescriptionFormat is required; an empty value is ErrInvalidTextFormat.
	DescriptionFormat TextFormat
	// SourceChannel is how the ticket arrived and is required: the entry point
	// names it. ChannelPhone also requires FiledBy.
	SourceChannel SourceChannel
	CategoryID    uuid.UUID
	TypeID        *uuid.UUID
	ItemID        *uuid.UUID
	Priority      Priority

	// Exactly one of ReporterUserID or GuestEmail must be set.
	ReporterUserID *uuid.UUID
	GuestEmail     *string
	GuestName      string // required when GuestEmail is set
	GuestPhone     string // optional

	// FiledBy is the member of staff filing the ticket on someone else's
	// behalf (#444). The status history, the "created" audit entry and the
	// "created" event name them as the actor; the requester above stays the
	// ticket's reporter or guest. Nil means the requester filed it themselves,
	// and is the actor, as before. Whether the caller may file for someone else
	// is the caller's decision: the service cannot see a role here.
	FiledBy *uuid.UUID

	// Door says the ticket is filed through the create door (REST and, from F1,
	// MCP), whose classification refusals use the words the REST handler has
	// always used: "type_id does not belong to category_id" for every caller.
	// Everything else that files (the guest form, a follow-up, a script) keeps
	// the service's own words. It is not a permission: who may file is
	// ShapeCreate's.
	Door bool

	// Requester says the filer is a requester, who is held to the classification
	// their form offers: an active category, and a type of it that is active.
	// Only meaningful with Door; staff are held to the archived check every
	// create makes, in the service's words.
	Requester bool

	// CCStaff says the filer is staff, so the copies are added on the staff side
	// (its verdicts, its opt-out bypass and its budget). It is false unless set:
	// the zero value is the requester side, which is the narrower one (N3).
	CCStaff bool

	// CCs are the addresses copied on the new ticket (1.3.0, design §2.5). They are
	// added in the create's transaction, all or nothing: one refused address
	// refuses the create, with a CCFieldError naming it. The filer must be a
	// signed-in person, since a guest or a script has no one to charge the copy
	// budgets to.
	CCs []string
	// CCCanReply is staff's "Can reply" box for the addresses in CCs (T1). An
	// account's copy can always reply, and a requester's copies always can, so the
	// box matters only for a guest copied by staff.
	CCCanReply bool

	// TrackingPrefix is the instance's configured tracking-number prefix.
	// Empty falls back to DefaultTrackingPrefix, so a caller that does not
	// care — a test, a script — still produces well-formed numbers.
	//
	// Passed in rather than read here because internal/domain must not reach
	// into settings; this follows the same shape as reopenWindowDays on
	// AddReply.
	TrackingPrefix string

	// AutoAssign is who the ticket may be routed to, best candidate first
	// (#506). The caller works the list out before the transaction (the CTI
	// group, the global group, the round-robin users, as before); the first
	// one the assignment would accept is assigned inside the create's
	// transaction, so the ticket is announced once, as created and assigned.
	// Empty leaves it unassigned. Guest and MCP creates pass none.
	AutoAssign []Assignment

	// Claim is the Idempotency-Key of the request, nil for none. It is written as
	// the first statement of the create's transaction (ErrIdempotencyKeyTaken
	// when the key is already there), so it commits with the ticket or not at
	// all. The door sets it after it has looked the key up.
	Claim *IdempotencyClaim
}

// Assignment is who a ticket is given to. Both nil is nobody.
type Assignment struct {
	UserID  *uuid.UUID
	GroupID *uuid.UUID
}

// Create opens a new ticket, fires the created event, and optionally attaches
// an SLA policy.
func (s *Service) Create(ctx context.Context, in CreateInput) (Ticket, error) {
	actor := Actor{UserID: in.ReporterUserID}
	if in.FiledBy != nil {
		actor.UserID = in.FiledBy
	}
	return s.create(ctx, in, actor, nil)
}

// CreateFollowUp opens a NEW ticket from a Closed one, linked back to it
// (#349). It is the way forward from a closed ticket that works in every
// mode: Closed is terminal by default, so unless an operator has allowed it
// nobody can reopen it, and staff and admin start a fresh one instead; and where an operator has allowed forced
// reopen (closed_reopen_policy) the follow-up is still available beside it.
//
// What is copied, and what is not — recorded in DESIGN.md → Closing:
//   - copied: subject, description, category / type / item, priority, and the
//     requester (the reporting user, or the guest's address, name and phone);
//   - not copied: replies and internal notes, attachments, status history,
//     custom field values, tags, the assignee, and any SLA state. The new
//     ticket starts New and unassigned and runs its own SLA clock; the closed
//     one is left exactly as it was, link tokens included.
//
// The new ticket is made by the same path as any other (create): the same
// validation, tracking number, status history, audit entry, SLA policy and
// "created" notification. It is linked to the original as its CHILD
// (parent_child, source = the closed ticket), in the same transaction, so there
// is no follow-up without its link.
//
// Staff and admin only (ErrForbidden otherwise), and only from a Closed ticket
// (ErrNotClosed otherwise): an open ticket needs no way forward, and allowing
// it would make this a general "clone" that two tickets can then drift apart
// from. trackingPrefix is the instance's configured prefix, as in CreateInput.
//
// route is who the new ticket may be routed to, as CreateInput.AutoAssign; none
// leaves it unassigned (the MCP tool passes none).
func (s *Service) CreateFollowUp(ctx context.Context, originalID uuid.UUID, trackingPrefix string, channel SourceChannel, actor Actor, route ...Assignment) (Ticket, error) {
	if !actor.staffSide() {
		return Ticket{}, ErrForbidden
	}
	orig, err := s.store.GetByID(ctx, originalID)
	if err != nil {
		return Ticket{}, err
	}
	// An unlocked read. It can go stale only if forced reopen is enabled and
	// the ticket is reopened between here and the insert, in which case the
	// follow-up continues a ticket that is open again: harmless, and the link
	// back is still true.
	if orig.StatusID != s.sys.closedID {
		return Ticket{}, fmt.Errorf("%w: a follow-up is created from a closed ticket", ErrNotClosed)
	}
	in := CreateInput{
		Subject:     orig.Subject,
		Description: orig.Description,
		// The format travels with the text: a follow-up of an old plain
		// ticket must not start rendering as Markdown.
		DescriptionFormat: orig.DescriptionFormat,
		// A follow-up is a new ticket and records its own entry point, not
		// the original's: the person who clicks "follow up" is the one who
		// opened this ticket, by whatever route they used.
		SourceChannel:  channel,
		CategoryID:     orig.CategoryID,
		TypeID:         orig.TypeID,
		ItemID:         orig.ItemID,
		Priority:       orig.Priority,
		ReporterUserID: orig.ReporterUserID,
		GuestEmail:     orig.GuestEmail,
		GuestName:      orig.GuestName,
		GuestPhone:     orig.GuestPhone,
		TrackingPrefix: trackingPrefix,
		AutoAssign:     route,
	}
	t, err := s.create(ctx, in, actor, &orig)
	if err != nil {
		return Ticket{}, err
	}
	s.carryValues(ctx, orig, t, false)
	return t, nil
}

// carryValues runs the wired copy for a follow-up that has committed. Detached
// from the request's cancellation: the follow-up exists, and a client that
// hangs up now should not decide whether it keeps its values.
func (s *Service) carryValues(ctx context.Context, from, to Ticket, requester bool) {
	if s.copyValues != nil {
		s.copyValues(context.WithoutCancel(ctx), from, to, requester)
	}
}

// CreateRequesterFollowUpKeeping opens a follow-up of a Closed ticket on behalf of its
// REQUESTER (#349): the account holder who reported it (actor.UserID set), or
// the guest whose link reached it (actor.UserID nil, Role RoleUser). Staff and
// admin use CreateFollowUp.
//
// The principle: it must not produce a ticket the requester could not have
// created directly. So it copies only what a requester may set on creation —
// subject, description, category, the type for an account holder (never for a
// guest), and who they are — and takes every staff-controlled field from the
// defaults a normal create gives: medium priority, no item, unassigned, a
// fresh SLA clock. open applies the role's own creation rules that this
// package cannot know (the category, and the type, must still be active, as for
// a normal create); its refusal is an ErrValidation, before a tracking number
// is taken.
//
// Limits: only the requester of that ticket (ErrForbidden otherwise), only from
// a Closed ticket (ErrNotClosed), and ONE per closed ticket (ErrFollowUpExists;
// a follow-up staff opened counts), re-checked on the locked row in the
// transaction that creates the ticket and its link. Per-address rate limits are
// the caller's, as for a normal guest ticket.
//
// keep says whether the original's type and item are carried (#711: a
// requester's or a guest's follow-up keeps what they were allowed to see, so it
// lands where the original did; an item needs its type). The caller has already
// dropped a level the original holds that is archived now, and routes on what
// is kept. open then judges the classification as it will be filed, the item
// included.
func (s *Service) CreateRequesterFollowUpKeeping(
	ctx context.Context,
	originalID uuid.UUID,
	trackingPrefix string,
	channel SourceChannel,
	actor Actor,
	keep catalogue.Levels,
	open func(ctx context.Context, categoryID uuid.UUID, typeID, itemID *uuid.UUID) error,
	route ...Assignment,
) (Ticket, error) {
	if !actor.plainRequester() {
		return Ticket{}, ErrForbidden
	}
	orig, err := s.store.GetByID(ctx, originalID)
	if err != nil {
		return Ticket{}, err
	}
	// Whose ticket it is, decided here and not by the caller: an account
	// holder's own, or the one a guest's link names (a ticket with a guest
	// address and no account behind it).
	if actor.UserID != nil {
		if orig.ReporterUserID == nil || *orig.ReporterUserID != *actor.UserID {
			return Ticket{}, ErrForbidden
		}
	} else if orig.ReporterUserID != nil || orig.GuestEmail == nil || *orig.GuestEmail == "" {
		return Ticket{}, ErrForbidden
	}
	if orig.StatusID != s.sys.closedID {
		return Ticket{}, fmt.Errorf("%w: a follow-up is created from a closed ticket", ErrNotClosed)
	}
	// Before the tracking number is taken. The locked re-check in create is
	// the one that holds against a concurrent request.
	if err := s.refuseSecondFollowUp(ctx, s.store, orig.ID); err != nil {
		return Ticket{}, err
	}
	in := CreateInput{
		Subject:     orig.Subject,
		Description: orig.Description,
		// The format travels with the text: a follow-up of an old plain
		// ticket must not start rendering as Markdown.
		DescriptionFormat: orig.DescriptionFormat,
		// A follow-up is a new ticket and records its own entry point, not
		// the original's: the person who clicks "follow up" is the one who
		// opened this ticket, by whatever route they used.
		SourceChannel:  channel,
		CategoryID:     orig.CategoryID,
		Priority:       PriorityMedium,
		ReporterUserID: orig.ReporterUserID,
		GuestEmail:     orig.GuestEmail,
		GuestName:      orig.GuestName,
		GuestPhone:     orig.GuestPhone,
		TrackingPrefix: trackingPrefix,
		AutoAssign:     route,
	}
	if keep.Types {
		in.TypeID = orig.TypeID
		if keep.Items {
			in.ItemID = orig.ItemID
		}
	}
	if open != nil {
		if err := open(ctx, in.CategoryID, in.TypeID, in.ItemID); err != nil {
			// Only a refusal is the caller's: a failure to look is ours, and is
			// not told to them as "your request is invalid".
			if errors.Is(err, ErrLookupFailed) {
				return Ticket{}, err
			}
			return Ticket{}, fmt.Errorf("%s: %w", err.Error(), ErrValidation)
		}
	}
	t, err := s.create(ctx, in, actor, &orig)
	if err != nil {
		return Ticket{}, err
	}
	s.carryValues(ctx, orig, t, true)
	return t, nil
}

// refuseSecondFollowUp is ErrFollowUpExists when the closed ticket already has
// a follow-up: a parent_child link out of it that the follow-up action wrote
// (TicketLink.FollowUp, #625). A parent_child link someone made by hand is not
// one and does not use up the requester's one follow-up. Links that existed
// before the marker was added were backfilled only where both tickets belong to
// one requester (the same account or guest address, which every real follow-up
// is), so a real follow-up from before still counts.
func (s *Service) refuseSecondFollowUp(ctx context.Context, st Store, closedID uuid.UUID) error {
	links, err := st.ListLinks(ctx, closedID)
	if err != nil {
		return err
	}
	for _, l := range links {
		if l.SourceTicketID == closedID && l.LinkType == LinkParentChild && l.FollowUp {
			return ErrFollowUpExists
		}
	}
	return nil
}

// FollowUpOf is the follow-up of a closed ticket: the newest ticket the
// follow-up action opened from it that the viewer may open, or nil when there
// is none. It is what the ticket page and the guest page ask so they stop
// offering a follow-up that would be refused. A parent_child link made by hand
// is not a follow-up.
//
// canSee is the caller's view rule for the target, because only the caller
// knows who is asking. The marker does not guarantee the target is the
// viewer's: the migration backfills only links between one requester's
// tickets, but a row written another way would otherwise name somebody else's
// ticket by id and tracking number. A target the viewer cannot open is
// skipped, and none left reads as no follow-up.
func (s *Service) FollowUpOf(ctx context.Context, closedID uuid.UUID, canSee func(Ticket) (bool, error)) (*FollowUpRef, error) {
	links, err := s.store.ListLinks(ctx, closedID)
	if err != nil {
		return nil, err
	}
	var newest *Ticket
	for _, l := range links {
		if l.SourceTicketID != closedID || l.LinkType != LinkParentChild || !l.FollowUp {
			continue
		}
		t, err := s.store.GetByID(ctx, l.TargetTicketID)
		if err != nil {
			return nil, err
		}
		if ok, err := canSee(t); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		if newest == nil || t.CreatedAt.After(newest.CreatedAt) {
			newest = &t
		}
	}
	if newest == nil {
		return nil, nil
	}
	return &FollowUpRef{ID: newest.ID, TrackingNumber: newest.TrackingNumber}, nil
}

// CheckFreeText refuses what Postgres refuses in a text column, and nothing
// else: NUL and invalid UTF-8. Either was a 500 (and, on a create, a tracking
// number already taken, so a gap in the sequence); it is a 400 before anything
// is written. Every other character, tabs, newlines, ESC and the rest, was
// accepted and stored as given in 1.2, and a follow-up copies a stored subject
// and description into a create, so refusing any of them would make a ticket
// that holds one impossible to follow up.
func CheckFreeText(field, v string) error {
	if !utf8.ValidString(v) {
		return fmt.Errorf("%s: is not valid UTF-8: %w", field, ErrValidation)
	}
	if strings.ContainsRune(v, 0) {
		return fmt.Errorf("%s: must not contain a NUL character: %w", field, ErrValidation)
	}
	return nil
}

// checkCreateText is CheckFreeText over a create's free-text fields.
func checkCreateText(in CreateInput) error {
	for _, f := range []struct{ name, v string }{
		{"subject", in.Subject},
		{"description", in.Description},
		{"guest_name", in.GuestName},
		{"guest_phone", in.GuestPhone},
	} {
		if err := CheckFreeText(f.name, f.v); err != nil {
			return err
		}
	}
	return nil
}

// checkCreateInput is every check of a create's own fields that needs no store
// and does not depend on who the ticket is for. An empty priority is allowed:
// create gives it the default.
//
// A follow-up may have no description: it copies its original's, which may be
// from before 1.3.0, when one was not required.
func checkCreateInput(in CreateInput, followUp bool) error {
	if err := checkCreateText(in); err != nil {
		return err
	}
	if _, err := ParseTextFormat(string(in.DescriptionFormat)); err != nil {
		return fmt.Errorf("description: %w", err)
	}
	if !in.SourceChannel.Valid() {
		return ErrInvalidSourceChannel
	}
	if strings.TrimSpace(in.Subject) == "" {
		return fmt.Errorf("subject is required: %w", ErrValidation)
	}
	if len(in.Subject) > MaxSubjectLength {
		return fmt.Errorf("subject must be at most %d bytes: %w", MaxSubjectLength, ErrValidation)
	}
	if !followUp && strings.TrimSpace(in.Description) == "" {
		return fmt.Errorf("description is required: %w", ErrValidation)
	}
	if len(in.Description) > MaxDescriptionLength {
		return fmt.Errorf("description must be at most %d bytes: %w", MaxDescriptionLength, ErrValidation)
	}
	if in.Priority != "" && !in.Priority.Valid() {
		// Refused here, not by the CHECK constraint: that fails after NextSeq has
		// taken a tracking number.
		return fmt.Errorf("priority must be one of critical, high, medium, low: %w", ErrValidation)
	}
	return nil
}

// checkPhoneHasFiler refuses ChannelPhone without FiledBy: "phone" means a
// member of staff took the call and filed for the caller, so a ticket with no
// filer cannot be one. Only create can ask: ValidateCreate runs before the
// caller has resolved who the ticket is for, and FiledBy is set by that step.
func checkPhoneHasFiler(in CreateInput) error {
	if in.SourceChannel == ChannelPhone && in.FiledBy == nil {
		return fmt.Errorf("%w: phone is for staff filing on someone's behalf", ErrValidation)
	}
	return nil
}

// ValidateCreate refuses what create would refuse for the ticket's own fields
// and classification (subject, lengths, priority, category, type, item,
// archived picks), without writing anything and without looking at who the
// ticket is for.
//
// It exists so a caller that resolves the requester can do it AFTER these
// checks: filing for a typed address answers differently for an address with
// an account and one without, and if that came before a refusal the address
// does not affect, a bad category would tell the caller which addresses have
// accounts, for free (#290, "no enumeration surface").
func (s *Service) ValidateCreate(ctx context.Context, in CreateInput) error {
	if err := checkCreateInput(in, false); err != nil {
		return err
	}
	return s.validateClassification(ctx, in, nil)
}

// validateClassification is the category, type and item part of create's
// checks, shared with ValidateCreate.
func (s *Service) validateClassification(ctx context.Context, in CreateInput, followUpOf *Ticket) error {
	// The door's own words first (the ones the REST handler used to write
	// before anything else was looked at).
	if in.Door && followUpOf == nil {
		if err := s.doorPick(ctx, in); err != nil {
			return err
		}
	}
	// The category, checked for the same reason as everything else here:
	// after this point a tracking number has been taken, and an id the
	// foreign key refuses costs a 500 and a permanent gap in the sequence.
	// Only a reporting user's category was checked, and that check asks
	// whether it is OPEN to them — not whether it exists at all, which is
	// what staff and MCP needed.
	if ok, err := s.store.CategoryExists(ctx, in.CategoryID); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("%w: category_id is not a category on this help desk", ErrValidation)
	}

	// And the rest of the classification: that the type belongs to the
	// category, and the item to the type.
	//
	// Verified before this existed: five refused creates advanced the
	// sequence by five. The REST handler checked type-against-category and
	// MCP checked nothing, and nobody checked the item — there is no
	// composite key for item-to-type, so a ticket could carry a type and an
	// item that do not go together and then be routed on that pairing.
	if ok, err := s.store.CTIIsCoherent(ctx, in.CategoryID, in.TypeID, in.ItemID); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf(
			"%w: type_id and item_id must belong to the category and to each other", ErrValidation)
	}

	// Nobody newly picks an archived node (#421). A follow-up is exempt: it
	// copies the closed ticket's classification, which may have been retired
	// since, and that is not a new pick. A requester's follow-up is held to
	// the active-only rule by its own caller (see CreateRequesterFollowUpKeeping).
	if followUpOf == nil {
		if err := s.refuseArchivedPick(ctx, in.CategoryID, in.TypeID, in.ItemID, nil); err != nil {
			return err
		}
	}
	return nil
}

// ValidateClassification is the part of ValidateCreate that judges what the
// ticket is about: the text checks, then the category, type and item, in the
// words the caller's door uses. The create door calls it before it looks at the
// custom fields, so a refusal of the classification never depends on, or tells
// of, what fields a node holds (an archived category with a required field is
// refused as archived, not as "field X is required").
func (s *Service) ValidateClassification(ctx context.Context, in CreateInput) error {
	if err := checkCreateText(in); err != nil {
		return err
	}
	return s.validateClassification(ctx, in, nil)
}

// doorPick is the classification as the create door has always worded it: a type
// has to belong to its category, for every caller; and a requester is held to
// what their form offers, an active category and an active type, which staff
// meet instead as the archived check that follows (in the service's words).
// The item is judged by the checks every create makes.
func (s *Service) doorPick(ctx context.Context, in CreateInput) error {
	cat := in.CategoryID
	if in.Requester {
		closedCategory := refusedInput("category_id is not an active category")
		if ok, err := s.store.CategoryExists(ctx, cat); err != nil {
			return err
		} else if !ok {
			return closedCategory
		}
		if level, err := s.store.ArchivedCTINode(ctx, &cat, nil, nil); err != nil {
			return err
		} else if level != "" {
			return closedCategory
		}
	}
	if in.TypeID == nil {
		return nil
	}
	if ok, err := s.store.CTIIsCoherent(ctx, cat, in.TypeID, nil); err != nil {
		return err
	} else if !ok {
		return refusedInput("type_id does not belong to category_id")
	}
	if in.Requester {
		if level, err := s.store.ArchivedCTINode(ctx, nil, in.TypeID, nil); err != nil {
			return err
		} else if level != "" {
			return refusedInput("type_id is not an active type")
		}
	}
	return nil
}

// create is the one path that opens a ticket. actor is who did it, for the
// status history, the audit entry and the event: the reporter for an ordinary
// create (Create passes them), the member of staff for a follow-up. followUpOf
// is the closed ticket a follow-up continues, or nil.
func (s *Service) create(ctx context.Context, in CreateInput, actor Actor, followUpOf *Ticket) (Ticket, error) {
	if err := s.checkCreate(ctx, &in, actor, followUpOf); err != nil {
		return Ticket{}, err
	}

	now := time.Now()
	filedFor := s.filedForAddress(ctx, in)
	t := Ticket{
		ID: uuid.New(),
		// TrackingNumber is taken inside the transaction, after the checks
		// that can still refuse the request.
		Subject:           strings.TrimSpace(in.Subject),
		Description:       in.Description,
		DescriptionFormat: in.DescriptionFormat,
		SourceChannel:     in.SourceChannel,
		CategoryID:        in.CategoryID,
		TypeID:            in.TypeID,
		ItemID:            in.ItemID,
		Priority:          in.Priority,
		StatusID:          s.sys.newID,
		ReporterUserID:    in.ReporterUserID,
		GuestEmail:        in.GuestEmail,
		GuestName:         in.GuestName,
		GuestPhone:        in.GuestPhone,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	// The copies are the filer's, on the side the filer is. Their actor carries
	// the role that side reads (a requester's copies are requester adds). The
	// requester side is the default: only a staff filer opts into the staff side.
	ccStaff := in.CCStaff
	ccActor := Actor{UserID: actor.UserID, Role: user.RoleUser}
	if ccStaff {
		ccActor.Role = user.RoleStaff
	}
	ccDays := &copyDays{s: s}
	// The copies this create wrote, announced on the ticket.created event (B1).
	var ccAdded []uuid.UUID

	// The ticket, its opening status-history row and its audit entry commit
	// together or not at all.
	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		// An earlier attempt that the transaction retried did not commit.
		if err := ccDays.refund(ctx); err != nil {
			return err
		}
		ccAdded = nil
		// The Idempotency-Key is the first write: a key that is already taken
		// refuses the create before it plans a copy, draws a tracking number or
		// takes a lock, and a create that does not commit takes the key with it.
		if err := claim(ctx, st, in.Claim, t.ID, nil); err != nil {
			return err
		}
		// A requester's follow-up is decided again on the locked original: it
		// is still Closed, and no follow-up appeared since the check before the
		// tracking number was taken (two clicks, two requests).
		if followUpOf != nil && actor.plainRequester() {
			locked, err := st.GetByIDForUpdate(ctx, followUpOf.ID)
			if err != nil {
				return err
			}
			if locked.StatusID != s.sys.closedID {
				return fmt.Errorf("%w: a follow-up is created from a closed ticket", ErrNotClosed)
			}
			if err := s.refuseSecondFollowUp(ctx, st, followUpOf.ID); err != nil {
				return err
			}
		}
		// The copies are decided before the number is drawn, so a refused copy
		// costs no tracking number. Their day units are taken with the plan and
		// given back if this attempt does not commit.
		var plans []ccPlan
		if len(in.CCs) > 0 {
			ps, err := s.planCopies(ctx, st, t, in.CCs, in.CCCanReply, ccActor, ccStaff, ccDays)
			if err != nil {
				// A refused address names its field as a create does: "cc[n]".
				var fe *CCFieldError
				if errors.As(err, &fe) {
					fe.Field = fmt.Sprintf("cc[%d]", fe.Index)
				}
				return err
			}
			plans = ps
		}
		// The number is drawn here, after the locked check, so a request that
		// loses a race for a requester's one follow-up never takes one (#625),
		// and again on every attempt, because a retried transaction runs this
		// body from the top and t outlives the attempt that rolled back.
		// A number is still lost to a rollback after this point, and to a
		// retry: that is what a sequence is.
		seq, err := st.NextSeq(ctx)
		if err != nil {
			return fmt.Errorf("getting ticket sequence: %w", err)
		}
		t.TrackingNumber = GenerateTrackingNumber(in.TrackingPrefix, now.Year(), seq)
		// Routing (#506): the first candidate the assignment accepts. A
		// candidate refused as unassignable (a departed colleague still on the
		// round-robin list) is skipped for the next, as the handler did when
		// routing was a second write after the create. Any other error is the
		// database's, which has aborted this transaction anyway.
		// t is captured, so a retry starts from what the rolled-back attempt
		// left in it: routed to a colleague who has since gone, the retry
		// would find nobody and keep the old assignee.
		t.AssigneeUserID, t.AssigneeGroupID = nil, nil
		unrouted := ticketMap(t)
		unrouted["assignee_user_id"], unrouted["assignee_group_id"] = nil, nil
		routed, err := firstAssignable(ctx, st, in.AutoAssign)
		if err != nil {
			return err
		}
		if routed != nil {
			t.AssigneeUserID, t.AssigneeGroupID = routed.UserID, routed.GroupID
		}
		if err := st.Create(ctx, t); err != nil {
			return fmt.Errorf("creating ticket: %w", err)
		}
		if err := st.CreateStatusHistoryEntry(ctx, statusHistoryEntry(t.ID, nil, s.sys.newID, actor)); err != nil {
			return fmt.Errorf("recording opening status: %w", err)
		}
		after := ticketMap(t)
		if followUpOf != nil {
			after["follow_up_of"] = followUpOf.ID
		}
		if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, "created", nil, after)); err != nil {
			return fmt.Errorf("auditing ticket creation: %w", err)
		}
		// The copies commit with the ticket: one transaction, one change.
		if len(plans) > 0 {
			_, added, err := s.writeCopies(ctx, st, au, t, plans, ccActor, ccStaff)
			if err != nil {
				return err
			}
			ccAdded = added
		}
		// Routing is the system's act, as it was when it was a second write:
		// its own audit entry, with no person behind it.
		if routed != nil {
			routedTo := ticketMap(t)
			routedTo["assignee_user_id"], routedTo["assignee_group_id"] = idString(routed.UserID), idString(routed.GroupID)
			if err := au.Create(ctx, auditEntry(nil, "ticket", t.ID, "assigned", unrouted, routedTo)); err != nil {
				return fmt.Errorf("auditing routing: %w", err)
			}
		}
		// The link back, in the same transaction: a follow-up that exists
		// without its link is a ticket nobody can trace to the one it
		// continues. The closed ticket itself is not written.
		if followUpOf != nil {
			link := TicketLink{SourceTicketID: followUpOf.ID, TargetTicketID: t.ID, LinkType: LinkParentChild, FollowUp: true}
			if err := st.CreateLink(ctx, link); err != nil {
				return fmt.Errorf("linking follow-up to the closed ticket: %w", err)
			}
			if err := auditLink(ctx, au, actor, AuditActionLinked, link); err != nil {
				return err
			}
		}
		// The SLA record is part of the ticket: no ticket exists without the
		// record its policy gives it (#1163).
		if s.sla != nil {
			if err := s.sla.AttachPolicy(ctx, st, t); err != nil {
				return fmt.Errorf("attaching SLA policy: %w", err)
			}
		}
		raiseCreated(ctx, st, ch, t, actor, now, filedFor, followUpOf, ccAdded, routed)
		return nil
	}); err != nil {
		// An unknown commit outcome keeps the days spent (fail closed).
		if errors.Is(err, ErrCommitUnknown) {
			return Ticket{}, err
		}
		if rerr := ccDays.refund(ctx); rerr != nil {
			return Ticket{}, errors.Join(err, rerr)
		}
		return Ticket{}, err
	}

	return t, nil
}

// checkCreate refuses a create before anything is written, and puts in the form
// that is stored: the guest address normalised, the priority defaulted.
func (s *Service) checkCreate(ctx context.Context, in *CreateInput, actor Actor, followUpOf *Ticket) error {
	if err := checkCreateInput(*in, followUpOf != nil); err != nil {
		return err
	}
	if err := checkPhoneHasFiler(*in); err != nil {
		return err
	}
	if in.ReporterUserID == nil && (in.GuestEmail == nil || *in.GuestEmail == "") {
		return fmt.Errorf("reporter user or guest email is required: %w", ErrValidation)
	}
	if len(in.CCs) > 0 && actor.UserID == nil {
		// A guest or a script has no account to charge the copy budgets to.
		return ErrForbidden
	}
	// A guest address is a stored recipient, so it goes through the same gate
	// as an account's address. Nothing checked it before: any string was
	// accepted, written to the row, and handed to the mailer — including one
	// carrying a display name, which is chosen text delivered in a header of a
	// message sent from this server's domain.
	//
	// Not for a follow-up that copies the address its ticket already holds: that
	// one was not typed now, and a ticket stored before addresses had to be
	// ASCII must still be followed up.
	copiedFromTicket := followUpOf != nil && followUpOf.GuestEmail != nil &&
		in.GuestEmail != nil && *in.GuestEmail == *followUpOf.GuestEmail
	if in.GuestEmail != nil && *in.GuestEmail != "" && !copiedFromTicket {
		normalised, err := user.ValidateEmail(*in.GuestEmail)
		if err != nil {
			return fmt.Errorf("guest email: %s: %w", err, ErrValidation)
		}
		in.GuestEmail = &normalised
	}
	// Priority is optional, and this is the only place that gives the default.
	if in.Priority == "" {
		in.Priority = PriorityMedium
	}

	if err := s.validateClassification(ctx, *in, followUpOf); err != nil {
		return err
	}

	// A supplied reporter, checked for the same reason the priority above is:
	// everything after this takes a tracking number first, so an id the
	// foreign key refuses costs a 500 and a permanent gap in the sequence.
	// MCP's create_ticket takes a reporter_user_id from the caller, which is
	// how an unknown one gets here.
	if in.ReporterUserID != nil {
		ok, err := s.store.UserExists(ctx, *in.ReporterUserID)
		if err != nil {
			return err
		}
		if !ok {
			// A follow-up copies its reporter from the closed ticket, so an
			// account that has since been deleted is not a mistake in what the
			// caller sent. It is its own answer (#625): restore the account or
			// open a new ticket.
			if followUpOf != nil {
				return ErrReporterDeleted
			}
			return fmt.Errorf("%w: reporter_user_id is not a user on this help desk", ErrValidation)
		}
	}
	return nil
}

// firstAssignable is routing (#506): the first candidate the assignment accepts,
// or nil. A candidate refused as unassignable is skipped for the next.
func firstAssignable(ctx context.Context, st Store, candidates []Assignment) (*Assignment, error) {
	var routed *Assignment
	for i := range candidates {
		c := candidates[i]
		err := checkAssignable(ctx, st, nil, c.UserID, c.GroupID)
		if errors.Is(err, ErrValidation) {
			continue
		}
		if err != nil {
			return nil, err
		}
		routed = &c
		break
	}
	return routed, nil
}

// raiseCreated announces a create on ch, inside its transaction: ticket.created,
// then ticket.assigned when routing picked someone, and ticket.linked on the
// original for a follow-up.
func raiseCreated(ctx context.Context, st Store, ch *notification.Changes, t Ticket, actor Actor, now time.Time,
	filedFor string, followUpOf *Ticket, ccAdded []uuid.UUID, routed *Assignment) {
	// A guest's first link. Created at send time, not here (#164): see
	// hasGuestRecipient.
	guestLink := hasGuestRecipient(t)

	// Re-read what was written, and announce that rather than the struct we
	// asked the database to store.
	//
	// The two values the notification email is allowed to carry — the
	// tracking number and the guest's address — come from this row and from
	// nowhere else. Built in memory they are request text that happens to
	// have been written down; read back they are the record.
	//
	// There is deliberately no fallback to the in-memory copy. Falling back
	// would put the request copy back in the email on the one path where
	// the read failed, which is the whole thing this avoids — and it would
	// do it invisibly. A read failure costs the notification, not the
	// ticket. (A statement that fails in Postgres has aborted this
	// transaction and surfaces at the next one; a row that is simply not
	// there lands here.)
	var emailTracking, emailRecipient string
	if stored, err := st.GetByID(ctx, t.ID); err == nil {
		emailTracking = string(stored.TrackingNumber)
		emailRecipient = guestRecipient(stored)
		if emailRecipient == "" {
			emailRecipient = filedFor
		}
	}

	// The payload is what makes this email reachable at all. It shipped with
	// none, and eventToEmail returns ok=false without a recipient — so the
	// "Your ticket has been received" mail has never been sent to anyone. For
	// a guest that mail is the only place the tracking number appears, so a
	// guest ticket was unreachable by the person who filed it.
	createdPayload := map[string]any{
		"TrackingNumber": string(t.TrackingNumber),
		"Subject":        t.Subject,
		"Priority":       string(t.Priority),
	}
	if t.GuestEmail != nil && *t.GuestEmail != "" {
		createdPayload["guest_email"] = *t.GuestEmail
	}
	created := raiseOn(t, actor, now)
	created.TrackingNumber = emailTracking
	created.Kinds = []notification.EventType{notification.EventTicketCreated}
	created.Payload = createdPayload
	created.Recipient = emailRecipient
	created.GuestLink = guestLink
	created.FollowUp = followUpOf != nil
	// The copies ride on the create's own event: one transaction, one event
	// (design §2.5). The requester is told when someone else filed for them.
	created.CCAdded = ccAdded
	if len(ccAdded) > 0 {
		created.CCNotifyRequester, created.CCRequesterGuest = requesterCopyNotice(t, actor)
	}
	ch.Raise(created)
	if routed != nil {
		assigned := raiseOn(t, actor, now)
		assigned.Kinds = []notification.EventType{notification.EventTicketAssigned}
		// Routing picked the assignee, not the creator: staff mail must not
		// treat it as the creator's own action.
		assigned.RoutedAssignment = true
		assigned.Changes = append(optIDChange("assignee_user_id", nil, routed.UserID),
			optIDChange("assignee_group_id", nil, routed.GroupID)...)
		ch.Raise(assigned)
	}
	// Announced like any other link (AddLink), for whoever follows
	// ticket.linked: the original is the source, the follow-up its child.
	// Its own event, on the original: one event per ticket.
	if followUpOf != nil {
		linked := raiseOn(*followUpOf, actor, now)
		linked.Kinds = []notification.EventType{notification.EventTicketLinked}
		linked.Payload = map[string]any{"target_id": t.ID, "link_type": LinkParentChild}
		ch.Raise(linked)
	}
}

// filedForAddress is the address of the account somebody else has filed a
// ticket for (#444), who is told with the ordinary "we have received your
// ticket" mail. Empty for everyone else: a requester or a member of staff who
// filed their own ticket (CreateInput.FiledBy nil, or themselves) is not mailed
// about it, as before, and a guest's mail is addressed from the stored ticket.
// Empty too when the address cannot be had (no lookup wired, an account that
// cannot be read, a service account): the ticket is filed, only the mail is lost.
func (s *Service) filedForAddress(ctx context.Context, in CreateInput) string {
	if in.FiledBy == nil || in.ReporterUserID == nil || *in.FiledBy == *in.ReporterUserID || s.userEmail == nil {
		return ""
	}
	email, err := s.userEmail(ctx, *in.ReporterUserID)
	if err != nil {
		return ""
	}
	return email
}
