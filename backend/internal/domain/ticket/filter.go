package ticket

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Visibility says which tickets a listing may return. It is the actor's
// authority expressed as data, resolved once by the caller that knows the
// actor's role and the instance's scope setting, so the store does not need
// either.
type Visibility int

const (
	// VisibilityScoped is the DESIGN.md staff scope: tickets the actor
	// reported, is assigned, their groups are assigned, or that fall in a
	// Category/Type their groups cover.
	VisibilityScoped Visibility = iota
	// VisibilityReporter restricts a listing to tickets the actor reported.
	VisibilityReporter
	// VisibilityAll applies no visibility restriction.
	VisibilityAll
)

// Queue narrows a listing to a work queue. It is set by the handler from the
// `scope` parameter and the caller's role, never parsed from a request, and it
// is ANDed with every other criterion. The zero value is every visible ticket,
// which is what callers that predate it (MCP) already get.
type Queue int

const (
	QueueAny Queue = iota
	// QueueMine is tickets assigned to ActorID or to a group ActorID is in.
	QueueMine
	// QueueUnassigned is tickets with neither an assignee nor a group.
	QueueUnassigned
	// QueueAssignedToMe is tickets whose assignee user is ActorID (#676).
	QueueAssignedToMe
	// QueueMyGroups is tickets whose assignee group is one of ActorID's
	// groups, whoever personally holds them (#676).
	QueueMyGroups
)

// Relation is the `relation` parameter: which of a requester's tickets a
// listing takes (the picker, design 2.8). mine is the tickets they reported; cc
// is the tickets they are linked to as a copy recipient; all is both. The zero
// value is mine.
type Relation string

const (
	RelationMine Relation = "mine"
	RelationCC   Relation = "cc"
	RelationAll  Relation = "all"
)

func (r Relation) valid() bool { return r == RelationMine || r == RelationCC || r == RelationAll }

// HeldBy says who personally holds a ticket, relative to the caller: the
// `held_by` filter (#676). It tests only the assignee user, so it needs no
// account id and a page can send it without knowing its own. "" is not
// filtered.
type HeldBy string

const (
	// HeldNobody is no assignee user.
	HeldNobody HeldBy = "nobody"
	// HeldMe is the caller as assignee user.
	HeldMe HeldBy = "me"
	// HeldOthers is an assignee user who is not the caller.
	HeldOthers HeldBy = "others"
)

func (h HeldBy) valid() bool { return h == HeldNobody || h == HeldMe || h == HeldOthers }

// SLAState is the SLA filter: the buckets the ticket list's indicator shows
// in red and amber. A ticket that is neither is simply not matched.
type SLAState string

const (
	SLABreached SLAState = "breached"
	SLAAtRisk   SLAState = "at_risk"
)

func (s SLAState) valid() bool { return s == SLABreached || s == SLAAtRisk }

// SortKey is a column of the ticket list. Every column the list shows can be
// sorted, and only those.
//
// What each one orders by (the store implements exactly this):
//
//	number    tracking_number, as text. The year and the zero-padded sequence
//	          make that the creation order within a prefix.
//	subject   lower(subject).
//	status    the status's sort_order (the order administrators arranged them
//	          in), then its name.
//	priority  critical, high, medium, low. Ascending is most urgent first.
//	sla       urgency: breached, then at risk, then everything else (on track,
//	          no SLA, tracking off). Ascending is most urgent first.
//	created   created_at.
//	updated   updated_at.
//
// Every sort ends with created_at DESC, id, so that equal rows keep a stable
// order across pages.
type SortKey string

const (
	SortNumber   SortKey = "number"
	SortSubject  SortKey = "subject"
	SortStatus   SortKey = "status"
	SortPriority SortKey = "priority"
	SortSLA      SortKey = "sla"
	SortCreated  SortKey = "created"
	SortUpdated  SortKey = "updated"

	// SortRelevance is what a text search sorts by until a column is chosen.
	// It is never accepted from a request: ResolvedSort produces it, and
	// removing the sort parameter is how a caller gets back to it.
	SortRelevance SortKey = "relevance"
)

// SortOrder is the direction of a sort.
type SortOrder string

const (
	OrderAsc  SortOrder = "asc"
	OrderDesc SortOrder = "desc"
)

type sortColumn struct {
	key          SortKey
	ticketKey    string
	defaultOrder SortOrder
	requesterOK  bool
}

