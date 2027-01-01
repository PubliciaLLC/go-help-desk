---
title: Allowed email domains and the administrator exemption
type: chapter
area: features
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/user/federation.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/sso_guard.go
  - backend/internal/domain/user/user.go
  - backend/internal/domain/admin/service.go
  - backend/internal/domain/admin/settings.go
  - backend/internal/server/handler_admin_domain_exemption.go
  - backend/internal/server/respond.go
  - backend/internal/server/handler_admin_sso_guard.go
  - backend/internal/server/handler_admin_settings.go
  - backend/internal/server/handler_admin_sso.go
  - backend/internal/server/handler_oidc.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/database/userstore/userstore.go
  - backend/internal/database/migrations/000089_admin_domain_exemption.up.sql
  - backend/queries/users.sql
  - frontend/src/pages/admin/UserDetailPage.tsx
  - frontend/src/pages/admin/UsersPage.tsx
  - frontend/src/pages/admin/settings/sections/AllowedDomainsSection.tsx
  - frontend/src/pages/admin/settings/sections/RegistrationSection.tsx
design_sections:
  - Who may be linked to a single sign-on identity
  - Self-Service Signup (Optional, Off by Default)
  - Identity provider lockout guard (#300)
migrations: ["000089"]
openapi_tags: ["Admin: Users", "Admin: Settings"]
aliases: [allowed_email_domains, domain exemption, domain_exempt, AdmitsDomain, domainListGuard]
---
# Allowed email domains and the administrator exemption

An instance can limit which email domains may sign up and sign in with the setting `allowed_email_domains`. Since 1.3.0 the list is asked of every SAML and OIDC sign-in, not only of a new account. That could lock out an administrator who signs in only through single sign-on with an address outside the list, so an administrator can carry a per-account exemption, `users.domain_exempt`, that skips the domain comparison for that account's SSO sign-ins and nothing else. Saving the list, and ending an exemption, are guarded so that no change leaves every administrator unable to sign in.

**Spec:** `DESIGN.md`, sections "Who may be linked to a single sign-on identity" (the bullets "The allowed-domain list is asked of every sign-in", "Domain exemption (administrators only)" and "Saving the list, and clearing an exemption, are guarded like the SSO settings (#300)"), "Self-Service Signup (Optional, Off by Default)" and "Identity provider lockout guard (#300)". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the list and how an address is compared with it; every sign-in door that asks it; the exemption (column, default, who may set it, route, audit); the save guard; the admin screens.

Out: the SSO protocols ([[saml]], [[oidc]]); the shared link and recreate rules ([[sso-shared-signin]]); the lockout guard for the SSO settings themselves ([[idp-lockout-guard]]); self-service signup itself ([[self-service-signup]]); fresh proof ([[fresh-proof-reauth]]).

## Concepts

- **The list**: the setting `allowed_email_domains`, a JSON array of domain strings. An empty list is unrestricted. (src: backend/internal/domain/admin/service.go#Service.ReadAllowedEmailDomains)
- **Admits**: a sign-in is admitted when the list is empty, the address's domain is on the list, or the account is exempt. (src: backend/internal/domain/user/federation.go#AdmitsDomain)
- **Exempt administrator**: an account with role `admin` whose `domain_exempt` is true. (src: backend/internal/domain/user/federation.go#User.ExemptFromDomainList)
- **Stranded administrator**: an active administrator with no way in once a change lands (see [[idp-lockout-guard]]). With the list in force, an SSO subject counts as a way in only while the list admits the account. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins)
- **Break-glass account**: the use the exemption is for: an administrator whose address is outside the organisation's domains. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | `domain_exempt BOOLEAN NOT NULL DEFAULT FALSE`, with the CHECK `users_domain_exempt_admin_only`: `NOT domain_exempt OR role = 'admin'` (migration 000089). Read by every SSO sign-in; written by the exemption route and cleared by a role change | [[data-identity-and-sessions#users]] |
| `settings` | reads and writes `allowed_email_domains` (step-up write) | [[settings-keys]] |
| `audit_log` | writes `user.domain_exemption_changed` and, when a demotion drops an exemption, adds `domain_exempt` to the `user.role_changed` entry | [[data-audit]] |

(src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:17) (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:19)

## Rules

### The list and the comparison

1. The list is read with `ReadAllowedEmailDomains`, which answers an error for a read that fails and never "unrestricted". A stored value that is not a JSON array of strings reads as empty. A save refuses such a value (`400 bad_request`), so only one stored before that check can be there. A read that fails refuses the sign-in: the OIDC callback and the SAML completion redirect to `/login?error=internal_error`, the relink confirmation answers an error, and sign-up answers an error. `GET /auth/signup/status` is not a door: it reads the list with `AllowedEmailDomains`, which discards the read error, so a failed read there reports `restricted_by_domain_list` false. (src: backend/internal/server/handler_signup.go#Server.handleSignupStatus) (src: backend/internal/domain/admin/service.go#Service.AllowedEmailDomains) (src: backend/internal/domain/admin/service.go#Service.readList) (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/server/handler_auth.go#Server.handleSAMLSession) (src: backend/internal/server/handler_saml_relink.go#Server.handleSAMLRelink)
2. `IsEmailDomainAllowed(address, list)` is true when the list is empty. Otherwise it takes the domain of the address as it will be stored (`ValidateEmail`'s answer, so `<a@x.com>` is judged by `x.com`; an address that does not validate keeps the text after the first `@`), lower-cases it and converts an internationalised domain to its `xn--` form, and is true only when it equals an entry after the entry is trimmed and lower-cased. The comparison is exact: a subdomain does not match its parent. An address with no domain is not allowed. (src: backend/internal/domain/user/service.go#IsEmailDomainAllowed) (src: backend/internal/domain/user/service.go#ASCIIDomain) (test: backend/internal/domain/user/email_ascii_test.go#TestIsEmailDomainAllowed_ANonASCIIDomainMatchesItsPunycodeForm) (test: backend/internal/domain/user/email_ascii_test.go#TestIsEmailDomainAllowed_ASCIIDomainsAreUnchangedByIDNA)
3. A save of the list refuses an entry with a non-ASCII byte: `400 invalid_allowed_email_domains`, with the entry named and, when it converts, the `xn--` form to use. The check runs when the body carries the key, before anything is written. (src: backend/internal/server/handler_admin_settings.go#allowedDomainRefusal) (test: backend/internal/server/email_ascii_test.go#TestAdminSettings_RefusesANonASCIIAllowedDomain) (test: backend/internal/server/email_ascii_test.go#TestAdminSettings_RefusedAllowedDomainNamesTheXNForm)
4. The setting is a step-up setting: a write needs a signed-in session whose last proof is at most 15 minutes old, and no machine credential may write it. The page shows a lock beside it. (src: backend/internal/domain/admin/settings.go#settingPolicy) (code: `frontend/src/pages/admin/settings/sections/AllowedDomainsSection.tsx`, added after verified_at) (spec: DESIGN.md, section "Self-Service Signup (Optional, Off by Default)")

### Who asks the list

5. Every SSO sign-in asks it, for both providers, a known subject or not. The OIDC callback judges the token's verified address before the upsert, against the account the subject is bound to (so an exempt administrator is judged as exempt) or, for an unknown subject, against the zero account. A callback with no verified address skips that check; the upsert then judges a known subject by the address the account holds. The SAML completion hands the list to the upsert, which judges a known subject, a link, a relink and a new or recreated account by the address the account will hold. A refusal is `domain_not_allowed`. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (src: backend/internal/domain/user/federation.go#Service.syncKnownIdentity) (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (test: backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn)
6. The SAML relink confirmation asks the list again, because the setting can change inside the 25-minute window, and an exempt administrator is admitted as at every SSO sign-in ([[saml-admin-relink]]). (src: backend/internal/domain/user/federation.go#Service.ConfirmSAMLRelink) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestConfirmSAMLRelink)
7. The exemption skips the domain comparison and nothing else. A disabled account, the link rule, Require SAML, passkey-required roles and the second factor apply as before. It does not widen sign-up (the registration service asks the list itself) or the conversion of copy-recipient rows on sign-in (`IsEmailDomainAllowed` with the list the server reads), and it is never read for an account that is not an administrator. (src: backend/internal/domain/user/federation.go#AdmitsDomain) (src: backend/internal/domain/ticket/cc_convert.go#ccConvertible) (src: backend/internal/domain/registration/service.go#Service.Register) (test: backend/internal/domain/user/domain_exempt_test.go#TestAdmitsDomain)
8. An unknown OIDC subject arriving with the address of an exempt administrator is judged as a new person, not as that administrator, and is refused `domain_not_allowed` when the address is off the list. The administrator's own subject passes. (src: backend/internal/server/handler_oidc.go#Server.handleOIDCCallback) (test: backend/internal/server/handler_oidc_domain_exempt_test.go#TestOIDCCallback_ExemptAdministratorPassesThePreCheck)
9. The exemption is read twice on the OIDC path (the callback, then the upsert), so an exemption cleared between the two is honoured and the sign-in fails closed. (src: backend/internal/domain/user/service.go#Service.upsertOIDCOnce) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")

### The exemption

10. `domain_exempt` is `BOOLEAN NOT NULL DEFAULT FALSE`. Migration 000089 adds the column, then sets it true for every row whose role is `admin` at the moment it runs (disabled and deleted rows included, so a re-enabled or restored administrator comes back as it was), then adds the CHECK. An upgrade therefore leaves every existing administrator exempt. A fresh install migrates with an empty users table, so the administrator `/setup` creates, and every administrator created or promoted later, takes the default and is not exempt. `CreateUser` does not name the column. (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:18) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestMigration000089_ExemptsExistingAdministrators)
11. The database refuses the flag on any other role (`users_domain_exempt_admin_only`, SQLSTATE 23514), and refuses a demotion that leaves it set. The Go test repeats the role (`ExemptFromDomainList` is `DomainExempt && Role == admin`), so a stale row or an in-memory fake cannot disagree. (src: backend/internal/database/migrations/000089_admin_domain_exemption.up.sql:19) (src: backend/internal/domain/user/federation.go#User.ExemptFromDomainList) (test: backend/internal/database/migration_000089_domain_exempt_test.go#TestDomainExemptCheck)
12. A role change that actually changes the role writes `domain_exempt = FALSE` in the same statement (the CHECK would otherwise refuse a demotion, and a later promotion starts without it). When the account was exempt, the `user.role_changed` entry says so: `domain_exempt` true in `before` and false in `after`, so the demotion needs no second entry. Setting the role an account already holds changes nothing. (src: backend/queries/users.sql:487) (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
13. `PUT /api/v1/admin/users/{id}/domain-exemption` with `{"exempt": true|false}` sets or ends it. Who may call: an administrator, in a signed-in session that passed its second factor (the admin router applies `RequireRole(admin)` and `RequireMFA`), with a fresh proof (`RequireRecentAuth`, `403 reauth_required` when the last proof is older than 15 minutes). An OAuth client is refused `403 forbidden` by `RequireRole` (its service user is never an administrator), and so is a staff member's API key; an administrator's API key is refused `403 insufficient_scope` by the `users` scope check (`RequireResource`), or `403 session_required` by `DenyMachineCredentials` if it is stored with the legacy `users:write` scope. A key that could set it could let an address off the list in. (src: backend/internal/server/routes.go#Server.adminRouter) (src: docs/api/openapi.yaml#adminSetDomainExemption) (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminSetsDomainExemption)
14. The handler decides in this order: a path id that is not a UUID is `400 bad_request`; no actor is `401`; then the body is read in this order: an empty body, or one of only white space, is `400 bad_request` ("a JSON body is required") whatever its Content-Type, so that `400` comes before the `415`; a body with anything else in it and a Content-Type other than `application/json` is `415 unsupported_media_type`; a body that is not JSON, has an unknown key or a value of the wrong type is `400` (`unknown_field` for an unknown key); `exempt` missing or `null` is `400 bad_request` "exempt is required, true or false"; the caller's own account is `409 own_account` ("Another administrator must change this on your account."), checked before the guard; when the value is false the clearing guard runs (rule 23); then `SetDomainExemption`. (src: backend/internal/server/handler_admin_domain_exemption.go#Server.handleAdminSetDomainExemption) (src: backend/internal/server/respond.go#readJSON) (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminSetsDomainExemption) (test: backend/internal/server/respond_decode_test.go#TestDecodeJSON_Refusals)
15. `SetDomainExemption` answers: `404 not_found` for an account that does not exist or is deleted; `400 bad_request` ("Only an administrator can be exempt from the allowed-domain list.") for an account that is not an administrator, in either direction; `204` for the value the account already holds (nothing written, nothing audited); otherwise it writes the flag. A disabled administrator may be changed. No session ends and the security epoch does not move: the list is asked at sign-in. (src: backend/internal/domain/user/federation.go#Service.SetDomainExemption) (src: backend/internal/server/respond.go#handleError) (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminSetsDomainExemption) (test: backend/internal/domain/user/domain_exempt_test.go#TestSetDomainExemption)
16. The flag and its audit entry are one transaction: an entry the database refuses undoes the flag. The entry is `user.domain_exemption_changed` on the account (entity type `user`), actor the administrator, `before` and `after` `{"domain_exempt": <bool>}`, no address. A write that matches no row (not a live administrator, or already that value) writes no entry. (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption) (src: backend/queries/users.sql:545) (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminSetsDomainExemption)
17. The administrator's own views carry `domain_exempt` (`GET /admin/users`, `GET /admin/users/{id}` and `PATCH /admin/users/{id}`): true only for an exempt administrator, false for every other account. `GET /me`, the staff views, `POST /admin/users` and MCP do not carry it. (src: backend/internal/server/handler_admin_users.go#adminUserSummary) (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminUserView_DomainExempt)

### The save guard

18. `domainListGuard(admins, samlReachable, oidcReachable, domains)` guards a non-empty list. It refuses with `ErrWouldOrphanInstance` (`400 bad_request`, "this change would leave no administrator able to sign in") only when there is at least one active administrator and none of them would be able to sign in; otherwise it answers a warning naming every active, non-exempt administrator with an SSO subject whose address the list refuses. An empty list answers nothing and is never refused. (src: backend/internal/server/handler_admin_sso_guard.go#domainListGuard) (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_AllowedDomainsRefusedWhenEveryAdministratorIsStranded)
19. "Able to sign in" is `StrandedAdmins` with the list: an administrator is stranded when they have no password, and no SAML subject while SAML is reachable and the list admits them, and no OIDC subject while OIDC is reachable and the list admits them. A password is never judged by the list. An exempt administrator is admitted. (src: backend/internal/domain/user/sso_guard.go#StrandedAdmins) (test: backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins_CountsTheDomainList)
20. The warning (`200 {"warning": ...}`, the change is applied) reads: "These administrators will no longer be able to sign in through single sign-on, because their address is not on the allowed-domain list and they are not exempt from it: " followed by their addresses joined with `, ` and a full stop; then, for those with no password, ` <address> has no password and will have no way to sign in.` (or ` a, b have no password and will have no way to sign in.`); then ` Exempt them on their user page (Admin → Users), or add their domain.` A disabled administrator and an administrator with no SAML or OIDC subject are not named. (src: backend/internal/server/handler_admin_sso_guard.go#domainExclusionWarning) (src: backend/internal/domain/user/sso_guard.go#DomainExcludedAdmins) (test: backend/internal/domain/user/sso_guard_test.go#TestDomainExcludedAdmins) (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_AllowedDomainsWarnsOfExcludedAdministrators)
21. `PATCH /api/v1/admin/settings` runs the guard before it writes anything, when the body carries `allowed_email_domains`: against the list the body carries (reachability is the live one when no SSO key is in the body; when SSO keys are in the body the candidate fields decide reachability and the exclusion warning is added to the stranding one). A refusal stores nothing; a warned save is stored. (src: backend/internal/server/handler_admin_settings.go#Server.ssoSettingsWarning) (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_AllowedDomainsWarnsOfExcludedAdministrators)
22. `PUT /admin/saml` and `PUT /admin/oidc`, and the SSO keys of the PATCH, judge stranding with the stored list (the candidate list when the body carries one), so an administrator the list already excludes is not counted as a way in. (src: backend/internal/server/handler_admin_sso.go#Server.handleSaveOIDCConfig) (src: backend/internal/server/handler_admin_sso_guard.go#Server.refuseIfOrphaning) (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_SSOGuardCountsTheDomainList)
23. Ending an exemption runs the same guard for that one account. The guard is skipped (and the answer is `204` or the service's `404`, `400`) when the account is not a live exempt administrator, when the list is empty, or when the account is disabled. Otherwise the active administrators are listed with this account's flag cleared and judged with the stored list and what is reachable now: `400` and nothing written when none could sign in; `200 {"warning"}` naming this account (and saying so if it has no password) when it would lose single sign-on; `204` when the list admits it. Setting the exemption needs no guard. (src: backend/internal/server/handler_admin_domain_exemption.go#Server.clearingExemptionWarning) (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminClearsDomainExemption_Guards)
24. The guard reads the active administrators and then writes, so a second concurrent change can slip past it. The race is accepted as for the SSO settings guard; the way back is `server unlock <email>`, which gives an administrator a way in again. (src: backend/internal/server/handler_admin_sso_guard.go#domainListGuard) (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")

### The screens

25. The user page (`Admin → Users → the account`) shows, for an administrator that is not a service account, a checkbox **Exempt from the allowed-domain list** with the text that the administrator can sign in through SAML or OIDC with an address not on the list, for a break-glass account. The text links to the list, which is named **Admin → System → Authentication → General → Allowed email domains**. It is disabled on the signed-in administrator's own account with "Another administrator must change this." Changing it opens a confirmation (setting: "They will be able to sign in through single sign-on with an address that is not on the list. Nothing else about their sign-in changes: a disabled account, Require SAML and second factors apply as before."; ending: "If their address is not on the list, they can no longer sign in through single sign-on."). A `200` warning from the route is shown under the actions. The page badges **Domain exempt** beside the name, as does the users list. (src: frontend/src/pages/admin/UserDetailPage.tsx#UserDetailPage) (src: frontend/src/pages/admin/UsersPage.tsx#UsersPage) (src: frontend/src/api/admin.ts#setDomainExemption)
26. The list itself is edited under **Admin → System → Authentication → General → Allowed email domains**, in a section of its own that is shown whether self-service signup is on or off, as one domain per line. An entry is trimmed and a blank line dropped, and the box writes only when its parsed list changes. The step-up lock sits beside the field. The section is mounted after OIDC, above Registration. With signup on and a list set, the open-registration switch under Registration says to clear Allowed email domains above it; with signup off that switch is not shown, and the list is still edited. The save's `warning` is shown by the settings page. (code, added after verified_at: `frontend/src/pages/admin/settings/sections/AllowedDomainsSection.tsx`) (src: frontend/src/pages/admin/settings/sections/RegistrationSection.tsx#RegistrationSection) (src: frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx#AuthenticationSettingsPage) (src: frontend/src/pages/admin/settings/SettingsPageShell.tsx#SettingsPageShell) (test, added after verified_at: `frontend/src/pages/admin/settings/sections/AllowedDomainsSection.test.tsx`))

## Edge cases

1. An exempt administrator signs in through SAML or OIDC from off the list, and the address and name are synced; the same administrator not exempt is refused `domain_not_allowed`. (test: backend/internal/domain/user/domain_exempt_test.go#TestSyncKnownIdentity_ExemptAdministrator)
2. The flag set on a staff account (a stale row) does nothing: the list still judges it. (test: backend/internal/domain/user/domain_exempt_test.go#TestAdmitsDomain)
3. A known subject sent no address, with a stored address off the list, is refused. (test: backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn)
4. A returning person whose deleted account is off the list is not recreated. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_DeletedSAMLAccountRespectsTheDomainAllowlist)
5. A relink whose address is off the list is refused and the old subject kept. (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_RelinkRespectsTheDomainAllowlist)
6. A local account off the list is not linked. (test: backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn)
7. Clearing the exemption of the only administrator able to sign in is `400` and the flag stays set with no entry. (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminClearsDomainExemption_Guards)
8. Saving a list that excludes the sole SSO-only administrator is `400` "no administrator able to sign in" and the list is not stored; once that administrator is exempt the same save is `204`. (test: backend/internal/server/handler_admin_domain_guard_test.go#TestPatchSettings_AllowedDomainsRefusedWhenEveryAdministratorIsStranded)
9. The exemption of an administrator who is also exempt but whose address is on the list: clearing it is `204` and no warning. (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminClearsDomainExemption_Guards)
10. A staff target is `400` in both directions with the fixed sentence; a deleted or unknown target is `404`; a non-UUID id is `400`. (test: backend/internal/server/handler_admin_domain_exemption_test.go#TestAdminSetsDomainExemption)
11. After downgrade (migration 000089 down) the column and CHECK are dropped and every choice is lost: the list applies to every administrator again, and an administrator who signs in only through SSO with an off-list address is refused. The way back is `server unlock <email>`, or clearing or extending the list. (src: backend/internal/database/migrations/000089_admin_domain_exemption.down.sql:1) (doc: docs/upgrade-notes-1.3.0.md, section "OIDC and SAML: one rule for who may be linked, and an administrator's way out of a binding")
> [!question] No test pins edge case 11 (the down migration).

## Flows

```mermaid
flowchart TD
  A[SSO sign-in, address a] --> B{List empty?}
  B -- yes --> Z[admitted]
  B -- no --> C{Account is an exempt administrator?}
  C -- yes --> Z
  C -- no --> D{Domain of a is on the list?}
  D -- yes --> Z
  D -- no --> R[domain_not_allowed]
```

Caption: The allowed-domain decision for one SSO sign-in. (src: backend/internal/domain/user/federation.go#AdmitsDomain) (src: backend/internal/domain/user/service.go#IsEmailDomainAllowed)

```mermaid
flowchart TD
  S[Save list L or end an exemption] --> E{L empty?}
  E -- yes --> OK[no answer, applied]
  E -- no --> F{Any active administrator able to sign in afterwards?}
  F -- none --> X[400, nothing written]
  F -- some --> G{Any non-exempt SSO administrator off L?}
  G -- yes --> W[200 warning naming them, applied]
  G -- no --> OK
```

Caption: What the guard does with a list save or an exemption clear. (src: backend/internal/server/handler_admin_sso_guard.go#domainListGuard)

## Interfaces

### REST

| Method | Path | OpenAPI operationId | Who may call |
|---|---|---|---|
| PUT | `/api/v1/admin/users/{id}/domain-exemption` | `adminSetDomainExemption` | administrator, signed-in session, fresh proof; never on your own account; no API key or OAuth client |
| PATCH | `/api/v1/admin/settings` | see [[settings]] | administrator; `allowed_email_domains` is a step-up key, so a fresh proof |
| GET | `/api/v1/admin/users`, `/api/v1/admin/users/{id}` | see [[users-and-user-management]] | administrator; carry `domain_exempt` |

(src: docs/api/openapi.yaml#adminSetDomainExemption)

### MCP tools

Not applicable: no MCP tool reads or sets the list or the exemption, and the MCP user views do not carry `domain_exempt`.

### UI

`frontend/src/pages/admin/UserDetailPage.tsx` (the checkbox, the confirmation, the warning, the badge), `frontend/src/pages/admin/UsersPage.tsx` (the badge), `frontend/src/pages/admin/settings/sections/AllowedDomainsSection.tsx` (the list). (src: frontend/src/api/admin.ts#setDomainExemption)

![Exempt from the allowed-domain list checkbox on an administrator's user page, ticked, with text saying this administrator can sign in through SAML or OIDC with an address not on the allowed domains, for a break-glass account, and that changing it asks you to confirm your identity](../../assets/screenshots/63-admin-user-domain-exempt.png)

*Screen: the exemption checkbox on another administrator's user page, signed in as Alex Rivera (admin), extras seed. Shot 63-admin-user-domain-exempt.png, captured at 7ca7e671078d.*

## Configuration

`allowed_email_domains` (default: not set, read as empty, so unrestricted) ([[settings-keys]]); `self_signup_enabled` and `open_registration_enabled` interact with it for signup only ([[self-service-signup]]). No environment variable.

## Events and audit

`user.domain_exemption_changed` (actor the administrator, `before` and `after` `domain_exempt`, written in the change's transaction); `user.role_changed` carries `domain_exempt` in `before` and `after` when a demotion dropped an exemption. No outbox event. (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption)

## Security notes

- The list is a gate: nothing here can admit an address whose domain is not on it, other than the explicit exemption of an administrator. (src: backend/internal/domain/user/service.go#IsEmailDomainAllowed)
- Setting the exemption widens who can sign in, so it is session only, step-up, and never on your own account (a compromised administrator cannot exempt themselves). Clearing it can strand someone, so it runs the guard. (src: backend/internal/server/handler_admin_domain_exemption.go#Server.handleAdminSetDomainExemption)
- Every administrator that existed at upgrade is exempt, so the upgrade locks nobody out; an exemption you do not need is a door the list does not close, so review the exemptions after upgrading. (spec: DESIGN.md, section "Who may be linked to a single sign-on identity")
- An administrator is never linked by address, so an exempt administrator's address cannot be used by another IdP identity to take the account over. (src: backend/internal/domain/user/federation.go#linkRefusal)

## Tests that pin it

- `backend/internal/domain/user/domain_exempt_test.go#TestAdmitsDomain`, `#TestSetDomainExemption`, `#TestSyncKnownIdentity_ExemptAdministrator`.
- `backend/internal/domain/user/sso_guard_test.go#TestStrandedAdmins_CountsTheDomainList`, `#TestDomainExcludedAdmins`.
- `backend/internal/database/migration_000089_domain_exempt_test.go`: the backfill, the fresh install, the CHECK.
- `backend/internal/server/handler_admin_domain_exemption_test.go`: the route, every refusal, the guard, the view.
- `backend/internal/server/handler_admin_domain_guard_test.go`: the list save guard.
- `frontend/src/pages/admin/settings/sections/AllowedDomainsSection.test.tsx`: the list shown and saved the same with sign-up off and on, and the step-up lock.
- `frontend/src/pages/admin/user-domain-exemption.test.tsx`: the exemption help text names the list.
- `backend/internal/server/handler_oidc_domain_exempt_test.go`: the OIDC pre-check.
- `backend/internal/server/sso_parity_test.go#TestSSOParity_SignIn`: the list and exemption rows for both providers.

## Rebuild checklist

- [ ] C1 tables listed and linked
- [ ] C2 routes listed with operationId and who may call
- [ ] C3 MCP twins: none
- [ ] C4 settings key linked
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit actions listed
- [ ] C7 UI pages named
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0029-last-admin-credential-guard]] (the same family of guard)
- [ ] C10 open questions flagged
- [ ] C11 facts stated, not only cited
- [ ] Migration 000089 backfills existing administrators and adds the CHECK; a fresh install exempts nobody
- [ ] A role change clears the flag in the same statement
- [ ] The save guard and the clearing guard share `domainListGuard`

## Open questions

> [!question] See the callout under edge case 11 (the down migration is not tested).
