// Package auditstore implements domain/audit.Store against PostgreSQL.
package auditstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/sqlc-dev/pqtype"
)

// purgeBatchSize is how many expired entries one DELETE removes. Big enough
// that a purge of millions of rows is hundreds of statements, small enough that
// none holds locks on more than a few thousand rows or writes a large slab of
// WAL at once.
const purgeBatchSize = 5000

// Store implements audit.Store.
type Store struct {
	q          *dbgen.Queries
	purgeBatch int32
}

// New returns a Store backed by the given Queries.
func New(q *dbgen.Queries) *Store {
	return &Store{q: q, purgeBatch: purgeBatchSize}
}

// Create writes e. An entry that does not say where it came from (an empty Via)
// takes the provenance the context carries; with none there, the three columns
// are NULL. Every audit write goes through here (or through
// ProvenanceFromContext, for the one statement that audits inside another), so
// provenance is filled in one place and set explicitly at every root.
func (s *Store) Create(ctx context.Context, e audit.Entry) error {
	before, _ := marshalMap(e.Before)
	after, _ := marshalMap(e.After)
	p := audit.Provenance{Via: e.Via, CredentialKind: e.CredentialKind}
	if e.CredentialID != nil {
		p.CredentialID = *e.CredentialID
	}
	if e.Via == "" {
		p, _ = audit.ProvenanceFrom(ctx)
	}
	via, kind, cid := provenanceColumns(p)
	return s.q.CreateAuditEntry(ctx, dbgen.CreateAuditEntryParams{
		ID:             e.ID,
		ActorRole:      sql.NullString{String: e.ActorRole, Valid: e.ActorRole != ""},
		ActorID:        database.NullUUID(e.ActorID),
		EntityType:     e.EntityType,
		EntityID:       e.EntityID,
		Action:         e.Action,
		Before:         before,
		After:          after,
		CreatedAt:      time.Now(),
		Via:            via,
		CredentialKind: kind,
		CredentialID:   cid,
	})
}

// CreateBatch writes entries in one statement, with the context's provenance and
// one time for all of them. It is Create for a write that records many at once
// (the CSV import): an entry's own Via and CredentialID are not read.
func (s *Store) CreateBatch(ctx context.Context, entries []audit.Entry) error {
	if len(entries) == 0 {
		return nil
	}
	via, kind, cid := ProvenanceFromContext(ctx)
	p := dbgen.CreateAuditEntriesParams{CreatedAt: time.Now(), Via: via, CredentialKind: kind, CredentialID: cid}
	for _, e := range entries {
		before, err := marshalMap(e.Before)
		if err != nil {
			return fmt.Errorf("encoding an audit entry: %w", err)
		}
		after, err := marshalMap(e.After)
		if err != nil {
			return fmt.Errorf("encoding an audit entry: %w", err)
		}
		actor := ""
		if e.ActorID != nil {
			actor = e.ActorID.String()
		}
		p.Ids = append(p.Ids, e.ID)
		p.ActorIds = append(p.ActorIds, actor)
		p.ActorRoles = append(p.ActorRoles, e.ActorRole)
		p.EntityTypes = append(p.EntityTypes, e.EntityType)
		p.EntityIds = append(p.EntityIds, e.EntityID)
		p.Actions = append(p.Actions, e.Action)
		p.Befores = append(p.Befores, string(before.RawMessage))
		p.Afters = append(p.Afters, string(after.RawMessage))
	}
	return s.q.CreateAuditEntries(ctx, p)
}

// ProvenanceFromContext is the context's provenance as audit_log stores it, for
// a statement that writes audit entries itself (the category-node deletes).
func ProvenanceFromContext(ctx context.Context) (via, kind sql.NullString, credentialID uuid.NullUUID) {
	p, _ := audit.ProvenanceFrom(ctx)
	return provenanceColumns(p)
}

// provenanceColumns is p as the three columns hold it. A session has a door and
// no credential: its kind is "" and is stored NULL. A value the CHECKs would
// refuse is stored as NULL instead: audit writes run inside the business
// transaction, so a refused entry would roll the change it describes back with
// it. That is a door outside audit.Vias, a kind outside audit.CredentialKinds, a
// kind without an id, or an id without a kind (the last two would break
// audit_log_credential_pair_check): the door or the whole credential is dropped,
// and the entry survives. Nothing is logged here: the store is not the boundary.
func provenanceColumns(p audit.Provenance) (via, kind sql.NullString, credentialID uuid.NullUUID) {
	via = sql.NullString{String: p.Via, Valid: audit.ValidVia(p.Via)}
	if !audit.ValidCredentialKind(p.CredentialKind) || p.CredentialID == uuid.Nil {
		return via, sql.NullString{}, uuid.NullUUID{}
	}
	return via, sql.NullString{String: p.CredentialKind, Valid: true}, uuid.NullUUID{UUID: p.CredentialID, Valid: true}
}

