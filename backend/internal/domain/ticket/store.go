package ticket

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Atomic runs a set of writes against stores bound to a single transaction,
// committing when fn returns nil and rolling back otherwise.
//
// The ticket service's composite operations each write to several tables —
// the ticket row, its status history, the audit log — and before this they were
// independent statements. A failure partway through left the database
// half-applied, and because the history and audit writes discarded their
// errors, invisibly so: the audit trail could lose entries with no trace.
//
// fn receives both stores because atomicity has to span them. An audit entry
// committed separately from the change it describes is not an audit trail.
//
// It receives the change's collector for the same reason (#506). What fn
// raises into it is announced by the implementation as part of the same
// commit: the production runner writes the outbox rows inside the transaction,
// so a rollback announces nothing and a commit cannot lose its announcement. A
// second, non-announcing way in was rejected; a producer would have had two
// ways in, and one of them would not announce.
//
// fn holds a database connection until it returns, so nothing it calls may wait
// for another from the same pool: read through the stores fn is given, or through
// a hook wired on connections of its own (server.TicketLookups).
type Atomic interface {
	InTx(ctx context.Context, fn func(Store, audit.Store, *notification.Changes) error) error
}

// ErrCommitUnknown is wrapped into the error an Atomic returns when its COMMIT
// failed after fn succeeded: the transaction may have gone through. A caller
// that gives back a reservation taken for the attempt must not do so then, since
// the change it reserved for may be on the server (fail closed).
var ErrCommitUnknown = errors.New("the commit outcome is unknown")

// Store is the persistence interface for tickets and their sub-resources.
// ResolvedCursor is a position in the order ListResolvedBefore returns rows in:
// resolved_at, then id. The zero value is before every row.
type ResolvedCursor struct {
	ResolvedAt time.Time
	ID         uuid.UUID
}

