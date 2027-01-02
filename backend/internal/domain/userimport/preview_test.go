package userimport

import (
	"context"
	"errors"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func parsedRows(rows ...Row) Parsed { return Parsed{Delimiter: ',', Rows: rows} }

func okRow(line int, email string, role user.Role) Row {
	return Row{Line: line, Email: email, DisplayName: "P", Role: role, Result: ResultCreated}
}

// Preview says what a confirm would do: a live holder exists, a deleted one is
// replaced, a refused row is left as the parser said and never looked up. Every
// address is asked about in one lookup.
func TestPreview_ClassifiesRowsAndCounts(t *testing.T) {
	f := newFixture()
	f.accounts.holders = map[string]user.Holder{"live@x.test": user.HolderLive, "gone@x.test": user.HolderDeleted}
	got, err := f.service().Preview(context.Background(), parsedRows(
		okRow(2, "new@x.test", user.RoleUser),
		okRow(3, "live@x.test", user.RoleUser),
		okRow(4, "gone@x.test", user.RoleStaff),
		Row{Line: 5, Email: "bad", Result: ResultError, Code: ReasonInvalidEmail, Reason: "not an address"},
	))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		result   Result
		replaces bool
	}{{ResultCreated, false}, {ResultExists, false}, {ResultCreated, true}, {ResultError, false}}
	for i, w := range want {
		r := got.Rows[i]
		if r.Result != w.result || r.ReplacesDeleted != w.replaces {
			t.Errorf("row %d: result %q replaces %v, want %q %v", i, r.Result, r.ReplacesDeleted, w.result, w.replaces)
		}
	}
	c := got.Counts
	if c.Created != 2 || c.Exists != 1 || c.Errors != 1 || c.ByRole[user.RoleUser] != 1 || c.ByRole[user.RoleStaff] != 1 {
		t.Errorf("counts = %+v", c)
	}
	if len(f.accounts.lookups) != 1 || len(f.accounts.lookups[0]) != 3 {
		t.Errorf("lookups = %v: one, without the refused row", f.accounts.lookups)
	}
	if got.Rows[1].Reason == "" {
		t.Error("an existing row says why")
	}
	if len(f.accounts.batches) != 0 {
		t.Error("a preview writes nothing")
	}
}

// A lookup failure refuses the whole preview, and the error that comes out does
// not carry the store's text, which can quote an address.
func TestPreview_LookupFailureNeverQuotesTheAddress(t *testing.T) {
	f := newFixture()
	f.accounts.lookErr = stateErr{msg: "user by email secret@x.test: broken", state: "57014"}
	_, err := f.service().Preview(context.Background(), parsedRows(okRow(7, "secret@x.test", user.RoleUser)))
	if err == nil {
		t.Fatal("want an error")
	}
	if got := err.Error(); got != "looking up the file's addresses: SQLSTATE 57014" {
		t.Fatalf("error = %q", got)
	}
}

// Options answers which modes can be offered and whether mail can be sent. A
// setting that cannot be read is an error, never "available".
func TestOptions(t *testing.T) {
	f := newFixture()
	f.saml, f.sso, f.emailOn = true, true, true
	o, err := f.service().Options(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if o.Choose.Available || o.Choose.Why == "" || o.Generate.Available || o.Generate.Why == "" || !o.None.Available || o.None.Why != "" || !o.EmailEnabled {
		t.Fatalf("options = %+v", o)
	}

	boom := errors.New("settings unreadable")
	fail := func(context.Context) (bool, error) { return false, boom }
	for name, mutate := range map[string]func(*Deps){
		"saml":  func(d *Deps) { d.SAMLRequired = fail },
		"sso":   func(d *Deps) { d.SSOAvailable = fail },
		"email": func(d *Deps) { d.EmailOn = fail },
	} {
		s := newFixture().service()
		mutate(&s.d)
		if _, err := s.Options(context.Background()); !errors.Is(err, boom) {
			t.Errorf("%s: err = %v, want the read failure", name, err)
		}
	}
}
