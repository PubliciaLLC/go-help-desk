package auditstore_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// provenanceOf reads the three columns of one entry straight from the table, so
// the test sees what was stored and not what a mapper made of it.
func provenanceOf(t *testing.T, tx *sql.Tx, id uuid.UUID) (via, kind sql.NullString, cid uuid.NullUUID) {
	t.Helper()
	require.NoError(t, tx.QueryRow(`SELECT via, credential_kind, credential_id FROM audit_log WHERE id = $1`, id).Scan(&via, &kind, &cid))
	return via, kind, cid
}

func entry(action string) audit.Entry {
	return audit.Entry{ID: uuid.New(), EntityType: "prov_test", EntityID: uuid.New(), Action: action}
}

func TestAuditProvenance_NoneIsNull(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	s := auditstore.New(q)

	e := entry("created")
	require.NoError(t, s.Create(context.Background(), e))

	via, kind, cid := provenanceOf(t, tx, e.ID)
	require.False(t, via.Valid, "a write nobody stamped is NULL, never 'system'")
	require.False(t, kind.Valid)
	require.False(t, cid.Valid)

	got, err := s.ListByEntity(context.Background(), e.EntityType, e.EntityID, 10, 0)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Empty(t, got[0].Via)
	require.Empty(t, got[0].CredentialKind)
	require.Nil(t, got[0].CredentialID)
}

func TestAuditProvenance_StoreFillsFromTheContext(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	s := auditstore.New(q)
	key := uuid.New()

	// A credential: all three columns.
	ctx := audit.WithProvenance(context.Background(), audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey, CredentialID: key})
	e := entry("created")
	require.NoError(t, s.Create(ctx, e))
	via, kind, cid := provenanceOf(t, tx, e.ID)
	require.Equal(t, "api", via.String)
	require.Equal(t, "api_key", kind.String)
	require.Equal(t, key, cid.UUID)

	// A session has a door and no credential: its kind is "" and is stored NULL.
	ctx = audit.WithProvenance(context.Background(), audit.Provenance{Via: audit.ViaWeb})
	e = entry("created")
	require.NoError(t, s.Create(ctx, e))
	via, kind, cid = provenanceOf(t, tx, e.ID)
	require.Equal(t, "web", via.String)
	require.False(t, kind.Valid)
	require.False(t, cid.Valid)

	// A kind without an id would break the pair CHECK and lose the entry; it is
	// stored as no credential rather than failing.
	ctx = audit.WithProvenance(context.Background(), audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey})
	e = entry("created")
	require.NoError(t, s.Create(ctx, e))
	via, kind, cid = provenanceOf(t, tx, e.ID)
	require.Equal(t, "api", via.String)
	require.False(t, kind.Valid)
	require.False(t, cid.Valid)

	// An entry that already says where it came from keeps it.
	ctx = audit.WithProvenance(context.Background(), audit.Provenance{Via: audit.ViaWeb})
	e = entry("created")
	e.Via = audit.ViaCLI
	require.NoError(t, s.Create(ctx, e))
	via, _, _ = provenanceOf(t, tx, e.ID)
	require.Equal(t, "cli", via.String)
}

func TestAuditProvenance_DetachedWriteKeepsIt(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	s := auditstore.New(q)
	client := uuid.New()

	ctx, cancel := context.WithCancel(audit.WithProvenance(context.Background(),
		audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialOAuthClient, CredentialID: client}))
	cancel() // the request is over; the write is not
	e := entry("created")
	require.NoError(t, s.Create(context.WithoutCancel(ctx), e))

	via, kind, cid := provenanceOf(t, tx, e.ID)
	require.Equal(t, "api", via.String)
	require.Equal(t, "oauth_client", kind.String)
	require.Equal(t, client, cid.UUID)
}

