package ticket

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Actor is the identity performing an operation. Both authenticated users and
// the system scheduler are actors; system actors have a nil UserID.
type Actor struct {
	UserID *uuid.UUID
	Role   user.Role
	// CCID is the copy row the actor reaches the ticket by, set only when a copy
	// recipient acts (ActorOf reads it from the viewer). A copy is on the
	// requester side whatever role its account holds (P2).
	CCID *uuid.UUID
	// CCTier is the tier of that copy row on the ticket. Zero is CCRead, so a
	// copy the tier was not given for is refused, never allowed.
	CCTier CCTier
	// ClientKey is the digest of the client a guest's own link request came
	// from (its address, or its /64 for IPv6), empty for everyone else
	// (WithClientAddress). A guest's copy adds are
	// also counted under it, so filing tickets from one address does not mint
	// a budget per ticket (WP-11b addendum 2).
	ClientKey string
}

// SystemActor is used by the auto-close scheduler and other system processes.
var SystemActor = Actor{UserID: nil, Role: user.RoleAdmin}

// systemStatuses caches the IDs of the three system statuses after they are
// loaded from the database at startup. This avoids hitting the DB on every
// status check.
type systemStatuses struct {
	newID      uuid.UUID
	resolvedID uuid.UUID
	closedID   uuid.UUID

	// full Status values, needed for CanTransitionStatus
	resolved Status
	closed   Status
}

// Service orchestrates all ticket lifecycle operations.
type Service struct {
	store      Store
	statuses   StatusStore
	dispatcher notification.Dispatcher
	auditStore audit.Store
	atomic     Atomic     // groups a composite operation's writes into one transaction
	sla        SLAService // may be nil when SLA is disabled

	// cached at startup
	sys *systemStatuses

	// closedReopenPolicy reads the closed_reopen_policy setting. A function,
	// not a value, and never cached: it is called when a force-reopen is
	// decided, after the ticket's row lock is taken, so a setting flipped
	// while the request was in flight is the one that applies. Nil reads as
	// off. The domain does not import the settings package; the server wires
	// this (see SetClosedReopenPolicy).
	closedReopenPolicy func(context.Context) string

	// slaEnabled reads the SLA feature toggle. A function, read inside the
	// priority change's transaction, like closedReopenPolicy. Nil reads as off.
	slaEnabled func(context.Context) bool

	// userEmail finds an account holder's address. A function because the
	// domain does not import the user package's store; the server wires it.
	// Nil means no account address can be found.
	userEmail func(context.Context, uuid.UUID) (string, error)

	// copyLevels is the catalogue a copy recipient sees, read as a requester's
	// (the copy is a requester on the ticket). Nil keeps the viewer's own levels.
	copyLevels func(context.Context, catalogue.Who) catalogue.Levels

	// copyValues carries a closed ticket's custom field values to its follow-up
	// (#625 item 8). A function because this package does not import
	// customfield; the server wires it. Nil copies nothing.
	copyValues FollowUpValueCopier

	// resolveGate refuses a person's move out of an open status into Resolved or
	// Closed while a custom field the ticket's place requires holds no value
	// (#603). A function because this package does not import customfield; the
	// server wires it. Nil gates nothing.
	resolveGate ResolveGate

	// cc is what adding and removing copy recipients reads and spends. Set by
	// SetCCDeps; the zero value means no limits and no lookups.
	cc CCDeps
}

// FollowUpValueCopier copies the custom field values of from to its follow-up to,
// after the follow-up has committed. requester says the follow-up was opened by
// the ticket's requester, who may carry only what the new-ticket form shows.
// It returns nothing: the follow-up is already committed, so a failure cannot
// undo it, and the implementation logs it at the boundary.
type FollowUpValueCopier func(ctx context.Context, from, to Ticket, requester bool)

// ResolveGate is asked, before the status changes, whether the ticket may be
// resolved: it returns nil, or the refusal the caller is given as it is (a 400 that
// names the fields). It is given the ticket as stored, to find its place by.
type ResolveGate func(ctx context.Context, t Ticket) error

// SetResolveGate wires the gate. Called once at start-up, before the service
// takes requests.
func (s *Service) SetResolveGate(g ResolveGate) { s.resolveGate = g }

// SetFollowUpValueCopier wires the copy. Called once at start-up, before the
// service takes requests.
func (s *Service) SetFollowUpValueCopier(f FollowUpValueCopier) { s.copyValues = f }

// SetUserEmailLookup wires the lookup ReplyRecipient uses for tickets filed by
// an account. Called once at start-up, before the service takes requests.
func (s *Service) SetUserEmailLookup(find func(context.Context, uuid.UUID) (string, error)) {
	s.userEmail = find
}

