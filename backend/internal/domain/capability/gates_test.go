package capability_test

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

func profileNamed(t *testing.T, name string) capability.Profile {
	t.Helper()
	for _, p := range capability.Profiles {
		if p.Name == name {
			return p
		}
	}
	t.Fatalf("no profile %s", name)
	return capability.Profile{}
}

// GateOpen answers from the profile's settings and the shipped defaults, for
// the persona a cell is read for. The cases are the ones a boolean cannot say.
func TestGateOpen_Answers(t *testing.T) {
	cases := []struct {
		profile, gate string
		persona       capability.Persona
		want          bool
	}{
		// Defaults: everything off, the MCP endpoint on.
		{capability.BaseProfile, "guest_submission_enabled", capability.Anonymous, false},
		{capability.BaseProfile, "users_show_items", capability.Requester, false},
		{capability.BaseProfile, "mcp_enabled", capability.Requester, true},
		{capability.BaseProfile, "staff_can_create_api_keys", capability.Staff, false},
		// Guest submission opens the guest form and nothing below it.
		{"guests_on", "guest_submission_enabled", capability.Guest, true},
		{"guests_on", "guests_show_types", capability.Guest, false},
		{"guests_on", "guest_attachments_enabled", capability.Guest, false},
		// A profile that sets what needs guest submission sets it, so the gates
		// that hang on it read open.
		{"guests_attach", "guest_submission_enabled", capability.Guest, true},
		{"guests_attach", "guest_attachments_enabled", capability.Guest, true},
		{"guests_types_items", "guest_submission_enabled", capability.Anonymous, true},
		{"guests_types_items", "guests_show_types", capability.Anonymous, true},
		{"guests_types_items", "guests_show_items", capability.Guest, true},
		// A registered requester's item switch is its own.
		{"users_items", "users_show_items", capability.Requester, true},
		{"users_items", "guests_show_items", capability.Guest, false},
		// mcp_off CLOSES the gate.
		{"mcp_off", "mcp_enabled", capability.Requester, false},
		// closed_reopen_policy is not a boolean: "staff_admin" admits staff and
		// admin, "admin" admits admin only, off admits nobody.
		{capability.BaseProfile, "closed_reopen_policy", capability.Staff, false},
		{capability.BaseProfile, "closed_reopen_policy", capability.Admin, false},
		{"reopen_staff", "closed_reopen_policy", capability.Staff, true},
		{"reopen_staff", "closed_reopen_policy", capability.Admin, true},
		{"reopen_admin", "closed_reopen_policy", capability.Staff, false},
		{"reopen_admin", "closed_reopen_policy", capability.Admin, true},
		{"reopen_admin", "closed_reopen_policy", capability.Requester, false},
		// available_queue_roles is a list: administrators always may, staff only
		// when it names them.
		{capability.BaseProfile, "available_queue_roles", capability.Staff, false},
		{capability.BaseProfile, "available_queue_roles", capability.Admin, true},
		{"available_staff", "available_queue_roles", capability.Staff, true},
		{"available_staff", "available_queue_roles", capability.Requester, false},
		// The settings the profiles flip that no cell is gated on.
		{"scope_on", "ticket_scope_enforced", capability.Staff, true},
		{capability.BaseProfile, "ticket_scope_enforced", capability.Staff, false},
		{"sla_on", "sla_enabled", capability.Staff, true},
		// Not a gate, and not a profile: false, never a guess.
		{capability.BaseProfile, "no_such_gate", capability.Staff, false},
		{"no_such_profile", "mcp_enabled", capability.Staff, false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, capability.GateOpen(tc.profile, tc.gate, tc.persona), "%s / %s / %s", tc.profile, tc.gate, tc.persona)
	}
}

