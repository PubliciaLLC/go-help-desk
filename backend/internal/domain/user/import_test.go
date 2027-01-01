package user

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
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// impStore answers CreateReleasingDeleted and nothing else; any other Store
// method is a nil call and panics, which a test here must not reach.
type impStore struct {
	Store
	released []uuid.UUID
	err      error
	got      []User
	// holder, when set, is the account already holding the address.
	holder *User
	looked int
	queued []notification.NewRow
}

func (f *impStore) CreateReleasingDeleted(_ context.Context, u User, _ ReleaseScope, queue ...notification.NewRow) ([]uuid.UUID, error) {
	f.got = append(f.got, u)
	f.queued = append(f.queued, queue...)
	return f.released, f.err
}

func (f *impStore) GetByEmailAnyState(_ context.Context, _ string) (User, error) {
	f.looked++
	if f.holder == nil {
		return User{}, ErrNotFound
	}
	return *f.holder, nil
}

// impMarkerSource is a password source that returns the known marker.
const impMarker = "MARKER-pw-41c9-Zq"

func impMarkerSource() func() (string, error) {
	return func() (string, error) { return impMarker, nil }
}

// stateErr is a store failure that names its SQLSTATE, as a driver's does.
type stateErr struct{ msg, state string }

func (e stateErr) Error() string    { return e.msg }
func (e stateErr) SQLState() string { return e.state }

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

// The password is the one value that must never be seen. Its source is swapped
// for a marker; the marker must be absent from every value the service hands
// back, every error, every audit entry and every log line, and the stored hash
// must be the marker's, so that a password reset later is the real thing.
func TestCreateImported_MarkerPasswordNeverLeaves(t *testing.T) {
	const name = "Ada Import Lovelace"
	st := &impStore{}
	au := &impAudit{}
	var logBuf bytes.Buffer
	s := impService(st, au, &logBuf)
	s.newPassword = impMarkerSource()
	in := ImportInput{Email: "ada.import@example.com", DisplayName: name, Role: RoleStaff, Mode: PasswordGenerated}

	u, outcome, err := s.CreateImported(context.Background(), in, uuid.New(), uuid.New())
	if err != nil || outcome != ImportCreated {
		t.Fatalf("outcome %q, err %v", outcome, err)
	}
	if u.DisplayName != name {
		t.Fatalf("stored display name = %q, want %q", u.DisplayName, name)
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(impMarker)) != nil {
		t.Fatal("the stored hash must be the hash of the generated password")
	}
	body, err := json.Marshal(au.entries)
	if err != nil {
		t.Fatal(err)
	}
	userJSON, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{
		"returned user (%+v)":  fmt.Sprintf("%+v", u),
		"returned user (JSON)": string(userJSON),
		"returned outcome":     fmt.Sprintf("%+v", outcome),
		"audit entries":        string(body),
		"logs":                 logBuf.String(),
	}

	// Every error path: a refused role, an invalid address, a store failure and
	// a failed audit write (which logs).
	failing := impService(&impStore{err: errors.New("connection reset")}, &impAudit{}, &logBuf)
	failing.newPassword = impMarkerSource()
	_, _, storeErr := failing.CreateImported(context.Background(), in, uuid.New(), uuid.New())
	_, _, roleErr := s.CreateImported(context.Background(), ImportInput{Email: in.Email, DisplayName: name, Role: RoleAdmin, Mode: PasswordGenerated}, uuid.New(), uuid.New())
	_, _, emailErr := s.CreateImported(context.Background(), ImportInput{Email: "not an address", DisplayName: name, Role: RoleUser, Mode: PasswordGenerated}, uuid.New(), uuid.New())
	seen["store error"] = fmt.Sprint(storeErr)
	seen["role error"] = fmt.Sprint(roleErr)
	seen["email error"] = fmt.Sprint(emailErr)
	seen["store-failure log"] = logBuf.String()

	for where, text := range seen {
		if strings.Contains(text, impMarker) {
			t.Errorf("the password appears in %s: %s", where, text)
		}
	}
	if strings.Contains(string(body), "@") {
		t.Errorf("audit entries carry an address: %s", body)
	}
}

