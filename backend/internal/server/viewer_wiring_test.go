package server_test

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Nobody builds a Viewer by hand. A viewer assembled anywhere but the builders
// is a viewer nobody checked against the settings and the account, and it is
// the first step to a surface answering from a role string again. The three
// places that may: the server's builder, the middleware's, and GuestAuth (which
// has no settings to read and builds a Guest from the token alone).
func TestViewer_NoLiteralOutsideTheBuilder(t *testing.T) {
	allowed := map[string]bool{
		filepath.FromSlash("../server/viewer.go"):        true,
		filepath.FromSlash("../middleware/viewer.go"):    true,
		filepath.FromSlash("../middleware/guestauth.go"): true,
	}
	var offenders []string
	fset := token.NewFileSet()
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			if sel, ok := lit.Type.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "viewer" && sel.Sel.Name == "Viewer" && !allowed[path] {
					offenders = append(offenders, fset.Position(lit.Pos()).String())
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	require.Empty(t, offenders, "viewer.Viewer{} is built only by the builders")
}

// ── the one check in the follower door ───────────────────────────────────────

// Adding a colleague as a follower asks whether THEY can see the ticket, by the
// same rule every other surface uses. A staff member inside the scope is allowed
// whether the instance enforces scope or not; one outside it is refused only
// while it does.
func TestFollowerAdd_StaffInScopeStillAllowed(t *testing.T) {
	for _, enforced := range []bool{false, true} {
		name := "enforcement off"
		if enforced {
			name = "enforcement on"
		}
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			tk := newStaffTicket(t, h)
			inScope := seedStaffMember(t, h, "inscope")
			outside := seedStaffMember(t, h, "outside")
			g, err := h.groupSvc.Create(ctx, "Desk", "")
			require.NoError(t, err)
			require.NoError(t, h.groupSvc.AddMember(ctx, g.ID, inScope.ID))
			require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: g.ID, CategoryID: h.catID}))
			require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, enforced))

			// An administrator adds, so the caller's own scope is not in play.
			adm := h.session(t, asAdmin)
			require.Equal(t, http.StatusNoContent,
				status(t, h.doSession(t, adm, http.MethodPut, followerPath(tk.ID, inScope.ID), nil)),
				"somebody in scope can be added")

			res := h.doSession(t, adm, http.MethodPut, followerPath(tk.ID, outside.ID), nil)
			if !enforced {
				require.Equal(t, http.StatusNoContent, status(t, res), "staff see everything while scope is not enforced")
				return
			}
			code, e := refusal(t, res)
			require.Equal(t, http.StatusUnprocessableEntity, code)
			require.Equal(t, "follower_cannot_view_ticket", e.Error.Code)
		})
	}
}

// ── the send-time check ──────────────────────────────────────────────────────

// A staff follower is mailed while they can still see the ticket, by the same
// rule, and the check reads a viewer built for them and not for whoever is
// running the worker.
func TestStillEntitled_UsesViewer(t *testing.T) {
	for _, enforced := range []bool{false, true} {
		name := "enforcement off"
		if enforced {
			name = "enforcement on"
		}
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			staff, err := h.userSvc.GetByID(ctx, h.staffID)
			require.NoError(t, err)
			tk := newStaffTicket(t, h)
			_, err = h.ticketStore.AddFollower(ctx, tk.ID, h.staffID)
			require.NoError(t, err)
			require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, enforced))

			entitled := func() bool {
				ok, err := h.srv.StillEntitled(ctx, staff, tk.ID, notification.SwitchFollow)
				require.NoError(t, err)
				return ok
			}
			if enforced {
				require.False(t, entitled(), "no group of theirs covers the ticket")
				g, err := h.groupSvc.Create(ctx, "Desk", "")
				require.NoError(t, err)
				require.NoError(t, h.groupSvc.AddMember(ctx, g.ID, h.staffID))
				require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: g.ID, CategoryID: h.catID}))
			}
			require.True(t, entitled(), "a staff follower who can see the ticket is still mailed")

			// And the mail actually goes.
			m := wireStaffMail(t, h)
			requesterReplies(t, h, tk)
			require.Equal(t, []string{"staff@test.local"}, m.recipients(t))

			// A reporting user who follows (an account that was staff and is not
			// any more) is not entitled to staff mail by being a follower.
			staff.Role = "user"
			ok, err := h.srv.StillEntitled(ctx, staff, tk.ID, notification.SwitchFollow)
			require.NoError(t, err)
			require.False(t, ok, "somebody else's ticket is not theirs to see")
		})
	}
}