// sortColumns is the one list of sortable columns. ticketKey is the Ticket JSON
// key the order reveals, and requesterOK says whether a requester may sort on
// it: ordering by a field a requester is never sent would show them its order.
// A test holds requesterOK to the requester allowed list.
var sortColumns = []sortColumn{
	{SortNumber, "tracking_number", OrderAsc, true},
	{SortSubject, "subject", OrderAsc, true},
	{SortStatus, "status_id", OrderAsc, true},
	{SortPriority, "priority", OrderAsc, true},
	{SortSLA, "pending_since", OrderAsc, false}, // the SLA is null for a requester; pending_since is what it derives from
	{SortCreated, "created_at", OrderDesc, true},
	{SortUpdated, "updated_at", OrderDesc, false},
}

// Filter is the optional criteria a ticket listing may narrow by, and the
// order it comes back in. A nil pointer or empty slice means "not filtered by
// this", which is why they are not zero values: uuid.Nil and "" are
// indistinguishable from absent.
//
// Different criteria are ANDed. The values of one repeatable criterion are
// ORed. Everything is ANDed with Visibility and Queue, so a filter can only
// narrow what the caller may already see.
//
// Request parameters are parsed by ParseListFilter and checked against the
// caller by AllowedForViewer. The fields marked "server" are never parsed from a
// request.
type Filter struct {
	ActorID    uuid.UUID  // server
	Visibility Visibility // server
	Queue      Queue      // server

	// IncludeInternal says whether a reply search may match internal notes.
	// server: the list door sets it from the viewer (Viewer.IsStaff), and the
	// dashboard does the same. It is never a request parameter.
	IncludeInternal bool

	// Deprecated: use StatusIDs. Read alongside it (AllStatusIDs) until the
	// callers that set it move, then removed in a separate commit.
	StatusID *uuid.UUID
	// Deprecated: use Priorities. See StatusID.
	Priority       *Priority
	CategoryID     *uuid.UUID // `category_id`; also matches every type and item under it
	AssigneeUserID *uuid.UUID // `assignee_user_id`

	// Query is `q`: a ticket number prefix or text. Trimmed.
	Query string
	// SearchReplies is `search_replies`: with Query, a ticket also matches
	// when one reply contains every word. No effect without Query.
	SearchReplies bool

	ReporterID *uuid.UUID // `reporter_id`: the tickets one account reported
	// Requester is `requester`: free text, 2 to 254 characters trimmed,
	// matched anywhere in the reporting account's name or email and the
	// ticket's guest name and email. Needs the requester_search:read scope on
	// a machine credential.
	Requester string

	// Date ranges, RFC 3339. After is inclusive and Before is exclusive.
	CreatedAfter, CreatedBefore *time.Time
	UpdatedAfter, UpdatedBefore *time.Time

	Priorities      []Priority      // `priority`, repeatable
	TypeID          *uuid.UUID      // `type_id`
	ItemID          *uuid.UUID      // `item_id`
	AssigneeGroupID *uuid.UUID      // `assignee_group_id`
	StatusIDs       []uuid.UUID     // `status_id`, repeatable
	SourceChannels  []SourceChannel // `source_channel`, repeatable
	SLA             SLAState        // `sla`; "" is not filtered
	HeldBy          HeldBy          // `held_by`; "" is not filtered

	// Relation is `relation`: requesters only, and a machine credential may send
	// only mine. "" is not filtered, which for a requester is mine. Staff get a
	// 400 for any value (AllowedForViewer).
	Relation Relation
	// Copies is how far the caller's copy rows reach (viewer.CopyReach). server:
	// the zero value takes no copies, and relation then answers the caller's own
	// tickets whatever it says.
	Copies viewer.CopyReach

	// AwaitingReply is `awaiting_reply=true` (#675): the ticket is not
	// Resolved or Closed and the newest public message is the requester's
	// side, so it waits for the help desk. Staff and administrators only: the
	// clause reads the current role of the newest public reply's author, which
	// a requester is never sent.
	AwaitingReply bool

	// ReopenedAfter keeps tickets whose last_reopened_at is at or after it.
	// server: the dashboard's "recently reopened" window; never a parameter.
	ReopenedAfter *time.Time

	// ExcludeClosed is `include_closed=false` and no `status_id`: leave out
	// the Closed system status. It is a bool that defaults to false so that
	// the zero Filter includes closed tickets, as every listing always has.
	// The store resolves the status by its kind; the parser does not know ids.
	ExcludeClosed bool

	// Sort is `sort` and Order is `order`. Empty means "default": see
	// ResolvedSort.
	Sort  SortKey
	Order SortOrder

	Limit  int // server
	Offset int // server
}

