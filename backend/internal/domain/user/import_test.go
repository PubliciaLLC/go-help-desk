package user

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// impStore answers ImportUsers and nothing else; any other Store method is a
// nil call and panics, which a test here must not reach.
type impStore struct {
	Store
	// outcome decides what happens to an account; nil creates it.
	outcome func(u User) Imported
	err     error

	got     []User
	mail    []notification.NewRow
	entries []audit.Entry
}

func (f *impStore) ImportUsers(_ context.Context, users []User, finish ImportFinish) ([]Imported, error) {
	f.got = users
	if f.err != nil {
		return nil, f.err
	}
	out := make([]Imported, len(users))
	for i, u := range users {
		out[i] = Imported{UserID: u.ID, Outcome: ImportCreated}
		if f.outcome != nil {
			out[i] = f.outcome(u)
			out[i].UserID = u.ID
		}
	}
	var err error
	f.mail, f.entries, err = finish(out)
	return out, err
}

// shownAfter is what an administrator sees of an entry's After: the JSON round
// trip the database makes, then audit.Redact.
func shownAfter(t *testing.T, after map[string]any) map[string]any {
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

func impService(st *impStore) *Service {
	return NewService(st, func(Role) []string { return nil }, WithBcryptCost(4))
}

func impBatch(mode PasswordMode, rows ...ImportRow) ImportBatch {
	return ImportBatch{ActorID: uuid.New(), ImportID: uuid.New(), Mode: mode, Rows: rows}
}

func impRow(email string, role Role) ImportRow {
	return ImportRow{Email: email, DisplayName: "New Person", Role: role}
}

// The store gets the accounts in address order, and the answers come back in the
// caller's.
func TestImport_SortsByAddressAndAnswersInRowOrder(t *testing.T) {
	st := &impStore{outcome: func(u User) Imported {
		if u.Email == "a@example.com" {
			return Imported{Outcome: ImportExists}
		}
		return Imported{Outcome: ImportCreated}
	}}
	var seen []Imported
	b := impBatch(PasswordNone, impRow("C@Example.com", RoleUser), impRow("a@example.com", RoleUser), impRow("b@example.com", RoleStaff))
	b.Summary = func(done []Imported) audit.Entry {
		seen = done
		return audit.Entry{Action: "users_imported"}
	}
	done, err := impService(st).Import(context.Background(), b)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, u := range st.got {
		order = append(order, u.Email)
	}
	if !slices.Equal(order, []string{"a@example.com", "b@example.com", "c@example.com"}) {
		t.Fatalf("store order = %v", order)
	}
	for _, d := range [][]Imported{done, seen} {
		if d[0].UserID != st.got[2].ID || d[1].Outcome != ImportExists || d[2].UserID != st.got[1].ID {
			t.Fatalf("answers = %+v", d)
		}
	}
	if last := st.entries[len(st.entries)-1]; last.Action != "users_imported" {
		t.Fatalf("the summary is written with the accounts: %+v", st.entries)
	}
}

// Only a created account gets mail and entries; a released one gets the release
// pair as well.
func TestImport_MailAndEntriesForCreatedAccountsOnly(t *testing.T) {
	old := uuid.New()
	st := &impStore{outcome: func(u User) Imported {
		switch u.Email {
		case "a@example.com":
			return Imported{Outcome: ImportExists}
		case "b@example.com":
			return Imported{Outcome: ImportRejected, SQLState: "23514"}
		case "c@example.com":
			return Imported{Outcome: ImportReleased, Released: []uuid.UUID{old}}
		}
		return Imported{Outcome: ImportCreated}
	}}
	b := impBatch(PasswordNone, impRow("a@example.com", RoleUser), impRow("b@example.com", RoleUser),
		impRow("c@example.com", RoleUser), impRow("d@example.com", RoleStaff))
	b.Notify = true
	if _, err := impService(st).Import(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	var actions []string
	ids := map[uuid.UUID]bool{}
	for _, e := range st.entries {
		actions = append(actions, e.Action)
		if e.ID == uuid.Nil || ids[e.ID] || e.ActorID == nil || *e.ActorID != b.ActorID {
			t.Fatalf("entry = %+v", e)
		}
		ids[e.ID] = true
	}
	want := []string{"email_released", "replaced_deleted_user", "user_created", "user_created"}
	if !slices.Equal(actions, want) {
		t.Fatalf("actions = %v, want %v", actions, want)
	}
	if st.entries[0].EntityID != old || st.entries[1].EntityID != st.got[2].ID {
		t.Fatalf("release pair = %+v", st.entries[:2])
	}
	if len(st.mail) != 2 {
		t.Fatalf("queued %d, want one per created account", len(st.mail))
	}
	for i, want := range []User{st.got[2], st.got[3]} {
		row := st.mail[i]
		ev, err := notification.DecodeEvent(row.Event)
		if err != nil {
			t.Fatal(err)
		}
		if row.Channel != notification.ChannelWelcome || ev.Type != notification.EventAccountCreated ||
			ev.Payload["user_id"] != want.ID.String() || ev.Payload["sso"] != true {
			t.Fatalf("mail = %s %s %v", row.Channel, ev.Type, ev.Payload)
		}
		if strings.Contains(string(row.Event), "@") || strings.Contains(string(row.Event), "New Person") {
			t.Fatalf("the queued event carries a value: %s", row.Event)
		}
	}
}

// No mode stores a password. Choose and Generate grant the permission to choose
// a first one; None (single sign-on) does not. Nothing is hashed or compared: a cost
// bcrypt refuses makes any hash an error.
func TestImport_PasswordModes(t *testing.T) {
	for _, tc := range []struct {
		mode        PasswordMode
		wantPending bool
		wantAuth    string
	}{
		{PasswordNone, false, "none"},
		{PasswordChoose, true, "local"},
		{PasswordGenerate, true, "local"},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			st := &impStore{}
			s := impService(st)
			s.hashCost = bcrypt.MaxCost + 1
			s.compare = func(_, _ []byte) error { t.Fatal("an import compared a password"); return nil }
			b := impBatch(tc.mode, impRow("p@example.com", RoleStaff))
			if _, err := s.Import(context.Background(), b); err != nil {
				t.Fatal(err)
			}
			if st.got[0].PasswordHash != "" || st.got[0].FirstPasswordAllowed != tc.wantPending {
				t.Fatalf("stored = %+v", st.got[0])
			}
			// Generate's password only reaches the person by mail, so it is
			// queued whatever the batch says.
			if wantMail := tc.mode == PasswordGenerate; (len(st.mail) != 0) != wantMail {
				t.Fatalf("mail = %d rows", len(st.mail))
			}
			shown := shownAfter(t, st.entries[0].After)
			want := map[string]any{"role": "staff", "auth": tc.wantAuth, "import_id": b.ImportID.String()}
			if len(shown) != len(want) || shown["role"] != want["role"] || shown["auth"] != want["auth"] || shown["import_id"] != want["import_id"] {
				t.Fatalf("shown = %v, want %v", shown, want)
			}
		})
	}
}