// ── both mounts of the statuses list ─────────────────────────────────────────

// GET, POST and PATCH /admin/statuses answer with the counts they always did.
// handleListStatuses and statusWithCount serve this mount and /statuses.
func TestAdminStatuses_CountsWithViewer(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	newStaffTicket(t, h)

	type st struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		TicketCount *int64 `json:"ticket_count"`
	}

	res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/statuses", nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var list []st
	require.NoError(t, json.NewDecoder(res.Body).Decode(&list))
	res.Body.Close()
	counted := map[string]int64{}
	for _, s := range list {
		require.NotNil(t, s.TicketCount, "%s has a count", s.Name)
		counted[s.Name] = *s.TicketCount
	}
	require.Equal(t, int64(1), counted["New"], "an administrator counts every ticket")

	res = h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{"name": "Parked", "sort_order": 50})
	require.Equal(t, http.StatusCreated, res.StatusCode)
	var created st
	require.NoError(t, json.NewDecoder(res.Body).Decode(&created))
	res.Body.Close()
	require.NotNil(t, created.TicketCount)
	require.Zero(t, *created.TicketCount)

	res = h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/statuses/"+created.ID, map[string]any{"color": "#112233"})
	require.Equal(t, http.StatusOK, res.StatusCode)
	var patched st
	require.NoError(t, json.NewDecoder(res.Body).Decode(&patched))
	res.Body.Close()
	require.NotNil(t, patched.TicketCount)
	require.Zero(t, *patched.TicketCount)

	// And the public list, which a requester reads, counts what they reported.
	res = h.doSession(t, h.session(t, asReporter), http.MethodGet, "/api/v1/statuses", nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var mine []st
	require.NoError(t, json.NewDecoder(res.Body).Decode(&mine))
	res.Body.Close()
	for _, s := range mine {
		require.NotNil(t, s.TicketCount)
		if s.Name == "New" {
			require.Equal(t, int64(1), *s.TicketCount)
		}
	}
}

// The Server's exported pair, which MCP calls with an actor, answers from the
// same viewer the request group builds: who is a requester is the viewer's
// answer, not a comparison of role strings.
func TestServerVisibilityPair_AnswersFromTheViewer(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := newStaffTicket(t, h) // reported by h.userID
	other := seedStaffMember(t, h, "other")

	half := &authmw.Actor{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: false}
	odd := &authmw.Actor{UserID: h.staffID, Role: user.Role("auditor"), MFAPassed: true}
	cases := []struct {
		name     string
		actor    *authmw.Actor
		enforced bool
		sees     bool
		vis      ticket.Visibility
	}{
		{"nobody", nil, false, false, ticket.VisibilityReporter},
		{"admin", &authmw.Actor{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true}, true, true, ticket.VisibilityAll},
		{"admin, half signed in", half, false, false, ticket.VisibilityReporter},
		{"staff, enforcement off", &authmw.Actor{UserID: other.ID, Role: user.RoleStaff, MFAPassed: true}, false, true, ticket.VisibilityAll},
		{"staff, enforcement on, no group", &authmw.Actor{UserID: other.ID, Role: user.RoleStaff, MFAPassed: true}, true, false, ticket.VisibilityScoped},
		{"the reporter", &authmw.Actor{UserID: h.userID, Role: user.RoleUser, MFAPassed: true}, false, true, ticket.VisibilityReporter},
		{"another requester", &authmw.Actor{UserID: other.ID, Role: user.RoleUser, MFAPassed: true}, false, false, ticket.VisibilityReporter},
		// Enforcement off used to hand an unrecognised role everything.
		{"a role nobody recognises, enforcement off", odd, false, false, ticket.VisibilityReporter},
	}
	for _, c := range cases {
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, c.enforced))
		ok, err := h.srv.CanViewTicket(ctx, c.actor, tk)
		require.NoError(t, err, c.name)
		require.Equal(t, c.sees, ok, "%s: sees", c.name)
		vis, err := h.srv.TicketVisibility(ctx, c.actor)
		require.NoError(t, err, c.name)
		require.Equal(t, c.vis, vis, "%s: visibility", c.name)
	}
}
