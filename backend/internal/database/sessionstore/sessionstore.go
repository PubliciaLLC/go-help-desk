// Package sessionstore keeps session state in Postgres instead of in the
// cookie.
//
// The cookie carries nothing but an opaque id; everything else lives in a row.
// That is what makes a session revocable: disabling a user, changing a role,
// resetting MFA or logging out becomes a DELETE, and takes effect on the next
// request rather than whenever the cookie happens to expire.
//
// It implements gorilla/sessions' Store, so the authentication middleware and
// every handler keep the API they already use.
package sessionstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/gob"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/securecookie"
	"github.com/gorilla/sessions"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// sessionIDBytes is the entropy in a session id.
//
// The id is a bearer credential — whoever holds it is the session — so it is
// sized like one. 32 bytes matches the API-key tokens elsewhere in this
// codebase.
const sessionIDBytes = 32

// Store is a gorilla/sessions Store backed by the sessions table.
type Store struct {
	q       *dbgen.Queries
	db      *sql.DB
	codecs  []securecookie.Codec
	options *sessions.Options
}

// New returns a Store. The keys sign and encrypt the cookie that carries the
// session id.
//
// The id is signed even though it is opaque and useless on its own: an
// unsigned id lets an attacker submit arbitrary values, which turns every
// request into a probe of the sessions table. Signing means only ids this
// server issued are ever looked up.
func New(q *dbgen.Queries, hashKey, blockKey []byte, opts *sessions.Options) *Store {
	if opts == nil {
		opts = &sessions.Options{Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}
	}
	return &Store{
		q:       q,
		codecs:  securecookie.CodecsFromPairs(hashKey, blockKey),
		options: opts,
	}
}

// cookie builds the session cookie from the store's configured options.
//
// Deliberately not from session.Options. A caller can replace that wholesale,
// and one does: handleLogout sets it to &sessions.Options{MaxAge: -1}, which
// drops Path, HttpOnly, SameSite and Secure along with everything else. The
// deletion cookie was then written with an empty Path, so the browser scoped it
// to the request's own directory — /api/v1/auth/local — and a cookie set at "/"
// is not deleted by a Set-Cookie at a different path. Logging out cleared the
// session row but left the cookie in the browser for the rest of its seven
// days.
//
// MaxAge is the one attribute a caller legitimately varies, so it is the one
// taken from the session. Everything that decides where the cookie goes and how
// it is protected comes from the configuration.
func (s *Store) cookie(name, value string, maxAge int) *http.Cookie {
	c := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     s.options.Path,
		Domain:   s.options.Domain,
		MaxAge:   maxAge,
		Secure:   s.options.Secure,
		HttpOnly: s.options.HttpOnly,
		SameSite: s.options.SameSite,
	}
	// Expires as well as Max-Age, which is what sessions.NewCookie did and what
	// this replaced. Every current browser prefers Max-Age and would be fine
	// without it, but dropping an attribute that was going out yesterday is a
	// change nobody asked for, and a cookie with no expiry at all is a session
	// cookie — a different thing from one that lasts seven days.
	switch {
	case maxAge > 0:
		c.Expires = time.Now().Add(time.Duration(maxAge) * time.Second)
	case maxAge < 0:
		// Any time in the past deletes it. Matching gorilla's choice exactly so
		// the wire form is unchanged.
		c.Expires = time.Unix(1, 0)
	}
	return c
}

// Get returns the session for the request, from gorilla's per-request cache
// when it has already been loaded.
func (s *Store) Get(r *http.Request, name string) (*sessions.Session, error) {
	return sessions.GetRegistry(r).Get(s, name)
}

