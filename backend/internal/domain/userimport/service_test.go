package userimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// seenCall is what Chunk passed to CreateImported, and for whom.
type seenCall struct {
	in       user.ImportInput
	actor    uuid.UUID
	importID uuid.UUID
}

// fakeAccounts answers CreateImported. fn decides each call; nil creates. It
// records every call, so a test can check what Chunk handed over.
type fakeAccounts struct {
	seen []seenCall
	fn   func(in user.ImportInput) (user.User, user.ImportOutcome, error)
	// onCall, when set, runs before each call returns (a test moves a clock).
	onCall func()
	// stuck makes each create wait for its context to end.
	stuck bool
	// holder answers ImportClassify; nil answers that nobody holds the address.
	holder     func(email string) (user.Holder, error)
	classified []string
}

func (f *fakeAccounts) ImportClassify(_ context.Context, email string) (user.Holder, error) {
	f.classified = append(f.classified, email)
	if f.holder == nil {
		return user.HolderNone, nil
	}
	return f.holder(email)
}

func (f *fakeAccounts) CreateImported(ctx context.Context, in user.ImportInput, actor, importID uuid.UUID) (user.User, user.ImportOutcome, error) {
	f.seen = append(f.seen, seenCall{in: in, actor: actor, importID: importID})
	if f.stuck {
		<-ctx.Done()
		return user.User{}, "", ctx.Err()
	}
	if f.onCall != nil {
		f.onCall()
	}
	if f.fn == nil {
		return user.User{ID: uuid.New(), Role: in.Role}, user.ImportCreated, nil
	}
	return f.fn(in)
}

// fakeAudit keeps what the summary writes.
type fakeAudit struct {
	audit.Store
	entries []audit.Entry
	err     error
}

func (a *fakeAudit) Create(_ context.Context, e audit.Entry) error {
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, e)
	return nil
}

// stateErr is a store failure that names its SQLSTATE, as a driver's does, and
// whose message quotes a value.
type stateErr struct{ msg, state string }

func (e stateErr) Error() string    { return e.msg }
func (e stateErr) SQLState() string { return e.state }

type fixture struct {
	accounts *fakeAccounts
	audit    *fakeAudit
	logs     *bytes.Buffer
	saml     bool
	sso      bool
	emailOn  bool
	budget   time.Duration
	now      func() time.Time
}

func (f *fixture) service() *Service {
	return NewService(Deps{
		Accounts: f.accounts,
		Audit:    f.audit,
		Log:      slog.New(slog.NewTextHandler(f.logs, nil)),
		EmailOn:  func(context.Context) (bool, error) { return f.emailOn, nil },
		SAMLRequired: func(context.Context) (bool, error) {
			return f.saml, nil
		},
		SSOAvailable: func(context.Context) (bool, error) { return f.sso, nil },
		Budget:       f.budget,
		Now:          f.now,
	})
}

func newFixture() *fixture {
	return &fixture{accounts: &fakeAccounts{}, audit: &fakeAudit{}, logs: &bytes.Buffer{}, sso: true}
}

func rowsN(n int) []Submitted {
	out := make([]Submitted, n)
	for i := range out {
		out[i] = Submitted{Line: i + 2, Email: uuid.NewString()[:8] + "@example.com", DisplayName: "Person", Role: "user"}
	}
	return out
}

func chunk(mode user.PasswordMode, rows ...Submitted) ChunkInput {
	return ChunkInput{ImportID: uuid.New(), ActorID: uuid.New(), Mode: mode, DefaultRole: user.RoleUser, Rows: rows}
}

// shownSummary is the summary as an administrator sees it: the JSON round trip
// the database makes, then audit.Redact.
func shownSummary(t *testing.T, after map[string]any) map[string]any {
	t.Helper()
	b, err := json.Marshal(after)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	_, shown := audit.Redact(nil, m)
	return shown
}

