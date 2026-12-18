package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// A request authenticated before a recovery of the account must not write a
// credential after it. The session dies with the recovery (the epoch), but a
// factor or a key the request wrote would stay: after an administrator's MFA
// reset, an attacker's request in flight would plant their own factor on the
// account the owner just recovered. Every write that adds a way in compares
// the asking session's epoch with the account's under the lock it writes
// under, and refuses as the session having ended.
//
// Each case runs twice: with the recovery forced into the gap between the
// request's authentication and its handler (AfterSessionLoadForTest), and
// without it, where the same request succeeds. The account's epoch is moved
// once before the session is minted, so a write that compares with 0 instead
// of the session's epoch is caught by the forward run.

// resetStaffMFA is the administrator's MFA reset of the staff member.
func resetStaffMFA(t *testing.T, h *harness) func() {
	return func() {
		require.NoError(t, h.userSvc.ResetMFA(context.Background(), h.staffID, &h.adminID))
	}
}

// staffWithProvedFactor is a staff account holding a TOTP and a session that
// proved it, minted at the account's current epoch.
func staffWithProvedFactor(t *testing.T, h *harness) *session {
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	sd := auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true}
	return &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
}

// stageTOTP runs /me/mfa/enroll and returns a code for the staged secret.
func stageTOTP(t *testing.T, s *session) (secret, code string) {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))
	code, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)
	return staged["secret"], code
}

// startPasskey runs register/start and returns the body finish takes.
func startPasskey(t *testing.T, s *session) json.RawMessage {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/start", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	require.NoError(t, json.Unmarshal(body, &opts))
	key := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local")
	return json.RawMessage(key.Register(t, opts.PublicKey.Challenge))
}

func (h *harness) staffTOTP(t *testing.T) (enabled bool, secret string) {
	t.Helper()
	u, err := h.userStore.GetByIDAdmin(context.Background(), h.staffID)
	require.NoError(t, err)
	return u.MFAEnabled, u.MFASecret
}

func (h *harness) staffPasskeys(t *testing.T) int64 {
	t.Helper()
	n, err := h.passkeyStore.CountForUser(context.Background(), h.staffID)
	require.NoError(t, err)
	return n
}

// requireEnded: the answer a request from an ended session gets.
func requireEnded(t *testing.T, res *http.Response, body []byte) {
	t.Helper()
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	require.Equal(t, "session_ended", errCodeOf(t, body))
}

func TestEpoch_AFactorWriteFromASessionEndedInFlightWritesNothing(t *testing.T) {
	cases := []struct {
		name string
		// run sets the account up, mints the session, prepares the request,
		// arms recovery (nil: the forward run) and sends it.
		run func(t *testing.T, h *harness, recovery func(*testing.T, *harness) func()) (*http.Response, []byte)
		// written says whether the write this case makes is on the account.
		written func(t *testing.T, h *harness) bool
		// recovery is what lands in the gap.
		recovery func(*testing.T, *harness) func()
		// forward is the status of a run that is not recovered (S1: a TOTP
		// confirm answers 200 with what it did; passkey register finish 200 with
		// sessions_ended).
		forward int
	}{
		{
			name: "TOTP confirm, the first factor, across a password reset",
			run: func(t *testing.T, h *harness, recovery func(*testing.T, *harness) func()) (*http.Response, []byte) {
				s := h.sessionFor(t, h.staffID, user.RoleStaff)
				_, code := stageTOTP(t, s)
				if recovery != nil {
					h.srv.AfterSessionLoadForTest(recovery(t, h))
				}
				return s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
			},
			written:  func(t *testing.T, h *harness) bool { on, _ := h.staffTOTP(t); return on },
			recovery: recoverStaff,
			forward:  http.StatusOK,
		},
		{
			name: "TOTP confirm, replacing the factor, across an MFA reset",
			run: func(t *testing.T, h *harness, recovery func(*testing.T, *harness) func()) (*http.Response, []byte) {
				s := staffWithProvedFactor(t, h)
				_, code := stageTOTP(t, s)
				if recovery != nil {
					h.srv.AfterSessionLoadForTest(recovery(t, h))
				}
				return s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
			},
			written:  func(t *testing.T, h *harness) bool { on, _ := h.staffTOTP(t); return on },
			recovery: resetStaffMFA,
			forward:  http.StatusOK,
		},
		{
			name: "passkey registration, the first factor, across a password reset",
			run: func(t *testing.T, h *harness, recovery func(*testing.T, *harness) func()) (*http.Response, []byte) {
				s := h.sessionFor(t, h.staffID, user.RoleStaff)
				finish := startPasskey(t, s)
				if recovery != nil {
					h.srv.AfterSessionLoadForTest(recovery(t, h))
				}
				return s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/finish", finish)
			},
			written:  func(t *testing.T, h *harness) bool { return h.staffPasskeys(t) > 0 },
			recovery: recoverStaff,
			forward:  http.StatusOK,
		},
		{
			name: "passkey registration, a later factor, across an MFA reset",
			run: func(t *testing.T, h *harness, recovery func(*testing.T, *harness) func()) (*http.Response, []byte) {
				s := staffWithProvedFactor(t, h)
				finish := startPasskey(t, s)
				if recovery != nil {
					h.srv.AfterSessionLoadForTest(recovery(t, h))
				}
				return s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/finish", finish)
			},
			written:  func(t *testing.T, h *harness) bool { return h.staffPasskeys(t) > 0 },
			recovery: resetStaffMFA,
			forward:  http.StatusOK,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, inFlight := range []bool{false, true} {
				name := "forward"
				if inFlight {
					name = "recovery in flight"
				}
				t.Run(name, func(t *testing.T) {
					h, cleanup := newHarness(t)
					defer cleanup()
					mfaOptionalForStaff(t, h)
					recoverStaff(t, h)() // the epoch is not 0 from here on

					var recovery func(*testing.T, *harness) func()
					if inFlight {
						recovery = tc.recovery
					}
					res, body := tc.run(t, h, recovery)
					if !inFlight {
						require.Equal(t, tc.forward, res.StatusCode, "body: %s", body)
						require.True(t, tc.written(t, h))
						return
					}
					requireEnded(t, res, body)
					require.False(t, tc.written(t, h), "the factor was written after the recovery")
				})
			}
		})
	}
}

