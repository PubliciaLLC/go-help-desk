package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

type noPasskeys struct{ webauthn.Store }

// offMail is the settings store with no outgoing mail saved: its one read says
// so, and the rest are the in-memory store's (which cannot save mail settings).
type offMail struct {
	*memSettings
	admin.SMTPStore
}

func (offMail) ReadSMTP(context.Context) (admin.StoredSMTP, error) { return admin.StoredSMTP{}, nil }

func (noPasskeys) CountForUser(context.Context, uuid.UUID) (int64, error) { return 0, nil }

// The order of the per-key checks is part of the contract: a body with two bad
// values names the one checked first (handbook, settings-keys.md, "Per-key check
// order"). One row per numbered line there, then one pair of bad keys for each
// boundary between steps. Line 1 (the email-size check of site_name) needs the
// email templates and is covered by their tests.
func TestUpdateSettings_CheckOrder(t *testing.T) {
	// Email is off and BASE_URL cannot be the OAuth address, so lines 5 and 13
	// have something to refuse.
	store := newMemSettings()
	// memSettings' "not found" is not the sentinel a decision reader takes for
	// unset, so the one list line 16 reads is stored.
	store.data[admin.KeyMFAEnforcedRoles] = []byte(`[]`)
	s := &Server{
		cfg:          &config.Config{BaseURL: "http://help.example.com"},
		adminSvc:     admin.NewService(offMail{memSettings: store}),
		passkeyStore: noPasskeys{},
	}

	const (
		badReq = "bad_request"
		notNil = " must not be null"
		wrong  = " has the wrong type"
		inv    = "invalid input: "
	)
	homeName := "the home screen name can be at most 30 characters and cannot contain control or invisible characters"
	emailOff := " cannot be turned on while email is off: it depends on an email the person needs. Set up email, or switch sending on, first"

	cases := []struct {
		name, body, code, msg string
	}{
		{"2 short name", `{"site_short_name":1}`, "invalid_site_short_name", homeName},
		{"3 guest submission", `{"guest_submission_enabled":null}`, badReq, inv + "guest_submission_enabled" + notNil},
		{"4 guest cc", `{"guest_cc_enabled":"x"}`, badReq, inv + "guest_cc_enabled" + wrong},
		{"4 cc attachments", `{"ticket_cc_attachments_enabled":null}`, badReq, inv + "ticket_cc_attachments_enabled" + notNil},
		{"5 email required", `{"self_signup_enabled":true}`, "email_required", "self_signup_enabled" + emailOff},
		{"6 prefix type", `{"ticket_prefix":1}`, badReq, "ticket prefix must be a string"},
		{"6 prefix value", `{"ticket_prefix":""}`, "invalid_ticket_prefix", "ticket prefix must be 1-8 characters, uppercase letters or digits only"},
		{"7 retention", `{"audit_retention_days":36526}`, badReq, "audit retention must be at most 36525 days (about a century); 0 or less keeps entries forever"},
		{"8 grace", `{"password_rehash_grace_days":0}`, badReq, "password reset grace period must be between 1 and 365 days"},
		{"9 reopen policy", `{"closed_reopen_policy":"x"}`, "invalid_closed_reopen_policy", "closed reopen policy must be one of: off, admin, staff_admin"},
		{"10 masking", `{"audit_mask_requester_names":"x"}`, "invalid_audit_mask_requester_names", "audit_mask_requester_names must be one of: admin_log, ticket_log, everywhere"},
		{"11 api keys toggle", `{"staff_can_create_api_keys":null}`, badReq, inv + "staff_can_create_api_keys" + notNil},
		{"12 mcp", `{"mcp_enabled":"x"}`, badReq, inv + "mcp_enabled" + wrong},
		{"13 connections", `{"mcp_connections_enabled":null}`, badReq, ""},
		{"14 older toggle", `{"mfa_enabled":"x"}`, badReq, inv + "mfa_enabled" + wrong},
		{"14 saml signing", `{"saml_sign_requests":"x"}`, badReq, inv + "saml_sign_requests" + wrong},
		{"15 reopen window", `{"reopen_window_days":-1}`, badReq, "reopen_window_days must be 0 or more"},
		{"16 enforced roles", `{"mfa_enforced_roles":["x"]}`, badReq, "mfa_enforced_roles may only list admin, staff or user"},
		{"17 passkey roles", `{"passkey_required_roles":["x"]}`, badReq, "passkey_required_roles may only list admin, staff or user"},
		{"17 self lockout", `{"passkey_required_roles":["admin"]}`, badReq, ""},
		{"18 queue roles", `{"available_queue_roles":["user"]}`, badReq, "available_queue_roles may list only admin and staff"},
		{"19 reopen target", `{"reopen_target_status_name":"Closed"}`, "invalid_reopen_target", "the reopen target cannot be Resolved or Closed; choose New or an active custom status"},
		{"20 key lifetime", `{"api_key_max_lifetime_years":6}`, badReq, "api_key_max_lifetime_years must be 1, 2, 3, 4 or 5 years, or -1 for no limit"},
		{"21 size", `{"attachment_max_mb":101}`, badReq, "attachment_max_mb must be between 1 and 100"},
		{"22 guest size", `{"attachment_max_mb":2,"guest_attachment_max_mb":3}`, badReq, "guest_attachment_max_mb must be between 1 and 2 MB, the per-file limit for every upload"},
		{"23 per ticket", `{"guest_attachment_max_per_ticket":51}`, badReq, "guest_attachment_max_per_ticket must be between 1 and 50"},
		{"23 cc per guest", `{"ticket_cc_guest_adds_per_day":3}`, badReq, "ticket_cc_guest_adds_per_day must be between 4 and 1000"},
		{"24 guest uploads", `{"guest_attachments_enabled":"x"}`, badReq, inv + "guest_attachments_enabled" + wrong},
		{"25 scan policy", `{"attachment_scan_policy":null}`, "invalid_scan_policy", "scan policy must be one of: off, required, permissive"},
		{"26 scan address null", `{"attachment_scan_address":null}`, badReq, inv + "attachment_scan_address" + notNil},
		{"26 scan address form", `{"attachment_scan_address":"x"}`, "invalid_scanner_address", `scanner address must look like "tcp://host:port" or "unix:///path/to/socket"`},
		{"27 infected", `{"attachment_infected_handling":"x"}`, "invalid_infected_handling", "infected attachment handling must be one of: refuse, quarantine"},
		{"28 mismatch", `{"attachment_mismatch_handling":"x"}`, "invalid_mismatch_handling", "mismatched attachment handling must be one of: refuse, wrap"},
		{"29 reputation", `{"attachment_reputation_virustotal_enabled":true}`, "invalid_reputation_config", "VirusTotal cannot be enabled without an API key"},
		{"29a text", `{"site_name":null}`, badReq, inv + "site_name" + notNil},
		{"30 refresh", `{"attachment_reputation_refresh":"x"}`, "invalid_reputation_refresh", "reputation refresh must be one of: weekly, biweekly, monthly, quarterly, never"},
		{"30 saml profile", `{"saml_mfa_profile":"x"}`, "invalid_saml_mfa_profile", "saml_mfa_profile must be one of: none, standard, entra, entra-pki-only"},
		{"30 saml sign-in time", `{"saml_auth_time_attribute":null}`, badReq, inv + "saml_auth_time_attribute" + notNil},
		{"30 oidc profile", `{"oidc_mfa_profile":"x"}`, "invalid_oidc_mfa_profile", "oidc_mfa_profile must be one of: none, standard, factors"},
		{"31 staff email", `{"staff_email_sla_override":"x"}`, "invalid_staff_email_override", "a staff email override must be one of: user, on, off"},
		{"32 types", `{"attachment_allowed_types":["exe"]}`, "invalid_allowed_types", ""},
		{"33 domains", `{"allowed_email_domains":["é.com"]}`, "invalid_allowed_email_domains", ""},
		{"33a networks", `{"trusted_networks":["0.0.0.0/0"]}`, "invalid_trusted_networks", `"0.0.0.0/0" is too wide: list only your own networks, /8 or narrower`},
		{"34 auto assign", `{"auto_assign_group_id":"x"}`, "invalid_auto_assign", `auto_assign_group_id "x" is not a group id`},

		// Boundaries: each body has two bad values and names the first.
		{"first table before email", `{"self_signup_enabled":true,"site_short_name":1}`, "invalid_site_short_name", homeName},
		{"email before second table", `{"ticket_prefix":1,"self_signup_enabled":true}`, "email_required", "self_signup_enabled" + emailOff},
		{"second table before connections", `{"mcp_connections_enabled":null,"mcp_enabled":"x"}`, badReq, inv + "mcp_enabled" + wrong},
		{"connections before third table", `{"mfa_enabled":"x","mcp_connections_enabled":null}`, badReq, inv + "mcp_connections_enabled" + notNil},
		{"third table before enforced roles", `{"mfa_enforced_roles":["x"],"reopen_window_days":-1}`, badReq, "reopen_window_days must be 0 or more"},
		{"enforced before passkey roles", `{"passkey_required_roles":["x"],"mfa_enforced_roles":["x"]}`, badReq, "mfa_enforced_roles may only list admin, staff or user"},
		{"passkey roles before fourth table", `{"available_queue_roles":["user"],"passkey_required_roles":["x"]}`, badReq, "passkey_required_roles may only list admin, staff or user"},
		{"fourth table before sizes", `{"attachment_max_mb":101,"api_key_max_lifetime_years":6}`, badReq, "api_key_max_lifetime_years must be 1, 2, 3, 4 or 5 years, or -1 for no limit"},
		{"sizes before fifth table", `{"guest_attachment_max_per_ticket":51,"attachment_max_mb":101}`, badReq, "attachment_max_mb must be between 1 and 100"},
		{"fifth table before reputation", `{"attachment_reputation_virustotal_enabled":true,"attachment_mismatch_handling":"x"}`, "invalid_mismatch_handling", "mismatched attachment handling must be one of: refuse, wrap"},
		{"reputation before last table", `{"site_name":null,"attachment_reputation_virustotal_enabled":true}`, "invalid_reputation_config", "VirusTotal cannot be enabled without an API key"},
		{"last table before auto assign", `{"auto_assign_group_id":"x","allowed_email_domains":null}`, badReq, inv + "allowed_email_domains" + notNil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			actor := &authmw.Actor{Role: user.RoleAdmin, ProvedAt: time.Now()}
			r := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(c.body))
			r = r.WithContext(authmw.WithActor(r.Context(), actor))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			s.handleUpdateSettings(w, r)

			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			var got struct {
				Error struct{ Code, Message string }
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			require.Equal(t, c.code, got.Error.Code)
			// An empty msg is a long one built from the input: the code is enough.
			if c.msg != "" {
				require.Equal(t, c.msg, got.Error.Message)
			}
		})
	}
}
