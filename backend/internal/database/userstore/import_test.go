package userstore_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The CSV import's accounts against a real Postgres (#876), one row at a time:
// who gets one, its audit entries, and the New user form's user_created.
// import_batch_test.go is the file as a whole.

// importInput is one account and how it is imported.
type importInput struct {
	Email, DisplayName string
	Role               user.Role
	Mode               user.PasswordMode
	Notify             bool
}

func (in importInput) batch(actor uuid.UUID) user.ImportBatch {
	return user.ImportBatch{ActorID: actor, ImportID: uuid.New(), Mode: in.Mode, Notify: in.Notify,
		Rows: []user.ImportRow{{Email: in.Email, DisplayName: in.DisplayName, Role: in.Role}}}
}

// importRow imports one account as actor, the administrator running the import.
// The user returned is the created account as stored; none for one that exists.
func (e *samlEnv) importRow(t *testing.T, actor uuid.UUID, in importInput) (user.User, user.ImportOutcome) {
	t.Helper()
	done, err := e.svc.Import(e.ctx, in.batch(actor))
	require.NoError(t, err)
	if done[0].Outcome == user.ImportExists {
		return user.User{}, done[0].Outcome
	}
	u, err := e.svc.GetByID(e.ctx, done[0].UserID)
	require.NoError(t, err)
	return u, done[0].Outcome
}

// createLocal makes a live account the way the New user form does.
func (e *samlEnv) createLocal(t *testing.T, addr string, role user.Role, name string) user.User {
	t.Helper()
	u, err := e.svc.Create(e.ctx, user.CreateUserInput{Email: addr, DisplayName: name, Role: role, Password: "correct horse battery"})
	require.NoError(t, err)
	return u
}

// auditOf reads the entries an entity holds, newest first.
func (e *samlEnv) auditOf(t *testing.T, id uuid.UUID) []string {
	t.Helper()
	entries, err := e.audit.ListByEntity(e.ctx, "user", id, 50, 0)
	require.NoError(t, err)
	var out []string
	for _, en := range entries {
		out = append(out, en.Action)
	}
	return out
}

func TestImport_CreatesAccountsInBothModes(t *testing.T) {
	cases := []struct {
		name        string
		mode        user.PasswordMode
		role        user.Role
		wantPending bool
	}{
		{name: "requester with no password", mode: user.PasswordNone, role: user.RoleUser},
		{name: "staff with no password", mode: user.PasswordNone, role: user.RoleStaff},
		{name: "requester who chooses a password", mode: user.PasswordChoose, role: user.RoleUser, wantPending: true},
		{name: "staff who chooses a password", mode: user.PasswordChoose, role: user.RoleStaff, wantPending: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			actor := e.localUser(t, uniqueAddr("import-admin")).ID
			addr := uniqueAddr("import-create")
			u, outcome := e.importRow(t, actor, importInput{Email: addr, DisplayName: "Ada Person", Role: tc.role, Mode: tc.mode})
			require.Equal(t, user.ImportCreated, outcome)

			got := e.row(t, u.ID)
			require.Equal(t, addr, got.Email)
			require.Equal(t, tc.role, got.Role)
			require.Nil(t, got.DeletedAt)
			require.Empty(t, got.PasswordHash)
			require.Equal(t, tc.wantPending, got.FirstPasswordAllowed)
		})
	}
}