// AllStatusIDs is StatusIDs plus the deprecated StatusID, never nil: the SQL
// guard is cardinality(), and an absent filter is an empty slice.
func (f Filter) AllStatusIDs() []uuid.UUID {
	out := append([]uuid.UUID{}, f.StatusIDs...)
	if f.StatusID != nil && !slices.Contains(out, *f.StatusID) {
		out = append(out, *f.StatusID)
	}
	return out
}

// AllPriorities is Priorities plus the deprecated Priority, never nil.
func (f Filter) AllPriorities() []Priority {
	out := append([]Priority{}, f.Priorities...)
	if f.Priority != nil && !slices.Contains(out, *f.Priority) {
		out = append(out, *f.Priority)
	}
	return out
}

// ResolvedSort is the sort to apply, with defaults filled in:
//
//   - no sort, no text search: created, newest first (what every listing has
//     always done);
//   - no sort, text search: relevance, best match first. This is the only
//     time relevance applies. Choosing any column replaces it: the text still
//     narrows the results but no longer orders them;
//   - a sort without an order: that column's natural order (dates newest
//     first, everything else first-to-last or most urgent first);
//   - an order without a sort is ignored.
func (f Filter) ResolvedSort() (SortKey, SortOrder) {
	if f.Sort == "" {
		if strings.TrimSpace(f.Query) != "" {
			return SortRelevance, OrderDesc
		}
		return SortCreated, OrderDesc
	}
	for _, c := range sortColumns {
		if c.key == f.Sort {
			if f.Order != "" {
				return c.key, f.Order
			}
			return c.key, c.defaultOrder
		}
	}
	return f.Sort, f.Order // not reachable for a filter that came from ParseListFilter
}

// FilterErrorKind says which answer a refused request gets.
type FilterErrorKind int

const (
	// FilterInvalid: 400 bad_request.
	FilterInvalid FilterErrorKind = iota + 1
	// FilterForbidden: 403 forbidden.
	FilterForbidden
	// FilterMissingScope: 403 insufficient_scope.
	FilterMissingScope
	// FilterSessionRequired: 403 session_required. A machine credential asked
	// for something only a signed-in session may do.
	FilterSessionRequired
)

// FilterError is a refused listing request. Its text is the wording the API
// answers with, so REST and MCP say the same thing.
type FilterError struct {
	Kind FilterErrorKind
	Msg  string
}

func (e *FilterError) Error() string { return e.Msg }

// Is makes a FilterInvalid an ErrValidation, which MCP already reports.
func (e *FilterError) Is(target error) bool {
	return target == ErrValidation && e.Kind == FilterInvalid
}

func invalid(format string, args ...any) *FilterError {
	return &FilterError{Kind: FilterInvalid, Msg: fmt.Sprintf(format, args...)}
}

// MaxRepeated is the most values one repeatable key may carry. Exported so a
// caller that has the values in hand before it reaches the parser (MCP) can
// refuse a long list without doing any work per value.
const MaxRepeated = 20

// loneLetter says whether q holds one letter and nothing else to search for.
// It is not searched (owner, #1163): it starts a word in nearly every ticket.
// Punctuation and spaces do not count. A digit does (it is part of a ticket
// number), and so does a mark, so a syllable such as "का" is searched.
func loneLetter(q string) bool {
	var first rune
	n := 0
	for _, r := range q {
		if unicode.In(r, unicode.L, unicode.M, unicode.N) {
			first, n = r, n+1
		}
	}
	return n == 1 && unicode.IsLetter(first)
}