// A key is a credential that outlives every session. One minted by a request
// in flight across a recovery of the account that asks for it would outlive
// the recovery too.
func TestEpoch_AKeyMintedFromASessionEndedInFlightIsNotWritten(t *testing.T) {
	cases := []struct {
		name  string
		path  string
		who   func(h *harness) (uuid.UUID, user.Role)
		setup func(t *testing.T, h *harness)
	}{
		{"POST /me/api-keys", "/api/v1/me/api-keys",
			func(h *harness) (uuid.UUID, user.Role) { return h.staffID, user.RoleStaff },
			func(t *testing.T, h *harness) { h.allowStaffKeys(t) }},
		{"POST /admin/api-keys", "/api/v1/admin/api-keys",
			func(h *harness) (uuid.UUID, user.Role) { return h.adminID, user.RoleAdmin }, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, inFlight := range []bool{false, true} {
				name := "forward"
				if inFlight {
					name = "recovery in flight"
				}
				t.Run(name, func(t *testing.T) {
					h, cleanup := newHarness(t)
					defer cleanup()
					if tc.setup != nil {
						tc.setup(t, h)
					}
					id, role := tc.who(h)
					reset := func() {
						require.NoError(t, h.userSvc.AdminSetPassword(context.Background(), id, "the-owner-recovered-it", nil))
					}
					reset() // the epoch is not 0 from here on
					s := h.sessionFor(t, id, role)
					if inFlight {
						h.srv.AfterSessionLoadForTest(reset)
					}
					res, body := s.send(t, http.MethodPost, tc.path, map[string]any{
						"name": "in flight", "scopes": []string{"tickets:read"}, "expires_at": inYears(1),
					})
					all, err := h.authStore.ListByUser(context.Background(), id)
					require.NoError(t, err)
					var keys []string // the harness seeds a key of its own
					for _, k := range all {
						if k.Name == "in flight" {
							keys = append(keys, k.ID.String())
						}
					}
					if !inFlight {
						require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", body)
						require.Len(t, keys, 1)
						return
					}
					requireEnded(t, res, body)
					require.Empty(t, keys, "the key was written after the recovery")
				})
			}
		})
	}
}

