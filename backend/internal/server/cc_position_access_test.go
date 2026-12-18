package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A signed-in copy follows the guest position exactly as a copy's link does
// (DESIGN, Ticket CC recipients): Off suspends every copy, and a copy reaches
// a guest's ticket only in Guest submission. The tier decides what a copy may
// do once it reaches the ticket, never whether it reaches.

// ccReaches is the rule, spelled out here so the test does not read the code
// it checks: the copy switch on, a position other than Off, and a guest's
// ticket only in Guest submission.
func ccReaches(ticketCC bool, pos string, guestTicket bool) bool {
	switch {
	case !ticketCC, pos == posOff:
		return false
	case pos == posCopyOnly:
		return !guestTicket
	}
	return true
}

// ccTier is one kind of signed-in copy: how its row is written and whose
// session carries it.
type ccTier struct {
	name       string
	staff      bool // the seeded staff member, scope enforced; else a new user-role account
	addedBy    string
	canReply   bool
	staffGrant bool
}

var ccTiers = []ccTier{
	{name: "reply", addedBy: "requester", canReply: true},
	{name: "read", addedBy: "staff", canReply: false, staffGrant: true},
	{name: "reply_notes", staff: true, addedBy: "staff", canReply: true, staffGrant: true},
}

// ccSwitchState is one setting of the copy switch and the position.
type ccSwitchState struct {
	name     string
	ticketCC bool
	pos      string
}

var ccSwitchStates = []ccSwitchState{
	{"copy switch off", false, posSubmission},
	{"position off", true, posOff},
	{"copy recipients only", true, posCopyOnly},
	{"guest submission", true, posSubmission},
}

// ccFixture is a ticket and a signed-in copy of it at one tier.
type ccFixture struct {
	h      *harness
	ticket string
	sess   *session
	user   bool // a user-role copy: it has a ticket list
}

func newCCFixture(t *testing.T, h *harness, tier ccTier, guestTicket bool) ccFixture {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	if guestTicket {
		tk, _ := guestOwnedTicket(t, h)
		id = tk.ID
	} else {
		id = ticketFor(t, h, "Copied by position", h.userID).ID
	}
	fx := ccFixture{h: h, ticket: id.String(), user: !tier.staff}
	copyID := h.staffID
	if tier.staff {
		enableScope(t, h)
		fx.sess = verifiedSession(t, h, h.staffID, user.RoleStaff)
	} else {
		acct, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email: tier.name + "-copy@test.local", DisplayName: "Copy", Role: user.RoleUser, Password: "a-real-passphrase",
		})
		require.NoError(t, err)
		copyID = acct.ID
		fx.sess = verifiedSession(t, h, acct.ID, user.RoleUser)
	}
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
		ID: uuid.New(), TicketID: id, Email: tier.name + "-copy@test.local",
		UserID:  uuid.NullUUID{UUID: copyID, Valid: true},
		AddedBy: tier.addedBy, CanReply: tier.canReply, StaffGrant: tier.staffGrant,
	})
	require.NoError(t, err)
	return fx
}

// status sends one request as the copy and returns the status, the error code
// and the error message.
func (fx ccFixture) status(t *testing.T, method, path string, body any) (int, string, string) {
	t.Helper()
	res, raw := fx.sess.send(t, method, path, body)
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &e)
	return res.StatusCode, e.Error.Code, e.Error.Message
}

func TestCCAccess_SignedInCopyFollowsThePosition(t *testing.T) {
	for _, guestTicket := range []bool{false, true} {
		kind := map[bool]string{false: "account ticket", true: "guest ticket"}[guestTicket]
		for _, tier := range ccTiers {
			t.Run(kind+"/"+tier.name, func(t *testing.T) {
				h, cleanup := newHarness(t)
				defer cleanup()
				setTicketCCUploads(t, h, true)
				fx := newCCFixture(t, h, tier, guestTicket)
				base := "/api/v1/tickets/" + fx.ticket

				for _, st := range ccSwitchStates {
					t.Run(st.name, func(t *testing.T) {
						setTicketCC(t, h, st.ticketCC)
						setGuestPosition(t, h, st.pos)
						want := ccReaches(st.ticketCC, st.pos, guestTicket)

						for _, path := range []string{base, base + "/replies", base + "/ccs"} {
							code, errCode, _ := fx.status(t, http.MethodGet, path, nil)
							if want {
								require.Equal(t, http.StatusOK, code, "GET %s", path)
							} else {
								require.Equal(t, http.StatusNotFound, code, "GET %s", path)
								require.Equal(t, "not_found", errCode, "GET %s", path)
							}
						}

						code, errCode, msg := fx.status(t, http.MethodPost, base+"/replies", map[string]any{"body": "x"})
						switch {
						case !want:
							require.Equal(t, http.StatusNotFound, code, "reply")
							require.Equal(t, "not_found", errCode, "reply")
						case tier.name == "read":
							require.Equal(t, http.StatusForbidden, code, "reply")
							require.Equal(t, "you were copied on this ticket to read it", msg, "reply")
						default:
							require.Equal(t, http.StatusCreated, code, "reply")
						}

						if fx.user {
							res, raw := fx.sess.send(t, http.MethodGet, "/api/v1/tickets?relation=cc", nil)
							require.Equal(t, http.StatusOK, res.StatusCode, string(raw))
							require.Equal(t, want, ccListHas(t, raw, fx.ticket), "relation=cc lists the ticket: %s", raw)
						}

						if tier.name == "reply" {
							res := uploadAsSession(t, fx.sess, fx.ticket, "a.txt", []byte("hello"))
							got := res.StatusCode
							res.Body.Close()
							if want {
								require.Equal(t, http.StatusCreated, got, "upload")
							} else {
								require.Equal(t, http.StatusNotFound, got, "upload")
							}
						}
					})
				}
			})
		}
	}
}

// ccListHas is whether a ticket list answer holds the ticket.
func ccListHas(t *testing.T, raw []byte, id string) bool {
	t.Helper()
	var list []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &list), string(raw))
	for _, tk := range list {
		if tk.ID == id {
			return true
		}
	}
	return false
}

// TestCCAccess_MCPGetTicketFollowsThePosition: the same rule over MCP, for the
// staff copy out of scope, on a guest's ticket where all three positions differ.
func TestCCAccess_MCPGetTicketFollowsThePosition(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	fx := newCCFixture(t, h, ccTiers[2], true)

	for _, st := range ccSwitchStates {
		t.Run(st.name, func(t *testing.T) {
			setTicketCC(t, h, st.ticketCC)
			setGuestPosition(t, h, st.pos)
			want := ccReaches(st.ticketCC, st.pos, true)
			for _, tr := range mcpTransports {
				t.Run(tr.name, func(t *testing.T) {
					c := tr.open(t, h, h.apiKey)
					text, isErr := mcpToolText(t, c.call(t, "get_ticket", map[string]any{"id": fx.ticket}))
					if want {
						require.False(t, isErr, text)
						return
					}
					require.True(t, isErr, text)
					require.Equal(t, "not found: ticket "+fx.ticket, text)
				})
			}
		})
	}
}