// ParseListFilter reads the filter and sort parameters of GET /tickets. It does
// no authorisation (see AllowedForViewer) and sets none of the server fields.
//
// An empty value is the same as an absent one. A key sent twice where one value
// is expected uses the first. Unknown parameters, `include_internal` among
// them, are ignored. The `scope`, `limit` and `offset` parameters belong to the
// handler and are not read here.
func ParseListFilter(q url.Values) (Filter, error) {
	var (
		f   Filter
		err error
	)
	f.Query = strings.TrimSpace(q.Get("q"))
	if CheckFreeText("q", f.Query) != nil {
		return Filter{}, invalid("q must be valid UTF-8 with no NUL character")
	}
	if loneLetter(f.Query) {
		return Filter{}, invalid("q must be more than a single letter")
	}

	if f.SearchReplies, err = parseBool(q, "search_replies", false); err != nil {
		return Filter{}, err
	}
	includeClosed, err := parseBool(q, "include_closed", true)
	if err != nil {
		return Filter{}, err
	}
	if f.AwaitingReply, err = parseBool(q, "awaiting_reply", false); err != nil {
		return Filter{}, err
	}

	for _, p := range []struct {
		key string
		dst **uuid.UUID
	}{
		{"reporter_id", &f.ReporterID},
		{"category_id", &f.CategoryID},
		{"type_id", &f.TypeID},
		{"item_id", &f.ItemID},
		{"assignee_user_id", &f.AssigneeUserID},
		{"assignee_group_id", &f.AssigneeGroupID},
	} {
		if *p.dst, err = parseUUID(q.Get(p.key), p.key); err != nil {
			return Filter{}, err
		}
	}

	for _, p := range []struct {
		key string
		dst **time.Time
	}{
		{"created_after", &f.CreatedAfter},
		{"created_before", &f.CreatedBefore},
		{"updated_after", &f.UpdatedAfter},
		{"updated_before", &f.UpdatedBefore},
	} {
		if *p.dst, err = parseInstant(q.Get(p.key), p.key); err != nil {
			return Filter{}, err
		}
	}
	if !rangeOK(f.CreatedAfter, f.CreatedBefore) {
		return Filter{}, invalid("created_after must be before created_before")
	}
	if !rangeOK(f.UpdatedAfter, f.UpdatedBefore) {
		return Filter{}, invalid("updated_after must be before updated_before")
	}

	if f.StatusIDs, err = parseRepeated(q, "status_id", func(s string) (uuid.UUID, bool) {
		id, err := uuid.Parse(s)
		return id, err == nil
	}); err != nil {
		return Filter{}, err
	}
	if f.Priorities, err = parseRepeated(q, "priority", func(s string) (Priority, bool) {
		return Priority(s), Priority(s).Valid()
	}); err != nil {
		return Filter{}, err
	}
	if f.SourceChannels, err = parseRepeated(q, "source_channel", func(s string) (SourceChannel, bool) {
		return SourceChannel(s), SourceChannel(s).Valid()
	}); err != nil {
		return Filter{}, err
	}

	if s := SLAState(q.Get("sla")); s != "" {
		if !s.valid() {
			return Filter{}, invalid("invalid sla")
		}
		f.SLA = s
	}

	if r := Relation(q.Get("relation")); r != "" {
		if !r.valid() {
			return Filter{}, invalid("invalid relation")
		}
		f.Relation = r
	}

	if h := HeldBy(q.Get("held_by")); h != "" {
		if !h.valid() {
			return Filter{}, invalid("invalid held_by")
		}
		f.HeldBy = h
	}

	// An explicit status wins over the toggle: asking for Closed by name and
	// being told it is excluded would be absurd.
	f.ExcludeClosed = !includeClosed && len(f.StatusIDs) == 0

	if r := strings.TrimSpace(q.Get("requester")); r != "" {
		if CheckFreeText("requester", r) != nil {
			return Filter{}, invalid("requester must be valid UTF-8 with no NUL character")
		}
		if n := utf8.RuneCountInString(r); n < 2 || n > 254 {
			return Filter{}, invalid("requester must be 2 to 254 characters")
		}
		f.Requester = r
	}

	if s := SortKey(q.Get("sort")); s != "" {
		if !knownSort(s) {
			return Filter{}, invalid("invalid sort")
		}
		f.Sort = s
	}
	// Checked even without a sort, so a typo is not silently ignored.
	if o := SortOrder(q.Get("order")); o != "" {
		if o != OrderAsc && o != OrderDesc {
			return Filter{}, invalid("invalid order")
		}
		f.Order = o
	}
	return f, nil
}

func knownSort(s SortKey) bool {
	return slices.ContainsFunc(sortColumns, func(c sortColumn) bool { return c.key == s })
}

