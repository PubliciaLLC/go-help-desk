package userstore_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The CSV import's account creation against a real Postgres (#876, PR2): one
// create per row, its audit entries, and the New user form's user_created.

// importRow creates one row as actor, the administrator running the import.
func (e *samlEnv) importRow(t *testing.T, actor uuid.UUID, in user.ImportInput) (user.User, user.ImportOutcome) {
	t.Helper()
	u, outcome, err := e.svc.CreateImported(e.ctx, in, actor, uuid.New())
	require.NoError(t, err)
	return u, outcome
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
		name     string
		mode     user.PasswordMode
		role     user.Role
		wantHash bool
	}{
		{name: "requester with no password", mode: user.PasswordNone, role: user.RoleUser, wantHash: false},
		{name: "staff with no password", mode: user.PasswordNone, role: user.RoleStaff, wantHash: false},
		{name: "requester with a generated password", mode: user.PasswordGenerated, role: user.RoleUser, wantHash: true},
		{name: "staff with a generated password", mode: user.PasswordGenerated, role: user.RoleStaff, wantHash: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newSAMLEnv(t)
			actor := e.localUser(t, uniqueAddr("import-admin")).ID
			addr := uniqueAddr("import-create")
			u, outcome := e.importRow(t, actor, user.ImportInput{Email: addr, DisplayName: "Ada Person", Role: tc.role, Mode: tc.mode})
			require.Equal(t, user.ImportCreated, outcome)

			got := e.row(t, u.ID)
			require.Equal(t, addr, got.Email)
			require.Equal(t, tc.role, got.Role)
			require.Nil(t, got.DeletedAt)
			require.Equal(t, tc.wantHash, got.PasswordHash != "")
			if tc.wantHash {
				c, err := bcrypt.Cost([]byte(got.PasswordHash))
				require.NoError(t, err)
				require.Equal(t, 4, c, "the test service hashes at cost 4; the production cost is pinned by TestNewService_DefaultsToCost12")
				for _, guess := range []string{"", "password", addr, "Ada Person"} {
					require.Error(t, bcrypt.CompareHashAndPassword([]byte(got.PasswordHash), []byte(guess)))
				}
			}
		})
	}
}

// A live holder, of any kind, is exists and is left as it was. These run on a
// committed database: the create's unique violation aborts a transaction the
// test would otherwise keep using (the store begins its own in production).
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

			_, outcome := e.importRow(t, actor, user.ImportInput{Email: addr, DisplayName: "Imported Name", Role: user.RoleStaff, Mode: user.PasswordGenerated})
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

	u, outcome := e.importRow(t, actor, user.ImportInput{Email: addr, DisplayName: "Fresh Person", Role: user.RoleUser, Mode: user.PasswordNone})
	require.Equal(t, user.ImportReleased, outcome)
	require.NotEqual(t, old.ID, u.ID)
	require.Equal(t, addr, e.row(t, u.ID).Email)
	require.Equal(t, "deleted-"+old.ID.String()+"@invalid", e.row(t, old.ID).Email)

	require.Contains(t, e.auditOf(t, old.ID), "email_released")
	require.Contains(t, e.auditOf(t, u.ID), "replaced_deleted_user")
	require.Contains(t, e.auditOf(t, u.ID), "user_created")
}

// Two creates of one address race on two connections. The unique index decides:
// exactly one account is created, the other is exists, and neither is an error.
func TestImport_ConcurrentCreatesOfOneAddressGiveOneAccount(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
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
				_, outcomes[i], errs[i] = svc.CreateImported(ctx, user.ImportInput{Email: addr, DisplayName: "Racer", Role: user.RoleUser, Mode: user.PasswordNone}, actor, uuid.New())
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
		u, outcome := e.importRow(t, actor, user.ImportInput{Email: uniqueAddr(string(role)), DisplayName: "Role Person", Role: role, Mode: user.PasswordNone})
		require.Equal(t, user.ImportCreated, outcome)
		require.Equal(t, role, e.row(t, u.ID).Role)
	}
}

func TestImport_AuditRowsHoldIdsAndKindsOnly(t *testing.T) {
	e := newSAMLEnv(t)
	actor := e.localUser(t, uniqueAddr("import-admin")).ID
	const name = "Visible Display Name"
	addr := uniqueAddr("import-audit")
	u, outcome := e.importRow(t, actor, user.ImportInput{Email: addr, DisplayName: name, Role: user.RoleStaff, Mode: user.PasswordGenerated})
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

// A generated password is hashed at the production cost. The cost is the
// assertion, not a wall-clock time: a timing bound fails on a slow or race-built
// runner, and the time per row is a property of the machine. The cost itself is
// pinned by TestNewService_DefaultsToCost12 in domain/user.
func TestImport_GeneratedPasswordIsHashedAtProductionCost(t *testing.T) {
	e := newSAMLEnv(t)
	actor := e.localUser(t, uniqueAddr("import-admin")).ID
	svc := user.NewService(e.store, auth.KeyCeiling, user.WithAuditStore(e.audit))

	u, outcome, err := svc.CreateImported(e.ctx, user.ImportInput{
		Email: uniqueAddr("prod-cost"), DisplayName: "Cost Person", Role: user.RoleUser, Mode: user.PasswordGenerated,
	}, actor, uuid.New())
	require.NoError(t, err)
	require.Equal(t, user.ImportCreated, outcome)
	c, err := bcrypt.Cost([]byte(e.row(t, u.ID).PasswordHash))
	require.NoError(t, err)
	require.Equal(t, user.ProductionBcryptCost, c)
}
