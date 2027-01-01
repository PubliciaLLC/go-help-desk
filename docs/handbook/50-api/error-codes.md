---
title: Error codes
type: note
area: api
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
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

In: every code written by the `Error` helper (src: backend/internal/server/respond.go#Error), by `apierr.Write` (src: backend/internal/apierr/apierr.go#Write) and by `oauthError` (src: backend/internal/server/connections.go#oauthError). Also in: the envelope written directly (with `JSON`) by `invalidTemplate` (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate) and (with `json.NewEncoder`) by `ccFieldAnswer` when a copy refusal names a field (src: backend/internal/server/handler_ccs.go#ccFieldAnswer); the page codes of `/connect?error=`; and the error codes an app may receive at its redirect URI.

Out: the envelope, the status conventions, the decoder's refusals and the plain-text exceptions ([[errors-and-envelope]]); MCP tool errors, which are sentences inside a `200` and carry no code ([[mcp-server]]); webhook delivery error classes, which are history values and not answers ([[webhooks]]); the `/login?error=` codes that the SAML and OIDC callbacks redirect with (for example `saml_required`, `domain_not_allowed` and `account_link_refused`), which are redirect query values and not envelope codes, written by `loginRefused` and described in [[saml]] and [[oidc]] (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/sso_signin.go#ssoRefusalCode) (src: backend/internal/server/sso_signin.go#loginRefused).

See also [[sso-shared-signin]] for the account-link rule, refusal codes and re-authentication check that SAML and OIDC share; [[saml-admin-relink]] for the administrator relink of a new SAML NameID; [[allowed-email-domains]] for the allowed email domain list and the administrator exemption; [[sso-mfa-profiles]] for how single sign-on authentication claims are read as a second factor; [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks; [[idp-outbound-fetch]] for the outbound fetch of identity-provider documents; [[login-error-codes]] for the codes carried on the login page address; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply.

## Concepts

- **Envelope code**: the `code` of `{"error":{"code","message"}}`. Stable; a client may branch on it. (src: backend/internal/apierr/apierr.go#Write)
- **Message**: the human text beside it. Not stable; a client must not branch on it. The table shows one message per code as an example, not a contract.
- **OAuth code**: the `error` of `{"error","error_description"}` on `/oauth/*` and `/.well-known/*`. (src: backend/internal/server/connections.go#oauthError)
- **Copy code**: a code written for a refused copy (a CC recipient) on a ticket or a create. The copy rules are in [[copy-recipients]].

## Data

Not applicable: error codes read and write no table.

## Rules

1. Every envelope is written by `apierr.Write`, either directly (middleware, the MCP transport) or through `server.Error`, which forwards to it. Two writers build the envelope themselves: `invalidTemplate` writes `400 invalid_template` through `JSON` with four more members (`field`, `line`, `col`, `errors`), and `ccFieldAnswer` encodes a copy refusal that names a field with `json.NewEncoder`, adding a `field` member, and writes through `Error` when it names none. (src: backend/internal/server/respond.go#Error) (src: backend/internal/apierr/apierr.go#Write) (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate) (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) (test: backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters)
2. At `075d1109ff3de6c45ec3cac99f62bed492af42ca`, less the calls the settings check tables and `errorAnswers` have since replaced, 484 calls in `backend/internal` write a code: 421 `Error` calls, 28 `apierr.Write` calls (one of them is the forwarder inside `Error`) and 35 `oauthError` calls. `backend/cmd` writes none. The count was taken with a throw-away Go program that walks the non-test `.go` files and counts calls with four arguments to those three names; it is not kept in the repository, and no test holds the count. (src: backend/internal/server/respond.go#Error) (src: backend/internal/server/connections.go#oauthError)
3. 473 of those calls pass the code as a string literal (439 envelope calls and 34 `oauthError` calls). The eleven that pass a variable are: the `apierr.Write` forwarder in `Error`; `writeDoorError`, which passes the code of an `OnBehalfError` (`bad_request` or `rate_limited`); `refuseSettings`, which passes the code of the `ssoRefusal` a row check returns (the nine choice-list codes and the other codes of the settings checks tables); `handleError`, which passes the code of the matched `errorAnswers` row; `handleUpdateSettings`, which passes the code of an `ssoRefusal` that the SSO settings guard returns (`invalid_url` or `invalid_oidc_config`); `handleSaveOIDCConfig`, two calls with the constants `codeInvalidURL` (`invalid_url`) and `codeInvalidOIDCConfig` (`invalid_oidc_config`); `handleSaveSAMLConfig`, which passes the code `metadataRefusal` returns (`saml_metadata_conflict`, `saml_metadata_too_large` or `invalid_saml_metadata`); `ccFieldAnswer`, which `ccAnswerErr` calls with five codes (`bad_request` and the four copy codes of rule 4: `cc_is_requester`, `cc_address_unavailable`, `cc_needs_account`, `cc_limit`); the `refuse` closure in `grantClientCredentials` (`invalid_client`); and `handleOAuthRegister`, which passes the code `readRegistration` returns (`invalid_client_metadata` or `invalid_redirect_uri`). (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/respond.go#handleError) (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_sso_guard.go#ssoRefusal) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister)
4. The envelope has 204 distinct codes: 187 that appear as a string literal in a call or a check table, nine choice-list codes, two of the SAML metadata codes (`saml_metadata_conflict` and `saml_metadata_too_large`; `invalid_saml_metadata` is also written as a literal and is among the 187), four copy codes, `invalid_template` and `invalid_oidc_config`. The OAuth shape has 11 distinct codes. Five codes are in both shapes: `invalid_client`, `invalid_request`, `invalid_scope`, `not_found` and `unsupported_grant_type`. The two tables are counted separately. (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) (src: backend/internal/server/handler_admin_sso_guard.go#codeInvalidOIDCConfig) (src: backend/internal/server/handler_ccs.go#ccAnswerErr)
5. Four envelope codes are written under two statuses: `domain_not_allowed` (`422` for a sign-up from a domain the list does not allow, `403` from the SAML relink confirmation), `invalid_image` (`400` for a logo or site icon upload, `422` for an image attachment that does not decode), `tag_deleted` (`409` when an administrator creates a tag whose name a deactivated tag holds, `403` when a deactivated tag is added to a ticket) and `unavailable` (`404` from `connectUnavailable`, whose message says that connecting apps is turned off or cannot be used right now, and `503` from `handleRedeliverWebhook`). The OAuth code `invalid_request` is written as `400` and as `405`. (src: backend/internal/server/handler_signup.go#Server.handleSignup) (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_tags.go#Server.handleAdminCreateTag) (src: backend/internal/server/handler_tags.go#Server.handleAddTicketTag) (src: backend/internal/server/handler_connect.go#connectUnavailable) (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) (src: backend/internal/server/oauth_server.go#Server.oauthMethodNotAllowed)
6. The client-credentials endpoint `POST /api/v1/auth/oauth/token` uses the envelope, with OAuth-style codes in it: `invalid_request`, `invalid_client`, `invalid_scope` and `unsupported_grant_type`. A `401 invalid_client` from the client check carries `WWW-Authenticate: Basic realm="go-help-desk"` when the request sent HTTP Basic. A malformed Basic header is refused with the same `401 invalid_client` and the same challenge, whether or not the client exists. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (src: backend/internal/server/handler_oauth_token.go#challengeBasic) (src: backend/internal/server/handler_oauth_token.go#readBasic) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_BasicAuth) (spec: DESIGN.md, section "OAuth token endpoint (C-09)")
7. An unknown client and a wrong secret both answer `401 invalid_client` with `invalid client credentials`. The secret is checked before the client's state: a client whose service user is disabled answers `401 invalid_client` with `this client is switched off`, and only after the secret matched. A failed lookup of the client is a `500` through `handleError`, with no challenge. (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance) (test: backend/internal/server/oauth_token_test.go#TestToken_UnknownClientIsInvalidClient)
8. The root OAuth endpoints write 11 codes in the OAuth shape through `oauthError`. Each answer has `Cache-Control: no-store` and `Pragma: no-cache`. `error_description` is left out when the description is empty. (src: backend/internal/server/connections.go#oauthError)
9. `POST /oauth/token` answers `401 invalid_client` for an unknown client. It adds `WWW-Authenticate: Basic realm="oauth"` only when the request sent HTTP Basic. (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (test: backend/internal/server/oauth_token_test.go#TestToken_UnknownClientIsInvalidClient)
10. `GET /oauth/authorize` never answers an error body to the app. Page problems are a `302` to `/connect?error=<code>` with one of `unavailable`, `rate_limited`, `unknown_app`, `bad_redirect` or `invalid_request`. App problems are stored and carried back by the person from the consent page as `unsupported_response_type`, `invalid_request`, `invalid_scope`, `invalid_target` or, when the person declines, `access_denied`. A fault there is `500 server_error` in the OAuth shape, with an empty description. (src: backend/internal/server/oauth_authorize.go#Server.handleConnectionAuthorize) (src: backend/internal/domain/connection/service.go#PageUnavailable) (src: backend/internal/domain/connection/service.go#Service.Authorize) (spec: DESIGN.md, section "Endpoints")
11. `handleError` writes two `500` codes, and no other. An error it does not recognise is `500 internal_error` with the fixed message `an internal error occurred`, logged and not echoed. A commit whose outcome is unknown (`ticket.ErrCommitUnknown`) is `500 outcome_unknown` with the message `the change may have been saved; check before trying again`. (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved)
12. A fault in an authentication or request-setup layer answers `500 internal_error`, not a `401` or a `404`. Nine middleware sites do so: `ActorLimit`, `SessionAuth` (a read fault), `APIKeyAuth` (a lookup fault), `BearerAuth`, `ConnectionAuth` (two sites), `GuestAuth` (two sites) and `BuildViewer`. On the MCP chain, `Server.mcpEnabled` (a setting that cannot be read), `Server.mcpChallenge` and `jsonRecoverer` (a handler panic) also answer `500 internal_error`. (src: backend/internal/middleware/actorlimit.go#ActorLimit) (src: backend/internal/middleware/auth.go#SessionAuth) (src: backend/internal/middleware/auth.go#APIKeyAuth) (src: backend/internal/middleware/auth.go#BearerAuth) (src: backend/internal/middleware/connection.go#ConnectionAuth) (src: backend/internal/middleware/guestauth.go#GuestAuth) (src: backend/internal/middleware/viewer.go#BuildViewer) (src: backend/internal/server/server.go#Server.mcpEnabled) (src: backend/internal/server/mcp_challenge.go#Server.mcpChallenge) (src: backend/internal/server/recover.go#jsonRecoverer) (test: backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500) (test: backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500)
13. No `500` carries a store's error text. The tag and canned-response routes that answer `list_failed` (five call sites), `delete_failed` (two), `restore_failed` and `remove_failed` write the fixed message `an internal error occurred` and log the cause (S-27); a test drives each store failure and asserts the answer holds none of the driver's text. One `500`, the door's incomplete-filing refusal (`writeDoorError`, `FiledIncompleteError`, code `internal_error`), names the ticket's tracking number, so that nobody files the ticket twice: "the ticket <tracking number> was filed but its custom field values could not be saved; check it before filing again". Every other `500` writes a fixed message. (src: backend/internal/server/handler_tags.go#Server.handleAdminListTags) (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses) (src: backend/internal/server/handler_tags.go#Server.handleAdminRestoreTag) (src: backend/internal/server/handler_tags.go#Server.handleRemoveTicketTag) (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/doors.go#FiledIncompleteError) (test: backend/internal/server/store_error_text_test.go#TestStoreFailure_DoesNotLeakDriverText)
14. A refusal to file for someone else is an `OnBehalfError` with its own status and code. `writeDoorError` writes an `OnBehalfError` with status `429` through `tooManyAttempts`: the code `rate_limited`, the message `too many attempts; please wait and try again` and a `Retry-After` from the error, whatever the error's own message says. Four budgets return that error: the reporter's email on a create (`Server.ResolveOnBehalf`), a copy's reply (`chargeCopyReply`), a signed-in requester's reply on their own ticket (`chargeRequesterReply`, 20 an hour per ticket, `requester-reply`, #558) and a guest follow-up (`chargeGuestFollowUp`). Any other `OnBehalfError` writes its own status, code and message. The MCP transport reads the error's own message instead, and the messages differ: the reporter's email and guest budgets have their own sentences. (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/internal/server/doors.go#Server.chargeCopyReply) (src: backend/internal/server/doors.go#Server.chargeRequesterReply) (src: backend/internal/server/doors.go#Server.chargeGuestFollowUp) (src: backend/internal/server/cc_mail.go#requesterReplyPerHour) (test: backend/internal/server/cc_reply_refusal_test.go#TestCopyBudget_TheRefusalCarriesWordsForMCP) (test: backend/internal/server/requester_reply_refusal_test.go#TestRequesterReply_TheRefusalCarriesWordsForMCP)
15. `tooManyAttempts` is also the REST answer for the counted sign-in failures, the MFA verification and enrolment locks, the connect page's limit and the counted windows that `allowOrRefuse` runs. Its `Retry-After` is the whole seconds left in the refused key's window, rounded up and never `0`. The MFA lock answers with the time left on the lock. (src: backend/internal/server/respond.go#tooManyAttempts) (src: backend/internal/server/respond.go#allowOrRefuse) (src: backend/internal/server/handler_auth.go#Server.countFailedSignIn) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) (src: backend/internal/server/handler_connect.go#Server.connectLimit)
16. A copy refused on a ticket or a create answers through `ccAnswerErr`. `ErrCCInvalidAddress` is `400 bad_request`, `ErrCCIsRequester` is `409 cc_is_requester`, `ErrCCAddressUnavailable` is `422 cc_address_unavailable`, `ErrCCNeedsAccount` is `422 cc_needs_account` and `ErrCCLimit` is `409 cc_limit`. A `CCRateLimited` error is `429 rate_limited` with the message `copies are being added too fast; try again later` and a `Retry-After`. A refusal that names a field adds the field to the envelope. (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (src: backend/internal/server/handler_ccs.go#ccFieldAnswer)
17. Each choice-list setting refuses a bad value, `null` or a wrong type under the code of its own family, through the row check `choice`. There are twelve choice-list settings and nine codes: the four staff email overrides share `invalid_staff_email_override`, and `saml_mfa_profile` and `oidc_mfa_profile` have `invalid_saml_mfa_profile` and `invalid_oidc_mfa_profile`. The message differs by setting. (src: backend/internal/server/handler_admin_settings.go#choiceSettings) (spec: DESIGN.md, section "REST API")
18. A machine credential that reaches a session-only route answers `403 session_required` with the message `this action requires a signed-in session, not an API key or OAuth client`. `DenyMachineCredentials` and the machine branch of `RecentAuthOrRefuse` write it. `handleUpdateSettings` writes the code with its own longer message, and the connect page (`connectOpen`) writes the same constant as the middleware. The ticket filter refusal (`writeFilterError`) and the capability refusal in `handleError` write the code with the message they were given. (src: backend/internal/middleware/auth.go#writeSessionRequired) (src: backend/internal/middleware/auth.go#SessionRequiredMessage) (src: backend/internal/middleware/auth.go#DenyMachineCredentials) (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings)

19. Four refusals have codes of their own beyond the choice lists. A PATCH of `reopen_target_status_name` to `Resolved` or `Closed` is `400 invalid_reopen_target` "the reopen target cannot be Resolved or Closed; choose New or an active custom status" (an unknown or inactive name is not refused: it falls back to New at read time). A webhook's `message_layouts` that fails validation is `400 invalid_message_layout` (the message is the validator's text or a fixed sentence naming the shape). An OIDC save (the `PUT` and the settings `PATCH`) whose issuer is not `https` is `400 invalid_url`, and an enabled configuration that cannot be loaded as a provider is `400 invalid_oidc_config` with a message that names the issuer field and the server log, nothing stored. (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) (src: backend/internal/server/handler_admin_credentials.go#checkMessageLayouts) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_sso_guard.go#oidcLoadRefusalMessage) (test: backend/internal/server/handler_reopen_target_terminal_test.go#TestUpdateSettings_ReopenTargetRefusesTerminalStatuses)
20. The SAML relink confirmation `POST /api/v1/auth/saml/relink` answers `409 saml_relink_not_pending` when nothing is parked, the parked value has expired, or the account changed since; `403 saml_relink_needs_password` when the session did not prove itself with the local password; `403 saml_relink_wrong_account` when the person signed in as another account than the one the identity provider named; `403 domain_not_allowed` when the address's domain is no longer allowed. The parked value is spent whatever the outcome the handler reaches, except for `403 mfa_required`, which `RequireMFA` answers before the handler runs and which spends nothing. (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (spec: DESIGN.md, section "SAML (Optional, Off by Default)")
21. Custom field rules (#603) add no code: a staff member (not an administrator) changing a value of a field locked once resolved, on a ticket that has been resolved, is `403 forbidden` "field \"<name>\" is locked: its ticket has been resolved, and only an administrator can change it now" (`customfield.ErrForbidden`, through `handleError`), and a move into Resolved or Closed while a field required to resolve holds no value is `400 bad_request` naming each missing field, for example `custom field "Serial number" is required to resolve this ticket` (`customfield.ErrValidation`). A staff-only field is never named to a requester, a copy or a guest. (src: backend/internal/domain/customfield/service.go#Service.CheckToResolve) (src: backend/internal/domain/customfield/viewer_rules.go#CanEditValue) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/domain/customfield/service_locked_test.go#TestCanEditValue_LockedOnceResolved) (test: backend/internal/domain/customfield/service_resolve_test.go#TestCheckToResolve_Words)

## Edge cases

1. A handler error that `handleError` does not recognise, on a route that is not a fault in a layer of rule 12: `500`, logged, the error not echoed. The test pins the status only. (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus)
2. A domain not-found sentinel from any of the packages `handleError` knows: `404 not_found` with the error's own text. The test pins the status for the sentinels it lists. (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus)
3. A misspelt JSON field: `400 unknown_field` naming the field, as `unknown field "nmae"`. (src: backend/internal/server/respond.go#refuseJSON) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
4. A tag store fault on a tag list: `500 list_failed` with the fixed message `an internal error occurred`, and none of the store's text. (src: backend/internal/server/handler_tags.go#Server.handleAdminListTags) (test: backend/internal/server/store_error_text_test.go#TestStoreFailure_DoesNotLeakDriverText)

5. A replayed authorization code and a code that was never issued get the same `400 invalid_grant` bytes; so does a refresh token presented again within its grace period, and so does a refresh token that was never issued. The answer's description is the constant `invalidGrantDesc`. (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) (src: backend/internal/server/oauth_token.go#invalidGrantDesc) (test: backend/internal/server/oauth_token_test.go#TestCode_ReplayRevokesConnection) (test: backend/internal/server/oauth_token_test.go#TestRefresh_GraceWindowRefusesWithoutRevoking)
6. A JSON request body over the limit answers `413 request_too_large` through `refuseJSON`, and a form body over 64 KiB on the OAuth token endpoint answers the same code. The MCP transport answers the same code for a body over 1 MiB. (src: backend/internal/server/respond.go#refuseJSON) (src: backend/internal/mcp/server.go#writeTooLarge) (test: backend/internal/server/error_shape_test.go#TestDecodeJSON_OversizeIs413) (test: backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_FormOver64KiBIs413)

## Flows

Not applicable: this note is a catalogue. The order in which refusals are reached is in [[errors-and-envelope]] (its flow) and [[request-lifecycle]].

## Interfaces

### REST

#### Envelope codes

The table lists every envelope code: the status or statuses it is written under, one example message, and the functions that write it. A function count and one example are given where more than three functions write a code. Literal messages are quoted in full. A message marked "composed at run time" is built from a variable, a format string or an error's text; the table does not show it.

| Code | Status | Example message | Where |
|---|---|---|---|
| `already_configured` | `409` | setup has already been completed | (src: backend/internal/server/handler_setup.go#Server.handleSetup) |
| `api_keys_not_allowed` | `403` | an administrator has not allowed staff to create their own API keys | (src: backend/internal/server/handler_me_apikeys.go#Server.handleCreateMyAPIKey) |
| `apps_not_disconnected` | `500` | Your connected apps could not be disconnected, so nothing was signed out. Try again. | (src: backend/internal/server/handler_me_sessions.go#Server.handleRevokeMySessions) |
| `assertion_refused` | `401` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) |
| `attachments_unavailable` | `503` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `bad_request` | `400` | the request body could not be read | 84 functions in 32 files, for example (src: backend/internal/mcp/server.go#limitBody) |
| `body_too_long` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `cannot_issue_for_administrator` | `400` | a key can be issued on behalf of a staff member, or for yourself, but not for another administrator | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) |
| `cannot_link_self` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `category_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `cc_address_unavailable` | `422` | (composed at run time: the copy error's text) | (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) |
| `cc_is_requester` | `409` | (composed at run time: the copy error's text) | (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) |
| `cc_limit` | `409` | (composed at run time: the copy error's text) | (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) |
| `cc_needs_account` | `422` | (composed at run time: the copy error's text) | (src: backend/internal/server/handler_ccs.go#ccAnswerErr) (src: backend/internal/server/handler_ccs.go#ccFieldAnswer) |
| `challenge_expired` | `400` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) |
| `checked_recently` | `429` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `conflict` | `409` | the account changed (its role, most likely) while the key was being created; try again | (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) (src: backend/internal/server/respond.go#handleError) |
| `contradictory_filter` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) |
| `credential_exists` | `409` | that key is already registered | (src: backend/internal/server/handler_passkeys.go#Server.handlePasskeyRegisterFinish) |
| `date_range_too_long` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) |
| `db_error` | `500` | could not record attachment | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `delete_failed` | `500` | an internal error occurred | (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminDeleteCannedResponse) (src: backend/internal/server/handler_tags.go#Server.handleAdminDeleteTag) |
| `detection_is_final` | `409` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `display_name_required` | `400` | (composed at run time) | (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) |
| `domain_not_allowed` | `403`, `422` | your email domain is not permitted | (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) (src: backend/internal/server/handler_signup.go#Server.handleSignup) |
| `email_not_configured` | `503` | email is not configured: set SMTP_HOST and SMTP_FROM | (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) (src: backend/internal/server/handler_password_reset.go#Server.handleForgotPassword) (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) |
| `email_not_configured` | `409` | the outgoing-mail test has no server to test: set one up, or use the environment's (#872) | (src: backend/internal/server/handler_admin_email_smtp.go#Server.handleTestSMTP) |
| `smtp_managed_by_environment` | `409` | the outgoing-mail server is set in the environment (SMTP_HOST or SMTP_FROM), so it cannot be saved here or tested as a draft: change it in docker/.env and restart (#872) | (src: backend/internal/server/handler_admin_email_smtp.go#Server.handlePutSMTP) (src: backend/internal/server/handler_admin_email_smtp.go#Server.handleTestSMTP) |
| `invalid_smtp_host` | `400` | the outgoing-mail host is not a server name or an IP address (#872) | (src: backend/internal/domain/admin/smtp.go#ValidateSMTP) |
| `invalid_smtp_port` | `400` | the outgoing-mail port is not between 1 and 65535 (#872) | (src: backend/internal/domain/admin/smtp.go#ValidateSMTP) |
| `invalid_smtp_from` | `400` | the outgoing-mail sender is not an address (#872) | (src: backend/internal/domain/admin/smtp.go#CanonicalSMTPFrom) |
| `invalid_smtp_user` | `400` | the outgoing-mail user name is too long or has a control character (#872) | (src: backend/internal/domain/admin/smtp.go#ValidateSMTP) |
| `invalid_smtp_security` | `400` | the outgoing-mail security is not auto, starttls, tls or none (#872) | (src: backend/internal/domain/admin/smtp.go#ValidateSMTP) |
| `invalid_smtp_password` | `400` | the outgoing-mail password has a line break, a NUL or only spaces (#872) | (src: backend/internal/domain/admin/smtp.go#ValidateSMTPPassword) |
| `smtp_address_refused` | `400` | the outgoing-mail host is a link-local or cloud metadata address, never used for email (#872) | (src: backend/internal/domain/admin/smtp.go#checkSMTPHost) |
| `smtp_none_needs_private` | `400` | security none needs a private address, because it is not encrypted (#872) | (src: backend/internal/domain/admin/smtp.go#ValidateSMTP) |
| `smtp_credentials_need_tls` | `400` | a user name or password is never sent unencrypted (#872) | (src: backend/internal/domain/admin/smtp.go#ValidateSMTP) |
| `smtp_password_required` | `400` | the saved password is only sent to the server it was entered for: enter it again for a new host or port (#872) | (src: backend/internal/domain/admin/smtp.go#ResolveSMTPPassword) |
| `email_required` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `email_taken` | `409` | an account with that email address already exists | (src: backend/internal/server/handler_admin_users.go#Server.handleCreateUser) (src: backend/internal/server/respond.go#handleError) |
| `empty_inverted_filter` | `400` | invert needs at least one condition: an inverted empty filter matches no ticket | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `expires_at_required` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) |
| `expires_at_too_far` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) |
| `file_too_large` | `400` | file exceeds the 2 MB limit | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `follow_up_exists` | `409` | this ticket already has a follow-up | (src: backend/internal/server/respond.go#handleError) |
| `follower_cannot_view_ticket` | `422` | that person cannot see this ticket, so they cannot follow it | (src: backend/internal/server/handler_followers.go#Server.handleAddFollower) |
| `follower_not_eligible` | `422` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `forbidden` | `403` | session not available to this caller | 9 functions in 7 files, for example (src: backend/internal/mcp/server.go#writeSessionRefused) |
| `group_in_use` | `409` | This group is used by tickets, so it cannot be deleted. Archive it instead. | (src: backend/internal/server/respond.go#handleError) |
| `group_is_auto_assign` | `409` | This group is the catch-all for new tickets (Admin → Routing). Choose another group there, or clear it, first. | (src: backend/internal/server/handler_admin_groups_catchall.go#Server.refuseCatchAllGroup) |
| `group_name_taken` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `guest_attachment_limit` | `409` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_guest.go#Server.handleGuestUploadAttachment) |
| `guest_submission_required` | `400` | a typed `reporter_email` with no account, filed while email is on and guest submission is off; the message names `guest_submission_enabled` (#858) | (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) |
| `https_required` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings_connections.go#Server.refuseConnectionSettings) |
| `icon_not_square` | `400` | (composed at run time) | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `icon_too_large` | `400` | (composed at run time) | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `icon_too_small` | `400` | (composed at run time) | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `idempotency_key_reused` | `422` | this Idempotency-Key was already used for a different request | (src: backend/internal/server/doors.go#writeDoorError) |
| `infected` | `422` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.scanUpload) |
| `insufficient_scope` | `403` | (composed at run time) | (src: backend/internal/middleware/auth.go#RequireScope) (src: backend/internal/server/handler_tickets.go#writeFilterError) |
| `internal_error` | `500` | an internal error occurred | 18 functions in 15 files, for example (src: backend/internal/middleware/actorlimit.go#ActorLimit) |
| `invalid_allowed_email_domains` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_allowed_types` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_audit_mask_requester_names` | `400` | audit_mask_requester_names must be one of: admin_log, ticket_log, everywhere | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_auto_assign` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_background` | `400` | The background colour must be a hex colour such as #ffffff. | (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) (src: backend/internal/server/handler_site_icon.go#Server.handleUpdateSiteIcon) |
| `invalid_cert_key` | `400` | regenerate_cert cannot be combined with cert_pem or key_pem | (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) |
| `invalid_client` | `401` | invalid client credentials | (src: backend/internal/server/handler_oauth_token.go#readBasic) |
| `invalid_closed_reopen_policy` | `400` | closed reopen policy must be one of: off, admin, staff_admin | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_code` | `400` | (composed at run time) | (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollConfirm) |
| `invalid_credentials` | `401` | invalid email or password | (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) |
| `invalid_current_password` | `400` | current password is incorrect | (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) (src: backend/internal/server/handler_me.go#Server.handleChangePassword) |
| `invalid_date_range` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_audit.go#Server.handleListAdminAudit) |
| `invalid_event_name` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#checkEvents) |
| `invalid_expires_at` | `400` | expires_at must be an RFC 3339 timestamp, for example 2027-01-31T00:00:00Z | (src: backend/internal/server/handler_admin_credentials.go#Server.checkKeyExpiry) |
| `invalid_file` | `415` | file content does not match the expected type | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `invalid_filename` | `400` | filename must be valid UTF-8 and contain no NUL | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `invalid_filter` | `400` | filter must be an object with category_ids, type_ids, item_ids, priorities, group_ids and invert | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `invalid_filter_priority` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `invalid_form` | `400` | file too large or invalid multipart form | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `invalid_format` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `invalid_id` | `400` | invalid attachment id | 9 functions in 4 files, for example (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `invalid_idempotency_key` | `400` | Idempotency-Key must be 1 to 128 visible ASCII characters | (src: backend/internal/server/doors.go#readIdempotencyKey) (src: backend/internal/server/doors.go#writeDoorError) |
| `invalid_image` | `400`, `422` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `invalid_infected_handling` | `400` | infected attachment handling must be one of: refuse, quarantine | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_limit` | `400` | (composed at run time) | (src: backend/internal/server/handler_tickets.go#refusePaging) |
| `invalid_message_layout` | `400` | (composed at run time: why the layout is refused) | (src: backend/internal/server/handler_admin_credentials.go#checkMessageLayouts) |
| `invalid_mfa_code` | `401` | That code has already been used. Wait for your authenticator app to show a new code, then enter it. | (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) |
| `invalid_mismatch_handling` | `400` | mismatched attachment handling must be one of: refuse, wrap | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_name` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#invalidName) |
| `invalid_offset` | `400` | (composed at run time) | (src: backend/internal/server/handler_tickets.go#refusePaging) |
| `invalid_oidc_config` | `400` | (composed at run time: the issuer field could not be loaded as an OpenID Connect provider, so nothing was saved) | (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) |
| `invalid_oidc_mfa_profile` | `400` | oidc_mfa_profile must be one of: none, standard, factors | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_payload_format` | `400` | payload_format must be one of: raw, slack, teams, discord, jira | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) |
| `invalid_provider` | `400` | that reputation provider is not enabled on this instance | (src: backend/internal/server/handler_attachments.go#Server.handleRecheckAttachmentReputation) |
| `invalid_reference` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `invalid_reopen_target` | `400` | the reopen target cannot be Resolved or Closed; choose New or an active custom status | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_reputation_config` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_reputation_refresh` | `400` | reputation refresh must be one of: weekly, biweekly, monthly, quarterly, never | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_request` | `400` | the form could not be read | (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/handler_oauth_token.go#readBasic) |
| `invalid_saml_metadata` | `400` | (composed at run time: the parser's error, or why the URL could not be loaded) | (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) |
| `invalid_saml_mfa_profile` | `400` | saml_mfa_profile must be one of: none, standard, entra, entra-pki-only | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_scan_policy` | `400` | scan policy must be one of: off, required, permissive | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_scanner_address` | `400` | scanner address must look like "tcp://host:port" or "unix:///path/to/socket" | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_scope` | `400` | The access chosen is not what the app asked for. | (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) (src: backend/internal/server/handler_connect.go#connectError) (src: backend/internal/server/handler_oauth_token.go#Server.grantClientCredentials) |
| `invalid_site_name` | `400` | the site name cannot contain control or invisible characters | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_site_short_name` | `400` | the home screen name can be at most 30 characters and cannot contain control or invisible characters | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_staff_email_override` | `400` | a staff email override must be one of: user, on, off | (src: backend/internal/server/handler_admin_settings.go#choiceSettings) |
| `invalid_template` | `400` | (composed at run time: the first template error's text) | (src: backend/internal/server/handler_admin_email_templates.go#invalidTemplate) |
| `invalid_theme` | `400` | (composed at run time) | (src: backend/internal/server/handler_me.go#Server.handleUpdateAppearance) |
| `invalid_ticket_prefix` | `400` | ticket prefix must be 1-8 characters, uppercase letters or digits only | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_type` | `400` | (composed at run time) | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `invalid_trusted_networks` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `invalid_url` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateWebhook) (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveSAMLConfig) (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) |
| `item_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `last_passkey_required` | `409` | Your role requires a passkey. Add another passkey before removing this one. | (src: backend/internal/server/handler_passkeys.go#Server.handleDeletePasskey) |
| `link_already_exists` | `409` | this link already exists | (src: backend/internal/server/respond.go#handleError) |
| `list_failed` | `500` | an internal error occurred | 5 functions in 2 files, for example (src: backend/internal/server/handler_cannedresponses.go#Server.handleAdminListCannedResponses) |
| `list_timeout` | `503` | this list could not be built in time; try again, with fewer or more specific search words or another filter | (src: backend/internal/server/respond.go#handleError) |
| `method_not_allowed` | `405` | method not allowed | (src: backend/internal/server/server.go#Server.methodNotAllowed) |
| `mfa_already_enrolled` | `403` | MFA is already enabled. Verify with your current authenticator before enrolling a new one, or ask an administrator to reset it. | (src: backend/internal/server/handler_me.go#Server.handleMFAEnrollStart) |
| `mfa_cleanup_required` | `403` | Verify with your second step before disconnecting connected apps. Nothing was ended. | (src: backend/internal/middleware/cleanup_gate.go#CleanupOnlyGate) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) |
| `mfa_required` | `403` | MFA verification required | 5 functions in 3 files, for example (src: backend/internal/middleware/auth.go#RequireMFAOrPasswordChange) |
| `missing_events` | `400` | events is required: a webhook with no events is refused. Provide at least one event type. | (src: backend/internal/server/handler_admin_credentials.go#checkEvents) |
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
| `not_found` | `404` | not found | 23 functions in 16 files, for example (src: backend/internal/middleware/guestauth.go#guestNotFound) |
| `not_implemented` | `501` | WASM plugin upload not yet implemented | (src: backend/internal/server/handler_admin_plugins.go#Server.handleInstallPlugin) (src: backend/internal/server/handler_admin_plugins.go#Server.handleUninstallPlugin) |
| `oidc_not_configured` | `503` | OIDC is not configured | (src: backend/internal/server/handler_oidc.go#Server.handleOIDCLogin) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) |
| `origin_not_allowed` | `403` | (composed at run time) | (src: backend/internal/server/origin_guard.go#originGuard.wrap) |
| `outcome_unknown` | `500` | the change may have been saved; check before trying again | (src: backend/internal/server/respond.go#handleError) |
| `own_account` | `409` | (composed at run time) | (src: backend/internal/server/handler_admin_passkeys.go#Server.handleAdminDeletePasskey) (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/respond.go#handleError) |
| `passkey_required` | `403` | Your role requires a passkey. Verify with a passkey, or end the sessions that did not use MFA. If you no longer have your passkey, ask an administrator to remove it. | (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (src: backend/internal/server/handler_passkeys.go#requirePasskeyNotHeld) |
| `passkey_suspect` | `401` | that key's signature counter did not advance, which can mean it has been copied. You have been signed out. Sign in another way, or ask an administrator to remove the key. | (src: backend/internal/server/handler_passkeys.go#Server.refuseSuspectedClone) |
| `passkey_unavailable` | `403` | Your passkey can't be used on this server right now. Ask an administrator to reset your sign-in factors. | (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) |
| `passkeys_unavailable` | `503` | passkeys are not available on this instance: BASE_URL must be a domain name (or localhost) | (src: backend/internal/server/handler_passkeys.go#Server.requirePasskeys) |
| `password_change_required` | `403` | the password must be changed before anything else | (src: backend/internal/middleware/auth.go#writePasswordChangeRequired) |
| `password_not_allowed` | `403` | a password cannot be used here; confirm with your identity provider | (src: backend/internal/server/handler_reauth.go#Server.handleReauth) |
| `password_reset_required` | `403` | (composed at run time) | (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) |
| `password_too_long` | `400` | (composed at run time) | (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) |
| `password_too_short` | `400` | (composed at run time) | (src: backend/internal/server/handler_password_reset.go#Server.handleResetPassword) (src: backend/internal/server/handler_signup.go#Server.handleVerifyEmail) |
| `password_unchanged` | `400` | choose a password different from the temporary one | (src: backend/internal/server/handler_me.go#Server.handleChangePassword) |
| `policy_exists` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `policy_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `rate_limited` | `429` | too many attempts; please wait and try again | 4 functions in 4 files, for example (src: backend/internal/middleware/actorlimit.go#ActorLimit) |
| `read_error` | `500` | failed to read upload | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_site_icon.go#Server.handleUploadSiteIcon) |
| `readonly_setting` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `reauth_required` | `403` | Confirm it's you to continue. | (src: backend/internal/middleware/reauth.go#RecentAuthOrRefuse) |
| `redirect_not_allowed` | `403` | An administrator does not allow apps to return to the address this app asked for. | (src: backend/internal/server/handler_connect.go#connectError) |
| `registration_refused` | `400` | (composed at run time) | (src: backend/internal/server/handler_passkeys.go#passkeyCeremonyError) |
| `remove_failed` | `500` | an internal error occurred | (src: backend/internal/server/handler_tags.go#Server.handleRemoveTicketTag) |
| `reopen_window_closed` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `reporter_deleted` | `409` | the account that reported this ticket has been deleted: restore the account, or open a new ticket | (src: backend/internal/server/respond.go#handleError) |
| `reputation_unavailable` | `503` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#reputationUnavailable) |
| `request_not_found` | `404` | This request has expired, was replaced by a newer one, or was already used. Start again from the app. | (src: backend/internal/server/handler_connect.go#connectNotFound) |
| `request_other_browser` | `403` | Start the connection again from the app on this device. | (src: backend/internal/server/handler_connect.go#connectError) |
| `request_replaced` | `403` | This request was replaced by a newer one in this browser. Start again from the app. | (src: backend/internal/server/handler_connect.go#connectError) |
| `request_too_large` | `413` | MCP request body exceeds the 1 MiB limit | (src: backend/internal/mcp/server.go#writeTooLarge) (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/respond.go#refuseJSON) |
| `requester_cannot_own_key` | `400` | a requester cannot own an API key | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) |
| `restore_failed` | `500` | an internal error occurred | (src: backend/internal/server/handler_tags.go#Server.handleAdminRestoreTag) |
| `role_changed` | `400` | Your access changed while this page was open; review it again. | (src: backend/internal/server/handler_connect.go#connectError) |
| `saml_metadata_conflict` | `400` | give the IdP metadata as a URL or as XML, not both; send the other as an empty string | (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) |
| `saml_metadata_too_large` | `400` | (composed at run time: the parser's error) | (src: backend/internal/server/handler_admin_sso_guard.go#samlSettings.metadataRefusal) |
| `saml_not_configured` | `503` | SAML is not configured | 4 functions in 1 files, for example (src: backend/internal/server/handler_auth.go#Server.handleSAMLLogin) |
| `saml_relink_needs_password` | `403` | confirm with your help desk password to link a single sign-on identity | (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) |
| `saml_requests_unsigned` | `409` | SAML sign-in requests are not signed, so the identity provider cannot require it; turn signing on first | (spec: DESIGN.md, section "SAML (Optional, Off by Default)") |
| `saml_signing_stays_on` | `409` | signed SAML requests cannot be turned off here; nothing was changed | (spec: DESIGN.md, section "SAML (Optional, Off by Default)") |
| `saml_relink_not_pending` | `409` | there is no single sign-on identity waiting to be linked (a second message, "the single sign-on identity to link has expired or changed", answers a parked value that went stale) | (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) |
| `saml_relink_wrong_account` | `403` | you signed in as a different account from the one your identity provider named | (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink) |
| `scanner_unavailable` | `503` | attachments cannot be accepted right now because the virus scanner is unavailable; please try again shortly | (src: backend/internal/server/handler_attachments.go#Server.scanUpload) |
| `scopes_required` | `400` | scopes is required: a credential with no scopes is refused on every route. See GET /api/v1/admin/scopes for the available scopes. | (src: backend/internal/server/handler_admin_credentials.go#checkKeyScopes) |
| `secret_too_short` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#checkWebhookSecret) |
| `send_failed` | `502` | (composed at run time) | (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate) |
| `service_account` | `409` | (composed at run time) | (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/server/handler_admin_users.go#Server.handleDeleteUser) (src: backend/internal/server/respond.go#handleError) |
| `service_account_cannot_own_key` | `400` | a service account (an OAuth client's identity) cannot own an API key | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) |
| `session_ended` | `401` | Your session has ended. Sign in again. | (src: backend/internal/server/handler_connect.go#connectError) (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) (src: backend/internal/server/respond.go#handleError) |
| `sign_in_busy` | `503` | too many sign-ins at once; please try again in a few seconds | (src: backend/internal/server/handler_auth.go#Server.handleLocalLogin) (src: backend/internal/server/handler_me.go#Server.verifyOwnPassword) |
| `session_required` | `403` | an API key or OAuth client cannot change instance settings; this requires a signed-in session | 5 functions in 5 files, for example (src: backend/internal/middleware/auth.go#writeSessionRequired) |
| `sessions_not_ended` | `500` | The sessions could not be ended, so nothing was ended. Try again. | (src: backend/internal/server/handler_me_sessions.go#Server.handleEndUnverifiedSessions) |
| `settings_error` | `500` | saving logo URL to settings | (src: backend/internal/server/handler_logo.go#Server.handleUploadLogo) (src: backend/internal/server/handler_logo.go#Server.handleDeleteLogo) |
| `setup_token_invalid` | `403` | the setup token is missing or wrong; it is the SETUP_TOKEN the server was started with | (src: backend/internal/server/handler_setup.go#Server.handleSetup) |
| `signup_disabled` | `403` | self-service signup is not enabled, or, while "Require SAML" is on, sign in with single sign-on (signup and both verify-email routes) | (src: backend/internal/server/handler_signup.go#Server.handleSignup) |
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
| `too_many_keys` | `409` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) |
| `too_many_streams` | `429` | (composed at run time) | (src: backend/internal/mcp/server.go#sseSessionIDs.serveStream) |
| `type_in_use` | `409` | (composed at run time) | (src: backend/internal/server/respond.go#handleError) |
| `unauthorized` | `401` | authentication required | 16 functions in 12 files, for example (src: backend/internal/middleware/auth.go#RequireScope) |
| `trusted_network_is_proxy` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `unavailable` | `404`, `503` | redelivery is not available | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) (src: backend/internal/server/handler_connect.go#connectUnavailable) |
| `unknown_field` | `400` | (composed at run time) | (src: backend/internal/server/respond.go#refuseJSON) |
| `unknown_filter_category` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `unknown_filter_group` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilter) |
| `unknown_filter_item` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) |
| `unknown_filter_type` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_credentials.go#Server.checkFilterTypesAndItems) |
| `unknown_setting` | `400` | (composed at run time) | (src: backend/internal/server/handler_admin_settings.go#Server.handleUpdateSettings) |
| `unsupported_grant_type` | `400` | only client_credentials is supported | (src: backend/internal/server/handler_oauth_token.go#Server.handleOAuthToken) |
| `unsupported_media_type` | `415` | send the request as application/x-www-form-urlencoded or application/json | (src: backend/internal/server/handler_oauth_token.go#readTokenRequest) (src: backend/internal/server/respond.go#readJSON) |
| `unsupported_type` | `415` | (composed at run time) | (src: backend/internal/server/handler_attachments.go#Server.storeUploadedAttachment) |
| `user_disabled` | `400` | that account is disabled; enable it before issuing it a key | (src: backend/internal/server/handler_admin_credentials.go#Server.handleCreateAPIKey) (src: backend/internal/server/handler_admin_credentials.go#keyCreateError) |
| `user_identity_required` | `403` | (composed at run time) | (src: backend/internal/server/doors.go#writeDoorError) (src: backend/internal/server/handler_tickets.go#Server.requireUserIdentity) |
| `webhook_disabled` | `409` | this webhook is disabled; enable it to redeliver | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_filter_excludes` | `409` | this webhook's ticket filter no longer admits that ticket; change the filter to redeliver | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_filter_unverifiable` | `409` | the ticket no longer exists, so the filter can't be checked | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_not_subscribed` | `409` | this webhook is no longer subscribed to that event; add it to the webhook's events to redeliver | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_paused` | `409` | this webhook is paused because its API key is no longer active; re-approve it to redeliver | (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |
| `webhook_secret_unreadable` | `409` | this webhook's signing secret cannot be read: set a new signing secret, or an empty one to send unsigned. On redelivery: this webhook's signing secret cannot be read; set a new signing secret to redeliver | (src: backend/internal/server/handler_admin_credentials.go#Server.handleUpdateWebhook) (src: backend/internal/server/handler_admin_webhook_history.go#Server.handleRedeliverWebhook) |

#### OAuth-shape codes

Written by `oauthError` on the OAuth router. Each description is quoted in full; `none` means the call passes an empty description, so no `error_description` member is sent.

| Code | Status | Example description | Where |
|---|---|---|---|
| `invalid_client` | `401` | unknown client | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `invalid_client_metadata` | `400` | send the registration as application/json | (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) |
| `invalid_grant` | `400` | the authorization grant is invalid, expired or already used (the constant `invalidGrantDesc`, for every refused grant) | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `invalid_redirect_uri` | `400` | this help desk only accepts apps that return to the places its administrator listed | (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) |
| `invalid_request` | `400`, `405` | token is required | 4 functions in 3 files, for example (src: backend/internal/server/oauth_revoke.go#Server.handleConnectionRevoke) |
| `invalid_scope` | `400` | the scope is not one this connection holds | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `invalid_target` | `400` | resource must be this help desk's MCP address | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |
| `not_found` | `404` | none | (src: backend/internal/server/oauth_server.go#oauthNotFound) |
| `server_error` | `500` | none | 6 functions in 5 files, for example (src: backend/internal/server/connections.go#oauthConnectionsFault) |
| `temporarily_unavailable` | `429` | too many requests; try again later | (src: backend/internal/server/connections.go#oauthAllow) (src: backend/internal/server/oauth_register.go#Server.handleOAuthRegister) |
| `unsupported_grant_type` | `400` | only authorization_code and refresh_token are supported here | (src: backend/internal/server/oauth_token.go#Server.handleConnectionToken) |

#### Consent-page and redirect codes

| Where it appears | Codes | Source |
|---|---|---|
| `/connect?error=<code>` (shown on the help desk's own page) | `unavailable`, `rate_limited`, `unknown_app`, `bad_redirect`, `invalid_request` | (src: backend/internal/domain/connection/service.go#PageUnavailable) |
| The app's redirect URI, carried by the person | `unsupported_response_type`, `invalid_request`, `invalid_scope`, `invalid_target`, `access_denied` | (src: backend/internal/domain/connection/service.go#Service.Authorize) |

`PUT /api/v1/tickets/{id}/requester` (#857) uses only the codes listed above: `400 bad_request` for a missing or doubled requester field, an ineligible account or a bad address, `403 forbidden` for a requester or a copy recipient, `404 not_found` for a ticket the caller cannot see, and `429 rate_limited` for a typed address past the hourly budget. No new code was added.

### MCP tools

A tool refusal is a sentence inside a `200` JSON-RPC result and carries no code. Only the MCP chain's HTTP refusals use envelope codes, and they are these: `bad_request` (an unreadable body, from `limitBody`), `request_too_large` (`writeTooLarge`), `forbidden` (`writeSessionRefused`, for an unknown or someone else's session id, and the `RequireRole` refusal), `too_many_streams` (`sseSessionIDs.serveStream`), `origin_not_allowed` (`originGuard.wrap`), `not_found` (`mcpEnabled` while MCP is off), `unauthorized` (`RequireRole`), `mfa_cleanup_required` (`CleanupOnlyGate`), `mfa_required` and `password_change_required` (`RequireMFA`), `rate_limited` (`ActorLimit`) and `internal_error` (the fault answers of rule 12). `session_required` is not written on the MCP chain. See [[mcp-server]]. (src: backend/internal/mcp/server.go#limitBody) (src: backend/internal/server/server.go#Server.ProtectMCP)

### UI

The app reads `error.code` and `error.message` from the envelope; see [[api-client-and-data]].

### Copies

The copy refusals of rule 16 are the answers of the copy rules in [[copy-recipients]]. Who may add or remove a copy is in [[capability-table]] and [[parity-matrix]].

## Configuration

None. No setting changes which code is written.

## Events and audit

Not applicable: a refusal raises no event and writes no audit entry.

## Security notes

- A code never says which of several secrets was wrong: `invalid_client` is written with one message for an unknown client and for a wrong secret (rule 7), and `invalid_grant` is one answer for every refused grant (edge case 5). A client whose service user is disabled has the same code with a different message, given only after the secret matched (rule 7).
- No `500` returns a store's error text (rule 13). The test-send route's `502 send_failed` returns the mailer's error text (`err.Error()`) to the administrator who asked for the test, and `409 template_broken` returns the template error's text the same way. (src: backend/internal/server/handler_admin_email_templates.go#Server.handleTestEmailTemplate)
- Every `500` writes a fixed message that carries no error text, except the door's incomplete-filing `500` (rule 13), which names the ticket.
- An invisible ticket answers the same `404 not_found` as a missing one; see [[errors-and-envelope]] rule 9.

## Tests that pin it

- `backend/internal/server/respond_test.go#TestHandleError_MapsSentinelsToStatus`: the domain error map, and the status of an unrecognised error.
- `backend/internal/server/respond_test.go#TestHandleError_AnUnknownCommitSaysTheChangeMayHaveBeenSaved`: `outcome_unknown` with a `500`, on the ticket create and the create door.
- `backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals`: the decoder's codes, including `unknown_field`.
- `backend/internal/server/oauth_token_test.go#TestToken_UnknownClientIsInvalidClient`: `invalid_client` for an unknown client, and the Basic challenge only with Basic.
- `backend/internal/server/no_plain_text_errors_test.go#TestNoPlainTextErrorWriters`: no plain-text error writers in the server and middleware packages outside a short allow-list.
- `backend/internal/server/oauth_token_test.go#TestCode_ReplayRevokesConnection`: one `invalid_grant` answer for a replay and an unknown code.
- `backend/internal/server/oauth_token_test.go#TestRefresh_GraceWindowRefusesWithoutRevoking`: the same `invalid_grant` answer for a refresh token inside its grace period and for one never issued.
- `backend/internal/middleware/credential_fault_test.go#TestAPIKeyAuth_ALookupFaultIs500`: a lookup fault in the key layer answers `500`.
- `backend/internal/middleware/credential_fault_test.go#TestBearerAuth_ALookupFaultIs500`: a lookup fault in the bearer layer answers `500`.
- `backend/internal/server/handler_oauth_token_test.go#TestOAuthToken_DisabledServiceUserRefusedAtIssuance`: the `switched off` message, and the secret checked first.
- `backend/internal/server/cc_reply_refusal_test.go#TestCopyBudget_TheRefusalCarriesWordsForMCP`: the copy reply budget's words over MCP.
- `backend/internal/server/error_shape_test.go#TestDecodeJSON_OversizeIs413`: `413 request_too_large` for an oversize JSON body.
- `backend/internal/server/openapi_spec_test.go#TestOpenAPISpec_JSONBodiesListTheDecodersRefusals`: the OpenAPI file lists the decoder's refusals on every JSON body.

No test holds the list of codes in this note to the code. The counts in rules 2 to 4 were taken at `075d1109ff3de6c45ec3cac99f62bed492af42ca` with a throw-away program and are not checked by any test, so a new code changes this note without a failing test.

## Rebuild checklist

- [x] C1 n/a: no table
- [x] C2 every code with status and the function that writes it (the two tables above)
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

None open.
