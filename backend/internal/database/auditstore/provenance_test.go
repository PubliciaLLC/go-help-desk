package auditstore_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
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

// A door or a credential kind outside the closed sets would break the CHECK, and
// audit writes run inside the business transaction: the change would roll back
// with the entry. An unknown value is stored as NULL instead (the entry is the
// thing that must survive), and the rest of the provenance is kept.
func TestAuditProvenance_UnknownValuesAreStoredNull(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	s := auditstore.New(q)
	key := uuid.New()

	// An unknown door, on the context and as an Entry override.
	ctx := audit.WithProvenance(context.Background(), audit.Provenance{Via: "browser", CredentialKind: audit.CredentialAPIKey, CredentialID: key})
	e := entry("created")
	require.NoError(t, s.Create(ctx, e))
	via, kind, cid := provenanceOf(t, tx, e.ID)
	require.False(t, via.Valid, "an unknown door is NULL")
	require.Equal(t, "api_key", kind.String, "the credential is still known")
	require.Equal(t, key, cid.UUID)

	e = entry("created")
	e.Via = "browser"
	require.NoError(t, s.Create(context.Background(), e))
	via, _, _ = provenanceOf(t, tx, e.ID)
	require.False(t, via.Valid)

	// An unknown credential kind takes its id with it (the pair CHECK), and the
	// door stays.
	ctx = audit.WithProvenance(context.Background(), audit.Provenance{Via: audit.ViaAPI, CredentialKind: "session", CredentialID: key})
	e = entry("created")
	require.NoError(t, s.Create(ctx, e))
	via, kind, cid = provenanceOf(t, tx, e.ID)
	require.Equal(t, "api", via.String)
	require.False(t, kind.Valid)
	require.False(t, cid.Valid)

	// The statement that audits inside another reads the same columns.
	pv, pk, pc := auditstore.ProvenanceFromContext(audit.WithProvenance(context.Background(), audit.Provenance{Via: "browser", CredentialKind: "session", CredentialID: key}))
	require.False(t, pv.Valid)
	require.False(t, pk.Valid)
	require.False(t, pc.Valid)
}

// The Go constants and the migration's CHECK lists are written twice; this reads
// 000075 and holds them equal, so a value added on one side only fails here and
// not on a production insert. The two lists are the closed sets the CHECKs name.
func TestAuditProvenance_ConstantsMatchTheMigration(t *testing.T) {
	b, err := os.ReadFile(filepath.FromSlash("../migrations/000075_audit_provenance.up.sql"))
	require.NoError(t, err)
	listOf := func(column string) []string {
		m := regexp.MustCompile(column + `\s+IN\s*\(([^)]*)\)`).FindStringSubmatch(string(b))
		require.NotNil(t, m, "000075 has no %s IN (...) list", column)
		var out []string
		for _, v := range strings.Split(m[1], ",") {
			out = append(out, strings.Trim(strings.TrimSpace(v), "'"))
		}
		sort.Strings(out)
		return out
	}
	sorted := func(in []string) []string {
		out := append([]string(nil), in...)
		sort.Strings(out)
		return out
	}

	require.Equal(t, listOf("via"), sorted(audit.Vias()), "audit.Via* against audit_log_via_check")
	require.Equal(t, listOf("credential_kind"), sorted(audit.CredentialKinds()), "audit.Credential* against audit_log_credential_kind_check")
	// The viewer's credential kinds are what the middleware casts into
	// Provenance.CredentialKind: every one of them but a session is a kind the
	// column admits.
	for _, k := range []viewer.CredentialKind{viewer.CredentialAPIKey, viewer.CredentialOAuthClient, viewer.CredentialOAuthToken} {
		require.True(t, audit.ValidCredentialKind(string(k)), "viewer.Credential %q is not an audit credential kind", k)
	}
	require.False(t, audit.ValidCredentialKind(string(viewer.CredentialSession)), "a session is not a credential")
	require.False(t, audit.ValidCredentialKind(string(viewer.CredentialNone)))
	for _, v := range audit.Vias() {
		require.True(t, audit.ValidVia(v))
	}
	require.False(t, audit.ValidVia(""))
	require.False(t, audit.ValidVia("browser"))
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

// auditInsert finds an INSERT into audit_log however it is spelled: schema
// qualified, aliased, or on several lines. A form it misses would leave the count
// below unchanged and let an insert without provenance through.
var auditInsert = regexp.MustCompile(`(?is)INSERT\s+INTO\s+(?:public\.)?audit_log(?:\s+AS\s+\w+)?\s*\(([^)]*)\)`)

func TestAuditInsertPattern_SeesEveryForm(t *testing.T) {
	for _, sql := range []string{
		"INSERT INTO audit_log (id, via)",
		"insert\ninto  audit_log(id, via)",
		"INSERT INTO public.audit_log (id, via)",
		"INSERT INTO audit_log AS a (id, via)",
		"INSERT INTO public.audit_log AS a\n(id, via)",
	} {
		require.Len(t, auditInsert.FindAllStringSubmatch(sql, -1), 1, sql)
	}
	require.Empty(t, auditInsert.FindAllStringSubmatch("INSERT INTO audit_log_archive (id)", -1))
}

// Every INSERT INTO audit_log in the query files names via, so a new write path
// cannot quietly leave provenance out. Migrations are not scanned: 000053 and
// 000072 wrote entries before the column existed and stay as they were.
func TestAuditInsertsNameProvenance(t *testing.T) {
	files, err := filepath.Glob(filepath.FromSlash("../../../queries/*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	insert := auditInsert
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
	require.Equal(t, 5, found, "CreateAuditEntry, CreateAuditEntries and the three category-node CTEs; a new insert belongs in this count, with its provenance")
}
