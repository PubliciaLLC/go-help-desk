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

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// fakeAccounts answers ImportHolders and Import. result decides each account's
// outcome; nil creates. It keeps what it was handed, and the summary entry the
// batch built from the results.
type fakeAccounts struct {
	batches []user.ImportBatch
	result  func(r user.ImportRow) user.Imported
	err     error
	summary audit.Entry

	// holders answers ImportHolders, and lookups counts its calls.
	holders map[string]user.Holder
	lookups [][]string
	lookErr error
}

func (f *fakeAccounts) ImportHolders(_ context.Context, emails []string) (map[string]user.Holder, error) {
	f.lookups = append(f.lookups, emails)
	return f.holders, f.lookErr
}

func (f *fakeAccounts) Import(_ context.Context, b user.ImportBatch) ([]user.Imported, error) {
	f.batches = append(f.batches, b)
	if f.err != nil {
		return nil, f.err
	}
	out := make([]user.Imported, len(b.Rows))
	for i, r := range b.Rows {
		out[i] = user.Imported{UserID: uuid.New(), Outcome: user.ImportCreated}
		if f.result != nil {
			out[i] = f.result(r)
		}
	}
	f.summary = b.Summary(out)
	return out, nil
}

// stateErr is a store failure that names its SQLSTATE, as a driver's does, and
// whose message quotes a value.
type stateErr struct{ msg, state string }

func (e stateErr) Error() string    { return e.msg }
func (e stateErr) SQLState() string { return e.state }

type fixture struct {
	accounts *fakeAccounts
	logs     *bytes.Buffer
	saml     bool
	sso      bool
	emailOn  bool
}

func (f *fixture) service() *Service {
	return NewService(Deps{
		Accounts:     f.accounts,
		Log:          slog.New(slog.NewTextHandler(f.logs, nil)),
		EmailOn:      func(context.Context) (bool, error) { return f.emailOn, nil },
		SAMLRequired: func(context.Context) (bool, error) { return f.saml, nil },
		SSOAvailable: func(context.Context) (bool, error) { return f.sso, nil },
	})
}

func newFixture() *fixture {
	return &fixture{accounts: &fakeAccounts{}, logs: &bytes.Buffer{}, sso: true}
}