// New loads a session from the database, or returns an empty one.
//
// An unreadable cookie, an unknown id and an expired row are all treated the
// same way: a fresh session. Distinguishing them would tell a caller whether an
// id had ever existed.
func (s *Store) New(r *http.Request, name string) (*sessions.Session, error) {
	session := sessions.NewSession(s, name)
	opts := *s.options
	session.Options = &opts
	session.IsNew = true

	c, err := r.Cookie(name)
	if err != nil {
		return session, nil
	}

	var id string
	if err := securecookie.DecodeMulti(name, c.Value, &id, s.codecs...); err != nil {
		return session, nil
	}

	row, err := s.q.GetSession(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		// The normal outcome after a session is revoked or expires: a fresh session.
		return session, nil
	}
	if err != nil {
		// A row that cannot be read is a fault, not a signed-out browser. The
		// session is non-nil: gorilla's registry sets its name on it.
		return session, fmt.Errorf("reading session: %w", err)
	}

	// GetSession embeds the session row because it joins users to exclude
	// disabled and deleted accounts; the join columns are not selected.
	if err := gob.NewDecoder(bytes.NewReader(row.Session.Data)).Decode(&session.Values); err != nil {
		// gob leaves the map partly filled on a failed decode. The middleware
		// checks IsNew first so this is not reachable today, but a handler
		// reading Values without that check would see fragments of a session
		// that failed to load.
		session.Values = map[any]any{}
		return session, nil
	}
	// The role is taken from the database, not from what the cookie was
	// carrying.
	//
	// A session payload records the role it was minted with, and that went
	// stale in the one case where it mattered: demoting somebody revokes
	// their sessions, but a request already in flight finishes afterwards and
	// can mint a new session from the role it read on the way in. A password
	// change is the worst of those — the account holder picks the moment and
	// it spends fifty-odd milliseconds hashing. The demotion was in the
	// database and the attacker was an administrator again.
	//
	// Overwriting it here rather than fixing that one handler is the point: a
	// handler that carries a role forward is an ordinary thing to write, and
	// there is no longer a stale one to carry. Disabled and deleted have
	// worked this way all along, in the join above.
	//
	// The epoch likewise comes from the row, which GetSession has just
	// compared with the account's: a re-mint copies it from here.
	if sd, ok := session.Values[auth.SessionDataKey].(auth.SessionData); ok {
		if row.UserRole.Valid {
			sd.Role = user.Role(row.UserRole.String)
		}
		sd.Epoch = row.Session.AccountEpoch
		// A complete session ends when its row does. A half-signed-in one has a
		// shorter row, so it keeps the end its payload carries.
		if sd.MFAPassed {
			sd.EndsAt = row.Session.ExpiresAt
		}
		// CleanupOnly is recomputed from the factors the account holds now, on
		// every load, and never trusted from the stored payload.
		sd.CleanupOnly = auth.Restricted(sd, auth.AccountFactors{
			TOTP:            row.MfaEnabled,
			TOTPFingerprint: row.TotpFp,
			Passkeys:        row.PasskeyIds,
		})
		session.Values[auth.SessionDataKey] = sd
	}

	session.ID = id
	session.IsNew = false
	return session, nil
}

// Save writes the session to the database and the id to the cookie.
//
// A negative MaxAge deletes the row, which is what makes logout mean
// something: the cookie is cleared AND the session stops existing, so a copy
// taken beforehand is equally dead.
func (s *Store) Save(r *http.Request, w http.ResponseWriter, session *sessions.Session) error {
	if session.Options != nil && session.Options.MaxAge < 0 {
		// The browser forgets the id whatever happened to the row: the row's fault
		// is the caller's to report, and it is reported after the cookie is gone.
		var err error
		if session.ID != "" {
			if _, derr := s.q.DeleteSession(r.Context(), session.ID); derr != nil {
				err = fmt.Errorf("deleting session: %w", derr)
			}
		}
		http.SetCookie(w, s.cookie(session.Name(), "", -1))
		return err
	}

	if session.ID == "" {
		id, err := newSessionID()
		if err != nil {
			return err
		}
		session.ID = id
	}

	row, maxAge, err := s.rowFor(session, session.ID)
	if err != nil {
		return err
	}
	if err := s.q.UpsertSession(r.Context(), row); err != nil {
		return fmt.Errorf("saving session: %w", err)
	}
	return s.setCookie(w, session.Name(), session.ID, maxAge)
}