type Store interface {
	// Ticket CRUD
	Create(ctx context.Context, t Ticket) error
	GetByID(ctx context.Context, id uuid.UUID) (Ticket, error)

	// GetByIDForUpdate is GetByID holding a write lock until the transaction
	// ends. Lifecycle writes use it INSIDE their transaction so that the row
	// they mutate is the row they read: UpdateTicket overwrites every column,
	// so a copy read before the transaction is a lost update waiting for a
	// second writer.
	GetByIDForUpdate(ctx context.Context, id uuid.UUID) (Ticket, error)
	GetByTrackingNumber(ctx context.Context, tn TrackingNumber) (Ticket, error)
	Update(ctx context.Context, t Ticket) error
	UpdateCTI(ctx context.Context, id, categoryID uuid.UUID, typeID, itemID *uuid.UUID) error

	// UnassignForUser clears the assignee on every OPEN ticket held by a
	// user, and reports how many moved. Used when an account is deleted.
	UnassignForUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// IsAssignableUser and IsAssignableGroup are asked inside the assignment
	// transaction, so every caller gets the same answer and no caller has to
	// remember to ask.
	IsAssignableUser(ctx context.Context, userID uuid.UUID) (bool, error)
	// IsRequesterUser is asked inside the requester change's transaction (#857):
	// an account that may be a ticket's requester (LookupRequesterByID's rule),
	// locked until the transaction ends.
	IsRequesterUser(ctx context.Context, userID uuid.UUID) (bool, error)
	// UserExists checks a supplied reporter before a tracking number is
	// taken, so an unknown one cannot leave a hole in the numbering.
	UserExists(ctx context.Context, userID uuid.UUID) (bool, error)
	// CategoryExists, for the same reason: the foreign key only speaks at
	// the INSERT, after the tracking number has been taken.
	CategoryExists(ctx context.Context, categoryID uuid.UUID) (bool, error)
	// CTIIsCoherent checks the type belongs to the category and the item to
	// the type — the pairings the foreign keys only enforce at the INSERT,
	// which is after the tracking number has been taken.
	CTIIsCoherent(ctx context.Context, categoryID uuid.UUID, typeID, itemID *uuid.UUID) (bool, error)
	// PlacementNames reads the names behind a ticket state's classification and
	// holder, for a chat message: one statement, "" for a level that is not set
	// or whose row is gone.
	PlacementNames(ctx context.Context, st notification.TicketState) (notification.Placement, error)
	// ArchivedCTINode names the first archived level among the ids given
	// ("category", "type" or "item"), or "" when none is; a nil id is not
	// checked. It is how "nobody newly picks an archived node" is decided.
	ArchivedCTINode(ctx context.Context, categoryID, typeID, itemID *uuid.UUID) (string, error)
	IsAssignableGroup(ctx context.Context, groupID uuid.UUID) (bool, error)
	// ListResolvedBefore lists one page of the tickets resolved before the
	// given time: oldest first, ties by id, starting after the cursor. A page
	// shorter than limit is the last. resolvedStatusID must be the Resolved
	// status's id: without it, a row whose resolved_at predates the cutoff but
	// whose status has since moved on (or never was Resolved) would be listed
	// forever. See #191.
	ListResolvedBefore(ctx context.Context, before time.Time, resolvedStatusID uuid.UUID, after ResolvedCursor, limit int) ([]Ticket, error)

	// Guest access tokens.
	//
	// On Store rather than an interface of their own because rotation has to
	// happen in the same transaction as the change that caused it — a status
	// change that rolls back must not leave the customer holding a dead link.
	// InTx hands the caller a Store, so that is where these have to live.
	//
	// Only hashes cross this boundary. The raw token exists in one email.
	CreateGuestToken(ctx context.Context, id, ticketID uuid.UUID, hash string, expiresAt time.Time) error
	// LinkedCCFor is the copy row on a ticket that names the account userID, when
	// there is one and the account is live, enabled and not a service account.
	// Access reads it, and only after CanView has said no.
	LinkedCCFor(ctx context.Context, ticketID, userID uuid.UUID) (LinkedCC, bool, error)
	// Copy recipients (cc_service.go). On Store for the same reason as the
	// guest tokens: an add is one transaction with its audit entries.
	// InsertCC is the requester's add and changes nothing that exists;
	// UpsertCC is the staff add, monotone, and reports whether a flag went up.
	InsertCC(ctx context.Context, c CCRecord) (bool, error)
	UpsertCC(ctx context.Context, c CCRecord) (bool, error)
	ListCCs(ctx context.Context, ticketID uuid.UUID) ([]CCRecord, error)
	CountCCs(ctx context.Context, ticketID uuid.UUID) (int, error)
	DeleteCC(ctx context.Context, ticketID, ccID uuid.UUID) (bool, error)
	AddCCOptOut(ctx context.Context, ticketID uuid.UUID, email string) error
	IsCCOptedOut(ctx context.Context, ticketID uuid.UUID, email string) (bool, error)
	// ClearCCOptOut removes an address's opt-out on a ticket, reporting whether
	// one was there. A staff add does it.
	ClearCCOptOut(ctx context.Context, ticketID uuid.UUID, email string) (bool, error)
	// Conversion on proof (§2.3). CCAccount is a plain read of the account,
	// deleted or not, and takes no lock: a proof must not queue behind the
	// users row. EmailOnlyCCsForUpdate locks the copy rows for an address and
	// nothing else. LinkCC reports false when the row is no longer email-only.
	// RepointCCTokens moves a merged row's links to the surviving row, revoked.
	CCAccount(ctx context.Context, userID uuid.UUID) (user.User, bool, error)
	EmailOnlyCCsForUpdate(ctx context.Context, email string) ([]EmailOnlyCC, error)
	// LockCCRow locks one copy row for the rest of the transaction and reports
	// whether it is on the ticket and whether it names an account. IssueCCLink
	// uses it: a conversion locks only copy rows, so the ticket lock alone does
	// not order a send against it (review G5 r2, S1).
	LockCCRow(ctx context.Context, ticketID, ccID uuid.UUID) (found, linked bool, err error)
	LinkCC(ctx context.Context, ccID, userID uuid.UUID) (bool, error)
	RevokeCCTokens(ctx context.Context, ccID uuid.UUID) error
	RepointCCTokens(ctx context.Context, from, to uuid.UUID) error
	// GuestLinkByToken resolves a token to its ticket and to the copy row it
	// belongs to: the row is invalid for the guest's own link. A revoked or
	// expired token is ErrGuestTokenNotFound.
	GuestLinkByToken(ctx context.Context, hash string) (Ticket, uuid.NullUUID, error)
	// RevokedCCLinkByToken resolves a copy's own link once it is revoked and not
	// expired (POST /me/cc-link). Any other token is ErrCCLinkNotFound.
	RevokedCCLinkByToken(ctx context.Context, hash string) (CCLink, error)
	// CreateCCGuestToken stores the hash of a CC's own link; DeleteCCGuestTokens
	// rotates that one CC's link and nothing else.
	CreateCCGuestToken(ctx context.Context, id, ticketID, ccID uuid.UUID, hash string, expiresAt time.Time) error
	// before, when not zero, spares links made after it.
	DeleteCCGuestTokens(ctx context.Context, ccID uuid.UUID, before time.Time) error
	TouchGuestToken(ctx context.Context, hash string) error
	// DeleteExpiredGuestTokens removes every token past its expiry and reports
	// how many. Expired tokens already resolve to nothing; this only stops the
	// table growing.
	DeleteExpiredGuestTokens(ctx context.Context) (int64, error)
	DeleteGuestTokensForTicket(ctx context.Context, ticketID uuid.UUID, before time.Time) error
	// UpdateRequester writes who a ticket is for (#857): the four requester
	// columns and updated_at, and nothing else.
	UpdateRequester(ctx context.Context, id uuid.UUID, r Requester, at time.Time) error
	TicketIDByTrackingAndGuestEmail(ctx context.Context, tn TrackingNumber, email string) (uuid.UUID, error)

	// ListFiltered is the one listing: every filter, the visibility rule (for
	// staff, DESIGN.md's scope model: reported by them, assigned to them or one
	// of their groups, or within a Category/Type their groups cover) and the sort.
	//
	// It has to be a query rather than a filter over another listing, because
	// callers paginate: filtering a fetched page returns short pages and
	// silently skips rows.
	ListFiltered(ctx context.Context, f Filter) ([]Ticket, error)
	// ListFilteredWithMeta is ListFiltered plus what the query could not do
	// about reply text. ListFiltered is the same call without it.
	ListFilteredWithMeta(ctx context.Context, f Filter) (ListResult, error)
	// CountFiltered is how many tickets ListFiltered would return for f, without
	// a page: it ignores Sort, Limit and Offset and never searches replies. The
	// visibility rule is the list's, by the same SQL (#675).
	CountFiltered(ctx context.Context, f Filter) (int64, error)
	// VolumeByDay is how many tickets were created and how many resolved on
	// each of the 30 local days in tz ending with the one that contains now,
	// oldest first, every day present. Only f's visibility and actor are read:
	// it is the list's own visibility rule, by the same SQL (#675). A zone
	// Postgres does not know is ErrUnknownTimeZone.
	VolumeByDay(ctx context.Context, f Filter, tz string, now time.Time) ([]DayVolume, error)
	// ReplyMatches reads, for the tickets of one page of a ListFiltered result,
	// the reply each matched through: at most one per ticket, absent for a ticket
	// that did not match through a reply. It takes the same Filter, so
	// IncludeInternal governs both steps. Empty unless f.SearchReplies and the
	// query has searchable words.
	ReplyMatches(ctx context.Context, f Filter, ticketIDs []uuid.UUID) (map[uuid.UUID]ReplyMatch, error)

	// Next sequence value for tracking-number generation
	NextSeq(ctx context.Context) (int64, error)

	// Replies
	CreateReply(ctx context.Context, r Reply) error
	ListReplies(ctx context.Context, ticketID uuid.UUID) ([]Reply, error)
	// GetReplyByID reads one reply with what ListReplies carries beside it. A
	// reply that is not there is an error that wraps ErrNotFound.
	GetReplyByID(ctx context.Context, id uuid.UUID) (Reply, error)

	// ClaimIdempotencyKey writes the claim of an Idempotency-Key, with the ticket
	// (and, for a reply, the reply) the change makes. It is the first write of the
	// change's transaction. false: a row for (account, door, key) already exists
	// and nothing was written; the transaction is not aborted. A claim whose
	// conflicting row belongs to a transaction still running waits for it to end.
	ClaimIdempotencyKey(ctx context.Context, c IdempotencyClaim, ticketID uuid.UUID, replyID *uuid.UUID) (bool, error)
	// GetIdempotencyKey reads a claim, outside any transaction. It is not filtered
	// by age: a key is remembered at least IdempotencyKeyTTL.
	GetIdempotencyKey(ctx context.Context, userID uuid.UUID, scope, key string) (IdempotencyRecord, bool, error)
	// DeleteExpiredIdempotencyKeys removes the keys created before cutoff, in
	// batches, and reports how many.
	DeleteExpiredIdempotencyKeys(ctx context.Context, cutoff time.Time) (int64, error)

	// Attachments
	CreateAttachment(ctx context.Context, a Attachment) error
	GetAttachmentByID(ctx context.Context, id uuid.UUID) (Attachment, error)
	ListAttachments(ctx context.Context, ticketID uuid.UUID) ([]Attachment, error)
	// QuarantinedTicketIDs returns the subset of ticketIDs that hold at least one
	// attachment the scanner identified as malicious (virus_name is set).
	QuarantinedTicketIDs(ctx context.Context, ticketIDs []uuid.UUID) ([]uuid.UUID, error)
	// CountGuestAttachments counts only the files a guest uploaded (#445).
	CountGuestAttachments(ctx context.Context, ticketID uuid.UUID) (int, error)
	// AnyAttachmentExists reports whether the instance holds any attachment.
	AnyAttachmentExists(ctx context.Context) (bool, error)

	// Links
	CreateLink(ctx context.Context, link TicketLink) error
	// DeleteLink reports whether there was a link to delete, so removing one
	// that is not there is not announced as an unlink.
	DeleteLink(ctx context.Context, source, target uuid.UUID, lt LinkType) (bool, error)
	ListLinks(ctx context.Context, ticketID uuid.UUID) ([]TicketLink, error)

	// Followers (#441). On Store because following is audited, and the audit
	// entry must commit with the row it describes, which InTx hands out only
	// through a Store.
	//
	// AddFollower and RemoveFollower report whether they changed anything, so
	// a repeat is not audited twice.
	AddFollower(ctx context.Context, ticketID, userID uuid.UUID) (bool, error)
	RemoveFollower(ctx context.Context, ticketID, userID uuid.UUID) (bool, error)
	ListFollowers(ctx context.Context, ticketID uuid.UUID) ([]Follower, error)
	// ListMailableFollowerIDs: followers staff email can go to (active staff
	// or admin, never a service account). Whether they can still see the
	// ticket is the send-time check's question, not this one's.
	ListMailableFollowerIDs(ctx context.Context, ticketID uuid.UUID) ([]uuid.UUID, error)

	// Status history
	CreateStatusHistoryEntry(ctx context.Context, e StatusHistoryEntry) error
	ListStatusHistory(ctx context.Context, ticketID uuid.UUID) ([]StatusHistoryEntry, error)

	// The SLA record is written on this Store, in the ticket's own transaction:
	// when the ticket is created, first answered, resolved or closed (SLATx,
	// #1163), and when a priority change or a reopen re-matches it (#443b).
	// ticket.Atomic hands out only a Store and an audit.Store, and the sla
	// package imports ticket, not the other way round.
	SLATx

	// LatestSupersededSLARecord returns the record the ticket most recently
	// stopped having (the newest superseded_at). nil, nil means it never had
	// one. Read when a ticket with no current record gets one back, so the
	// clock resumes where the last one ran instead of at the ticket's creation.
	LatestSupersededSLARecord(ctx context.Context, ticketID uuid.UUID) (*SLARecordState, error)
	// SupersedeSLARecord marks a record as replaced, writing superseded_at and
	// nothing else. Called before StartSLARecord: a ticket has one current
	// record at most.
	SupersedeSLARecord(ctx context.Context, id uuid.UUID, at time.Time) error

	// StampSLACrossings is the SLA sweep's one write (#670): in one statement
	// it locks the current record recordID (FOR UPDATE; superseded_at IS NULL)
	// and sets each of the four stamp columns asked for in stamps, only where
	// that column is still NULL and its target is still outstanding, and says
	// which columns THIS statement set. Only a column it set may be announced;
	// a column already set, a met target, or an at-risk stamp for a target that
	// is breached (or breaches in this same statement) is left alone and
	// reported false.
	//
	// A record that is not current (a re-match superseded it, or it never
	// existed) is ErrSLARecordSuperseded and nothing is written.
	//
	// It lives on this Store, not the SLA store, because the sweep stamps and
	// raises its event in one ticket.Atomic transaction, which hands out only a
	// Store and an audit.Store.
	StampSLACrossings(ctx context.Context, recordID uuid.UUID, stamps SLAStampRequest) (SLAStamped, error)
}