// entryOf is one stored row as the domain's Entry.
func entryOf(r dbgen.AuditLog) audit.Entry {
	return audit.Entry{
		ID:             r.ID,
		ActorID:        database.UUIDPtr(r.ActorID),
		EntityType:     r.EntityType,
		EntityID:       r.EntityID,
		Action:         r.Action,
		Before:         unmarshalMap(r.Before),
		After:          unmarshalMap(r.After),
		CreatedAt:      r.CreatedAt,
		Via:            r.Via.String,
		CredentialKind: r.CredentialKind.String,
		CredentialID:   database.UUIDPtr(r.CredentialID),
		ActorRole:      r.ActorRole.String,
		NamedRoles:     namedRolesOf(r.NamedRoles),
	}
}

// Search reads the page and counts the matches, both from the same predicate.
// The page is fetched one row long: the extra row is how HasMore is known
// without consulting the count, which stops at audit.TotalCap. The count is
// asked for TotalCap+1 matches, so "more than the cap" is told apart from
// "exactly the cap" without counting any further.
func (s *Store) Search(ctx context.Context, f audit.Filter, limit, offset int) (audit.Page, error) {
	p, err := searchParams(f)
	if err != nil {
		return audit.Page{}, err
	}
	rows, counted, err := s.search(ctx, p, limit, offset)
	if err != nil {
		return audit.Page{}, err
	}

	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	capped := counted > audit.TotalCap
	total := int(counted)
	if capped {
		total = audit.TotalCap
	}
	return audit.Page{Entries: rows, Total: total, TotalCapped: capped, HasMore: hasMore}, nil
}

func (s *Store) search(ctx context.Context, p searchParamValues, limit, offset int) ([]audit.Entry, int64, error) {
	params := dbgen.SearchAuditLogParams{
		EntityType:   p.entityType,
		Action:       p.action,
		ActorID:      p.actorID,
		FromTs:       p.from,
		ToTs:         p.to,
		QPattern:     p.qPattern,
		PageLimit:    database.PageInt32(limit + 1),
		PageOffset:   database.PageInt32(offset),
		Via:          p.via,
		CredentialID: p.credentialID,

		MaskRequesters: p.maskRequesters,
		SearchDetails:  p.searchDetails,
		DiffPath:       p.diffPath,
		ExcludeActions: p.excludeActions,
	}
	var rows []audit.Entry
	var err error
	if p.qPattern.Valid {
		// The same statement with an ordering the planner cannot walk the
		// created_at index for; see SearchAuditLogText.
		var got []dbgen.SearchAuditLogTextRow
		got, err = s.q.SearchAuditLogText(ctx, dbgen.SearchAuditLogTextParams(params))
		for _, r := range got {
			rows = append(rows, pageEntry(searchTextLog(r), r.ActorRoleAtWrite, r.NamedRolesAtWrite))
		}
	} else {
		var got []dbgen.SearchAuditLogRow
		got, err = s.q.SearchAuditLog(ctx, params)
		for _, r := range got {
			rows = append(rows, pageEntry(searchLog(r), r.ActorRoleAtWrite, r.NamedRolesAtWrite))
		}
	}
	if err != nil {
		return nil, 0, fmt.Errorf("searching audit entries: %w", err)
	}
	counted, err := s.q.CountAuditLog(ctx, dbgen.CountAuditLogParams{
		EntityType:   p.entityType,
		Action:       p.action,
		ActorID:      p.actorID,
		FromTs:       p.from,
		ToTs:         p.to,
		QPattern:     p.qPattern,
		CountCap:     audit.TotalCap + 1,
		Via:          p.via,
		CredentialID: p.credentialID,

		MaskRequesters: p.maskRequesters,
		SearchDetails:  p.searchDetails,
		DiffPath:       p.diffPath,
		ExcludeActions: p.excludeActions,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("counting audit entries: %w", err)
	}
	return rows, counted, nil
}

// pageEntry is a row of an audit read as the domain Entry. The query reads the
// roles beside the row (audit_role_read, migration 000098): the actor's role
// as it was written, and each named person's as JSON. "" and null when unknown.
func pageEntry(r dbgen.AuditLog, actorRole, namedRoles string) audit.Entry {
	e := entryOf(r)
	e.ActorRole = actorRole
	e.NamedRoles = namedRolesOf(pqtype.NullRawMessage{RawMessage: []byte(namedRoles), Valid: namedRoles != ""})
	return e
}

// DeleteOlderThan deletes in batches rather than with one statement, so the
// first purge of a big log (retention is off by default, and turning it on
// meets years of rows at once) does not hold every expired row locked, or make
// one very large transaction. A short batch means nothing is left to take, or
// that someone else holds the rest (SKIP LOCKED): the next sweep gets those.
//
// The total is returned with an error too, because batches already committed
// stay deleted, and the caller logs how many.
func (s *Store) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, fmt.Errorf("deleting expired audit entries: %w", err)
		}
		n, err := s.q.DeleteAuditLogBatch(ctx, dbgen.DeleteAuditLogBatchParams{Cutoff: cutoff, BatchSize: s.purgeBatch})
		if err != nil {
			return total, fmt.Errorf("deleting expired audit entries: %w", err)
		}
		total += n
		if n < int64(s.purgeBatch) {
			return total, nil
		}
	}
}