// A live holder, of any kind, is exists and is left as it was.
func TestImport_LiveHolderIsExistsAndUnchanged(t *testing.T) {
	cases := []struct {
		name  string
		setup func(e *samlEnv, addr string) uuid.UUID
	}{
		{"live staff account", func(e *samlEnv, addr string) uuid.UUID {
			return e.createLocal(t, addr, user.RoleStaff, "Original Name").ID
		}},
		{"disabled account", func(e *samlEnv, addr string) uuid.UUID {
			u := e.createLocal(t, addr, user.RoleUser, "Original Name")
			e.exec(t, `UPDATE users SET disabled = true WHERE id = $1`, u.ID)
			return u.ID
		}},
		{"service account", func(e *samlEnv, addr string) uuid.UUID {
			// A service account holds no password (users_service_account_inert).
			u, err := e.svc.Create(e.ctx, user.CreateUserInput{Email: addr, DisplayName: "Original Name", Role: user.RoleUser})
			require.NoError(t, err)
			e.exec(t, `UPDATE users SET service_account = true WHERE id = $1`, u.ID)
			return u.ID
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newCommittedSAMLEnv(t)
			actor := e.localUser(t, uniqueAddr("import-admin")).ID
			addr := uniqueAddr("import-exists")
			id := tc.setup(e, addr)
			before := e.row(t, id)

			_, outcome := e.importRow(t, actor, importInput{Email: addr, DisplayName: "Imported Name", Role: user.RoleStaff, Mode: user.PasswordChoose})
			require.Equal(t, user.ImportExists, outcome)

			after := e.row(t, id)
			require.Equal(t, before.DisplayName, after.DisplayName)
			require.Equal(t, before.Role, after.Role)
			require.Equal(t, before.PasswordHash, after.PasswordHash)
			require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE lower(email) = $1`, addr))
		})
	}
}

func TestImport_DeletedHolderIsReleasedAndCreated(t *testing.T) {
	e := newSAMLEnv(t)
	actor := e.localUser(t, uniqueAddr("import-admin")).ID
	addr := uniqueAddr("import-released")
	old := e.seedDeleted(t, "local", addr)

	u, outcome := e.importRow(t, actor, importInput{Email: addr, DisplayName: "Fresh Person", Role: user.RoleUser, Mode: user.PasswordNone})
	require.Equal(t, user.ImportReleased, outcome)
	require.NotEqual(t, old.ID, u.ID)
	require.Equal(t, addr, e.row(t, u.ID).Email)
	require.Equal(t, "deleted-"+old.ID.String()+"@invalid", e.row(t, old.ID).Email)

	require.Contains(t, e.auditOf(t, old.ID), "email_released")
	require.Contains(t, e.auditOf(t, u.ID), "replaced_deleted_user")
	require.Contains(t, e.auditOf(t, u.ID), "user_created")
}

// Two imports of one address race on two connections. The unique index decides:
// exactly one account is created, the other is exists, and neither is an error.
func TestImport_ConcurrentCreatesOfOneAddressGiveOneAccount(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	testutil.UseSecretsKey(t, db.SQL, testAtRestKey())
	t.Cleanup(closeDB)
	q := dbgen.New(db.SQL)
	store := userstore.NewWithDB(q, db.SQL).WithKey(testAtRestKey())
	svc := user.NewService(store, auth.KeyCeiling, user.WithBcryptCost(4), user.WithAuditStore(auditstore.New(q)))
	ctx := context.Background()
	admin, err := svc.Create(ctx, user.CreateUserInput{Email: uniqueAddr("race-admin"), DisplayName: "Admin", Role: user.RoleAdmin, Password: "correct horse battery"})
	require.NoError(t, err)
	actor := admin.ID

	for round := 0; round < 10; round++ {
		addr := uniqueAddr("import-race")
		start := make(chan struct{})
		var wg sync.WaitGroup
		outcomes := make([]user.ImportOutcome, 2)
		errs := make([]error, 2)
		for i := range outcomes {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				var done []user.Imported
				done, errs[i] = svc.Import(ctx, importInput{Email: addr, DisplayName: "Racer", Role: user.RoleUser, Mode: user.PasswordNone}.batch(actor))
				if errs[i] == nil {
					outcomes[i] = done[0].Outcome
				}
			}(i)
		}
		close(start)
		wg.Wait()

		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		created := 0
		for _, o := range outcomes {
			if o == user.ImportCreated {
				created++
			} else {
				require.Equal(t, user.ImportExists, o)
			}
		}
		require.Equal(t, 1, created, "round %d: exactly one create wins", round)
		var n int
		require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(email) = $1`, addr).Scan(&n))
		require.Equal(t, 1, n)
	}
}

func TestImport_RoleStaffAndRequesterAreStored(t *testing.T) {
	e := newSAMLEnv(t)
	actor := e.localUser(t, uniqueAddr("import-admin")).ID
	for _, role := range []user.Role{user.RoleStaff, user.RoleUser} {
		u, outcome := e.importRow(t, actor, importInput{Email: uniqueAddr(string(role)), DisplayName: "Role Person", Role: role, Mode: user.PasswordNone})
		require.Equal(t, user.ImportCreated, outcome)
		require.Equal(t, role, e.row(t, u.ID).Role)
	}
}

func TestImport_AuditRowsHoldIdsAndKindsOnly(t *testing.T) {
	e := newSAMLEnv(t)
	actor := e.localUser(t, uniqueAddr("import-admin")).ID
	const name = "Visible Display Name"
	addr := uniqueAddr("import-audit")
	u, outcome := e.importRow(t, actor, importInput{Email: addr, DisplayName: name, Role: user.RoleStaff, Mode: user.PasswordChoose})
	require.Equal(t, user.ImportCreated, outcome)

	entries, err := e.audit.ListByEntity(e.ctx, "user", u.ID, 10, 0)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	en := entries[0]
	require.Equal(t, "user_created", en.Action)
	require.NotNil(t, en.ActorID)
	require.Equal(t, actor, *en.ActorID)
	require.Equal(t, "staff", en.After["role"])
	require.Equal(t, "local", en.After["auth"])
	require.NotEmpty(t, en.After["import_id"])
	for k, v := range en.After {
		s, _ := v.(string)
		require.NotContains(t, s, "@", "key %s", k)
		require.NotContains(t, s, name, "key %s", k)
	}
	require.NotContains(t, strings.ToLower(en.Action), "@")
}

// The New user form writes the same entry, with the kind of sign-in it made.
func TestCreateByAdmin_WritesUserCreated(t *testing.T) {
	cases := []struct {
		name     string
		password string
		wantAuth string
	}{
		{"with a password", "correct horse battery", "local"},
		{"without a password", "", "none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			actor := e.localUser(t, uniqueAddr("import-admin")).ID
			u, err := e.svc.CreateByAdmin(e.ctx, user.CreateUserInput{
				Email: uniqueAddr("form-created"), DisplayName: "Form Person", Role: user.RoleStaff, Password: tc.password,
			}, &actor)
			require.NoError(t, err)

			entries, err := e.audit.ListByEntity(e.ctx, "user", u.ID, 10, 0)
			require.NoError(t, err)
			require.Len(t, entries, 1)
			require.Equal(t, "user_created", entries[0].Action)
			require.Equal(t, actor, *entries[0].ActorID)
			require.Equal(t, "staff", entries[0].After["role"])
			require.Equal(t, tc.wantAuth, entries[0].After["auth"])
			require.NotContains(t, entries[0].After, "import_id")
			// What an administrator sees, through the view's own filter.
			_, shown := audit.Redact(nil, entries[0].After)
			require.Equal(t, "staff", shown["role"])
			require.Equal(t, tc.wantAuth, shown["auth"])
		})
	}
}
