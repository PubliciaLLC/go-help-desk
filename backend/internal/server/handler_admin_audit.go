package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// adminAuditEntryView is one row of the admin-wide audit view. Shaped like
// ticketAuditEntryView plus the entity the per-ticket feed doesn't need to
// say (it's always the one ticket in the URL); the diff and redaction rules
// are identical — see handleListAdminAudit's own comment.
type adminAuditEntryView struct {
	ID          uuid.UUID      `json:"id"`
	EntityType  string         `json:"entity_type"`
	EntityID    uuid.UUID      `json:"entity_id"`
	Action      string         `json:"action"`
	ActorID     *uuid.UUID     `json:"actor_id"`
	ActorName   string         `json:"actor_name,omitempty"`
	ActorMasked bool           `json:"actor_masked,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	Before      map[string]any `json:"before,omitempty"`
	After       map[string]any `json:"after,omitempty"`
	// Names resolves the ids in Before/After to what they name now (#422),
	// keyed by the id as it appears there. An id with no entry no longer
	// resolves; show the id. Before/After keep the ids exactly as stored.
	Names map[string]auditName `json:"names,omitempty"`

	// Via is the door the entry came through and CredentialKind and
	// CredentialID the key or OAuth client that opened it (audit.Provenance).
	// All three are absent for an entry written before 1.3.0 or with no
	// provenance, and the last two for a session. CredentialID is the key's or
	// the client's row id, which the key lists show: this view sends it, the
	// per-ticket feed does not.
	Via            string     `json:"via,omitempty"`
	CredentialKind string     `json:"credential_kind,omitempty"`
	CredentialID   *uuid.UUID `json:"credential_id,omitempty"`
}

type adminAuditListResponse struct {
	Entries []adminAuditEntryView `json:"entries"`
	// Total is the number of entries matching the filter, up to audit.TotalCap
	// (see TotalCapped).
	Total int `json:"total"`
	// TotalCapped is true when more than audit.TotalCap entries match. Total is
	// then audit.TotalCap and means "at least this many": counting a table
	// nobody prunes exactly is a full scan per page view (#331), so the count
	// stops there. Always sent, false included, so a client does not have to
	// tell "not capped" from "an older server".
	TotalCapped bool `json:"total_capped"`
	// DetailsSearched is true when q was also looked for in the change details,
	// which happens only inside a date range of at most audit.DetailsSearchMaxDays.
	// False without q, and false when q was matched on the entity type, the action
	// and the actor alone; DetailsSkippedReason then says why. Both always sent,
	// for the reason TotalCapped is.
	DetailsSearched bool `json:"details_searched"`
	// DetailsSkippedReason is audit.DetailsSkippedNoRange when q was sent without
	// a date range, and absent otherwise. A range over audit.DetailsSearchMaxDays
	// with q is a 400 (date_range_too_long), not a reason.
	DetailsSkippedReason string `json:"details_skipped_reason,omitempty"`
	// HasMore reports whether another page exists. It is read off the page
	// itself (one row past it), not derived from Total, which stops at the cap
	// while a pager keeps going. This is the client's only paging rule.
	HasMore bool `json:"has_more"`
}

// GET /api/v1/admin/audit
//
// #129's admin-wide half: searchable across every entity, not just one
// ticket. Administrators only (Erik, 2026-11-03). Staff have the history of a
// ticket they can see (handleListTicketAudit) and nothing wider: this view
// used to be open to them, narrowed to ticket entries in their scope (#331),
// and that narrowing went when the access did. The route sits under
// adminRouter, so staff get 403 whatever credential they come with.
//
// A signed-in session needs no scope; a machine credential needs audit:read
// (#362). tickets:read does not reach it, because for an admin's key it
// covers every entity.
//
// Entries are shown with their diff, run through audit.Redact: the allow-list
// of what the writers record applies to an administrator too.
func (s *Server) handleListAdminAudit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	f, limit, offset, err := parseAdminAuditQuery(r)
	switch {
	case refusePaging(w, err):
		return
	case errors.Is(err, errDateRangeTooLong):
		Error(w, http.StatusBadRequest, "date_range_too_long", err.Error())
		return
	case errors.Is(err, errDateRangeReversed):
		Error(w, http.StatusBadRequest, "invalid_date_range", err.Error())
		return
	}
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}

	// The same decision masks the names in the page and keeps q from finding a
	// requester by name: a search that answered "yes" for a requester's name
	// would identify them as well as showing it would.
	maskRequesters := s.masksRequestersIn(ctx, admin.MaskRequesterNamesAdminLog)
	f.MaskRequesterActors = maskRequesters

	page, err := s.auditStore.Search(ctx, f, limit, offset)
	if err != nil {
		handleError(w, err)
		return
	}
	entries := page.Entries

	views := make([]adminAuditEntryView, len(entries))
	users, usersOK := s.pageActors(ctx, entries)
	diffs := make([]map[string]any, 0, 2*len(entries))
	for i, e := range entries {
		v := adminAuditEntryView{
			ID: e.ID, EntityType: e.EntityType, EntityID: e.EntityID,
			Action: e.Action, ActorID: e.ActorID, CreatedAt: e.CreatedAt,
			Via: e.Via, CredentialKind: e.CredentialKind, CredentialID: e.CredentialID,
		}
		v.Before, v.After = audit.Redact(e.Before, e.After)
		diffs = append(diffs, v.Before, v.After)
		if e.ActorID != nil {
			a := auditActorOf(e, users, usersOK, maskRequesters)
			v.ActorName = a.name
			v.ActorMasked = a.masked
		}
		views[i] = v
	}

	// Names come from the diffs as sent, so what the diff gate and audit.Redact
	// withheld is never resolved. One batch for the page.
	if len(diffs) > 0 {
		resolved := s.resolveAuditNames(ctx, maskRequesters, mayReadGroups(authmw.GetActor(r)), diffs...)
		for i := range views {
			views[i].Names = resolved.forEntry(views[i].Before, views[i].After, entries[i].NamedRoles)
		}
	}

	JSON(w, http.StatusOK, adminAuditListResponse{
		Entries: views, Total: page.Total, TotalCapped: page.TotalCapped,
		DetailsSearched: f.SearchesDetails(), DetailsSkippedReason: f.DetailsSkippedReason(), HasMore: page.HasMore,
	})
}

// parseAdminAuditQuery reads the optional filters and pagination off the
// query string. Every filter left blank/absent matches everything — see
// audit.Filter's own zero-value contract.
func parseAdminAuditQuery(r *http.Request) (f audit.Filter, limit, offset int, err error) {
	q := r.URL.Query()
	limit, offset, err = pageParams(r)
	if err != nil {
		return audit.Filter{}, 0, 0, err
	}

	f.EntityType = strings.TrimSpace(q.Get("entity_type"))
	f.Action = strings.TrimSpace(q.Get("action"))
	f.Q = strings.TrimSpace(q.Get("q"))
	// Postgres text cannot hold NUL or invalid UTF-8; letting either reach
	// the query turns a malformed request into a 500.
	f.Via = strings.TrimSpace(q.Get("via"))
	for _, v := range []string{f.EntityType, f.Action, f.Q, f.Via} {
		if strings.ContainsRune(v, 0) || !utf8.ValidString(v) {
			return audit.Filter{}, 0, 0, errBadText
		}
	}

	// via is a closed set, so a door the column cannot hold is refused rather
	// than answered with an empty page that reads as "nothing came through there".
	if f.Via != "" && !audit.ValidVia(f.Via) {
		return audit.Filter{}, 0, 0, errBadVia
	}

	// q is sent to the database once for every searchable key, so its length is
	// bounded. Nobody types a longer search; a longer one is a mistake or a probe.
	if utf8.RuneCountInString(f.Q) > maxAuditQueryRunes {
		return audit.Filter{}, 0, 0, errQTooLong
	}

	// exclude_action (repeatable) leaves those actions out, in the query, so
	// the page, the offset and the total describe one sequence. It only ever
	// narrows what the caller may see, so it needs no gate of its own.
	for _, v := range q["exclude_action"] {
		v = strings.TrimSpace(v)
		if strings.ContainsRune(v, 0) || !utf8.ValidString(v) {
			return audit.Filter{}, 0, 0, errBadText
		}
		if v != "" {
			f.ExcludeActions = append(f.ExcludeActions, v)
		}
	}

	if v := strings.TrimSpace(q.Get("actor_id")); v != "" {
		id, parseErr := uuid.Parse(v)
		if parseErr != nil {
			return audit.Filter{}, 0, 0, errBadActorID
		}
		f.ActorID = &id
	}

	if v := strings.TrimSpace(q.Get("credential_id")); v != "" {
		id, parseErr := uuid.Parse(v)
		if parseErr != nil {
			return audit.Filter{}, 0, 0, errBadCredentialID
		}
		f.CredentialID = &id
	}

	if v := strings.TrimSpace(q.Get("from")); v != "" {
		t, parseErr := time.Parse(time.RFC3339, v)
		if parseErr != nil {
			return audit.Filter{}, 0, 0, errBadFrom
		}
		f.From = &t
	}

	if v := strings.TrimSpace(q.Get("to")); v != "" {
		t, parseErr := time.Parse(time.RFC3339, v)
		if parseErr != nil {
			return audit.Filter{}, 0, 0, errBadTo
		}
		f.To = &t
	}

	// A text search over more than the limit is refused, not narrowed: the details
	// cannot be searched in a range that long, and a page that quietly searched
	// less than was asked for would read as "nothing found".
	if f.DateRangeReversed() {
		return audit.Filter{}, 0, 0, errDateRangeReversed
	}
	if f.DateRangeTooLong() {
		return audit.Filter{}, 0, 0, errDateRangeTooLong
	}

	return f, limit, offset, nil
}

// maxAuditQueryRunes bounds q (#629).
const maxAuditQueryRunes = 200

var (
	errQTooLong        = errors.New("q must be at most 200 characters")
	errBadActorID      = errors.New("actor_id must be a UUID")
	errBadVia          = fmt.Errorf("via must be one of %s", strings.Join(audit.Vias(), ", "))
	errBadCredentialID = errors.New("credential_id must be a UUID")
	errBadFrom         = errors.New("from must be an RFC3339 timestamp")
	errBadTo           = errors.New("to must be an RFC3339 timestamp")
	errBadText         = errors.New("filters must be valid UTF-8 without NUL bytes")

	errDateRangeReversed = errors.New("from must not be later than to")
	errDateRangeTooLong  = fmt.Errorf("the date range of a search with text can be at most %d days: shorten from and to, or search without text", audit.DetailsSearchMaxDays)
)

// deletedAccountName is what every place that names a person in audit output
// shows for one it cannot resolve (owner, 2026-11-11): accurate, the same for
// every role, and never the name. Where the mask is on, it is also what stands
// in for a requester's name once the account is gone, so it tells nobody
// which role the account had.
const deletedAccountName = "Deleted account"

// auditActor is what an audit view shows for one actor.
type auditActor struct {
	name   string
	masked bool
}

// pageActors looks up the actors of one page in one query, whatever the number
// of distinct actors on it (1.3.0 N+1, #1163). An actor absent from the result
// has no live account. ok is false when the lookup failed: the error is logged,
// and the page's actors have no name, as a failed lookup has always meant.
func (s *Server) pageActors(ctx context.Context, entries []audit.Entry) (users map[uuid.UUID]user.User, ok bool) {
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, e := range entries {
		if e.ActorID != nil && !seen[*e.ActorID] {
			seen[*e.ActorID] = true
			ids = append(ids, *e.ActorID)
		}
	}
	users = make(map[uuid.UUID]user.User, len(ids))
	if len(ids) == 0 {
		return users, true
	}
	us, err := s.users.GetByIDs(ctx, ids)
	if err != nil {
		slog.ErrorContext(ctx, "resolving audit actor names failed", "error", err)
		return nil, false
	}
	for _, u := range us {
		users[u.ID] = u
	}
	return users, true
}

// auditActorOf is the name an audit view shows for an entry's actor, from the
// page's lookup (pageActors). An actor the lookup did not return is a deleted
// account, and its name is not sent, of any role (owner, 2026-11-11).
func auditActorOf(e audit.Entry, users map[uuid.UUID]user.User, lookupOK, maskRequesters bool) auditActor {
	if !lookupOK {
		return auditActor{}
	}
	u, found := users[*e.ActorID]
	if !found {
		return auditActor{name: deletedAccountName}
	}
	return auditActorName(u, e.ActorRole, maskRequesters)
}

// auditActorName is the name an audit view shows for an actor (#362, Erik).
// Staff and administrators are named: the audit trail exists to say which
// employee did what. A requester (a student, a patient, a customer) is
// shown as "Requester" where the view masks them (masksRequestersIn), and
// masked is true so a client can tell that label from an account whose
// display name happens to be "Requester" (#366). The entry keeps its
// actor_id, so it stays attributable for an investigation.
//
// The role is the one the actor held when the entry was written (#888), read
// by the query that returned the entry: a requester later made staff stays
// masked on what they did as a requester, and a staff member later made a
// requester stays named on what they did as staff. Display-only: anyone who
// can see the entry can still follow actor_id or entity_id to the name.
func auditActorName(u user.User, roleAtWrite string, maskRequesters bool) auditActor {
	if maskRequesters && requesterAtWrite(roleAtWrite) {
		return auditActor{name: "Requester", masked: true}
	}
	return auditActor{name: u.DisplayName}
}

// requesterAtWrite is whether a person was a requester when the entry was
// written. An entry with no role recorded (no stamp and no snapshot row) counts
// as a requester: the mask fails closed (#888).
func requesterAtWrite(roleAtWrite string) bool {
	return roleAtWrite == "" || roleAtWrite == string(user.RoleUser)
}

// auditMaskChange records a change to the requester-name mask (D35), when the
// value in force is no longer the one it was before the save. Loosening the
// mask is the one settings change that shows requester names, so it must leave
// a trace of who did it and when; a save that leaves the value as it was
// records nothing.
//
// Best effort and detached from the request, like the API key entries
// (writeAudit). The caller (saveSettings) passes a detached context too: the
// read-back of the new value here is a database call, and on a cancelled context it fails, reads
// as the default, and an entry for a real change is skipped. A mask that read back as a failure would block the change it
// describes, and an administrator who hangs up right after saving must not be
// able to suppress the entry. Like those entries it is not transactional with
// the write, so a crash between the two loses the entry; the setting is
// admin-only, so the person who could change it unrecorded already holds the
// capability, as for a factor reset.
func (s *Server) auditMaskChange(ctx context.Context, actor uuid.UUID, before string) {
	after := s.adminSvc.AuditMaskRequesterNames(ctx)
	if after == before || s.auditStore == nil {
		return
	}
	s.writeAudit(ctx, audit.Entry{
		ID: uuid.New(), ActorID: &actor, EntityType: auditEntitySetting,
		EntityID: settingEntityID(admin.KeyAuditMaskRequesterNames), Action: auditActionMaskChanged,
		Before: map[string]any{"requester_name_mask": before}, After: map[string]any{"requester_name_mask": after},
		CreatedAt: time.Now(),
	})
}

const (
	auditEntitySetting     = "setting"
	auditActionMaskChanged = "audit_mask_changed"
)

// settingEntityID is the audit entity id for a setting, which has a name and no
// row id; the audit log keys on a UUID. Derived the way emailTemplateEntityID is.
func settingEntityID(key string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("setting:"+key))
}

// masksRequestersIn reports whether the given audit view masks requester
// names under the audit_mask_requester_names setting.
func (s *Server) masksRequestersIn(ctx context.Context, view string) bool {
	switch s.adminSvc.AuditMaskRequesterNames(ctx) {
	case admin.MaskRequesterNamesEverywhere:
		return true
	case view:
		return true
	}
	return false
}
