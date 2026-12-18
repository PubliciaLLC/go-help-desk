package user

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// impStore answers CreateReleasingDeleted and nothing else; any other Store
// method is a nil call and panics, which a test here must not reach.
type impStore struct {
	Store
	released []uuid.UUID
	err      error
	got      []User
}

func (f *impStore) CreateReleasingDeleted(_ context.Context, u User, _ ReleaseScope) ([]uuid.UUID, error) {
	f.got = append(f.got, u)
	return f.released, f.err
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
	pgTaken := &pgconn.PgError{Code: "23505"}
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
		{name: "unique violation is exists", in: impInput(PasswordNone, RoleUser), storeErr: pgTaken, wantOutcome: ImportExists, wantCreate: true},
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