// rowFor is the row Save writes for session under id, and the lifetime its
// cookie carries.
func (s *Store) rowFor(session *sessions.Session, id string) (dbgen.UpsertSessionParams, int, error) {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(session.Values); err != nil {
		return dbgen.UpsertSessionParams{}, 0, fmt.Errorf("encoding session: %w", err)
	}

	maxAge := s.options.MaxAge
	if session.Options != nil && session.Options.MaxAge > 0 {
		maxAge = session.Options.MaxAge
	}

	return dbgen.UpsertSessionParams{
		ID: id,
		// Denormalised out of the payload so revocation can find every session
		// a user holds without decoding each row.
		UserID: userIDFrom(session),
		Data:   buf.Bytes(),
		// A duration, not a deadline: the database computes expires_at from
		// clock_timestamp(), which is the same clock GetSession and the expiry
		// sweep compare against. Sending an absolute time from here made a
		// session's lifetime depend on two clocks agreeing.
		LifetimeSeconds: int32(maxAge),
		// The epoch the session was minted under, as its writer set it.
		AccountEpoch: epochFrom(session),
		EndsAt:       endsAtFrom(session),
	}, maxAge, nil
}

// endsAtFrom is the session's absolute end, or NULL while nobody has signed in.
func endsAtFrom(session *sessions.Session) sql.NullTime {
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	return sql.NullTime{Time: sd.EndsAt, Valid: !sd.EndsAt.IsZero()}
}

// setCookie writes the cookie that carries id.
func (s *Store) setCookie(w http.ResponseWriter, name, id string, maxAge int) error {
	encoded, err := securecookie.EncodeMulti(name, id, s.codecs...)
	if err != nil {
		return fmt.Errorf("encoding session cookie: %w", err)
	}
	http.SetCookie(w, s.cookie(name, encoded, maxAge))
	return nil
}

// Delete removes one session by id.
//
// Used to rotate the id when a session gains authority: the old row goes and a
// fresh id is minted, so an id an attacker planted before login cannot be the
// id that ends up authenticated.
//
// It reports whether a row went. False means the session had already ended.
func (s *Store) Delete(ctx context.Context, id string) (bool, error) {
	n, err := s.q.DeleteSession(ctx, id)
	return n > 0, err
}

// DeleteForUser revokes every session a user holds.
//
// Called after the events that make an existing session wrong: disable, role
// change, password change, MFA reset.
func (s *Store) DeleteForUser(ctx context.Context, userID uuid.UUID) error {
	return s.q.DeleteSessionsForUser(ctx, database.NullUUID(&userID))
}

// EndForUser ends every session a user holds by moving the account's
// security epoch and deleting the rows, in one statement (EndSessionsOfUser):
// a session minted afterwards by a request already in flight carries the old
// epoch and never loads. Plain sign out everywhere (without the box, which
// ends the connections too in the connection service's transaction). A user
// that does not exist ends nothing and is not an error.
func (s *Store) EndForUser(ctx context.Context, userID uuid.UUID) error {
	_, err := s.q.EndSessionsOfUser(ctx, dbgen.EndSessionsOfUserParams{UserID: userID})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("ending sessions: %w", err)
	}
	return nil
}

// SweepBatch is how many expired rows one DELETE removes. See DeleteExpired.
const SweepBatch = 5000

// DeleteExpired removes rows past their expiry, SweepBatch at a time. Sessions
// are already refused on read, so this is housekeeping; what it bounds is the
// size of the table, since anyone can make a ten-minute row by starting a
// single sign-on. A failure returns what was removed so far with the error.
func (s *Store) DeleteExpired(ctx context.Context) (int64, error) {
	var total int64
	for {
		n, err := s.q.DeleteExpiredSessions(ctx, SweepBatch)
		total += n
		if err != nil {
			return total, fmt.Errorf("sweeping expired sessions: %w", err)
		}
		if n < SweepBatch {
			return total, nil
		}
	}
}

// SpendSAMLHandover records that the SAML library's hand-over cookie has been
// exchanged for an app session, and reports whether this was its first use.
//
// Callers must pass the signed input (header.payload), not the raw cookie
// value with the signature. The JWT verifier decodes base64 leniently, so one
// token has several spellings that all verify; different spellings of the
// signature segment would hash differently and defeat the single-use record
// (#337).
//
// The cookie is a stateless JWT, so nothing else can invalidate it: without
// this record, a copy captured before the hand-over could mint a new session
// after every revocation until it expired (#337).
//
// Rows older than a day are purged first. That is housekeeping, done here
// rather than in the hourly sweep because nothing else writes the table.
func (s *Store) SpendSAMLHandover(ctx context.Context, token string) (bool, error) {
	if err := s.q.DeleteStaleSAMLHandovers(ctx); err != nil {
		return false, fmt.Errorf("purging spent SAML hand-overs: %w", err)
	}
	sum := sha256.Sum256([]byte(token))
	n, err := s.q.SpendSAMLHandover(ctx, sum[:])
	if err != nil {
		return false, fmt.Errorf("spending SAML hand-over: %w", err)
	}
	return n == 1, nil
}

