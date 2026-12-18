package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Nobody builds a Viewer by hand. A viewer assembled anywhere but the builders
// is a viewer nobody checked against the settings and the account, and it is
// the first step to a surface answering from a role string again.
//
// Two things are fenced, each with an allow-list that says why:
//
//   - making one: the literal viewer.Viewer{...}, `var v viewer.Viewer` and
//     new(viewer.Viewer), under any import alias, and a dot import of the package;
//   - planting one on a context: a call of WithViewer.
//
// Test files are exempt, in every package: a test builds the viewer it needs (the
// fakes in package mcp's tests implement Authorizer.ViewerOf with a literal, and
// have to). Production code reaches a viewer only through the builders.
const viewerPkg = "github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"

var (
	// Who may MAKE a viewer.
	mayMakeViewer = map[string]string{
		filepath.FromSlash("../server/viewer.go"):        "the server's builder: reads the settings and the account",
		filepath.FromSlash("../middleware/guestauth.go"): "GuestAuth: a Guest bound to the one ticket a token names",
	}
	// Who may PLANT one on a context (WithViewer).
	mayPlantViewer = map[string]string{
		filepath.FromSlash("../middleware/viewer.go"):    "BuildViewer, the request's builder, and WithViewer itself",
		filepath.FromSlash("../middleware/guestauth.go"): "GuestAuth",
		filepath.FromSlash("../mcp/server.go"):           "requestActor: the request's viewer onto the context the tools read, door set to mcp",
		// A copy recipient reaches the ticket as a requester (P1): the gate
		// replaces the viewer for the rest of the request, from Access. Nothing
		// else in the server does.
		filepath.FromSlash("../server/ticket_access.go"): "requireTicketAccess: a copy's viewer, from ticket.Service.CopyViewer",
	}
)

// viewerMisuse reports where a file makes a viewer and where it calls
// WithViewer.
func viewerMisuse(fset *token.FileSet, f *ast.File) (makes, plants []string) {
	local := "" // the name the file gives the viewer package
	for _, imp := range f.Imports {
		if path, _ := strconv.Unquote(imp.Path.Value); path != viewerPkg {
			continue
		}
		switch {
		case imp.Name == nil:
			local = "viewer"
		case imp.Name.Name == ".":
			makes = append(makes, fset.Position(imp.Pos()).String()+" (dot import)")
		case imp.Name.Name != "_":
			local = imp.Name.Name
		}
	}
	isViewerType := func(e ast.Expr) bool {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok || local == "" || sel.Sel.Name != "Viewer" {
			return false
		}
		pkg, ok := sel.X.(*ast.Ident)
		return ok && pkg.Name == local
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CompositeLit:
			if isViewerType(n.Type) {
				makes = append(makes, fset.Position(n.Pos()).String())
			}
		case *ast.ValueSpec: // var v viewer.Viewer
			if n.Type != nil && isViewerType(n.Type) {
				makes = append(makes, fset.Position(n.Pos()).String())
			}
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "new" && len(n.Args) == 1 && isViewerType(n.Args[0]) {
				makes = append(makes, fset.Position(n.Pos()).String())
			}
			switch fn := n.Fun.(type) {
			case *ast.SelectorExpr:
				if fn.Sel.Name == "WithViewer" {
					plants = append(plants, fset.Position(n.Pos()).String())
				}
			case *ast.Ident:
				if fn.Name == "WithViewer" {
					plants = append(plants, fset.Position(n.Pos()).String())
				}
			}
		}
		return true
	})
	return makes, plants
}

func TestViewer_NoLiteralOutsideTheBuilder(t *testing.T) {
	var made, planted []string
	fset := token.NewFileSet()
	for _, root := range []string{"..", filepath.FromSlash("../../cmd")} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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
			makes, plants := viewerMisuse(fset, f)
			if _, ok := mayMakeViewer[path]; !ok {
				made = append(made, makes...)
			}
			if _, ok := mayPlantViewer[path]; !ok {
				planted = append(planted, plants...)
			}
			return nil
		})
		require.NoError(t, err)
	}
	require.Empty(t, made, "a viewer is made only by the builders: %v", mayMakeViewer)
	require.Empty(t, planted, "WithViewer is called only by the builders: %v", mayPlantViewer)
}

