package audit_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Secrets are hidden and the fields the view may show are shown. Uses the
// keys real writers use (status_id, not "status": since #362 the view is an
// allow-list, and a key nobody writes is not on it).
func TestRedact_HidesSecretsAndShowsAllowListedFields(t *testing.T) {
	before := map[string]any{"status_id": "open", "password_hash": "$2a$...", "priority": "low"}
	after := map[string]any{"status_id": "resolved", "api_key": "sk-live-...", "priority": "low"}

	gotBefore, gotAfter := audit.Redact(before, after)

	require.Equal(t, "open", gotBefore["status_id"])
	require.Equal(t, "low", gotBefore["priority"])
	require.Equal(t, "[redacted]", gotBefore["password_hash"])

	require.Equal(t, "resolved", gotAfter["status_id"])
	require.Equal(t, "[redacted]", gotAfter["api_key"])
}

func TestRedact_NilInNilOut(t *testing.T) {
	gotBefore, gotAfter := audit.Redact(nil, map[string]any{"status": "closed"})
	require.Nil(t, gotBefore, "a create/delete action's absent side must stay nil, not become an empty map")
	require.NotNil(t, gotAfter)
}

func TestRedact_DoesNotMutateTheCallersMap(t *testing.T) {
	before := map[string]any{"secret": "do-not-leak"}
	audit.Redact(before, nil)
	require.Equal(t, "do-not-leak", before["secret"], "Redact must return a copy, not edit the caller's map in place")
}

func TestRedact_EveryDenylistedNameIsActuallyCaught(t *testing.T) {
	names := []string{"password", "password_hash", "mfa_secret", "totp_secret", "secret", "api_key", "client_secret", "token", "hash"}
	m := make(map[string]any, len(names))
	for _, n := range names {
		m[n] = "sensitive-value"
	}

	got, _ := audit.Redact(m, nil)

	for _, n := range names {
		require.Equal(t, "[redacted]", got[n], "field %q must be redacted", n)
	}
}

// #329: a guard that only knows exact lower-case spellings is one a future
// writer passes by naming a field apiKey instead of api_key.
func TestRedact_MatchesRegardlessOfCaseAndSeparators(t *testing.T) {
	cases := []string{
		"passwordHash", "PasswordHash", "PASSWORD_HASH", "password-hash", "user.password",
		"apiKey", "ApiKey", "api-key", "API_KEY",
		"access_token", "refresh_token", "accessToken",
		"private_key", "privateKey", "key_pem", "keyPem",
		"recovery_codes", "recoveryCodes", "backup_codes", "BackupCodes",
		"clientSecret", "mfaSecret", "totp_secret",
		"smtp_pass", "attachment_reputation_virustotal_key",
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			got, _ := audit.Redact(map[string]any{name: "sensitive-value"}, nil)
			require.Equal(t, "[redacted]", got[name])
		})
	}
}

// The keys real writers put in Before/After that are safe to show: ids,
// statuses, flags and counts from ticketMap, UnassignForUser, ResetMFA and
// cmd/server/resetfactors.go. They are shown as written.
func TestRedact_ShowsTheAllowListedFields(t *testing.T) {
	m := map[string]any{
		"id": "1", "status_id": "2", "priority": "low",
		"assignee_user_id": "u", "assignee_group_id": "g", "follow_up_of": "t",
		"target_ticket_id": "t2", "link_type": "related_to",
		"forced_reopen": true, "closed_reopen_policy": "staff_only",
		"os_user": "bob", "host": "h", "source": "cli",
		"passkeys_removed": 2, "totp_cleared": true, "sessions_revoked": true,
	}
	got, _ := audit.Redact(m, nil)
	require.Equal(t, m, got)
}

// #362, Erik: the audit view is built not to display protected or sensitive
// data — PII, FERPA, HIPAA, SOX, PCI-DSS. The ticket subject is free
// text a requester typed and can hold any of those, so it is not shown. Nor
// is any field nobody has decided is safe: the view is an allow-list, so a
// field a writer adds later is left out until it is added on purpose.
//
// Left OUT, not shown as "[redacted]": ticketMap writes the subject into both
// sides of every ticket entry, so a placeholder on both sides read as
// "subject: [redacted] → [redacted]" — an edit that never happened — on every
// assignment, close and reopen (#364 review). This replaces the old
// expectation that the subject and unknown fields were shown.
func TestRedact_FreeTextAndUndecidedFieldsAreLeftOut(t *testing.T) {
	before := map[string]any{
		"subject":      "Student 4471's IEP accommodations, DOB 2009-03-14",
		"description":  "card 4111 1111 1111 1111",
		"guest_email":  "parent@example.com",
		"display_name": "Ada Lovelace",
		"new_field":    "anything",
		"config":       map[string]any{"name": "smtp", "ok": "fine"},
		"status_id":    "2",
	}
	got, _ := audit.Redact(before, nil)
	require.Equal(t, map[string]any{"status_id": "2"}, got)
}