// Generate mode looks up a live holder before it hashes: an existing address
// costs no password and no bcrypt, and a deleted holder does not stop a create.
func TestCreateImported_GenerateChecksALiveHolderBeforeHashing(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name       string
		holder     *User
		wantOut    ImportOutcome
		wantHashed bool
	}{
		{name: "no holder", holder: nil, wantOut: ImportCreated, wantHashed: true},
		{name: "live holder: exists, nothing hashed", holder: &User{ID: uuid.New()}, wantOut: ImportExists},
		{name: "deleted holder: created, hashed", holder: &User{ID: uuid.New(), DeletedAt: &now}, wantOut: ImportCreated, wantHashed: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &impStore{holder: tc.holder}
			s := impService(st, &impAudit{}, &bytes.Buffer{})
			hashed := 0
			s.newPassword = func() (string, error) {
				hashed++
				return generatePassword()
			}
			_, outcome, err := s.CreateImported(context.Background(), impInput(PasswordGenerated, RoleUser), uuid.New(), uuid.New())
			if err != nil {
				t.Fatal(err)
			}
			if outcome != tc.wantOut {
				t.Fatalf("outcome = %q, want %q", outcome, tc.wantOut)
			}
			if (hashed == 1) != tc.wantHashed {
				t.Fatalf("passwords generated = %d, want hashed=%v", hashed, tc.wantHashed)
			}
			if st.looked != 1 {
				t.Fatalf("holder looked up %d times, want 1", st.looked)
			}
		})
	}
}

// A requester or staff account made by the import reads back through Redact as
// role, auth and import_id, and nothing that could be a secret or an address.
func TestCreateImported_AccountEntryReadsBackThroughRedact(t *testing.T) {
	st := &impStore{}
	au := &impAudit{}
	s := impService(st, au, &bytes.Buffer{})
	importID := uuid.New()
	if _, _, err := s.CreateImported(context.Background(), impInput(PasswordGenerated, RoleStaff), uuid.New(), importID); err != nil {
		t.Fatal(err)
	}
	shown := shownAfter(t, au.entries[len(au.entries)-1].After)
	if shown["role"] != "staff" || shown["auth"] != "local" || shown["import_id"] != importID.String() {
		t.Fatalf("shown = %v", shown)
	}
	if len(shown) != 3 {
		t.Fatalf("shown %d keys, want role, auth and import_id: %v", len(shown), shown)
	}
}

// impAudit keeps what the service writes.
type impAudit struct {
	audit.Store
	entries []audit.Entry
	err     error
}

func (a *impAudit) Create(_ context.Context, e audit.Entry) error {
	if a.err != nil {
		return a.err
	}
	a.entries = append(a.entries, e)
	return nil
}

func impService(st *impStore, au *impAudit, logBuf *bytes.Buffer) *Service {
	log := slog.New(slog.NewTextHandler(logBuf, nil))
	return NewService(st, func(Role) []string { return nil }, WithBcryptCost(4), WithAuditStore(au), WithLogger(log))
}

func impInput(mode PasswordMode, role Role) ImportInput {
	return ImportInput{Email: "New.Person@Example.com", DisplayName: "New Person", Role: role, Mode: mode}
}