// An OAuth client, and a rotated secret, minted from a session that a recovery
// of the administrator's account ended in flight is not written either: the
// client is a credential that outlives the session the same way a key does.
func TestEpoch_AnOAuthClientSecretMintedFromASessionEndedInFlightIsNotWritten(t *testing.T) {
	cases := []struct {
		name   string
		rotate bool
	}{
		{"POST /admin/oauth-clients", false},
		{"POST /admin/oauth-clients/{id}/rotate-secret", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, inFlight := range []bool{false, true} {
				name := "forward"
				if inFlight {
					name = "recovery in flight"
				}
				t.Run(name, func(t *testing.T) {
					h, cleanup := newHarness(t)
					defer cleanup()
					ctx := context.Background()
					reset := func() {
						require.NoError(t, h.userSvc.AdminSetPassword(ctx, h.adminID, "the-owner-recovered-it", nil))
					}
					reset() // the epoch is not 0 from here on

					path := "/api/v1/admin/oauth-clients"
					body := map[string]any{"name": "in flight", "scopes": []string{"tickets:read"}}
					var fixture auth.OAuthClient
					if tc.rotate {
						id := uuid.New()
						fixture = auth.OAuthClient{ID: id, ClientID: id.String()[:16], HashedSecret: "fixture-hash", Name: "fixture",
							Scopes: []string{"tickets:read"}, CreatedAt: time.Now(), UserID: uuid.New()}
						require.NoError(t, h.authStore.CreateOAuthClient(ctx, fixture))
						path += "/" + id.String() + "/rotate-secret"
						body = map[string]any{}
					}
					s := h.sessionFor(t, h.adminID, user.RoleAdmin)
					if inFlight {
						h.srv.AfterSessionLoadForTest(reset)
					}
					res, raw := s.send(t, http.MethodPost, path, body)

					clients, err := h.authStore.ListOAuthClients(ctx)
					require.NoError(t, err)
					var inFlightClients int
					var secret string
					for _, c := range clients {
						if c.Name == "in flight" {
							inFlightClients++
						}
						if tc.rotate && c.ID == fixture.ID {
							secret = c.HashedSecret
						}
					}
					if !inFlight {
						if tc.rotate {
							require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", raw)
							require.NotEqual(t, fixture.HashedSecret, secret, "the secret was not replaced")
						} else {
							require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", raw)
							require.Equal(t, 1, inFlightClients)
						}
						return
					}
					requireEnded(t, res, raw)
					if tc.rotate {
						require.Equal(t, fixture.HashedSecret, secret, "the secret was replaced after the recovery")
					} else {
						require.Zero(t, inFlightClients, "the client was written after the recovery")
					}
				})
			}
		})
	}
}

// racingKeys runs before just ahead of the key insert: the latest a recovery
// can land and still be in the request's way.
type racingKeys struct {
	server.AuthStoreIface
	before func()
}

func (r *racingKeys) CreateAPIKeyFromSession(ctx context.Context, k auth.APIKey, role user.Role, epoch int64) error {
	if fn := r.before; fn != nil {
		r.before = nil
		fn()
	}
	return r.AuthStoreIface.CreateAPIKeyFromSession(ctx, k, role, epoch)
}

// A review's probe: an administrator resets the staff
// member's password with "also revoke API keys" while the staff member's own
// key request is in flight, after its handler has read everything and just
// before the insert. The reset promised the keys were gone; the key must not
// be written after it, and nothing it minted may work.
func TestEpoch_AKeyMintedAcrossAResetThatRevokesKeysIsNotWritten(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	h.allowStaffKeys(t)
	s := staffPasswordLogin(t, h)

	h.srv.WrapAuthStoreForTest(func(a server.AuthStoreIface) server.AuthStoreIface {
		return &racingKeys{AuthStoreIface: a, before: func() {
			require.NoError(t, h.userSvc.AdminResetPassword(context.Background(), h.staffID, "the-owner-recovered-it", &h.adminID, true))
		}}
	})
	res, body := s.send(t, http.MethodPost, "/api/v1/me/api-keys", map[string]any{
		"name": "k", "scopes": []string{"tickets:read"}, "expires_at": inYears(1),
	})
	requireEnded(t, res, body)
	require.Zero(t, h.keyCount(t, h.staffID), "a key outlived the reset that revoked them")
}

// The other account in the statement: an administrator who is NOT stale issues
// a key for a staff member while another administrator resets that staff
// member's password. The issuer's epoch is the one compared; the owner's is
// not (the issuer never had it). The insert waits for the reset (the owner's
// row FOR SHARE) and then writes: a key issued after a reset by somebody the
// reset is not about is a new key, not one the reset promised to remove.
func TestEpoch_AKeyIssuedForSomeoneByACurrentAdministratorAcrossTheirResetIsWritten(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := h.sessionFor(t, h.adminID, user.RoleAdmin)
	before := h.keyCount(t, h.staffID)

	h.srv.WrapAuthStoreForTest(func(a server.AuthStoreIface) server.AuthStoreIface {
		return &racingKeys{AuthStoreIface: a, before: func() {
			require.NoError(t, h.userSvc.AdminResetPassword(context.Background(), h.staffID, "the-owner-recovered-it", &h.adminID, true))
		}}
	})
	res, body := s.send(t, http.MethodPost, "/api/v1/admin/api-keys", map[string]any{
		"name": "for staff", "scopes": []string{"tickets:read"}, "expires_at": inYears(1), "user_id": h.staffID,
	})
	require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", body)
	require.Greater(t, before, 0, "the harness gives staff a key, which the reset revoked")
	require.Equal(t, 1, h.keyCount(t, h.staffID), "only the key issued after the reset")
}