// Every gate a cell, a profile or an exception names is one GateOpen answers
// for, and every setting a profile sets is a real one.
func TestGateOpen_KnowsEveryGateThatIsNamed(t *testing.T) {
	known := map[string]bool{}
	for _, g := range capability.Gates() {
		known[g] = true
		_, isSetting := admin.Policy(g)
		require.True(t, isSetting, "%s: GateOpen answers for a key that is not a setting", g)
	}
	for c, rules := range capability.Rows() {
		for i, r := range rules {
			if r.Gate != "" {
				require.True(t, known[r.Gate], "%s / %s: gate %q is not one GateOpen answers for", c, capability.Persona(i), r.Gate)
			}
		}
	}
	for _, p := range capability.Profiles {
		for key := range p.Sets {
			_, isSetting := admin.Policy(key)
			require.True(t, isSetting, "%s sets %q, which is not a setting", p.Name, key)
			require.True(t, known[key], "%s sets %q and GateOpen does not answer for it", p.Name, key)
		}
	}
	for _, e := range capability.Exceptions {
		for _, g := range e.When.Gates {
			require.True(t, known[g.Gate], "%s / %s: condition names %q, which GateOpen does not answer for", e.Route, e.Cap, g.Gate)
		}
	}
}

// A profile that flips a setting must be reported: for every setting a profile
// sets, GateOpen says something different from the base for some persona. A
// gate GateOpen reports as changed was set by the profile (directly, or the
// one it depends on): it does not invent a flip.
func TestGateOpen_ReportsEveryFlipAProfileMakes(t *testing.T) {
	// The gates that read open only while guest submission is: effective values.
	dependsOnSubmission := map[string]bool{
		"guests_show_types": true, "guests_show_items": true, "guest_attachments_enabled": true,
	}
	personas := []capability.Persona{capability.Anonymous, capability.Guest, capability.Requester, capability.CC, capability.Staff, capability.Admin}
	for _, p := range capability.Profiles {
		for key := range p.Sets {
			flipped := false
			for _, who := range personas {
				if capability.GateOpen(p.Name, key, who) != capability.GateOpen(capability.BaseProfile, key, who) {
					flipped = true
				}
			}
			require.True(t, flipped, "%s sets %s and GateOpen reports no change from the base for any persona", p.Name, key)
		}
		for _, g := range capability.Gates() {
			for _, who := range personas {
				if capability.GateOpen(p.Name, g, who) == capability.GateOpen(capability.BaseProfile, g, who) {
					continue
				}
				_, direct := p.Sets[g]
				_, viaSubmission := p.Sets["guest_submission_enabled"]
				require.True(t, direct || (dependsOnSubmission[g] && viaSubmission),
					"GateOpen(%s, %s, %s) differs from the base and the profile does not set it", p.Name, g, who)
			}
		}
	}
}

// Every gate a cell carries is exercised in both states by some profile (the
// base counts): one run where it is open for the cell's persona and one where it
// is closed, so no gated cell is only ever checked one way.
func TestGateOpen_EveryGatedCellHasBothStates(t *testing.T) {
	names := []string{capability.BaseProfile}
	for _, p := range capability.Profiles {
		names = append(names, p.Name)
	}
	var problems []string
	for c, rules := range capability.Rows() {
		for i, r := range rules {
			if r.Gate == "" {
				continue
			}
			who := capability.Persona(i)
			open, closed := false, false
			for _, n := range names {
				if capability.GateOpen(n, r.Gate, who) {
					open = true
				} else {
					closed = true
				}
			}
			if !open || !closed {
				problems = append(problems, string(c)+" / "+who.String()+" / "+r.Gate)
			}
		}
	}
	sort.Strings(problems)
	require.Empty(t, problems, "a gated cell that no profile run sees both open and closed")
}

// The two policies that are not booleans each have the profile that opens them
// for the persona whose cell differs: staff for the staff-and-admin policy, an
// administrator alone for the admin policy.
func TestProfiles_TheReopenPolicyHasAProfileForEachValue(t *testing.T) {
	require.Equal(t, `"staff_admin"`, profileNamed(t, "reopen_staff").Sets["closed_reopen_policy"])
	require.Equal(t, `"admin"`, profileNamed(t, "reopen_admin").Sets["closed_reopen_policy"])
}

