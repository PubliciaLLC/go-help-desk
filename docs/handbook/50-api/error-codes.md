---
title: Error codes
type: note
area: api
owner_area: backend
status: draft
verified_at: f214aec8e7221b64a4d263775b059bbeebf9ad4b
reviewed_by: ""
code_sources:
  - backend/internal/apierr/apierr.go
  - backend/internal/server/respond.go
  - backend/internal/server/connections.go
  - backend/internal/server/oauth_*.go
  - backend/internal/server/handler_*.go
  - backend/internal/middleware/*.go
  - backend/internal/mcp/server.go
design_sections:
  - REST API
migrations: []
openapi_tags: []
aliases: [error code list, codes]
---
# Error codes

The catalogue of every error code the server writes: in the JSON envelope under `/api/` and
`/mcp`, in the OAuth shape on the root OAuth endpoints, and in the query string of the consent
page. For each code: the HTTP status, an example message, and the functions that write it. It is
for client authors who branch on codes and for anyone adding a refusal. How refusals are shaped,
ordered and logged is in [[errors-and-envelope]]; this note does not repeat it.

**Spec:** `DESIGN.md`, section "REST API" ("Errors and limits worth knowing"). This note maps the
spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: every code written through `apierr.Write` (and its alias `server.Error`) or `oauthError`, and the one envelope code written through `JSON` (`invalid_template`);
the page codes of `/connect?error=` and the error codes an app may receive at its redirect URI.

Out: the envelope, the status conventions, the decoder's refusals and the plain-text exceptions
([[errors-and-envelope]]); MCP tool errors, which are sentences inside a `200` and carry no code
([[mcp-server]]); webhook delivery error classes, which are history values and not answers
([[webhooks]]); the `/login?error=` codes that the OIDC callback redirects with (for example
`saml_required` and `domain_not_allowed`), which are redirect query values and not envelope codes
(src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback).

## Concepts

- **Envelope code**: the `code` of `{"error":{"code","message"}}`. Stable; a client may branch on it. (src: backend/internal/apierr/apierr.go#Write)
- **Message**: the human text beside it. Not stable; a client must not branch on it. The table
  shows one message per code as an example, not a contract.
- **OAuth code**: the `error` of `{"error","error_description"}` on `/oauth/*` and
  `/.well-known/*`. (src: backend/internal/server/connections.go#oauthError)

## Data

Not applicable: error codes read and write no table.

## Rules

1. In the code read, every envelope error but one is written by `apierr.Write`, either directly (middleware, MCP transport) or through `server.Error`. The exception is `400 invalid_template`, which `invalidTemplate` writes with `JSON` because its envelope carries four more members (`field`, `line`, `col`, `errors`) (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate); a source-scan test refuses `http.Error` and `http.NotFound` in the server and middleware packages outside a short allow-list. (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/respond.go#Error) (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters)
2. The server writes 192 distinct envelope codes (196 on the CC build, with the four copy codes; 189 and 193 at `verified_at`, before `outcome_unknown` and the two group codes were added): 181 passed as a string literal to `Error` or `apierr.Write`, 7 that belong to the ten choice-list settings (the four staff email overrides share `invalid_staff_email_override`; written by `refuseChoice`), 3 for SAML metadata (written through `samlSettings.metadataRefusal`), and `invalid_template`, written by `invalidTemplate` through `JSON`. (src: backend/internal/server/handler_admin_settings.go#refuseChoice) (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) (spec: DESIGN.md, section "REST API")
3. A code means one thing, but three codes are written under two statuses: `invalid_image` (`400` for a logo or site icon upload, `422` for an image attachment that does not decode), `tag_deleted` (`409` when an administrator creates a tag whose name a deactivated tag holds, `403` when a deactivated tag is added to a ticket), and `unavailable` (`404` from the consent routes while connections are off, `503` when webhook redelivery is not wired). (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag) (src: backend/internal/server/handler_tags.go#Server.handleAddTicketTag) (src: backend/internal/server/handler_connect.go#connectUnavailable) (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook)
4. The client-credentials endpoint `POST /api/v1/auth/oauth/token` uses the envelope, with OAuth-style codes in it (`invalid_request`, `invalid_client`, `invalid_scope`, `unsupported_grant_type`); a `401 invalid_client` on a form request that sent HTTP Basic also carries `WWW-Authenticate: Basic realm="go-help-desk"`. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/server/handler_oauth_token.go#challengeBasic) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
5. The root OAuth endpoints write 11 codes in the OAuth shape, with `Cache-Control: no-store` and `Pragma: no-cache`; `error_description` is left out when empty. A `401 invalid_client` from `POST /oauth/token` carries `WWW-Authenticate: Basic realm="oauth"` only when the request sent HTTP Basic. (src: backend/internal/server/connections.go#oauthError) (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken)
6. `GET /oauth/authorize` never answers an error body to the app: page problems are a `302` to `/connect?error=<code>` with one of `unavailable`, `rate_limited`, `unknown_app`, `bad_redirect` or `invalid_request`; app errors are stored and carried back by the person from the consent page as `unsupported_response_type`, `invalid_request`, `invalid_scope`, `invalid_target` or, when the person declines, `access_denied`. A fault there is `500 server_error` in the OAuth shape. (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/domain/connection/service.go#PageUnavailable) (src: backend/internal/domain/connection/service.go#Service.Authorize) (spec: DESIGN.md, section "Endpoints")
7. Every `500` written through `handleError` has the fixed message "an internal error occurred". Nine call sites in the tag and canned-response handlers write their own `500` codes (`list_failed`, `delete_failed`, `restore_failed`, `remove_failed`) with the error's own text as the message. (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_tags.go#Server.handleAdminListTags) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses)
8. A refusal to file a ticket for someone else is an `OnBehalfError` that carries its own status and code (`400 bad_request` or `429 rate_limited`); REST writes it as the envelope through `writeDoorError`. (src: backend/internal/server/handler_tickets.go#OnBehalfError) (src: backend/internal/server/doors.go#writeDoorError)
9. Each choice-list setting refuses a bad value, `null` or a wrong type under the code of its family: seven codes cover the ten settings, and the four staff email overrides share `invalid_staff_email_override`. The message differs per setting. (src: backend/internal/server/handler_admin_settings.go#refuseChoice) (spec: DESIGN.md, section "REST API")

## Edge cases

1. A handler error that `handleError` does not recognise: `500 internal_error`, logged, the error not echoed. A COMMIT whose outcome is unknown (`ticket.ErrCommitUnknown`) is `500 outcome_unknown` instead, which says the change may have been saved (see the table). (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus)
2. A domain not-found sentinel from any of the packages `handleError` knows: `404 not_found` with the error's own text. (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus)
3. A misspelt JSON field: `400 unknown_field` naming it. (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
4. A tag store fault on a tag list: `500 list_failed` with the store's error text as the message. (src: backend/internal/server/handler_tags.go#Server.handleAdminListTags)
> [!question] No test pins this. The message carries internal error text to the client (corrections list S-27).
5. A replayed authorization code and a code that was never issued get the same `400 invalid_grant` bytes; so does a refresh token presented again within its grace period. (test: backend/internal/server/oauth_token_test.go#TestCode_ReplayRevokesConnection) (test: backend/internal/server/oauth_token_test.go#TestRefresh_GraceWindowRefusesWithoutRevoking)

## Flows

Not applicable: this note is a catalogue. The order in which refusals are reached is in
[[errors-and-envelope]] (its flow) and [[request-lifecycle]].

## Interfaces

### REST

#### Envelope codes

Counted at `verified_at` with a throw-away Go program that parses every non-test `.go` file
under `backend/internal` and `backend/cmd` (`go/ast`), finds every call of `Error`,
`server.Error`, `apierr.Write` and `oauthError`, and groups the calls by code; the ten codes
passed as variables were followed to their values by hand (rule 2). Counted at `verified_at`, the walk found 495 calls (505 on the CC build: 447 of `Error`, 24 of `apierr.Write` and 34 of `oauthError`); that figure is superseded. Walked at the merged tree (this branch, with the beta's SAML https refusal `invalid_url` in `handleSaveSAMLConfig` and the two group codes `group_in_use` in `handleError` and `group_is_auto_assign` in `refuseCatchAllGroup`), the count is 516: 453 of `Error`, 28 of `apierr.Write` and 35 of `oauthError`. Nine of those calls pass the code as a variable and are followed by hand; the merged tree has 181 literal envelope codes, as rule 2 says. Since `verified_at`, the two
`saml_required` refusals in the local sign-in handler are gone (a right password for a
SAML-only account now answers `invalid_credentials`), and two calls were added: the
`webhook_secret_unreadable` 409 and a second `invalid_mfa_code` 401 for a replayed code. The
CC build adds ten `Error` calls, all of them with codes already listed, and the four copy codes (below) are written through a variable in `ccAnswerErr`, so the walk does not see them; the 178 literal envelope codes at `verified_at` are 179 with `outcome_unknown`, and 181 with the two group codes, as rule 2 says. "Where" names the enclosing
function; when more than three functions write a code, the count and one example are given.

| Code | Status | Example message | Where |
|---|---|---|---|
| `already_configured` | `409` | setup has already been completed | (src: backend/internal/server/handler_setup.go#Server.handleSetup) |
| `api_keys_not_allowed` | `403` | an administrator has not allowed staff to create their own API keys | (src: backend/internal/server/handler_me_apikeys.go#Server.handleCreateMyAPIKey) |
| `apps_not_disconnected` | `500` | Your connected apps could not be disconnected, so nothing was signed out. Try again. | (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) |
| `assertion_refused` | `401` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) |
| `attachments_unavailable` | `503` | attachments are temporarily unavailable: the server cannot write to its attachment stor... | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `bad_request` | `400` | the request body could not be read | 82 functions in 30 files, for example (src: backend/internal/mcp/server.go#limitBody) |
| `body_too_long` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `cannot_issue_for_administrator` | `400` | a key can be issued on behalf of a staff member, or for yourself, but not for another a... | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) |
| `cannot_link_self` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `category_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `cc_address_unavailable` | `422` | (composed at run time) | a copy refusal of the CC build, written by `ccAnswerErr` in `handler_ccs.go` (not in the walk above; the file does not exist at `verified_at`) |
| `cc_is_requester` | `409` | (composed at run time) | a copy refusal of the CC build, written by `ccAnswerErr` in `handler_ccs.go` (not in the walk above; the file does not exist at `verified_at`) |
| `cc_limit` | `409` | (composed at run time) | a copy refusal of the CC build, written by `ccAnswerErr` in `handler_ccs.go` (not in the walk above; the file does not exist at `verified_at`) |
| `cc_needs_account` | `422` | (composed at run time) | a copy refusal of the CC build, written by `ccAnswerErr` in `handler_ccs.go` (not in the walk above; the file does not exist at `verified_at`) |
| `challenge_expired` | `400` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) |
| `checked_recently` | `429` | this file was checked less than seven days ago; it can be checked again on " +  tooSoon... | (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `conflict` | `409` | the account changed (its role, most likely) while the key was being created; try again | (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) (src: backend/internal/server/respond.go#handleError) |
| `contradictory_filter` | `400` | type " + id.String() + " is not in any of the categories in the filter, so it could nev... | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) |
| `credential_exists` | `409` | that key is already registered | (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish) |
| `date_range_too_long` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) |
| `db_error` | `500` | could not record attachment | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `delete_failed` | `500` | (composed at run time) | (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminDeleteCannedResponse) (src: backend/internal/server/handler_tags.go#Server.handleAdminDeleteTag) |
| `detection_is_final` | `409` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `display_name_required` | `400` | (composed at run time) | (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) |
| `domain_not_allowed` | `422` | your email domain is not permitted | (src: backend/internal/server/handler_signup.go#Server.handleSignup) |
| `email_not_configured` | `503` | email is not configured: set SMTP_HOST and SMTP_FROM | (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/internal/server/handler_password_reset.go#Server.handleForgotPassword) (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) |
| `email_required` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `email_taken` | `409` | an account with that email address already exists | (src: backend/internal/server/handler_admin_users.go#Server.handleCreateUser) (src: backend/internal/server/respond.go#handleError) |
| `empty_inverted_filter` | `400` | invert needs at least one condition: an inverted empty filter matches no ticket | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `expires_at_required` | `400` | expires_at is required: an API key can live at most " + lifetimeWords(years) + ". Use a... | (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) |
| `expires_at_too_far` | `400` | expires_at is more than the longest an API key may live, " + lifetimeWords(years) + " f... | (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) |
| `file_too_large` | `400` | file exceeds the 2 MB limit | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `follow_up_exists` | `409` | this ticket already has a follow-up | (src: backend/internal/server/respond.go#handleError) |
| `follower_cannot_view_ticket` | `422` | that person cannot see this ticket, so they cannot follow it | (src: backend/internal/server/handler_followers.go#Server.handleAddFollower) |
| `follower_not_eligible` | `422` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `forbidden` | `403` | session not available to this caller | 9 functions in 7 files, for example (src: backend/internal/mcp/server.go#writeSessionRefused) |
| `group_in_use` | `409` | This group is used by tickets, so it cannot be deleted. Archive it instead. | (on the 1.3.0 branch, mapped from `group.ErrInUse` in `handleError` in `respond.go`; not at `verified_at`) |
| `group_is_auto_assign` | `409` | This group is the catch-all for new tickets (Admin → Routing). Choose another group there, or clear it, first. | (on the 1.3.0 branch, written by `refuseCatchAllGroup` in `handler_admin_groups_catchall.go`; not at `verified_at`) |
| `group_name_taken` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `guest_attachment_limit` | `409` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) |
| `https_required` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings_connections.go#Server.refuseConnectionSettings) |
| `icon_not_square` | `400` | (composed at run time) | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `icon_too_large` | `400` | (composed at run time) | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `icon_too_small` | `400` | (composed at run time) | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `infected` | `422` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.scanUpload) |
| `insufficient_scope` | `403` | (composed at run time) | (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/server/handler_tickets.go#writeFilterError) |
| `internal_error` | `500` | an internal error occurred | 12 functions in 12 files, for example (src: backend/internal/middleware/actorlimit.go#ActorLimit) |
| `invalid_allowed_email_domains` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_allowed_types` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_audit_mask_requester_names` | `400` | audit_mask_requester_names must be one of: admin_log, ticket_log, everywhere | (src: backend/internal/server/handler_admin_settings.go#refuseChoice) |
| `invalid_auto_assign` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_background` | `400` | The background colour must be a hex colour such as #ffffff. | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) (src: backend/internal/server/handler_site_icon.go#Server.handleUpdateSiteIcon) |
| `invalid_cert_key` | `400` | regenerate_cert cannot be combined with cert_pem or key_pem | (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) |
| `invalid_client` | `401` | invalid client credentials | (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/server/handler_oauth_token.go#readBasic) |
| `invalid_closed_reopen_policy` | `400` | closed reopen policy must be one of: off, admin, staff_admin | (src: backend/internal/server/handler_admin_settings.go#refuseChoice) |
| `invalid_code` | `400` | (composed at run time) | (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) |
| `invalid_credentials` | `401` | invalid email or password | (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) |
| `invalid_current_password` | `400` | current password is incorrect | (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (src: backend/internal/server/handler_me.go#Server.handleChangePassword) |
| `invalid_date_range` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) |
| `invalid_event_name` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#checkEvents) |
| `invalid_expires_at` | `400` | expires_at must be an RFC 3339 timestamp, for example 2027-01-31T00:00:00Z | (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) |
| `invalid_file` | `415` | file content does not match the expected type | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `invalid_filename` | `400` | filename must be valid UTF-8 and contain no NUL | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `invalid_filter` | `400` | filter must be an object with category_ids, type_ids, item_ids, priorities, group_ids a... | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `invalid_filter_priority` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `invalid_form` | `400` | file too large or invalid multipart form | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `invalid_format` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `invalid_id` | `400` | invalid attachment id | 9 functions in 4 files, for example (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `invalid_image` | `400`, `422` | could not decode image: " + err.Error() | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `invalid_infected_handling` | `400` | infected attachment handling must be one of: refuse, quarantine | (src: backend/internal/server/handler_admin_settings.go#refuseChoice) |
| `invalid_limit` | `400` | (composed at run time) | (src: backend/internal/server/handler_tickets.go#refusePaging) |
| `invalid_mfa_code` | `401` | invalid TOTP code; or, for a right code whose time step is at or before the last step accepted for the account: That code has already been used. Wait for your authenticator app to show a new code, then enter it. | (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) |
| `invalid_mismatch_handling` | `400` | mismatched attachment handling must be one of: refuse, wrap | (src: backend/internal/server/handler_admin_settings.go#refuseChoice) |
| `invalid_name` | `400` | name must be 1 to " + strconv.Itoa(maxCredentialNameRunes) + " characters, with no cont... | (src: backend/internal/server/handler_admin_credentials.go#invalidName) |
| `invalid_offset` | `400` | (composed at run time) | (src: backend/internal/server/handler_tickets.go#refusePaging) |
| `invalid_payload_format` | `400` | payload_format must be one of: raw, slack, teams, discord, jira | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) |
| `invalid_provider` | `400` | that reputation provider is not enabled on this instance | (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `invalid_reference` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `invalid_reputation_config` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_reputation_refresh` | `400` | reputation refresh must be one of: weekly, biweekly, monthly, quarterly, never | (src: backend/internal/server/handler_admin_settings.go#refuseChoice) |
| `invalid_request` | `400` | the form could not be read | (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/handler_oauth_token.go#readBasic) |
| `invalid_saml_metadata` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) |
| `invalid_scan_policy` | `400` | scan policy must be one of: off, required, permissive | (src: backend/internal/server/handler_admin_settings.go#refuseChoice) |
| `invalid_scanner_address` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_scope` | `400` | The access chosen is not what the app asked for. | (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (src: backend/internal/server/handler_connect.go#connectError) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) |
| `invalid_site_short_name` | `400` | the home screen name can be at most 30 characters and cannot contain control or invisib... | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_staff_email_override` | `400` | a staff email override must be one of: user, on, off | (src: backend/internal/server/handler_admin_settings.go#refuseChoice) |
| `invalid_template` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate) |
| `invalid_theme` | `400` | (composed at run time) | (src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance) |
| `invalid_ticket_prefix` | `400` | ticket prefix must be 1-8 characters, uppercase letters or digits only | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_type` | `400` | (composed at run time) | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `invalid_url` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) |
| `item_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `last_passkey_required` | `409` | Your role requires a passkey. Add another passkey before removing this one. | (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) |
| `link_already_exists` | `409` | this link already exists | (src: backend/internal/server/respond.go#handleError) |
| `list_failed` | `500` | (composed at run time) | 5 functions in 2 files, for example (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses) |
| `method_not_allowed` | `405` | method not allowed | (src: backend/internal/server/server.go#Server.methodNotAllowed) |
| `mfa_already_enrolled` | `403` | MFA is already enabled. Verify with your current authenticator before enrolling a new o... | (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollStart) |
| `mfa_cleanup_required` | `403` | This session has not used the account's second step. Verify with it to carry on, or end... | (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) |
| `mfa_required` | `403` | MFA verification required | 5 functions in 3 files, for example (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange) |
| `missing_events` | `400` | events is required: a webhook with no events is refused. " +  "Provide at least one eve... | (src: backend/internal/server/handler_admin_credentials.go#checkEvents) |
| `missing_field` | `400` | missing file field 'logo' | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `no_challenge` | `400` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyChallengeRefused) |
| `no_icon` | `404` | No icon is uploaded. | (src: backend/internal/server/handler_site_icon.go#Server.handleUpdateSiteIcon) |
| `no_passkey` | `400` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) |
| `no_password` | `409` | this account has no password; confirm it another way | (src: backend/internal/server/handler_reauth.go#Server.handleReauth) |
| `no_second_factor` | `409` | This account has no second factor, so there is nothing to end. | (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) |
| `no_such_route` | `404` | no such route | (src: backend/internal/server/server.go#apiNotFound) |
| `no_verdict` | `409` | nothing has been looked up for this file yet, so there is nothing to re-check | (src: backend/internal/server/handler_attachments.go#noVerdictToRecheck) |
| `not_available` | `503` | email templates are not available | (src: backend/internal/server/handler_admin_email_templates.go#Server.templatesAvailable) |
| `not_downloadable` | `403` | attachments can only be downloaded, not rendered in the page | (src: backend/internal/server/handler_attachments.go#Server.handleDownloadAttachment) |
| `not_found` | `404` | not found | 25 functions in 17 files, for example (src: backend/internal/middleware/guestauth.go#guestNotFound) |
| `not_implemented` | `501` | WASM plugin upload not yet implemented | (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (src: backend/internal/server/handler_admin_plugins.go#Server.handleUninstallPlugin) |
| `oidc_not_configured` | `503` | OIDC is not configured | (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) |
| `origin_not_allowed` | `403` | (composed at run time) | (src: backend/internal/server/origin_guard.go#originGuard.wrap) |
| `outcome_unknown` | `500` | the change may have been saved; check before trying again | (src: backend/internal/server/respond.go#handleError) |
| `own_account` | `409` | (composed at run time) | (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminDeletePasskey) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) |
| `passkey_required` | `403` | this account must sign in with a passkey it already has. Use it before adding or removi... | (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_passkeys.go#requirePasskeyNotHeld) |
| `passkey_suspect` | `401` | that key's signature counter did not advance, which can mean it has been copied. " +  "... | (src: backend/internal/server/handler_passkeys.go#Server.refuseSuspectedClone) |
| `passkey_unavailable` | `403` | Your passkey can't be used on this server right now. Ask an administrator to reset your... | (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) |
| `passkeys_unavailable` | `503` | passkeys are not available on this instance: BASE_URL must be a domain name (or localhost) | (src: backend/internal/server/handler_passkeys.go#Server.requirePasskeys) |
| `password_change_required` | `403` | the password must be changed before anything else | (src: backend/internal/middleware/auth.go#writePasswordChangeRequired) |
| `password_not_allowed` | `403` | a password cannot be used here; confirm with your identity provider | (src: backend/internal/server/handler_reauth.go#Server.handleReauth) |
| `password_reset_required` | `403` | (composed at run time) | (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) |
| `password_too_long` | `400` | (composed at run time) | (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) |
| `password_too_short` | `400` | (composed at run time) | (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) |
| `policy_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `rate_limited` | `429` | too many attempts; please wait and try again | 4 functions in 4 files, for example (src: backend/internal/middleware/actorlimit.go#ActorLimit) |
| `read_error` | `500` | failed to read upload | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `readonly_setting` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `reauth_required` | `403` | Confirm it's you to continue. | (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) |
| `redirect_not_allowed` | `403` | An administrator does not allow apps to return to the address this app asked for. | (src: backend/internal/server/handler_connect.go#connectError) |
| `registration_refused` | `400` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) |
| `remove_failed` | `500` | (composed at run time) | (src: backend/internal/server/handler_tags.go#Server.handleRemoveTicketTag) |
| `reopen_window_closed` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `reporter_deleted` | `409` | the account that reported this ticket has been deleted: restore the account, or open a ... | (src: backend/internal/server/respond.go#handleError) |
| `reputation_unavailable` | `503` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#reputationUnavailable) |
| `request_not_found` | `404` | This request has expired, was replaced by a newer one, or was already used. Start again... | (src: backend/internal/server/handler_connect.go#connectNotFound) |
| `request_other_browser` | `403` | Start the connection again from the app on this device. | (src: backend/internal/server/handler_connect.go#connectError) |
| `request_replaced` | `403` | This request was replaced by a newer one in this browser. Start again from the app. | (src: backend/internal/server/handler_connect.go#connectError) |
| `request_too_large` | `413` | MCP request body exceeds the 1 MiB limit | (src: backend/internal/mcp/server.go#writeTooLarge) (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/respond.go#refuseJSON) |
| `requester_cannot_own_key` | `400` | a requester cannot own an API key | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) |
| `restore_failed` | `500` | (composed at run time) | (src: backend/internal/server/handler_tags.go#Server.handleAdminRestoreTag) |
| `role_changed` | `400` | Your access changed while this page was open; review it again. | (src: backend/internal/server/handler_connect.go#connectError) |
| `saml_metadata_conflict` | `400` | give the IdP metadata as a URL or as XML, not both; send the other as an empty string | (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) |
| `saml_metadata_too_large` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) |
| `saml_not_configured` | `503` | SAML is not configured | 4 functions in 1 files, for example (src: backend/internal/server/handler_auth.go#Server.handleSAMLLogin) |
| `saml_session_invalid` | `500` | unexpected SAML session type | (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) |
| `saml_session_missing` | `401` | no SAML session | (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) |
| `scanner_unavailable` | `503` | attachments cannot be accepted right now because the virus scanner is unavailable; plea... | (src: backend/internal/server/handler_attachments.go#Server.scanUpload) |
| `scopes_required` | `400` | scopes is required: a credential with no scopes is refused on every route. " +  "See GE... | (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) |
| `secret_too_short` | `400` | a signing secret must be at least " + strconv.Itoa(minWebhookSecretRunes) + " characters | (src: backend/internal/server/handler_admin_credentials.go#checkWebhookSecret) |
| `send_failed` | `502` | (composed at run time) | (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) |
| `service_account` | `409` | (composed at run time) | (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_users.go#Server.handleDeleteUser) (src: backend/internal/server/respond.go#handleError) |
| `service_account_cannot_own_key` | `400` | a service account (an OAuth client's identity) cannot own an API key | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) |
| `session_ended` | `401` | Your session has ended. Sign in again. | (src: backend/internal/server/handler_connect.go#connectError) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) (src: backend/internal/server/respond.go#handleError) |
| `session_required` | `403` | an API key or OAuth client cannot change instance settings; this requires a signed-in s... | 5 functions in 5 files, for example (src: backend/internal/middleware/auth.go#writeSessionRequired) |
| `sessions_not_ended` | `500` | The sessions could not be ended, so nothing was ended. Try again. | (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) |
| `settings_error` | `500` | saving logo URL to settings | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_logo.go#Server.handleDeleteLogo) |
| `setup_token_invalid` | `403` | the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with | (src: backend/internal/server/handler_setup.go#Server.handleSetup) |
| `signup_disabled` | `403` | self-service signup is not enabled | (src: backend/internal/server/handler_signup.go#Server.handleSignup) |
| `site_name_too_long_for_email` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_email_templates.go#Server.refuseSiteNameTooLongForEmail) |
| `status_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `status_inactive` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `status_name_taken` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `storage_error` | `500` | could not wrap the file | 5 functions in 3 files, for example (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `tag_deleted` | `403`, `409` | a deactivated tag with this name already exists; restore it instead | (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag) (src: backend/internal/server/handler_tags.go#Server.handleAddTicketTag) |
| `template_broken` | `409` | (composed at run time) | (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) |
| `ticket_closed` | `409` | this ticket is closed | (src: backend/internal/server/respond.go#handleError) |
| `ticket_not_closed` | `409` | this applies only to a closed ticket | (src: backend/internal/server/respond.go#handleError) |
| `token_expired` | `422` | verification link has expired | (src: backend/internal/server/handler_signup.go#verificationRefused) |
| `token_invalid` | `422` | this link is invalid, has expired or has already been used; ask for a new one | 4 functions in 2 files, for example (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) |
| `too_large` | `413` | request body is too large | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_passkeys.go#capPasskeyBody) |
| `too_many_connections` | `400` | Disconnect an app on your Account page first. | (src: backend/internal/server/handler_connect.go#connectError) |
| `too_many_keys` | `409` | Revoke a key before creating another; an account holds at most " + strconv.Itoa(auth.Ma... | (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) |
| `too_many_streams` | `429` | (composed at run time) | (src: backend/internal/mcp/server.go#sseSessionIDs.serveStream) |
| `type_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `unauthorized` | `401` | authentication required | 14 functions in 10 files, for example (src: backend/internal/middleware/auth.go#RequireScope) |
| `unavailable` | `404`, `503` | redelivery is not available | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) (src: backend/internal/server/handler_connect.go#connectUnavailable) |
| `unknown_field` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#refuseJSON) |
| `unknown_filter_category` | `400` | no category " + id.String() | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `unknown_filter_group` | `400` | no group " + id.String() | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `unknown_filter_item` | `400` | no item " + id.String() | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) |
| `unknown_filter_type` | `400` | no type " + id.String() | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) |
| `unknown_setting` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `unsupported_grant_type` | `400` | only client_credentials is supported | (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) |
| `unsupported_media_type` | `415` | send the request as application/x-www-form-urlencoded or application/json | (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/respond.go#readJSON) |
| `unsupported_type` | `415` | this instance does not accept " + what | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `user_disabled` | `400` | that account is disabled; enable it before issuing it a key | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) |
| `user_identity_required` | `403` | (composed at run time) | (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/handler_tickets.go#Server.requireUserIdentity) |
| `webhook_disabled` | `409` | this webhook is disabled; enable it to redeliver | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_filter_excludes` | `409` | this webhook's ticket filter no longer admits that ticket; change the filter to redeliver | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_filter_unverifiable` | `409` | the ticket no longer exists, so the filter can't be checked | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_not_subscribed` | `409` | this webhook is no longer subscribed to that event; add it to the webhook's events to r... | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_paused` | `409` | this webhook is paused because its API key is no longer active; re-approve it to redeliver | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_secret_unreadable` | `409` | this webhook's signing secret cannot be read: set a new signing secret, or an empty one to send unsigned | (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) |

#### OAuth-shape codes

Written by `oauthError` on the OAuth router. Counted with the same program. (src: backend/internal/server/connections.go#oauthError)

| Code | Status | Example description | Where |
|---|---|---|---|
| `invalid_client` | `401` | unknown client | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `invalid_client_metadata` | `400` | send the registration as application/json | (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) |
| `invalid_grant` | `400` | the authorization grant is invalid, expired or already used (the constant `invalidGrantDesc`, for every refused grant) | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `invalid_redirect_uri` | `400` | this help desk only accepts apps that return to the places its administrator listed | (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) |
| `invalid_request` | `400`, `405` | token is required | (src: backend/internal/server/oauth_revoke.go#Server.handleConnectionRevoke) (src: backend/internal/server/oauth_server.go#Server.oauthMethodNotAllowed) (src: backend/internal/server/oauth_token.go#readOAuthForm) and 1 more |
| `invalid_scope` | `400` | the scope is not one this connection holds | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `invalid_target` | `400` | resource must be this help desk's MCP address | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `not_found` | `404` | none | (src: backend/internal/server/oauth_server.go#oauthNotFound) |
| `server_error` | `500` | none | (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) and 2 more |
| `temporarily_unavailable` | `429` | too many requests; try again later | (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) |
| `unsupported_grant_type` | `400` | only authorization_code and refresh_token are supported here | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |

#### Consent-page and redirect codes

| Where it appears | Codes | Source |
|---|---|---|
| `/connect?error=<code>` (shown on the help desk's own page) | `unavailable`, `rate_limited`, `unknown_app`, `bad_redirect`, `invalid_request` | (src: backend/internal/domain/connection/service.go#PageUnavailable) |
| The app's redirect URI, carried by the person | `unsupported_response_type`, `invalid_request`, `invalid_scope`, `invalid_target`, `access_denied` | (src: backend/internal/domain/connection/service.go#Service.Authorize) |

### MCP tools

A tool refusal is a sentence inside a `200` JSON-RPC result and carries no code. Only the MCP
transport's own HTTP refusals use envelope codes: `bad_request`, `request_too_large`,
`forbidden`, `too_many_streams`, and the chain's `origin_not_allowed`, `not_found` (MCP off),
`unauthorized`, `mfa_cleanup_required` (a restricted session, from the cleanup gate), `mfa_required`, `password_change_required`, `rate_limited` and `internal_error` (a `500` that the chain writes on a fault in `Server.mcpEnabled`, `ConnectionAuth`, `mcpChallenge`, `ActorLimit` or `BuildViewer`, and on a handler panic in `jsonRecoverer`). See
[[mcp-server]].

### UI

The app reads `error.code` and `error.message` from the envelope; see [[api-client-and-data]].

## Configuration

None. No setting changes which code is written.

## Events and audit

Not applicable: a refusal raises no event and writes no audit entry.

## Security notes

- A code never says which of several secrets was wrong: `invalid_client` is the same for an
  unknown client and a wrong secret (rule 4), and `invalid_grant` is one answer for every
  refused grant (edge case 5).
- The nine `500` sites of rule 7 return the error's own text, which may name database detail.
  The test-send route's `502 send_failed` also returns the mailer's error text (`err.Error()`) to the administrator who asked for the test.
  Every other `500` uses a message written for the caller that carries no error text. One
  such `500` is the door's incomplete-filing refusal (`writeDoorError`, `FiledIncompleteError`),
  whose message names the ticket's tracking number. This is listed as an open question.
- An invisible ticket answers the same `404 not_found` as a missing one; see
  [[errors-and-envelope]] rule 9.

## Tests that pin it

- `backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus`: the domain error map.
- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: the decoder's codes.
- `backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters`: no other writers.
- `backend/internal/server/oauth_token_test.go#TestCode_ReplayRevokesConnection`: one `invalid_grant` answer for a replay and an unknown code.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_JSONBodiesListTheDecodersRefusals`: the OpenAPI file lists the decoder's refusals on every JSON body.

No test holds the list of codes in this note to the code; the list is a count at `verified_at`.

## Rebuild checklist

- [x] C1 n/a: no table
- [x] C2 every code with status and the function that writes it
- [x] C3 MCP: transport codes listed; tools have none
- [x] C4 n/a: no setting
- [x] C5 rules and edge cases numbered and cited
- [x] C6 n/a
- [x] C7 UI reader linked
- [x] C8 pinning tests named
- [x] C9 related ADRs: [[adr-0018-one-request-policy]]
- [x] C10 open questions flagged
- [x] C11 every code is listed here
- [x] API: every error code in use appears in this note (counted, rule 2)

## Open questions

> [!question] Rule 7: the tag and canned-response handlers answer a store fault with the store's
> error text as the message, under codes of their own. Most other `500` paths say "an internal
> error occurred"; the door's incomplete-filing `500` names the ticket instead. Should these go through `handleError`? (Also on the corrections list as S-27.)

> [!question] The count of 192 envelope codes (196 on the CC build) and 11 OAuth codes is a snapshot. No test fails
> when a code is added, so this list goes stale silently. A test that scans for codes (as the
> program used here does) and compares them to a list would keep it current. The program does not see
> a code written through `JSON`; `invalid_template` is the only one, found by searching for a literal `"error"` key, and it is counted in the 192 (and in the 196 on the CC build).

> [!question] DESIGN.md, section "REST API" ("Settings dump and choice-list settings"), says six
> settings take one value from a fixed list and names six. The code has ten choice-list settings:
> those six and the four staff email overrides. This note follows the code.