// Every read path maps the three columns, and the filters find them.
func TestAuditProvenance_ReadsAndFilters(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, _, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	s := auditstore.New(q)
	ctx := context.Background()
	key, other := uuid.New(), uuid.New()
	entity := uuid.New()

	write := func(action string, p *audit.Provenance) audit.Entry {
		c := ctx
		if p != nil {
			c = audit.WithProvenance(ctx, *p)
		}
		e := audit.Entry{ID: uuid.New(), EntityType: "prov_read", EntityID: entity, Action: action}
		require.NoError(t, s.Create(c, e))
		return e
	}
	viaKey := write("a_key", &audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey, CredentialID: key})
	write("b_other", &audit.Provenance{Via: audit.ViaAPI, CredentialKind: audit.CredentialAPIKey, CredentialID: other})
	write("c_web", &audit.Provenance{Via: audit.ViaWeb})
	write("d_none", nil)

	byAction := func(es []audit.Entry, action string) audit.Entry {
		for _, e := range es {
			if e.Action == action {
				return e
			}
		}
		require.FailNow(t, "no entry", action)
		return audit.Entry{}
	}
	check := func(es []audit.Entry) {
		t.Helper()
		got := byAction(es, "a_key")
		require.Equal(t, audit.ViaAPI, got.Via)
		require.Equal(t, audit.CredentialAPIKey, got.CredentialKind)
		require.NotNil(t, got.CredentialID)
		require.Equal(t, key, *got.CredentialID)
		got = byAction(es, "c_web")
		require.Equal(t, audit.ViaWeb, got.Via)
		require.Empty(t, got.CredentialKind)
		require.Nil(t, got.CredentialID)
		require.Empty(t, byAction(es, "d_none").Via)
	}

	es, err := s.ListByEntity(ctx, "prov_read", entity, 50, 0)
	require.NoError(t, err)
	check(es)

	es, err = s.ListByEntityActions(ctx, "prov_read", entity, audit.ActionFilter{}, 50, 0)
	require.NoError(t, err)
	check(es)

	pg, err := s.Search(ctx, audit.Filter{EntityType: "prov_read"}, 50, 0)
	require.NoError(t, err)
	check(pg.Entries)

	// A search with text takes the other statement; it maps them too.
	pg, err = s.Search(ctx, audit.Filter{EntityType: "prov_read", Q: "prov_read"}, 50, 0)
	require.NoError(t, err)
	check(pg.Entries)

	ids := func(f audit.Filter) []uuid.UUID {
		t.Helper()
		f.EntityType = "prov_read"
		pg, err := s.Search(ctx, f, 50, 0)
		require.NoError(t, err)
		var out []uuid.UUID
		for _, e := range pg.Entries {
			out = append(out, e.ID)
		}
		require.Equal(t, len(out), pg.Total, "the count and the page filter alike")
		return out
	}
	require.Len(t, ids(audit.Filter{}), 4)
	require.Equal(t, []uuid.UUID{viaKey.ID}, ids(audit.Filter{CredentialID: &key}), "everything one credential did")
	require.Len(t, ids(audit.Filter{Via: audit.ViaAPI}), 2)
	require.Len(t, ids(audit.Filter{Via: audit.ViaWeb}), 1)
	require.Len(t, ids(audit.Filter{Via: audit.ViaAPI, CredentialID: &other}), 1)
	require.Empty(t, ids(audit.Filter{Via: audit.ViaWeb, CredentialID: &key}))
	require.Equal(t, []uuid.UUID{viaKey.ID}, ids(audit.Filter{Q: "prov_read", CredentialID: &key}), "the text search narrows the same way")
	require.Len(t, ids(audit.Filter{Q: "prov_read", Via: audit.ViaAPI}), 2)
}

// Every INSERT INTO audit_log in the query files names via, so a new write path
// cannot quietly leave provenance out. Migrations are not scanned: 000053 and
// 000072 wrote entries before the column existed and stay as they were.
func TestAuditInsertsNameProvenance(t *testing.T) {
	files, err := filepath.Glob(filepath.FromSlash("../../../queries/*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	insert := regexp.MustCompile(`(?is)INSERT\s+INTO\s+audit_log\s*\(([^)]*)\)`)
	found := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, m := range insert.FindAllStringSubmatch(string(b), -1) {
			found++
			cols := strings.Fields(strings.NewReplacer(",", " ", "\n", " ").Replace(m[1]))
			for _, want := range []string{"via", "credential_kind", "credential_id"} {
				require.Contains(t, cols, want, "%s: an INSERT INTO audit_log that does not name %s", filepath.Base(f), want)
			}
		}
	}
	require.Equal(t, 4, found, "CreateAuditEntry and the three category-node CTEs; a new insert belongs in this count, with its provenance")
}