// ReplyRecipient is the address a public reply on t is mailed to: the guest's
// address, else the reporting account's. Empty means the requester cannot be
// emailed (no address on record, or the account is gone or unreadable), and the
// caller then sends the reply without mail rather than rejecting it.
//
// One rule for every door that accepts a reply. The REST handler had it inline
// and MCP passed "", so a reply an AI agent wrote never reached the customer
// (#442). A staff member or administrator is not mailed a copy of their own
// reply, even on a ticket they filed (Erik's decision; REST used to mail them).
// An ordinary requester replying on their own ticket still is: the copy is
// their receipt, and nothing about that changed.
func (s *Service) ReplyRecipient(ctx context.Context, t Ticket, author Actor) string {
	if t.GuestEmail != nil {
		return *t.GuestEmail
	}
	authorIsRequester := author.UserID != nil && t.ReporterUserID != nil && *author.UserID == *t.ReporterUserID
	if authorIsRequester && !author.RequesterSide(t) {
		return ""
	}
	if t.ReporterUserID != nil && s.userEmail != nil {
		if email, err := s.userEmail(ctx, *t.ReporterUserID); err == nil {
			return email
		}
	}
	return ""
}

// SetCopyLevels wires the catalogue a copy recipient sees: the requester's, not
// the staff member's own. Called once at start-up, before the service takes
// requests.
func (s *Service) SetCopyLevels(levels func(context.Context, catalogue.Who) catalogue.Levels) {
	s.copyLevels = levels
}

// SetClosedReopenPolicy wires the source of the closed_reopen_policy setting
// (#349). Called once at start-up, before the service takes requests; without
// it Closed is terminal for every role, which is the default setting.
func (s *Service) SetClosedReopenPolicy(read func(context.Context) string) {
	s.closedReopenPolicy = read
}

// SetSLAEnabled wires the source of the SLA feature toggle for the priority
// re-match (#443b). Called once at start-up, before the service takes requests;
// without it a priority change never touches the SLA. Like AttachPolicy, a
// re-match creates records, so it is gated on the toggle; writing facts onto an
// existing record (RecordFirstResponse, RecordResolved) is not.
func (s *Service) SetSLAEnabled(read func(context.Context) bool) {
	s.slaEnabled = read
}

// forceReopenGate is asked by every route that would move a ticket OUT of
// Closed, on the row it has locked. It returns the policy in force and nil when
// the actor may, or the refusal. Read here, never earlier: see
// closedReopenPolicy.
func (s *Service) forceReopenGate(ctx context.Context, actor Actor) (string, error) {
	policy := ReopenPolicyOff
	if s.closedReopenPolicy != nil {
		policy = s.closedReopenPolicy(ctx)
	}
	if !CanForceReopen(policy, actor.Role) {
		return policy, reopenRefusal(policy)
	}
	return policy, nil
}

// forcedAudit adds to an audit entry's "after" what makes a force-reopen
// distinguishable from an ordinary change: that it left Closed, and the policy
// that allowed it.
func forcedAudit(after map[string]any, policy string) map[string]any {
	after["forced_reopen"] = true
	after["closed_reopen_policy"] = policy
	return after
}

// SLAService is the narrow interface the ticket service needs from the SLA
// layer. RecordFirstResponse and RecordResolved take the full ticket, not
// just its id: the SLA layer freezes elapsed-toward-target as of this exact
// moment (see sla.Service.RecordFirstResponse), which needs CreatedAt,
// SLAPausedSeconds and PendingSince as they stood right now — not whatever
// they read back on a second trip to the store, by which time a pause
// interval could have opened or closed.
type SLAService interface {
	AttachPolicy(ctx context.Context, t Ticket) error
	RecordFirstResponse(ctx context.Context, t Ticket, at time.Time) error
	RecordResolved(ctx context.Context, t Ticket, at time.Time) error
}

// NewService constructs a Service. Call LoadSystemStatuses before use.
func NewService(
	store Store,
	statuses StatusStore,
	dispatcher notification.Dispatcher,
	auditStore audit.Store,
	atomic Atomic, // required: composite writes must be one transaction
	sla SLAService, // nil when SLA feature is disabled
) *Service {
	return &Service{
		store:      store,
		statuses:   statuses,
		dispatcher: dispatcher,
		auditStore: auditStore,
		atomic:     atomic,
		sla:        sla,
	}
}