// The effective values, for settings no profile happens to set: a guest gate is
// open only while guest submission is, and an item only while its type is.
func TestGateOpen_TheGuestGatesHangOnGuestSubmission(t *testing.T) {
	g := func(sets map[string]string, gate string) bool {
		return capability.GateOpenWith(sets, gate, capability.Guest)
	}
	on := `true`
	require.False(t, g(map[string]string{"guests_show_types": on}, "guests_show_types"), "types on, submission off")
	require.True(t, g(map[string]string{"guests_show_types": on, "guest_submission_enabled": on}, "guests_show_types"))
	require.False(t, g(map[string]string{"guest_attachments_enabled": on}, "guest_attachments_enabled"), "attachments on, submission off")
	require.True(t, g(map[string]string{"guest_attachments_enabled": on, "guest_submission_enabled": on}, "guest_attachments_enabled"))
	require.False(t, g(map[string]string{"guests_show_items": on, "guest_submission_enabled": on}, "guests_show_items"), "items on, types off")
	require.True(t, g(map[string]string{"guests_show_items": on, "guests_show_types": on, "guest_submission_enabled": on}, "guests_show_items"))
	// A registered requester's item switch does not hang on guest submission.
	require.True(t, capability.GateOpenWith(map[string]string{"users_show_items": on}, "users_show_items", capability.Requester))
}

// GateReads is the settings GateOpen reads to answer for a gate. A matrix that sends a
// key in a profile because the profile sets something its gate reads (and not only
// because the answer flipped) is only as good as this list: a setting the gate reads
// and the list leaves out is a profile that is not run where it matters. The list is
// held to the code by perturbation: no setting outside it changes the gate's answer for
// any persona, starting from the defaults and from every setting turned on.
func TestCapability_GateReadsNamesEverySettingTheGateReads(t *testing.T) {
	personas := []capability.Persona{capability.Anonymous, capability.Guest, capability.Requester, capability.CC, capability.Staff, capability.Admin}
	allOn := map[string]string{"closed_reopen_policy": `"staff_admin"`, "available_queue_roles": `["staff"]`}
	for _, g := range capability.Gates() {
		if _, ok := allOn[g]; !ok {
			allOn[g] = "true"
		}
	}
	values := []string{"true", "false", `"admin"`, `"staff_admin"`, `"off"`, `[]`, `["staff"]`}
	bases := []map[string]string{nil, allOn}
	for _, g := range capability.Gates() {
		reads := capability.GateReads(g)
		require.Contains(t, reads, g, "%s: a gate reads its own setting", g)
		isRead := map[string]bool{}
		for _, r := range reads {
			isRead[r] = true
			require.Contains(t, capability.Gates(), r, "%s reads %s, which GateOpen does not know", g, r)
		}
		for _, s := range capability.Gates() {
			if isRead[s] {
				continue
			}
			for _, base := range bases {
				for _, v := range values {
					with := map[string]string{}
					for k, x := range base {
						with[k] = x
					}
					with[s] = v
					for _, who := range personas {
						require.Equal(t, capability.GateOpenWith(base, g, who), capability.GateOpenWith(with, g, who),
							"%s is read by %s (set to %s) and GateReads(%s) does not name it", s, g, v, g)
					}
				}
			}
		}
	}
	require.Nil(t, capability.GateReads("no_such_setting"), "a gate nobody reports reads nothing")
}

// ProfileTouches is whether a profile sets any setting a gate reads: the reason to
// send a gate's keys in that profile whether or not the answer for a persona flipped
// (closed_reopen_policy "admin" leaves the staff cell closed, and is the profile that
// exists to show it).
func TestCapability_ProfileTouches(t *testing.T) {
	cases := []struct {
		profile, gate string
		want          bool
	}{
		{"reopen_admin", "closed_reopen_policy", true},
		{"reopen_staff", "closed_reopen_policy", true},
		{"reopen_admin", "guest_submission_enabled", false},
		{"guests_on", "guests_show_items", true}, // an item hangs on guest submission, which the profile sets
		{"guests_on", "users_show_items", false},
		{"users_items", "guests_show_items", false},
		{"mcp_off", "mcp_enabled", true},
		{"scope_on", "ticket_scope_enforced", true},
		{capability.BaseProfile, "closed_reopen_policy", false},
		{"no_such_profile", "closed_reopen_policy", false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, capability.ProfileTouches(tc.profile, tc.gate), "%s / %s", tc.profile, tc.gate)
	}
}