// SLATx is the part of a ticket's transaction the SLA layer writes through. The
// sla package keeps everything about policies, elapsed time and targets; these
// only read and write the rows.
type SLATx interface {
	// MatchSLAPolicy returns the policy that governs a ticket with this
	// priority and category. nil, nil means none does.
	MatchSLAPolicy(ctx context.Context, p Priority, categoryID uuid.UUID) (*uuid.UUID, error)
	// SLAPolicyTargets returns a policy's two targets, in minutes.
	SLAPolicyTargets(ctx context.Context, policyID uuid.UUID) (responseMin, resolutionMin int, err error)
	// CurrentSLARecordForUpdate returns the ticket's current record, locked
	// until the transaction ends. nil, nil means the ticket has none.
	CurrentSLARecordForUpdate(ctx context.Context, ticketID uuid.UUID) (*SLARecordState, error)
	// StartSLARecord inserts a ticket's current record. A ticket has one.
	StartSLARecord(ctx context.Context, r SLARecordStart) error
	// SetSLAFirstResponse records the first response on record recordID, with
	// the elapsed time as of it, and stamps a response breach if it was late.
	// A value already there is kept. A record that is no longer current is
	// ErrSLARecordSuperseded.
	SetSLAFirstResponse(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, responseTargetSeconds int64) error
	// SetSLAResolvedAndFirstResponse does the same for the resolution, and for
	// the first response if there was none, in one statement (#233).
	SetSLAResolvedAndFirstResponse(ctx context.Context, recordID uuid.UUID, at time.Time, elapsedSeconds, resolutionTargetSeconds, responseTargetSeconds int64) error
}

