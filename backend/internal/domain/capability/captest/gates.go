package captest

import (
	"encoding/json"
	"slices"
	"sort"

	. "github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// BaseProfile is the name of the run with every setting at its shipped default.
// It is not in Profiles (it flips nothing); GateOpen reads it as the defaults.
const BaseProfile = "base"

// settingDefault is a setting's shipped value, as PATCH /admin/settings takes it
// (the same spelling as a Profile's Sets). Every key a profile sets or a cell is
// gated on is here; GateOpen answers for these and for no other.
var settingDefault = map[string]string{
	"guest_submission_enabled":  "false",
	"guest_attachments_enabled": "false",
	// The next three: absent is off, because the matrix's database never had
	// users when it migrated. An upgraded install gets true from 000082.
	"guests_show_types":                    "false",
	"guests_show_items":                    "false",
	"users_show_items":                     "false",
	"closed_reopen_policy":                 `"off"`,
	"available_queue_roles":                `[]`,
	"mcp_enabled":                          "true",
	"staff_can_view_ticket_change_history": "false",
	"staff_can_view_follow_audit":          "false",
	"staff_can_create_api_keys":            "false",
	"ticket_scope_enforced":                "false",
	"sla_enabled":                          "false",
	"self_signup_enabled":                  "false",
	"audit_mask_requester_names":           `"everywhere"`, // not a switch: the gate reads open where a requester's name is let through in some view
	"mcp_connections_enabled":              "false",        // absent is off: the matrix's database never went through /setup, which writes it on
	"ticket_cc_enabled":                    "false",        // copy recipients: the master switch
	"guest_cc_enabled":                     "false",        // copy recipients: a copy's address may be one without an account
	"ticket_cc_attachments_enabled":        "false",        // copy recipients: a copy may upload, through its link or signed in (S8); read by itself, the position is checked by the link
	"open_registration_enabled":            "false",        // no cell is gated on it: signup_on sets it so that the accepting path answers 202 and not domain_not_allowed
}

// Gates is every setting key GateOpen answers for, sorted.
func Gates() []string {
	out := make([]string, 0, len(settingDefault))
	for k := range settingDefault {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// GateOpen is whether the setting a cell is gated on lets the persona through,
// in the run named by profile (BaseProfile or a Profile's Name): the one answer
// the matrix reads to say whether a gated cell is open, from the profile's Sets
// and the shipped defaults. It reads the EFFECTIVE value, as the code does:
//
//   - guest_attachments_enabled, guests_show_types and guests_show_items are open
//     only while guest_submission_enabled is (admin.GuestAttachmentsEnabled,
//     catalogue.VisibleLevels), and guests_show_items only while guests_show_types
//     is: an item hangs under a type;
//   - closed_reopen_policy is not a boolean: "staff_admin" opens it to staff and
//     administrators, "admin" to administrators alone, "off" to nobody, and no
//     other persona is ever let through by it;
//   - available_queue_roles is a list: an administrator may always open the
//     Available queue, staff only when the list names "staff", nobody else ever;
//   - mcp_enabled is open by default, so a profile that sets it false CLOSES it.
//
// An unknown profile or an unknown gate is false: a gate nobody reports is never
// read as open. Gates lists the keys it knows.
func GateOpen(profile, gate string, p Persona) bool {
	sets, ok := profileSets(profile)
	if !ok {
		return false
	}
	return gateOpenWith(sets, gate, p)
}

// gateOpenWith is GateOpen for a set of changed settings and not a profile's name.
func gateOpenWith(sets map[string]string, gate string, p Persona) bool {
	if _, known := settingDefault[gate]; !known {
		return false
	}
	boolOf := func(key string) bool {
		var v bool
		_ = json.Unmarshal([]byte(valueOf(sets, key)), &v)
		return v
	}
	switch gate {
	case "guests_show_types", "guest_attachments_enabled":
		return boolOf("guest_submission_enabled") && boolOf(gate)
	case "guests_show_items":
		return boolOf("guest_submission_enabled") && boolOf("guests_show_types") && boolOf(gate)
	case "audit_mask_requester_names":
		var where string
		_ = json.Unmarshal([]byte(valueOf(sets, gate)), &where)
		return where != "everywhere"
	case "closed_reopen_policy":
		var policy string
		_ = json.Unmarshal([]byte(valueOf(sets, gate)), &policy)
		switch {
		case p == Admin:
			return policy == "admin" || policy == "staff_admin"
		case p == Staff:
			return policy == "staff_admin"
		}
		return false
	case "available_queue_roles":
		var roles []string
		_ = json.Unmarshal([]byte(valueOf(sets, gate)), &roles)
		switch p {
		case Admin:
			return true
		case Staff:
			return slices.Contains(roles, "staff")
		}
		return false
	}
	return boolOf(gate)
}

// GateReads is the settings GateOpen reads to answer for a gate, the gate's own key
// first: the effective value of a guest gate hangs on guest submission (and an item on
// its type), and every other gate reads its own setting alone. Nil for a key GateOpen
// does not answer for. The parity matrix uses it to send a gate's keys in every profile
// that sets something the gate reads, whether or not the answer for a persona flipped.
// A test holds it to GateOpen by perturbation (TestCapability_GateReadsNamesEverySettingTheGateReads).
func GateReads(gate string) []string {
	if _, known := settingDefault[gate]; !known {
		return nil
	}
	switch gate {
	case "guests_show_types", "guest_attachments_enabled":
		return []string{gate, "guest_submission_enabled"}
	case "guests_show_items":
		return []string{gate, "guest_submission_enabled", "guests_show_types"}
	}
	return []string{gate}
}

// ProfileTouches is whether a profile sets any setting the gate reads. It is true of a
// profile that leaves a persona's gate where it was (the staff cell under
// closed_reopen_policy "admin" is closed in the base and closed in reopen_admin) and
// false for the base, which sets nothing, and for a name that is no profile.
func ProfileTouches(profile, gate string) bool {
	sets, ok := profileSets(profile)
	if !ok {
		return false
	}
	for _, r := range GateReads(gate) {
		if _, set := sets[r]; set {
			return true
		}
	}
	return false
}

// SettingValue is the value a setting has in a run, as PATCH /admin/settings takes it:
// the profile's own where it sets the key, the shipped default otherwise. It is the answer
// for the settings GateOpen answers for (a gate's key), and false for a key it does not
// know or a name that is no profile. The audit mask is one setting with three values and
// two views, which a gate cannot say; a test that wants the view reads the value.
func SettingValue(profile, key string) (string, bool) {
	sets, ok := profileSets(profile)
	if !ok {
		return "", false
	}
	if _, known := settingDefault[key]; !known {
		return "", false
	}
	return valueOf(sets, key), true
}

// profileSets is the settings a run changes: none for the base, a Profile's Sets
// for a profile, and not ok for a name that is neither.
func profileSets(profile string) (map[string]string, bool) {
	if profile == BaseProfile {
		return nil, true
	}
	for _, p := range Profiles {
		if p.Name == profile {
			return p.Sets, true
		}
	}
	return nil, false
}

func valueOf(sets map[string]string, key string) string {
	if v, ok := sets[key]; ok {
		return v
	}
	return settingDefault[key]
}