// audit_mask_requester_names (R.21, G2): "everywhere" is the shipped value and masks a
// requester's name in the admin log and in the ticket's own logs; "admin_log" and
// "ticket_log" mask one of the two. The gate reads open when the mask lets a requester's
// name through somewhere, and SettingValue says which view.
func TestCapability_TheAuditMaskIsOpenWhereARequesterIsNamed(t *testing.T) {
	for _, who := range []capability.Persona{capability.Staff, capability.Admin} {
		require.False(t, capability.GateOpen(capability.BaseProfile, "audit_mask_requester_names", who), "everywhere is the default")
		require.True(t, capability.GateOpen("audit_mask_admin_log", "audit_mask_requester_names", who))
		require.True(t, capability.GateOpen("audit_mask_ticket_log", "audit_mask_requester_names", who))
	}
	for profile, want := range map[string]string{
		capability.BaseProfile: `"everywhere"`, "audit_mask_admin_log": `"admin_log"`, "audit_mask_ticket_log": `"ticket_log"`, "scope_on": `"everywhere"`,
	} {
		got, ok := capability.SettingValue(profile, "audit_mask_requester_names")
		require.True(t, ok, profile)
		require.Equal(t, want, got, profile)
	}
	_, ok := capability.SettingValue(capability.BaseProfile, "no_such_setting")
	require.False(t, ok)
	_, ok = capability.SettingValue("no_such_profile", "audit_mask_requester_names")
	require.False(t, ok)
	// The mask's two views each have a profile that unmasks it and no other.
	require.Equal(t, `"admin_log"`, profileNamed(t, "audit_mask_admin_log").Sets["audit_mask_requester_names"])
	require.Equal(t, `"ticket_log"`, profileNamed(t, "audit_mask_ticket_log").Sets["audit_mask_requester_names"])
	// The feeds carry what the mask decides: the body cap is on every one of them.
	for _, key := range []string{"GET /api/v1/tickets/{id}/audit", "GET /api/v1/tickets/{id}/history", "GET /api/v1/admin/audit"} {
		require.Contains(t, capability.BodyCaps(key), capability.AuditRequesterNames, key)
	}
}

// The two copy profiles WP-13 adds beside cc_on (DESIGN §5): the third guest
// position (copy recipients only, with the guest switches set that way), and a
// staff member copied outside their scope (the copy switch with scope enforced).
func TestProfiles_CopyProfilesOpenTheirSwitches(t *testing.T) {
	cases := []struct {
		profile, gate string
		p             capability.Persona
		want          bool
	}{
		{"cc_guest_only", "ticket_cc_enabled", capability.CC, true},
		{"cc_guest_only", "guest_cc_enabled", capability.Guest, true},
		{"cc_guest_only", "guest_submission_enabled", capability.Guest, false},
		{"cc_uploads_off", "guest_attachments_enabled", capability.Guest, true},
		{"cc_uploads_off", "ticket_cc_attachments_enabled", capability.CC, false},
		{"cc_uploads_off", "ticket_cc_enabled", capability.CC, true},
		{"cc_scope_on", "ticket_cc_enabled", capability.Staff, true},
		{"cc_scope_on", "ticket_scope_enforced", capability.Staff, true},
		{"cc_scope_on", "guest_cc_enabled", capability.Guest, true},
		{"cc_scope_on", "guest_submission_enabled", capability.Guest, false},
		{"cc_off_position", "ticket_cc_enabled", capability.CC, true},
		{"cc_off_position", "guest_cc_enabled", capability.Guest, false},
		{"cc_off_position", "guest_submission_enabled", capability.Guest, false},
		{capability.BaseProfile, "ticket_cc_enabled", capability.Staff, false},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, capability.GateOpen(tc.profile, tc.gate, tc.p), "%s %s %s", tc.profile, tc.gate, tc.p)
	}
	require.Len(t, capability.Profiles, 22, "15 settings profiles, 5 copy profiles (cc_on, cc_guest_only, cc_uploads_off, cc_scope_on, cc_off_position), connections_on and signup_on")
}