// ErrSLARecordSuperseded reports that a write addressed an SLA record that is
// no longer the ticket's current one. sla.ErrRecordSuperseded is this same
// error: the sla package cannot be imported here, and one condition should not
// have two identities.
var ErrSLARecordSuperseded = errors.New("SLA record is no longer current")

// SLAStampRequest says which of a record's four stamp columns to set, and at
// what instant. The caller decided each from its own reading of the record; the
// statement still sets a column only while it is NULL and its target
// outstanding.
type SLAStampRequest struct {
	At                                                                 time.Time
	ResponseBreach, ResolutionBreach, ResponseAtRisk, ResolutionAtRisk bool
}

// SLAStamped says which stamp columns one StampSLACrossings statement newly
// set: NULL before, set after.
type SLAStamped struct {
	ResponseBreach, ResolutionBreach, ResponseAtRisk, ResolutionAtRisk bool
}

// StatusStore manages ticket statuses. Method names use a "Status" suffix to
// avoid collision with ticket.Store's Create/Update/Delete methods when a
// single concrete type implements both interfaces.
type StatusStore interface {
	GetStatusByName(ctx context.Context, name string) (Status, error)
	ListStatuses(ctx context.Context) ([]Status, error)
	CreateStatus(ctx context.Context, s Status) error
	UpdateStatus(ctx context.Context, s Status) error
	DeleteStatus(ctx context.Context, id uuid.UUID) error
	CountByStatus(ctx context.Context, id uuid.UUID) (int64, error)
	// CountStatusHistoryByStatus counts past transitions mentioning a status.
	// ticket_status_history has no ON DELETE action, so history alone can make
	// a status undeletable.
	CountStatusHistoryByStatus(ctx context.Context, id uuid.UUID) (int64, error)
	// The three grouped counts a caller's status list is made of, one statement
	// each, keyed by status id (a status nobody holds is absent). Which one is
	// asked is Service.StatusesWithCounts's decision.
	//
	// CountPerStatus counts every ticket; CountPerStatusForReporter those a user
	// reported; CountPerStatusForAssignee those assigned to a user or to a group
	// they belong to. The last is by ASSIGNMENT, not by what the user may see
	// (DESIGN, Statuses): the groups come from group membership, not from the
	// viewer's scope.
	CountPerStatus(ctx context.Context) (map[uuid.UUID]int64, error)
	CountPerStatusForReporter(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]int64, error)
	CountPerStatusForAssignee(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]int64, error)
}