func TestCreateImported_Outcomes(t *testing.T) {
	actor := uuid.New()
	importID := uuid.New()
	old := uuid.New()
	cases := []struct {
		name        string
		in          ImportInput
		released    []uuid.UUID
		storeErr    error
		wantOutcome ImportOutcome
		wantErr     bool
		wantCreate  bool // the store was asked to create the row
		wantAudit   []string
	}{
		{name: "requester, no password", in: impInput(PasswordNone, RoleUser), wantOutcome: ImportCreated, wantCreate: true, wantAudit: []string{"user_created"}},
		{name: "staff, generated password", in: impInput(PasswordGenerated, RoleStaff), wantOutcome: ImportCreated, wantCreate: true, wantAudit: []string{"user_created"}},
		{name: "released deleted address", in: impInput(PasswordNone, RoleUser), released: []uuid.UUID{old}, wantOutcome: ImportReleased, wantCreate: true, wantAudit: []string{"email_released", "replaced_deleted_user", "user_created"}},
		{name: "live holder is exists, nothing written", in: impInput(PasswordNone, RoleUser), storeErr: ErrEmailTaken, wantOutcome: ImportExists, wantCreate: true},
		{name: "other store failure is an error", in: impInput(PasswordNone, RoleUser), storeErr: errors.New("connection reset"), wantErr: true, wantCreate: true},
		{name: "administrator is refused before the store", in: impInput(PasswordNone, RoleAdmin), wantErr: true},
		{name: "invalid role is refused before the store", in: impInput(PasswordNone, Role("boss")), wantErr: true},
		{name: "unknown mode is refused before the store", in: impInput(PasswordMode("sso"), RoleUser), wantErr: true},
		{name: "invalid email is refused before the store", in: ImportInput{Email: "not an address", DisplayName: "X", Role: RoleUser, Mode: PasswordNone}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &impStore{released: tc.released, err: tc.storeErr}
			au := &impAudit{}
			var logBuf bytes.Buffer
			s := impService(st, au, &logBuf)

			got, outcome, err := s.CreateImported(context.Background(), tc.in, actor, importID)

			if tc.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if (len(st.got) == 1) != tc.wantCreate {
				t.Fatalf("store asked to create %d times, want create=%v", len(st.got), tc.wantCreate)
			}
			if tc.wantErr || tc.wantOutcome == ImportExists {
				if outcome == ImportCreated || outcome == ImportReleased {
					t.Fatalf("outcome %q for a refused row", outcome)
				}
			}
			if !tc.wantErr && outcome != tc.wantOutcome {
				t.Fatalf("outcome = %q, want %q", outcome, tc.wantOutcome)
			}
			if tc.wantOutcome == ImportExists && got.ID != uuid.Nil {
				t.Fatal("an existing account must not be returned as created")
			}
			var kinds []string
			for _, e := range au.entries {
				kinds = append(kinds, e.Action)
			}
			if strings.Join(kinds, ",") != strings.Join(tc.wantAudit, ",") {
				t.Fatalf("audit actions = %v, want %v", kinds, tc.wantAudit)
			}
		})
	}
}

func TestCreateImported_PasswordModes(t *testing.T) {
	cases := []struct {
		name     string
		mode     PasswordMode
		wantHash bool
		wantAuth string
	}{
		{name: "none leaves the hash empty", mode: PasswordNone, wantHash: false, wantAuth: "none"},
		{name: "generate stores a bcrypt hash", mode: PasswordGenerated, wantHash: true, wantAuth: "local"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &impStore{}
			au := &impAudit{}
			var logBuf bytes.Buffer
			actor := uuid.New()
			s := impService(st, au, &logBuf)

			u, outcome, err := s.CreateImported(context.Background(), impInput(tc.mode, RoleStaff), actor, uuid.New())
			if err != nil {
				t.Fatal(err)
			}
			if outcome != ImportCreated {
				t.Fatalf("outcome = %q", outcome)
			}
			if (u.PasswordHash != "") != tc.wantHash {
				t.Fatalf("hash set = %v, want %v", u.PasswordHash != "", tc.wantHash)
			}
			if tc.wantHash {
				if c, err := bcrypt.Cost([]byte(u.PasswordHash)); err != nil || c != 4 {
					t.Fatalf("bcrypt cost = %d, %v", c, err)
				}
				for _, guess := range []string{"", "password", "New.Person@Example.com", "New Person", "newperson@example.com"} {
					if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(guess)) == nil {
						t.Fatalf("the generated password matches the guess %q", guess)
					}
				}
			}
			if len(au.entries) == 0 {
				t.Fatal("no audit entry")
			}
			e := au.entries[len(au.entries)-1]
			if e.Action != "user_created" || e.EntityID != u.ID || e.ActorID == nil || *e.ActorID != actor {
				t.Fatalf("user_created entry = %+v", e)
			}
			if e.After["role"] != "staff" || e.After["auth"] != tc.wantAuth {
				t.Fatalf("after = %v, want role staff and auth %s", e.After, tc.wantAuth)
			}
		})
	}
}