// LoadSystemStatuses loads the three system status IDs from the database and
// caches them. Must be called once after startup before any other method.
func (s *Service) LoadSystemStatuses(ctx context.Context) error {
	newSt, err := s.statuses.GetStatusByName(ctx, StatusNameNew)
	if err != nil {
		return fmt.Errorf("loading New status: %w", err)
	}
	resolvedSt, err := s.statuses.GetStatusByName(ctx, StatusNameResolved)
	if err != nil {
		return fmt.Errorf("loading Resolved status: %w", err)
	}
	closedSt, err := s.statuses.GetStatusByName(ctx, StatusNameClosed)
	if err != nil {
		return fmt.Errorf("loading Closed status: %w", err)
	}
	s.sys = &systemStatuses{
		newID:      newSt.ID,
		resolvedID: resolvedSt.ID,
		closedID:   closedSt.ID,
		resolved:   resolvedSt,
		closed:     closedSt,
	}
	return nil
}

// MaxSubjectLength and MaxDescriptionLength bound the two fields that feed
// tickets.search_vector (see migration 000014). Postgres's tsvector has a
// hard ~1 MB limit ("string is too long for tsvector"); both caps keep any
// realistic combination of subject+description far under that regardless of
// multi-byte UTF-8 expansion, while remaining far larger than any legitimate
// ticket needs (a one-line summary, and a detailed multi-paragraph report).
const (
	MaxSubjectLength     = 500
	MaxDescriptionLength = 50_000
	// MaxReplyLength is the same limit for a reply or note (#443). Counted the
	// same way, in bytes of the stored text. A reply had no cap, and a megabyte
	// of text is a burden on every page that shows it, whatever the page does.
	MaxReplyLength = MaxDescriptionLength
)

// IsClosed reports whether t is in the Closed system status. For a caller that
// must answer differently before it has touched anything (the guest follow-up
// route refuses an open ticket with the generic 404 ahead of every other check).
func (s *Service) IsClosed(t Ticket) bool { return t.StatusID == s.sys.closedID }

// slaWriteTimeout bounds an SLA write that no longer ends with the request, so a
// hung database cannot hold it for ever.
const slaWriteTimeout = 10 * time.Second

// recordSLA runs an SLA write that follows a committed change. It does not end
// with the request: the change stands whether or not the client is still there,
// and a write lost to a hang-up leaves a ticket with no SLA, or one that reports
// a breach it never had. Its failure is not the caller's: the SLA service that
// cmd/server wires logs it.
func (s *Service) recordSLA(ctx context.Context, write func(context.Context) error) {
	if s.sla == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), slaWriteTimeout)
	defer cancel()
	_ = write(ctx)
}

// recordResolvedAfterStatus is what every door into Resolved or Closed does for
// the SLA once its change has committed. now is that change's own time.
//
// It is one function for all of them: recording this only in Resolve() meant a
// ticket resolved by PATCHing status_id, or by MCP update_ticket_status,
// left sla_records.resolved_at NULL — and the breach evaluator reads NULL
// as "never resolved", so an on-time resolution became a permanent false
// breach. After the commit: a record stamped for a change that then rolled back
// would be worse than a missing one.
//
// The same for every door into Closed (#220): a ticket moved straight to Closed
// without ever resolving would otherwise carry a NULL sla_records.resolved_at
// forever, and an elapsed time that never stops growing. RecordResolved no-ops
// when a resolution is already recorded, so this is a no-op on the ordinary
// Resolved-then-Closed path.
//
// Non-fatal: SLA bookkeeping must not fail the status change it describes.
// Discarded here rather than logged because domain code does not log —
// cmd/server wraps the SLA service so the boundary reports these, which is
// where a failure can actually be seen.
//
// #234, #227: resolutionInstant, not a bare now. A genuine re-resolve (#225)
// preserves t.ResolvedAt at its ORIGINAL instant (applyStatusTimestamps never
// moves it forward), but RecordResolved's own no-op guard only fires once
// sla_records already has a resolution — if an earlier call was dropped this is
// the repair path, and it must stamp the real original instant, not this later
// call's now, which can manufacture a false breach on a ticket that was
// actually resolved on time.
func (s *Service) recordResolvedAfterStatus(ctx context.Context, t Ticket, now time.Time) {
	if s.isFinished(t.StatusID) {
		s.recordSLA(ctx, func(ctx context.Context) error { return s.sla.RecordResolved(ctx, t, resolutionInstant(t, now)) })
	}
}

// ticketAuditCap bounds a single ticket's feed. A ticket's lifecycle produces
// a handful of entries; this is a safety net against an unbounded query, not
// a limit anyone is expected to hit. The admin-wide audit view (#129) needs
// real pagination; one ticket does not.
const ticketAuditCap = 500

// GetByID returns the ticket with the given ID.
func (s *Service) GetByID(ctx context.Context, id uuid.UUID) (Ticket, error) {
	return s.store.GetByID(ctx, id)
}

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func idOrNil(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return *id
}