func TestImport_Refusals(t *testing.T) {
	boom := errors.New("connection reset")
	for _, tc := range []struct {
		name     string
		b        ImportBatch
		storeErr error
		want     error
	}{
		{"an administrator", impBatch(PasswordNone, impRow("a@example.com", RoleAdmin)), nil, ErrValidation},
		{"an unknown role", impBatch(PasswordNone, impRow("a@example.com", "boss")), nil, ErrValidation},
		{"an unknown mode", impBatch("bogus", impRow("a@example.com", RoleUser)), nil, ErrImportPasswordMode},
		{"not an address", impBatch(PasswordNone, impRow("nobody", RoleUser)), nil, ErrValidation},
		{"a store failure", impBatch(PasswordNone, impRow("a@example.com", RoleUser)), boom, boom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &impStore{err: tc.storeErr}
			done, err := impService(st).Import(context.Background(), tc.b)
			if !errors.Is(err, tc.want) || done != nil {
				t.Fatalf("done = %v, err = %v, want %v", done, err, tc.want)
			}
			if tc.storeErr == nil && st.got != nil {
				t.Fatal("a refused batch reached the store")
			}
		})
	}
}

// Generate's queued mail says to issue a password, and holds no secret.
func TestImport_GenerateQueuesATemporaryPasswordMail(t *testing.T) {
	st := &impStore{}
	if _, err := impService(st).Import(context.Background(), impBatch(PasswordGenerate, impRow("p@example.com", RoleUser))); err != nil {
		t.Fatal(err)
	}
	if len(st.mail) != 1 {
		t.Fatalf("mail = %d rows", len(st.mail))
	}
	ev, err := notification.DecodeEvent(st.mail[0].Event)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"user_id": st.got[0].ID.String(), "sso": false, "temporary_password": true}
	if !maps.Equal(ev.Payload, want) {
		t.Fatalf("payload = %v, want %v", ev.Payload, want)
	}
}