type searchParamValues struct {
	entityType, action sql.NullString
	// qPattern is q escaped for ILIKE; see database.EscapeLike.
	qPattern sql.NullString
	actorID  uuid.NullUUID
	// via and credentialID are the provenance filters; NULL matches anything.
	via          sql.NullString
	credentialID uuid.NullUUID
	from, to     sql.NullTime
	// diffPath is the jsonpath that looks for q in the shown keys of a diff, see
	// diffPath. nil without a q, which is SQL NULL.
	diffPath       any
	searchDetails  bool
	maskRequesters bool
	// nil, not empty, when nothing is excluded: SQL NULL means "no exclusion".
	excludeActions []string
}

func searchParams(f audit.Filter) (searchParamValues, error) {
	p := searchParamValues{
		entityType:   database.NullString(nonEmpty(f.EntityType)),
		action:       database.NullString(nonEmpty(f.Action)),
		actorID:      database.NullUUID(f.ActorID),
		via:          database.NullString(nonEmpty(f.Via)),
		credentialID: database.NullUUID(f.CredentialID),
		from:         database.NullTime(f.From),
		to:           database.NullTime(f.To),

		maskRequesters: f.MaskRequesterActors,
	}
	if f.Q != "" {
		pattern := database.EscapeLike(f.Q)
		p.qPattern = database.NullString(&pattern)
		path, err := diffPath(audit.SearchableKeys(), f.Q)
		if err != nil {
			return searchParamValues{}, fmt.Errorf("building the change-details search: %w", err)
		}
		p.diffPath = path
		p.searchDetails = f.SearchesDetails()
	}
	if len(f.ExcludeActions) > 0 {
		p.excludeActions = f.ExcludeActions
	}
	return p, nil
}

// diffPath is the jsonpath that asks whether a diff holds text in one of keys:
//
//	strict $ ? (@."a" like_regex "text" flag "iq" || @."b" like_regex ...)
//
// Each part matters. "q" quotes the pattern, so the text is a literal substring
// and not a regular expression, and "i" ignores case. Strict, because in the
// default lax mode a path unwraps arrays: a shown key holding a list of strings
// would be searched, and so would a diff that is itself a list, and Redact
// shows neither. Strict raises an error there, which a filter reads as "no".
// The text goes in as a JSON string literal, which is what a jsonpath string is,
// so nothing the admin types can end the literal or add a clause.
func diffPath(keys []string, q string) (string, error) {
	lit, err := jsonString(q)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("strict $ ? (")
	for i, k := range keys {
		kl, err := jsonString(k)
		if err != nil {
			return "", err
		}
		if i > 0 {
			b.WriteString(" || ")
		}
		b.WriteString("@." + kl + " like_regex " + lit + ` flag "iq"`)
	}
	b.WriteString(")")
	return b.String(), nil
}

// jsonString is s as a JSON string literal, without Go's HTML escaping.
func jsonString(s string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// nonEmpty turns an empty filter string into a nil pointer, so an unset
// EntityType/Action/Q reaches the query as SQL NULL — "match anything" —
// rather than as the empty string, which would only ever match a row that
// literally has one.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Store) ListByEntity(ctx context.Context, entityType string, entityID uuid.UUID, limit, offset int) ([]audit.Entry, error) {
	rows, err := s.q.ListAuditByEntity(ctx, dbgen.ListAuditByEntityParams{
		EntityType: entityType,
		EntityID:   entityID,
		Limit:      database.PageInt32(limit),
		Offset:     database.PageInt32(offset),
	})
	if err != nil {
		return nil, fmt.Errorf("listing audit entries: %w", err)
	}
	out := make([]audit.Entry, len(rows))
	for i, r := range rows {
		out[i] = pageEntry(entityLog(r), r.ActorRoleAtWrite, r.NamedRolesAtWrite)
	}
	return out, nil
}

func marshalMap(m map[string]any) (pqtype.NullRawMessage, error) {
	if m == nil {
		return pqtype.NullRawMessage{}, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return pqtype.NullRawMessage{}, err
	}
	return pqtype.NullRawMessage{RawMessage: b, Valid: true}, nil
}

// namedRolesOf is the named_roles stamp as a map, nil when the row has none. The
// trigger writes it, so it is always well-formed JSON; a decode failure reads as
// none.
func namedRolesOf(n pqtype.NullRawMessage) map[string]string {
	if !n.Valid {
		return nil
	}
	var m map[string]string
	_ = json.Unmarshal(n.RawMessage, &m)
	return m
}

func unmarshalMap(n pqtype.NullRawMessage) map[string]any {
	if !n.Valid {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(n.RawMessage, &m)
	return m
}