// CanonicalIdentifier is the one spelling of what a caller used to name a
// ticket: a UUID in its canonical lower-case form, or a tracking number trimmed
// and upper-cased. It is what a not-found answer says, so the answer for a
// ticket the caller may not see can be the same words as for one that is not
// there.
func CanonicalIdentifier(ident string) string {
	ident = strings.TrimSpace(ident)
	if uid, err := uuid.Parse(ident); err == nil {
		return uid.String()
	}
	return strings.ToUpper(ident)
}

// ByIdentifier is the ticket a caller named, by UUID or by tracking number (in
// any case, with stray spaces). Every door that takes a ticket resolves it
// here. A miss is the store's not-found, and a fault is returned as it is.
//
// Service.Resolve resolves a ticket's status and is a different thing.
func (s *Service) ByIdentifier(ctx context.Context, ident string) (Ticket, error) {
	canon := CanonicalIdentifier(ident)
	if uid, err := uuid.Parse(canon); err == nil {
		return s.store.GetByID(ctx, uid)
	}
	return s.store.GetByTrackingNumber(ctx, TrackingNumber(canon))
}

// GetByTrackingNumber returns the ticket with the given tracking number.
func (s *Service) GetByTrackingNumber(ctx context.Context, tn TrackingNumber) (Ticket, error) {
	return s.store.GetByTrackingNumber(ctx, tn)
}

// ListReplies returns all replies for a ticket.
func (s *Service) ListReplies(ctx context.Context, ticketID uuid.UUID) ([]Reply, error) {
	return s.store.ListReplies(ctx, ticketID)
}

// PlacementNames is the names behind a ticket state's ids, for a Slack or Teams
// ticket.created message (see notification.Placement).
func (s *Service) PlacementNames(ctx context.Context, st notification.TicketState) (notification.Placement, error) {
	return s.store.PlacementNames(ctx, st)
}

// idString is an optional id as the audit entries hold it: its text, or nil.
func idString(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

// auditEntry builds an audit row. Callers write it through the transaction's
// audit store so it commits with the change it describes; it used to be written
// separately with its error discarded, which meant the trail could lose entries
// silently.
func auditEntry(actorID *uuid.UUID, entityType string, entityID uuid.UUID, action string, before, after map[string]any) audit.Entry {
	return audit.Entry{
		ID:         uuid.New(),
		ActorID:    actorID,
		EntityType: entityType,
		EntityID:   entityID,
		Action:     action,
		Before:     before,
		After:      after,
		CreatedAt:  time.Now(),
	}
}

// ticketMap produces a shallow map representation of a ticket for audit logs.
func ticketMap(t Ticket) map[string]any {
	return map[string]any{
		"id":        t.ID,
		"status_id": t.StatusID,
		"priority":  t.Priority,
		"subject":   t.Subject,
	}
}

// ErrValidation wraps input-validation failures, so callers — the HTTP
// handler — can map them to 400 rather than the 500 handleError falls back to
// for an error it does not recognise.
var ErrValidation = errors.New("validation failed")

// ErrLookupFailed marks an error from the open callback of a requester's
// follow-up that is a failure to look (the database did not answer), not a
// refusal of what was asked. Any other error the callback returns is a refusal
// and is wrapped as ErrValidation.
var ErrLookupFailed = errors.New("lookup failed")

// ListFiltered returns tickets matching a Filter. The caller is responsible
// for setting Filter.Visibility correctly — this does not re-derive the
// actor's authority, it applies what it is given.
func (s *Service) ListFiltered(ctx context.Context, f Filter) ([]Ticket, error) {
	return s.store.ListFiltered(ctx, f)
}

// ListFilteredWithMeta is ListFiltered for a caller that reports what the
// reply search could not do (GET /tickets).
func (s *Service) ListFilteredWithMeta(ctx context.Context, f Filter) (ListResult, error) {
	return s.store.ListFilteredWithMeta(ctx, f)
}

// CountFiltered is how many tickets ListFiltered would return for f. Like
// ListFiltered it applies the Filter it is given and does not re-derive the
// actor's authority.
func (s *Service) CountFiltered(ctx context.Context, f Filter) (int64, error) {
	return s.store.CountFiltered(ctx, f)
}

// VolumeByDay is Store.VolumeByDay: the tickets created and resolved on each of
// the 30 days ending today in tz, over what f lets its actor see. Like
// CountFiltered it applies the Filter it is given.
func (s *Service) VolumeByDay(ctx context.Context, f Filter, tz string, now time.Time) ([]DayVolume, error) {
	return s.store.VolumeByDay(ctx, f, tz, now)
}

// ReplyMatches is Store.ReplyMatches: the reply each ticket of a page matched
// through, read with the same Filter that listed them.
func (s *Service) ReplyMatches(ctx context.Context, f Filter, ticketIDs []uuid.UUID) (map[uuid.UUID]ReplyMatch, error) {
	return s.store.ReplyMatches(ctx, f, ticketIDs)
}