// file parses a CSV of rows under the header, as the server does.
func file(t *testing.T, rows ...string) Parsed {
	t.Helper()
	p, err := Parse(strings.NewReader("email,display_name,role\n"+strings.Join(rows, "\n")+"\n"), user.RoleUser, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func confirm(mode user.PasswordMode, p Parsed) Input {
	return Input{ActorID: uuid.New(), Mode: mode, File: p}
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

func TestConfirm_Refusals(t *testing.T) {
	cases := []struct {
		name    string
		mode    user.PasswordMode
		actor   bool
		notify  bool
		saml    bool
		sso     bool
		emailOn bool
		wantErr error
	}{
		{name: "choose with SAML required", mode: user.PasswordChoose, actor: true, saml: true, sso: true, wantErr: ErrModeUnavailable},
		{name: "none with no SSO", mode: user.PasswordNone, actor: true, wantErr: ErrModeUnavailable},
		{name: "an unknown mode", mode: "bogus", actor: true, sso: true, wantErr: user.ErrImportPasswordMode},
		{name: "no administrator", mode: user.PasswordNone, sso: true, wantErr: ErrMissingActor},
		{name: "notify with email off", mode: user.PasswordNone, actor: true, sso: true, notify: true, wantErr: ErrEmailDisabled},
		{name: "choose with no SSO", mode: user.PasswordChoose, actor: true},
		{name: "none with SAML required and SSO", mode: user.PasswordNone, actor: true, saml: true, sso: true},
		{name: "generate with SAML required", mode: user.PasswordGenerate, actor: true, saml: true, emailOn: true, notify: true, wantErr: ErrModeUnavailable},
		{name: "generate with email off", mode: user.PasswordGenerate, actor: true, notify: true, wantErr: ErrModeUnavailable},
		{name: "generate with email on", mode: user.PasswordGenerate, actor: true, notify: true, emailOn: true},
		{name: "notify with email on", mode: user.PasswordNone, actor: true, sso: true, notify: true, emailOn: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture()
			f.saml, f.sso, f.emailOn = tc.saml, tc.sso, tc.emailOn
			in := confirm(tc.mode, file(t, "a@example.com,A"))
			in.Notify = tc.notify
			if !tc.actor {
				in.ActorID = uuid.Nil
			}
			_, err := f.service().Confirm(context.Background(), in)
			if tc.wantErr == nil {
				if err != nil || len(f.accounts.batches) != 1 || f.accounts.batches[0].Notify != tc.notify {
					t.Fatalf("err = %v, batches = %+v", err, f.accounts.batches)
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if len(f.accounts.batches) != 0 {
				t.Fatal("a refused call must write nothing")
			}
		})
	}
}

// The whole file goes to the store in one call, with no limit on its rows, and
// the rows the parser refused are answered without being sent.
func TestConfirm_SendsEveryGoodRowOnce(t *testing.T) {
	f := newFixture()
	rows := []string{"bad,B", "a@example.com,A,staff", "A@example.com,Again"}
	for i := range 5000 {
		rows = append(rows, fmt.Sprintf("r%d@example.com,R", i))
	}
	res, err := f.service().Confirm(context.Background(), confirm(user.PasswordChoose, file(t, rows...)))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.accounts.batches) != 1 {
		t.Fatalf("batches = %d, want 1", len(f.accounts.batches))
	}
	b := f.accounts.batches[0]
	if len(b.Rows) != 5001 || b.Rows[0].Email != "a@example.com" || b.Rows[0].Role != user.RoleStaff {
		t.Fatalf("rows = %d, first = %+v", len(b.Rows), b.Rows[0])
	}
	if b.ImportID == uuid.Nil || b.Mode != user.PasswordChoose {
		t.Fatalf("batch = %v %q", b.ImportID, b.Mode)
	}
	if len(res.Rows) != len(rows) || res.Rows[0].Reason != ReasonInvalidEmail || res.Rows[2].Reason != ReasonDuplicate {
		t.Fatalf("rows = %d %+v %+v", len(res.Rows), res.Rows[0], res.Rows[2])
	}
	if res.Rows[1].Result != ResultCreated || res.Rows[1].UserID == uuid.Nil || res.Rows[1].Line != 3 {
		t.Fatalf("row = %+v", res.Rows[1])
	}
}

// Every outcome, and the summary: flat counts that survive audit.Redact.
func TestConfirm_OutcomesCountsAndSummary(t *testing.T) {
	f := newFixture()
	f.emailOn = true
	f.accounts.result = func(r user.ImportRow) user.Imported {
		switch r.Email {
		case "rel@example.com":
			return user.Imported{UserID: uuid.New(), Outcome: user.ImportReleased}
		case "ex@example.com":
			return user.Imported{UserID: uuid.New(), Outcome: user.ImportExists}
		case "boom@example.com":
			return user.Imported{UserID: uuid.New(), Outcome: user.ImportRejected, SQLState: "23514", Constraint: "users_role_check"}
		}
		return user.Imported{UserID: uuid.New(), Outcome: user.ImportCreated}
	}
	in := confirm(user.PasswordChoose, file(t,
		"u@example.com,U", "s@example.com,S,staff", "rel@example.com,R,staff",
		"ex@example.com,X", "bad,B", "boom@example.com,Z"))
	in.Notify = true
	res, err := f.service().Confirm(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Counts
	if c.Created != 3 || c.Exists != 1 || c.Errors != 2 || c.Released != 1 || c.ByRole[user.RoleUser] != 1 || c.ByRole[user.RoleStaff] != 2 {
		t.Fatalf("counts = %+v", c)
	}
	boom := res.Rows[5]
	if boom.Result != ResultError || boom.Reason != ReasonRejected || boom.Message != "the database refused this row" || boom.UserID != uuid.Nil {
		t.Fatalf("rejected row = %+v", boom)
	}
	if res.Rows[3].Result != ResultExists || res.Rows[3].UserID != uuid.Nil {
		t.Fatalf("exists row = %+v", res.Rows[3])
	}
	if !res.Rows[2].Released || res.Rows[2].Result != ResultCreated {
		t.Fatalf("released row = %+v", res.Rows[2])
	}

	e := f.accounts.summary
	importID := f.accounts.batches[0].ImportID
	if e.EntityType != "user_import" || e.EntityID != importID || e.Action != "users_imported" || e.ID == uuid.Nil {
		t.Fatalf("summary = %s %s %s", e.EntityType, e.EntityID, e.Action)
	}
	if e.ActorID == nil || *e.ActorID != in.ActorID {
		t.Fatal("the summary names the administrator")
	}
	shown := shownSummary(t, e.After)
	want := map[string]string{
		"import_rows": "6", "import_created": "3", "import_exists": "1", "import_errors": "2", "import_released": "1",
		"import_role_user": "1", "import_role_staff": "2", "credential_mode": "choose",
		"notify": "true", "import_id": importID.String(),
	}
	for k, v := range want {
		if fmt.Sprint(shown[k]) != v {
			t.Errorf("%s = %v, want %s", k, shown[k], v)
		}
	}
	if len(e.After) != len(want) {
		t.Errorf("the summary holds %v", e.After)
	}

	// A refused row is logged by line, SQLSTATE and constraint, never a value.
	logs := f.logs.String()
	for _, s := range []string{"line=7", "sqlstate=23514", "constraint=users_role_check"} {
		if !strings.Contains(logs, s) {
			t.Errorf("logs lack %s: %s", s, logs)
		}
	}
	if strings.Contains(logs, "boom") || strings.Contains(logs, "@") {
		t.Errorf("logs carry a value: %s", logs)
	}
}

// A store failure fails the whole call, and the error carries the SQLSTATE but
// never the driver's message, which can quote a row.
func TestConfirm_StoreFailure(t *testing.T) {
	f := newFixture()
	f.accounts.err = stateErr{msg: "secret@example.com broke", state: "57014"}
	res, err := f.service().Confirm(context.Background(), confirm(user.PasswordNone, file(t, "secret@example.com,S")))
	if err == nil || len(res.Rows) != 0 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if got := err.Error(); got != "importing the file: SQLSTATE 57014" {
		t.Fatalf("error = %q", got)
	}

	f.accounts.err = fmt.Errorf("stopped: %w", context.Canceled)
	if _, err := f.service().Confirm(context.Background(), confirm(user.PasswordNone, file(t, "a@example.com,A"))); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the context's", err)
	}
}

func TestModePredicates_Reasons(t *testing.T) {
	if ok, why := ChooseAvailable(true); ok || why == "" {
		t.Fatalf("ChooseAvailable(saml required) = %v, %q", ok, why)
	}
	if ok, _ := ChooseAvailable(false); !ok {
		t.Fatal("ChooseAvailable without SAML required must be offered")
	}
	for _, tc := range []struct{ saml, mail, ok bool }{{false, true, true}, {true, true, false}, {false, false, false}, {true, false, false}} {
		if ok, why := GenerateAvailable(tc.saml, tc.mail); ok != tc.ok || (why == "") != tc.ok {
			t.Fatalf("GenerateAvailable(%v, %v) = %v, %q", tc.saml, tc.mail, ok, why)
		}
	}
	if ok, why := NoneAvailable(false); ok || why == "" {
		t.Fatalf("NoneAvailable(no SSO) = %v, %q", ok, why)
	}
	if ok, _ := NoneAvailable(true); !ok {
		t.Fatal("NoneAvailable with SSO must be offered")
	}
}

// Generate always notifies, and the summary says so.
func TestConfirm_GenerateNotifiesWhateverTheCallerSaid(t *testing.T) {
	f := newFixture()
	f.emailOn = true
	if _, err := f.service().Confirm(context.Background(), confirm(user.PasswordGenerate, file(t, "a@example.com,A"))); err != nil {
		t.Fatal(err)
	}
	if !f.accounts.batches[0].Notify {
		t.Fatal("generate imported without mail")
	}
	shown := shownSummary(t, f.accounts.summary.After)
	if shown["credential_mode"] != "generate" || shown["notify"] != true {
		t.Fatalf("summary = %v", shown)
	}
}
