package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The ticket views over HTTP (H3 WP-B): links are staff data, an attachment that
// is refused is the one that is missing, and a status is counted by assignment.

// ── H3.6 links ───────────────────────────────────────────────────────────────

// A requester's links route is 403 (D8), after requireTicketAccess's 404 for a
// ticket out of their reach, with the role refusal's own words.
func TestRequester_LinksRoutesAre403(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mine := ticketFor(t, h, "Mine", h.userID)
	other := ticketFor(t, h, "Also mine", h.userID)
	foreign := ticketFor(t, h, "Staff's own", h.staffID)
	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, mine.ID, other.ID, ticket.LinkRelatedTo, staff))
	cookie := h.session(t, asReporter)

	calls := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/tickets/%s/links", nil},
		{http.MethodPost, "/api/v1/tickets/%s/links", map[string]any{"target_id": other.ID.String(), "link_type": "related_to"}},
		{http.MethodPost, "/api/v1/tickets/%s/links", map[string]any{"target_id": other.ID.String(), "link_type": "not-a-type"}},
		{http.MethodDelete, "/api/v1/tickets/%s/links/" + other.ID.String() + "/related_to", nil},
		{http.MethodDelete, "/api/v1/tickets/%s/links/" + other.ID.String() + "/not-a-type", nil},
	}
	for _, c := range calls {
		res := h.doSession(t, cookie, c.method, fmt.Sprintf(c.path, mine.ID), c.body)
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s %s: %s", c.method, c.path, b)
		require.Equal(t, "forbidden", errCode(t, b))
		require.Contains(t, string(b), "insufficient permissions")

		// A ticket they cannot open is still the 404 the gate gives.
		res = h.doSession(t, cookie, c.method, fmt.Sprintf(c.path, foreign.ID), c.body)
		require.Equal(t, http.StatusNotFound, res.StatusCode, "%s %s", c.method, c.path)
		res.Body.Close()
	}
	links, _ := h.ticketSvc.ListLinks(ctx, mine.ID)
	require.Len(t, links, 1, "the staff link is still there")

	// Staff and administrators are not affected.
	for _, w := range []who{asStaff, asAdmin} {
		res := h.doSession(t, h.session(t, w), http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/links", mine.ID), nil)
		require.Equal(t, http.StatusOK, status(t, res))
	}
}

// Scope enforcement: a staff member is sent only the links whose other end they
// may open (#391), by the same rule as every other surface.
func TestLinks_StaffInScopeDoNotSeeAnInvisibleOtherEnd(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	other, err := h.categorySvc.CreateCategoryWithDescription(ctx, "Elsewhere "+uuid.NewString()[:6], "", 9)
	require.NoError(t, err)

	grp, err := h.groupSvc.Create(ctx, "Scoped "+uuid.NewString()[:6], "d")
	require.NoError(t, err)
	require.NoError(t, h.groupSvc.AddMember(ctx, grp.ID, h.staffID))
	require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: grp.ID, CategoryID: h.catID}))

	here := ticketFor(t, h, "In scope", h.userID)
	alsoHere := ticketFor(t, h, "Also in scope", h.userID)
	away, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Out of scope", Description: "x", CategoryID: other.ID, ReporterUserID: &h.userID})
	require.NoError(t, err)
	admin := ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, here.ID, alsoHere.ID, ticket.LinkRelatedTo, admin))
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, here.ID, away.ID, ticket.LinkParentChild, admin))
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, away.ID, here.ID, ticket.LinkCausedBy, admin))

	list := func(cookie string) []map[string]any {
		res := h.doSession(t, cookie, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/links", here.ID), nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		var out []map[string]any
		require.NoError(t, json.Unmarshal(b, &out))
		return out
	}
	require.Len(t, list(h.session(t, asStaff)), 3, "enforcement off: staff see every link")

	require.NoError(t, h.adminSvc.SetBool(ctx, adminKeyScope(), true))
	got := list(h.session(t, asStaff))
	require.Len(t, got, 1, "enforcement on: only the link whose other end they may open")
	require.Equal(t, alsoHere.ID.String(), got[0]["target_id"])

	require.Len(t, list(h.session(t, asAdmin)), 3, "an administrator is not narrowed by scope")
}

