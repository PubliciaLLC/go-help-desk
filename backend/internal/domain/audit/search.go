package audit

import "slices"

// searchSpellings is each shown key, spelled the way the writers write it. A
// free-text search looks up these exact spellings (see SearchableKeys), because
// a direct key lookup in the database is about ten times cheaper than expanding
// every row's keys to compare their normalised form, and that difference is the
// one between a search over a large log that answers and one that times out
// (#629, measured on 2,000,000 entries).
//
// The cost of exact spellings is that a key written in another form (apiKey,
// Scope-Path) is shown by Redact but not searched. That fails safe: the search
// can only find less than the view shows, never more. audit_searchable_test.go
// fails when a key is added to shownKeys without a spelling here, or a spelling
// here does not normalise to a shown key.
var searchSpellings = []string{
	"active", "assignee_group_id", "assignee_user_id", "assignment_id",
	"category_id", "cert_fingerprint", "cti_path", "cert_not_after", "client_name", "closed_reopen_policy", "connection_reason", "connections_revoked", "credential_replaced",
	"email_release_reason", "enabled", "events", "expires_at",
	"field_name", "field_type", "filter", "follow_up_of", "follower_user_id", "forced_reopen", "group_name",
	"host", "icon_background", "icon_sha256", "icon_source_size", "icon_version", "id", "internal", "item_id", "max_length", "message_layouts",
	"key_linked", "link_type", "key_revocation_reason", "keys_revoked", "locked_once_resolved", "node_deleted", "notified", "on_behalf", "option_value", "os_user", "owner_user_id",
	"passkey_id", "passkeys_removed", "payload_format", "position", "previous_sla_record_id", "previous_user_id", "priority",
	"priority_change_reason", "redirect_host", "redirect_kind", "replaced_by_user_id", "reply_id", "requester_kind", "requester_name_mask", "reporter_user_id", "required_on_new", "required_to_resolve", "retired",
	"oidc_subject_changed", "saml_subject_changed", "scope_id", "scope_path", "scope_type", "scopes", "service_user_id", "sessions_revoked",
	"signature_changed", "signed", "sla_outcome", "sla_policy_id", "sla_record_id", "sort_order", "source", "staff_only",
	"status_id", "target_ticket_id", "template_body", "template_html", "template_name", "template_subject", "totp_cleared",
	"type_id", "url_changed", "url_host", "visible_on_new", "visible_to_guests", "window_seconds",
	"field_def_id", "value_set",
	"sessions_ended", "caller_restricted", "caller_ended", "scope", "count", "enrolment_required",
	"cc_id", "cc_user_id", "cc_added_by", "cc_can_reply", "cc_staff_grant", "cc_access", "cc_user_role", "cc_outside_scope", "cc_removed_by", "merged", "cc_linked_via",
	"role", "cc_grants_widened", "cc_grants_narrowed", "domain_exempt", "local_proof",
	"email_changed", "tickets_unassigned",
	"changed_settings",
	"import_rows", "import_created", "import_exists", "import_errors", "import_released",
	"import_role_user", "import_role_staff", "import_user_ids", "credential_mode", "import_id", "auth", "notify",
	"smtp_security", "smtp_stage",
}

// SearchableKeys is every Before/After key a free-text search may look inside,
// by its exact spelling: the keys Redact shows as their value, and no other. A
// key Redact hides, or shows only as a placeholder, is never in it. Searching
// one would turn the search into an oracle on the hidden value: "does any
// ticket's subject contain this?" answers yes or no without ever rendering it
// (#629). Sorted, so the same list goes to the query every time.
func SearchableKeys() []string {
	keys := make([]string, 0, len(searchSpellings))
	for _, k := range searchSpellings {
		// Checked again here, not only in the test: a spelling that stops being
		// shown is dropped rather than searched.
		if shownKeys[normaliseKey(k)] && !isSensitive(k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}