func parseBool(q url.Values, key string, def bool) (bool, error) {
	switch q.Get(key) {
	case "":
		return def, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, invalid("invalid %s", key)
}

func parseUUID(v, key string) (*uuid.UUID, error) {
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, invalid("invalid %s", key)
	}
	return &id, nil
}

func parseInstant(v, key string) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, invalid("invalid %s", key)
	}
	return &t, nil
}

// rangeOK reports whether a range is open at either end or runs forward.
func rangeOK(after, before *time.Time) bool {
	return after == nil || before == nil || after.Before(*before)
}

// parseRepeated reads a repeatable key. Empty values are skipped and do not
// count toward the limit. It returns nil, not an empty slice, when absent.
func parseRepeated[T any](q url.Values, key string, conv func(string) (T, bool)) ([]T, error) {
	var out []T
	for _, raw := range q[key] {
		if raw == "" {
			continue
		}
		if len(out) == MaxRepeated {
			return nil, invalid("too many %s values (max %d)", key, MaxRepeated)
		}
		v, ok := conv(raw)
		if !ok {
			return nil, invalid("invalid %s", key)
		}
		out = append(out, v)
	}
	return out, nil
}

// requesterRules says, for each filter a request can set, which parameter it is,
// which Ticket JSON key it reads, and whether a requester may use it.
//
// A requester may filter only on what they are sent (requester_view.go). If
// they could filter on updated_at, narrowing the range step by step would read
// the minute staff last touched a ticket. requesterOK is therefore never true
// for a key off the allowed list (a test holds it to that), and may be false for
// one on it.
var requesterRules = []struct {
	field       string
	param       string
	ticketKey   string
	requesterOK bool
	set         func(Filter) bool
}{
	{"ReporterID", "reporter_id", "reporter_user_id", false, func(f Filter) bool { return f.ReporterID != nil }},
	{"Requester", "requester", "reporter_user_id", false, func(f Filter) bool { return f.Requester != "" }},
	{"CreatedAfter", "created_after", "created_at", true, func(f Filter) bool { return f.CreatedAfter != nil }},
	{"CreatedBefore", "created_before", "created_at", true, func(f Filter) bool { return f.CreatedBefore != nil }},
	{"UpdatedAfter", "updated_after", "updated_at", false, func(f Filter) bool { return f.UpdatedAfter != nil }},
	{"UpdatedBefore", "updated_before", "updated_at", false, func(f Filter) bool { return f.UpdatedBefore != nil }},
	{"Priorities", "priority", "priority", true, func(f Filter) bool { return len(f.Priorities) > 0 }},
	{"CategoryID", "category_id", "category_id", true, func(f Filter) bool { return f.CategoryID != nil }},
	{"TypeID", "type_id", "type_id", true, func(f Filter) bool { return f.TypeID != nil }},
	{"ItemID", "item_id", "item_id", true, func(f Filter) bool { return f.ItemID != nil }},
	{"AssigneeUserID", "assignee_user_id", "assignee_user_id", false, func(f Filter) bool { return f.AssigneeUserID != nil }},
	{"AssigneeGroupID", "assignee_group_id", "assignee_group_id", false, func(f Filter) bool { return f.AssigneeGroupID != nil }},
	{"StatusIDs", "status_id", "status_id", true, func(f Filter) bool { return len(f.StatusIDs) > 0 }},
	{"ExcludeClosed", "include_closed", "status_id", true, func(f Filter) bool { return f.ExcludeClosed }},
	{"SourceChannels", "source_channel", "source_channel", false, func(f Filter) bool { return len(f.SourceChannels) > 0 }},
	{"SLA", "sla", "pending_since", false, func(f Filter) bool { return f.SLA != "" }}, // the SLA is null for a requester; pending_since is what it derives from
	{"HeldBy", "held_by", "assignee_user_id", false, func(f Filter) bool { return f.HeldBy != "" }},
	// The clause reads the current role of the newest public reply's author, a
	// fact a requester is never sent. reply_author_role is not a key of the
	// ticket object, so no requester allowed list can hold it.
	{"AwaitingReply", "awaiting_reply", "reply_author_role", false, func(f Filter) bool { return f.AwaitingReply }},
}

// TakesReported says whether a listing takes the tickets the caller reported.
// With copies reaching, relation=cc takes only the copied ones; everything else
// (absent, mine, all, or no reach) takes the reported ones.
func (f Filter) TakesReported() bool {
	return f.Copies == viewer.CopyReachNone || f.Relation != RelationCC
}