// The audit feed leaves out what the links list does, with the change details on
// or off, for a link made or removed and from either end.
func TestTicketAudit_StaffInScopeDoNotSeeALinkToAnInvisibleTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	other, err := h.categorySvc.CreateCategoryWithDescription(ctx, "Elsewhere "+uuid.NewString()[:6], "", 9)
	require.NoError(t, err)
	grp, err := h.groupSvc.Create(ctx, "Scoped "+uuid.NewString()[:6], "d")
	require.NoError(t, err)
	require.NoError(t, h.groupSvc.AddMember(ctx, grp.ID, h.staffID))
	require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: grp.ID, CategoryID: h.catID}))

	here := ticketFor(t, h, "In scope", h.userID)
	alsoHere := ticketFor(t, h, "Also in scope", h.userID)
	away, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Out of scope", Description: "x", CategoryID: other.ID, ReporterUserID: &h.userID})
	require.NoError(t, err)
	adm := ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, here.ID, alsoHere.ID, ticket.LinkRelatedTo, adm))
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, here.ID, away.ID, ticket.LinkParentChild, adm))
	require.NoError(t, h.ticketSvc.RemoveLink(ctx, viewerOfActor(adm), here.ID, away.ID, ticket.LinkParentChild, adm))
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, away.ID, here.ID, ticket.LinkCausedBy, adm))
	require.NoError(t, h.adminSvc.SetBool(ctx, adminKeyScope(), true))

	feed := func(cookie string) (string, int) {
		res := h.doSession(t, cookie, http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/audit", here.ID), nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		var es []struct{ Action string }
		require.NoError(t, json.Unmarshal(b, &es))
		n := 0
		for _, e := range es {
			if e.Action == "linked" || e.Action == "unlinked" {
				n++
			}
		}
		return string(b), n
	}
	for _, details := range []bool{false, true} {
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyStaffCanViewTicketChangeHistory, details))
		body, n := feed(h.session(t, asStaff))
		require.Equal(t, 1, n, "details %v: only the link whose other end they may open", details)
		require.NotContains(t, body, away.ID.String())
		require.Equal(t, details, strings.Contains(body, alsoHere.ID.String()))
	}
	_, n := feed(h.session(t, asAdmin))
	require.Equal(t, 3, n, "an administrator sees both links made and the one removed; the link from the other ticket is on that ticket's feed")
}

// A follow-up's "created" entry names its original only to somebody who may open
// that ticket, here one outside the staff member's groups.
func TestTicketAudit_TheOriginalOfAFollowUpFollowsScope(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	other, err := h.categorySvc.CreateCategoryWithDescription(ctx, "Elsewhere "+uuid.NewString()[:6], "", 9)
	require.NoError(t, err)
	original, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Out of scope", Description: "x", CategoryID: other.ID, ReporterUserID: &h.userID})
	require.NoError(t, err)
	adm := ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}
	require.NoError(t, h.ticketSvc.Close(ctx, original.ID, adm))
	followUp, err := h.ticketSvc.CreateFollowUp(ctx, original.ID, "GHD", ticket.ChannelWeb, adm)
	require.NoError(t, err)
	// Assigned to them, so they may open the follow-up and not the original.
	_, err = h.ticketSvc.Update(ctx, followUp.ID, ticket.Patch{Assign: &ticket.Assignment{UserID: &h.staffID}}, adm)
	require.NoError(t, err)
	require.NoError(t, h.adminSvc.SetBool(ctx, adminKeyScope(), true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyStaffCanViewTicketChangeHistory, true))

	for name, tc := range map[string]struct {
		role  who
		named bool
	}{"limited staff": {asStaff, false}, "administrator": {asAdmin, true}} {
		t.Run(name, func(t *testing.T) {
			res := h.doSession(t, h.session(t, tc.role), http.MethodGet, fmt.Sprintf("/api/v1/tickets/%s/audit", followUp.ID), nil)
			b := readAll(t, res)
			require.Equal(t, http.StatusOK, res.StatusCode, string(b))
			require.Contains(t, string(b), `"created"`)
			require.Equal(t, tc.named, strings.Contains(string(b), original.ID.String()))
		})
	}
}

func adminKeyScope() string { return admin.KeyTicketScopeEnforced }

// ── H3.5 attachments ─────────────────────────────────────────────────────────