// DecodeData reads the SessionData out of a stored session payload: the bytes
// Save writes and Get reads, without the load-time overwrites Get applies
// (role, epoch, CleanupOnly). The caller decides what a row means; the user
// store decodes every session of an account under its lock to decide which a
// factor change ends. gob needs SessionData registered first, as Get does.
func DecodeData(b []byte) (auth.SessionData, error) {
	var values map[any]any
	if err := gob.NewDecoder(bytes.NewReader(b)).Decode(&values); err != nil {
		return auth.SessionData{}, fmt.Errorf("decoding session payload: %w", err)
	}
	sd, ok := values[auth.SessionDataKey].(auth.SessionData)
	if !ok {
		return auth.SessionData{}, errors.New("session payload carries no session data")
	}
	return sd, nil
}

func newSessionID() (string, error) {
	b := make([]byte, sessionIDBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating session id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// userIDFrom pulls the user out of the session payload for the indexed column.
func userIDFrom(session *sessions.Session) uuid.NullUUID {
	data, ok := session.Values[auth.SessionDataKey].(auth.SessionData)
	if !ok || data.UserID == uuid.Nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: data.UserID, Valid: true}
}

// epochFrom is the account epoch the session payload carries, for the column
// GetSession compares. Zero for the pre-login state, which has no account.
func epochFrom(session *sessions.Session) int64 {
	data, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	return data.Epoch
}

// WithDB gives the store the database it begins rotation transactions on. A
// store without one runs a rotation on its own queries, which is already inside
// the harness transaction in tests.
func (s *Store) WithDB(db *sql.DB) *Store {
	s.db = db
	return s
}

// Rotate replaces the session's row with a new one under a new id, and sets
// the new id's cookie. It is how a session that gains authority gets a fresh
// id: the old row must go, and an id planted before sign-in must not be the one
// that ends up authenticated.
//
// The old row, the account lock and the new row are one transaction. The
// account's row is taken FOR KEY SHARE first, which waits for any factor write
// holding it FOR UPDATE. A write that ends this session while the rotation
// waited finds the old row already gone, so the rotation returns false and
// writes nothing: a restricted session cannot come back on an account whose
// last factor it no longer holds (N-1). Separate statements would leave a
// window where the old row was deleted and a row for a write's end was not
// yet visible, and that window is what this closes.
//
// false means the session had already ended. The session is not changed then,
// and no cookie is written. An account that no longer exists ends its sessions
// the same way.
func (s *Store) Rotate(r *http.Request, w http.ResponseWriter, session *sessions.Session) (bool, error) {
	ctx := r.Context()
	oldID := session.ID
	newID, err := newSessionID()
	if err != nil {
		return false, err
	}
	row, maxAge, err := s.rowFor(session, newID)
	if err != nil {
		return false, err
	}
	userID := userIDFrom(session)

	rotated := false
	err = database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
		rotated = false
		if userID.Valid {
			if _, err := q.LockUserForKeyShare(ctx, userID.UUID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return nil
				}
				return fmt.Errorf("locking account for rotation: %w", err)
			}
		}
		n, err := q.DeleteSession(ctx, oldID)
		if err != nil {
			return fmt.Errorf("deleting session for rotation: %w", err)
		}
		if n == 0 {
			return nil
		}
		if err := q.UpsertSession(ctx, row); err != nil {
			return fmt.Errorf("saving rotated session: %w", err)
		}
		rotated = true
		return nil
	})
	if err != nil {
		return false, err
	}
	if !rotated {
		return false, nil
	}
	session.ID = newID
	if err := s.setCookie(w, session.Name(), newID, maxAge); err != nil {
		return false, err
	}
	return true, nil
}