// TakesCopied says whether a listing takes the tickets the caller is linked to
// as a copy recipient: only when they reach, and only for cc and all. Which of
// them a guest's tickets are among is the store's question (Copies.Reaches).
func (f Filter) TakesCopied() bool {
	return f.Copies != viewer.CopyReachNone && (f.Relation == RelationCC || f.Relation == RelationAll)
}

// AllowedForViewer checks the filter against who is asking. It is the one check
// REST's GET /tickets, MCP's list_tickets and the dashboard make, so the three
// refuse the same filters in the same words.
//
// A staff member or an administrator may use every filter, and none is narrowed
// by what they may see of the catalogue, except that `requester` (free text
// over every ticket a credential can see maps names and addresses to tickets in
// bulk) needs a browser session, or an API key or OAuth client that holds
// requester_search:read: 403 insufficient_scope.
//
// Anybody else (a requester, a guest, nobody) may use only the filters and
// sorts marked requesterOK: 403 forbidden, "<param> is not available to
// requesters". The levels of the classification they may see
// (catalogue.VisibleLevels, #711) are the viewer's: a requester who cannot see
// Items may not filter on an item, nor on a type where Types is not visible,
// with the same 403.
//
// An unknown sort or order is a FilterInvalid for every viewer: MCP builds a
// Filter from a map and may not have gone through ParseListFilter, so this
// fails closed on what the parser would have refused. It comes first so the
// answer is the same for everyone.
func (f Filter) AllowedForViewer(v viewer.Viewer) error {
	if f.Sort != "" && !knownSort(f.Sort) {
		return invalid("invalid sort")
	}
	if f.Order != "" && f.Order != OrderAsc && f.Order != OrderDesc {
		return invalid("invalid order")
	}
	if v.IsStaff() {
		if f.Relation != "" {
			return invalid("relation applies to requesters only")
		}
		if f.Requester != "" && !canSearchRequesters(v) {
			return &FilterError{Kind: FilterMissingScope, Msg: "this credential does not carry the requester_search:read scope"}
		}
		return nil
	}
	if v.Machine && (f.Relation == RelationCC || f.Relation == RelationAll) {
		return &FilterError{Kind: FilterSessionRequired, Msg: "relation=" + string(f.Relation) + " needs a signed-in session"}
	}
	for _, r := range requesterRules {
		if r.set(f) && !r.requesterOK {
			return &FilterError{Kind: FilterForbidden, Msg: r.param + " is not available to requesters"}
		}
	}
	for _, c := range sortColumns {
		if c.key == f.Sort && !c.requesterOK {
			return &FilterError{Kind: FilterForbidden, Msg: "sort by " + string(c.key) + " is not available to requesters"}
		}
	}
	if f.TypeID != nil && !v.Levels.Types {
		return &FilterError{Kind: FilterForbidden, Msg: "type_id is not available to this account"}
	}
	if f.ItemID != nil && !(v.Levels.Types && v.Levels.Items) {
		return &FilterError{Kind: FilterForbidden, Msg: "item_id is not available to this account"}
	}
	return nil
}

// canSearchRequesters is whether the viewer may send the free-text `requester`
// filter: always for a person at their browser, and for an API key or OAuth
// client only with requester_search:read. The scope is checked here, on the
// parameter, because the route is the same GET /tickets that tickets:read opens:
// no router middleware can express it.
func canSearchRequesters(v viewer.Viewer) bool {
	return !v.Machine || auth.Allows(v.Scopes, auth.Scope{Resource: auth.ResourceRequesterSearch, Action: auth.ActionRead})
}

// Listing is what the list door answers: the page, what the reply search could
// not do, the excerpt of the reply each ticket matched through (only when the
// reply arm ran and the page is not empty), and the filter the page was chosen
// by, which a surface reads the reply-search flag from.
type Listing struct {
	ListResult
	Matches map[uuid.UUID]ReplyMatch
	Filter  Filter
}

// ListDoor is the list door as a surface takes it: the query string (REST's, or
// MCP's arguments written as one), the viewer, and the scope the surface reads
// an absent `scope` as. server.Server.ListTickets is the one implementation.
type ListDoor func(ctx context.Context, v viewer.Viewer, q url.Values, def Scope) (Listing, error)
