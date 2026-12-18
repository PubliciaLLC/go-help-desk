package userimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// fakeAccounts answers CreateImported. fn decides each call; nil creates.
type fakeAccounts struct {
	calls []user.ImportInput
	fn    func(in user.ImportInput) (user.User, user.ImportOutcome, error)
}

func (f *fakeAccounts) CreateImported(_ context.Context, in user.ImportInput, _, _ uuid.UUID) (user.User, user.ImportOutcome, error) {
	f.calls = append(f.calls, in)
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

type fixture struct {
	accounts *fakeAccounts
	audit    *fakeAudit
	logs     *bytes.Buffer
	saml     bool
	sso      bool
	emailOn  bool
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

func TestChunk_Size(t *testing.T) {
	cases := []struct {
		name    string
		rows    int
		wantErr bool
	}{
		{"no rows", 0, true},
		{"one row", 1, false},
		{"fifty rows", 50, false},
		{"fifty-one rows", 51, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			_, err := f.service().Chunk(context.Background(), chunk(user.PasswordNone, rowsN(tc.rows)...))
			if tc.wantErr {
				if !errors.Is(err, ErrChunkSize) {
					t.Fatalf("err = %v, want ErrChunkSize", err)
				}
				if len(f.accounts.calls) != 0 || len(f.audit.entries) != 0 {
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
			if len(f.accounts.calls) != 0 {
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
			if len(f.accounts.calls) != 0 {
				t.Fatal("email off must refuse before anything is written")
			}
			continue
		}
		if err != nil {
			t.Fatalf("email on: %v", err)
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
	}{
		{name: "requester", row: Submitted{Email: "a@example.com", DisplayName: "A", Role: "requester"}, outcome: user.ImportCreated, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleUser},
		{name: "staff, trimmed and upper case", row: Submitted{Email: " B@Example.com ", DisplayName: "B", Role: "STAFF "}, outcome: user.ImportCreated, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleStaff},
		{name: "blank role takes the default", row: Submitted{Email: "c@example.com", DisplayName: "C"}, outcome: user.ImportCreated, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleUser},
		{name: "a browser that sends admin is refused", row: Submitted{Email: "d@example.com", DisplayName: "D", Role: "admin"}, wantResult: ResultError, wantCode: ReasonRoleAdmin},
		{name: "an invalid address is refused", row: Submitted{Email: "nobody at all", DisplayName: "E", Role: "user"}, wantResult: ResultError, wantCode: ReasonInvalidEmail},
		{name: "an address off the list is refused", row: Submitted{Email: "f@other.example", DisplayName: "F", Role: "user"}, domains: []string{"example.com"}, wantResult: ResultError, wantCode: ReasonDomainNotAllowed},
		{name: "a live holder is exists", row: Submitted{Email: "g@example.com", DisplayName: "G", Role: "user"}, outcome: user.ImportExists, wantResult: ResultExists, wantCalled: true},
		{name: "a released holder is created", row: Submitted{Email: "h@example.com", DisplayName: "H", Role: "staff"}, outcome: user.ImportReleased, wantResult: ResultCreated, wantCalled: true, wantRole: user.RoleStaff},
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
			if (len(f.accounts.calls) == 1) != tc.wantCalled {
				t.Fatalf("create called %d times, want called=%v", len(f.accounts.calls), tc.wantCalled)
			}
			if tc.wantRole != "" && got.Role != tc.wantRole {
				t.Fatalf("role = %q, want %q", got.Role, tc.wantRole)
			}
			if tc.wantResult == ResultCreated && got.UserID == uuid.Nil {
				t.Fatal("a created row must carry its account id")
			}
			if tc.name == "a released holder is created" && !got.Released {
				t.Fatal("a released holder must be flagged")
			}
		})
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

// The summary: counts, by role among the created rows, and the account ids.
func TestChunk_SummaryEntry(t *testing.T) {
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
	want := Counts{Created: 3, Exists: 1, Errors: 2, Released: 1, ByRole: map[user.Role]int{user.RoleUser: 1, user.RoleStaff: 2}}
	if res.Counts.Created != want.Created || res.Counts.Exists != want.Exists || res.Counts.Errors != want.Errors ||
		res.Counts.Released != want.Released || res.Counts.ByRole[user.RoleUser] != 1 || res.Counts.ByRole[user.RoleStaff] != 2 {
		t.Fatalf("counts = %+v, want %+v", res.Counts, want)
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
	if e.After["rows"] != 6 || e.After["created"] != 3 || e.After["exists"] != 1 || e.After["error"] != 2 || e.After["released"] != 1 {
		t.Fatalf("summary counts = %v", e.After)
	}
	byRole, ok := e.After["by_role"].(map[string]int)
	if !ok || byRole["user"] != 1 || byRole["staff"] != 2 {
		t.Fatalf("by_role = %v", e.After["by_role"])
	}
	ids, ok := e.After["user_ids"].([]string)
	if !ok || len(ids) != 3 {
		t.Fatalf("user_ids = %v", e.After["user_ids"])
	}
	if e.After["password_mode"] != "generate" {
		t.Fatalf("password_mode = %v", e.After["password_mode"])
	}
}

// The marker goes into every value an import row carries. The audit entries
// and the logs hold none of it, and no "@"; a row's failure is logged by line
// number only.
func TestChunk_NoAddressNameOrPasswordInAuditOrLogs(t *testing.T) {
	const marker = "MARKER-9d2e"
	f := newFixture()
	f.accounts.fn = func(in user.ImportInput) (user.User, user.ImportOutcome, error) {
		if strings.HasPrefix(in.Email, "fail") {
			return user.User{}, "", errors.New("store said " + marker)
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
	for _, leak := range []string{marker, "@", "Name"} {
		if strings.Contains(string(body), leak) {
			t.Fatalf("audit carries %q: %s", leak, body)
		}
		if strings.Contains(f.logs.String(), leak) {
			t.Fatalf("logs carry %q: %s", leak, f.logs.String())
		}
	}
}

func TestChunk_CancelStopsBetweenRows(t *testing.T) {
	f := newFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.accounts.fn = func(in user.ImportInput) (user.User, user.ImportOutcome, error) {
		cancel()
		return user.User{ID: uuid.New(), Role: in.Role}, user.ImportCreated, nil
	}
	res, err := f.service().Chunk(ctx, chunk(user.PasswordNone, rowsN(3)...))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(res.Rows) != 1 || len(f.accounts.calls) != 1 {
		t.Fatalf("rows = %d, creates = %d: the chunk must stop after the row in flight", len(res.Rows), len(f.accounts.calls))
	}
	if len(f.audit.entries) != 1 {
		t.Fatal("the summary is written for the rows that ran")
	}
	if got := f.audit.entries[0].After["rows"]; got != 1 {
		t.Fatalf("summary rows = %v, want 1", got)
	}
}

func TestChunk_SummaryFailureIsLoggedNotReturned(t *testing.T) {
	f := newFixture()
	f.audit.err = errors.New("audit store down")
	res, err := f.service().Chunk(context.Background(), chunk(user.PasswordNone, rowsN(1)...))
	if err != nil {
		t.Fatalf("a failed summary write must not fail the chunk: %v", err)
	}
	if res.Counts.Created != 1 {
		t.Fatal("the accounts were created")
	}
	if !strings.Contains(f.logs.String(), "writing import summary failed") {
		t.Fatalf("logs = %q", f.logs.String())
	}
}