// The marker goes into every field a secret could leak from: the address, the
// name and the generated password (never shown, but its hash must not be
// either). The audit entries, the logs and the returned error must hold none
// of them, and no "@".
func TestCreateImported_NoAddressNameOrPasswordLeaks(t *testing.T) {
	const marker = "MARKER-7f3a"
	st := &impStore{err: errors.New("connection reset")}
	au := &impAudit{err: errors.New("audit down")}
	var logBuf bytes.Buffer
	s := impService(st, au, &logBuf)
	in := ImportInput{Email: marker + "@example.com", DisplayName: marker + " Name", Role: RoleUser, Mode: PasswordGenerated}

	if _, outcome, err := s.CreateImported(context.Background(), in, uuid.New(), uuid.New()); err == nil || outcome != "" {
		t.Fatalf("a store failure must be an error, got outcome %q err %v", outcome, err)
	}

	// A failed audit write does not fail the create, and is logged only as a
	// failure: the entry is never in the log.
	st.err = nil
	if _, outcome, err := s.CreateImported(context.Background(), in, uuid.New(), uuid.New()); err != nil || outcome != ImportCreated {
		t.Fatalf("a failed audit write must not fail the create: outcome %q err %v", outcome, err)
	}
	au.err = nil
	if _, _, err := s.CreateImported(context.Background(), in, uuid.New(), uuid.New()); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(au.entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{marker, "@", "Name"} {
		if strings.Contains(string(body), leak) {
			t.Fatalf("audit entries carry %q: %s", leak, body)
		}
		if strings.Contains(logBuf.String(), leak) {
			t.Fatalf("logs carry %q: %s", leak, logBuf.String())
		}
	}
}

func TestGeneratePassword(t *testing.T) {
	seen := map[string]bool{}
	const draws = 1000
	for i := 0; i < draws; i++ {
		p, err := generatePassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(p) != 43 {
			t.Fatalf("length = %d, want 43 (32 random bytes, base64url)", len(p))
		}
		for _, c := range p {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				t.Fatalf("character %q outside the base64url alphabet", c)
			}
		}
		if err := ValidatePassword(p); err != nil {
			t.Fatalf("a generated password must pass ValidatePassword: %v", err)
		}
		seen[p] = true
	}
	if len(seen) != draws {
		t.Fatalf("%d distinct passwords in %d draws", len(seen), draws)
	}
}

// Notify hands the store one outbox row for the new account, to be written in
// the create's own transaction. The row names the account by id and says how it
// signs in: no address, name or password.
func TestCreateImported_Notify(t *testing.T) {
	const addr, name = "notify.me@example.com", "Nora Notify"
	for _, tc := range []struct {
		name    string
		mode    PasswordMode
		notify  bool
		wantSSO bool
	}{
		{name: "generate", mode: PasswordGenerated, notify: true},
		{name: "none", mode: PasswordNone, notify: true, wantSSO: true},
		{name: "not asked", mode: PasswordNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &impStore{}
			svc := NewService(st, func(Role) []string { return nil }, WithBcryptCost(4))
			svc.newPassword = impMarkerSource()
			u, _, err := svc.CreateImported(context.Background(), ImportInput{
				Email: addr, DisplayName: name, Role: RoleUser, Mode: tc.mode, Notify: tc.notify,
			}, uuid.New(), uuid.New())
			if err != nil {
				t.Fatal(err)
			}
			if !tc.notify {
				if len(st.queued) != 0 {
					t.Fatalf("queued %d rows without notify", len(st.queued))
				}
				return
			}
			if len(st.queued) != 1 || st.queued[0].Channel != notification.ChannelVerification || st.queued[0].ID == uuid.Nil {
				t.Fatalf("queued = %+v", st.queued)
			}
			body := string(st.queued[0].Event)
			for _, leak := range []string{addr, name, impMarker, "@"} {
				if strings.Contains(body, leak) {
					t.Errorf("the queued event carries %q: %s", leak, body)
				}
			}
			ev, err := notification.DecodeEvent(st.queued[0].Event)
			if err != nil {
				t.Fatal(err)
			}
			if ev.Type != notification.EventAccountCreated || ev.Payload["user_id"] != u.ID.String() || ev.Payload["sso"] != tc.wantSSO {
				t.Fatalf("event = %s %v", ev.Type, ev.Payload)
			}
		})
	}
}

// A row that skips an existing account queues nothing, so a resent chunk never
// mails anybody twice.
func TestCreateImported_NotifyQueuesNothingForAnExistingAccount(t *testing.T) {
	st := &impStore{holder: &User{ID: uuid.New()}}
	svc := NewService(st, func(Role) []string { return nil }, WithBcryptCost(4))
	_, outcome, err := svc.CreateImported(context.Background(), ImportInput{
		Email: "held@example.com", DisplayName: "Held", Role: RoleUser, Mode: PasswordGenerated, Notify: true,
	}, uuid.New(), uuid.New())
	if err != nil || outcome != ImportExists {
		t.Fatalf("outcome = %v, %v", outcome, err)
	}
	if len(st.queued) != 0 || len(st.got) != 0 {
		t.Fatalf("queued %d rows, created %d", len(st.queued), len(st.got))
	}
}