// A secret-named field is still shown as a placeholder rather than left out,
// so a rotated secret stays visible as a change (#329).
func TestRedact_SecretNamedFieldsShowAsRedacted(t *testing.T) {
	got, _ := audit.Redact(map[string]any{"api_key": "sk-live", "status_id": "2"}, nil)
	require.Equal(t, "[redacted]", got["api_key"])
	require.Equal(t, "2", got["status_id"])
}

// An allow-listed name holding a nested value is still redacted: the allow
// list vouches for a scalar, not for whatever a writer nests under it.
func TestRedact_AnAllowListedKeyWithANestedValueIsLeftOut(t *testing.T) {
	got, _ := audit.Redact(map[string]any{"priority": map[string]any{"note": "free text"}}, nil)
	_, shown := got["priority"]
	require.False(t, shown, "a nested value under an allowed name was shown")
}

// The priority change (#443b) writes five keys the view may show: why the
// priority changed, what happened to the SLA, and the ids of the policy and
// record before and after. Each is an id or a fixed enum; none can carry
// requester text. The subject written beside them is still dropped.
func TestRedact_ShowsThePriorityChangeKeys(t *testing.T) {
	shown := map[string]any{
		"priority_change_reason": "reopened",
		"sla_outcome":            "restarted",
		"sla_policy_id":          "11111111-1111-1111-1111-111111111111",
		"sla_record_id":          "22222222-2222-2222-2222-222222222222",
		"previous_sla_record_id": "33333333-3333-3333-3333-333333333333",
	}
	in := map[string]any{"subject": "Printer on fire", "priority": "high"}
	for k, v := range shown {
		in[k] = v
	}

	_, got := audit.Redact(nil, in)

	for k, v := range shown {
		require.Equal(t, v, got[k], "%s must be shown", k)
	}
	require.Equal(t, "high", got["priority"])
	require.NotContains(t, got, "subject", "free text is still left out")
}

// A reply's audit entry (reply_added, note_added) is shown as its id and
// whether it was internal. Anything else a writer put there, a body above all,
// is left out.
func TestRedact_ReplyEntryShowsIdAndFlagButNeverText(t *testing.T) {
	after := map[string]any{
		"reply_id": "r-1", "internal": true,
		"body": "free text", "Body": "free text", "text": "free text",
	}

	_, got := audit.Redact(nil, after)

	require.Equal(t, map[string]any{"reply_id": "r-1", "internal": true}, got)
}

// #158: an edited email template is recorded in full, under its own keys. The
// plain "subject" and "body" stay hidden because ticket entries store the
// ticket's subject and text under those names.
func TestRedact_EmailTemplateTextIsShownUnderItsOwnKeysOnly(t *testing.T) {
	before := map[string]any{
		"template_name": "ticket_created", "template_subject": "Old {{.TrackingNumber}}", "template_body": "Old {{.TicketURL}}",
		"subject": "Printer on fire", "body": "A reply that says anything",
	}
	got, _ := audit.Redact(before, nil)

	require.Equal(t, "ticket_created", got["template_name"])
	require.Equal(t, "Old {{.TrackingNumber}}", got["template_subject"])
	require.Equal(t, "Old {{.TicketURL}}", got["template_body"])
	require.NotContains(t, got, "subject", "a ticket's subject must stay hidden")
	require.NotContains(t, got, "body", "a ticket's text must stay hidden")
}

// #158 PR 2: the HTML part of an edited template is recorded in full too.
func TestRedact_EmailTemplateHTMLIsShown(t *testing.T) {
	before := map[string]any{"template_name": "ticket_created", "template_html": `<p>Old</p><a href="{{.TicketURL}}">x</a>`, "html": "other"}
	got, _ := audit.Redact(before, nil)
	require.Equal(t, `<p>Old</p><a href="{{.TicketURL}}">x</a>`, got["template_html"])
	require.NotContains(t, got, "html", "only the template_* key is allow-listed")
}

// A deleted account giving up its address to a new one, and a SAML account
// being relinked, are written with ids and a flag, and the audit view shows all
// of them: without the ids the entry cannot say which rows it joins. UUIDs, so
// no PII.
func TestRedact_AccountReplacementKeysAreShown(t *testing.T) {
	entry := map[string]any{"replaced_by_user_id": "u1", "previous_user_id": "u2", "saml_subject_changed": true}
	got, _ := audit.Redact(entry, nil)
	for k, v := range entry {
		if got[k] != v {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
}

// A relink an administrator confirmed with their password says so, and the
// audit view shows it: the flag is the difference between the two ways in.
func TestRedact_LocalProofIsShown(t *testing.T) {
	entry := map[string]any{"saml_subject_changed": true, "local_proof": true}
	got, _ := audit.Redact(entry, nil)
	for k, v := range entry {
		if got[k] != v {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
}