// The scan has teeth: each way round it that a reviewer found is caught.
func TestViewer_TheScanSeesEveryWayToMakeOne(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		wantMakes  int
		wantPlants int
	}{
		{"literal", `package p; import "` + viewerPkg + `"; var _ = viewer.Viewer{Kind: viewer.Admin}`, 1, 0},
		{"var declaration", `package p; import "` + viewerPkg + `"; func f() { var v viewer.Viewer; _ = v }`, 1, 0},
		{"new", `package p; import "` + viewerPkg + `"; func f() { _ = new(viewer.Viewer) }`, 1, 0},
		{"aliased import", `package p; import vw "` + viewerPkg + `"; var _ = vw.Viewer{}`, 1, 0},
		{"dot import", `package p; import . "` + viewerPkg + `"; var _ = Viewer{}`, 1, 0},
		{"a parameter or field of the type is only a reader", `package p; import "` + viewerPkg + `"; type T struct{ v viewer.Viewer }; func f(v viewer.Viewer) viewer.Viewer { return v }`, 0, 0},
		{"another package's Viewer is not ours", `package p; import "other/viewer"; var _ = viewer.Viewer{}`, 0, 0},
		{"WithViewer through an alias", `package p; import m "x/middleware"; func f() { _ = m.WithViewer(nil, nil) }`, 0, 1},
		{"WithViewer inside the package", `package p; func f() { _ = WithViewer(nil, nil) }`, 0, 1},
		{"editing a fetched viewer and re-planting it", `package p; import (m "x/middleware"; "` + viewerPkg + `"); func f() { v, _ := m.ViewerFrom(nil); v.Kind = viewer.Admin; _ = m.WithViewer(nil, v) }`, 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, "x.go", tc.src, 0)
			require.NoError(t, err)
			makes, plants := viewerMisuse(fset, f)
			require.Len(t, makes, tc.wantMakes)
			require.Len(t, plants, tc.wantPlants)
		})
	}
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

			// The send-time check is about the follower, whoever's request it runs
			// inside: a context that carries somebody else's viewer (an
			// administrator's, a requester's) must change nothing. Both are asked and
			// must agree with the answer on a bare context.
			entitled := func() bool {
				bare, err := h.srv.StillEntitled(ctx, staff, tk.ID, notification.SwitchFollow)
				require.NoError(t, err)
				for _, other := range []viewer.Viewer{
					{Kind: viewer.Admin, UserID: h.adminID},
					{Kind: viewer.Requester, UserID: h.userID},
					{Kind: viewer.Staff, UserID: h.staffID, Scope: viewer.Scope{Enforced: false}},
				} {
					got, err := h.srv.StillEntitled(authmw.WithViewer(ctx, other), staff, tk.ID, notification.SwitchFollow)
					require.NoError(t, err)
					require.Equal(t, bare, got, "the context's viewer (%s) is not the follower", other.Kind)
				}
				return bare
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

// ── the group guard on the ticket list reads the request's viewer ────────────

// scopeKeyFlaky is the real settings store whose single-key read of
// ticket_scope_enforced fails, the batch read (the viewer's) untouched: the
// fault a second, independent read of the setting is exposed to.
type scopeKeyFlaky struct{ *adminstore.Store }

func (f scopeKeyFlaky) Get(ctx context.Context, key string) ([]byte, error) {
	if key == admin.KeyTicketScopeEnforced {
		return nil, errors.New("settings read failed")
	}
	return f.Store.Get(ctx, key)
}

// scopeLoads is how many times a staff member's scope was loaded.
func (r *recorder) scopeLoads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, q := range r.sql {
		if strings.Contains(q, "name: StaffScopeForUser") {
			n++
		}
	}
	return n
}

// "You are not a member of that group" is answered from the scope the request's
// viewer already holds, loaded once with it: not from a second read of
// ticket_scope_enforced (which, failing, read as "off" and skipped the check, so
// the guard could disagree with the viewer beside it) and not from a second load
// of the groups. Both answers are still right: refused for a group the staff
// member is not in, served for one they are.
func TestListTickets_GroupGuardReadsTheRequestsViewer(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketScopeEnforced, true))
	mine, err := h.groupSvc.Create(ctx, "Mine", "")
	require.NoError(t, err)
	require.NoError(t, h.groupSvc.AddMember(ctx, mine.ID, h.staffID))
	other, err := h.groupSvc.Create(ctx, "Other", "")
	require.NoError(t, err)

	rec := &recorder{DBTX: h.tx}
	q := dbgen.New(rec)
	h.srv.SetAdminServiceForTest(admin.NewService(scopeKeyFlaky{adminstore.New(q)}))
	h.srv.SetGroupsForTest(group.NewService(groupstore.New(q)))
	staff := h.session(t, asStaff)

	rec.reset()
	res := h.doSession(t, staff, http.MethodGet, "/api/v1/tickets?assignee_group_id="+other.ID.String(), nil)
	var body struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal(readAll(t, res), &body))
	require.Equal(t, http.StatusForbidden, res.StatusCode, "refused although a second read of the setting would have failed")
	require.Equal(t, "you are not a member of that group", body.Error.Message)
	require.Equal(t, 1, rec.scopeLoads(), "the scope is loaded once, for the viewer")

	rec.reset()
	res = h.doSession(t, staff, http.MethodGet, "/api/v1/tickets?assignee_group_id="+mine.ID.String(), nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, 1, rec.scopeLoads())
}

// Every GuestAuth in the routers is given the guest's catalogue levels: a guest
// router mounted without them would hand its viewer zero levels, and the guest
// views that move onto the viewer would show a link holder nothing below the
// category.
func TestGuestRouter_EveryGuestAuthGetsTheLevels(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "routes.go", nil, 0)
	require.NoError(t, err)
	n := 0
	ast.Inspect(f, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "GuestAuth" {
			return true
		}
		n++
		require.Len(t, call.Args, 2, "%s", fset.Position(call.Pos()))
		arg, ok := call.Args[1].(*ast.SelectorExpr)
		require.True(t, ok && arg.Sel.Name == "guestLevels", "%s: GuestAuth takes s.guestLevels", fset.Position(call.Pos()))
		return true
	})
	require.GreaterOrEqual(t, n, 3, "the three guest groups")
}
