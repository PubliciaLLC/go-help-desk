package audit

import "testing"

// The secret-name deny-list runs on top of the allow-list, but only matters
// if an allow-listed name ever looks like a secret. Pin that none does, so a
// key added to shownKeys that the deny-list would catch is noticed here
// rather than silently hidden (#364 review).
func TestShownKeys_NoneLooksLikeASecret(t *testing.T) {
	for k := range shownKeys {
		if isSensitive(k) {
			t.Errorf("allow-listed key %q matches the secret-name deny-list", k)
		}
	}
}

// The custom field entries (#603) show their field name, option text and path;
// the rest are flags and ids. All of them survive Redact, and none of them is
// mistaken for a secret on the way (TestShownKeys_NoneLooksLikeASecret covers
// the whole list; this names the ones this feature relies on).
func TestRedact_CustomFieldKeysAreShown(t *testing.T) {
	entry := map[string]any{
		"field_name": "Department", "field_type": "select", "sort_order": 3, "active": true,
		"option_value": "Marketing", "position": 2, "retired": false,
		"assignment_id": "a", "scope_type": "type", "scope_id": "s", "scope_path": "Hardware › Laptop",
		"visible_on_new": true, "required_on_new": false, "node_deleted": true,
	}
	got, _ := Redact(entry, nil)
	for k, v := range entry {
		if got[k] != v {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
	for _, k := range []string{"field_name", "option_value", "scope_path"} {
		if isSensitive(k) {
			t.Errorf("%q matches the secret-name deny-list", k)
		}
	}
}

// And the deny-list does apply to an allow-listed name: added for the length
// of this test, a secret-looking key is still shown only as a placeholder.
func TestRedact_DenyListAppliesToAllowListedNames(t *testing.T) {
	shownKeys["apikey"] = true
	defer delete(shownKeys, "apikey")
	got, _ := Redact(map[string]any{"api_key": "sk-live"}, nil)
	if got["api_key"] != redactedPlaceholder {
		t.Fatalf("got %v", got["api_key"])
	}
}

// The OAuth client and webhook entries record names, a fixed vocabulary and
// flags, and every key survives Redact. A webhook's URL, its signing secret and
// a client's secret are not among them: the writer records the URL's host as
// url_host, and whether a secret exists or changed as signed and
// signature_changed (a key named for the secret itself would be redacted).
func TestRedact_CredentialKeysAreShown(t *testing.T) {
	entry := map[string]any{
		"client_name": "Nightly sync", "scopes": "tickets:read", "service_user_id": "u",
		"url_host": "example.com", "url_changed": true, "events": "ticket.created", "enabled": true,
		"payload_format": "slack", "filter": `{"priorities":["high"]}`, "message_layouts": "ticket.created=subject|priority,holder", "signed": true, "signature_changed": true, "key_linked": false, "credential_replaced": true,
	}
	got, _ := Redact(entry, nil)
	for k, v := range entry {
		if got[k] != v {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
}

// A generated SAML service-provider certificate (saml_cert_generated): its
// expiry and its public fingerprint are shown. The private key is not among the
// keys, and one named for it would be redacted whatever it held.
func TestRedact_SAMLCertificateKeysAreShown(t *testing.T) {
	entry := map[string]any{
		"source": "generated", "cert_not_after": "2036-11-24T12:00:00Z", "cert_fingerprint": "AA:BB",
	}
	got, _ := Redact(entry, nil)
	for k, v := range entry {
		if got[k] != v {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
	got, _ = Redact(map[string]any{"private_key": "-----BEGIN PRIVATE KEY-----", "key_pem": "x"}, nil)
	for k, v := range got {
		if v != redactedPlaceholder {
			t.Errorf("%s: key material shown as %v", k, v)
		}
	}
}

// The sign-in throttle entry (login_throttled) shows its count and the window
// it was spent in. Both survive Redact, so the audit view can show them.
func TestRedact_LoginThrottleKeysAreShown(t *testing.T) {
	after := map[string]any{"count": 5, "window_seconds": 60}
	_, got := Redact(nil, after)
	if got["count"] != 5 || got["window_seconds"] != 60 {
		t.Fatalf("login_throttled keys dropped by Redact: %v", got)
	}
}

// A change of requester (#857) writes the account it moved from and to, as ids,
// and each requester's kind, a fixed vocabulary. Its address and name are never
// written, so the guest keys are left out of the view whatever a writer put in.
func TestRedact_RequesterChangeKeysAreShown(t *testing.T) {
	before := map[string]any{"reporter_user_id": "9b7e0a53-2d1c-4f7e-8a0e-1f2b3c4d5e6f", "requester_kind": "account"}
	after := map[string]any{"reporter_user_id": nil, "requester_kind": "guest",
		"guest_email": "ann@example.test", "guest_name": "Ann Lee"}
	gotBefore, gotAfter := Redact(before, after)
	for k, v := range before {
		if gotBefore[k] != v {
			t.Errorf("before %s: got %v, want %v", k, gotBefore[k], v)
		}
	}
	if gotAfter["requester_kind"] != "guest" {
		t.Errorf("after requester_kind: got %v, want guest", gotAfter["requester_kind"])
	}
	if _, ok := gotAfter["reporter_user_id"]; !ok {
		t.Error("after reporter_user_id: a cleared requester is shown as nil, not left out")
	}
	for _, k := range []string{"guest_email", "guest_name"} {
		if _, ok := gotAfter[k]; ok {
			t.Errorf("%s is shown in a requester change: an address or a name must never be audited", k)
		}
	}
}