// quarantined is on the REST attachment for every role, true exactly when the
// scanner named the file, and a requester is never sent the verdict or the
// ticket id.
func TestAttachments_QuarantinedOnRESTForEveryRole(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	virus := "Eicar-Test-Signature"
	no := false
	tk := ticketFor(t, h, "Has files", h.userID)
	badID := addAttachmentRow(t, h, tk.ID, "sample.exe.zip", &virus, &no)
	okID := addAttachmentRow(t, h, tk.ID, "notes.txt", nil, &no)

	roles := map[string]func() *http.Response{
		"requester": func() *http.Response {
			return h.doAsUser(t, http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/attachments", nil)
		},
		"staff": func() *http.Response {
			return h.doSession(t, h.session(t, asStaff), http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/attachments", nil)
		},
		"admin": func() *http.Response {
			return h.doSession(t, h.session(t, asAdmin), http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/attachments", nil)
		},
		"api key": func() *http.Response {
			return h.do(t, http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/attachments", nil)
		},
	}
	for name, call := range roles {
		t.Run(name, func(t *testing.T) {
			res := call()
			b := readAll(t, res)
			require.Equal(t, http.StatusOK, res.StatusCode, string(b))
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(b, &rows))
			byID := map[string]map[string]any{}
			for _, r := range rows {
				byID[r["id"].(string)] = r
			}
			require.Len(t, byID, 2)
			require.Equal(t, true, byID[badID.String()]["quarantined"])
			require.Equal(t, false, byID[okID.String()]["quarantined"])
			require.Equal(t, virus, byID[badID.String()]["virus_name"])
			if name == "requester" {
				for _, r := range rows {
					require.NotContains(t, r, "ticket_id")
					require.NotContains(t, r, "reputation")
					require.Contains(t, r, "reputation_url", "the link is free and everybody gets it")
				}
			}
		})
	}

	// The upload's 201 is the same row, shaped by the same function: it used to
	// send the domain row as built, which gave a requester ticket_id and a guest
	// the ticket's UUID.
	decodeRow := func(t *testing.T, res *http.Response) map[string]any {
		t.Helper()
		b := readAll(t, res)
		require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
		var row map[string]any
		require.NoError(t, json.Unmarshal(b, &row))
		return row
	}
	t.Run("upload 201 to a requester", func(t *testing.T) {
		row := decodeRow(t, uploadAttachmentAs(t, h, h.asRequester, tk.ID.String(), "mine.txt", []byte("log")))
		require.NotContains(t, row, "ticket_id")
		require.NotContains(t, row, "reputation")
		require.Equal(t, false, row["quarantined"])
		require.Contains(t, row, "reputation_url")
		require.ElementsMatch(t, ticket.RequesterAttachmentKeys(), keysOf(row), "exactly the requester's keys")
	})
	t.Run("upload 201 to staff", func(t *testing.T) {
		row := decodeRow(t, uploadAttachmentAs(t, h, h.apiKey, tk.ID.String(), "staffs.txt", []byte("log")))
		require.Equal(t, tk.ID.String(), row["ticket_id"], "staff keep the row as built")
		require.Equal(t, false, row["quarantined"])
	})
	t.Run("upload 201 to a guest", func(t *testing.T) {
		_, token := seedGuestTicket(t, h)
		setGuestUploads(t, h, true)
		row := decodeRow(t, uploadGuestAttachment(t, h, token, "photo.txt", []byte("what it looks like")))
		require.NotContains(t, row, "ticket_id", "a guest is not given the ticket's id")
		require.NotContains(t, row, "reputation")
		require.Equal(t, false, row["quarantined"])
		require.ElementsMatch(t, ticket.RequesterAttachmentKeys(), keysOf(row))
	})
}

// An attachment on another ticket and one that does not exist are the same
// answer to every caller, word for word (the id aside, which they sent), on the
// download and on the reputation re-check. It used to say "attachment not found
// on this ticket" for one and "not found: attachment <id>" for the other.
func TestDownload_AttachmentOfAnotherTicketIsNotFoundVerbatim(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mine := ticketFor(t, h, "Mine", h.userID)
	theirs := ticketFor(t, h, "Theirs", h.userID)
	elsewhere := addAttachmentRow(t, h, theirs.ID, "theirs.txt", nil, nil)
	missing := uuid.New()

	type caller struct {
		name string
		do   func(method, path string) *http.Response
	}
	callers := []caller{
		{"requester", func(m, p string) *http.Response { return h.doAsUser(t, m, p, nil) }},
		{"staff", func(m, p string) *http.Response { return h.doSession(t, h.session(t, asStaff), m, p, nil) }},
		{"admin", func(m, p string) *http.Response { return h.doSession(t, h.session(t, asAdmin), m, p, nil) }},
		{"api key", func(m, p string) *http.Response { return h.do(t, m, p, nil) }},
	}
	for _, c := range callers {
		for _, route := range []struct{ method, suffix string }{
			{http.MethodGet, ""},
			{http.MethodPost, "/reputation"},
		} {
			if route.suffix != "" && c.name != "staff" && c.name != "admin" {
				continue // the re-check is a staff session action
			}
			t.Run(c.name+route.suffix, func(t *testing.T) {
				path := func(id uuid.UUID) string {
					return "/api/v1/tickets/" + mine.ID.String() + "/attachments/" + id.String() + route.suffix
				}
				refused := c.do(route.method, path(elsewhere))
				refusedBody := readAll(t, refused)
				gone := c.do(route.method, path(missing))
				goneBody := readAll(t, gone)

				require.Equal(t, http.StatusNotFound, refused.StatusCode, string(refusedBody))
				require.Equal(t, gone.StatusCode, refused.StatusCode)
				require.Equal(t, strings.ReplaceAll(string(goneBody), missing.String(), "<id>"),
					strings.ReplaceAll(string(refusedBody), elsewhere.String(), "<id>"),
					"a refused attachment must be indistinguishable from a missing one")
				require.NotContains(t, string(refusedBody), "on this ticket")
			})
		}
	}
}

// The three recorded protections hold on a download through AttachmentOn: the
// blob type, Content-Disposition, and the Sec-Fetch-Dest refusal with Vary (plus
// H1/H2's Cache-Control). Their own tests (handler_attachments_disposition_test,
// handler_attachments_fetchdest_test, handler_attachments_download_test) stay as
// they were; this is the one check that a requester's download, which is the
// path this package changed, carries all of them.
func TestDownload_ProtectionsUnchanged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := ticketFor(t, h, "Mine", h.userID)
	up := uploadNamed(t, h, tk.ID.String(), "report.pdf", []byte("%PDF-1.4 not really"))
	up.Body.Close()
	require.Equal(t, http.StatusCreated, up.StatusCode)
	path := "/api/v1/tickets/" + tk.ID.String() + "/attachments/" + attachmentIDNamed(t, h, tk.ID.String(), "report.pdf")

	res := h.doAsUser(t, http.MethodGet, path, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.Equal(t, "application/octet-stream", res.Header.Get("Content-Type"))
	require.Contains(t, res.Header.Get("Content-Disposition"), "attachment")
	require.Contains(t, strings.Join(res.Header.Values("Vary"), ","), "Sec-Fetch-Dest")
	require.Equal(t, "private, no-cache", res.Header.Get("Cache-Control"))

	// A request that is going to render it is refused.
	req := httptest.NewRequest(http.MethodGet, path, nil)
	h.authorize(t, req, h.asRequester)
	req.Header.Set("Sec-Fetch-Dest", "image")
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code)
}

// ── H3.8 statuses ────────────────────────────────────────────────────────────

// GET /statuses counts for the caller, through the one service function: an
// administrator every ticket, staff those assigned to them, a requester their
// own.
func TestStatuses_REST_CountedByKind(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mine := ticketFor(t, h, "Reported by the requester", h.userID)
	held := ticketFor(t, h, "Held by staff", h.adminID)
	staff := ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}
	_, err := h.ticketSvc.Assign(ctx, held.ID, &h.staffID, nil, staff)
	require.NoError(t, err)
	_ = mine

	newID := statusIDNamed(t, h, ticket.StatusNameNew).String()
	count := func(res *http.Response) int64 {
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		var rows []struct {
			ID    string `json:"id"`
			Count int64  `json:"ticket_count"`
		}
		require.NoError(t, json.Unmarshal(b, &rows))
		for _, r := range rows {
			if r.ID == newID {
				return r.Count
			}
		}
		t.Fatalf("no New status in %s", b)
		return 0
	}
	require.Equal(t, int64(1), count(h.doAsUser(t, http.MethodGet, "/api/v1/statuses", nil)), "a requester: their own")
	require.Equal(t, int64(1), count(h.doSession(t, h.session(t, asStaff), http.MethodGet, "/api/v1/statuses", nil)), "staff: assigned to them")
	require.GreaterOrEqual(t, count(h.doSession(t, h.session(t, asAdmin), http.MethodGet, "/api/v1/statuses", nil)), int64(2), "an administrator: every ticket")
}
