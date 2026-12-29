---
title: "Code map: frontend/src/api"
type: package
area: code-map
owner_area: frontend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - frontend/src/api/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [fe-api, frontend api client, axios client code map]
---
# Code map: frontend/src/api

`frontend/src/api`

## Responsibility

This folder holds the browser's typed calls to the REST API. It has 17 modules besides its tests (4,168 lines, counted by a script) and 19 test files. One axios instance, `api`, sends each request to `/api/v1` with the session cookie, and its interceptors handle the four things the server asks of a browser: a step-up re-authentication (`reauth_required`), a restricted session that may reach only the cleanup screen (`mfa_cleanup_required`), a session id that rotated under an in-flight request, and a session that has ended (401, which sends the person to `/login`). A second instance, `guestApi` in `guest.ts`, serves the guest routes under `/api/v1/guest`; it has no interceptors and sends the guest link's token in an `Authorization` header (src: frontend/src/api/client.ts#api) (src: frontend/src/api/guest.ts#guestApi). Every other module is a set of typed functions, one per route, that call one of the two instances and return the response data. The folder has no UI. Its module-level state is four `let` variables in `client.ts` that the interceptors read (`rotations`, `inFlight`, `idle`, `proofs`) (src: frontend/src/api/client.ts#rotations) (src: frontend/src/api/client.ts#inFlight) (src: frontend/src/api/client.ts#idle) (src: frontend/src/api/client.ts#proofs).

The folder is not the only door to the API. Two places outside it call the shared instance directly for `GET /groups` (operationId `listGroupsForAssignment`): the function `listGroupsShared` in `frontend/src/pages/TicketDetailPage.tsx` and the query in `frontend/src/lib/useFilterLookups.ts` (src: frontend/src/pages/TicketDetailPage.tsx#listGroupsShared) (src: frontend/src/lib/useFilterLookups.ts#useFilterLookups). The rest of this note covers `frontend/src/api` only. The client's rules from the page's side are in [[api-client-and-data]]; the copy-recipient calls are described with their feature in [[copy-recipients]].

See also [[webhook-message-layouts]] for the per-event message layouts of Slack, Teams and Discord webhooks; [[idempotency-key]] for the Idempotency-Key header on ticket create and reply; [[custom-field-rules]] for the staff-only, locked-once-resolved and required-to-resolve field rules.

## Imports

Measured by a search of the imports of every file in the folder, tests included for the forbidden list:

- Used: `axios`; the shared types in `./types`; `./seg` (path segments); `./client` (the instance, and from `passkeys.ts` the two counters); and these helpers from `frontend/src/lib`, through the `@/` alias: `noticeDismissal`, `reauth` and `returnTo` (imported by `client.ts`), and the type `TicketListParams` from `ticketSearch` (imported by `tickets.ts`). `admin.ts` also imports the type `Passkey` from `./passkeys`.
- Not used: React, the stores (`frontend/src/store`), the pages, the components, the router. No file in the folder, test or not, imports `react`, `@/store`, `@/pages` or `@/components`.
- `frontend/eslint.config.js` has no import-boundary rule (its bans are the #443 HTML bans), and no test checks the imports of this folder, so the list above holds because of the search, not because anything enforces it.
- The import is not one-way: `lib/ticketSearch.ts` imports types from `@/api/types` while `tickets.ts` imports a type from `lib/ticketSearch.ts` (type-only imports, which are erased at build).

## Key modules

Line counts are at the pinned commit. The "Functions" column counts `export function` and `export async function` declarations, counted by a script.

| Module | Lines | Functions | What it holds |
|---|---|---|---|
| `client.ts` | 274 | 7 | The `api` instance, the interceptors, the error helpers `extractErrorCode`, `extractError`, `apiRefusal` and `isRefusedProof`, the read-only counters `rotationCount` and `proofsAnswered`, and `redeemCCLink` (src: frontend/src/api/client.ts#api) (src: frontend/src/api/client.ts#extractErrorCode) (src: frontend/src/api/client.ts#apiRefusal) (src: frontend/src/api/client.ts#isRefusedProof) (src: frontend/src/api/client.ts#redeemCCLink). |
| `types.ts` | 1,260 | 0 | 103 exported `interface` and `type` declarations for the API's objects (tickets, users, settings, reports, connections, copy recipients and so on) and one exported constant, `AUDIT_VIAS`, the six doors the admin audit page's filter offers (src: frontend/src/api/types.ts#AUDIT_VIAS). It is not "types only". |
| `admin.ts` | 1,271 | 113 | The public site configuration (`SiteConfig`, `getSiteConfig`) and the administrator routes: users, groups (with the `active` flag, `archiveGroup`, `restoreGroup`, members and scopes), categories, types and items, statuses, SAML and OIDC, logo and site icon, settings, scopes, OAuth clients, API keys, tags, canned responses, webhooks and their deliveries, custom-field definitions and their assignments at each level, SLA policies, the post-upgrade counts, the security warnings (the `SecurityWarnings` interface also carries `oidc_issuer_http`, an enabled OIDC whose stored issuer is not https, and `oidc_redirect_url_differs`, a stored redirect URL that is not the one `BASE_URL` gives; both are rendered as text), the assignable-staff list (`GET /staff`), the admin audit view and email templates. Since 1.3.0 it also holds `clearSSOBinding` and `setDomainExemption` (the two administrator actions on a user's single sign-on), `getWebhookMessageFields` (what a webhook message layout may hold, #697), and the custom-field members `staff_only`, `locked_once_resolved` and, on an assignment, `required_to_resolve` (#603), all sent only when chosen. It declares the `SecurityWarnings` interface, whose `secrets_at_rest` field has the type `SecretsAtRest`: the key id this process started under, the count sealed at start, the locations that do not open, and the count of unreadable authenticator-app secrets (src: frontend/src/api/admin.ts#SecretsAtRest) (src: frontend/src/api/admin.ts#SiteConfig). |
| `tickets.ts` | 415 | 44 | Ticket routes: list, search, create (with an optional Idempotency-Key, the private helper `keyed`), get, update, resolve, reopen, close, follow-up, replies (`addReply` also takes the key), status history, followers, copy recipients, audit, links (including resolve-as-duplicate), tags, attachments (including the reputation re-check), custom fields and canned responses, the requester lookup, and the public catalogue reads (src: frontend/src/api/tickets.ts#listTickets) (src: frontend/src/api/tickets.ts#resolveTicket) (src: frontend/src/api/tickets.ts#listTicketCCs). |
| `auth.ts` | 180 | 16 | Sign-in, sign-out, MFA verify, authenticator-app enrolment (with the two factor-change boxes), `getMe`, password change, signup, email verification, password reset, the identity-provider list, re-authentication with a password, and `confirmSAMLRelink`, which links the single sign-on identity a SAML sign-in parked in the session once the administrator has signed in locally (src: frontend/src/api/auth.ts#confirmSAMLRelink) (src: frontend/src/api/auth.ts#login) (src: frontend/src/api/auth.ts#reauthWithPassword). |
| `passkeys.ts` | 270 | 10 | The WebAuthn browser calls: list, register (prepare, freshness check, add with the apps box), remove (with the two boxes) and sign in with a passkey; and the base64url helpers between the server's JSON and the browser's `ArrayBuffer`s (src: frontend/src/api/passkeys.ts#prepareRegistration) (src: frontend/src/api/passkeys.ts#registrationUsable) (src: frontend/src/api/passkeys.ts#signInWithPasskey). |
| `endUnverified.ts` | 16 | 1 | The cleanup screen's end: `endUnverifiedSessions` posts `/me/sessions/end-unverified`, with `disconnect_apps` only when the apps box is ticked (src: frontend/src/api/endUnverified.ts#endUnverifiedSessions). |
| `connections.ts` | 123 | 12 | MCP connections: the three consent calls, the person's own connections, and the administrator's lists and disconnects (src: frontend/src/api/connections.ts#approveConsent) (src: frontend/src/api/connections.ts#listAllConnections). |
| `guest.ts` | 177 | 9 | The guest routes: the ticket, replies, uploads, the form's field list, ticket creation, follow-up, resend link, and the copy list and "Remove me" (src: frontend/src/api/guest.ts#getGuestTicket) (src: frontend/src/api/guest.ts#listGuestCCs). |
| `setup.ts` | 49 | 2 | First-run status and the first administrator (src: frontend/src/api/setup.ts#setupAdmin). |
| `apikeys.ts` | 30 | 4 | A person's own API keys and the scopes their role may put on one (src: frontend/src/api/apikeys.ts#createMyAPIKey). |
| `reports.ts`, `dashboard.ts` | 24, 9 | 1, 1 | The KPI report and the dashboard data (src: frontend/src/api/reports.ts#getKpi) (src: frontend/src/api/dashboard.ts#getDashboard). |
| `preferences.ts`, `sessions.ts`, `settingsPolicy.ts` | 17, 18, 22 | 2, 1, 1 | Email and appearance preferences; sign out of every session; the settings policy the page reads (src: frontend/src/api/preferences.ts#updateAppearance) (src: frontend/src/api/sessions.ts#revokeAllSessions) (src: frontend/src/api/settingsPolicy.ts#getSettingsPolicy). |
| `seg.ts` | 13 | 1 | A path-segment helper for the variables written into URLs (src: frontend/src/api/seg.ts#seg). |

That is 225 exported functions in all. By a word search of the non-test source, six of them are called from nowhere except their own file: `archiveGroup`, `restoreGroup`, `listGroupScopes` and `listAssignments` in `admin.ts` (the Groups page archives with `updateGroup(id, { active })` instead), and `b64urlToBytes` and `bytesToB64url` in `passkeys.ts`, which the tests also call (src: frontend/src/api/admin.ts#archiveGroup) (src: frontend/src/api/admin.ts#restoreGroup) (src: frontend/src/api/admin.ts#listGroupScopes) (src: frontend/src/api/admin.ts#listAssignments) (src: frontend/src/pages/admin/GroupsPage.tsx#GroupsPage).

## Routes each function calls

Each row gives the request a function sends and the OpenAPI `operationId` of the route (src: docs/api/openapi.yaml#listTickets). Paths are relative to `/api/v1`, except the guest module, whose paths are relative to `/api/v1/guest`. A function that sends no request is left out: `ccFieldIndex`, `duplicateResolutionNotes` and `attachmentDownloadUrl` in `tickets.ts`, which builds a download address and sends nothing, and the pure helpers in `client.ts`, `passkeys.ts` and `admin.ts` (`emailTemplateProblems`). Query parameters and flags appear only where the function sends them conditionally. The request bodies are the interfaces in the source; `types.ts` is not compared here with `docs/api/openapi.yaml` field by field.

`client.ts` sends one request: `redeemCCLink` posts `/me/cc-link` with `{ token }` and answers `{ ticket_id }` (operationId `meCCLink`) (src: frontend/src/api/client.ts#redeemCCLink) (test: frontend/src/api/client-cc-link.test.ts#"posts the token to /me/cc-link and returns the ticket it opens").

### tickets.ts

| Function | Request | operationId |
|---|---|---|
| `lookupRequesters` | `GET /users/lookup` | lookupUsers |
| `lookupRequesterById` | `GET /users/lookup` | lookupUsers |
| `listTickets` | `GET /tickets` | listTickets |
| `searchTickets` | `GET /tickets`, repeated keys | listTickets |
| `createTicket` | `POST /tickets`; an `Idempotency-Key` header when a key is given | createTicket |
| `getTicket` | `GET /tickets/{id}` | getTicket |
| `updateTicket` | `PATCH /tickets/{id}` | updateTicket |
| `resolveTicket` | `POST /tickets/{id}/resolve` | resolveTicket |
| `reopenTicket` | `POST /tickets/{id}/reopen` | reopenTicket |
| `createFollowUp` | `POST /tickets/{id}/follow-up` | createFollowUp |
| `closeTicket` | `POST /tickets/{id}/close` | closeTicket |
| `listReplies` | `GET /tickets/{ticketId}/replies` | listReplies |
| `listStatusHistory` | `GET /tickets/{ticketId}/history` | listStatusHistory |
| `listTicketFollowers` | `GET /tickets/{ticketId}/followers` | listTicketFollowers |
| `followTicket` | `PUT /tickets/{ticketId}/follow` | followTicket |
| `addTicketFollower` | `PUT /tickets/{ticketId}/followers/{userId}` | addTicketFollower |
| `removeTicketFollower` | `DELETE /tickets/{ticketId}/followers/{userId}` | removeTicketFollower |
| `unfollowTicket` | `DELETE /tickets/{ticketId}/follow` | unfollowTicket |
| `listTicketCCs` | `GET /tickets/{ticketId}/ccs` | listTicketCCs |
| `addTicketCCs` | `POST /tickets/{ticketId}/ccs` | addTicketCCs |
| `removeTicketCC` | `DELETE /tickets/{ticketId}/ccs/{ccId}` | removeTicketCC |
| `listTicketAudit` | `GET /tickets/{ticketId}/audit` | listTicketAudit |
| `addReply` | `POST /tickets/{ticketId}/replies`; an `Idempotency-Key` header when a key is given | addReply |
| `listLinks` | `GET /tickets/{ticketId}/links` | listLinks |
| `addLink` | `POST /tickets/{ticketId}/links` | addLink |
| `removeLink` | `DELETE /tickets/{ticketId}/links/{targetId}/{linkType}` | removeLink |
| `addDuplicateLinkAndResolve` | `POST /tickets/{ticketId}/links` with `resolve_as_duplicate` | addLink |
| `searchTags` | `GET /tags` | listActiveTags |
| `listTicketTags` | `GET /tickets/{ticketId}/tags` | listTicketTags |
| `addTicketTag` | `POST /tickets/{ticketId}/tags` | addTicketTag |
| `removeTicketTag` | `DELETE /tickets/{ticketId}/tags/{tagId}` | removeTicketTag |
| `listPublicCategories` | `GET /categories` | listPublicCategories |
| `listPublicTypes` | `GET /categories/{categoryId}/types` | listPublicTypes |
| `listPublicItems` | `GET /categories/{categoryId}/types/{typeId}/items` | listPublicItems |
| `listAttachments` | `GET /tickets/{ticketId}/attachments` | listAttachments |
| `uploadAttachment` | `POST /tickets/{ticketId}/attachments` | uploadAttachment |
| `recheckAttachmentReputation` | `POST /tickets/{ticketId}/attachments/{attachmentId}/reputation`, `?provider=` when given | recheckAttachmentReputation |
| `resolveFieldsForCTI` | `GET /tickets/fields` | resolveFieldsForCTI |
| `listTicketCustomFields` | `GET /tickets/{ticketId}/custom-fields` | listTicketCustomFields |
| `putTicketCustomFields` | `PUT /tickets/{ticketId}/custom-fields` | putTicketCustomFields |
| `listTicketCannedResponses` | `GET /tickets/{ticketId}/canned-responses` | listTicketCannedResponses |

### auth.ts, passkeys.ts, endUnverified.ts, sessions.ts and setup.ts

| Function | Request | operationId |
|---|---|---|
| `login` | `POST /auth/local/login` | localLogin |
| `logout` | `POST /auth/local/logout` | logout |
| `verifyMFA` | `POST /auth/local/mfa/verify` | mfaVerify |
| `getMe` | `GET /me` | getMe |
| `changePassword` | `PATCH /me/password` | changePassword |
| `enrollMFAStart` | `POST /me/mfa/enroll` | mfaEnrollStart |
| `enrollMFAConfirm` | `POST /me/mfa/enroll/confirm` | mfaEnrollConfirm |
| `getSignupStatus` | `GET /auth/signup/status` | signupStatus |
| `signup` | `POST /auth/signup` | signup |
| `lookupVerification` | `GET /auth/verify-email` | lookupVerification |
| `verifyEmail` | `POST /auth/verify-email` | verifyEmail |
| `requestPasswordReset` | `POST /auth/forgot-password` | forgotPassword |
| `resetPassword` | `POST /auth/reset-password` | resetPassword |
| `getAuthProviders` | `GET /auth/providers` | authProviders |
| `reauthWithPassword` | `POST /me/reauth` | reauthenticate |
| `confirmSAMLRelink` | `POST /auth/saml/relink` | samlRelink |
| `listPasskeys` | `GET /me/passkeys` | listPasskeys |
| `prepareRegistration` | `POST /me/passkeys/register/start` | passkeyRegisterStart |
| `addPasskey` | `POST /me/passkeys/register/finish?name=...`, `&disconnect_apps=true` when ticked | passkeyRegisterFinish |
| `removePasskey` | `DELETE /me/passkeys/{id}`, `?disconnect_other_sessions=true` and `&disconnect_apps=true` when ticked | deletePasskey |
| `signInWithPasskey` | `POST /auth/local/passkey/start`, then `POST /auth/local/passkey/finish` | passkeyLoginStart, passkeyLoginFinish |
| `endUnverifiedSessions` | `POST /me/sessions/end-unverified` | endUnverifiedSessions |
| `revokeAllSessions` | `POST /me/sessions/revoke` | revokeMySessions |
| `getSetupStatus` | `GET /setup/status` | setupStatus |
| `setupAdmin` | `POST /setup` | setup |

### connections.ts

| Function | Request | operationId |
|---|---|---|
| `requestConsent` | `POST /connect/request` | connectRequest |
| `approveConsent` | `POST /connect/approve` | connectApprove |
| `denyConsent` | `POST /connect/deny` | connectDeny |
| `listMyConnections` | `GET /me/connections` | listMyConnections |
| `disconnectMyConnection` | `DELETE /me/connections/{grant}` | deleteMyConnection |
| `disconnectMyConnections` | `DELETE /me/connections` | deleteMyConnections |
| `listUserConnections` | `GET /admin/users/{userId}/connections` | adminListUserConnections |
| `disconnectUserConnection` | `DELETE /admin/users/{person}/connections/{grant}` | adminDeleteUserConnection |
| `disconnectUserConnections` | `DELETE /admin/users/{person}/connections` | adminDeleteUserConnections |
| `listAllConnections` | `GET /admin/connections`, with `X-Total-Count` | adminListConnections |
| `disconnectAppEverywhere` | `DELETE /admin/connections?client={id}` | adminDeleteConnections |
| `disconnectAllConnections` | `DELETE /admin/connections`, no `client` | adminDeleteConnections |

### guest.ts (relative to `/api/v1/guest`)

| Function | Request | operationId |
|---|---|---|
| `getGuestTicket` | `GET /ticket` | guestGetTicket |
| `addGuestReply` | `POST /replies` | guestAddReply |
| `uploadGuestAttachment` | `POST /attachments` | guestUploadAttachment |
| `listGuestFields` | `GET /fields` | guestListFields |
| `createGuestTicket` | `POST /tickets` | guestCreateTicket |
| `createGuestFollowUp` | `POST /follow-up` | guestFollowUp |
| `resendGuestLink` | `POST /resend` | guestResend |
| `listGuestCCs` | `GET /ccs` | guestListCCs |
| `removeGuestCC` | `DELETE /ccs/{ccId}` | guestRemoveCC |

### apikeys.ts, reports.ts, dashboard.ts, preferences.ts and settingsPolicy.ts

| Function | Request | operationId |
|---|---|---|
| `listMyAPIKeys` | `GET /me/api-keys` | listMyAPIKeys |
| `listMyAPIKeyScopes` | `GET /me/api-keys/scopes` | listMyAPIKeyScopes |
| `createMyAPIKey` | `POST /me/api-keys` | createMyAPIKey |
| `deleteMyAPIKey` | `DELETE /me/api-keys/{id}` | deleteMyAPIKey |
| `getKpi` | `GET /reports/kpi` | getKpiReport |
| `getDashboard` | `GET /dashboard` | getDashboard |
| `updateEmailPreferences` | `PATCH /me/email-preferences` | updateEmailPreferences |
| `updateAppearance` | `PATCH /me/appearance` | updateAppearance |
| `getSettingsPolicy` | `GET /admin/settings/policy` | getSettingsPolicy |

### admin.ts

| Function | Request | operationId |
|---|---|---|
| `getSiteConfig` | `GET /site` | getSiteConfig |
| `listUsers` | `GET /admin/users` | listUsers |
| `listUsersPage` | `GET /admin/users`, with `X-Total-Count` | listUsers |
| `listAllUsers` | `GET /admin/users`, page after page | listUsers |
| `getUser` | `GET /admin/users/{id}` | getUser |
| `createUser` | `POST /admin/users` | createUser |
| `updateUser` | `PATCH /admin/users/{id}` | updateUser |
| `adminResetPassword` | `POST /admin/users/{id}/password` | adminResetPassword |
| `listUserPasskeys` | `GET /admin/users/{id}/passkeys` | adminListPasskeys |
| `removeUserPasskey` | `DELETE /admin/users/{id}/passkeys/{credId}` | adminDeletePasskey |
| `clearSSOBinding` | `DELETE /admin/users/{id}/sso-binding` | adminClearSSOBinding |
| `setDomainExemption` | `PUT /admin/users/{id}/domain-exemption` with `{ exempt }`; resolves to the server's `warning` (200) or undefined (204) | adminSetDomainExemption |
| `deleteUser` | `DELETE /admin/users/{id}` | deleteUser |
| `listGroups` | `GET /admin/groups` | listGroups |
| `createGroup` | `POST /admin/groups` | createGroup |
| `updateGroup` | `PATCH /admin/groups/{id}` | updateGroup |
| `archiveGroup` | `PATCH /admin/groups/{id}` with `{ active: false }` (calls `updateGroup`) | updateGroup |
| `restoreGroup` | `PATCH /admin/groups/{id}` with `{ active: true }` (calls `updateGroup`) | updateGroup |
| `deleteGroup` | `DELETE /admin/groups/{id}` | deleteGroup |
| `listGroupMembers` | `GET /admin/groups/{groupId}/members` | listGroupMembers |
| `addGroupMember` | `POST /admin/groups/{groupId}/members` | addGroupMember |
| `removeGroupMember` | `DELETE /admin/groups/{groupId}/members/{userId}` | removeGroupMember |
| `listGroupScopes` | `GET /admin/groups/{groupId}/scopes` | listGroupScopes |
| `addGroupScope` | `POST /admin/groups/{groupId}/scopes` | addGroupScope |
| `removeGroupScope` | `DELETE /admin/groups/{groupId}/scopes` | removeGroupScope |
| `listCategories` | `GET /admin/categories` | listCategories |
| `createCategory` | `POST /admin/categories` | createCategory |
| `updateCategory` | `PATCH /admin/categories/{id}` | updateCategory |
| `deleteCategory` | `DELETE /admin/categories/{id}` | deleteCategory |
| `listTypes` | `GET /admin/categories/{categoryId}/types` | listTypes |
| `createType` | `POST /admin/categories/{categoryId}/types` | createType |
| `updateType` | `PATCH /admin/categories/{categoryId}/types/{typeId}` | updateType |
| `deleteType` | `DELETE /admin/categories/{categoryId}/types/{typeId}` | deleteType |
| `listItems` | `GET /admin/categories/{categoryId}/types/{typeId}/items` | listItems |
| `createItem` | `POST /admin/categories/{categoryId}/types/{typeId}/items` | createItem |
| `updateItem` | `PATCH /admin/categories/{categoryId}/types/{typeId}/items/{itemId}` | updateItem |
| `deleteItem` | `DELETE /admin/categories/{categoryId}/types/{typeId}/items/{itemId}` | deleteItem |
| `listStatuses` | `GET /statuses` | listStatuses |
| `createStatus` | `POST /admin/statuses` | createStatus |
| `updateStatus` | `PATCH /admin/statuses/{id}` | updateStatus |
| `deleteStatus` | `DELETE /admin/statuses/{id}` | deleteStatus |
| `getSAMLConfig` | `GET /admin/saml` | getSAMLConfig |
| `saveSAMLConfig` | `PUT /admin/saml` | saveSAMLConfig |
| `getOIDCConfig` | `GET /admin/oidc` | getOIDCConfig |
| `saveOIDCConfig` | `PUT /admin/oidc` | saveOIDCConfig |
| `uploadLogo` | `POST /admin/settings/logo` | uploadLogo |
| `deleteLogo` | `DELETE /admin/settings/logo` | deleteLogo |
| `getSiteIcon` | `GET /admin/settings/icon` | getSiteIcon |
| `uploadSiteIcon` | `POST /admin/settings/icon` | uploadSiteIcon |
| `setSiteIconBackground` | `PATCH /admin/settings/icon` | updateSiteIcon |
| `deleteSiteIcon` | `DELETE /admin/settings/icon` | deleteSiteIcon |
| `getSettings` | `GET /admin/settings` | getSettings |
| `updateSettings` | `PATCH /admin/settings` | updateSettings |
| `listScopes` | `GET /admin/scopes`, `?role=` when given | listScopes |
| `listOAuthClients` | `GET /admin/oauth-clients` | listOAuthClients |
| `createOAuthClient` | `POST /admin/oauth-clients` | createOAuthClient |
| `rotateOAuthClientSecret` | `POST /admin/oauth-clients/{id}/rotate-secret` | rotateOAuthClientSecret |
| `deleteOAuthClient` | `DELETE /admin/oauth-clients/{id}` | deleteOAuthClient |
| `listAPIKeys` | `GET /admin/api-keys` | listAPIKeys |
| `createAPIKey` | `POST /admin/api-keys` | createAPIKey |
| `deleteAPIKey` | `DELETE /admin/api-keys/{id}` | deleteAPIKey |
| `listAllTags` | `GET /admin/tags` | adminListTags |
| `createTag` | `POST /admin/tags` | adminCreateTag |
| `deleteTag` | `DELETE /admin/tags/{id}` | adminDeleteTag |
| `restoreTag` | `POST /admin/tags/{id}/restore` | adminRestoreTag |
| `listCannedResponses` | `GET /admin/canned-responses` | adminListCannedResponses |
| `createCannedResponse` | `POST /admin/canned-responses` | adminCreateCannedResponse |
| `updateCannedResponse` | `PATCH /admin/canned-responses/{id}` | adminUpdateCannedResponse |
| `deleteCannedResponse` | `DELETE /admin/canned-responses/{id}` | adminDeleteCannedResponse |
| `listWebhooks` | `GET /admin/webhooks` | listWebhooks |
| `getWebhookMessageFields` | `GET /admin/webhooks/message-fields` | listWebhookMessageFields |
| `createWebhook` | `POST /admin/webhooks` | createWebhook |
| `updateWebhook` | `PATCH /admin/webhooks/{id}` | updateWebhook |
| `reapproveWebhook` | `POST /admin/webhooks/{id}/reapprove` | reapproveWebhook |
| `deleteWebhook` | `DELETE /admin/webhooks/{id}` | deleteWebhook |
| `listWebhookDeliveries` | `GET /admin/webhooks/{id}/deliveries` | listWebhookDeliveries |
| `redeliverWebhook` | `POST /admin/webhooks/{id}/deliveries/{deliveryId}/redeliver` | redeliverWebhook |
| `listFieldDefs` | `GET /admin/custom-fields` | listFieldDefs |
| `createFieldDef` | `POST /admin/custom-fields` | createFieldDef |
| `updateFieldDef` | `PATCH /admin/custom-fields/{id}` | updateFieldDef |
| `listFieldPlacements` | `GET /admin/custom-fields/{id}/assignments` | listFieldDefPlacements |
| `getFieldUsage` | `GET /admin/custom-fields/{id}/usage` | getFieldDefUsage |
| `reorderFieldDefs` | `PUT /admin/custom-fields/order` | reorderFieldDefs |
| `listAssignments` | `GET /admin/categories/{id}/fields` for a category; `GET /admin/categories/_/types/{id}/fields` for a type; `GET /admin/categories/_/types/_/items/{id}/fields` for an item | listCategoryFieldAssignments, listTypeFieldAssignments, listItemFieldAssignments |
| `listCategoryAssignments` | `GET /admin/categories/{categoryId}/fields` | listCategoryFieldAssignments |
| `listTypeAssignments` | `GET /admin/categories/{categoryId}/types/{typeId}/fields` | listTypeFieldAssignments |
| `listItemAssignments` | `GET /admin/categories/{categoryId}/types/{typeId}/items/{itemId}/fields` | listItemFieldAssignments |
| `createCategoryAssignment` | `POST /admin/categories/{categoryId}/fields` | createCategoryFieldAssignment |
| `createTypeAssignment` | `POST /admin/categories/{categoryId}/types/{typeId}/fields` | createTypeFieldAssignment |
| `createItemAssignment` | `POST /admin/categories/{categoryId}/types/{typeId}/items/{itemId}/fields` | createItemFieldAssignment |
| `updateCategoryAssignment` | `PATCH /admin/categories/{categoryId}/fields/{assignmentId}` | updateCategoryFieldAssignment |
| `updateTypeAssignment` | `PATCH /admin/categories/{categoryId}/types/{typeId}/fields/{assignmentId}` | updateTypeFieldAssignment |
| `updateItemAssignment` | `PATCH /admin/categories/{categoryId}/types/{typeId}/items/{itemId}/fields/{assignmentId}` | updateItemFieldAssignment |
| `deleteCategoryAssignment` | `DELETE /admin/categories/{categoryId}/fields/{assignmentId}` | deleteCategoryFieldAssignment |
| `deleteTypeAssignment` | `DELETE /admin/categories/{categoryId}/types/{typeId}/fields/{assignmentId}` | deleteTypeFieldAssignment |
| `deleteItemAssignment` | `DELETE /admin/categories/{categoryId}/types/{typeId}/items/{itemId}/fields/{assignmentId}` | deleteItemFieldAssignment |
| `listGroupsForCategory` | `GET /admin/categories/{categoryId}/groups` | listGroupsForCategory |
| `listGroupsForType` | `GET /admin/categories/{categoryId}/types/{typeId}/groups` | listGroupsForType |
| `listSLAPolicies` | `GET /admin/sla/policies` | listSLAPolicies |
| `createSLAPolicy` | `POST /admin/sla/policies` | createSLAPolicy |
| `updateSLAPolicy` | `PATCH /admin/sla/policies/{id}` | updateSLAPolicy |
| `deleteSLAPolicy` | `DELETE /admin/sla/policies/{id}` | deleteSLAPolicy |
| `getPostUpgrade` | `GET /admin/post-upgrade` | getPostUpgrade |
| `getSecurityWarnings` | `GET /admin/security-warnings` | getSecurityWarnings |
| `listAssignableStaff` | `GET /staff` | listAssignableStaff |
| `listAdminAudit` | `GET /admin/audit` | listAdminAudit |
| `listEmailTemplates` | `GET /admin/email-templates` | listEmailTemplates |
| `getEmailTemplate` | `GET /admin/email-templates/{name}` | getEmailTemplate |
| `saveEmailTemplate` | `PUT /admin/email-templates/{name}` | saveEmailTemplate |
| `revertEmailTemplate` | `DELETE /admin/email-templates/{name}` | revertEmailTemplate |
| `previewEmailTemplate` | `POST /admin/email-templates/{name}/preview` | previewEmailTemplate |
| `testEmailTemplate` | `POST /admin/email-templates/{name}/test` | testEmailTemplate |
| `resendFailedEmail` | `POST /admin/email/resend-failed` | resendFailedEmail |

## The interceptors, in the order they run

`client.ts` has four pieces of state: `rotations`, a count of session-rotating calls that have settled; `inFlight`, a count of rotating calls still on their way; `idle`, the list of waiters released when `inFlight` returns to zero; and `proofs`, a count of "Confirm it's you" answers that were followed by a resend (src: frontend/src/api/client.ts#rotations) (src: frontend/src/api/client.ts#inFlight) (src: frontend/src/api/client.ts#idle) (src: frontend/src/api/client.ts#proofs). Each request also carries five private fields on its config: `_reauthRetried`, `_sessionRetried`, `_lateResent`, `_proofsAtSend` and `_rotates` (src: frontend/src/api/client.ts#api).

1. **Request.** The interceptor stores the current `rotations` on the request as `_proofsAtSend` (the name says proofs; the value is the rotation count), sets `_rotates` when the request is a rotating one, and adds one to `inFlight` for it (src: frontend/src/api/client.ts#rotatesSession). A request is rotating when its pathname, with the query and fragment cut off, is exactly one of nine: `/me/reauth`, `/auth/local/mfa/verify`, `/auth/local/passkey/start`, `/auth/local/passkey/finish`, `/me/password` (only for `PATCH`), `/me/mfa/enroll`, `/me/mfa/enroll/confirm`, `/me/passkeys/register/start` and `/me/passkeys/register/finish`. A `DELETE` on `/me/passkeys/{id}` is rotating too, matched by a pattern, because a removal can move the session epoch (src: frontend/src/api/client.ts#ROTATING_PATHS) (src: frontend/src/api/client.ts#PASSKEY_DELETE) (src: frontend/src/api/client.ts#pathOf) (test: frontend/src/api/client.reauth.test.ts#"counts %s %s as a rotation").
2. **Response, success.** A rotating call is counted as settled: `_rotates` is cleared, `rotations` rises by one, `inFlight` falls by one, and when `inFlight` reaches zero every waiter is released (src: frontend/src/api/client.ts#settleRotation) (test: frontend/src/api/client.reauth.test.ts#"rises once per settled rotating call, success or refusal, and not for other calls").
3. **Response, error: settle first.** The error handler first records whether the failed call was itself a rotating one, then settles it in the same way, whatever the status was (src: frontend/src/api/client.ts#settleRotation) (test: frontend/src/api/client.reauth.test.ts#"counts %s %s as a rotation when it is refused too").
4. **403 `reauth_required`.** It applies to a request that is not a proof call (`/me/reauth`, `/auth/local/mfa/verify`, `/auth/local/passkey/finish`) and has not been asked once already (`_reauthRetried`). If `_lateResent` is unset and `_proofsAtSend` differs from `rotations` (any rotating call has settled since the request was sent, a proof or not), the request is sent again at once with no dialog, once. Otherwise `reauth.request()` opens the shared dialog; if the person proves who they are, `proofs` rises by one, `_reauthRetried` is set and the request is sent again, and if they cancel, the original error is rejected. All of these return, so a 403 `reauth_required` never reaches the later branches (src: frontend/src/api/client.ts#api) (src: frontend/src/api/client.ts#PROOF_PATHS) (src: frontend/src/api/client.ts#isProofCall) (src: frontend/src/lib/reauth.ts#reauth).
5. **403 `mfa_cleanup_required`.** A restricted session (S1) may reach only the cleanup screen. Unless the browser's path already starts with `/mfa-cleanup`, the handler remembers the current path and query with `rememberReturnTo` and sets the location to `/mfa-cleanup`. It then rejects the error. Every other 403 is left to its caller (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/returnTo.ts#rememberReturnTo).
6. **401, sent again once.** A 401 is sent again once, after waiting for `rotationsSettled()`, when all of these hold: its code is not a refused proof (`invalid_mfa_code` or `assertion_refused`); `_sessionRetried` is unset; the failed call was not itself a rotating call; its path is not `/auth/local/login`; and either `rotations` differs from `_proofsAtSend` or `inFlight` is above zero (src: frontend/src/api/client.ts#rotationsSettled) (src: frontend/src/api/client.ts#NO_SESSION_RETRY) (src: frontend/src/api/client.ts#REFUSED_PROOF).
7. **401, the session is over.** Any other 401 that is not a refused proof clears the dismissed notices (`clearDismissedNotices`), and then, unless the browser's path starts with `/login`, remembers the current path and query with `rememberReturnTo` and sets the location to `/login`, or to `/login?error=passkey_suspect` when the error code is `passkey_suspect` (src: frontend/src/api/client.ts#api) (src: frontend/src/lib/noticeDismissal.ts#clearDismissedNotices) (src: frontend/src/lib/returnTo.ts#rememberReturnTo).
8. **Everything else** is rejected with the same error, so a caller still sees the failure (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.test.ts#"re-rejects so callers still see the failure").

```mermaid
flowchart TD
  A["Error response"] --> B["Settle the call if it was rotating"]
  B --> C{"403 reauth_required, not a proof call, not asked once already?"}
  C -- yes --> D{"A rotating call settled since send, and no late resend yet?"}
  D -- yes --> E["Send again once, no dialog"]
  D -- no --> F["reauth.request opens the shared dialog"]
  F -- proved --> G["proofs + 1, send again once"]
  F -- cancelled --> H["Reject the original error"]
  C -- no --> I{"403 mfa_cleanup_required?"}
  I -- yes --> J["Remember path, go to /mfa-cleanup unless already there, reject"]
  I -- no --> K{"401, not a refused proof, and a rotation explains it?"}
  K -- yes --> L["Wait for rotations to settle, send again once"]
  K -- no --> M{"401 and not a refused proof?"}
  M -- yes --> N["Clear notices; unless on /login remember path and go to /login"]
  M -- no --> O["Reject the error"]
  N --> O
```

The response error handler's branches in the order the code takes them; "a rotation explains it" abbreviates the five conditions of step 6. (src: frontend/src/api/client.ts#api)

The error helpers never read the human message to decide a branch. `extractErrorCode` returns the `error.code` field, or an empty string. `extractError` returns the server's message, else the axios message, else `String(err)` for something that is not an axios error. `apiRefusal` returns the status and the server's message, both missing for a failure with no API error body, such as a 503 from a proxy. The comment on `extractErrorCode` says the verify-email page once compared the message and so could never show "link expired" (src: frontend/src/api/client.ts#extractErrorCode) (src: frontend/src/api/client.ts#extractError) (src: frontend/src/api/client.ts#apiRefusal) (test: frontend/src/api/client.test.ts#"prefers the server message from the error envelope") (test: frontend/src/api/client.test.ts#"falls back to the axios message when the body has no envelope") (test: frontend/src/api/client.test.ts#"stringifies a non-axios error rather than throwing").

## Rules

1. The shared instance has base URL `/api/v1`, sends credentials with each request (`withCredentials: true`) and defaults `Content-Type` to `application/json`. The cited test pins the base URL and the credentials flag; no test pins the header. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.test.ts#"is configured for the versioned API and sends cookies")
2. The guest instance has base URL `/api/v1/guest` and is built with `axios.create` and no options beyond the base URL, so it does not set `withCredentials` and has no interceptors; a guest is never redirected to `/login` by it. Every guest call that needs the link passes the token as `Authorization: Guest <token>` and never in a URL. The tests pin the header and the path; they replace `axios.create`, so no test pins the missing credentials flag or the missing interceptors. (src: frontend/src/api/guest.ts#guestApi) (src: frontend/src/api/guest.ts#auth) (test: frontend/src/api/guest.test.ts#"sends it as an Authorization header under the Guest scheme") (test: frontend/src/api/guest.test.ts#"does the same when replying")
3. Every variable written into a request path goes through `seg`, which throws for `''`, `.` and `..` and otherwise returns `encodeURIComponent(v)`; the dot segments are refused because a browser resolves them as directory moves. A test reads the source text of every module in the folder and fails for a template literal that starts with `/` and puts a variable into its path without `seg(...)`; query values are not covered by it. (src: frontend/src/api/seg.ts#seg) (test: frontend/src/api/pathSegments.test.ts#"encodes what would otherwise leave its segment") (test: frontend/src/api/pathSegments.test.ts#"a helper refuses a dot segment before any request: %s") (test: frontend/src/api/pathSegments.test.ts#"every API helper routes path values through seg")
4. A secret does not travel in a path. The consent handle goes in the JSON body of the three consent calls. (src: frontend/src/api/connections.ts#requestConsent) (test: frontend/src/api/pathSegments.test.ts#"the consent handle never travels in a path")
5. Where one empty value would widen a request, the function refuses before sending. `connections.ts` checks a row id against a UUID pattern (`rowId`) for `disconnectMyConnection`, `disconnectUserConnection`, `disconnectUserConnections`, `disconnectAppEverywhere` and the `client` filter of `listAllConnections`, and throws for anything else, before any request exists. `disconnectAppEverywhere` cannot be called without an id; `disconnectAllConnections` is the call that sends none. On the server side, `clientQuery` reads an absent `client` as no app and answers 400 `bad_request` for an empty, repeated or non-id value. (src: backend/internal/server/handler_admin_connections.go#clientQuery) (src: frontend/src/api/connections.ts#rowId) (src: frontend/src/api/connections.ts#UUID) (src: frontend/src/api/connections.ts#disconnectAppEverywhere) (src: frontend/src/api/connections.ts#disconnectAllConnections) (test: frontend/src/api/connections.test.ts#"refuses %s before any request is made") (test: frontend/src/api/connections.test.ts#"sends no client at all") (test: frontend/src/api/connections.test.ts#"narrows to one app only with a real id")
6. Text the Markdown editor produced is sent with `format: 'markdown'`: `createTicket`, `addReply`, `addGuestReply` and `createGuestTicket` add it to the body. (src: frontend/src/api/tickets.ts#createTicket) (src: frontend/src/api/tickets.ts#addReply) (src: frontend/src/api/guest.ts#addGuestReply) (src: frontend/src/api/guest.ts#createGuestTicket) (test: frontend/src/api/guest.test.ts#"posts to the guest endpoint, not the authenticated one")
7. A repeated filter is sent as a repeated key (`status_id=a&status_id=b`), not as `status_id[]=a`, by `searchTickets` and `getKpi` (`paramsSerializer: { indexes: null }`). `listTickets` does not set it and keeps axios's default for arrays. (src: frontend/src/api/tickets.ts#searchTickets) (src: frontend/src/api/reports.ts#getKpi) (test: frontend/src/api/tickets.search.test.ts#"writes a repeated filter as a repeated key, not status_id[]=") (test: frontend/src/api/reports.test.ts#"sends $name as the query and returns the body")
7a. `listAdminAudit` sends `exclude_action` as a repeated key in the same way (`exclude_action=a&exclude_action=b`). (src: frontend/src/api/admin.ts#listAdminAudit)
   > [!question] No test pins this.
8. `searchTickets` reads two response headers and nowhere else: `X-Replies-Searched` becomes `repliesSearched` (`true`, `false`, or `undefined` when the header is missing or has any other value), and `X-Reply-Index: building` becomes `replyIndex: 'building'`. A null body reads as an empty list. (src: frontend/src/api/tickets.ts#searchTickets) (src: frontend/src/api/tickets.ts#TicketSearchResult) (test: frontend/src/api/tickets.search.test.ts#"reads X-Replies-Searched: %s") (test: frontend/src/api/tickets.search.test.ts#"a plain answer has nothing to say about the reply search")
9. A list that the server may answer as JSON `null` is returned as `[]`: `listTickets`, `searchTickets`, `listTicketFollowers`, `lookupRequesters`, `listPasskeys` (an account with no passkeys) and `listUserPasskeys`; `listTicketCCs` returns `res.data.ccs ?? []`. (src: frontend/src/api/tickets.ts#listTickets) (src: frontend/src/api/passkeys.ts#listPasskeys) (src: frontend/src/api/admin.ts#listUserPasskeys) (test: frontend/src/api/tickets.test.ts#"returns an empty array when the server sends null")
10. The totals of a paged list come from the `X-Total-Count` response header, and a missing or non-numeric header falls back to the length of the page. `listUsersPage` and `listAllConnections` do this. `listUsers` asks for page 1 with `per_page` 200 (`MOST_USERS_PER_PAGE`, which the comment on `listUsers` gives as the most the server returns in a page); `listUsersPage` defaults to `USERS_PER_PAGE` (50); `listAllUsers` reads pages of 200 until it holds the total or a page comes back empty. (src: frontend/src/api/admin.ts#listUsersPage) (src: frontend/src/api/admin.ts#listAllUsers) (src: frontend/src/api/admin.ts#USERS_PER_PAGE) (src: frontend/src/api/admin.ts#MOST_USERS_PER_PAGE) (src: frontend/src/api/connections.ts#listAllConnections) (test: frontend/src/api/connections.test.ts#"falls back to the length of the page when the total is missing") (test: frontend/src/api/admin.test.ts#"listUsers asks for the first 200 by name, not by the old limit and offset") (test: frontend/src/api/admin.test.ts#"listAllUsers reads every page until it has the total")
11. Ten administrator deletes treat a 404 whose code is `not_found` as "already gone" and resolve: `deleteGroup`, `removeGroupScope`, `deleteCategory`, `deleteType`, `deleteItem`, `deleteOAuthClient`, `deleteAPIKey`, and the three `delete…Assignment` functions. Any other failure rejects, including the router's own 404 whose code is `no_such_route`. The other deletes in `admin.ts` (for example `deleteUser`, `deleteStatus`, `deleteTag`, `deleteWebhook`, `removeGroupMember`) call `api.delete` directly and reject on every 404. `removeGroupScope` sends its input as the body of the `DELETE`. (src: frontend/src/api/admin.ts#deleteIfPresent) (src: frontend/src/api/admin.ts#removeGroupScope) (test: frontend/src/api/admin.test.ts#"deletes treat a not_found 404 as already gone")
12. Where an absent field and an empty one mean different things, the function sends the object it is given unchanged, so an absent field stays absent on the wire, and the type offers a separate flag for "remove". A category-level group scope omits `type_id` (the empty string would be a different, narrower scope); an SLA policy for every priority omits `priority`; `clear_category` and `clear_priority` are the flags for removing a value from a policy; `updateTicket` has `clear_assignee` because an explicit null and an omitted key look the same to the server, which decodes both into a nil pointer. (src: frontend/src/api/admin.ts#addGroupScope) (src: frontend/src/api/admin.ts#createSLAPolicy) (src: frontend/src/api/admin.ts#updateSLAPolicy) (src: frontend/src/api/tickets.ts#updateTicket) (src: backend/internal/server/handler_tickets.go#Server.handleUpdateTicket) (test: frontend/src/api/admin.test.ts#"omits type_id for a category-level scope rather than sending an empty string") (test: frontend/src/api/admin.test.ts#"keeps clear_category distinct from omitting category_id") (test: frontend/src/api/admin.test.ts#"keeps clear_priority distinct from omitting priority") (test: frontend/src/api/admin.test.ts#"omits priority entirely for a catch-all policy") (test: frontend/src/api/tickets.test.ts#"preserves an explicit null so a field can be cleared")
13. The optional "also disconnect" boxes are sent only when the page asked, but not in one way. `enrollMFAConfirm`, `addPasskey`, `removePasskey` and `endUnverifiedSessions` send a flag only when it is `true`. `changePassword` sends `disconnect_apps` for any defined value, `false` included, and leaves it out for `undefined`; `revokeAllSessions` sends a body with `disconnect_apps` for any option object and no body without one. `addPasskey` never sends a sessions flag. (src: frontend/src/api/auth.ts#changePassword) (src: frontend/src/api/auth.ts#enrollMFAConfirm) (src: frontend/src/api/passkeys.ts#addPasskey) (src: frontend/src/api/passkeys.ts#removePasskey) (src: frontend/src/api/endUnverified.ts#endUnverifiedSessions) (src: frontend/src/api/sessions.ts#revokeAllSessions) (test: frontend/src/api/connections.test.ts#"changePassword sends disconnect_apps only when it is asked to") (test: frontend/src/api/connections.test.ts#"revokeAllSessions sends a body only when it is asked to") (test: frontend/src/api/factorChange.test.ts#"sends each flag only when true") (test: frontend/src/api/factorChange.test.ts#"sends disconnect_apps=true only when ticked, and never a sessions flag") (test: frontend/src/api/endUnverified.test.ts#"sends disconnect_apps only when it is ticked")
14. `updateSettings` answers `{ warning }` when the server answers 200 with a body that carries one, and `{ warning: undefined }` for a 204; `saveSAMLConfig` answers `{}` when the server sends no body. (src: frontend/src/api/admin.ts#updateSettings) (src: frontend/src/api/admin.ts#saveSAMLConfig) (test: frontend/src/api/admin.test.ts#"hands back the warning when there is one, and nothing when the body is empty") (test: frontend/src/api/admin.test.ts#"returns an object when the server sends no body")
15. A file upload is a `FormData` body with a fixed field name: `file` for `uploadAttachment` and `uploadGuestAttachment`, `logo` for `uploadLogo`, and `icon` plus `background` for `uploadSiteIcon`. `uploadAttachment`, `uploadLogo` and `uploadSiteIcon` set `Content-Type: multipart/form-data` themselves; `uploadGuestAttachment` sets no content type. (src: frontend/src/api/tickets.ts#uploadAttachment) (src: frontend/src/api/guest.ts#uploadGuestAttachment) (src: frontend/src/api/admin.ts#uploadLogo) (src: frontend/src/api/admin.ts#uploadSiteIcon) (test: frontend/src/api/admin.test.ts#"sends the file as multipart under the field name the server reads")
16. `securityWarningsQuery` is the one set of query options for the security warnings, shared by the banner and the dashboard's health card: key `['security-warnings']`, `staleTime` of 5 minutes, `refetchOnWindowFocus: 'always'` and `retry: false`. (src: frontend/src/api/admin.ts#securityWarningsQuery) (src: frontend/src/components/InsecureConfigBanner.tsx#InsecureConfigBanner) (src: frontend/src/components/dashboard/AdminHealthCard.tsx#AdminHealthCard)
   > [!question] No test pins this.
17. `GuestTicket`, `GuestReply`, `GuestCopy` and their error classes are declared in `guest.ts`, not `types.ts`; `AuthProviders`, `LoginResponse`, `Passkey` and the settings types likewise sit beside the functions that use them. `ApiError` in `types.ts` declares only `error.code` and `error.message`; the `field` that names a copy chip and the `errors` list of an invalid email template are read by structural casts in `ccFieldIndex` and `emailTemplateProblems`. (src: frontend/src/api/types.ts#ApiError) (src: frontend/src/api/tickets.ts#ccFieldIndex) (src: frontend/src/api/admin.ts#emailTemplateProblems) (test: frontend/src/api/admin.test.ts#"reads the per-field problems out of a 400 invalid_template")

## Copy recipients (1.3.0)

The calls and fields that carry copy recipients, described with their feature in [[copy-recipients]]:

18. `CreateTicketInput.cc` is the list of addresses in the order the chips show them. When the server refuses one it names the chip with `error.field: "cc[n]"`, and `ccFieldIndex(err)` returns `n`, or `undefined` when the answer names no copy address. (src: frontend/src/api/tickets.ts#CreateTicketInput) (src: frontend/src/api/tickets.ts#ccFieldIndex) (test: frontend/src/pages/new-ticket-cc.test.tsx#"a 422 naming cc[1] marks the second chip and keeps what was typed")
19. `listTicketCCs(ticketId)` is `GET /tickets/{id}/ccs`, `addTicketCCs(ticketId, emails, canReply?)` is `POST /tickets/{id}/ccs` with `{ emails }` and `can_reply` only when `canReply` is defined, and `removeTicketCC(ticketId, ccId)` is `DELETE /tickets/{id}/ccs/{ccId}`. The card sends `canReply` only for the staff view, so a requester's add is exactly `{ emails }`, and a staff add always carries `can_reply`, `false` when the box is unticked. (src: frontend/src/api/tickets.ts#listTicketCCs) (src: frontend/src/api/tickets.ts#addTicketCCs) (src: frontend/src/api/tickets.ts#removeTicketCC) (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard) (test: frontend/src/components/ticket/CopiedOnCard.views.test.tsx#"has no Can reply box, and sends an add as exactly {emails}") (test: frontend/src/components/ticket/CanReplyBox.test.tsx#"sends can_reply only as the staff choice in the add") (test: frontend/src/components/ticket/CopiedOnCard.staff.test.tsx#"removes any row with a delete on that row") (test: frontend/e2e/copy-recipients.spec.ts#"staff copy someone: the Can reply box starts unticked, and the copy is listed")
20. `redeemCCLink(token)` is `POST /me/cc-link` with `{ token }` and returns `{ ticket_id }`. It is session-only; a restricted session is refused by the `mfa_cleanup_required` branch above before the caller sees it, and a link that does not match answers the generic 404. (src: frontend/src/api/client.ts#redeemCCLink) (test: frontend/src/api/client-cc-link.test.ts#"posts the token to /me/cc-link and returns the ticket it opens") (test: frontend/e2e/copy-recipients.spec.ts#"an old copy link, once signed up, leads to the ticket, and Copied to me lists it")
21. On a copy's own link, `listGuestCCs(token)` is `GET /guest/ccs` and answers `{ ccs, total }` in the copy's shape (`self` marks the copy the link belongs to, `access` is `read`, `reply` or `reply_notes`); a guest's own link sees the requester's list, which has no `self`; the server refuses with a 404 when copies are off. `removeGuestCC(token, ccId)` is `DELETE /guest/ccs/{ccId}` ("Remove me": the copy takes itself off the ticket and its link stops working). The folder has no function for `POST /guest/ccs` (operationId `guestAddCCs`). Neither function catches an error. (src: frontend/src/api/guest.ts#listGuestCCs) (src: frontend/src/api/guest.ts#removeGuestCC) (src: frontend/src/api/guest.ts#GuestCopy) (test: frontend/e2e/copy-recipients.spec.ts#"a copy's own link: the notice, a reply by the link, and Remove me asks first")
22. Types: `CopyAccess` (`read`, `reply`, `reply_notes`), `CopyRecipient` (`GET /tickets/{id}/ccs` in the shape the viewer may see; `id` and `email` always, every other field optional and present by viewer: `self`, `added_by`, `added_by_user_id`, `created_at`, `removable`, `can_reply`, `staff_grant`, `user_id`, `account`, `access`), `CopyList` (`ccs`, `total`), `Reply.copy_recipient` (`{ email?, self? }` or null), `GuestReply.side` (`GuestReplySide`: `you`, `requester`, `copy` or `support`) and, on `SiteConfig`, the four optional switches `ticket_cc_enabled`, `ticket_cc_max_per_ticket`, `guest_cc_enabled` and `ticket_cc_attachments_enabled`, each reading as off when absent. (src: frontend/src/api/types.ts#CopyAccess) (src: frontend/src/api/types.ts#CopyRecipient) (src: frontend/src/api/types.ts#CopyList) (src: frontend/src/api/types.ts#Reply) (src: frontend/src/api/guest.ts#GuestReplySide) (src: frontend/src/api/admin.ts#SiteConfig)
23. `Group.active` is `false` for an archived group, kept for the tickets that hold it and never offered for a new assignment (#748, S-4). `updateGroup` accepts `name`, `description` and `active`; the Groups page archives and restores through it. (src: frontend/src/api/types.ts#Group) (src: frontend/src/api/admin.ts#updateGroup) (test: frontend/src/pages/admin/groups-archive.test.tsx#"asks first, then sends active false")

## The passkey add and its held options (#750)

24. `prepareRegistration()` posts `/me/passkeys/register/start`, decodes the options (the challenge, the user id and the `excludeCredentials` ids from base64url to bytes; every other field is passed through untouched), and returns `{ options, fetchedAt, rotation, proved }`. It does not touch the browser, so it can run before the person has clicked anything. `rotation` is `rotationCount()` read after the await, because the start itself rotates the session and the interceptor has counted it by then; read before the call it would be stale by one. `proved` is true when `proofsAnswered()` differs from the reading taken before the call, that is, when a "Confirm it's you" proof was answered while the options were being fetched. (src: frontend/src/api/passkeys.ts#prepareRegistration) (src: frontend/src/api/passkeys.ts#PreparedRegistration) (src: frontend/src/api/client.ts#rotationCount) (src: frontend/src/api/client.ts#proofsAnswered) (test: frontend/src/api/passkeys.test.ts#"prepareRegistration asks the server for options and does not touch the browser")
25. `registrationUsable(p, now)` is true only while the options are younger than `REGISTRATION_MAX_AGE_MS` (3 minutes, `3 * 60_000`) and `p.rotation` still equals `rotationCount()`. The server forgets a staged challenge 5 minutes after minting it, so 3 minutes leaves at least 2 for the person to touch the key and for the finish to land; any rotating call settled in this tab since (a key removed or added, a password change, another step-up, an authenticator enrolment) can replace or clear the one staged challenge. A rotation elsewhere that settles inside the fetch window is counted into `rotation` and is not caught; the server's refusal at finish still guards that case. (src: frontend/src/api/passkeys.ts#registrationUsable) (src: frontend/src/api/passkeys.ts#REGISTRATION_MAX_AGE_MS) (src: backend/internal/domain/webauthn/service.go#challengeTTL) (test: frontend/src/api/passkeys.test.ts#"registrationUsable: fresh, too old, and after a session-rotating call in this tab")
26. `addPasskey(name, opts, prepared?)` calls `navigator.credentials.create` before anything is awaited when `prepared` is given, so a click handler keeps the user gesture (Safari needs it); without `prepared` it fetches the options first, as it always did. It does not check freshness; the caller does with `registrationUsable`. It throws `no passkey was created` when the browser returns nothing. It then posts `/me/passkeys/register/finish?name=<name>`, with `&disconnect_apps=true` only when ticked, and the attestation as the body (`id`, `rawId`, `type`, and `response` with `clientDataJSON`, `attestationObject` and `transports`, which is `getTransports()` when the authenticator has it and `[]` when it does not). The name goes in the query because the body is the attestation, which the WebAuthn library parses whole. (src: frontend/src/api/passkeys.ts#addPasskey) (test: frontend/src/api/passkeys.test.ts#"addPasskey with prepared options calls the browser before anything is awaited, and starts nothing") (test: frontend/src/api/passkeys.test.ts#"hands the browser real bytes, and sends the name in the query string") (test: frontend/src/api/passkeys.test.ts#"survives an authenticator with no getTransports")
27. `signInWithPasskey()` is the second factor, not a way in: it posts `/auth/local/passkey/start`, decodes the options, calls `navigator.credentials.get`, and posts `/auth/local/passkey/finish` with the assertion (`userHandle` is `null` when the authenticator sent none). `wasCancelled(err)` is true for a `DOMException` named `NotAllowedError` or `AbortError`, the two names browsers give a dismissed or timed-out prompt. (src: frontend/src/api/passkeys.ts#signInWithPasskey) (src: frontend/src/api/passkeys.ts#wasCancelled) (test: frontend/src/api/passkeys.test.ts#"sends the assertion, including a null user handle") (test: frontend/src/api/passkeys.test.ts#"recognises the person dismissing the browser prompt")
28. `b64urlToBytes` translates only the alphabet, not the padding, because Go's encoder strips padding and `atob` accepts that; `bytesToB64url` strips padding. (src: frontend/src/api/passkeys.ts#b64urlToBytes) (src: frontend/src/api/passkeys.ts#bytesToB64url) (test: frontend/src/api/passkeys.test.ts#"decodes what Go emits, which has no padding") (test: frontend/src/api/passkeys.test.ts#"round-trips every byte value")
29. `verifyMFA(code)` returns `{}` for the usual 204 and `{ passkey_enrollment_needed: true }` for a restricted session in a passkey-required role whose account holds no passkey. In the same situation (a restricted session in a passkey-required role) the server refuses the call with 403 `passkey_required` when the account does hold a passkey; the client has no branch of its own for that code, and the `mfa_cleanup_required` branch does not match it. (src: frontend/src/api/auth.ts#verifyMFA) (src: backend/internal/server/handler_auth.go#Server.handleMFAVerify) (test: frontend/src/api/auth.test.ts#"returns {} on 204, where the server sends no body") (test: frontend/src/api/auth.test.ts#"returns the flag on 200 when a first passkey is owed") (test: frontend/src/api/client.mfa-cleanup.test.ts#"leaves %s exactly as it was")

The page that holds the options for a second click when `proved` is true is `PasskeySection` in `frontend/src/pages/AccountPage.tsx`; it is described in [[passkeys]] (src: frontend/src/pages/AccountPage.tsx#PasskeySection).

## The guest client

30. `getGuestTicket` turns a 401 or 404 into one `GuestLinkInvalid`, because the server answers 404 for every reason a token does not work and does not say which; any other failure is passed on unchanged. `uploadGuestAttachment` rejects with `GuestUploadRefused`: a fixed sentence for a 404 (the link was replaced or attaching was turned off), the server's own message for another failure that has one, and a fixed "could not be uploaded" sentence otherwise. `createGuestFollowUp` rejects with `GuestFollowUpRateLimited` for a 429 and `GuestFollowUpRefused` for every other failure. `createGuestTicket` returns the tracking number and hands the server's `notice` to the optional `onNotice` callback when `custom_fields_saved` is `false`. (src: frontend/src/api/guest.ts#getGuestTicket) (src: frontend/src/api/guest.ts#GuestLinkInvalid) (src: frontend/src/api/guest.ts#uploadGuestAttachment) (src: frontend/src/api/guest.ts#GuestUploadRefused) (src: frontend/src/api/guest.ts#createGuestFollowUp) (src: frontend/src/api/guest.ts#GuestFollowUpRateLimited) (src: frontend/src/api/guest.ts#createGuestTicket) (test: frontend/src/api/guest.test.ts#"says nothing when the values were saved")
31. `resendGuestLink(trackingNumber, email)` posts `/resend` and awaits it with no `try` or `catch`. (src: frontend/src/api/guest.ts#resendGuestLink) (test: frontend/src/api/guest.test.ts#"resolves when the server accepts")
32. `createTicket(input, idempotencyKey?)` and `addReply(ticketId, body, internal, notify, idempotencyKey?)` send the key as the `Idempotency-Key` request header, never in the body. With no key they make the same call as before, with no third argument. (src: frontend/src/api/tickets.ts#createTicket) (src: frontend/src/api/tickets.ts#addReply)
33. Custom-field members added for the field rules (#603) are optional on the wire and sent only when chosen or true: `staff_only` and `locked_once_resolved` on `createFieldDef` and `updateFieldDef` and on `FieldDef` and `TicketFieldValue` (staff and administrators only); `required_to_resolve` on the three `update…Assignment` patches and on `FieldPlacement` and `Assignment` (never sent to a requester). `AdminUser.domain_exempt` is optional so that older fixtures read as not exempt. (src: frontend/src/api/admin.ts#createFieldDef) (src: frontend/src/api/admin.ts#updateFieldDef) (src: frontend/src/api/admin.ts#updateCategoryAssignment) (src: frontend/src/api/types.ts#FieldDef) (src: frontend/src/api/types.ts#Assignment) (src: frontend/src/api/types.ts#AdminUser)
   > [!question] No test in this folder pins these members; the page tests (`custom-fields-staff-only.test.tsx`, `custom-fields-required-to-resolve.test.tsx`) exercise them through the pages.
34. The webhook message layout types (#697) are `WebhookMessageField` (`classification`, `holder`, `priority`, `status`, `changes`, `reply`), `WebhookMessageLayout` (`subject: boolean` and an ordered `lines` list), `WebhookMessageLayouts` (an event name to its layout; an event with no entry is the format's default, so there is no stored copy of a default) and `WebhookMessageFields` (the catalogue `GET /admin/webhooks/message-fields` returns: every line a layout may name with its label, and for each event the lines it offers and the layout each of `slack`, `teams` and `discord` sends by default). `createWebhook` and `updateWebhook` carry `message_layouts`; `WebhookConfig.message_layouts` is optional only because older fixtures omit it, the server always sends it (`{}` for none). The server owns the list; the client only names the strings. (src: frontend/src/api/types.ts#WebhookMessageFields) (src: frontend/src/api/types.ts#WebhookMessageLayout) (src: frontend/src/api/admin.ts#getWebhookMessageFields) (src: frontend/src/api/admin.ts#createWebhook)
   > [!question] No test in this folder pins these types; the page test `WebhooksPage.layout.test.tsx` exercises them.
35. `clearSSOBinding(id)` is `DELETE /admin/users/{id}/sso-binding` and resolves with nothing; `setDomainExemption(id, exempt)` is `PUT /admin/users/{id}/domain-exemption` with `{ exempt }` and resolves to the server's `warning` string on a 200 (ending the exemption would take single sign-on from the account) and to `undefined` on a 204. Both ask for a fresh proof through the interceptor. `confirmSAMLRelink()` is `POST /auth/saml/relink` with no body: it links the identity a SAML sign-in parked in the session, and a refusal is an API error whose code the login page maps to its own fixed text. (src: frontend/src/api/admin.ts#clearSSOBinding) (src: frontend/src/api/admin.ts#setDomainExemption) (src: frontend/src/api/auth.ts#confirmSAMLRelink)
   > [!question] No test in this folder pins these three calls; the page tests `user-sso-binding.test.tsx`, `user-domain-exemption.test.tsx` and `login-saml-relink.test.tsx` exercise them.

## Edge cases

1. A 403 `reauth_required` that arrives for a request sent before a proof has landed is sent again without a second dialog. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"is sent again without a second dialog")
2. If that late resend is refused as well, the dialog opens once, and the request is sent a third time when the person proves it. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"still asks, once, when the resend is refused as well")
3. The proof calls do not open the dialog for their own `reauth_required`, because they would wait on themselves. (src: frontend/src/api/client.ts#isProofCall) (test: frontend/src/api/client.reauth.test.ts#"does not open the dialog for the calls that prove it, which would wait on themselves")
4. Two requests refused together share one dialog, and both are sent again when the person proves it. (src: frontend/src/lib/reauth.ts#reauth) (test: frontend/src/api/client.reauth.test.ts#"shares one dialog between requests refused at once, and sends both again")
5. A request that was refused after the retry is final: the second refusal is the page's answer, and no second dialog opens. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"asks only once for one request: a second refusal after the retry is the answer")
6. A 401 for a poll sent before a proof is sent again with the new cookie, and is not a sign-out. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"is retried once when the request was sent before a proof resolved, and is not a sign-out")
7. A 401 that arrives while a rotating call is still in flight waits for it to settle, then is sent again once. (src: frontend/src/api/client.ts#rotationsSettled) (test: frontend/src/api/client.reauth.test.ts#"waits for a rotation that is still in flight, then retries once")
8. A sign-in request is never sent again after a proof. (src: frontend/src/api/client.ts#NO_SESSION_RETRY) (test: frontend/src/api/client.reauth.test.ts#"does not send a sign-in request again after a proof")
9. A 401 that is refused again after the resend, and a 401 for a request sent after the proof, sign the person out. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"signs out when the second answer is 401 too") (test: frontend/src/api/client.reauth.test.ts#"signs out for a request sent after the proof")
10. A refused proof (`invalid_mfa_code`, `assertion_refused`) is a 401 that keeps the session: it clears no notices, stores no path and does not redirect. (src: frontend/src/api/client.ts#REFUSED_PROOF) (test: frontend/src/api/client.test.ts#"does not redirect on %s") (test: frontend/src/api/client.test.ts#"keeps hidden notices when a 401 only refuses a mistyped code") (test: frontend/src/api/client-return-to.test.ts#"stores nothing for a refused proof, which keeps the session")
11. A 401 on the login page itself (any path starting `/login`) clears the notices but stores no path and does not redirect. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.test.ts#"does not redirect when already on the login page") (test: frontend/src/api/client.test.ts#"does not redirect from a nested login path") (test: frontend/src/api/client-return-to.test.ts#"stores nothing on the login page, which does not redirect either")
12. A 401 with code `passkey_suspect` on the passkey finish call is not sent again and goes to `/login?error=passkey_suspect`; any other 401 goes to `/login`. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.reauth.test.ts#"is not sent again, and the sign-in page is told why") (test: frontend/src/api/client.reauth.test.ts#"goes to the plain sign-in page for any other 401")
13. A 403 `mfa_cleanup_required` on the cleanup screen itself sends nowhere and stores nothing; a 403 with another code (`forbidden`, `mfa_enrollment_required`, `passkey_required`) is left alone. (src: frontend/src/api/client.ts#api) (test: frontend/src/api/client.mfa-cleanup.test.ts#"does not send the cleanup screen to itself") (test: frontend/src/api/client.mfa-cleanup.test.ts#"leaves %s exactly as it was")
14. A rotating call counts as settled even when it was refused, because the server rewrites the session before it gives its verdict. A `GET` on `/me/password`, or a `GET` on `/me/passkeys/{id}`, is not a rotation. (src: frontend/src/api/client.ts#rotatesSession) (test: frontend/src/api/client.reauth.test.ts#"counts %s %s as a rotation when it is refused too") (test: frontend/src/api/client.reauth.test.ts#"does not count a call that does not rotate the session") (test: frontend/src/api/client.reauth.test.ts#"does not count a passkey read or a delete of anything else as a rotation")
15. `lookupRequesterById` returns `null` for a 404 and rethrows any other failure; the server answers 404 alike for an id that names nobody and for a disabled, deleted or service account. (src: frontend/src/api/tickets.ts#lookupRequesterById) (test: frontend/src/api/tickets.search.test.ts#"is null for a 404")
16. `listAllUsers` stops at an empty page even when the total header was wrong. (src: frontend/src/api/admin.ts#listAllUsers) (test: frontend/src/api/admin.test.ts#"listAllUsers stops on an empty page even if the total was wrong")
17. `disconnectAppEverywhere` refuses `undefined`, `null`, an empty string, spaces, the words `undefined` and `null`, a non-UUID, a UUID with a suffix or a path in it, a number and an object, before any request is made; an upper-case UUID is accepted. (src: frontend/src/api/connections.ts#rowId) (test: frontend/src/api/connections.test.ts#"refuses %s before any request is made") (test: frontend/src/api/connections.test.ts#"accepts an upper-case id, which a uuid may be written in")
18. `endUnverifiedSessions` lets a refusal through to its caller (409 `no_second_factor`). (src: frontend/src/api/endUnverified.ts#endUnverifiedSessions) The test of it is the last one in `frontend/src/api/endUnverified.test.ts`; its title holds parentheses, which the citation form cannot quote.

> [!question] The comment above `proofsAnswered` in `frontend/src/api/client.ts` says: "How many "Confirm it's you" dialogs have been answered with a proof in this tab, each one followed by a send of the refused request. Read-only: a caller compares two readings to learn whether a proof was needed during its call (prepareRegistration, #632)." The code in the 403 branch of `api` is `if (await reauth.request()) { proofs++; config._reauthRetried = true; return api.request(config) }`, run once for each refused request that is waiting on the dialog. When one dialog is answered with a proof for two requests refused together (edge case 4), each of the two handlers runs `proofs++`.

## Who calls it

Counted by a script over non-test files that import from `@/api/` (and `store/auth.ts`, which imports `../api/types`): 47 files under `frontend/src/pages`, 40 under `frontend/src/components`, 19 under `frontend/src/lib` (15 import types only; `useFilterLookups.ts`, `useMyConnections.ts` and `useRequesterById.ts` call route functions, and `idempotencyKey.ts` imports the two error helpers `extractError` and `extractErrorCode` from `client.ts`, which send no request), 2 under `frontend/src/store`, 1 under `frontend/src/hooks` (`useSiteBranding.ts`, which calls `getSiteConfig`), `frontend/src/router.tsx`, and the test fixture `frontend/src/test/kpiFixture.ts`.

- Pages and components call the functions directly, for example `frontend/src/pages/TicketDetailPage.tsx` and `frontend/src/pages/admin/UsersPage.tsx`.
- `frontend/src/router.tsx` calls `getMe`, `getSetupStatus` and `getSettings` in its route guards (src: frontend/src/router.tsx#router).
- `frontend/src/store/theme.ts` calls `updateAppearance` (src: frontend/src/store/theme.ts#useThemeStore).
- The copy-recipient functions are called by `CopiedOnCard`, `TicketDetailPage` (`listTicketCCs`), `NewTicketPage` (`ccFieldIndex`) and `GuestTicketViewPage` (`listGuestCCs`, `removeGuestCC`, `redeemCCLink`) (src: frontend/src/components/ticket/CopiedOnCard.tsx#CopiedOnCard) (src: frontend/src/pages/NewTicketPage.tsx#NewTicketPage) (src: frontend/src/pages/GuestTicketViewPage.tsx#GuestTicketViewPage).
- The passkey add is called from `frontend/src/pages/AccountPage.tsx` (`prepareRegistration`, `registrationUsable`) (src: frontend/src/pages/AccountPage.tsx#PasskeySection).
- This folder calls into `frontend/src/lib` (`reauth`, `clearDismissedNotices`, `rememberReturnTo`); `lib` calls back into this folder too (see Imports).

## Tests

Nineteen test files sit next to the modules, with 160 `it(` and 15 `it.each(` calls, counted by a script; an `it.each` and the one `it` inside a loop in `admin.test.ts` run several cases each, so the number of cases at run time is higher. The tests were not run for this note. `sessions.ts`, `settingsPolicy.ts`, `setup.ts` and `types.ts` have no test file of their own, and `seg.ts` is tested in `pathSegments.test.ts`. The tests run with vitest (`npm test` in `frontend`). What each file pins, by `it(` and `it.each(` count:

| File | `it(` | `it.each(` | What it pins |
|---|---|---|---|
| `client.reauth.test.ts` | 22 | 2 | The step-up dialog and its resends, the nine rotating paths and the passkey delete, the 401 retry, and `rotationCount`. |
| `client.test.ts` | 13 | 1 | `extractError`, the 401 sign-out redirect and the notices it clears, and the instance's base URL and credentials. |
| `client.mfa-cleanup.test.ts` | 2 | 1 | The cleanup-screen 403 path. |
| `client-return-to.test.ts` | 5 | 0 | The remembered path and query on a 401. |
| `client-cc-link.test.ts` | 1 | 0 | `redeemCCLink`. |
| `passkeys.test.ts` | 11 | 0 | The base64url helpers, the registration and sign-in ceremonies, the held registration options and `wasCancelled`. |
| `factorChange.test.ts` | 12 | 0 | The factor-change boxes on `addPasskey`, `removePasskey`, `enrollMFAConfirm` and `endUnverifiedSessions`. |
| `auth.test.ts` | 11 | 0 | The field names `auth.ts` sends and the sign-in answers it returns, and `verifyMFA`'s two answers. |
| `endUnverified.test.ts` | 4 | 0 | The cleanup screen's end. |
| `connections.test.ts` | 15 | 3 | The id guard, the person's own and the administrator's connection calls, and the two session and password calls with the apps box. |
| `admin.test.ts` | 17 | 0 | Settings and SAML answers, the logo upload, absent-versus-empty payloads, the ten tolerant deletes, email-template calls and the user list. |
| `tickets.test.ts` | 20 | 0 | `listTickets`, `addReply`, `createTicket`, `updateTicket`, `duplicateResolutionNotes` and `lookupRequesters`, and the Idempotency-Key header: `createTicket` and `addReply` send the key they are given as a header and never in the body, and send no third argument without one. |
| `tickets.search.test.ts` | 8 | 1 | `searchTickets` (repeated keys, the two headers) and `lookupRequesterById`. |
| `guest.test.ts` | 8 | 0 | The `Guest` header, the one error for a bad link, ticket creation and its notice, and the resend. |
| `pathSegments.test.ts` | 3 | 5 | `seg`, the helpers that keep a variable in its segment, and the source scan. |
| `apikeys.test.ts`, `preferences.test.ts`, `reports.test.ts`, `dashboard.test.ts` | 4, 4, 0, 0 | 0, 0, 1, 1 | The field names and routes of those small modules. |

Tests outside this folder that exercise these functions through a page or a component are in [[frontend-unit-tests]] and [[end-to-end-and-csp-tests]]; the copy-recipient ones are listed in [[copy-recipients]].

## Chapters it serves

- [[authn-overview]], [[sessions-and-jwt]], [[mfa-totp]], [[passkeys]], [[local-auth-and-passwords]]: the sign-in and step-up calls.
- [[ticket-lifecycle]], [[copy-recipients]] and [[attachment-upload-and-storage]]: the ticket, copy and attachment calls.
- [[mcp-connections]]: the consent and connection calls.
- [[guest-access]]: the guest calls.
- [[api-client-and-data]]: the client's rules from the page's side; [[moc-frontend]]: the frontend map.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported function a page calls is listed with its request and operationId (the route tables above)
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] The interceptor order above is the order a rebuilder implements, with the nine rotating paths, the three proof paths and the one sign-in path that is never sent again
- [ ] Every path variable goes through `seg`, and the source-scan test passes
- [ ] The guest instance has no credentials and no interceptors, and sends `Authorization: Guest <token>`
- [ ] `prepareRegistration`, `registrationUsable` and `addPasskey(name, opts, prepared)` keep the user gesture: the browser is asked before anything is awaited when options are held

## Open questions

> [!question] The comment above `UUID` in `frontend/src/api/connections.ts` says: "The shape of a row id. The server answers a malformed ?client= with a 400, but it answers an EMPTY one as "no app", and for DELETE /admin/connections "no app" is every connection there is. A page that hands over an id it does not have yet (a row still loading, a field a server left out) must therefore stop here, before a request exists, not rely on the server to notice." The comment above `clientQuery` in `backend/internal/server/handler_admin_connections.go` says: "clientQuery reads ?client=, the row id of an app. Absent is nil. Present, it must be exactly one value that is an id: an empty one, a repeated one or one that is not an id is a 400, never a delete of everything. Any parameter but client and the others the route takes is a 400 naming it, so a misspelt client (?Client=, ?client_id=) cannot read as "no client"."

> [!question] The comment above `resendGuestLink` in `frontend/src/api/guest.ts` says: "Always resolves. The server answers 202 whether or not anything matched, so that this cannot be used to find out whether a ticket or an address exists — and the page must say the same thing either way." The function is `await guestApi.post('/resend', { tracking_number: trackingNumber, email })` with no `try` or `catch`, so a failed request rejects (rule 31). The one test of it, "resolves when the server accepts", covers a success.

The `types.ts` interfaces are hand-written and were not compared with `docs/api/openapi.yaml` field by field. This note records the fact and decides nothing.