func TestChunk_Size(t *testing.T) {
	cases := []struct {
		name    string
		rows    int
		wantErr bool
	}{
		{"no rows", 0, true},
		{"one row", 1, false},
		{"twenty-five rows", 25, false},
		{"twenty-six rows", 26, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			_, err := f.service().Chunk(context.Background(), chunk(user.PasswordNone, rowsN(tc.rows)...))
			if tc.wantErr {
				if !errors.Is(err, ErrChunkSize) {
					t.Fatalf("err = %v, want ErrChunkSize", err)
				}
				if len(f.accounts.seen) != 0 || len(f.audit.entries) != 0 {
					t.Fatal("a refused chunk must write nothing")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestChunk_RefusesNilIDs(t *testing.T) {
	cases := []struct {
		name     string
		actor    bool
		importID bool
	}{
		{"nil administrator", false, true},
		{"nil import id", true, false},
		{"both nil", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			in := chunk(user.PasswordNone, rowsN(1)...)
			if !tc.actor {
				in.ActorID = uuid.Nil
			}
			if !tc.importID {
				in.ImportID = uuid.Nil
			}
			if _, err := f.service().Chunk(context.Background(), in); !errors.Is(err, ErrMissingID) {
				t.Fatalf("err = %v, want ErrMissingID", err)
			}
			if len(f.accounts.seen) != 0 || len(f.audit.entries) != 0 {
				t.Fatal("a chunk without its ids must write nothing")
			}
		})
	}
}

func TestChunk_PasswordModeAvailability(t *testing.T) {
	cases := []struct {
		name    string
		mode    user.PasswordMode
		saml    bool
		sso     bool
		wantErr error
	}{
		{"generate with SAML required is refused", user.PasswordGenerated, true, true, ErrModeUnavailable},
		{"generate with no SSO is allowed", user.PasswordGenerated, false, false, nil},
		{"generate with SSO available is allowed", user.PasswordGenerated, false, true, nil},
		{"none with no SSO is refused", user.PasswordNone, false, false, ErrModeUnavailable},
		{"none with SSO is allowed", user.PasswordNone, false, true, nil},
		{"none with SAML required and SSO is allowed", user.PasswordNone, true, true, nil},
		{"an unknown mode is refused", user.PasswordMode("sso"), false, true, user.ErrImportPasswordMode},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.saml, f.sso = tc.saml, tc.sso
			_, err := f.service().Chunk(context.Background(), chunk(tc.mode, rowsN(1)...))
			if tc.wantErr == nil {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if len(f.accounts.seen) != 0 {
				t.Fatal("a refused mode must create nothing")
			}
		})
	}
}

func TestModePredicates_Reasons(t *testing.T) {
	if ok, why := GenerateAvailable(true); ok || why == "" {
		t.Fatalf("GenerateAvailable(saml required) = %v, %q", ok, why)
	}
	if ok, _ := GenerateAvailable(false); !ok {
		t.Fatal("GenerateAvailable without SAML required must be offered")
	}
	if ok, why := NoneAvailable(false); ok || why == "" {
		t.Fatalf("NoneAvailable(no SSO) = %v, %q", ok, why)
	}
	if ok, _ := NoneAvailable(true); !ok {
		t.Fatal("NoneAvailable with SSO must be offered")
	}
}

// Notify is accepted only while email is on, and nothing is sent in this
// change: the summary does not record the flag.
func TestChunk_NotifyNeedsEmail(t *testing.T) {
	for _, on := range []bool{false, true} {
		f := newFixture()
		f.emailOn = on
		in := chunk(user.PasswordNone, rowsN(1)...)
		in.Notify = true
		_, err := f.service().Chunk(context.Background(), in)
		if !on {
			if !errors.Is(err, ErrEmailDisabled) {
				t.Fatalf("email off: err = %v, want ErrEmailDisabled", err)
			}
			if len(f.accounts.seen) != 0 {
				t.Fatal("email off must refuse before anything is written")
			}
			continue
		}
		if err != nil {
			t.Fatalf("email on: %v", err)
		}
		if f.audit.entries[0].After["notify"] != true {
			t.Fatal("the summary records notify")
		}
	}
}

func TestChunk_RejectsAdminDefaultRole(t *testing.T) {
	f := newFixture()
	in := chunk(user.PasswordNone, rowsN(1)...)
	in.DefaultRole = user.RoleAdmin
	if _, err := f.service().Chunk(context.Background(), in); !errors.Is(err, ErrBadDefaultRole) {
		t.Fatalf("err = %v, want ErrBadDefaultRole", err)
	}
}

func TestChunk_RowOutcomes(t *testing.T) {
	cases := []struct {
		name       string
		row        Submitted
		domains    []string
		outcome    user.ImportOutcome
		createErr  error
		wantResult Result
		wantCode   ReasonCode
		wantCalled bool
		wantRole   user.Role
		wantRel    bool
	}{
		{name: "requester", row: Submitted{Email: "a@example.com", DisplayName: "A", Role: "requester"}, outcome: user.ImportCreated, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleUser},
		{name: "staff, trimmed and upper case", row: Submitted{Email: " B@Example.com ", DisplayName: "B", Role: "STAFF "}, outcome: user.ImportCreated, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleStaff},
		{name: "blank role takes the default", row: Submitted{Email: "c@example.com", DisplayName: "C"}, outcome: user.ImportCreated, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleUser},
		{name: "a browser that sends admin is refused", row: Submitted{Email: "d@example.com", DisplayName: "D", Role: "admin"}, wantResult: ResultError, wantCode: ReasonRoleAdmin},
		{name: "an invalid address is refused", row: Submitted{Email: "nobody at all", DisplayName: "E", Role: "user"}, wantResult: ResultError, wantCode: ReasonInvalidEmail},
		{name: "an address off the list is refused", row: Submitted{Email: "f@other.example", DisplayName: "F", Role: "user"}, domains: []string{"example.com"}, wantResult: ResultError, wantCode: ReasonDomainNotAllowed},
		{name: "a live holder is exists", row: Submitted{Email: "g@example.com", DisplayName: "G", Role: "user"}, outcome: user.ImportExists, wantResult: ResultExists, wantCalled: true},
		{name: "a released holder is created, flagged", row: Submitted{Email: "h@example.com", DisplayName: "H", Role: "staff"}, outcome: user.ImportReleased, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleStaff, wantRel: true},
		{name: "a store failure is an error and the chunk goes on", row: Submitted{Email: "i@example.com", DisplayName: "I", Role: "user"}, createErr: errors.New("connection reset"), wantResult: ResultError, wantCode: ReasonFailed, wantCalled: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.accounts.fn = func(in user.ImportInput) (user.User, user.ImportOutcome, error) {
				if tc.createErr != nil {
					return user.User{}, "", tc.createErr
				}
				return user.User{ID: uuid.New(), Role: in.Role}, tc.outcome, nil
			}
			in := chunk(user.PasswordNone, tc.row)
			in.AllowedDomains = tc.domains
			res, err := f.service().Chunk(context.Background(), in)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Rows) != 1 {
				t.Fatalf("rows = %d", len(res.Rows))
			}
			got := res.Rows[0]
			if got.Result != tc.wantResult {
				t.Fatalf("result = %q, want %q (%s)", got.Result, tc.wantResult, got.Message)
			}
			if got.Reason != tc.wantCode {
				t.Fatalf("reason = %q, want %q", got.Reason, tc.wantCode)
			}
			if (len(f.accounts.seen) == 1) != tc.wantCalled {
				t.Fatalf("create called %d times, want called=%v", len(f.accounts.seen), tc.wantCalled)
			}
			if tc.wantRole != "" && got.Role != tc.wantRole {
				t.Fatalf("role = %q, want %q", got.Role, tc.wantRole)
			}
			if tc.wantResult == ResultCreated && got.UserID == uuid.Nil {
				t.Fatal("a created row must carry its account id")
			}
			if got.Released != tc.wantRel {
				t.Fatalf("released = %v, want %v", got.Released, tc.wantRel)
			}
		})
	}
}

// Chunk hands CreateImported the mode, the resolved role and the ids it was
// given, not the browser's raw values.
func TestChunk_PassesResolvedValuesToAccounts(t *testing.T) {
	f := newFixture()
	in := chunk(user.PasswordGenerated,
		Submitted{Line: 2, Email: " B@Example.com ", DisplayName: "  Bo Lee ", Role: "STAFF "},
		Submitted{Line: 3, Email: "c@example.com", DisplayName: "Cy", Role: "requester"},
		Submitted{Line: 4, Email: "d@example.com", DisplayName: "Di"},
	)
	in.DefaultRole = user.RoleStaff
	if _, err := f.service().Chunk(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if len(f.accounts.seen) != 3 {
		t.Fatalf("calls = %d", len(f.accounts.seen))
	}
	first := f.accounts.seen[0]
	if first.in.Email != "b@example.com" || first.in.DisplayName != "Bo Lee" || first.in.Role != user.RoleStaff {
		t.Fatalf("first call = %+v: the email, name and role must be the resolved ones", first.in)
	}
	for i, c := range f.accounts.seen {
		if c.in.Mode != user.PasswordGenerated {
			t.Fatalf("call %d: mode = %q, want generate", i, c.in.Mode)
		}
		if c.actor != in.ActorID || c.importID != in.ImportID {
			t.Fatalf("call %d: ids = %v %v, want the chunk's", i, c.actor, c.importID)
		}
	}
	if f.accounts.seen[1].in.Role != user.RoleUser {
		t.Fatalf("requester: role = %q, want user", f.accounts.seen[1].in.Role)
	}
	if f.accounts.seen[2].in.Role != user.RoleStaff {
		t.Fatalf("blank role: role = %q, want the chunk's default staff", f.accounts.seen[2].in.Role)
	}
}

func TestChunk_DuplicateInChunkIsExistsFromTheStore(t *testing.T) {
	f := newFixture()
	calls := 0
	f.accounts.fn = func(in user.ImportInput) (user.User, user.ImportOutcome, error) {
		calls++
		if calls == 1 {
			return user.User{ID: uuid.New(), Role: in.Role}, user.ImportCreated, nil
		}
		return user.User{}, user.ImportExists, nil
	}
	res, err := f.service().Chunk(context.Background(), chunk(user.PasswordNone,
		Submitted{Line: 2, Email: "dup@example.com", DisplayName: "One", Role: "user"},
		Submitted{Line: 3, Email: "DUP@example.com", DisplayName: "Two", Role: "user"},
	))
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows[0].Result != ResultCreated || res.Rows[1].Result != ResultExists {
		t.Fatalf("results = %q, %q", res.Rows[0].Result, res.Rows[1].Result)
	}
}

// The summary: flat counts, the created ids joined into one string, and the
// mode's name, all of which survive audit.Redact.
func TestChunk_SummaryEntryReadsBackThroughRedact(t *testing.T) {
	f := newFixture()
	f.accounts.fn = func(in user.ImportInput) (user.User, user.ImportOutcome, error) {
		switch in.Email {
		case "rel@example.com":
			return user.User{ID: uuid.New(), Role: in.Role}, user.ImportReleased, nil
		case "ex@example.com":
			return user.User{}, user.ImportExists, nil
		case "boom@example.com":
			return user.User{}, "", errors.New("connection reset")
		}
		return user.User{ID: uuid.New(), Role: in.Role}, user.ImportCreated, nil
	}
	in := chunk(user.PasswordGenerated,
		Submitted{Line: 2, Email: "u@example.com", DisplayName: "U", Role: "user"},
		Submitted{Line: 3, Email: "s@example.com", DisplayName: "S", Role: "staff"},
		Submitted{Line: 4, Email: "rel@example.com", DisplayName: "R", Role: "staff"},
		Submitted{Line: 5, Email: "ex@example.com", DisplayName: "X", Role: "user"},
		Submitted{Line: 6, Email: "bad", DisplayName: "B", Role: "user"},
		Submitted{Line: 7, Email: "boom@example.com", DisplayName: "Z", Role: "user"},
	)
	res, err := f.service().Chunk(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Counts
	if c.Created != 3 || c.Exists != 1 || c.Errors != 2 || c.Released != 1 || c.ByRole[user.RoleUser] != 1 || c.ByRole[user.RoleStaff] != 2 {
		t.Fatalf("counts = %+v", c)
	}
	if len(f.audit.entries) != 1 {
		t.Fatalf("audit entries = %d, want 1 summary", len(f.audit.entries))
	}
	e := f.audit.entries[0]
	if e.EntityType != "user_import" || e.EntityID != in.ImportID || e.Action != "users_imported" {
		t.Fatalf("summary = %s %s %s", e.EntityType, e.EntityID, e.Action)
	}
	if e.ActorID == nil || *e.ActorID != in.ActorID {
		t.Fatal("the summary names the administrator")
	}
	shown := shownSummary(t, e.After)
	want := map[string]string{
		"import_rows": "6", "import_created": "3", "import_exists": "1", "import_errors": "2", "import_released": "1",
		"import_role_user": "1", "import_role_staff": "2", "credential_mode": "generated",
	}
	for k, v := range want {
		if fmt.Sprint(shown[k]) != v {
			t.Errorf("%s = %v, want %s", k, shown[k], v)
		}
	}
	ids, _ := shown["import_user_ids"].(string)
	if n := len(strings.Split(ids, ",")); n != 3 {
		t.Errorf("import_user_ids holds %d ids, want the 3 created: %q", n, ids)
	}
	if shown["import_id"] != in.ImportID.String() {
		t.Errorf("import_id = %v, want the chunk's, so a search for it finds the summary", shown["import_id"])
	}
	if shown["notify"] != false {
		t.Errorf("notify = %v, want false, shown", shown["notify"])
	}
}

// The marker goes into every value an import row carries. Neither the audit
// entries nor the logs hold it, nor an "@"; a failed row is logged by its
// SQLSTATE and line number only.
func TestChunk_NoAddressNameOrPasswordInAuditOrLogs(t *testing.T) {
	const marker = "MARKER-9d2e"
	f := newFixture()
	f.accounts.fn = func(in user.ImportInput) (user.User, user.ImportOutcome, error) {
		if strings.HasPrefix(in.Email, "fail") {
			return user.User{}, "", stateErr{msg: "bad value " + marker, state: "23514"}
		}
		return user.User{ID: uuid.New(), Role: in.Role}, user.ImportCreated, nil
	}
	in := chunk(user.PasswordGenerated,
		Submitted{Line: 2, Email: marker + "@example.com", DisplayName: marker + " Name", Role: "user"},
		Submitted{Line: 3, Email: "fail" + marker + "@example.com", DisplayName: marker, Role: "staff"},
	)
	if _, err := f.service().Chunk(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(f.audit.entries)
	if err != nil {
		t.Fatal(err)
	}
	for where, text := range map[string]string{"audit": string(body), "logs": f.logs.String()} {
		for _, leak := range []string{marker, "@", "Name"} {
			if strings.Contains(text, leak) {
				t.Fatalf("%s carry %q: %s", where, leak, text)
			}
		}
	}
	if !strings.Contains(f.logs.String(), "23514") {
		t.Fatalf("the failed row is logged with its SQLSTATE: %s", f.logs.String())
	}
}

// The SQLSTATE is the one detail of a store error that is logged, and only for
// the rows that failed; the message is not.
func TestChunk_FailureLogsTheSQLStateAndLine(t *testing.T) {
	f := newFixture()
	f.accounts.fn = func(user.ImportInput) (user.User, user.ImportOutcome, error) {
		return user.User{}, "", stateErr{msg: "check violated", state: "23514"}
	}
	res, err := f.service().Chunk(context.Background(), chunk(user.PasswordNone, Submitted{Line: 7, Email: "x@example.com", DisplayName: "X", Role: "user"}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows[0].Result != ResultError || res.Rows[0].Reason != ReasonFailed {
		t.Fatalf("row = %+v", res.Rows[0])
	}
	logs := f.logs.String()
	if !strings.Contains(logs, "sqlstate=23514") || !strings.Contains(logs, "line=7") {
		t.Fatalf("logs = %q", logs)
	}
	if strings.Contains(logs, "check violated") {
		t.Fatalf("the store's message is logged: %q", logs)
	}
}

// The time budget stops a chunk between rows. Each create moves the clock on by
// ten seconds, so with a budget of twenty-five seconds the fourth row is not
// attempted. The rows that ran are in the result, the summary says so, and the
// error is ErrTimeBudget, which the HTTP layer answers as a partial 200.
func TestChunk_TimeBudgetStopsBetweenRows(t *testing.T) {
	f := newFixture()
	start := time.Unix(1_700_000_000, 0)
	clock := start
	f.now = func() time.Time { return clock }
	f.budget = 25 * time.Second
	f.accounts.onCall = func() { clock = clock.Add(10 * time.Second) }

	res, err := f.service().Chunk(context.Background(), chunk(user.PasswordNone, rowsN(5)...))
	if !errors.Is(err, ErrTimeBudget) {
		t.Fatalf("err = %v, want ErrTimeBudget", err)
	}
	if len(res.Rows) != 3 || len(f.accounts.seen) != 3 {
		t.Fatalf("rows = %d, creates = %d: want three rows run and the rest not attempted", len(res.Rows), len(f.accounts.seen))
	}
	if res.Counts.Created != 3 {
		t.Fatalf("created = %d, want 3", res.Counts.Created)
	}
	if len(f.audit.entries) != 1 || f.audit.entries[0].After["import_rows"] != 3 {
		t.Fatal("the summary is written for the rows that ran")
	}
}

// A chunk within the budget runs to the end, and the default budget is
// DefaultBudget.
func TestChunk_TimeBudgetDefaults(t *testing.T) {
	f := newFixture()
	svc := f.service()
	if svc.d.Budget != DefaultBudget {
		t.Fatalf("budget = %v, want %v", svc.d.Budget, DefaultBudget)
	}
	res, err := svc.Chunk(context.Background(), chunk(user.PasswordNone, rowsN(3)...))
	if err != nil || len(res.Rows) != 3 {
		t.Fatalf("rows = %d, err = %v", len(res.Rows), err)
	}
}

func TestChunk_CancelStopsBetweenRows(t *testing.T) {
	f := newFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.accounts.onCall = cancel
	res, err := f.service().Chunk(ctx, chunk(user.PasswordNone, rowsN(3)...))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(res.Rows) != 1 || len(f.accounts.seen) != 1 {
		t.Fatalf("rows = %d, creates = %d: the chunk must stop after the row in flight", len(res.Rows), len(f.accounts.seen))
	}
	if len(f.audit.entries) != 1 || f.audit.entries[0].After["import_rows"] != 1 {
		t.Fatal("the summary is written for the rows that ran")
	}
}

func TestChunk_SummaryFailureIsLoggedNotReturned(t *testing.T) {
	f := newFixture()
	f.audit.err = stateErr{msg: "audit store down", state: "08006"}
	res, err := f.service().Chunk(context.Background(), chunk(user.PasswordNone, rowsN(1)...))
	if err != nil {
		t.Fatalf("a failed summary write must not fail the chunk: %v", err)
	}
	if res.Counts.Created != 1 {
		t.Fatal("the accounts were created")
	}
	logs := f.logs.String()
	if !strings.Contains(logs, "writing import summary failed") || !strings.Contains(logs, "sqlstate=08006") {
		t.Fatalf("logs = %q", logs)
	}
}

// Notify reaches every row's create, and the summary records it.
func TestChunk_NotifyIsPassedToEveryRowAndRecorded(t *testing.T) {
	for _, notify := range []bool{true, false} {
		t.Run(fmt.Sprint(notify), func(t *testing.T) {
			f := newFixture()
			f.emailOn = true
			in := chunk(user.PasswordNone, rowsN(2)...)
			in.Notify = notify
			if _, err := f.service().Chunk(context.Background(), in); err != nil {
				t.Fatal(err)
			}
			for _, c := range f.accounts.seen {
				if c.in.Notify != notify {
					t.Fatalf("row notify = %v, want %v", c.in.Notify, notify)
				}
			}
			if got := shownSummary(t, f.audit.entries[0].After)["notify"]; got != notify {
				t.Fatalf("summary notify = %v", got)
			}
		})
	}
}
