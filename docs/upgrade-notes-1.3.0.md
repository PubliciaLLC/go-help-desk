# Upgrade Notes for v1.3.0: API, Integration and Admin Changes

These notes cover the API, integration and admin changes in this release. They are not the complete list of what is new: the website upgrade page is. Start with the **Operator checklist**, and read **Breaking changes** before you upgrade: they list what existing scripts, integrations and receivers will see fail or change. **Security** lists the fixes that make the upgrade advisable. **New features** and **Changed behaviour** describe the rest, and **Upgrade steps** (at the end) gives the order to work in. The complete upgrade page, including the changes to the web interface, is on the website: https://gohelpdesk.org/docs/upgrading-1.3.0.

## Operator checklist (upgrading from 1.2.x)

The things to do or check, in order. The linked sections have the commands and the detail.

### Before (with 1.2 still running)

- [ ] `BASE_URL` in `docker/.env` is exactly what people type (scheme, host, port), or nobody can sign in. A proxy must pass `Origin` through and add no `Bearer` header. [Address check](#first-base_url-must-be-exactly-the-address-people-type-from-12)
- [ ] Get the 1.3.0 files (`git fetch --tags && git checkout v1.3.0`; nothing restarts). The Compose file now pulls a published image instead of building. [Upgrade steps](#upgrade-steps)
- [ ] Run `docker compose run --rm --no-deps app email-twins`. Exit status 1 means 1.3.0 will not start until you resolve the pairs it lists. [Email case](#email-addresses-ignore-case-from-12)
- [ ] See whose API keys the upgrade deletes for good (deleted, disabled and requester owners), and move those scripts. [Key query](#keys-follow-their-owner-the-cleanup-the-cap-and-the-names-from-12-unless-marked)
- [ ] Check scripts, webhook receivers and MCP clients: requests that 1.2 accepted are now refused, and some answers changed. [Breaking changes](#breaking-changes-read-first)
- [ ] SAML: an `https` metadata URL must not redirect to `http`; the response needs an audience and bearer confirmation. [Metadata URL](#saml-the-identity-providers-metadata-url-must-be-https-from-12), [audience](#saml-the-assertion-must-name-this-help-desk-as-its-audience-from-12)
- [ ] Single sign-on: make sure at least one administrator can sign in with a password. [Confirm it's you](#confirm-its-you-fresh-proof-for-actions-that-make-credentials-from-12)
- [ ] Single sign-on: check the allowed-domain list (SAML sign-ins are now held to it) and, for an `https` OIDC issuer, that discovery names only `https` endpoints. [Linking rules](#oidc-and-saml-one-rule-for-who-may-be-linked-and-an-administrators-way-out-of-a-binding), [OIDC](#oidc-an-https-issuer-a-save-that-must-load-an-hourly-retry-and-the-redirect-url)
- [ ] SAML: The identity provider must send an authentication time and ask again when told to, or a confirmation through SAML is refused. Keycloak: version 26.8.3 or later, client setting *Include AuthnStatement* on. Okta: *Honor Force Authentication* set to Yes. [Confirm it's you](#confirm-its-you-fresh-proof-for-actions-that-make-credentials-from-12)
- [ ] SAML: after the upgrade, turn on signed sign-in requests and have the identity provider require them. Until then SAML cannot be used to confirm it's you. [Signed requests](#saml-signed-sign-in-requests)
- [ ] Email: a relay without STARTTLS or AUTH that worked before may now fail. [SMTP rules](#email-smtp-encryption-and-setup-rules)
- [ ] Warn people: anyone with an authenticator app is now always asked for it, including in browsers already signed in. A sole administrator who has lost the app runs `docker compose exec app /app/server reset-factors <email>` after the upgrade. [Second step](#a-second-step-you-have-set-up-is-always-asked-for-from-12)

### During

- [ ] Stop every 1.2 replica (`docker compose stop app`) and back up the database. Keep `SESSION_SECRET` backed up apart from it. [Secrets at rest](#secrets-at-rest-back-up-session_secret-and-changing-it-now-needs-a-command-new-in-130)
- [ ] Virus scanning is now opt-in. To keep it, set `CLAMAV_ADDR=tcp://clamav:3310` and `COMPOSE_PROFILES=antivirus` in `docker/.env`. [Antivirus](#antivirus-scanning-banner-for-offline-policies)
- [ ] Behind a reverse proxy, set `TRUSTED_PROXIES` to your proxies only; serve any `/.well-known/` files from the proxy. [Variable](#trusted_proxies-api-hardening), [paths](#what-a-12-install-sees-from-12)
- [ ] Anything that reaches Postgres from another host stops working: the port is now published on `127.0.0.1` only.
- [ ] Own Compose file or service definition: pass the server no extra arguments, add `stop_grace_period: 30s`, and make `ATTACHMENT_DIR` writable by 100:101. [Arguments](#the-server-refuses-command-line-arguments-it-does-not-know), [storage](#attachment-storage-check-attachment_dir)
- [ ] Check the attachment disk has more than 1 GiB free (a tenth of a disk under 10 GiB): below that uploads stop. [Uploads](#uploads-are-limited-and-keep-free-disk-space)
- [ ] Start with `docker compose up -d` and let the migrations finish; do not kill the server. [Upgrade steps](#upgrade-steps), [if interrupted](#if-an-upgrade-was-interrupted)

### After

- [ ] Sign in as an administrator and read the server problems bar at the top of every page. [New warnings](#new-security-warnings)
- [ ] Staff email and SLA alerts start off: turn them on when ready. [Staff email](#staff-email-about-tickets-441), [SLA alerts](#sla-breach-and-at-risk-alerts-670)
- [ ] Guest uploads are now off: turn them on if guests need to attach files. [Guest uploads](#guests-can-no-longer-upload-until-you-turn-it-on-445)
- [ ] Within 30 days of first start (the default), have non-administrators who rarely sign in do so, or reset their password later. [Old password hashes](#old-password-hashes-must-be-reset-after-30-days-453)
- [ ] Rolling back is manual and loses data; decide early. [Rolling back](#rolling-back-to-120)

## Breaking changes (read first)

Each item below either makes a request that used to succeed fail, or changes what a script, receiver or user sees. The sections that follow give the detail and the fix.

### API hardening: the address check, fresh proof, and what keys can no longer do (read this one first)

1.3.0 closes the gaps five independent reviews found between what a person's browser may do and what an API key, OAuth client, script or another web page could do with the same access. The rule behind every change here: **a key, a client, a script or an MCP call never sees or does more than the person it acts for could in their own browser session.** The full specification is *API → API hardening (1.3.0)* in `docs/DESIGN.md`.

Each bullet below is marked so you can tell who is affected:

- **From 1.2.** A 1.2.x install that upgrades meets this.
- **Beta only.** The behaviour exists only in 1.3.0 beta builds, which never shipped as a release. If you never ran a beta, ignore these; if you did, they replace what the beta did.

#### First: `BASE_URL` must be exactly the address people type (From 1.2)

**Every browser write whose origin is not `BASE_URL`'s origin is refused, sign-in and first-run setup included.** The check (`originGuard`) is on all of `/api/` as well as `/mcp` now. The MCP routes already did it (see *MCP: Requests From Another Origin Are Refused (#460)*).

An install whose `BASE_URL` is not what people type in the address bar is **locked out the moment it upgrades**: browsers send `Origin` on a sign-in `POST`, the server compares it with `BASE_URL`, and nothing inside the application can fix that. Check this before you start:

- `BASE_URL` is the scheme, host and port the browser's address bar shows, character for character. `http://localhost:8080` reached as `http://helpdesk:8080` fails; so does `http://help.example.com` for people who type `https://help.example.com`. The default port may be left off (`https://help.example.com` and `https://help.example.com:443` are the same origin); any other port must be there.
- **Behind a TLS proxy, `BASE_URL` is `https://…`**, because that is what the browser's address bar says, whatever the proxy speaks to the app.
- **A proxy must not add or rewrite `Origin`.** Pass it through untouched.
- **An `https` `BASE_URL` turns on HSTS** (`Strict-Transport-Security: max-age=31536000`) on every response, the web page included. Once a browser has seen it, going back to plain `http` on that host locks that browser out for up to a year. Be sure of `https` before you set it.
- A request with **no** `Origin` and no `Sec-Fetch-Site` (`curl`, SDKs, a cookie-jar script, Node or Python HTTP clients, CI) is not affected. A script that **sends its own `Origin`** must send `BASE_URL`'s. A browser tool on another web page, or one that sets `Sec-Fetch-Site: cross-site` or `same-site` on a `POST`, `PATCH`, `PUT` or `DELETE`, is refused. One exemption: the SAML sign-in form that your identity provider posts to `POST /api/v1/auth/saml/acs` from its own origin, and the single-logout landing `POST /api/v1/auth/saml/slo` (see *SAML and sign-in settings*).
- The refusal is `403 origin_not_allowed`, and **its message names both origins**: "This request came from `<what the browser sent>`, but this help desk is configured as `<BASE_URL's origin>`. If that is not the address in your browser, the administrator must set BASE_URL to it." The sign-in page and the setup page show that text as it is. The server also logs a `WARN` naming both (at most once a minute per received origin), and at start it logs one line, "browser requests are accepted only from … (BASE_URL)".
- Once someone can sign in from the right address, the server problems bar at the top of every page (administrators only) lists up to five refused origins from the last 24 hours with counts (`origin_refused`; see *New security warnings* below). What it shows is what the browser sent, not something the server has verified.
- If you are locked out: set `BASE_URL` in `docker/.env` to the address you type and run `docker compose up -d` again. The server needs no other change.

#### Before you upgrade (From 1.2 unless marked)

1. **Check `BASE_URL`** (above).
2. **If you use SAML with a metadata URL, check that the URL does not redirect to `http`.** Run `curl -sSL -o /dev/null -D - "<your metadata URL>"`, which sends a GET like the server and prints the headers of every hop, and look for any `http://` Location header, in any letter case. Any such header is the problem: on 1.3.0 an `https` metadata URL that redirects to `http` stops loading, at start-up as well as on save, and SAML sign-in stays unavailable after the first restart until an administrator fixes the URL. Before you upgrade, change the URL to the final `https://` address (or paste the metadata XML). Who can still sign in in the meantime depends on "Require SAML"; see *SAML: the identity provider's metadata URL must be https* below.
3. **If your administrators sign in only through single sign-on, make sure before you upgrade that at least one administrator account can sign in with a password.** 1.2 has no passkeys, and no screen where a person without a password can add an authenticator app. After the upgrade, adding either one needs a proof of identity from the last 15 minutes (see *Confirm it's you*), and an administrator whose identity provider does not send the time of authentication cannot give one. The way out is then another administrator, or the operator running `server unlock <email>` on the server. The notice on that person's Account page ("Add an authenticator app or a passkey, so you can confirm it's you if your identity provider is unavailable") shows the same circle after the upgrade: it asks for something the person may be unable to do. Do it beforehand.
4. **Run the key query** (below) to see whose API keys the upgrade deletes, and move those scripts to an account that keeps its keys.
5. **Stop every 1.2 replica before the first 1.3.0 one migrates** (migration 000073, below). Two versions must not serve at once across it.
6. **List your own reverse proxies** in `TRUSTED_PROXIES` if you want per-address limits to see real clients (below), and set `SETUP_TOKEN` if the install is not yet configured and reachable. Without it behind a proxy, everyone signing in shares one quarter of the password-check turns.
7. **Run `email-twins` with the new image against the current database, before you upgrade** (*Email addresses ignore case*, below): `docker compose run --rm --no-deps app email-twins`. It writes nothing and runs on the old schema. **Exit status 1 means the upgrade will not start** until each pair it lists as `BLOCKS UPGRADE` is resolved. It prints, under each such account, the two commands that resolve it: `email-twins rename <user-id> <new-address>` and `email-twins retire <user-id>` (the same image and database; a dry run until you add `--confirm`). You name the account; nothing chooses for you. The web UI of the version you run now still works as the alternative. Without the image: `SELECT lower(email), count(*) FROM users WHERE deleted_at IS NULL GROUP BY 1 HAVING count(*) > 1;` (no rows is good).
8. Read the rest of this section against your scripts and receivers.

#### What an existing install or script sees (From 1.2 unless marked)

- **First, the address.** See above.
- **(Beta only.) A passkey sign-in lasts the full seven days.** In the betas, a sign-in finished with a passkey ended after 5 minutes (15 when it was finished by registering the first one).
- **A session ends seven days after you sign in.** Confirming who you are, changing a factor or your password, or starting single sign-on again while signed in used to start a new seven days; now only a sign-in does.
- **A JSON body without `Content-Type: application/json` is `415 unsupported_media_type`.** `curl -d` sends `application/x-www-form-urlencoded`; add `-H 'Content-Type: application/json'`. The web app always sends it.
- **An unknown or misspelt field is `400 unknown_field`** naming it, nested objects included; before it was ignored. Anything after the first JSON value is `400`. A value of the wrong type is `400` naming the field.
- A bad `limit` or `offset` on `GET /tickets` and `GET /admin/audit` is `400 invalid_limit` or `invalid_offset` (not a whole number, `limit` below 1, `offset` below 0), not the first page. A `limit` above the maximum is still clamped.
- **`GET /admin/users` without `page` answers 50 rows**, not 200, and always sends `X-Total-Count`; ask for `page` and `per_page` (up to 200) to read more.
- **Every refusal under `/api/` and `/mcp` is the same JSON envelope** `{"error":{"code","message"}}` as `application/json`, the authentication middleware's included (before, some were plain text). An unknown path is `404 no_such_route` (`not_found` stays for a thing you named that is not there); a wrong method is `405 method_not_allowed` with a JSON body and the `Allow` header, still one line per method. Exceptions, all plain text: a missing logo or icon file, and a SAML sign-in request the library cannot build (`/auth/saml/login`, `/auth/saml/complete`).
- A JSON body over 1 MiB is **`413 request_too_large`**, not `400`.
- **A second SLA policy for one priority and category ("any" included) is `409 policy_exists`.** Duplicates you already have are kept and can be edited, and the one with the lowest id applies, which may differ from the one that applied before (that choice was not fixed). List them with `SELECT priority, category_id, array_agg(name ORDER BY id) FROM sla_policies GROUP BY 1, 2 HAVING count(*) > 1;` (the first name in each row applies). To resolve one, delete the extra policy, or, when tickets were measured against it (it cannot be deleted), move it to another pair or give both the same targets.
- Adding a tag to a ticket answers `500 internal_error` for a failure that is not the caller's, not `500 add_failed` with the database's message. An **empty tag name is `400 bad_request`** (it was a `500`).
- A `sort_order` outside the 32-bit range (-2147483648 to 2147483647) on a category, type, item, custom field, field attachment or status is `400 bad_request`; before it was stored wrapped round to a different number (#581).
- **Keys can no longer** write settings or statuses, upload or delete the logo or the site icon, delete OAuth clients, install plugins, list a person's passkeys, re-check a file's reputation, or create or edit webhooks; the category catalogue and webhook redelivery need `tickets:read`; a key reads webhook addresses masked. Detail under *What keys and clients can no longer do*.
- **A key whose owner was demoted, disabled or deleted is gone**, and the upgrade deletes the ones that already were, one audit entry per account. See *Keys follow their owner*.
- **Sensitive actions ask a person to confirm it is them** if their last proof is older than 15 minutes (`403 reauth_required`). Scripts that use a cookie jar for more than 15 minutes must call `POST /api/v1/me/reauth` first. See *Confirm it's you*.
- **Webhook receivers keep their signature header and may move to V2**, after which they should require it. See *Webhook signatures*.
- **OAuth clients may use form encoding, HTTP Basic and `scope`; JSON still works.** See *The OAuth token endpoint*.
- Every `/api/`, `/mcp` and `/oauth/` response carries `Cache-Control: no-store`; an https `BASE_URL` adds HSTS. See *Headers*.

#### What keys and clients can no longer do

Reading with the right scope is unchanged for every route in this list. Where a route says "session only", an administrator's key that holds the route's scope answers `403 session_required`, an unknown body included. An administrator's key that never held the route's scope (every new key, for `settings:write`, which is no longer offered) answers `403 insufficient_scope` first, and a staff member's key answers `403 forbidden` on every `/admin` route, because the role check runs before the scope. An OAuth client answers differently, by where the route is. Its service user is staff or user, never an administrator. A route under `/admin` checks the administrator role first, so there an OAuth client answers `403 forbidden`, before any scope or session check. The session-only routes of this list that are not under `/admin` are `GET /me/api-keys`, `DELETE /me/api-keys/{id}` and the attachment re-check (`POST /tickets/{id}/attachments/{attachId}/reputation`). On the two `/me/api-keys` routes an OAuth client answers `403 session_required`. On the re-check it is refused in this order: `403 insufficient_scope` without `tickets:write`, `404 not_found` for a ticket it cannot see, `403 forbidden` when its service user is a `user`, and `403 session_required` when its service user is staff and it holds `tickets:write`. All of these are refusals, and none is a way in.

- **(From 1.2.) Instance configuration is a person's.** Session only: `PATCH /admin/settings` (so no setting at all, `site_name`, `ticket_prefix`, the SLA switches, the reopen settings, the staff email overrides and `post_upgrade_130_seen` included; it answers before the body is read); `POST` and `DELETE /admin/settings/logo`; `POST`, `PATCH` and `DELETE /admin/settings/icon` (the icon routes are beta only; before, a key with the settings scope "may call them, as for the logo"); `POST /admin/statuses`, `PATCH` and `DELETE /admin/statuses/{id}`; `POST /admin/plugins` (install; enabling and removing still accept a key). A script that sets these must stop, or a person does it in the browser.
- **(From 1.2.) `settings:write` is no longer offered.** `GET /admin/scopes` omits it and a new key that asks for it is `400 invalid_scope`. A key that already holds it keeps working and opens nothing. `users:write` was retired the same way earlier (see *API keys and OAuth clients can no longer do what only a person should (#450)*).
- **(From 1.2.) `DELETE /admin/oauth-clients/{id}` is session only.** A key still lists clients.
- **(From 1.2.) Webhooks.** `POST /admin/webhooks` and `PATCH /admin/webhooks/{id}` are session only. A key still lists hooks, reads delivery history, redelivers and deletes. To migrate a script: an administrator creates or re-points the hook once on the Webhooks page, and the script keeps the id and stops calling `POST` and `PATCH`. A key that holds `webhooks:write` and edits a paused hook used to get `403 webhook_paused`; it now gets `403 session_required` (an administrator's key without that scope gets `403 insufficient_scope`, and a staff member's key `403 forbidden`). `409 webhook_paused` on redeliver is unchanged. 1.2 did not record which key made a hook, so none of its hooks is tied to a key; a hook a key made in a 1.3.0 beta keeps working and keeps its tie (below).
- **(Beta only.) Redelivery (`POST /admin/webhooks/{id}/deliveries/{delivery}/redeliver`) needs `tickets:read` as well as `webhooks:write`**, otherwise `403 insufficient_scope` naming the missing scope: resending ticket data is reading it.
- **(Beta only.) `POST /tickets/{id}/attachments/{attachId}/reputation` (re-check) is session only**, for a key and for an OAuth client: it spends the operator's reputation-provider allowance.
- **(Beta only.) `GET /admin/users/{id}/passkeys` is session only.**
- **(From 1.2.) The catalogue needs `tickets:read` from a key or client.** `GET /categories`, `/categories/{id}/types` and `/…/items` answer `403 insufficient_scope` without it. On an instance that accepts guests, the same request with no credential at all still answers `200`: a key without the scope is refused where an anonymous caller is served.
- **(From 1.2.) A webhook address is a secret to a key.** Every webhook response carries `url_masked` (scheme, host and port, then `/…` when anything follows; userinfo is dropped). `url` is sent to a signed-in session only. A script that reads `url` with a key must switch to `url_masked`, or match on `id`.
- **(Beta only.) Requesters can list and revoke keys left on their account** (`GET /me/api-keys`, `DELETE /me/api-keys/{id}`) and never create one. `GET /me` no longer tells a requester `can_create_api_keys` or `api_key_max_lifetime_years`.
- **(From 1.2.) A named credential is the only credential.** A request that sends `Authorization: ApiKey …` or `Authorization: Bearer …` is judged by that credential alone, even if the browser also holds a session. **A reverse proxy that adds a `Bearer` header to the requests it forwards signs every browser user out**: stop it doing that for this application. `Authorization: Basic` from a proxy (nginx `auth_basic`, an SSO proxy) does not change anything: the session still counts.
- **(Beta only.) The administrator's view of a user no longer returns `theme`** (a person's display choice, shown only on their own `/me`), and `PATCH /admin/users/{id}` refuses a `theme`.
- **MCP.** The tools use `tickets:read` and `tickets:write` only. None of them has a twin among the routes above that became session only.

#### Confirm it's you: fresh proof for actions that make credentials (From 1.2)

A session lasts seven days, so a borrowed one could mint an API key that outlives it by years. These actions now ask for a proof of identity from the **last 15 minutes**, a password, an authenticator code, a passkey, or a fresh sign-in through the identity provider, otherwise `403 reauth_required` ("Confirm it's you to continue."). The web app shows a "Confirm it's you" dialog and sends the action again by itself (after single sign-on, the person returns to the page and presses the button again). Actions that only take access away from someone else (revoking a key, disabling an account) never ask.

**Twenty-six routes always ask:**

- `POST /me/api-keys`, `POST /admin/api-keys` (create a key);
- `POST /admin/oauth-clients`, `POST /admin/oauth-clients/{id}/rotate-secret`;
- `POST /admin/users`, `POST /admin/users/{id}/password`, `DELETE /admin/users/{id}/passkeys/{credId}`;
- `DELETE /admin/users/{id}/sso-binding` (clear an account's single sign-on binding; asks every time, and not through the identity provider), `PUT /admin/users/{id}/domain-exemption` (exempt an administrator from the allowed-domain list, or end it);
- `PUT /admin/saml`, `PUT /admin/oidc`, `PUT /admin/email-templates/{name}`;
- `PUT` and `DELETE /admin/email/smtp` (the outgoing-mail server), `PUT /admin/email/sending` (the Send email switch) and `POST /admin/email/smtp/test` (a test send through it);
- `DELETE /admin/saml/links`, `DELETE /admin/oidc/links` (clear the links to an earlier provider; these ask every time, and not through the identity provider);
- `POST /admin/webhooks`, `POST /admin/webhooks/{id}/reapprove`;
- `POST /me/mfa/enroll`, `POST /me/mfa/enroll/confirm` (authenticator app, start and confirm);
- `POST /me/passkeys/register/start`, `POST /me/passkeys/register/finish`, `DELETE /me/passkeys/{id}`;
- `POST /connect/approve` (allow an AI assistant to act as you: see *MCP connections*). Disconnecting apps never asks, for yourself or for others.

**Three ask for some bodies:**

- `PATCH /admin/users/{id}` when it changes `role` or `email`, sets `reset_mfa: true` or sets `disabled: false` (re-enabling). Renaming and disabling never ask.
- `PATCH /admin/webhooks/{id}` when it changes `url`, or sends `enabled: true` for a hook that is switched off.
- `PATCH /admin/settings` when the body names one of the **32 step-up settings**: `saml_enabled`, `saml_metadata_url`, `saml_metadata_xml`, `saml_cert_pem`, `saml_key_pem`, `saml_mfa_profile`, `saml_sign_requests`, `saml_auth_time_attribute`; `oidc_enabled`, `oidc_issuer_url`, `oidc_client_id`, `oidc_client_secret`, `oidc_redirect_url`, `oidc_mfa_profile`; `mfa_enabled`, `mfa_enforced_roles`, `passkey_required_roles`; `allowed_email_domains`, `self_signup_enabled`, `open_registration_enabled`; `staff_can_create_api_keys`, `api_key_max_lifetime_years`, `password_rehash_grace_days`; `trusted_networks`; `audit_retention_days`; and the settings that decide what the instance accepts and keeps: `attachment_scan_address`, `attachment_scan_policy`, `attachment_infected_handling`, `attachment_mismatch_handling`, `attachment_allowed_types`; and the two that decide whether people may hand their account to an AI assistant, `mcp_connections_enabled` and `mcp_connection_redirect_hosts`. (The four upload-safety settings ask because a stale session that cannot move the scanner's address must not be able to switch scanning off, `wrap` a mismatch or allow `.exe`, `.html`, `.svg` and `.js`.) `GET /admin/settings/policy` lists them. The After-upgrade page saves `staff_can_create_api_keys`, so **the first screen an upgraded administrator sees may ask.**

What else to know:

- **Sessions open before the upgrade carry no proof**, so they are asked once, the first time they reach one of these. Nobody is signed out and nothing is lost.
- **Scripts that sign in with a cookie jar and run longer than 15 minutes** must call `POST /api/v1/me/reauth` with `{"password": "…"}` first (it answers `204` and refreshes the proof), or sign in again per job. A wrong password is `400 invalid_current_password`, and counts against the same budget as a wrong password on `PATCH /me/password`. An account with no password gets `409 no_password`; one that may not sign in with a password gets `403 password_not_allowed`. **A script using an API key is never asked** (it cannot reach these routes at all).
- **Enrolling a second factor never refreshes the proof**, so a factor added from a borrowed session is no way to make one.
- **SAML: an ordinary sign-in is no proof.** A SAML user is asked to "Confirm it's you" at the first protected action after signing in. The identity provider must send an authentication time and ask again when told to, or a confirmation through SAML is refused. Keycloak: version 26.8.3 or later, client setting *Include AuthnStatement* on. Okta: *Honor Force Authentication* set to Yes. The hand-over cookie is now host-only, and a sign-in in progress during the upgrade may have to be started again.
- **Single sign-on accounts.** Confirming through the identity provider needs the provider to report when it last authenticated the person (`auth_time` for OIDC, `AuthnInstant` for SAML) and to honour a request to ask again (`prompt=login`, `ForceAuthn`). An OIDC sign-in whose ID token has no `auth_time` carries no proof at all. If your OIDC provider does not send it, add it to the ID token (Microsoft Entra ID v2: an optional claim) or keep an administrator account that can sign in with a password (check this **before the upgrade**). **Not yet verified:** that Entra ID and Google honour `prompt=login` and send `auth_time`. Google ignoring `prompt=login` is the one to watch. This is a manual check to make on your own provider before relying on single sign-on for these actions. An SSO-only account has no non-interactive re-authentication; use a local administrator account for scripted administration.
- **If nobody can confirm,** another administrator can act, or the operator runs `server unlock <email>` on the server (`docker compose exec app /app/server unlock <email>`), which gives the account a one-time password that signs in and proves it.
- The `403` for a stale proof, the `reauth_not_proved` and `reauth_wrong_account` sign-in-page errors, and the "Confirm it's you" dialog are the web app's. Anything that sends the API a request from a script gets the JSON error.

#### Keys follow their owner: the cleanup, the cap and the names (From 1.2 unless marked)

**Migration 000072 deletes API keys, and cannot be undone** (its `down` does nothing). It deletes every key whose owner is deleted, disabled or a requester, and writes one audit entry per affected account: action `api_keys_revoked`, `keys_revoked` (the count), **`key_revocation_reason: upgrade`**, no actor. (The field is `key_revocation_reason`, not a bare `reason`: a shown key is shown for every entity type.) **Run this first to see who is affected:**

```sql
SELECT u.email, count(*) FROM api_keys k JOIN users u ON u.id = k.user_id
WHERE u.deleted_at IS NOT NULL OR u.disabled OR u.role = 'user' GROUP BY 1;
```

A script that uses one of those keys gets `401` after the upgrade. A requester's integration uses an OAuth client whose service user is a requester. The upgrade does not touch staff keys that hold a scope staff are no longer offered (a `users:read` from before #290): they work within their role today and go at that person's next role change, or by hand.

From 1.3.0 on, in the same statement as the change:

- **Disabling** or **deleting** an account deletes all its keys. **Re-enabling does not bring them back**; issue new ones.
- **A role change** deletes the keys the new role could not have been issued (all of them for a requester). Promotion deletes nothing of a key whose scopes are all in the vocabulary; a key holding a scope the table does not list at all goes on any role change.
- Each of these writes an `api_keys_revoked` audit entry with `keys_revoked` and `key_revocation_reason` of `role_change`, `disabled` or `deleted`, with the administrator as the actor, in the same transaction as the change. If the entry cannot be written, the whole change is undone.
- **Webhooks tied to those keys stop** (only hooks a key made in a 1.3.0 beta, so none from a 1.2 install; the paused rule from *Webhooks made by a key stop when the key does*) until an administrator re-approves them or changes the address; re-enabling the owner no longer resumes them. The Disable confirmation on the user page says how many keys go.
- A key whose owner's role may hold none authenticates nobody (defence in depth). Requesters never own keys; an OAuth client acts as its service user at that user's stored role, and a service user set to `user` is a requester's integration.
- **An account holds at most 25 keys, expired ones included.** The 26th create is `409 too_many_keys`; an account already above 25 keeps its keys and cannot add one. Two creates at the same instant can both pass.
- **A key's or OAuth client's name is 1 to 100 characters after trimming**, with no control, format or separator characters (Unicode categories Cc, Cf, Zl and Zp: no newline or escape, no right-to-left override or zero-width space, no U+2028 or U+2029): otherwise `400 invalid_name`. It is stored trimmed; existing names are not re-checked. A scope listed twice is stored once.
- The other refusals a create can make for an owner who changed a moment ago are `400 user_disabled`, `400 requester_cannot_own_key` and `409 conflict` ("try again").
- **(Beta only.)** *Changing someone's role keeps their keys* (under *Staff Can Create Their Own API Keys (#450)*) was true of the betas and is replaced by the rules above.
- **Sign out everywhere (new).** `POST /me/sessions/revoke` (session only; Account → Sign out everywhere) ends every session the account holds, the caller's included. API keys are not affected. Audited as `sessions_revoked_by_owner`.
- **OAuth client use is visible (new).** Admin → OAuth clients shows a "Last used" column from `oauth_clients.last_used_at` (migration 000074). Clients that existed before the upgrade show "Never used" until their next token.

#### Settings: one table (From 1.2 unless marked)

- Every setting is a row in one table that says who may write it (**session**, **step-up** or **server**) and what the dump shows. No setting is writable by a key. `GET /admin/settings/policy` (`settings:read`) returns `{"step_up": [...], "server_kept": [...]}`; the settings pages say once under their title that changes need a signed-in browser session, and mark each step-up field with a lock.
- **`site_logo_url` is kept by the server** (`password_rehash_started_at` and `update_check_result` too): `400 readonly_setting` if sent, and `GET /admin/settings` no longer returns it. Only the logo upload and delete write it. **`GET /site` reports a logo only when the stored value is the upload's own path** (`/api/v1/logo`, with nothing or a query after it, and no control character or backslash). An external logo URL saved by an earlier release now reads as no logo. It never displayed, because the content security policy blocked it: upload the logo instead.
- **`GET /admin/settings` shows only known settings.** Rows left by old typos or removed features are no longer echoed; they stay in the database. Secrets are reported as `<key>_set` as before.
- Nothing about `settings:write` or a settings key can lift any of this.

#### Webhook signatures: V2 (From 1.2)

Each delivery of a hook that has a secret now also carries two headers:

- `X-GHD-Timestamp: <unix seconds>`;
- `X-GHD-Signature-V2: sha256=<hex HMAC-SHA256 of "<timestamp>.<delivery id>.<raw body>">`, keyed with the hook's secret, where the delivery id is the `X-GHD-Delivery` header.

The old `X-GHD-Signature` and `X-OHD-Signature` sign **the body alone**, so a captured delivery verifies for ever. They are unchanged, so no receiver breaks, and **deprecated**: removed no earlier than 2.0, with notice in the release notes before. **Once your receiver verifies V2, it must require it.** A receiver that falls back to the body-only header when V2 is missing can still be replayed or downgraded by someone who strips the V2 headers.

A receiver verifies V2 like this:

1. Read the raw body bytes before parsing JSON.
2. Require `X-GHD-Timestamp` to be digits only and `X-GHD-Delivery` to be UUID-shaped before computing anything.
3. Refuse a timestamp more than **five minutes** from your clock.
4. Recompute the HMAC over `timestamp + "." + delivery id + "." + body` and compare in constant time.
5. **Deduplicate on `X-GHD-Delivery`.** A retry keeps the delivery id and gets a **new timestamp and signature**, so a repeat is "already processed", not an attack (answer `2xx`). Because the id is under the signature, a replay cannot pass the dedupe with a fresh id. A manual redelivery is a new delivery with a new id.
6. **Rotate secrets by accepting both.** While you change a hook's secret, accept a signature made with either of the two (a delivery retried after the change is signed with the new secret, whatever secret it was first sent with).

Python (Flask):

```python
import hmac, hashlib, time, uuid
from flask import Flask, request, abort

SECRET = b"your-webhook-secret-16+"  # at least 16 characters
MAX_AGE = 300                        # reject timestamps more than 5 minutes from your clock
seen = {}                            # delivery id -> time seen; use Redis or a DB with a TTL in production

app = Flask(__name__)

@app.post("/hook")
def hook():
    body = request.get_data()        # the raw bytes, before any JSON parsing
    ts = request.headers.get("X-GHD-Timestamp", "")
    delivery = request.headers.get("X-GHD-Delivery", "")
    got = request.headers.get("X-GHD-Signature-V2", "")
    # Require V2. Do not fall back to X-GHD-Signature: it signs the body alone
    # and a captured delivery would verify for ever.
    if not (ts.isascii() and ts.isdigit() and got):
        abort(401)
    try:
        uuid.UUID(delivery)          # the delivery id is a UUID
    except ValueError:
        abort(401)
    if abs(time.time() - int(ts)) > MAX_AGE:
        abort(401)                   # stale or from the future
    want = "sha256=" + hmac.new(
        SECRET, f"{ts}.{delivery}.".encode() + body, hashlib.sha256
    ).hexdigest()
    if not hmac.compare_digest(want, got):    # constant time
        abort(401)
    # Replay protection. A retry of the same delivery re-uses the id with a
    # new timestamp, so treat a repeat as "already processed", not as an attack.
    now = time.time()
    for k in [k for k, t in seen.items() if now - t > MAX_AGE * 2]:
        del seen[k]
    if delivery in seen:
        return "", 200               # already handled; acknowledge so it is not retried
    seen[delivery] = now
    handle(body)                     # your code
    return "", 204
```

Node.js (Express):

```js
const crypto = require("crypto");
const express = require("express");

const SECRET = "your-webhook-secret-16+";   // at least 16 characters
const MAX_AGE = 300;                        // seconds
const seen = new Map();                     // delivery id -> time seen; use a store with a TTL in production
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

const app = express();
// Keep the raw bytes: the signature covers them exactly.
app.post("/hook", express.raw({ type: "*/*" }), (req, res) => {
  const ts = req.get("X-GHD-Timestamp") || "";
  const delivery = req.get("X-GHD-Delivery") || "";
  const got = req.get("X-GHD-Signature-V2") || "";
  // Require V2. Do not fall back to X-GHD-Signature: it signs the body alone.
  if (!/^\d+$/.test(ts) || !UUID.test(delivery) || !got) return res.sendStatus(401);
  if (Math.abs(Date.now() / 1000 - Number(ts)) > MAX_AGE) return res.sendStatus(401);

  const want = "sha256=" + crypto.createHmac("sha256", SECRET)
    .update(`${ts}.${delivery}.`).update(req.body).digest("hex");
  const a = Buffer.from(want), b = Buffer.from(got);
  if (a.length !== b.length || !crypto.timingSafeEqual(a, b)) return res.sendStatus(401);

  const now = Date.now();
  for (const [k, t] of seen) if (now - t > MAX_AGE * 2000) seen.delete(k);
  if (seen.has(delivery)) return res.sendStatus(200);   // already handled
  seen.set(delivery, now);
  handle(req.body);                                     // your code
  res.sendStatus(204);
});
```

Other webhook changes:

- **A secret is at least 16 characters** (counted as characters, not bytes) when one is set or changed: `400 secret_too_short`. A blank secret still clears it. A shorter secret stored before keeps working, and the security warnings name such hooks (`webhook_short_secret`) so you can rotate them.
- **The address must not point inside your network.** Besides the ranges 1.2 refused, `0.0.0.0/8`, 6to4 (`2002::/16`) and Teredo (`2001::/32`) are refused, because they can carry a loopback or private IPv4 address (`http://0.0.0.1/`, `http://[2002:7f00:1::]/`). Every address a name resolves to is vetted again when the delivery connects, and redirects are not followed.
- Which changes ask for a fresh proof is listed under *Confirm it's you*. Replacing or clearing the secret, widening `events` to `*` and clearing the filter do not ask: that is deliberate, since none of them opens a channel to a new destination.

#### The OAuth token endpoint (From 1.2)

`POST /api/v1/auth/oauth/token` now works with standard client-credentials libraries unchanged. It stays the client-credentials endpoint (`grant_type` must be `client_credentials`; any other value is `400 unsupported_grant_type`).

- **The body may be `application/x-www-form-urlencoded` (what RFC 6749 and every library send) or `application/json` (what 1.2 documented, still works).** Any other `Content-Type`, or none, is `415`. A form body used to be `400`.
- **HTTP Basic** carries the client's authentication on the form branch (`client_id:client_secret`, each half form-decoded; a malformed header is `401 invalid_client` with `WWW-Authenticate: Basic realm="go-help-desk"`). A `client_secret` in the body beside it is `400 invalid_request`, and so is a `client_id` that differs from Basic's. **On the JSON branch an `Authorization` header is ignored**, so a proxy that guards the site with Basic and adds the header to every request does not break a 1.2 client that sends its credentials in the body. A proxy that adds its own Basic header to every request therefore breaks a client that posts a **form** with its credentials in the body (the header is read as the client's credentials and refused); send that client's credentials as JSON, or do not put Basic auth in front of the token endpoint.
- A form field sent twice is `400 invalid_request`; a form over 64 KiB is `413 request_too_large`; credentials in the query string are ignored.
- **`scope` is honoured**: a space-separated list that must be a subset of the client's scopes (`400 invalid_scope` naming the first that is not), and the token then carries only those. Without it the token carries all of them. A client that sent a `scope` 1.2 ignored now gets a narrower token or a `400`. The response adds `scope` and sends `Cache-Control: no-store` and `Pragma: no-cache`.
- **A client whose service user is disabled or deleted is refused at issuance** (`401 invalid_client`, "this client is switched off"), after the secret is checked, instead of being handed a token every request then refuses.
- A failure to look the client up is a `500`, not a `401`: an outage must not look like a revoked secret.
- Every issuance records `last_used_at` (at most once a minute per client).
- There is **no failure limit** on this endpoint, deliberately: secrets are 256 random bits compared through SHA-256, and a per-address or per-client bucket would let one caller stop every integration's token refresh.

#### Client addresses and rate limits (From 1.2; the variables are new)

- **`TRUSTED_PROXIES`** (see *New Environment Variables*). **List only your own proxies**, or those whose clients you do not trust to name an address. With it empty, nothing changes: every address-keyed limit sees the connecting address, which behind a reverse proxy is the proxy, so every visitor shared one bucket per route and one client could stop signup, guest submission and password reset for everyone. With it set, the server reads `X-Forwarded-For` (every line of the header, from the right, skipping your proxies) to find the real client. An entry with a port (`1.2.3.4:5678`) or in brackets (`[2001:db8::1]:443`) is read correctly. Only `X-Forwarded-For` is read.
- **`ACTOR_RATE_LIMIT_PER_MINUTE`** (see *New Environment Variables*): a per-person limit on writes. A **bulk script that writes more than 300 times a minute through one account needs it raised or set to 0.**
- **Every per-address budget counts an IPv6 client by its /64, as the OAuth limits do.** That covers signup, verify-email, the guest form, field lookup, follow-up and resend, and forgot and reset password. A whole /64 shares one bucket, as a NAT'd IPv4 office already does. Live counters reset once at upgrade, which costs at most one minute of budget.
- **The public forms mail one address at most 10 times an hour each** (new in 1.3.0): signup, a new guest ticket, and a guest link resend. Answers do not change, and a guest ticket is still filed.
- **A guest's own link replies at most 20 times an hour per ticket** (`guest-reply`, new in 1.3.0; 1.2 had no limit here). The 21st is `429 rate_limited` with Retry-After, and it is still counted, so a client that keeps retrying stays refused until the hour's window opens again. A reply refused for its body is not counted.
- **A signed-in requester replies at most 20 times an hour per ticket** (`requester-reply`, new in 1.3.0; 1.2 had no limit here), over REST and MCP together, whichever credential (session, API key, OAuth connection). The 21st is `429 rate_limited` with Retry-After, and it is still counted. Staff and copy recipients are not limited by it, and a reply refused for its body is not counted. A requester-side script or agent that posts more than 20 replies an hour on one ticket will be refused.
- **New address limits:** `GET` and `POST /auth/verify-email` are limited per address (`429 rate_limited` with `Retry-After`; the same figure as the other forms, `AUTH_RATE_LIMIT_PER_MINUTE`), and `POST /me/reauth` shares the change-password budget. `GET /auth/oidc/login` has **no** per-address limit: it is every OIDC user's sign-in and would refuse a whole organisation behind a NAT.

#### First-run setup, signup links and password reset (From 1.2)

- **Setup is one transaction.** Two `POST /setup` requests at the same moment make one administrator; the other gets `409 already_configured`. A failed setup leaves nothing behind.
- **`SETUP_TOKEN` (optional).** With it set, `POST /api/v1/setup` needs the same value in `setup_token` (or answers `403 setup_token_invalid`), `GET /api/v1/setup/status` reports `token_required: true` and the setup page asks for it. **A script that creates the first administrator must send it when it is set.** **The server refuses to start with a `SETUP_TOKEN` shorter than 16 characters.** Unset, setup is as before: whoever reaches the port first becomes the administrator, so finish setup before you expose an unconfigured instance.
- **Mailed links carry their token after the `#`** (`/verify-email#token=…`, `/reset-password#token=…`), which a browser does not send to a server, and the lookup takes it in the `X-Verification-Token` header. Links already mailed keep working.
- **A signup link is a 256-bit token, stored only as a hash** (migration 000073). It is made when the mail is sent, and asking for a new link (or a worker retry) stops the older one at once. A script that read `pending_registrations.token` reads `NULL` for every signup made after the upgrade; the token exists only in the mail. **Links mailed before the upgrade keep working for their 24 hours**, through a fallback that is removed after 2027-01-31.
- **`GET` and `POST /auth/verify-email` are limited per address** (above).
- **Password reset.** A made-up reset link is refused before the password is hashed. No change for a real link.
- **SAML.** Identity-provider metadata fetched from a URL is refused over **4 MiB**, with an error naming the limit. A POST to the ACS over **256 KiB** is refused like any other failed response (a `303` to `/login?error=saml_refused`). A refused response is logged as one WARN line with its reason (at most 200 bytes), no longer as the whole response at INFO; a log alert that matched `received invalid saml response` must match `SAML sign-in refused`.
- **OIDC.** A discovery document or key set over **1 MiB** is refused; the provider is not loaded (or a sign-in fails) and the server log names the limit.

#### Headers (From 1.2)

- **`Cache-Control: no-store`** on every `/api/`, `/mcp` and `/oauth/` response unless the handler sets its own (the logo keeps five minutes). An attachment download is `private, no-cache` instead of `private, max-age=3600`, so a person whose access was removed is not served the file from cache for an hour.
- **HSTS** (`max-age=31536000`) on every response, the web page included, when `BASE_URL` is `https`.
- **The session cookie value is no longer written to the debug log.**
- A stale `ohd_session` cookie in a browser that skipped 1.2 is harmless and expires by itself; the code that cleared it is gone.

#### New security warnings

`GET /api/v1/admin/security-warnings` gains two arrays, always present:

- `origin_refused`: up to five origins refused in the last 24 hours, each `{received, kind, count, last}` where `kind` is `origin` or `fetch_site` (a `Sec-Fetch-Site` of `cross-site` or `same-site`). It is what the server received, not something it verified, kept in memory per process (a restart clears it).
- `webhook_short_secret`: hooks whose stored secret is under 16 characters, each `{id, host}`.

#### Fields the API refuses from now on, and fields it still ignores (From 1.2)

Because the decoder refuses unknown fields, the ones below are listed so a script knows which side it is on.

- **Refused (`400 unknown_field`), because ignoring them hid a mistake:** an unknown email-preference switch on `PATCH /me/email-preferences`; recipient fields (`to`, `recipient`, `email`) on the email-template test send; `theme` on an administrator's `PATCH /admin/users/{id}` (a person's own choice); any key but `theme` on `PATCH /me/appearance`; `revoke_api_keys` on a person's own `PATCH /me/password` (it belongs to the administrator's reset); `expires_at` on `POST /admin/oauth-clients` (a client has no expiry).
- **Still accepted and ignored** (declared so a form or documented behaviour does not become a `400`): the signup form's `password` and `display_name`; the guest create form's `priority`, `type_id` and `item_id` (where the catalogue rules do not read them) and the guest reply's `internal`; a `category_id` in the body of `PATCH /admin/categories/{id}/types/{typeId}` and a `type_id` in the body of the matching item `PATCH`.
- An empty body is `400 bad_request` ("a JSON body is required") except on three routes that read it as `{}`: `PATCH /tickets/{id}`, `POST /tickets/{id}/resolve` and `POST /guest/resend`. Duplicate keys are not detected (the last wins), and keys match declared fields without regard to case; the settings and custom-field-values maps keep their keys exact.
- **Not done, deliberately:** no `ETag`/`If-Match` on `PATCH`. The idempotency key on creates is done for ticket create and reply: see *Safe retries*, below.

#### Migrations in this release (000072 to 000102)

- **000072 `api_keys_owner_cleanup`**: deletes keys of deleted, disabled and requester owners and writes the audit rows (above). **Irreversible**; the `down` does nothing.
- **000073 `pending_registration_token_hash`**: signup links are hashed. The up adds `token_hash` and relaxes the old `token` column. **The down deletes every pending signup made since the upgrade** (the old column cannot hold them), so those people sign up again; accounts already verified are not affected. **Stop every 1.2 replica before migrating:** a 1.2 process cannot read a pending signup written by 1.3.0 (its `token` is NULL) and its links do not open 1.3.0 rows.
- **000074 `oauth_clients_last_used`**: adds the nullable `oauth_clients.last_used_at`. The down drops it.
- **000075 `audit_provenance`**: adds three nullable columns to `audit_log` (`via`, `credential_kind`, `credential_id`), three CHECK constraints and one partial index (`audit_log_credential_idx`, on `credential_id` and `created_at`). **It locks `audit_log` while it runs:** validating the constraints reads the table under an exclusive lock and the index build reads it again under a share lock, which is seconds on a large trail, at start-up before the server answers. Entries written before 1.3.0 keep all three columns null; nothing is back-filled, and a null `via` is never shown as "system". **The down discards every entry's provenance for good.**

- **000076 `mcp_connections`**: four new tables (`oauth_public_clients`, `oauth_grants`, `oauth_authorization_requests`, `oauth_tokens`) for MCP connections (*MCP connections*, below), with their indexes and constraints, and two columns on existing tables: `users.session_epoch` and `sessions.account_epoch` (the security epoch, `bigint NOT NULL DEFAULT 0`; see *MCP connections*). Adding them is a catalogue change (a constant default, no table rewrite) that briefly takes an exclusive lock on `users` and on `sessions`; nothing is back-filled. The down first deletes every session whose epoch is not its account's (a session a recovery ended, which only the epoch kept dead), then drops the two columns and the four tables, which ends every connection and forgets every registered app; the settings rows (`mcp_connections_enabled`, `mcp_connection_redirect_hosts`) are left, as 000052 and 000067 leave theirs. **It comes after 000072 to 000075 and must never be applied before them** (the runner never applies a version below the one a database is already at). While it was unreleased it was edited in place (the `oauth_grants.redirect_uri` column and its checks, and the two epoch columns, were added): **a database that ran an earlier build's 000076 must be recreated or restored**, and the test suite refuses one.

- **000077 `totp_last_step`**: adds the nullable `users.totp_last_step`, the time step of the last TOTP code the account accepted. Nothing is back-filled, so no row is rewritten. See *A TOTP code is accepted once (S-21)*.

- **000078 `secrets_at_rest`**: adds the single-row table `secret_key_check` (the canary that proves the key) and `users.mfa_fp`, the TOTP fingerprint, backfilled over the plaintext secret so no TOTP session is restricted by the upgrade. The up does not seal anything itself: the first start seals the stored secrets under `SESSION_SECRET` (see *Secrets at rest*). **The down refuses while anything is sealed**; run `server unseal-secrets --confirm` with the 1.3.0 image first.

- **000079 `ticket_ccs`**: creates the copy recipient tables `ticket_ccs` and `ticket_cc_optouts`, the `cc_id` and `revoked_at` columns on guest links, `cc_id` and `cc_email` on replies and attachments, `by_cc` on replies, and `sent_to` on password reset links, with their constraints and indexes. Its `down` removes them. It has no data step: no copy exists until someone adds one. See *Copy Recipients (CC)*.

- **000080 `retired_beta_keys`**: deletes the settings rows for `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key`, sealed or plaintext. These four keys were retired inside the 1.3.0 beta and never shipped, so nothing live is lost: 1.2.0 never read them and no release reads them. The `down` does nothing; a deleted value is not restored.

- **000081 `group_archive`**: adds `groups.active` (every existing group is active, no rewrite) and makes `tickets.assignee_group_id` `ON DELETE RESTRICT`, so the database refuses to delete a group a ticket holds. The constraint is re-created under lock, which checks every ticket once at start-up: seconds on a large table. The down puts `ON DELETE SET NULL` back and drops `groups.active`, so **every archived group is active again** and can be routed to. Group audit entries already written stay in `audit_log`.
- **000082 `cti_levels_on_upgrade`**: on an upgraded install (a person exists), stores `users_show_items`, `guests_show_types` and `guests_show_items` as on, so requesters keep the Item and guests the type and item lists as 1.2 served them. A fresh install stores nothing (off). A value already saved is kept. The down does nothing.

- **000083 `custom_field_staff_only`**: adds `custom_field_defs.staff_only` (default false; no rewrite). **The down refuses while any field is staff only**, and says so; see *Custom Fields: Staff-Only Fields (#603)* and step 0 of the rollback.

- **000084 `custom_field_locked`**: adds `custom_field_defs.locked_once_resolved` (default false; no rewrite). The down drops it and does not refuse.

- **000085 `custom_field_required_to_resolve`**: adds `custom_field_assignments.required_to_resolve` (default false; no rewrite). The down drops it and does not refuse.

- **000087 `idempotency_keys`**: one new table, `idempotency_keys` (account, route or tool, key, a SHA-256 of the request, the ticket and the reply), for *Safe retries*, below. It is empty until a client sends an `Idempotency-Key`, has no foreign keys, and takes no lock on an existing table. The down drops it, which forgets every key: a retry of a request sent before that is no longer recognised, and makes a second ticket or reply.
- **000088 `webhook_message_layouts`**: adds `webhook_configs.message_layouts` (`jsonb`, default `{}`, CHECK that it is an object). A constant default, so no row is rewritten and every hook keeps sending its default messages. The down drops the column, so the layouts are lost and every hook sends its default messages (*Webhooks: choose what each Slack, Teams or Discord message says*).
- **000089 `admin_domain_exemption`**: adds `users.domain_exempt` (`boolean`, default `false`, with a CHECK that only an administrator can hold it) and sets it for **every administrator that exists when it runs**, disabled and deleted rows included, so an upgrade keeps single sign-on working for an administrator whose address is off `allowed_email_domains` (see *Administrators that exist when you upgrade are exempt from the allowed-domain list*, below). A new install migrates with no people, so its first administrator, and every administrator created or promoted later, is not exempt. A constant default, so no table rewrite. The down drops the constraint and the column: every choice is lost and the list applies to every administrator again.
- **000090 `email_lower_case`**: lower-cases every address in `users.email` and adds the CHECK `users_email_lower` (`email = lower(email)`), so the existing unique index makes an address unique ignoring case. **It refuses to run while two live accounts hold one address in different capitals**, before anything is changed (see *Email addresses ignore case*, below). It also retires **deleted** twins, with an audit entry each. The up locks `users` briefly while the check is added. The down drops the check only.
- **000091 `password_reset_epoch`**: adds `password_reset_tokens.account_epoch`. A reset link now also stops working once the account's password is set or changed, or it is signed out everywhere, after the link was mailed. Links already mailed at upgrade stay good for their 30 minutes. The down drops the column.
- **000092 `ticket_links_target_index`**: indexes `ticket_links.target_ticket_id`, so deleting a ticket and listing the links that point at it no longer read the whole table. No data step. The index build blocks writes to `ticket_links` while it runs, and the server is not yet serving then. The down drops the index.
- **000093 `saml_subject_unique`**: one SAML identity (NameID) now belongs to one live account. If two or more live accounts hold the same one, one keeps it (an enabled account before a disabled one, then an administrator, then the oldest) and the others are **cleared**, with a `saml_subject_cleared` audit entry each naming the account that kept it. A cleared person links again at their next SAML sign-in under the usual rules (their account is matched by address; an administrator, or an account that also signs in with OIDC, is not linked that way). The index on `users.saml_subject` is rebuilt as unique, which locks `users` briefly. The down restores the plain index; cleared identities do not come back.
- **000094 `mfa_lock_count`**: adds `users.mfa_lock_count` (`int`, default 0), which makes repeated second-factor locks longer. A constant default, so no row is rewritten. The down drops it.
- **000095 `sso_link_provider`**: records which identity provider each single sign-on link belongs to (`users.saml_provider`, `users.oidc_provider`). Existing links get the provider configured when it runs, so everyone keeps signing in. Both unique indexes are rebuilt per provider, which locks `users` briefly. The down drops the columns; where one subject is linked at two providers, the account changed last keeps it (see *Single sign-on: a link belongs to its identity provider*, below).
- **000096 `smtp_stale_rows`**: deletes the `smtp_*` rows 1.2.0 could have stored (*Stored `smtp_*` rows from 1.2 are removed*, below). The `down` restores nothing.
- **000098 `audit_actor_role`**: adds the role stamps to the Audit Log (`audit_log.actor_role`, `audit_log.named_roles`, `audit_log.role_stamped`, `ticket_status_history.changed_by_role` and `ticket_status_history.role_stamped`), the triggers that write them for each new row, the function `audit_role_read` (the one reading rule), and the table `audit_role_snapshot`, the role of every account as the upgrade runs. **The migration was edited in place while 1.3.0 was unreleased.** A database that ran an earlier build's 000098 (including a `:edge` image built from the beta branch before this change) must be recreated or restored from a backup taken before it; the test suite refuses such a database, as it does for 000076. The migration takes one lock statement first: ACCESS EXCLUSIVE on `ticket_status_history` and then `audit_log`, in the order the ticket code writes them, so it cannot deadlock with a ticket change. The lock waits for any transaction that holds either table, so **do not upgrade while a backup or a long report is running**, and upgrade outside busy hours. Apart from that lock, the migration changes no existing row and is instant at any size. **Entries and status rows written before the upgrade are not backfilled**: their stamp stays empty, and a reader reads the snapshot for them. A NULL role means the reader treats the person as a requester. The snapshot is kept, so a role change made after the upgrade does not reach an older entry. The masked Audit Log views will read these stamps in a later change; until then they read each person's role now.
- **000097 `sso_link_needs_provider`**: the database now refuses a single sign-on link with no provider. 000095 leaves none; one written since is named `unrecorded` and can be cleared. The check reads `users` once under a lock. The down drops the checks. A replica still running a build older than 000095 can no longer link accounts, so stop those before migrating.
- **000099 `first_password_allowed`**: adds `users.first_password_allowed` (`boolean`, default `false`) with a CHECK that only an account with no password, no single sign-on link and not a service account can hold it. No existing account gets it. The CSV user import sets it on the accounts it creates in **choose** mode: they are stored with no password, and the person chooses a first one through **Forgot password** (which needs email). The down drops the column; see *Rolling Back to 1.2.0*.
- **000100 `secret_key_unsealed`**: adds the unseal marker to the CHECK constraints on `secret_key_check`: a row with no key id and no canary (both empty), which `unseal-secrets` writes in place of deleting the row. A row that names a key still needs a canary under it. Nothing is rewritten. The down deletes the marker row and restores the old constraints, so run it only after the marker is gone (see *Secrets at rest* and *Rolling Back to 1.2.0*). Migration 000099 is not this one: that number is `first_password_allowed`.
- **000101 `drop_sla_outbox_rows`** (beta installs only): deletes the queued `sla` rows in `notification_outbox`. An earlier 1.3.0 beta retried a new ticket's SLA record from that queue; the record is now written in the ticket's own transaction. A ticket whose record write had failed and was still being retried at the upgrade gets no SLA record. The down does nothing.
- **000102 `temporary_password`**: adds `users.temporary_password_expires_at` (NULL on every existing account) with a CHECK that it is only set beside a password that must be changed. A CSV import in **generate** mode sets it when it emails a temporary password, which stops working 14 days later. The down drops the column; a temporary password not yet changed then never expires, and still has to be changed at sign-in.

**The newest migration in 1.3.0 is 000102** (the startup log says `database migrated from 21 to 102`). 000086 is intentionally unused: the webhook message layouts migration was first numbered 000086 and was renumbered to 000088 when the idempotency keys migration took 000087 first (as 000048 is absent for the same kind of reason). See *Migrations* below. If you ran a beta whose migrations numbered differently, rebuild or restore that database: the runner never applies a version below the one a database is already at.

### One set of rules for the web, the API and MCP

The rule from *API hardening* is now enforced in one place. Who is asking (a requester, staff, an administrator, a guest) is worked out once per request, and every REST route, the guest routes and MCP ask the same functions what that person may see and do. Requesters, API keys and MCP callers see changes below. Staff and administrators on the web see almost none.

Each bullet is marked as in *API hardening*: **From 1.2** means a 1.2.x install meets it, **Beta only** means it exists only in 1.3.0 beta builds that never shipped as a release. The tags were checked against the 1.2 release branch.

#### REST: what changes for requesters

- **`PUT /tickets/{id}/custom-fields` is `403 forbidden` for a requester, whatever the body** (From 1.2). The words are "only staff can edit custom fields". 1.2 let a requester write any field the ticket has (a body that was invalid answered `400`); now the `403` comes first, on a closed ticket too. The web never offered the edit.
- **`GET /tickets/{id}/custom-fields` gives a requester the values the ticket holds, four keys each** (From 1.2): `field_def_id`, `field_name`, `field_type`, `value`. Empty values are left out. Staff and administrators get the full row as before. A requester no longer gets `ticket_id`, `options`, `retired_options`, `effective_max_length` or `updated_at`. A field that is kept off the new-ticket form still shows its value to the requester when it has one.
- **`GET /tickets/fields` gives a requester only the rows the new-ticket form shows them** (From 1.2): visible on the form, field active, at the levels of the catalogue they are shown, nothing under an archived category, type or item, and no `visible_to_guests` or `sort_order`. Staff and administrators still get every row.
- **A requester's tickets no longer carry `assignee_user_id`** (From 1.2). The page shows a requester no assignee and no route turns the id into a name. The keys a requester gets are listed in *Requesters see less of their tickets (#464)*.
- **A requester's replies have five keys** (From 1.2; `body_format` is new in 1.3.0): `id`, `body`, `body_format`, `created_at`, `author_name`. `author_id`, `ticket_id`, `internal` and `notify_customer` are gone from `GET /tickets/{id}/replies` and from the body of the `201` of `POST /tickets/{id}/replies`. `author_name` is never empty: it reads "Unknown user" when there is no name to show.
- **Links are staff data** (From 1.2). `GET`, `POST` and `DELETE /tickets/{id}/links` answer a requester `403 forbidden` ("insufficient permissions"). In the betas a requester got `409 ticket_closed` or `400` from them, and the `DELETE` said "only staff can remove a ticket link". Scoped staff (ticket scope enforcement on) are sent only the links whose other end they may also open, and **Resolve all children** counts only the children they are sent.
- **A requester's and a guest's attachment rows lose `ticket_id`** (From 1.2) **and `reputation`** (Beta only: 1.2 had no `reputation`), and **every row carries `quarantined`** (Beta only), true when the scanner named the file. The `201` of an upload (`POST /tickets/{id}/attachments` and `POST /guest/attachments`) is the same row the list would show that caller.
- **An attachment id that belongs to another ticket answers the same `404 not_found`, in the same words, as one that does not exist** (From 1.2), for the download and the reputation re-check. It used to say "attachment not found on this ticket".
- **`PATCH /tickets/{id}` from a requester is `403` before anything is judged** (Beta only: 1.2's `PATCH` took no `priority`). An invalid `priority` from a requester was `400`; it is now the `403` a valid one gets. The refusal order is: who may, then the values, then the classification, then the closed state, then the assignment, then the status.
- **A requester naming `assignee_group_id` on `GET /tickets` gets `403` "assignee_group_id is not available to requesters"** (From 1.2). The old words were "users cannot list group tickets".
- **A requester's reply with `notify_customer: false` is no longer honoured silently** (From 1.2). The reply is stored with `notify_customer` true, the receipt is mailed, and the `201` carries `"warnings": [{"field": "notify_customer", "reason": "not_offered"}]`. The web client always sends true.
- **A requester's internal note with a blank body is `403 forbidden` ("only staff can post internal notes")**, not `400 body is required` (From 1.2): authorisation comes before validation. A requester-role credential with no user behind it that sends `internal: true` gets the same `403 forbidden`, where the betas gave `403 user_identity_required`. A blank body with no user is still `400` and a good body with no user is `403 user_identity_required`.
- **`GET /tickets/{id}` answers `500` when the answer cannot be shaped** (Beta only); it answered `{}` with `200`.
- **A requester's or guest's follow-up when the category list cannot be read is `500 internal_error`**, not `400 validation failed` (Beta only).
- **A requester's `priority` other than `medium` is no longer applied** (From 1.2: 1.2 applied it). The ticket is filed at `medium`. The same goes for `type_id` while Types is hidden from requesters and `item_id` while Items is hidden (*Show Items to registered users*, on after an upgrade, so an upgraded install now applies a requester's `item_id`, which 1.2 dropped). Each is listed under `warnings` with `reason: "not_offered"` (Beta only: the betas dropped them without a word). `medium` is not a warning. The web form never sends what it does not offer, so the pages show none.
- **On an upgraded install, a requester's `item_id` and a guest's `type_id` and `item_id` are now applied and checked, so a request 1.2 accepted can be `400`** (From 1.2; #711). 1.2 dropped these ids without a word. After an upgrade the three switches (*Show Items to registered users*, and *Show Types* and *Show Items* on guest submission) are on, so the ids are read. (A malformed id was already `400` in 1.2.) What is new is that an `item_id` sent without its `type_id`, a `type_id` of another category, and a type or item that is archived are each `400 bad_request`. For a guest this applies while guest submission is on. A 1.2 script or custom public form that sent these ids and got `201` every time can now get `400`. To avoid it, stop sending the ids, or turn the switch off in Settings (Tickets and Submissions). A fresh 1.3.0 install has the switches off and behaves as 1.2 did.
- **Every `warnings` entry on `POST /tickets` has `field`** (`priority`, `type_id`, `item_id`, `custom_fields`) (Beta only). The entries for `priority`, `type_id` and `item_id` have **no `field_id`**: a client that reads `field_id` on every entry must allow for its absence. Request-member entries come first, in that order, then the custom-field entries sorted by `field_id`. `not_offered` is also a reason for a custom field the form did not offer the requester.
- **The `warnings` of a reply** (Beta only; `POST /tickets/{id}/replies`) is an optional key beside the reply's own keys, and is present only when something was not applied.

#### REST: every caller

- **A ticket whose routing cannot be read is refused with `500`** (From 1.2 for `POST /tickets`; Beta only for a guest submission and the follow-ups). A 1.2 install filed a `POST /tickets` with the fallback routing, and no tracking number is taken now.
- **A stored attachment that cannot be opened is `500 internal_error`, not `404`** (From 1.2 for the download). A missing file is still `404 "file not found on disk"`, and is now logged at error: it is lost data.
- **A password sign-in whose account cannot be read is `500 internal_error`, not `401 invalid_credentials`, and is not counted against the sign-in budget** (From 1.2: 1.2 counted it and answered `401`). A database incident no longer turns every sign-in into a counted wrong guess.
- **Logout whose session row cannot be deleted or read answers `500 internal_error`, not `204`** (From 1.2). The cookie is expired either way; the server-side session may still exist until it expires or is revoked.
- **An API key, OAuth client token or session that cannot be looked up because of a server fault is `500 internal_error`, not `401`** (From 1.2). On `/mcp` a key is no longer told to start the OAuth sign-in during an outage. A key or client that does not exist, or whose owner is gone, is still `401`.
- **The copy routes answer `500`, not `403` "copy recipients are turned off", when the switch cannot be read** (Beta only). The same goes for `/me/cc-link`, a create with `cc`, a staff filing on someone's behalf with no account (`500`, not `400 reporter_email`) and the anonymous catalogue (`500`, not `401`).
- **A guest or copy link whose token, ticket or switch cannot be read answers `500 internal_error`, not `404`** (Beta only). The public guest routes answer `500` for a switch they cannot read.
- **A copy's mail, or a guest's or copy's link resend, whose switch cannot be read at send time is retried** (Beta only). It was dropped and logged as "nobody to send it to".
- **A signed-in copy no longer reaches its ticket in the Off position, or a guest's ticket in *Copy recipients only*** (Beta only). The ticket, its replies, attachments and copy list answer `404 not_found`, as for any ticket out of reach, over REST and MCP. `relation=cc` and `all` leave those tickets out (in Off they answer the caller's own tickets, as with the switch off, and the "Copied to me" picker is hidden). `POST /me/cc-link` answers `404`. No copy mail, linked or email-only, is sent in Off, or on a guest's ticket in *Copy recipients only*. The rows are kept and reach again when the position changes.
- **A password change (`PATCH /me/password`) when `saml_enabled` cannot be read is `500 internal_error`, and nothing changes** (From 1.2: the change did not read it). Try again once the database answers.
- **Creating an API key when `api_key_max_lifetime_years` cannot be read is `500 internal_error`, and no key is made** (Beta only). It fell back to 2 years, which could be longer than the limit you set.
- **A password-reset mail whose `saml_enabled` cannot be read at send time is retried** (Beta only). It was sent as if SAML were off.
- **An upload when `attachment_scan_address` cannot be read is `500 internal_error`** (Beta only). With the scanner configured only in that setting, the file could be stored unscanned. The same goes for a saved `attachment_scan_policy` that cannot be read: with no address, a fault derived "off" and stored a file a saved "required" would refuse.
- **An unknown `scope` on `GET /tickets` is `400 bad_request` "unknown scope"** (From 1.2). It was read as `mine`. The value is case-sensitive, so `?scope=Mine` is `400` too; an absent or empty `scope` is still the default.
- **`GET /staff` no longer lists other requesters** (Beta only: 1.2 has no such route). It names staff and administrators (disabled ones too, `assignable: false`) and any account that currently holds a ticket. A requester's name reaches staff on the ticket that is about them. A script that picked a requester out of `/staff` should use `GET /users/lookup` (session only) or send `reporter_email`. The Audit Log's Actor filter takes its names from `GET /admin/users` with a search.
- **An assignee a ticket cannot be given to is refused in one sentence** (From 1.2 for the refusal: 1.2 accepted any account id; Beta only for the wording, which replaces four texts). The sentence begins "validation failed: that account cannot be given a ticket", so an id no longer tells a caller whether the account is deleted, disabled or a requester.
- **Filing on someone's behalf by id** (`reporter_user_id`) (Beta only): a deleted, disabled, service or unknown account is `400 bad_request` "reporter_user_id is not an account a ticket can be filed for". Disabled and service accounts used to be accepted with no lookup, and the old words "reporter_user_id is not a user" are gone. **Your own id is exempt**: an OAuth client's service user that names itself files as it did before.
- **Filing on someone's behalf by address** (`reporter_email`) (Beta only): the match ignores case, so a stored `Legacy@Example.com` is found by the lower-cased address that a typed one arrives as (it used to become a guest ticket). **The address of a disabled account files a guest ticket and the address is mailed a guest link**, like an address with no account, and an administrator who disabled an account may not expect mail to it. With guest submission off it is the same `400` a stranger's address gets, so the two cannot be told apart. A deleted or service account's address was already a guest ticket.
- **`source_channel: "phone"` naming yourself is `400` "phone is for staff filing on someone's behalf"** (Beta only): `reporter_user_id` or `reporter_email` that is the caller's own is not on someone's behalf.
- **Refusal order on `POST /tickets`** (Beta only): a request the caller may not make is refused first (a requester naming a reporter gets `403` even with no subject); a `source_channel` refusal comes before "subject is required"; a credential with no user behind it gets `403 user_identity_required` after subject, category and channel and before the classification and custom-field checks; the text checks (a NUL byte, invalid UTF-8) come before a requester's classification words. **Not a change:** the classification is refused before the custom fields, and its words are the same for every caller ("type_id does not belong to category_id"), as before 1.3.0.
- **(From 1.2.) Archiving, restoring and deleting a category, type or item is audited.** Each writes one entry (`category_archived`, `category_restored`, `category_deleted` and the same for `type` and `item`) with `cti_path` and `active`, in the same transaction as the change. A failed audit write now fails the change with `500`, where a CTI archive or delete could not fail that way before. Renames and other edits are still not audited. Groups are audited the same way: `group_archived`, `group_restored` and `group_deleted`, with `group_name` (see *A Group That Tickets Use Can No Longer Be Deleted*).
- **Audit entries gain `via` and `credential_kind`** (Beta only), and the admin-wide view gains `credential_id`. `via` is `web`, `api`, `mcp`, `guest`, `system` or `cli`. `credential_kind` is `api_key`, `oauth_client` or `oauth_token`, and null for a person's session. The per-ticket feed never sends `credential_id`. Entries from before 1.3.0 have all three null and match no `via` filter.
- **`GET /admin/audit` takes `via` and `credential_id`** (Beta only). A `via` that is not one of the six values and a `credential_id` that is not a UUID are `400 bad_request`. The Audit Log page has a Door filter, door and credential chips (a key's or client's chip links to its row), **What this key did** and **What this client did** on the key and client pages, and the changed field's name on a changed custom field. The **Actor** filter is a search over accounts (see `/staff` above).
- **A COMMIT whose outcome is unknown is `500 outcome_unknown`** (Beta only). A ticket change (a ticket, reply, copy, follow-up or attachment) that fails at COMMIT may have been saved. Its answer is `500 outcome_unknown` with "the change may have been saved; check before trying again", not `internal_error`: look before repeating the request, or a retry files it twice.

#### MCP

- **Requesters can use MCP** (From 1.2). `create_ticket`, `add_reply` and `create_follow_up` are available to a requester (a session, or an OAuth client whose service user has the user role), with the REST rules: `create_ticket` for themselves only (a reporter named is refused: "only staff can file a ticket for someone else"), the `not_offered` warnings above; `add_reply` public only, mailed to them as a receipt, reopening their Resolved ticket inside the reopen window (refused after it: "the reopen window for this ticket has closed"); `create_follow_up` for their own closed ticket, once. `assign_ticket` and `update_ticket_status` stay staff's.
- **A tool refuses before it looks the ticket up** (From 1.2 for the tools; REST differs). A requester who calls `assign_ticket`, `update_ticket_status` or `add_reply` with `internal: true` is refused whichever ticket they name, even one that is not theirs ("you do not have permission to perform this action" for the first two, "only staff can post internal notes" for the third). The same request over REST is `404 not_found` when the ticket is not theirs, because the route looks the ticket up before it asks for a role. Both refuse, and neither says anything about the ticket. A script that reads the refusal to tell the two cases apart sees different words on each surface.
- **A requester's `add_reply` with `internal: true` on a ticket that is not theirs is `refused:forbidden` ("only staff can post internal notes"), not "not found" (Beta only).** The capability check runs before the ticket lookup, as it does for `assign_ticket` and `update_ticket_status`; REST still answers `404` first.
- **`tools/list` is per caller** (From 1.2). A requester sees 9 tools, staff and administrators 11, a credential with `tickets:read` only 6, and one with no `tickets` scope none (`[]`). A tool that is not listed is still refused when called. `tickets:write` lists 11 for staff and 9 for a requester.
- **Tools you may not have seen** (From 1.2)**:** `create_follow_up`, `list_attachments` and `list_ticket_fields` are new in 1.3.0, so 1.2 callers had 8.
- **Every string in an answer is wrapped:** `{"untrusted_text": "..."}` (From 1.2). `subject` is now `subject.untrusted_text`. An empty string is wrapped too, so a key has one type. Only keys whose value the server writes or checks stay bare: `id` and `*_id` when the value is a UUID in its 36-character form, `*_at` when it is an RFC 3339 time, `reason` and `field` from their fixed lists, `color` when it is a hex colour or `green`, `amber` or `red`, `outcome`, and the enums (statuses and priorities by value, formats, channels, link types). Read those keys as "a string or a wrapper". REST is unchanged. A refusal is a plain sentence and is never wrapped; the note after a reply search is plain too. `initialize` returns instructions that say all this.
- **Every tool refuses an argument it does not declare** (From 1.2): `unknown argument: "<name>"`, the first undeclared name in alphabetical order, quoted and cut to 64 characters. It was ignored. Typical names: `actor_user_id`, `author_user_id`, `notify_customer`, `include_internal`, `source_channel`.
- **`source_channel` on `create_ticket` is `unknown argument: "source_channel"`** (Beta only). The betas said "source_channel cannot be set: it is recorded from how the ticket arrived".
- **Wrong-typed arguments are refused** (From 1.2): `add_reply` `internal`, `get_ticket` `include_replies` and `create_ticket` `priority` give "invalid <name>" (they were read as absent: `internal: "true"` posted a public reply and mailed the requester), and so does `include_description` (Beta only: 1.2 had no such argument). `type_id`, `item_id` and `reporter_user_id` that are not ids are refused. `arguments` that is not an object is refused. A JSON null counts as not given.
- **`list_tickets` rows have no `description`** unless `include_description` is `true` (From 1.2 for the missing description; the argument is Beta only). A page used to reach 5 MB. `get_ticket` always has it.
- **Identifiers:** every ticket tool accepts a UUID or a tracking number, in any case (From 1.2). An identifier over 64 characters is "invalid id" / "invalid ticket_id" and is not echoed; "not found: ticket <ID>" echoes only a UUID or tracking-number shape. A blank one is "<argument> is required".
- **Error words changed** (From 1.2): `list_tickets` `limit` below 1 or not a whole number and `offset` below 0 are refused in REST's words ("limit must be a whole number from 1"); `limit` of 0 or less used to clamp to 1. A requester's refusal on `assign_ticket` or `update_ticket_status` is "you do not have permission to perform this action" (it was "this tool requires a staff or administrator account"). `create_ticket` for staff is now refused in REST's words ("type_id does not belong to category_id"; "validation failed: category_id is not an active category"), and `reporter_user_id` is refused for an account the picker does not offer (1.2 wrote it with no lookup). In the betas an unknown `scope` was "invalid scope" (now "unknown scope"; a non-string or empty `scope` is still "invalid scope") and a requester or scoped staff member naming a group they are not in got an empty list (now "you are not a member of that group") (Beta only).
- **`list_statuses` counts as REST does** (From 1.2). It answered 0 for every status.
- **`get_ticket` shows more or less** (From 1.2): staff gain `requester`, `sla`, `can_reopen`, `follow_up` and `has_quarantined_attachment`; a requester gets `follow_up`, `sla: null`, `can_reopen: false`, `custom_fields` (Beta only: the four keys, held values only, whatever `include_replies` says) and no `links`. `include_replies: false` leaves out `links` as well as `replies`.
- **`add_reply` refuses a blank body** (From 1.2), and a public reply that reopens a ticket does so to the real reopen target. `create_follow_up`'s `source_channel` is `mcp`.
- **Annotations are set** (From 1.2): the read tools are read-only, the three that mail people are open-world, and `update_ticket_status` is destructive. (Beta only) `assign_ticket` and `update_ticket_status` are no longer marked idempotent: a repeat writes a second history or audit entry.
- **Audit entries written over MCP say `via: mcp`** (Beta only), and tickets and follow-ups filed over MCP are `source_channel: mcp` (Beta only).
- **MCP: a COMMIT whose outcome is unknown** (Beta only) answers "<op>: the change may have been saved; check before trying again", not "<op> failed". Look before repeating the call.

#### MCP can be turned off, and its limits

- **New setting `mcp_enabled`** (Beta only; Admin → System → Authentication → **AI / MCP**, `PATCH /admin/settings`). **On when absent**, so nothing changes on upgrade. Off, every `/mcp` request (`/mcp`, `/mcp/`, `/mcp/sse`, `/mcp/message`) is `404 not_found` "MCP is turned off on this help desk" for every credential, after the Origin check and before authentication. Turning it off revokes nothing: sessions, keys and OAuth clients keep working over REST, and streams already open are not closed (every request on them is refused). A setting that cannot be read is `500`, and `PATCH /admin/settings` refuses a value that is not a boolean (`400`). A key or OAuth client cannot write it.
- **At most five open `/mcp/sse` streams per user and credential** (Beta only), per server process. A person's browser sessions count together, each key counts apart, and every token of one OAuth client shares one count. The sixth is `429 too_many_streams`. Closing a stream frees its slot at once. `POST /mcp` is not a stream and is not counted.
- **Every MCP tool call is logged at INFO as `mcp tool`** (Beta only), with `tool`, `actor_id`, `kind`, `credential`, `credential_id`, `ticket`, `outcome` and `ms`. `outcome` is `ok`, `refused` or `error` (the server's own fault, or a recovered panic, which the caller sees as "internal error"). No other argument and no result text is logged, and the ticket identifier is cut to 64 characters.

### MCP connections: people connect their own AI assistant (new in 1.3.0)

- (Beta only) A fault reading whether connections are on, or reading the allowed-apps list, is `500 server_error` on the OAuth endpoints (`500 internal_error` on the consent routes), not `404` or the unavailable page. A list that does not parse is still unavailable.

Any person, a requester included, can approve an AI assistant (Claude, ChatGPT, Cursor, VS Code, MCP Inspector, a script) in the browser. The assistant gets its **own token**, which lasts an hour, is refreshed by the app and can be revoked, and acts as that person with exactly their access, on `/mcp` only. Nothing is shared: no cookie, no API key. The full specification is *API → MCP connections: OAuth authorization code with PKCE*. **It is off after an upgrade and on for a fresh install**, and the post-upgrade wizard has a step for it.

Each bullet is marked as in *API hardening*: **From 1.2** means a 1.2.x install meets it, **Beta only** means it exists only in 1.3.0 beta builds that never shipped as a release.

#### Turning it on (From 1.2)

- **Admin → System → Authentication → AI / MCP → "Let people connect AI assistants with their own account"** (`mcp_connections_enabled`; a step-up setting: it asks you to confirm it's you). **Absent means off**, so nothing changes on upgrade, and a fresh install's setup turns it on when `BASE_URL` allows it.
- **It needs a usable `BASE_URL`**: `https`, or `http` on a loopback host for development, and **no path** (a bare `/` is fine). Otherwise the switch is disabled with the reason (`GET /admin/settings/policy` says it as `connections_base_url`), and a switch that was already on shows the security warning `mcp_connections_need_https`. `mcp_enabled` must be on too.
- **"Only allow apps that return to"** (`mcp_connection_redirect_hosts`, also step-up): empty means any app. Each entry is an exact callback address, an address prefix ending in `/`, a host (any `https` page on it, on any port: prefer the full callback address), or `localhost`. At most 50. **An unreadable list fails closed**: connecting is unavailable and the server logs the setting's name, never open.
- **Switching it off** answers the OAuth endpoints `404` (revoking keeps working), refuses every connection token on `/mcp` with a plain `401`, and **keeps the connections**: switching back on restores them. The settings page offers **Disconnect all connections** at the same moment.
- **Private-use redirect schemes (`cursor://…`) are refused** at registration (`invalid_redirect_uri`). Redirects are `https`, or `http` on `localhost`, `127.0.0.1` or `[::1]`, any port.
- The wizard's step (**AI assistant connections**) is after *Staff API keys*; it makes the counts 5 steps, 6 with guest submission on. An install that finished the wizard in a 1.3.0 beta never sees it: the switch is in Settings.

#### What a 1.2 install sees (From 1.2)

- **`/.well-known/` and `/oauth/` now belong to the help desk**, whatever the setting says. The embedded app refuses those paths, so a wrong one is a `404` and not the HTML shell. **A `security.txt` or any other file you served from `/.well-known/` on this host must be served by your reverse proxy**, in front of the help desk.
- **With connections on, a `401` from `/mcp` carries `WWW-Authenticate: Bearer resource_metadata="…"`**, and `error="invalid_token"` when a connection token was refused. The URL is built from `BASE_URL`, never from `Host`. **A proxy that strips or rewrites response headers breaks sign-in discovery.** There is no challenge on a `200`, a `403`, while connections are off or while MCP is off (the answer then is the plain `404` for everyone, a connection token included, and nothing is revoked).
- **A connection token works on `/mcp` only.** Every `/api/v1` route answers it as it answers a request with no credential (`401` where a credential is needed), a session cookie sent beside it is ignored, and `POST /api/v1/auth/oauth/token` (client credentials) is unchanged. API keys stay staff and administrators only. Over MCP a connection is the person's role **now**, read on every request, cut to the scopes they ticked (`tickets:read`, `tickets:write`): a requester's is nine tools, staff and administrators eleven, a read-only one six.
- **The token's `Authorization` scheme is matched case-sensitively** (`Bearer`), as for the OAuth client tokens.
- **A connection spends the account's machine budget** (`ACTOR_RATE_LIMIT_PER_MINUTE`), with its API keys: twenty connections are not twenty budgets. A token the server refused spends nothing.
- **Five open `/mcp/sse` streams per connection.** Two devices of one person are two connections with five each; a rotated token shares its connection's five. A connection that ends does not close a stream it already opened: the stream stays open but inert, because every message sent to it authenticates again.
- **Audit entries** written by a connection token have `via` `mcp`, `credential_kind` `oauth_token` and `credential_id` the connection's id (stable across refreshes). Approval, revocation and the app-side revocations (the app's revoke, a replayed code, a reused refresh token) are new entries with the entity types `oauth_grant` and `oauth_connections`; the last three are `via` `api` with no actor. The Audit Log words them and shows "via assistant" for the credential. A replayed code names the connection it made as the credential, though the credential presented was the code.
- **New variable `OAUTH_RATE_LIMIT_PER_MINUTE`** (default 600) and **`TRUSTED_PROXIES` now matters here**: registration (20 an hour per address and name, 200 per address), authorize (60 a minute), token and revoke (600) and the cap on pending approvals (10 per address and app, 100 per address) are all keyed on the client address. **Behind a proxy with `TRUSTED_PROXIES` empty, every visitor shares those buckets**: the security warning `trusted_proxies_unset` appears when OAuth requests arrive from a private or loopback address with it empty, and, when connections are on at start, the server logs one line saying what the limits are keyed by (turned on later, the line appears at the next start).
- **The consent page is limited per address:** 60 requests a minute to `POST /api/v1/connect/request` and `/deny` together, `429 rate_limited` with `Retry-After` (keyed like the other OAuth limits, so `TRUSTED_PROXIES` matters here too). Deny reads the allowed-apps list again and answers `403 redirect_not_allowed` for an address it no longer allows (the request is left to expire); an error request is not denied (`404 request_not_found`).
- **`GET` and `DELETE /api/v1/admin/connections` refuse a parameter they do not take** (`400 bad_request` naming it), so `?Client=` or `?client_id=` never reads as "every connection". `client`, when present, is one app id given once.
- **An administrator's "disconnect" of connections waits for an approval in flight.** `DELETE /admin/connections` (with or without `client`) now takes every account's row before it deletes, the lock an approval holds, so a person's Allow that is committing at that moment is deleted with the rest instead of surviving the disconnect. The request may wait for that approval to finish; nothing else changes, and the response and the audit entries are the same.
- **Limits you may meet:** at most 20 connections per person (`too_many_connections`, with an opt-in box to replace the older ones to the same app); 1,000 apps that registered and were never approved (the oldest is deleted to make room, so registration is never refused for it; an app that still remembers it re-registers); never-used apps expire after 24 hours; a connection lasts 90 days and its refresh token 30 days idle. A cleanup runs every 10 minutes, starting 10 minutes after boot.
- **Tightening the MFA policy does not end existing connections.** Use **Disconnect all connections** (Authentication → **Connected Apps**) when you want them gone.
- **A redirect address registered or requested from this release must have a host the browser reads as a name or an address.** A host that looks like a number but is not a valid IPv4 address (`1.2.3.4.5`, `example.0x`, `08.1.1.1`) and a host with a label that starts with `-` are refused on registration and on an authorization request. Allow-list entries and redirects already stored are read as before, so nothing already allowed is refused by the list. A connection already registered with such a host is refused by the ban check, which fails closed; it cannot be banned by domain or host.
- **Behind a development server** (Vite) the metadata is built from `BASE_URL`, so a real client lands on the embedded app and not on the dev server.

#### What ends a person's connections (From 1.2)

Each of these deletes **every** connection of the account, and every approval whose code has not been spent, **in the same statement as the change**, and ends the account's sessions in it too, so an approval that was already on its way when the change commits makes nothing:

- a change of role (promotion or demotion; setting the role the account already has changes nothing), a disable, a delete;
- an administrator's password reset, MFA reset or passkey removal (`DELETE /admin/users/{id}/passkeys/{credId}`), the console's `unlock` and `reset-factors`, and the password reset by the **emailed "forgot password" link**;
- the person's own **Change password** and **Sign out everywhere** when their box **Also disconnect connected apps** is ticked, and a passkey sign-in refused as a suspected clone.

**A session that predates any of these is never loaded again and never approves a connection after it, even one minted by a request that was in flight across it** (a step-up, an enrolment step, a sign-in that checked the old password). Each account has an internal security epoch that these changes move (and so do the person's own password change and Sign out everywhere, with or without their box), and a session from an older epoch is refused on every route as if it had ended (`401`; on the consent page's Allow, `401 session_ended`, "Your session has ended. Sign in again."). Nothing shows the epoch. A request that was already past its sign-in check when the change committed still finishes; of what it writes, the writes that hand out a way in are checked at the write and refused (`401 session_ended`, nothing written): the own password change, confirming an authenticator app, registering a passkey, creating an API key, and creating an OAuth client or rotating its secret. What you may notice:

- **Turning on a first authenticator app or passkey ends no connection by itself.** On the Account page, the apps box on the add form decides: ticked, it disconnects the person's apps, with the reason `owner_factor_change`; unticked, they stay. The box appears only while the person holds connections, since with none there is nothing to disconnect. The second step that sign-in asks a person to set up has no box, so connections stay there. A later factor keeps them. The audit page words the reason `passkey_suspect` for a refused clone.
- **An own password change that lands after an administrator's reset is refused** as a wrong current password (`400 invalid_current_password`) and changes nothing: the administrator's password stands. From a session a recovery ended it is `401 session_ended`, and so is a second factor confirmed or a passkey registered from one, an API key created from one, and an OAuth client created or a client secret rotated from one; none of them is written.
- **An administrator's password reset is all or nothing.** The sessions end in the statement that sets the password; if they cannot, nothing changes (`500 internal_error`). The answer `500 sessions_not_ended` no longer exists (**Beta only**).

**The box is ticked by default in the web app; the API's default is to keep** (`disconnect_apps` absent or false on `PATCH /me/password`, an empty body on `POST /me/sessions/revoke`), so a script written before this release keeps what it had. The two ship together: a web app without the box ticked by default would leave a stolen connection alive through the person's own recovery. `POST /me/sessions/revoke` now reads an optional JSON body, `{"disconnect_apps": true}` (a form body is `415` and an unknown member `400 unknown_field`; both were `204`, **Beta only**); if the connections cannot be deleted it ends no session and answers `500 apps_not_disconnected`. A failure to write the audit entry (`connections_revoked`, with `connection_reason`) fails the whole change, as it is in the same transaction: a web MFA reset or password reset can now answer `500` for it, where their own entries were best effort (**Beta only**). Re-enabling an account restores nothing.

#### Your own factor changes: what they end now (Beta only)

Each bullet is **Beta only**: the betas ended more with a factor change than the release does. Read it with the bullets above about turning on a factor and about the box.

- **(Beta only.) The first second factor ends the sessions that did not use a second step.** Adding the account's first authenticator app or passkey ends every other session that did not sign in with a second step. Single sign-on sessions stay, and so do sessions that proved a factor the account keeps, and the session you add it from. A later add ends nothing. Connections stay unless "Also disconnect connected apps" is ticked. The betas ended every other session and every connection at that point, so this is closer to the betas than the release's rule was when they were written.
- **(Beta only.) A session that passed its second step without proving a factor is restricted once the account has a factor.** A first factor ends such sessions instead (above), so a restriction now comes from the one-time upgrade wave (From 1.2; see *Browsers already signed in are asked once*) and from a removal that leaves the caller without the proof it signed in with. From its next request, a restricted session gets `403 mfa_cleanup_required` on every route except the cleanup screen's (`GET /api/v1/me`, `POST /api/v1/me/sessions/end-unverified`, sign-out and the three verify routes under `/api/v1/auth/local`). It is restored by verifying with a factor the account has (`POST /api/v1/auth/local/mfa/verify` or a passkey sign-in), or ended. In a role that requires a passkey, an account with no passkey verifies with its authenticator code and then registers a key, as at sign-in.
- **(Beta only.) Replacing an authenticator app** ends the sessions that proved the old secret, and every other session that no longer proves a factor the account holds; SSO sessions stay. The caller keeps access with its new proof. "Sign out my other sessions" (`disconnect_other_sessions: true` on `POST /api/v1/me/mfa/enroll/confirm`) ends every other session. The betas deleted every other session.
- **(Beta only.) Removing a passkey** ends the sessions that proved that key. When the caller proved it and another factor remains, the caller is restricted instead and sees the cleanup screen. Every other session that no longer proves a factor the account holds also ends. Removing the last passkey under a role that requires one answers `409 last_passkey_required` while an authenticator app remains. Removing the last factor under a role that requires a second step is allowed (see below). The betas deleted every other session.
- **(Beta only.) The answers that were `204` are `200` with a body.** `POST /api/v1/me/mfa/enroll/confirm` answers `{replaced, sessions_ended, caller_restricted}`, `DELETE /api/v1/me/passkeys/{id}` answers `{sessions_ended, caller_restricted, mfa_enrollment_needed, passkey_enrollment_needed, second_step_at_next_sign_in}` (the last is set only for a single sign-on caller in a role that requires a second step, whose next password sign-in will ask them to set one up), and `POST /api/v1/me/passkeys/register/finish` answers `{sessions_ended}` where it used to answer `204`. A script that required `204` from the register finish now gets `200`.
- **(Beta only.) New `403 mfa_cleanup_required`.** Any route but those listed above answers it to a restricted session, a browser session only. API keys and OAuth clients are not restricted, and never see this code.
- **(Beta only.) New `409` answers and a new `400`.** `409 last_passkey_required` on `DELETE /api/v1/me/passkeys/{id}`, and `409 no_second_factor` on `POST /api/v1/me/sessions/end-unverified`. `403 mfa_cleanup_required` on `POST /api/v1/me/sessions/end-unverified` when a restricted session asks to disconnect apps; nothing ends. `403 passkey_required` on `POST /api/v1/auth/local/mfa/verify` for a restricted session in a role that requires a passkey, when the account holds one: use the passkey. When it holds none, a correct code answers `200 {"passkey_enrollment_needed": true}` (other answers stay `204`) and the session must register a key within 15 minutes. `400 bad_request` for `disconnect_other_sessions` on an add: on `POST /api/v1/me/mfa/enroll/confirm` when the change is not a replacement, and on `POST /api/v1/me/passkeys/register/finish` always.
- **(Beta only.) Removing the last factor under a required role no longer answers `409`.** The removal goes ahead, and the caller is sent at once to set up a new factor: the answer carries `mfa_enrollment_needed` or `passkey_enrollment_needed`, and the web app opens the enrolment step. The caller's session is kept for the rest of its sign-in window, at most 15 minutes. If the window lapses, the next password sign-in asks for the new factor. Nobody is locked out, since the password still works and enrolment happens at sign-in.
- **(Beta only.) New route** `POST /api/v1/me/sessions/end-unverified`, session only: it ends the restricted sessions and answers `200 {sessions_ended, connections_ended, signed_out}`, or `500 sessions_not_ended` with nothing ended. `GET /api/v1/me` gains `mfa_cleanup_required`, present and `true` for a restricted session.
- **(Beta only.) One-off deletion at the person's first own change.** A session saved before the upgrade that proved a factor but records no proof of which one is trusted until the person's first own replacement or removal of a factor. That change deletes every other such session, once. The caller's own session is re-issued: under the new secret after a replacement, and as restricted after a removal.
- **(Beta only.) Scripts that relied on "removal signs out other sessions".** A script that removed a passkey and expected every other session to stop working must now send `disconnect_other_sessions=true` on `DELETE /api/v1/me/passkeys/{id}`. Without it, only the sessions that proved the removed key end, together with any session that no longer proves a factor the account keeps; the caller is restricted, not ended, when it proved that key and another factor remains, as above. The same holds for a script that replaced an authenticator app and relied on the other sessions ending: send `disconnect_other_sessions: true` on the confirm. A cookie-jar script that expected `401` after a removal may now see `403 mfa_cleanup_required` on a session that was restricted rather than deleted.
- **(Beta only.) Requests that re-mint their session can answer `401 session_ended`.** That is not only the passkey routes: it applies to every request that replaces its session, so `DELETE /api/v1/me/passkeys/{id}`, `POST /api/v1/me/passkeys/register/finish`, `PATCH /api/v1/me/password`, `POST /api/v1/auth/local/mfa/verify`, `POST /api/v1/me/reauth`, the passkey sign-in and the identity-provider sign-in. When the session that asked was ended, or restricted, by a change to the account after its request had been authenticated (for example a dribbled request body), nothing changes: no key is written, no password is set and no session is minted. A script that held such a request open across another session's change now gets `401`. Two requests that carry the same cookie and both re-mint: the first replaces the session, and the second answers `401`, because its row is gone when it asks to replace it.
- **(Beta only.) The `passkey_removed` audit entry changed shape and is written in the removal's transaction.** It now records `passkey_id`, `sessions_ended`, `caller_restricted` and `enrolment_required`. The `sessions_revoked` field the betas wrote is gone. The entry used to be written best effort; a removal now fails, with nothing changed, if its entry cannot be written.

#### Reset MFA also clears the TOTP failure lock (From 1.2)

- **(From 1.2.) Reset MFA now also clears the account's TOTP failure lock.** In 1.2 an administrator's Reset MFA kept the lock, so a person locked out by wrong codes had to wait up to 15 minutes before they could re-enrol. Now they can re-enrol straight away. The lock guarded guesses against a secret the reset had already removed. **(Beta only.)** `server reset-factors`, which is new in 1.3.0, does the same. `server unlock` is unchanged: it clears the lock too.
- **(From 1.2.) Repeated wrong authenticator codes lock the account's codes for longer.** Five wrong codes still lock them for 15 minutes. If the next five are wrong too, the lock is 30 minutes, and after that an hour each time. A correct code or an administrator's Reset MFA starts over at 15 minutes. Passkeys are not affected.

#### Release order (Beta only)

These must be released together, in this order, and never apart: migration 000076 after 000072 to 000075; the code that ends connections when an account changes (above) **before or with** the code that accepts connection tokens on `/mcp` (a token follows the person's role *now*, so a connection that survived a promotion would turn a requester's write token into a staff member's); and the web app with the box ticked by default.

#### New routes and screens

- `POST /api/v1/auth/saml/relink` (session only, no body: links the single sign-on identity a SAML sign-in parked for an administrator who has a help desk password, once they have signed in locally) and the login page's `/login?sso_step=saml_relink`.
- **Account → Connected apps** lists each connection (app, where it returns, Read only or Read and write, last used, expiry) with **Disconnect** and **Disconnect all apps**, the MCP address to give an assistant, and the line "Never paste your browser session into a tool".
- **Admin → Users → a person → Connected apps**, and **Authentication → Connected Apps** (grouped by app, with **Disconnect everyone from this app**). Deletes are audited.
- `GET /me` gains `connections_enabled` and `mcp_url` (sessions only). `GET /admin/security-warnings` gains `mcp_connections_need_https` and `trusted_proxies_unset`. `GET /admin/settings/policy` gains `connections_base_url`.
- The OAuth endpoints are `GET /.well-known/oauth-protected-resource[/mcp[/ | /sse]]`, `GET /.well-known/oauth-authorization-server`, `POST /oauth/register`, `GET /oauth/authorize`, `POST /oauth/token` and `POST /oauth/revoke`; the consent page is `/connect` and its three routes `POST /api/v1/connect/request`, `/approve` and `/deny` take the request's handle in the JSON body, never in a path. They are in the OpenAPI document under the tag **MCP connections**.
- (Beta only) The answer to `POST /api/v1/connect/request` no longer has `default_scopes`. The consent page never used it: it decides what is ticked from `you.role`.

### Nobody Can Newly File Into an Archived Category, Type or Item (#421)

Previously the server let staff and administrators create tickets under, and reclassify tickets into, categories and types an administrator had archived, and never checked items for anybody. That is reversed: **nobody, staff and administrators included, can newly pick an archived category, type or item.**

- `POST /api/v1/tickets`, `PATCH /api/v1/tickets/{id}` (with `category_id`/`type_id`/`item_id`) and the MCP `create_ticket` tool answer **400** (`bad_request`, for example `type_id is not an active type`) when the classification includes an archived node. This applies to sessions and API keys alike.
- A ticket **already** in an archived node keeps it. Unrelated edits, a PATCH that repeats the existing classification, and staff follow-ups of a closed ticket still work.
- Staff and administrators still see archived rows, now greyed out, labelled "(archived)" and not selectable in the new-ticket and reclassify pickers. A ticket's own current archived node stays selected so it can keep it.
- A PATCH that carries a refused classification now changes nothing: the status and assignee in the same request are no longer applied before the 400.

What to check: scripts or integrations that file or reclassify tickets as staff or admin into an archived node will start getting 400. Unarchive the node (Admin → Categories) or file into an active one.

### A Group That Tickets Use Can No Longer Be Deleted; Archive It (From 1.2)

`DELETE /api/v1/admin/groups/{id}` used to take the group off every ticket that held it, open or closed, and then delete it. It now deletes only a group that no ticket holds now (of any status) and that is not the catch-all routing group (`auto_assign_group_id`). Otherwise it answers **`409 group_in_use`** (or **`409 group_is_auto_assign`**) and changes nothing. The database refuses the delete too: `tickets.assignee_group_id` is now `ON DELETE RESTRICT` (migration 000081).

Groups are archived the way categories, types and items are: `PATCH /api/v1/admin/groups/{id}` with `{"active": false}` archives a group and `{"active": true}` restores it. An archived group keeps its tickets, members and scope, still appears in lists (with `"active": false`), in reports and in filters, and can no longer be given a ticket or have tickets routed to it. Every group response carries the new `active` field. Archiving and restoring are audited (`group_archived` and `group_restored`, with `group_name`); a successful delete writes one `group_deleted` entry.

A group delete no longer moves any ticket, so it sends no `ticket.assigned` (the 1.3.0 betas sent one per ticket; 1.2 never did). **To retire a group, archive it.** To delete one that holds tickets, reassign them first. A closed ticket cannot be reassigned, so a group with closed tickets stays archived for good. Deleting a group that no ticket holds now is allowed, even if a ticket held it earlier and was moved away: ticket history shows a group as its id, not its name, whether the group exists, is archived or has been deleted, so deleting it changes nothing there; archive instead to keep the group in the group lists, reports and filters.

Assigning a group that does not exist, or one that is archived and not already the ticket's group, answers `400` with "validation failed: that group cannot be given a ticket: it does not exist or is archived" (the 1.3.0 betas said "no such group"). A `409` for a held group reads "This group is used by tickets, so it cannot be deleted. Archive it instead."

A user named alone on a ticket (no group in the request) keeps the ticket's group when that group is archived: the group is not a new pick, and only an explicit change to another group changes it. An active group is still cleared, as before. "Assign to me" keeps the group either way.

What to check: scripts that delete groups as a clean-up will start getting `409`; archive instead. Migration 000081 scans `tickets` once under lock at start-up (seconds on a large table).

### A Follow-up Keeps the Deepest Active Level (#711)

A follow-up of a closed ticket whose type or item has been archived since is no longer refused for an account holder (it was a `400` for an archived type): it is filed under the deepest level still active, silently.

What to check: nothing unless a script relied on the `400`.

### Old Password Hashes Must Be Reset After 30 Days (#453)

Passwords are now stored more strongly (bcrypt cost 12; earlier releases used 10). Each password is upgraded automatically the next time its owner signs in. **Anyone who has not signed in by 30 days after you first start 1.3.0 (change this under Admin → System → Authentication → Passwords) must reset their password before they can sign in again, using Forgot password or with an administrator's help.** Administrators are never blocked. A correct password on an old hash is refused with 403 `password_reset_required` and the message "Your password was saved in an older, weaker form and must be reset before you can sign in." until it is reset. With email on, that refusal also emails the person the same reset link "Forgot password" sends, and the message says to check their email; with email off it says to ask an administrator.

- **Clock:** starts when 1.3.0 first runs against the database (migration 000044 records it once).
- **N:** Admin → System → Authentication → General → Passwords, default 30, 1 to 365. Changing it moves the deadline for everyone.
- **Exempt:** all administrators, so an instance cannot lock itself out. They are upgraded at their next sign-in like everyone else. Staff and requesters are refused. When SAML restricts password sign-in to administrators, others get `401 invalid_credentials`, as for a wrong password (see *Require SAML: a right password no longer says it is right* under Security).
- **How people reset:** "Forgot password?" on the sign-in page (see *Forgot Password by Email (#451)* under New features; it needs email), or an administrator sets a new password for them. With email off only the administrator route works.
- **What to check:** people who sign in rarely (seasonal staff, requesters) are the ones affected. Tell them, or have an administrator reset them, before day 30.
- **API clients:** sign-in with an old hash after the deadline answers 403 `password_reset_required` instead of 200, and, when the server can send email, mails the person a reset link (limited per address like "Forgot password"). New installs are unaffected.

### Email: SMTP Encryption and Setup Rules

Email (SMTP) now fails loudly instead of quietly. Several setups that used to "work" now fail, and the failure shows in the admin panel. Check these before upgrading. Nothing needs changing if your mail server offers STARTTLS (or you use port 465) and, when `SMTP_USER` is set, offers AUTH.

Outgoing mail can also be set on **Admin → System → Email → Sending**, when `docker/.env` does not set `SMTP_HOST` or `SMTP_FROM`. The **Send email** switch there pauses all mail, whatever the source.

There is no new setting for this rule. It depends on the port and on whether a password is set (`SMTP_PASSWORD` in `docker/.env`, or one saved on the screen):

- **Password set:** TLS is required. Port 465 uses TLS from the first byte; every other port must offer STARTTLS. A password is never sent unencrypted, even to a private address.
- **No password:** plain SMTP is allowed only when the server's address is loopback, private (10/8, 172.16/12, 192.168/16) or IPv6 fc00::/7. A public address still needs TLS.

#### What breaks

1. **A localhost relay that took a password without TLS now fails.** Before, the password went out in the clear to localhost when the relay did not offer STARTTLS (Go already refused to send a password in the clear to any other non-localhost relay). Now the send fails with `SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send`. Fix: turn on STARTTLS (or TLS on port 465) on the relay, or drop the password if the relay does not need one for this network. The same applies to `SMTP_USER` with no password: it fails with `SMTP server does not offer STARTTLS, and the connection is not encrypted, but a user name or password is set: refusing to send`.
2. **Unauthenticated mail to a public server without STARTTLS now fails.** Before, mail went out in the clear. Now: `SMTP server does not offer STARTTLS, and the connection is not encrypted, to an address that is not private: refusing to send`. Fix: use a server that offers STARTTLS or port 465.
3. **`SMTP_USER` set but the server offers no AUTH now fails the send.** Before, the server was used anonymously and the mail went out (or was rejected later). Now: `SMTP server does not offer AUTH but a user name is set`. Fix: point at a server that offers AUTH, or remove `SMTP_USER` and `SMTP_PASSWORD` if the relay accepts your mail without a login.
4. **Turning on signup or guest submission is refused while email is off.** `PATCH /admin/settings` answers `400 email_required` when `self_signup_enabled` or `guest_submission_enabled` goes from off to on while email is off (no complete mail server in force, or the Send email switch is off). The new copy-recipient switches, including uploads by copy recipients (`ticket_cc_attachments_enabled`), are refused the same way. Installs that already have either on are not switched off and are not refused when they save other settings; they get a warning in the admin panel instead.
5. **A broken email template now fails the message at once.** Before, the message was dropped and nothing said so. Now the row is marked failed with no retries and the error appears in the admin email warning. (The shipped templates render; this only matters for a damaged build.)
6. **The SMTP dial guard now also applies to environment-configured relays.** A relay on a link-local address (`169.254.0.0/16`, `fe80::/10`) or a cloud metadata address (for example `169.254.169.254`, `100.100.100.200`, `fd00:ec2::254`) stops sending, and the failure says `the SMTP server address is not allowed`. No SMTP server lives on those addresses, so a working setup is not affected. Fix: point `SMTP_HOST` at the relay's real address.
7. **Stored `smtp_*` rows from 1.2 are removed.** Release 1.2's settings write could store any key, so an upgraded database may hold `smtp_*` rows no release has read until now. Migration 000096 removes all seven (`smtp_host`, `smtp_port`, `smtp_user`, `smtp_from`, `smtp_security`, `smtp_password`, `smtp_enabled`). Set the outgoing-mail values in `docker/.env` or, from this release, on the screen.

**`SMTP_HOST` may be bracketed.** `SMTP_HOST=[::1]` and `SMTP_HOST=::1` both dial. Before this release the bracketed form was the one that worked with an IPv6 address; both spellings work now.

Port 465 now connects with TLS from the first byte. Before, it hung until the timeout, so no working setup changes.

#### How you will see it

Failed sends are retried for about an hour (a template error is not retried) and then marked failed. While any email message is retrying or failed within the last day, `GET /api/v1/admin/security-warnings` returns `email.failing: true` with the newest error text (addresses replaced by `[address]`). It also says where the mail server comes from (`source`), whether the Send email switch is off (`switched_off`), which of `SMTP_HOST` and `SMTP_FROM` is unset, and whether signup or guest submission is on with email off. The server log says once at startup whether email is enabled (from the environment or from saved settings) or switched off, and warns when only one of `SMTP_HOST` and `SMTP_FROM` is set.

### API keys and OAuth clients can no longer do what only a person should (#450)

These come with the new staff API key feature (see *Staff Can Create Their Own API Keys (#450)* under New features).

- **API keys can no longer create API keys. This breaks scripts that use a key to make keys.** Only a signed-in administrator (or, for their own, signed-in staff) creates a key. `POST /api/v1/admin/api-keys` called with an administrator's API key that holds `credentials:write` now answers 403 `session_required` (an administrator's key without it, 403 `insufficient_scope`; a staff member's key, 403 `forbidden`); an OAuth client answers 403 `forbidden`. A script that rotated its own key by calling this route with the old one must be changed: create the next key in the web UI (or through a signed-in session) instead. Listing and revoking keys with a key still works, but a key now lists and revokes only itself (see Security). **The same goes for OAuth clients:** `POST /api/v1/admin/oauth-clients` called with an administrator's API key that holds `credentials:write` now answers 403 `session_required` (an administrator's key without it, 403 `insufficient_scope`; a staff member's key or an OAuth client, 403 `forbidden`); create clients in the web UI. A key can still list clients; since the API hardening above it can no longer delete one (`DELETE /admin/oauth-clients/{id}` is session only).
- **API keys and OAuth clients can no longer write users, or change group membership. This breaks scripts that do.** Keys may only READ users. These are now refused to every API key and OAuth client. A staff member's key and an OAuth client get 403 `forbidden`, from the administrator role check, which runs first. An administrator's key gets 403 `insufficient_scope` on the user routes, because no key can be issued `users:write` any more (a key stored with that legacy scope still gets 403 `session_required`), and 403 `session_required` on the group member and scope routes when it holds `groups:write` (`insufficient_scope` when it does not): `POST /api/v1/admin/users`, `PATCH /api/v1/admin/users/{id}`, `DELETE /api/v1/admin/users/{id}`, `POST /api/v1/admin/users/{id}/password`, `POST` and `DELETE /api/v1/admin/groups/{id}/members…` and `POST` and `DELETE /api/v1/admin/groups/{id}/scopes`. That covers provisioning scripts (create), offboarding scripts (disable, delete, remove from groups), directory sync (rename, email, role, group membership), password and MFA resets, and anything that gives a group access to categories. What to do instead: an administrator signed in through the web UI makes the change, or use single sign-on just-in-time provisioning (SAML or OIDC creates the account at first sign-in; note it creates only requester-role accounts, so staff still need a signed-in administrator to promote them). Listing users and groups with a key is unchanged. Why: a key that can write a user can make itself a person: set a password, promote an account it knows the password of, or re-address an account for a reset link, then sign in and create API keys that outlive the key.
- **Maximum lifetime: this changes `POST /admin/api-keys` for existing scripts.** While the limit is a number of years, `expires_at` is now **required** (400 `expires_at_required`) and may be no later than that many years from now (400 `expires_at_too_far`). A script that creates keys without `expires_at` needs to send one, or an administrator must choose Never. Keys made before the upgrade keep working. The limit is applied when a key is created, not when it is used.
- **Three more settings are session-only:** `ticket_scope_enforced`, `auto_assign_group_id` and `auto_assign_user_ids` now refuse an API key (an administrator's key gets 403 `insufficient_scope`, since no key can be issued `settings:write`; a key stored with that legacy scope gets 403 `session_required`; a staff member's key gets 403 `forbidden`) and an OAuth client (403 `forbidden`, as on every `/admin` route), because they decide who sees and who is handed tickets. A script that sets them with a key must be changed to a signed-in administrator's change. **The API hardening section above went further: no setting at all can be changed with a key or an OAuth client any more**, so this is now the rule rather than an exception, and the same goes for the statuses, the logo and icon and webhook creation and editing.
- **An API key can no longer read the SSO configuration.** `GET /api/v1/admin/saml` and `GET /api/v1/admin/oidc` are session only, like their writes: an API key or OAuth client is refused with 403. Read them in the web UI. The settings dump (`GET /api/v1/admin/settings`) leaves the `saml_*` and `oidc_*` settings out for a key, and their `_set` flags, so a key that reads the dump no longer sees them either.
- **Webhooks made by a key stop when the key does.** (Beta only: 1.2 did not record which key made a hook, so no hook from a 1.2 install is paused by this.) A webhook that an API key created in a 1.3.0 beta is paused once that key is revoked or has expired: it shows as Paused (with the reason) on Admin → Webhooks and receives nothing until a signed-in administrator clicks Re-approve (`POST /api/v1/admin/webhooks/{id}/reapprove`, session only) or changes its URL. Webhooks that exist today, and any made or last re-pointed in the web UI, are not tied to a key and are unaffected. A key whose owner is disabled or deleted counts as gone too. Since 1.3.0 a key can no longer create or edit a webhook at all (an administrator's key with `webhooks:write` gets 403 `session_required`, including for a paused one, which used to answer 403 `webhook_paused`; one without that scope gets 403 `insufficient_scope`, and a staff member's key 403 `forbidden`), so a script cannot make new ones that carry this tie: an administrator makes them in the web UI. The tie now also breaks when the key's owner is demoted, disabled or deleted, and **re-enabling the owner no longer resumes the hook** (see *Keys follow their owner* in the API hardening section above).
- **`users:write` is no longer offered.** The scope catalogue and the pickers leave it out, and a new key can no longer be given it (400 `invalid_scope`). Keys that already hold it keep it; it opens nothing, since keys can't write users.

### A Second Step You Have Set Up Is Always Asked For (From 1.2.)

**Before, with Enable MFA off, a person who had an authenticator app or a passkey signed in with their password alone. Now they are asked for it.** The setting, renamed **Require a second step**, now only decides whether the roles you tick must set one up. Its key, `mfa_enabled`, does not change, and no data is migrated.

If nobody has set up a second step, nothing changes. If the setting was on, sign-in already asked for the factor and still does, but browsers that were already signed in are asked once more; see the bullets below. Before you upgrade, count the people affected. Run this on the old database:

```sql
SELECT value AS mfa_setting FROM settings WHERE key = 'mfa_enabled';
-- If that is false: these people will be asked for their factor after the upgrade.
SELECT role, count(*) FROM users WHERE mfa_enabled AND deleted_at IS NULL GROUP BY role;
-- 1.3 betas only (passkeys did not exist in 1.2):
SELECT u.role, count(*) FROM users u
 WHERE u.deleted_at IS NULL AND NOT u.mfa_enabled
   AND EXISTS (SELECT 1 FROM webauthn_credentials w WHERE w.user_id = u.id)
 GROUP BY u.role;
```

- Anyone who no longer has their authenticator app or passkey needs **Reset MFA** from an administrator (**Admin → Users**), or `docker compose exec app /app/server reset-factors <email>` on the server. Until then they cannot get past the second step. Forgot password does not clear it.
- **Browsers already signed in are asked once, whatever the setting was (From 1.2).** Version 1.2 recorded no proof of which second step a session passed, so after the upgrade every browser session of an account that has an authenticator app or a passkey is restricted at its next request, whether the person signed in with a password or through single sign-on, and whether or not the setting was on. That browser gets `403 mfa_cleanup_required` on every request except the cleanup screen's, and the cleanup screen asks the person to verify or end the session. Verifying with the authenticator app restores it (`POST /api/v1/auth/local/mfa/verify`); ending it signs that browser out. A form the person had open is not saved, because the write answers `403`. Nobody is locked out, and accounts with neither an authenticator app nor a passkey are not affected. API keys and OAuth clients are not affected. Single sign-on sessions are asked the same way, so the cleanup screen says the second step has changed although nothing about the person's sign-in did; that is the expected result, not a fault. A new sign-in through the identity provider after the upgrade clears it, as does verifying with a local factor. Tell your people before you upgrade, because the screen appears the first time they load a page after it.

### An IP Address, Single-Label or Non-ASCII `BASE_URL` Disables Passkeys (#494)

Passkeys are bound to a domain name, so they work only when the host in `BASE_URL` is a domain name (`help.example.com`) or `localhost`. **If `BASE_URL` is an IP address (`http://192.168.1.10:8080`, `http://[::1]:8080`), a single-label host (`http://helpdesk:8080`) or contains non-ASCII characters, passkeys are disabled.** The server still starts. It logs `passkeys unavailable` once at startup, and administrators see a warning banner explaining that `BASE_URL` must be a domain name.

- `GET /api/v1/me/passkeys`, `POST /api/v1/me/passkeys/register/*` and `POST /api/v1/auth/local/passkey/*` answer `503 passkeys_unavailable`.
- `GET /api/v1/auth/providers` gains `passkeys` (`false` here) and `GET /api/v1/admin/security-warnings` gains `passkeys: {available, reason, suspended_roles}` (`suspended_roles` is the roles whose "Require passkeys" setting is paused; see "Require a Passkey for a Role").
- An account whose only second factor is a passkey **cannot sign in** while passkeys are off: sign-in answers `403 passkey_unavailable` and tells the person to ask an administrator to reset their sign-in factors. An administrator's Reset MFA clears the passkey, after which the person signs in and enrols an authenticator app (TOTP). Accounts with TOTP are unaffected. This includes the last administrator: run `docker compose exec app /app/server reset-factors <email>` (from the `docker/` directory) on the server to clear their factors. Passkeys registered under a domain `BASE_URL` that is later fixed work again if the domain matches.

What to check: if your instance is on an IP or single-word host and you want passkeys, give it a DNS name and set `BASE_URL` to it. Changing the domain invalidates passkeys registered under the old one.

### API requests that now fail (#421)

These affect scripts and integrations that call the API. Eight can make a request that used to succeed now fail:

- **Reclassifying a Resolved or Closed ticket is `409 ticket_closed`.** See *Reclassifying a Ticket Re-matches Its SLA Policy and Is Audited*. Before, `PATCH /tickets/{id}` with `category_id`, `type_id` or `item_id` succeeded on a Closed ticket. Fix: reopen it first, or open a follow-up.
- **Two new `400 bad_request` refusals on tickets.** `PATCH /tickets/{id}` with `type_id` or `item_id` and no `category_id` answered 200 and changed nothing; it is now refused. Resolution notes longer than 50,000 bytes (`POST /tickets/{id}/resolve`, or a link with `resolve_as_duplicate`) are refused; longer notes already stored stay as they are.
- **A new ticket needs a description.** `POST /tickets`, `POST /guest/tickets` and MCP `create_ticket` with no description, or a blank one, are now `400 bad_request` ("description is required"). Before, the ticket was filed. Fix: send one. A follow-up is exempt, and existing tickets with none keep working.
- **Unknown settings keys are refused.** `PATCH /api/v1/admin/settings` with a key that is not a real setting now answers `400 unknown_setting`, names the key, and writes nothing (not even the valid keys in the same request). Before, any key was stored, so a typo such as `mfa_enabld` answered 204 and changed nothing. Fix: use the exact setting names from `GET /api/v1/admin/settings` (the `_set` presence flags are still refused with `readonly_setting`). Only a signed-in session can call this route at all now (see the API hardening section above), and rows that are not settings are no longer returned by `GET /admin/settings`.
- **(Beta only.) `attachment_vt_lookup`, `attachment_vt_api_key`, `attachment_reputation_provider` and `attachment_reputation_api_key` are no longer settings:** a `PATCH /admin/settings` that names one is refused `400 unknown_setting`, and `GET /admin/settings` no longer carries `attachment_vt_api_key_set` or `attachment_reputation_api_key_set`. The upgrade deletes any stored value under one of them (000080, in *Migrations in this release*); nothing live is lost.
- **(Beta only.) A beta install that never saved the three #711 switches has them turned on by 000082**, because a beta cannot be told apart from 1.2. Turn them off under General → Tickets and Guest Access → Submissions to keep the beta's behaviour.
- **`POST /api/v1/tickets/{id}/resolve` with a body that is not valid JSON is `400`.** Before, it resolved the ticket and dropped the notes. An empty body still resolves with no notes.
- **`GET /api/v1/auth/verify-email` is `422 token_invalid` for an address that has since gained an account.** Before, it answered 200 and only the POST refused.
- **`GET /api/v1/categories` (and its `/types` and `/items` children) is `403` for a half-signed-in session.** A session that still owes a second factor or a password change used to read the category list as if it were signed in; it now gets `403 mfa_required` or `403 password_change_required`, like every other route. Fully signed-in callers and anonymous guests (while guest submission is on) are unchanged. API keys and OAuth tokens now need `tickets:read` for these three routes (see the API hardening section above).

### Secrets at rest: back up `SESSION_SECRET`, and changing it now needs a command (new in 1.3.0)

1.3.0 stores the secrets the server must hold in clear sealed under a key derived from `SESSION_SECRET`: webhook signing secrets, the SAML key, the OIDC client secret, the reputation keys and TOTP secrets. Migration 000078 adds the guard, and the first start seals the values already stored.

The full steps are also at https://gohelpdesk.org/docs/getting-started#change-session-secret.

- **Back up `SESSION_SECRET` apart from the database.** A database backup now holds only ciphertext. A restore needs the same `SESSION_SECRET`.
- **Changing `SESSION_SECRET` needs a command once a secret is stored.** A changed value already signed every session out. Now a server started with a different value does not exit. It starts in maintenance mode: it answers only the maintenance page, logs the two key ids and the command to run, and waits. Everyone signs in again after the rotation.

  **First, save the current `SESSION_SECRET`, before you change it anywhere.** The old value is the only key to the stored secrets, and the command needs it. Write it to a file readable by you alone, from the running process, not from the file you are about to edit:

  - Docker Compose, from the old app container while it still runs (`printenv` or `cat /proc/1/environ`, whichever the image has; `printenv` is the one to try first):

    ```sh
    docker compose -f docker/docker-compose.yml exec -T app printenv SESSION_SECRET > ~/ghd-old-secret.txt
    chmod 600 ~/ghd-old-secret.txt
    ```

  - A bare binary, from the running server's process, as root or as the service user (the process's environment is not readable by other users). Find the PID from the service unit (`systemctl show -p MainPID --value go-help-desk`, with your unit's name), or with `pgrep -o -x server` when the binary is started by its name; when it was started by full path, `pgrep -o -f /server` finds it:

    ```sh
    umask 077
    pid=$(systemctl show -p MainPID --value go-help-desk)
    tr '\0' '\n' < /proc/$pid/environ | sed -n 's/^SESSION_SECRET=//p' > ~/ghd-old-secret.txt
    ```

  Do not copy the value by eye from `docker/.env` or the env file, and do not trust the raw line in them. The text there may differ from the value the process holds: a quoted value keeps its quotes, and Compose and the shell interpolate `$` in some places but not others. The file from the running process is the value. Check that `~/ghd-old-secret.txt` is non-empty and at least 32 bytes before you continue. Keep it until the rotation is confirmed, then delete it with `rm -f ~/ghd-old-secret.txt`; it is the key to the stored secrets, so do not leave it in a shared or backed-up place.

  **Before you change `SESSION_SECRET`: do it outside working hours, and ask everyone to save their work first.** A tab that is open when the server starts waiting shows the maintenance screen at once, so text typed into a ticket reply or a note that has not been sent is lost. Pages that hold a one-time token (the guest ticket, verify email, reset password) keep their page, but a reload of the page loses the token as before.

  Procedure, with Docker Compose (the app service of `docker/docker-compose.yml`):

  ```sh
  # 1. Put the NEW value in docker/.env as SESSION_SECRET, then restart the app.
  #    It starts in maintenance mode and waits.
  docker compose -f docker/docker-compose.yml up -d
  # 2. Re-seal the stored secrets. The command asks for the OLD value at a hidden prompt, so run it
  #    from a terminal. Dry run first (changes nothing), then confirm.
  docker compose -f docker/docker-compose.yml run --rm --no-deps app rotate-secrets
  docker compose -f docker/docker-compose.yml run --rm --no-deps app rotate-secrets --confirm
  # 3. Nothing else. The waiting app leaves maintenance mode by itself, within a few seconds, with no restart.
  ```

  From a script, with no terminal, pipe the OLD value in as a file. `--previous-secret-file PATH` names a path inside the container, so it needs a bind mount readable by the container's user; `-` reads stdin, and the redirect below feeds it:

  ```sh
  docker compose -f docker/docker-compose.yml run --rm --no-deps -T app rotate-secrets --previous-secret-file - --confirm < ~/ghd-old-secret.txt
  ```

  The environment form, `-e SESSION_SECRET_PREVIOUS`, also works, but it puts the value in `docker inspect` for that run's container and in `/proc/1/environ` of it while it runs; for a bare binary it is in `/proc/<pid>/environ`. Prefer the prompt or the file.

  Procedure, with a bare binary (the service environment already holds the new `SESSION_SECRET`):

  ```sh
  (
    # Each value is read from the file as the file holds it, not parsed by the shell. The subshell keeps the
    # three variables out of your own shell. A value in quotes keeps the quotes here; systemd strips them, so
    # write the value without quotes, or give it through the service environment.
    export SESSION_SECRET="$(sed -n 's/^SESSION_SECRET=//p' /etc/go-help-desk.env)"
    export DATABASE_URL="$(sed -n 's/^DATABASE_URL=//p' /etc/go-help-desk.env)"
    export BASE_URL="$(sed -n 's/^BASE_URL=//p' /etc/go-help-desk.env)"
    /usr/local/bin/server rotate-secrets              # dry run: asks for the old value at a hidden prompt
    /usr/local/bin/server rotate-secrets --confirm
  )
  ```

  The command prints `SESSION_SECRET key id: <id>`. A waiting server logs the same id as `key_id`: compare them before you confirm.

  The old value is given to `rotate-secrets` only, from exactly one source: the hidden prompt (the default at a terminal), `--previous-secret-file PATH` (or `-` for stdin), or `SESSION_SECRET_PREVIOUS` in that command's environment. It is never put in `.env` or in a service's environment. Do not keep it in `docker/.env` either: `docker compose run -e SESSION_SECRET_PREVIOUS` picks a value up from the `.env` next to the compose file as well. Use the prompt or `--previous-secret-file -`. `--previous-secret VALUE` also works, but it warns: a secret on the command line is visible to other users and in shell history. A running server is refused by the command; waiting servers do not count. Without `--confirm` the command only reports what it would change. **Never run `server adopt-secrets-key` from a node whose `SESSION_SECRET` is out of date:** it discards every value that does not open under the `SESSION_SECRET` of that node, which after a rotation is the new key's data. Break-glass: if the value was changed by mistake, set it back and restart.
- **Breaking: `/health` answers `503 {"status":"maintenance"}` while stored secrets wait** (the page and every API route answer 503 too, with `Retry-After: 30`). Use `/health` for readiness, and do not use it as a liveness probe: a probe that restarts the process on failure would not fix maintenance, and the process stays up on purpose.
- **Within the 1.3.0 beta, usage errors of `rotate-secrets`, `adopt-secrets-key` and `unseal-secrets` now exit 2 (they exited 1 before).** That covers a flag or argument a command does not take, two old-secret sources, and no old secret without a terminal. Any other failure still exits 1, and a non-zero status is still a failure: a script that only tests for non-zero needs no change.
- **If the old value is lost, run `server adopt-secrets-key --confirm`.** Without `--confirm` it only lists what it would discard and changes nothing; with it, it discards only what cannot be read. A webhook whose secret is lost is disabled and must get a new secret. SAML, OIDC and the reputation keys are cleared or switched off, and the feature notes say how to restore each one. TOTP enrolments are cleared, and those people enrol again. The audit log keeps the counts and the ids, never a value.
- **If you sign everyone out during an incident by changing `SESSION_SECRET`,** use the per-account controls, or `server rotate-secrets`, which keeps the stored secrets readable.
- **A fresh install, or one with no secrets stored,** is not affected by a changed `SESSION_SECRET`: the server re-keys its check and writes a warning to the log.
- **Keep old replicas stopped during the upgrade.** An old binary that reads a sealed value would use the envelope text as the secret.
- **Every server must run this build before anyone runs `rotate-secrets`, `adopt-secrets-key` or `unseal-secrets`.** A server on the previously published 1.3.0 beta has neither the write check nor the unseal marker (migration 000100). It can still store a value under a key the database no longer names, so upgrade every server first, then run the command.
- **A secret stored under a key the database did not name is not repaired by the upgrade.** If a server wrote a secret before this build under a key other than the one the check row names, that value shows as unreadable in the security warnings. Set it again through the admin interface. For a TOTP secret, reset that account's factors, and the person enrols again.
- **A save under an out-of-date `SESSION_SECRET` is refused with `secret_key_changed`** (HTTP 503: "This server is running with an out-of-date SESSION_SECRET, so it cannot save secrets. An administrator must restart it with the current one."). Restart that server with the current value. Nothing is written.
- **After `unseal-secrets`, a start waits instead of sealing.** The unseal leaves a marker in the check row, so a server started under any `SESSION_SECRET` waits in maintenance mode (verdict `waiting-unsealed`) and seals nothing. The way back without a rollback is `server adopt-secrets-key --confirm` with the current value; it discards nothing, and the waiting server then starts by itself.

### Webhook receivers (#448)

Two changes can break a receiver. A third change is additive: every signed delivery also carries a timestamped V2 signature, which a receiver should verify and then require (see *Webhook signatures: V2* in the API hardening section above, with receiver examples). Retries, delivery ids and history are under Changed behaviour and New features.

#### The raw payload is now ids only

A hook with payload format **Raw JSON** is sent only the event name (`Type`), `TicketID`, `ActorID`, `OccurredAt` and, where the event has them, a `Payload` with `new_status_id` or `target_id`. These are gone from the payload: `TrackingNumber`, `Subject`, `Priority`, `guest_email`, `reporter_email`, `ReplyBody`, and the `internal` and `link_type` fields. A receiver that reads any of them must fetch the ticket through the REST API using `TicketID`. Whether something is a reply or a note is now the event name (below).

Slack, Teams, Discord and Jira Automation hooks are not affected: their messages still carry the subject, tracking number, status and public reply text, and never an address or a note's text.

Later in 1.3.0 the payload gained ids, and new events gained their own (all additive; see "Writes That Used to Announce Nothing (#630)" under Changed behaviour): `reply_id` on `ticket.replied` and `ticket.note_added`, `target_id` and `link_type` on `ticket.unlinked`, `attachment_id` on `ticket.attachment_added`, and `user_id` on `ticket.followed` and `ticket.unfollowed`. The `link_type` removed above is still not sent on `ticket.linked`.

#### Internal notes are their own event

`ticket.replied` is now sent for customer-visible replies only. Internal notes are sent as the new `ticket.note_added`. A hook subscribed to `ticket.replied` stops receiving notes; add `ticket.note_added` (or choose all events) to keep them.

### Requesters see less of their tickets (#464)

- **Requesters no longer see the activity history.** `GET /tickets/{id}/audit` and `GET /tickets/{id}/history` now answer a reporting user `403`; before, a requester could read the audit feed (with assignment actors withheld) and the status timeline of their own ticket. The ticket page no longer shows them status-change events in the conversation either. Requesters see the ticket's current state and its public replies, as before. Staff and administrators are unchanged, and guests never had either route. A script that signs in as a requester and reads those two routes will now get `403`.
- **A requester now receives only an allowed list of ticket fields**, in every ticket response including MCP and the follow-up. They get `id`, `tracking_number`, `subject`, `description`, `description_format`, `status_id`, `priority`, `category_id`, `type_id`, `item_id` (only while *Show Items to registered users* is on, #711; on after an upgrade, off on a new installation), `created_at`, `resolved_at` and `resolution_notes`. **They no longer receive** `assignee_user_id` (a requester has no route that turns the id into a name), `assignee_group_id`, `reporter_user_id`, `guest_email`, `guest_name`, `guest_phone`, `closed_at`, `updated_at`, `pending_since`, `sla_paused_seconds` or `reopen_count`. A script that signs in as a requester and reads those keys will find them gone; the ticket page does not read them. A field added to a ticket in a later release stays hidden from requesters until it is added to the list. Guests no longer receive `updated_at` (they had it); the rest of their view is unchanged. Staff and administrators are unchanged except that `reopen_count` is omitted when 0.

### Admin API: inactive statuses, custom-field codes, ticket counts, names (#419)

- **Inactive statuses are retired for everyone.** `PATCH /tickets/{id}` with a `status_id` that names an inactive status now answers `409 status_inactive`, for staff, administrators and API keys alike; before, the move was accepted. Tickets already in an inactive status stay there and can move out, and sending a ticket the status it already holds is not a move. The ticket status picker no longer lists inactive statuses (the ticket's own status stays listed). If you deactivated `Pending` expecting SLA pausing to carry on, it now stops for new tickets; see the SLA section of DESIGN.md. If the configured reopen target status is inactive, every reopen (forced reopen, a requester's or guest's reply on a Resolved ticket) goes to New instead, administrators see a banner (`reopen_target` in `GET /admin/security-warnings`) asking for an active status, and the `PATCH /admin/statuses/{id}` that deactivates the target returns a `warning`.
- **Custom-field errors have their own codes.** A name already in use (create or PATCH of a definition) and a field assigned twice to one place now answer `409 conflict` (they were `400 bad_request` with the database's own text). A `field_def_id` that names no field answers `400 invalid_reference`. A database failure on these routes is a `500 internal_error`, not a `400`. Validation errors stay `400 bad_request` with the same messages. No response carries database text any more.
- **A failed ticket count fails the request.** `GET /admin/statuses` and `GET /statuses` answer `500` when a count cannot be read; before, the status was reported with `ticket_count: 0`, and the admin page treats 0 as safe to hard-delete.
- **Category, type and item names are trimmed on `PATCH`**, as they are on create. A name sent with spaces around it is stored without them, and the response is the saved row. Names already stored are not changed.

- **API keys list and revoke only themselves.** See *API key delete is scoped to its owner* under Security.
- **The reopen target cannot be Resolved or Closed.** `PATCH /admin/settings` with `reopen_target_status_name` set to either now answers `400 invalid_reopen_target` and writes nothing; before, it was stored, and a requester's reply then closed the ticket or left it Resolved. An instance that already stores one of them reopens into New; pick another target under Ticket lifecycle.
- **An administrator's password reset is temporary.** `POST /admin/users/{id}/password` now sets `must_change_password`: the account signs in with the password the administrator chose, and may then do only one thing, change it (`password_change_required`, as after a console unlock). Before, the reset left the flag as it was and the account kept the administrator's password indefinitely. Tell the person to expect the prompt; an administrator who resets their own account is prompted too. An account that signs in by single sign-on is not affected. The new password must differ from the temporary one: `PATCH /me/password` answers `400 password_unchanged` while the change is owed. A script that "changed" it to the same value now fails.
- **An administrator's API key can always revoke itself.** `DELETE /admin/api-keys/{its own id}` needs no `credentials` scope from an administrator's key; before, it needed `credentials:write`. Any other id still needs `credentials:write` (without it `403 insufficient_scope`, with it `404`), listing still needs `credentials:read`, and a staff member's key still cannot revoke itself through the API.

### Guests Can No Longer Upload Until You Turn It On (#445)

Before this release a guest could attach a file through `POST /api/v1/guest/attachments` whenever guest submission was on. **That is now off by default, including on an upgraded install.** A new setting, **Guests may attach files** (`guest_attachments_enabled`, Admin → System → Guest Access → Submissions, under guest submission), controls it. Until an administrator turns it on, the route answers the generic `404 not_found` a bad link gets, and a script that uploads as a guest will see that.

- **Dependent on guest submission.** It only takes effect while guest submission is on.
- **Per-file limit.** `guest_attachment_max_mb`, a slider that runs from 1 MB up to the per-file limit `attachment_max_mb` (25 MB by default, see *Administrators Can Set the Largest Upload (#673)* under New features), 5 MB by default. A guest is held to the lower of it and the per-file limit, and a value above the per-file limit is refused with `400` at save. Over the limit is `413 too_large`, and the message names the limit.
- **Two more limits, with small defaults.** `guest_attachment_max_per_ticket` (1 to 50, default 5) caps the files guests can attach to one ticket, and `guest_attachment_uploads_per_hour` (1 to 30, default 3) caps uploads per guest link per hour. Over the cap is `409 guest_attachment_limit`; over the rate is `429 rate_limited` with `Retry-After`. Both are on the same settings page, under the switch. The rate is counted in the database per ticket, so a restart does not clear it and replicas share it (see *Rate Limits Are Kept in the Database*). A refusal decided before the scan (wrong type, too big) does not use up the guest's hour; anything decided after it (not an image, a malware verdict) or a server fault does. Refused attempts also share a fixed 20-per-hour budget per ticket.
- **Session only.** All of these settings need a signed-in administrator; an API key sending either is refused (an administrator's key gets `403 insufficient_scope`, since no key can be issued `settings:write`; `403 session_required` only for a key stored with that legacy scope; a staff member's key gets `403 forbidden`) and an OAuth client gets `403 forbidden`, as on every `/admin` route, as with every other setting since the API hardening above.
- **The guest page now has an Add files button** while the setting is on. Uploads get the same type, scanning and reputation rules as everyone else's, and are download-only. The submission form (`/submit`) has none: the link to attach from is emailed once the ticket exists.
- **`GET /api/v1/site`** gains `guest_attachments_enabled` and, while it is on, `guest_attachment_max_bytes`, `guest_attachment_max_per_ticket` and `guest_attachment_uploads_per_hour`. It also gains `ticket_cc_attachments_enabled` (see *Copy recipients*), and the three figures are offered while either upload switch is on, so a copy-only instance has the size for its link.
- **Migration 000054** (runs on start, nothing to do) adds `attachments.uploaded_by_guest`, default false, so the cap counts only guest uploads. Files guests attached before the upgrade are not counted toward it. The settings themselves need no migration; they are read with their defaults.

What to check: if your guests attach files today, turn the setting on after you upgrade.

### `GET /users/lookup` is closed to API keys and OAuth clients (#290)

`GET /api/v1/users/lookup` now answers `403 session_required` to an API key of a staff member or an administrator, whatever scopes it holds, and to an OAuth client whose service user is staff; an OAuth client whose service user is a `user` gets `403 forbidden`, because the role check runs first. In the 1.3.0 betas it opened to any credential with `users:read`, which a staff key could be given, so a key could search the user directory by name or address. It is for the New ticket page's requester picker, in a signed-in session, and nothing else. Staff keys can no longer be given `users:read` (it opened nothing else for them); keys that already hold it keep it and it does nothing.

What to do: a script that filed tickets for other people by looking the person up first sends `reporter_email` on `POST /api/v1/tickets` (or MCP `create_ticket`) and lets the server resolve it: the ticket goes to the account with that address if there is one, otherwise it is a guest ticket (`guest_name` required, guest submission on). `reporter_user_id` still works for ids you already have. An administrator's key that searched accounts by name or address can use `GET /api/v1/admin/users?page=1&q=` (read-only, `users:read`; `q` applies only with `page`); staff keys have no replacement.

### `PATCH /api/v1/me/password` now needs `current_password` (#555)

In 1.2.0, `PATCH /api/v1/me/password` took `password` alone and did not ask for the current password. 1.3.0 requires `current_password` and refuses a missing or wrong one with `400 invalid_current_password`, so a 1.2.0 script that sends only `password` now fails. The new name for the replacement is `new_password`; `password` is still read when `new_password` is absent. Wrong guesses are counted per account against a budget the size of sign-in's (`AUTH_RATE_LIMIT_PER_MINUTE`, a separate counter) and answer `429 rate_limited` once it is spent; the correct password is still accepted. A `401` from this route means there is no session. The account page shows a wrong current password inline and keeps the person signed in.

### Existing Tickets Are Marked `web`, Even If They Came by API or MCP (#130)

1.3.0 records how each ticket arrived (`source_channel`: `web`, `api`, `mcp`, `guest` or `phone`). **Tickets that exist when you upgrade are all marked `web`**, because the channel was not recorded before 1.3.0 and cannot be worked out afterwards. A ticket an integration opened over REST or MCP, or a guest submitted, reads `web` too. Channel counts that include dates before the upgrade are not a record of how those tickets came in. Use the upgrade date as the start of any channel report.

- **The channel is recorded from the entry point and cannot be set by a caller.** `POST /tickets` with an API key or OAuth client is `api`; the same call in a browser session is `web`; MCP is `mcp`; the guest form is `guest`. A follow-up records its own entry point, not the original's.
- **A request that sends `source_channel` is refused with `400`** (nothing is created): any value from an API key or OAuth client, and any MCP `create_ticket` that includes the argument (a tool error: `unknown argument: "source_channel"`). An integration that sent the member before, which was ignored, now fails. The one value a person can send is `phone`, from the web app, when staff file for someone else.
- **Migration 000056** adds `tickets.source_channel` (no table rewrite, no default afterwards). As for migration 000055, **stop every old (1.2 or earlier) instance before it runs**: an instance still on the old version cannot insert a ticket once the default is gone.

### Custom Fields: Three Requests the API Now Refuses (#603)

- **`PATCH /admin/custom-fields/{id}` answers `409 conflict` when it changes `field_type` while any ticket holds a value for the field.** It used to accept the change. The admin page shows the type as fixed once a ticket uses the field.
- **It also answers `409 conflict` when it removes an option that any ticket holds**, unless the same request moves that option to `retired_options`. It used to accept this too. An API client that edits select fields must retire an option that is in use instead of removing it. An option that no ticket holds can still be removed.
- **`PUT /tickets/{id}/custom-fields` answers `400 bad_request` for a `number` field whose value is not a number.** It used to store any text. The value is trimmed, then must be what Go's `strconv.ParseFloat` accepts, except NaN, infinity, out-of-range values, hexadecimal and underscores. The text is stored as written. On ticket creation such a value is dropped instead of refused: see *`POST /tickets` may report dropped custom-field values* under New features. Values stored before the upgrade are left as they are and shown as they are; because the ticket page now sends only the fields that changed, one of them blocks only a save that changes that field.

A write to a deactivated field is refused as well: see *Custom Fields: Order, Deactivation and Where a Field Appears* under Changed behaviour.

### Custom Fields: The API Now Enforces Required Fields and Three More Rules (#626)

These were rules of the admin page and the new-ticket form only. The server now holds every caller to them.

- **`POST /tickets` answers `400 bad_request` when a field the ticket's classification requires has no usable value.** It used to create the ticket without the value. This is for every caller: a browser session, an API key, an OAuth client, and staff or administrators filing for someone else with `reporter_user_id` or `reporter_email`. MCP `create_ticket` returns the same refusal as a tool error. A field is required when its most specific attachment (item over type over category) is shown on the new-ticket form and marked required, and the field is active. A field that is hidden from the form, or deactivated, is not required, and neither is one attached at a type or item the ticket does not have. A requester's request is judged without an item unless *Show Items to registered users* (`users_show_items`) is on, because only then can a requester pick one; with it off an item they send is ignored. The message names each missing field. **The value must also be one the field accepts**: for a required select field, an option that is retired or does not exist is refused with `400` instead of being dropped with a warning, because a ticket created without the field is what the rule is there to prevent. An empty value, or spaces, is no value. Nothing is created and no tracking number is used. A script that files tickets into a category with a required field must send it; to see what a category asks for, call `GET /tickets/fields?category_id=` (or MCP `list_ticket_fields`) and send every field with `visible_on_new` and `required_on_new` both true. One window remains: an administrator who makes a field required between the check and the create lets that one ticket through without it. **Follow-ups are exempt:** `POST /tickets/{id}/follow-up`, `POST /guest/follow-up` and MCP `create_follow_up` file a ticket in the original's category, type and item, and their routes take no custom-field values, so the request could never satisfy a required field and is not held to it. They carry the original's values afterwards (see *Follow-ups of Closed Tickets: Eight Limits Fixed (#625)* under Changed behaviour), which usually satisfies it. If the values cannot be saved after the ticket was created (a database fault) and the classification has a required field, the answer is `500` naming the ticket that was filed, not `201`; with no required field it stays `201` with `not_saved` warnings.
- **A custom-field value has a length limit, and an over-long one is `400 bad_request` before anything is created** (`POST /tickets` for every caller and every field, MCP `create_ticket`, `POST /guest/tickets`, and `PUT /tickets/{id}/custom-fields`, which stays all or none). It used to be accepted, up to what the database index under the values could hold: a value over about 2.7 KB of ordinary text could not be saved at all, and took every other value of its request with it. The limits, in **characters** (Unicode code points), not bytes: **255 for a `text`, `number` (after trimming) and `select` field, and 10,000 for a `textarea` field** (owner decision, 2026-11-11). An option of a select field is held to 255 too, since a longer one could never be chosen. **An option already saved over 255 characters** (a select field made before the limit) **can no longer be chosen** after the upgrade, because a value must be one of the options and a value is at most 255 characters; tickets that already hold it keep it and show it. The field can still be edited with the long option in it: only a *new* option over 255 is refused. **To shorten it:** on Admin → Custom Fields, open the field, change that option's text to something of 255 characters or fewer (renaming an option that tickets hold retires the old text and adds the new one, so those tickets keep their value and show it as retired) and Save; or through the API, `PATCH /admin/custom-fields/{id}` with the new text in `options` and the old text in `retired_options`. Find them first by reading `GET /admin/custom-fields` and looking for an option over 255 characters. The message names the field and the limit and never repeats the value. **A value already stored over a limit is left as it is and still shows, and a value that does not change is not checked again:** an edit that does not send it is allowed (the ticket page sends only the fields that changed), and one that sends it back unchanged is accepted and does not rewrite it. A different value is held to the limit. A client that posts long text into a `text` field must move it to a `textarea` field or shorten it.
- **An administrator can set a lower limit on a `text` or `textarea` field** (`max_length`, owner decision 2026-11-11: "fixed caps but admin can lower it when they're defining the field"), in the **Maximum length** box of Admin → Custom Fields or with `max_length` on `POST /admin/custom-fields` and `PATCH /admin/custom-fields/{id}` (`null` removes it). It must be a whole number from 1 to one below the type's cap, or the request is `400`; a `number` or `select` field has none. The limit that applies is returned as `effective_max_length` on every definition and every field of a ticket, as `max_length` by `GET /guest/fields` and MCP `list_ticket_fields`, and the forms set `maxlength` from it. **Lowering it never changes a stored value**; values over the new limit stay and show. **The limit is enforced by the API and the forms only:** the database and the store know the fixed caps (255 characters, 10,000 for long text), so a write that bypasses the API (an import, a direct store call) is held to those and can store a value the API would refuse. Changes are audited (`custom_field_max_length_changed`).
- **`POST /admin/custom-fields`, and `PATCH /admin/custom-fields/{id}` when it changes `options` or `retired_options`, answer `400 bad_request` for a blank option, or an option that appears twice across the two lists** (compared exactly: `a` and `A` are two options). They used to refuse only an option in both lists. A request that does not touch the lists is not checked, so a field a client left with a blank option can still be renamed.
- **Attaching a field answers `409 conflict` when the same field is already attached above or below that place** on one path (a category, one of its types, one of that type's items). Before, the second attachment was accepted and the field was shown once, at the most specific place, with that place's settings. The message says where the field already is. Attachments that overlap already are left as they are, and the most specific one still decides; nothing is migrated.

What to check: any script that creates tickets, and any that attaches one field at more than one level of a category.

### Passkeys: A Key Whose Counter Did Not Advance Is Refused, and You Cannot Reset Your Own MFA From the User Page (#616, #615)

Two requests that used to succeed now fail.

- **A passkey sign-in whose signature counter did not advance is refused.** `POST /api/v1/auth/local/passkey/finish` answers `401 passkey_suspect`, **every session the account holds ends** (the one signing in included), and an audit entry `passkey_clone_suspected` is written on the account, naming the key by id. A copy of a key runs its own counter, so two copies in use soon trip this. Authenticators that report a counter of zero forever, as most do, are not affected: zero against zero passes. The cost is a person whose authenticator reports a faulty counter being refused; the refusal is per sign-in and not a ban, and the fix is to remove the key (its owner from the Account page, or an administrator from the user page) and register a new one. **A sole administrator whose only second factor is that key cannot do this alone: run `docker compose exec app /app/server reset-factors <email>` (from the `docker/` directory) on the server.** Before this change a counter that did not advance was only written to the server log.
- **`PATCH /api/v1/admin/users/{id}` with `reset_mfa: true` on your own account answers `409 own_account`**, and nothing in the request is applied. The user page no longer offers Reset MFA or Remove on your own account. Manage your own authenticator and passkeys from the Account page; another administrator, or `reset-factors` on the server, resets yours. `reset_mfa: false` and every other edit of your own account are unchanged.

What to check: a script that clears an administrator's own MFA through the API now gets `409`; use another administrator or the server command.

### You change your own password on the Account page

`POST /api/v1/admin/users/{id}/password` on the caller's own account answers `409 own_account`. Change your own password on the Account page (`PATCH /api/v1/me/password`), which asks for the current one. An administrator who does not have it needs another administrator, the emailed reset link (if the account has a password) or `unlock` on the server.

### SAML: the identity provider's metadata URL must be https (From 1.2)

Saving a SAML metadata URL that is not `https://` is now refused, before anything is fetched:
`PUT /api/v1/admin/saml` answers `400 invalid_url` and `PATCH /api/v1/admin/settings`
(`saml_metadata_url`) answers `400 bad_request`, each with a message that says the URL must be
https. `ftp:`, `file:` and `gopher:` URLs, which were saved and then failed to load, are refused
the same way. An `https` URL never follows a redirect to `http`: not on a save, not on the hourly refresh, and not at start-up either.

- **What you see after the upgrade: an `https` metadata URL that redirects to `http` stops
  loading, and that includes start-up.** The redirect is refused on every fetch, because the
  cleartext leg would let someone on the path swap the signing certificate. After the first
  restart on 1.3.0 the server starts with SAML off, and **SAML sign-in is unavailable until an
  administrator fixes the URL**. This does not turn password sign-in back on for everyone. Who
  can still sign in depends on "Require SAML for staff and users":
  - **Switch on:** staff and requesters cannot sign in at all. A correct password is answered
    `401 invalid_credentials`, and an OIDC sign-in is refused with `saml_required`.
    Administrators keep password and OIDC sign-in and should fix the URL. The security
    warnings show SAML as not loaded, and the server problems bar shows a red notice.
  - **Switch off:** anyone with a password or OIDC keeps signing in that way. Nothing appears
    in the security warnings; only the server log shows that SAML did not load.
  - An administrator who signs in only through SAML has no other way in while SAML is not
    loaded, whatever the switch says. Another administrator can fix the URL, or the operator can
    run `server unlock <email>` on the server. It replaces the account's password with a
    generated one, prints it, and sets the account to change its password at the next
    sign-in.

  Check before you upgrade (step 2 above): run `curl -sSL -o /dev/null -D - "<metadata URL>"`
  and look for any `http://` Location header, in any letter case.
- A stored `http` URL keeps loading at start-up, and the security warnings already say "SAML
  metadata is not refreshed automatically" for it. **But the next time anyone saves the SAML
  settings in the web interface, the save is refused until a stored `http` URL is https**,
  because the form always sends the URL. The identity provider's certificate rollover needs that
  form save (regenerating the help desk's own certificate alone is not refused), so change the
  URL before you need it.
- **What to do:** use your identity provider's https metadata address (every hosted provider
  publishes one), or paste the metadata XML instead. If your provider serves metadata only over
  plain http on a private network, download the XML and paste it. If the https address redirects
  to `http`, the help desk will not load it, at start-up or on save: point the URL at the final
  `https` address, or paste the XML. Until you do, SAML sign-in does not work.
- **Why:** the metadata decides which certificate the help desk trusts to sign anyone in.
  Fetched over plain http, anyone on the path can swap it. The hourly refresh already refused
  http for that reason; a save now does the same.

### SAML: the first sign-in links an existing local account (From 1.2)

Until now a SAML sign-in whose address belonged to a local account was refused
(`/login?error=email_taken`). With "Require SAML for staff and users" on, such a person could
not sign in at all. Now the first SAML sign-in **links** a live, enabled, non-administrator
local account that has no OIDC identity and whose domain passes the allowed-domains list. Role,
tickets, password and factors stay, sessions are not ended, and an audit entry `saml_linked` is
written. **Administrators are never linked** (their SAML sign-in answers `account_link_refused`): they keep password (and OIDC) sign-in, also under
Require SAML. A disabled local account now answers `account_disabled` instead of `email_taken`.
A domain off the list now answers `domain_not_allowed` instead of `email_taken`.

**Check before upgrading:** the identity provider's email attribute decides which account a
person gets. Make sure users cannot edit it at the provider.

**Legacy accounts that differ only in case.** Addresses ignore case everywhere from this release, and the upgrade refuses to start while two live accounts differ only in case: see *Email addresses ignore case*.

### SAML: a metadata URL that cannot be loaded is not saved (From 1.2)

- 1.2 saved a SAML metadata URL that could not be loaded and answered 200 with a warning. The
  running configuration was kept until the next restart, and then SAML did not load at all,
  because the stored URL was bad.
- **Now such a save is refused and nothing is saved.** `PUT /admin/saml` answers
  `400 invalid_saml_metadata`, and the settings `PATCH` answers `400 bad_request`, with a fixed
  message. The error itself is in the server log. The running configuration is kept.
- **The web form always sends the URL**, so a form save while the identity provider is
  unreachable from the server is refused, a certificate upload included. Retry when it is
  reachable, or paste the metadata XML. Regenerating the help desk's own certificate sends no URL
  and is not refused.
- **Not changed:** an identity provider that is down at start-up or during the hourly refresh
  still leaves SAML as it was, running or off, as before. A save that does not send the URL is
  not refused when the stored URL does not load: it answers 200 with the warning. The same
  happens in the rare case that a URL loads for the check and fails the second fetch a moment later.
- **Private CA:** the help desk can only load a URL whose certificate its own trust store accepts.
  Paste the metadata XML, or mount your CA certificate and set `SSL_CERT_FILE`.

### SAML: the assertion must name this help desk as its audience (From 1.2)

1.3.0 updates the SAML library (crewjam/saml 0.5.2). The new version requires two parts in every
assertion that the version before it accepted an assertion without:

- an `AudienceRestriction` whose `Audience` is this help desk's **Entity ID**,
  `<BASE_URL>/api/v1/auth/saml/metadata`, shown with a Copy button under Admin → System →
  Authentication → SAML. (An assertion that names a different audience was already refused.)
- a `SubjectConfirmation` whose method is `urn:oasis:names:tc:SAML:2.0:cm:bearer`.

**Who is affected.** Only an identity provider that leaves one of them out. Both are part of the
standard SAML web sign-in profile. The library's own tests accept responses captured from Okta,
OneLogin and Google. We have not tested other providers one by one, so check a custom or
hand-configured one.

**Check before upgrading:** look at one SAML response from your provider (a browser SAML tracer
shows it, unless the assertion is encrypted) for both elements. If the audience is missing, set the
provider's "Audience", "SP Entity ID" or "Identifier" for this application to the Entity ID above.

**What you see otherwise.** The person returns to the login page (`/login?error=saml_refused`), and
the server log has a line "SAML sign-in refused" whose reason is
`assertion Conditions has no AudienceRestriction for ...` or
`assertion has no bearer SubjectConfirmation`.

**Encrypted assertions.** The key must be encrypted with RSA-OAEP, the method the help desk's SAML
metadata lists. RSA 1.5 (`xmlenc#rsa-1_5`) is no longer accepted: if your provider lets you choose,
choose RSA-OAEP.

### SAML: signed sign-in requests

After the upgrade, SAML sign-in works as before, but it cannot be used for "Confirm it's you", and administrators see a notice, until these steps are done. Do them in this order. A new install signs its requests already: do steps 2, 4 and 5 when you set SAML up, and step 6 when you replace the certificate.

1. Sign in as an administrator with a password. If every administrator uses only SAML, run `docker compose exec app /app/server unlock <email>` for one of them: it prints a one-time password, clears that account's second factors and ends its sessions.
2. Under **Admin → System → Authentication → SAML**, check that the certificate is RSA (the generated one is) and give it to the identity provider: upload the file from **Download certificate**. Importing `<BASE_URL>/api/v1/auth/saml/metadata` does not do this at this step: the metadata lists the certificate as a signing certificate only while **Sign sign-in requests** is on, so if you register it by import, import (or re-import) after step 3. Do **not** require signed requests there yet.
3. Turn on **Sign sign-in requests** and save. It asks you to confirm it's you. Once on it stays on. Sign in through SAML in a private window to check, keeping your administrator session open. With several replicas, restart the others or wait an hour: each reloads hourly. A provider that cannot accept signed requests: run `docker compose exec app /app/server saml-signing-off`, then restart the app.
4. Set the identity provider to **require** signed requests and to refuse unsigned ones. Signing alone does not protect you. Sign in in a private window again.

   | Provider | Setting | Source |
   |---|---|---|
   | Keycloak, **26.8.3 or later** | Client → Keys → Client signature required | tested on 26.8.4 |
   | Entra ID | Enterprise application → Single sign-on → Verification certificates → Require verification certificates. The same dialog takes the certificate, so do steps 2 and 4 together, right after step 3 | vendor documentation |
   | Okta | Signed requests, with the signature certificate uploaded | vendor documentation |
   | Google Workspace, AD FS | not checked | |

5. In the same settings, press **My provider requires signed requests**. With Keycloak, upgrade it to 26.8.3 or later first (earlier versions do not reliably ask the person again), and turn on the client setting **Include AuthnStatement**, which sends the authentication time a confirmation needs. Until then leave this unconfirmed, and use a password or OIDC to confirm it's you. SAML can now be used to confirm it's you, and the notice goes away. A change to the provider's entity ID or sign-on addresses, or to your `BASE_URL`, asks you to confirm again.
6. Before you replace the certificate later (**Regenerate** or an upload), give the provider the new one; until it has it, it refuses sign-ins.

**Optional, for Keycloak: check the real sign-in time.** Keycloak's `AuthnInstant` is the time it wrote the answer, not the time the person signed in. To have the help desk check the sign-in time as well:

1. In Keycloak, open the client's dedicated scope and add a mapper of type **User Session Note**. Give it a **Name** (for example `auth_time`), set **User Session Note Attribute** to `AUTH_TIME`, set **SAML Attribute Name** and **Friendly Name** to `auth_time`, and set the name format to Basic.
2. Under **Admin → System → Authentication → SAML**, enter `auth_time` as the **Sign-in time attribute** and save. It asks you to confirm it's you.
3. In a private window, sign in through SAML as an administrator, then create an API key under **API Keys** → **Add new key**. It asks you to confirm it's you: choose **Sign in again with your identity provider**, and delete the key afterwards. If the confirmation is refused, clear the field in the session you still have open. If nobody can confirm any more, run `docker compose exec app /app/server unlock <email>` for an administrator: it prints a one-time password, clears that account's second factors and ends its sessions.

From then on a confirmation through SAML needs that attribute: one value, in seconds since 1970. This does not replace the version requirement.

Before going back to 1.2, turn off the requirement at the identity provider: 1.2 does not sign.

### Email signup stops while "Require SAML" is on (From 1.2)

Self-service signup makes an account that has only a password, and "Require SAML for staff and users" refuses a password from anyone but an administrator. An instance that runs both stops taking signups: the sign-in page no longer offers "Create one", and the signup and verification calls answer `403 signup_disabled`. A verification link mailed before the upgrade is not used up: it works if you turn the switch off within its 24 hours. Accounts already created are not changed.

A verification link also follows the signup settings as they are when it is used: it is refused while signup is off (`403 signup_disabled`) or while the address's domain is not admitted (`422 domain_not_allowed`), and is not used up.

### Email addresses ignore case (From 1.2)

`Boss@Example.com` and `boss@example.com` are one address (owner ruling). From this release every address is stored in lower case, the schema refuses any other spelling, and the unique index on `users.email` therefore makes an address unique ignoring case, over every account, deleted ones included. Sign-in, password change and reset, signup, the New user form, an address edit, SAML, OIDC, filing a ticket for someone by `reporter_email` (REST and MCP), copies, `unlock` and `reset-factors` all lower-case what they are given and look it up the same way. An address held by another account in any capitals is `email_taken` (`409` on the forms).

**What migration 000090 does**, in one transaction:

1. **It refuses if two live accounts hold one address in different capitals** (a disabled account counts as live). Nothing is merged, renamed or deleted: you choose which account stays. The refusal comes **before** the migrator marks anything, so the database stays at the version it was at (an upgrade from 1.2 is left at 21 with nothing applied) and is **not** dirty, the server exits, and the log says `migration 000090: N email address(es) are held by more than one live account ... Nothing was changed.` Fix the pairs and start again. (A database migrated by another tool, not by the server, meets the same check as an SQL error and the usual *dirty* recipe applies, with version 89.)
2. **It retires deleted twins.** A deleted account that shares an address, ignoring case, with another account gives the address up, as a create over a deleted address already does: the address becomes `deleted-<its id>@invalid` and its SAML and OIDC subjects are cleared. The row keeps its id, so its tickets and history stay. The account that keeps the address is the live one; otherwise the one stored exactly in lower case; otherwise one SAML did not create; otherwise the oldest. Each retired row gets one audit entry, `email_released`, with no actor and `after` holding `replaced_by_user_id` and `email_release_reason: upgrade_case_twin` (ids only). Searching the audit log or tickets by the old address no longer finds a retired row, as for any retired address.
3. **It lower-cases every other address.** An account written before 1.2.0 with `Boss@Example.com` shows `boss@example.com` afterwards. Nothing else about it changes, and no audit entry is written. List them first with `SELECT id, email FROM users WHERE email <> lower(email);`. Tickets keep the address a guest typed (`guest_email`); every comparison of it already ignored case.
4. **It adds the rule** `users_email_lower`.

**What changes for an account written before 1.2.0.** On 1.2 such an account could not sign in with its password, reset it or be unlocked, because those lookups compared exactly and the address was lower-cased on the way in. After this migration it can.

**Before you upgrade:** run `email-twins` (step 7 of *Before you upgrade*). It lists every group of accounts that differ only in case, says what the migration will do with each row (`keep`, `retire`, or `BLOCKS UPGRADE`), changes nothing, and exits 1 while any live pair would stop the upgrade, so a script can gate on it. To resolve a pair, from the console with the new image and the current database (they work on a 1.2 schema, and write nothing from 000090):

```sh
docker compose run --rm --no-deps app email-twins rename <user-id> <new-address>             # a dry run: says what it would do
docker compose run --rm --no-deps app email-twins rename <user-id> <new-address> --confirm   # does it
docker compose run --rm --no-deps app email-twins retire <user-id>                           # or delete the one you do not want: a dry run, prints its address and name
docker compose run --rm --no-deps app email-twins retire <user-id> --confirm                 # does it
```

`rename` gives the one account you name another address, refuses an address any account holds in any capitals (deleted accounts included) and an invalid one, and touches nothing else: its sessions, keys and tickets stay. `retire` deletes the one account you name as an administrator's Delete does, and refuses the last administrator (it says "this is the only administrator" for an enabled administrator, and that no administrator is enabled when none is) and a service account. **Both refuse any account that is not live and one of a pair where another live account holds the same address in any capitals** ("is not one of a pair that blocks the upgrade; nothing to do"), in the same transaction as the write: they are no general rename or delete, and on a database already at 000090, where no pair can exist, they refuse every account and change nothing. Once a pair is resolved the account is no longer one of a pair, so a mistyped new address cannot be corrected with the same command: use the web UI. The retire dry run prints the account's address and display name (control characters in either come out as backslash escapes), so you can check you pasted the right id. The row, its tickets and its history stay; the account stops signing in; its sessions, API keys, MCP connections and pending connection approvals are revoked; its open tickets return to the queue and it stops following them (a resolved or closed ticket keeps who handled it). It then becomes a deleted twin, which the migration retires. The one difference from the web: no webhook and no staff mail goes out for those tickets, because no server is running to send them. Neither command chooses between the two accounts for you. Each writes audit entries with no actor and no address: ids, counts, flags and who ran it at the console (`os_user`, `host`): `rename` one (`email_changed`); `retire` an `account_deleted` entry, an `api_keys_revoked` and a `connections_revoked` entry when it revoked any, and an `unassigned` entry (and an `unfollowed` one) for each ticket it returned to the queue. **A renamed account that signs in through single sign-on can be written back:** if the identity provider still sends the old address, the 1.2 server that is still running may store it again at the person's next sign-in and recreate the pair. Run `email-twins` again just before you upgrade. Stop sign-ups on the running 1.2 version while you do this, or run `email-twins` again afterwards: an address registered in another case in between is caught by that run and by the migration's own check, so nothing is lost, but the command cannot lock the old server out. The alternative is the web UI of the version you are running now: rename one account (Admin, Users, edit the address), or delete the one you do not want. The next run of `email-twins` should end `no twins`. It also counts addresses with non-ASCII characters: Postgres `lower()` follows the database locale, so those are the rows to look at yourself.

**Rollback.** The down migration drops the check and nothing else. Addresses stay lower case and the original spellings are kept nowhere; 1.2 handles lower-case rows, because it lower-cases every input. Deleted twins stay retired (their `email_released` entries say so). Restoring the pre-upgrade backup is the only way to get the old spellings back.

### Also breaking, described elsewhere

- A ticket-changing webhook delivers one event per change, and a receiver that switches on `Type` can miss a kind: see *One Change, One Event* under Changed behaviour.
- If `JWT_SECRET` is unset or short, OAuth clients must fetch a new access token once: see *JWT Secret* under Security.
- MCP `add_reply` now emails the requester: see *MCP `add_reply`* under Changed behaviour.
- `PATCH /admin/settings` null and error-code changes: see *Ticket and Settings API Responses (#420)* under Changed behaviour.

## Optional weekly check for new releases (off unless you choose it)

1.3.0 can check whether a newer release of Go Help Desk exists. **It is off.** It stays off after you upgrade, and nothing contacts GitHub unless an administrator turns it on.

- **What is sent.** One `GET` to GitHub's public releases API (`https://api.github.com/repos/PubliciaLLC/go-help-desk/releases/latest`) with exactly two request headers of its own: `User-Agent: go-help-desk` (a fixed name, no version number) and `Accept: application/vnd.github+json`. No query string, body, cookie, instance identifier or usage data, and nothing about your server or version. GitHub sees your server's IP address, as any website would.
- **How often.** At most once every 7 days, and not again after a restart until the week is up. A failed check (GitHub down, no route out) is logged once and tried again the following week.
- **What you see.** If a newer stable release exists, administrators (only) see a small dismissible line, "Version X is available (you run Y)", linking to the release. Nothing is downloaded or installed. Prereleases and drafts are ignored.
- **Air-gapped installs.** Leave it off. While it is off the server makes no request.
- **Where to choose.** On a new install, the setup screen asks (unchecked: "Check for new releases (contacts GitHub once a week; sends nothing about your server)"). On an upgraded install, **the first administrator who signs in after the upgrade is taken once through a short "After upgrading to 1.3.0" wizard**, and this is its first question. The wizard then asks about staff email notifications (the upgrade turned them off), staff API keys and their lifetime, the old-password reset window, and (only if guest submission is on) guest file uploads, which 1.3.0 switched off, showing today's setting for each. Skip any step to leave that setting as it is; finishing or skipping the wizard means it is not shown again. You can change the update check later under Admin → System → General → Updates.

## Security

### Cross-site request forgery on the MCP routes (1.1.1 to 1.2.x), GHSA-3jmq-7vm4-cc7p

A web page on a sibling site could send MCP requests that the server accepted under a signed-in staff member's session. 1.3.0 refuses any MCP request whose Origin is not your `BASE_URL`, and binds each SSE session to the user and credential that opened it. Upgrade if you expose MCP. A GitHub security advisory is published after the final 1.3.0 release. Detail is in the two MCP sections below.

### API key delete is scoped to its owner (#450)

An API key could delete another administrator's key if it knew the id. That has been possible since 1.0.0 (1.0.0 to 1.2.0 are affected). It is revoke-only, needs an administrator's key and the other key's id, and is low severity; upgrading is advised. A GitHub security advisory, GHSA-c9h9-j35r-w33m, is published after the final 1.3.0 release.

Now an API key lists and revokes **only itself**: not its owner's other keys and not anyone else's (any other id answers `404`). An administrator signed in through the browser lists and revokes **every** key, so `GET /admin/api-keys` for a browser session now returns all keys instead of the caller's own, and each entry carries `owner_name` and `owner_email`. A script that used one key to list or revoke the others now needs a browser session.

### Require SAML: a right password no longer says it is right (S-19)

Under "Require SAML for staff and users", a staff member or requester who typed the right password used to get `403 saml_required`, and that answer was not counted. It told anyone who knew the address that the password was right, without limit. Now it is answered exactly as a wrong password: `401 invalid_credentials` with the same body, counted against the address's sign-in budget and tarpitted, and the server logs it at info with the account id. Scripts that matched `saml_required` from `POST /auth/local/login` must stop doing so. OIDC still redirects a refused sign-in with `saml_required`, and administrators are unaffected.

### A failed sign-in is logged, and a spent budget is audited (S-22)

Every failed password sign-in now writes one server log line, `local sign-in failed`, with the reason (`invalid_credentials`, or `locked` when the budget refused it), the account id when the address matched one and the client address. The limiter's key is not logged: it is a hash of the typed address and can be reversed with a dictionary. The typed address and password are never logged. The response is unchanged.

When a failure takes an account's sign-in count to the limit, the server writes one audit entry on that account: `action: "login_throttled"`, no actor, with `count` and `window_seconds`. It is written once per window, not once per refused guess, and never for an address with no account. Admin → Audit shows it. Nothing needs changing on upgrade, but a log pipeline that alerts on every line at info will now see these failures.

### Antivirus: a reply cut off mid-way is no longer read as clean

A clamd reply that ended before its NUL terminator, because the connection dropped or the upload was cancelled part-way, could be read by its text. A cut-off `stream: OK` was taken as clean, and a cut-off `FOUND` as infected. Such a reply is now *unavailable*, and the scan policy decides. Under `required` the upload is refused with `503` and can be retried. Under `permissive` it is accepted with a WARN, as any scan that could not finish is. A healthy scanner is unaffected: clamd always sends the terminator.

### MCP: Requests From Another Origin Are Refused (#460)

*Since the API hardening, the same check covers `/api/` as well and 403s name both origins: see *First: `BASE_URL` must be exactly the address people type* above.*

Every MCP route (`/mcp`, `/mcp/sse`, `/mcp/message` and anything else under `/mcp/`) now answers `403 origin_not_allowed` when the request carries an `Origin` header that is not your `BASE_URL`'s origin, before authentication is looked at. Requests with no `Origin` header, which is what SDKs, editors and `curl` send, are unaffected.

- A browser-based MCP client served from a different origin, or a reverse proxy that injects an `Origin` header, is now refused. Serve the client from `BASE_URL`'s origin or stop the proxy adding the header. A `BASE_URL` that is not the address people type refuses every browser write, sign-in included (see above).
- 1.1.1 to 1.2.x accepted these requests on the SSE routes. This closes a path by which a web page on a sibling site could act through a signed-in user's session cookie. Upgrade if you expose MCP over SSE.
- A `BASE_URL` with a non-ASCII host does not stop the server: passkeys are turned off (see the passkeys section under Breaking changes). Write it in punycode if you want them. Browser requests to the MCP routes that carry an `Origin` are refused (`403 origin_not_allowed`) while `BASE_URL` has a non-ASCII host, because no origin can be built from it; requests with no `Origin` header are unaffected.

### MCP: Request Body Cap and SSE Sessions Bound to Their Actor (#481, #495)

- **MCP request bodies are capped at 1 MiB** on `/mcp`, `/mcp/` and `/mcp/message`. Over the cap the server answers **413** (`request_too_large`). Before, there was no cap. A client sending a single tool call larger than 1 MiB (a reply body of over a million characters; ticket descriptions are already capped at 50,000 bytes) is now refused; nothing in normal use comes near it.
- **An SSE session now belongs to the user and credential that opened the stream.** A `POST /mcp/message` for a `sessionId` from a different user, a different API key of the same user, or a browser session where the stream was opened with a key (or the reverse), is refused with **403** and not processed. An unknown, missing or closed `sessionId` gets the same 403. Clients that open the stream and post with the same credential (every ordinary MCP client) are unaffected. A client that opens the stream with one credential and posts with another must use one.

### JWT Secret (`JWT_SECRET`)

`JWT_SECRET` is now **optional**:

- If **unset or under 32 bytes**: A random 32-byte key is generated once and stored in the database. All instances in the cluster read the same key from the database.
- If **32+ bytes**: The environment value is used as-is (the long value wins over the generated key).
- If it is **exactly one of the example secrets published in this repository** (for example `change-me-in-production-this-is-really-insecure`): it is discarded, a generated key is used, and the server logs one warning. Anyone can read the example, so it must never sign anything. (`SESSION_SECRET` is different: an example value there is still flagged in the admin panel, not discarded.)
- **Upgrade path**: If you set `JWT_SECRET` to a long value in `.env`, it remains in use and nothing changes. If you unset it or provide a short value, a new key is generated on first boot. **OAuth clients must fetch a new access token once** (sessions are unaffected; they use `SESSION_SECRET`).
- **Backup implications**: If the server generates its JWT signing key (`JWT_SECRET` unset, shorter than 32 bytes, or an example value), the key is stored in the database, so every backup contains it: protect backups accordingly. Restoring a backup onto another instance carries the key with it (tokens remain valid there).
- **Rotation**: To rotate the key, delete the row from `instance_secrets` and restart. All OAuth tokens issued with the old key become invalid.

### MFA verify on an unfinished single sign-on session answers 401, and the passkey clone log key changed (S-20, S-24)

`POST /api/v1/auth/local/mfa/verify` sent with a session that names no account (the kind `GET /api/v1/auth/oidc/login` writes for any visitor) now answers `401 unauthorized`, the same as no session. It used to answer `500 internal_error`. Nothing else about the route changes, and no attempt is spent on the refused request.

The warning logged when a passkey sign-in is refused because the key's counter did not advance now comes from the sign-in handler. The message and the level (WARN) are the same. The key that names the passkey is `passkey_id` where it was `credential`, and the line carries `user_id` and `stored`. If a log alert matches `credential=`, change it to `passkey_id=`.

### A TOTP code is accepted once (S-21)

A correct authenticator code is now accepted once per account. Migration 000077 adds `users.totp_last_step`, a nullable column with no default, so no rows are rewritten. It records the time step of the last code the account accepted. A code whose step is at or before that one is refused with `401 invalid_mfa_code` and the message "That code has already been used. Wait for your authenticator app to show a new code, then enter it." The refusal spends an attempt, as a wrong code does. The browser behaves as before; only the message differs.

What you will notice: a code used once cannot be used again within its 30-second window, so signing in on two browsers at the same moment, or confirming an enrolment and then signing in with the same code, asks for the next code. Reset MFA clears the recorded step. The down migration drops the column, after which a code accepted just before the rollback can be used once more inside its window.

## New features

### Import Users From a CSV File (#876)

Administrators can create accounts from a CSV file. Each account either chooses its first password through **Forgot password**, signs in only through single sign-on, or (**generate**, which needs email on and Require SAML off) is emailed a temporary password that must be changed at the first sign-in and stops working after 14 days. After that a correct temporary password is answered with `403 password_reset_required` and, where email is on, a reset link; `unlock` on the server console gets an administrator back in. Account mail that cannot be sent because email is off is kept as failed mail, to be sent again.

### Change a Ticket's Requester (#857)

Staff and administrators can now change who a ticket is for, from the Requester line on the ticket page or by `PUT /api/v1/tickets/{id}/requester`. The change works in any status and mails nobody unless the dialog's **Notify the new requester** box is ticked (#1124): then only the new requester is mailed the tracking number and a link, and only while email is on (and, for a guest, while guest submission is on). It is audited as `requester_changed`, with `notified` saying whether a mail was queued. A requester may not make it. Nothing about existing tickets changes until someone makes a change. When one does, a guest's link for the old address stops working at once, and otherwise the new requester is told only by a public reply sent with Notify customer on. The API body is in the OpenAPI reference.

### Staff and Administrators Can File a Ticket for a Requester (#444)

`POST /api/v1/tickets` takes `reporter_user_id` (an existing account) or `reporter_email` (a typed address), **staff and administrators only**, at most one. The New ticket page shows them a **Requester** choice: Me (the default), Another user (search) or Email address. Requesters see no such control, and a requester who sends either field is refused with `403 forbidden`.

- **A typed address sends the guest link to that address.** Unless the address belongs to an account (then the ticket is filed for that account), it is filed exactly like a guest ticket: the person is emailed the link to read and reply, as for a ticket they submitted themselves. While email is on it is refused with `400` while guest submission is off, because the link would not open. While email is off no link is mailed, so guest submission does not matter: staff can file for an address with no account, and the `201` carries the warning `no_link_sent` (#858). The refusal while email is on is now `guest_submission_required`, and its message names `guest_submission_enabled`. As on the guest form, a **name (`guest_name`) is required with every `reporter_email`** (`400` without one), whether or not the address has an account, so a refusal says nothing about the address; it is ignored for an account. A phone number is optional.
- **A staff follow-up of a ticket with a guest address takes the same unit.** It mails that address a new link, so it counts against the 40 an hour (shared with `reporter_email`); the 41st is `429 rate_limited` and nothing is filed. The refused attempt still counts, so a script that keeps retrying stays refused until the window opens again. A follow-up of an account's ticket is not counted. A script that follows up many guest tickets an hour needs the budget in mind.
- **A staff member can use `reporter_email` 40 times an hour**, then `429 rate_limited` (with `Retry-After`) and nothing is filed. It bounds how fast anyone can learn which addresses have accounts, and how many strangers get mail. Every `reporter_email` that passes validation counts, account or not, and the refusal for guest submission being off (email on) counts too; a request refused by validation (subject, category, type, item, address form, missing name) does not, and a unit, once taken, is never given back (a create that then fails costs it). Picking a user by `reporter_user_id` does not count. It is per staff member (an API key or OAuth client counts against the user it acts as), counted in the database, so a restart does not clear it and every replica of a multi-instance deployment shares it (see *Rate Limits Are Kept in the Database*). Not configurable.
- **An existing user who is filed for is emailed.** Someone picked from the list, or a typed address that matches an account, gets the ordinary "We have received your ticket" email with a link to the ticket, through the notification outbox. A member of staff filing their own ticket is not emailed, as before.
- The member of staff is the actor in the ticket's history and audit entry; the requester is its reporter or guest. **MCP `create_ticket` with `reporter_user_id` now does the same**: it used to record the reporter as the actor of a ticket the caller filed for them. It also emails an account filed for this way, as REST does. Creating your own ticket over MCP is unchanged.
- **Staff see a Requester line** on the ticket page (the account's name and email, or the guest's), on every ticket. `GET /api/v1/tickets/{id}` carries it as `requester` for staff and administrators only; requesters do not receive it.
- New `GET /api/v1/users/lookup?q=` feeds the picker: staff and administrators **in a signed-in session only** (an API key gets `403 session_required`, and an OAuth client `403 session_required` or `403 forbidden` by its service user's role; see Breaking changes), at most ten results (`id`, `display_name`, `email`), `400` for a query under two characters. Disabled accounts are not offered (MCP `create_ticket` still accepts one by id).
- No migration. Existing callers that send neither field behave exactly as before.

- **MCP `create_ticket` takes `reporter_email` too** (with `guest_name`, required, and `guest_phone`), by the same code as REST: an account if the address has one, otherwise a guest ticket, with the same 40-an-hour budget (one budget per staff member across REST and MCP), the same mail and the same actor. `reporter_user_id` still works.

What to check: an API key that files tickets does not need `users:read` to use `reporter_user_id` or `reporter_email`, and cannot use the lookup at all.

### Safe retries: `Idempotency-Key` on ticket create and reply (new)

`POST /api/v1/tickets` and `POST /api/v1/tickets/{id}/replies` accept an optional `Idempotency-Key` header, and MCP's `create_ticket` and `add_reply` an optional `idempotency_key` argument. Send a new random value (a UUID) with each new ticket or reply, and the same value when you retry it. A retry within 24 hours returns what the first request made, with `Idempotent-Replayed: true` (MCP: `"replayed": true`), and files, mails and announces nothing. The same key with a different body is `422 idempotency_key_reused`; a malformed key (empty, over 128 characters, not visible ASCII, or sent twice) is `400 invalid_idempotency_key`. This is the safe answer to `500 outcome_unknown`: after it, send the same request with the same key and you get what was saved, or it is saved once.

- A key belongs to the account the request acts as and to the route or tool, so a browser session, an API key and an OAuth client of one account share it, and REST and MCP do not.
- Requests without the header are unchanged. The guest form and the guest link take no key.
- **After `outcome_unknown`, check the ticket.** What the key protects is the ticket or the reply. A ticket's custom field values are written just after the ticket is saved, so if the first request was saved but never got that far (the commit's outcome was unknown, or the connection or the server was lost in between), the retry returns that ticket with `201` and does not add them: not even a required custom field value. The answer does not say so (it carries no custom field members), so open the ticket and enter what is missing. A create that was answered `500` naming its tracking number because its custom field values failed to save is the same case.
- **Copies on a create (REST).** A create that carries copy recipients (`cc`) is refused while copy recipients are off before its key is read, as any such request is. A retry sent after the switch was turned off therefore gets that refusal and not the ticket; the ticket exists. MCP does not read the switch ahead of the key and replays.
- **Replaying a reply.** The retry of a reply the caller may no longer read (an internal note, for someone who is no longer staff) or that has gone is `404 not_found`, as a create replay is for a ticket the caller can no longer open.
- A replay counts against the account's write budget like any write, and spends no on-behalf or copy unit. The web app sends a key on the new-ticket form and the reply box, so a double click or a retry after "We could not confirm this was saved" does not file twice; the guest form and the guest link page send none.
- Migration 000087 adds the `idempotency_keys` table; keys older than 24 hours are removed hourly.

### Tickets Record How They Arrived (#130)

Staff and administrators see a small "via web", "via API", "via MCP", "via guest form" or "via phone" next to the opened date on the ticket page, and `source_channel` on the ticket object in REST and MCP `get_ticket`. Requesters and guests never receive it. When a member of staff files for someone else on the New ticket page they get **How did this reach you?**: Web (the default) or Phone call. Staff and administrators can filter the ticket list by channel, on the ticket list page, with `source_channel` on `GET /api/v1/tickets` and on MCP `list_tickets`; a filter is meaningful only from the upgrade date. Existing tickets read `web`: see *Existing Tickets Are Marked `web`* under Breaking changes.

### Markdown in Ticket Text (#443)

Descriptions, replies and internal notes can now be written in Markdown. **Text written before 1.3.0 stays plain text.** 1.2 promised Markdown but never rendered it, so nothing already in the database is reinterpreted: every existing description and reply is marked `plain` (migration 000055) and is shown exactly as before. A reader can choose **Show formatted** on any plain post to see it through the new renderer. That changes only what that reader sees; nothing is stored and the default stays plain.

- **Who writes which format.** The web app's editor writes Markdown. **REST is unchanged unless it opts in:** `POST /tickets`, `/tickets/{id}/replies`, `/guest/tickets` and `/guest/replies` take an optional `format` (`plain` or `markdown`) and default to `plain`. **MCP `create_ticket` and `add_reply` default to `markdown`**, and their tool descriptions tell the agent to escape characters it means literally; pass `format: "plain"` to keep plain text. Any other value (`""`, `"Markdown"`, `"html"`, a number) is `400 invalid_format` on REST and a tool error on MCP, and nothing is written.
- **Reading.** `description_format` is on every ticket object and `body_format` on every reply, for staff, requesters and guests alike. A follow-up copies its original's format.
- **What is rendered.** CommonMark plus GitHub tables, strike-through and bare-URL links. No images (shown as the link "[image: alt]" and never loaded), no raw HTML (shown as text), headings all one small size, links http, https and mailto only. Code in a fenced block is highlighted for 13 languages. Markdown post readers get a **Plain text** button to see the source.
- **Webhooks, email and chat are unchanged.** A webhook payload carries the Markdown source as text; chat targets escape it as before; email carries no ticket text.
- **Migration 000055** adds `tickets.description_format` and `ticket_replies.body_format` (`plain` or `markdown`, no default afterwards). It does not rewrite the tables, but **stop every old (1.2 or earlier) instance before the migration runs**: the migration removes the column default, so an instance still running the old version fails every ticket create and reply. There is no rolling upgrade across this version.

- **Formatting has a three-second limit per post.** A post is formatted in a background worker that is stopped if it takes longer than three seconds, and the post is then shown as written with the note "too complex to format". The limit is wall-clock and was one second in earlier 1.3.0 betas: the slowest text the length limit admits (50,000 characters of hard breaks) takes about 0.6 s on a laptop, so a busy machine or an old phone could overrun one second and have an ordinary post called too complex. Nothing is stored and there is no setting; the page never waits for the worker (the post is readable as written meanwhile), so the only cost of the longer limit is how long a runaway parse keeps one core busy before it is stopped.
- **Long plain-text posts are drawn only when they scroll near the screen.** Plain posts over 5,000 characters are laid out lazily (CSS `content-visibility: auto`), so a ticket with hundreds of very long replies opens several times faster in Chrome and Edge, and a little faster in Safari. A post that has not been drawn yet has an estimated height: within about 7 percent for English and Chinese text, but only roughly right for text that is mostly emoji, very wide letters ("WWWW") or very narrow ones ("iiii"). Where the estimate is off, the scroll bar can shift as you read, and Safari may move the page when you scroll back up through posts it has not drawn: up to about one screen for English text in our tests (a monospace font was the worst, at 1.2 screens), and up to 40 pixels for Chinese. Chrome and Edge keep your place. Nothing is changed in what is stored or copied.

What to check: an integration that already sends Markdown-looking text over REST keeps getting plain text unless it adds `"format": "markdown"`. An MCP agent that sent text with `*`, `#` or `_` meant literally will now have it formatted; tell it to escape them or pass `format: "plain"`.

### Replies Are Limited to 50,000 Bytes (#443)

A reply or internal note over **50,000 bytes of text** (not characters: letters outside basic English and emoji take 2 to 4 bytes each) is now refused with `400 body_too_long`, and nothing is written. It is the limit a ticket description has always had. It applies to `POST /tickets/{id}/replies`, `POST /guest/replies` and MCP `add_reply`. Before 1.3.0 a reply had no cap other than the 1 MiB request size, and a megabyte of text slowed every page that showed it.

- **Text already stored is untouched.** A longer post written before the upgrade is shown collapsed (its first 5,000 characters, a note, and a **Show full text** button). The button shows all of it, exactly as stored.
- **Scripts and integrations** that post long logs as replies will start getting 400. Split them, or attach them as a file.
- The web forms count in the same bytes, show a counter near the limit, and will not send more.

What to check: any script that pastes command output, a log or a stack trace into a reply.

### `unlock <email>` on the Server Console (#497)

`docker compose exec app /app/server unlock <email>` is the way back for a locked-out account, and it works when the web path cannot: a lost authenticator or passkey, a disabled account (the sole administrator included), a spent MFA lockout, or a federated administrator with no usable password. In one transaction it clears every second factor, re-enables the account, clears the MFA lockout, sets a new random password and prints it once, and ends all sessions. The password must be changed at the next sign-in. For an administrator it also takes administrators off the list of roles that need a passkey, and says so.

- New migration `000045_must_change_password` adds `users.must_change_password` (default false). Nothing changes for existing accounts.
- `POST /api/v1/auth/local/login` gains `password_change_required` and `User` gains `must_change_password`. A session in that state is answered `403 password_change_required` everywhere except `PATCH /api/v1/me/password`.
- `reset-factors` is unchanged.

### Staff Can Create Their Own API Keys (#450)

API keys can now be made by staff, issued by an administrator on a staff member's behalf, and every new key has a maximum lifetime. **Two new settings**, both under Admin → System → Authentication → API and both session only (an API key or OAuth client cannot change them) and **both ask for a proof of identity from the last 15 minutes** (see *Confirm it's you* in the API hardening section above):

| Setting | Key | Default | Values |
|---|---|---|---|
| Staff may create their own API keys | `staff_can_create_api_keys` | off | true / false |
| Longest an API key may live | `api_key_max_lifetime_years` | 2 | integer 1 to 5 (years), or `-1` for Never; the settings page shows a slider with those six stops and a red warning above 2 |

- **Who:** administrators always. Staff only while the first setting is on. Requesters never own keys: they cannot create one, and an administrator cannot issue one for them (400 `requester_cannot_own_key`). Since the API hardening above, a requester can still **list and revoke** a key left on their account (`GET /me/api-keys`, `DELETE /me/api-keys/{id}`), and the upgrade deletes the keys requesters already hold. There is no per-user permission.
- **Turning staff creation off** only stops new keys. Keys that already exist keep working, and staff can still list and revoke their own.
- **Where:** Account → API keys (list, create with an expiry, revoke), and `GET/POST /api/v1/me/api-keys`, `GET /api/v1/me/api-keys/scopes`, `DELETE /api/v1/me/api-keys/{id}`. Session only: an API key or OAuth client gets 403 `session_required` on all four of these routes, whatever scopes it holds, so a key cannot create more keys.
- **Issuing on behalf:** `POST /api/v1/admin/api-keys` takes an optional `user_id`, from a signed-in administrator only. They can issue for a staff member or for themselves. Not for another administrator (400 `cannot_issue_for_administrator`), a requester, or a service account (400 `service_account_cannot_own_key`). Responses now include `user_id` and `created_by`.
- **Changing someone's role no longer keeps all their keys (changed by the API hardening above).** Demoting deletes the keys the new role could not hold, and disabling or deleting the account deletes all of them; re-enabling brings none back. A promotion deletes nothing of a key whose scopes are in the vocabulary. An account holds at most 25 keys and a name is 1 to 100 characters (see *Keys follow their owner*).
- **A key's scopes never exceed its owner's role.** Staff keys can carry `tickets:read|write`, `groups:read` and `requester_search:read` (`audit:read` is administrators only, and `users:read` is no longer offered: its one staff route, the requester lookup, is session-only); an administrator's any scope. Anything else is 400 `invalid_scope`, on both routes. `GET /api/v1/admin/scopes?role=staff` lists what a staff key may carry.
- **Marked for rotation:** both key lists carry `beyond_limit`. A key with no expiry, or one beyond the current limit (for example after the limit is lowered), is shown as "No expiry (longer than the current limit)" so it can be rotated.
- **Password reset can revoke keys:** `POST /api/v1/admin/users/{id}/password` takes `revoke_api_keys` (default false); the admin form has "Also revoke this person's API keys", unticked. It deletes every key the account owns in the reset's own transaction and audits the count (no entry when it held none): if the keys cannot be revoked nothing changes and the answer is 500 `internal_error` (a Beta answered 500 `keys_not_revoked` after a committed reset; that answer no longer exists). A person's own password change, a password reset by email ("Forgot password", #451), `server unlock` and `server reset-factors` never touch keys.
- **Audit:** every key issued or revoked, own or on someone's behalf, writes `api_key_issued` / `api_key_revoked` (entity type `api_key`) to the admin audit log; a revoke-on-reset writes `api_keys_revoked` on the account with the number of keys.
- **Lists and settings API:** `GET /api/v1/admin/api-keys` entries gain `created_by` and `beyond_limit`. `GET /me` gains `can_create_api_keys` and `api_key_max_lifetime_years`.
- **Existing keys:** an administrator's existing keys keep acting as administrator, unchanged.
- **The key list's "last used" column now fills in.** `last_used_at` (shown in Account → API keys, Admin → API keys and the API) was never written, so it was always empty. A key now records its use, at most once per five minutes. Keys show a value after their next request; nothing is backfilled.

### Administrators Can Set the Largest Upload (#673)

Until now the largest file anyone could attach was 25 MB, fixed in the code. It is now a setting, `attachment_max_mb`, and the guest size slider stops at it. **Nothing changes on upgrade**: an install that never sets it keeps the 25 MB limit it has today.

- **Default and bounds:** 25 by default, an integer from 1 to 100 (megabytes). Anything else, including null, a string and a fraction, is refused with `400 bad_request`, and nothing is stored.
- **Where:** Admin → System → File Attachments, the *File size* section, under the label *Largest file anyone may attach*. It applies to every upload: staff, requesters and guests.
- **Session only:** an API key sending it is refused (an administrator's key with `403 insufficient_scope`, since no key can be issued `settings:write`; `403 session_required` only for a key stored with that legacy scope; a staff member's key with `403 forbidden`) and an OAuth client with `403 forbidden`, as for `attachment_allowed_types`. Since the API hardening above, `attachment_allowed_types` and the other three upload-safety settings (`attachment_scan_policy`, `attachment_infected_handling`, `attachment_mismatch_handling`) and `attachment_scan_address` also ask a session for a proof of identity from the last 15 minutes (`403 reauth_required`).
- **Guests:** `guest_attachment_max_mb` can never be above it, so saving a guest value above the limit is refused with `400`. Lowering the limit below a guest value already stored is accepted; the guest is held to the new limit until one of the two settings changes.
- **Clients:** `GET /api/v1/me` carries `attachment_max_bytes`, the limit in bytes, for every signed-in person, so a client can refuse an oversize file before sending it. The login response does not carry it. A guest reads the effective limit from `GET /api/v1/site`, as `guest_attachment_max_bytes`.
- **Virus scanner:** the shipped `clamav/clamav:stable` image accepts up to 100 MB as it stands (`StreamMaxLength` and `MaxFileSize` are 100M, `MaxScanSize` 400M), so no clamd change is needed. A clamd older than 0.105 (25M limits), or one with `StreamMaxLength` or `MaxFileSize` lowered, needs both of those at least the new limit. Two cases go wrong, and they differ. A file over `StreamMaxLength` is not scanned: the upload is `503` under `required` scanning and stored unscanned under `permissive`. A file over a lowered `MaxFileSize` that still fits `StreamMaxLength` is skipped and answered clean, so it is stored as clean under either policy; set `AlertExceedsMax yes` and clamd reports it as found, and the upload is refused.
- **Reverse proxy:** a proxy in front of the app must allow a request body of the limit plus 1 MB of multipart framing (`client_max_body_size` in nginx), and a read timeout of at least the upload transfer deadline: five minutes up to 25 MB, 20 minutes at 100 MB.
- **Memory:** each upload holds about the limit in memory while it is checked and stored, plus a second copy while the wrapped file is built. Parts above 25 MB spill to a temporary file while they arrive. At 100 MB, budget about twice the limit for each upload in progress at once.

### Archive and Restore Buttons on Admin → Categories (#446)

Archiving was possible only through the API (`PATCH` with `active`). Each category, type and item row now has an Archive button, and an archived row has Restore. Archive asks first: the entry can no longer be chosen for new tickets, and tickets already filed under it keep it. Archived rows stay in the tree, greyed and labelled "Archived". Archiving does not cascade to the rows beneath. When deleting an entry is refused because tickets use it, the message now points to Archive.

### Descriptions on Categories, Types and Items

Each category, type and item can have an optional **Description**: a line or two of guidance that says what belongs under it. The most specific one of the choices made shows beneath the Category / Type / Item selectors on the **New ticket** page (including when staff file for someone else), on the public **guest form** (`/submit`, where only the category is chosen unless you turn on *Show Types to guests*, below) and in the **Classification** card's Edit mode on a ticket. It updates as the person changes any selector: the item's text if the item has one, otherwise the type's, otherwise the category's, and nothing at all when none of them has one.

**Nothing changes until you write one.** Every existing entry starts with no description, and the form looks exactly as before. Migration `000069` adds the column; its down migration drops it.

- **Where to set it:** **Admin → Categories**. Create forms have a Description box, and an expanded category, type or item has one with its own Save. Plain text, at most **500 characters** (characters, not bytes), line breaks kept. It is never shown as HTML or Markdown: `<b>x</b>` appears as those characters. Leading and trailing white space is not counted or stored. A longer text is refused with `400`; saving an empty box clears it.
- **Descriptions are public to whoever can list the level.** While guest submission is on, `GET /api/v1/categories` answers without a sign-in and carries the description of every active category. A guest reads the type and item lists, and so their descriptions, only while *Show Types to guests* and *Show Items to guests* are on, and a registered requester reads item descriptions only while *Show Items to registered users* is on (off on a new installation, on after an upgrade from 1.2; see *Which Levels of the Tree Registered Users and Guests See*, below). Any signed-in user can read the categories and types whether or not guest submission is on. Archived entries are served to staff and administrators only. Do not put anything in a description you would not put on a public web page.
- **Archived parents now hide their children from non-staff.** `GET /categories/{id}/types` and `.../items` used to return the still-active types of an archived category (and items of an archived type) to a guest or a requester who knew the id, because archiving does not cascade. They now return an empty list; staff and administrators still see everything. This is a small correction to an existing route, found while adding descriptions. One visible effect: a requester's view of a ticket whose category (or type) was archived later no longer shows its type and item names (the category already showed a dash), and the filter chips of a requester who filters by an archived category lose their type and item names the same way (`useFilterLookups`). Staff, administrators and the reclassify card are unchanged. A failure to look the parent up is a `500`, never an unfiltered list.
- **API (additive):** a `description` string (empty when none) on every category, type and item the API returns: `/admin/categories` and its `types` and `items`, the catalogue the forms read (`/categories`, `/categories/{id}/types`, `.../items`) and the MCP `list_categories` tree. `POST` and `PATCH` on the admin routes accept an optional `description`; on `PATCH` an absent key leaves it unchanged. A client that ignores unknown keys needs no change. Tickets and webhook or event payloads are unchanged: they carry ids, not descriptions.
- **Archiving and deleting** work as before; an archived entry keeps its description. Creating or editing a category, type or item is not written to the audit log, and a description edit is not either.

### Which Levels of the Tree Registered Users and Guests See (#711)

Three new switches decide what someone who is not staff sees of the Category > Type > Item tree, **everywhere**: the forms, the API, MCP and the tickets a requester reads back. **Off on a new installation, on after an upgrade from 1.2 (migration 000082), so an upgraded install serves what 1.2 served.** What you will notice: requesters get an **Item** selector on New ticket under a Type that has items, and their Item is applied. With guest submission on, the guest form shows Type and Item. Turn a switch off to hide that level everywhere (forms, API, MCP, a requester's tickets). Where guest submission is on, every active type and item name is readable on `/submit` without signing in, as 1.2's API already allowed.

- **A level that is off is hidden from whoever is not staff.** With *Show Items to registered users* off, a requester does not receive the **Item**: `item_id` is left out of their tickets (single, list, dashboard and the answer to creating or following up), `GET /categories/{id}/types/{typeId}/items` answers an empty list, a filter on `item_id` is refused with `403`, and MCP `list_categories` and the ticket tools follow suit. With the guest switches off, `GET /categories/{id}/types` and `.../items` answer an empty list to someone who is not signed in. Staff still set the Item and everyone with staff access still sees it. The Type is not a switch for registered users: they always see it.
- **Show Items to registered users** (`users_show_items`, **Admin → System → General → Tickets**). Registered requesters then get an **Item** selector under Type on **New ticket**, the Item on their tickets, and may filter on it.
- **Show Types to guests** (`guests_show_types`) and **Show Items to guests** (`guests_show_items`), **Admin → System → Guest Access → Submissions**, under *Guests may attach files*. The guest form (`/submit`) then shows Category, then Type, then Item. Both need guest submission on, and Items needs Types (the toggle is unavailable otherwise; the server ignores a stored combination that breaks this). The fields a guest is offered stay the category's own. Turning either on makes the names and descriptions of every active type, or item, public to anyone who can open the form.
- **One rule for every surface.** What a caller sees is decided in one place and every surface asks it: the REST catalogue (an unseen level is `200 []`, like a category with no children), a requester's tickets, filters, custom-field resolution, MCP, creating a ticket and the forms. An API key, an OAuth client or any other machine credential sees what its owner's session sees.
- **Creating a ticket** uses a level only if the caller may see it; otherwise `type_id` or `item_id` is ignored, as before. When used, the chain is checked before a tracking number is spent (`400`: the item belongs to the type and the type to the category, nothing archived).
- **Follow-ups keep what was chosen.** A requester's follow-up of a closed ticket keeps the Type and, while Items is visible to them, the Item; a guest's keeps the Type while guests are shown types (and the Item while shown items) and goes to the same queue. A level archived since is not refused: the follow-up keeps the deepest level still active, silently. Otherwise they are filed as before.
- **Guests and registered users are separate settings.** Show Items to guests on with Show Items to registered users off means a registered user can sign out and read the item list. This is deliberate.
- **Session only.** All three settings need a signed-in administrator; an administrator's API key sending one gets `403 insufficient_scope` (`403 session_required` only for a key stored with the legacy `settings:write` scope), a staff member's key and an OAuth client `403 forbidden` (every setting is session only since the API hardening above).
- **API (additive):** `GET /api/v1/site` gains `guests_show_types` and `guests_show_items` (always present; the effective values), and `GET /api/v1/me` gains `can_choose_item`. Webhook payloads and Slack or Teams messages are staff-facing and unchanged, and no email to a requester or guest names a type or item.

### Site icon and home screen (#708)

Under **Admin → System → Branding** an administrator can upload one square image (PNG, JPG or GIF, at least 512 × 512 px, at most 5 MB) as the **site icon**, and give the site a shorter **home screen name**. The server makes the browser-tab icons, the iPhone icon and the Android and desktop icons from the one image.

**Nothing visible changes until an administrator uploads an icon.** Without one, the browser tab keeps the built-in icon, and the home screen name is the site name.

- **The head of the page is now written by the server.** The title, the icon links and the theme colour are filled in on every load of the app, so the tab title is the site name before any script runs (1.2 showed "Go Help Desk" until the page had loaded). `/index.html` now answers `200` with the page; it used to redirect to `/`. A reverse proxy or monitor that treated that redirect as a signal needs no change unless it checks for it.
- **Browsers may offer "Install".** The page now links a web app manifest (`/api/v1/branding/manifest.webmanifest`, public like `/api/v1/site`). Chrome and Edge may therefore offer to install the help desk as an app, on every instance, with or without an icon. It changes nothing until someone installs it. The installed app's name is the site name, or the home screen name if one is set.
- **The colour is also the theme colour.** The one **Home screen background** colour fills the transparent parts of the home screen icons, and it is also the browser's theme colour: mobile browser toolbars and an installed app's title bar take it. A dark icon on a white background gives a white title bar. There is no separate theme colour.
- **Installed icons do not update on iPhone.** An icon already added to an iPhone home screen keeps the old picture for good; on Android it updates later, on the phone's own schedule. Changing or removing the icon changes the browser tab and every home screen added afterwards.
- **Where it is stored.** Unlike the logo, which is a file on the attachments volume, the icon is kept in the database (the master image, the generated files and the colour), so `pg_dump` and a restore carry it and every replica serves the same files. The home screen name is a setting (`site_short_name`, at most 30 characters, empty means the site name) and is in the settings table like the others.
- **Migration 000070** creates the tables `site_icon` and `site_icon_files`. They start empty, no existing table changes, and it is safe to apply on a running instance.
- **API (additive).** `GET`, `POST`, `PATCH` and `DELETE /api/v1/admin/settings/icon` (administrators; `GET` also answers an API key that holds `settings:read`, while `POST`, `PATCH` and `DELETE` are **in a signed-in session only**: an administrator's API key gets `403 insufficient_scope` (the route's scope is `settings:write`, which no key can be issued; a key stored with that legacy scope gets `403 session_required`; a staff member's key gets `403 forbidden`); an OAuth client gets `403 forbidden` on all four, as for the logo, since the API hardening above) and the public `GET /api/v1/branding/icons/{file}`. Changes to the icon are written to the audit log as `site_icon_uploaded`, `site_icon_background_changed` and `site_icon_removed`. `GET /api/v1/site` is unchanged.

### Administrators Can Edit the Wording of the Emails (#158)

Under **Admin → System → Email → Templates** an administrator edits the subject and body of all 30 emails, and a shared header and footer that go around every one. Each email, and the header and footer, can also have an optional HTML part; with none, the email is plain text exactly as before. With nothing edited, every email is byte for byte what it was before the editor existed.

- **Still no ticket content.** A template may hold only words, `{{.Name}}` for a value the template has, and `{{if .Name}}...{{else}}...{{end}}`. The ticket emails can print the tracking number and the ticket link, the six SLA alert emails (#670) also a status phrase (`SLAStatus`, one of eight fixed phrases such as "Response breached; resolution at risk", never text anyone typed), the verification and reset emails their link, the header and footer the help desk's name. Anything else is refused with its line and column. Each mail must print its link outside any `if`, because a guest's link is replaced each time.
- **Limits:** body 8 KiB, subject 200 bytes on one line.
- **An edit that stops working fails the mail.** If a later upgrade makes a saved edit invalid, the mail that uses it fails at once with no retries; it is not replaced by the shipped text. Administrators see a red notice per template with **Revert to default** and **Edit**, and the list is in `email.broken_templates` of `GET /api/v1/admin/security-warnings`. Mail that failed before the revert is not sent again by itself; an administrator can send it again under System, Email.
- **Session only.** The routes under `/api/v1/admin/email-templates` need an administrator in a browser session; an API key or OAuth client gets `403`. Saving a template (`PUT /admin/email-templates/{name}`) also asks for a proof of identity from the last 15 minutes (see the API hardening section above).
- **Test send** goes to the signed-in administrator's own address only, at most 5 every 10 minutes.
- **Migration 000057** creates the table `email_template_overrides`, one row per edited template. It adds no column to an existing table and is safe to apply on a running instance.
- **Migration 000058** adds the nullable column `email_template_overrides.html`. NULL means no HTML part, so no email changes until an administrator saves some HTML. It is safe to apply on a running instance.
- **HTML header or footer.** Once an administrator saves an HTML header or footer, every email gets an HTML part: a template with no HTML of its own has its text turned into paragraphs, with links made clickable, and is wrapped in the HTML header and footer. A header or footer that has only text is carried into the HTML part the same way. Changing the help desk's name is refused if it would make an email's HTML part longer than 100 KiB. With no HTML header, footer or body saved, every email stays a single plain-text part.

### Dashboard: Your Queue, Needs Attention, a 30-Day Trend and a Health Card (#675)

The dashboard gains four blocks. **Your queue** goes above the status cards. **Needs attention** and the **30-day trend** go below them, side by side on a wide screen and stacked on a narrow one, above **View all tickets**. The status cards, **View all tickets** and By Client are unchanged.

- **Your queue** is a row of numbers, each a link to the ticket list showing exactly those tickets. Staff and administrators see **Assigned to me**, **My groups** and **Awaiting my reply**, and, while SLA tracking is on, **Breached** and **At risk**. The SLA numbers count what is assigned to you, not the whole desk; the desk's breaches are in Needs attention. A requester sees one number, **Your tickets**, the tickets that are not Closed.
- **Needs attention** (staff and administrators) lists up to five open tickets, each once, under its first reason: **breached** and **at risk** (SLA tracking on), **unassigned** (the Available queue rule: administrators, and staff while Staff is ticked under Available) and **reopened** in the last seven days. Each row shows its reason and how long ago it was opened, or reopened. Breached and at-risk tickets are shown oldest first, and reopened ones most recently updated first.
- **The 30-day trend** (staff and administrators) is a chart of the tickets created and the tickets resolved each day for the last 30 days, today included, in your time zone, with each series' 30-day total. A ticket counts as resolved on the day it was resolved, or the day it was closed if it was never resolved; a ticket that was reopened no longer counts on its old day.
- **Every number and every row respects ticket scope.** Each count is the length of the ticket list it links to, and each row is a ticket that list would show you. With `ticket_scope_enforced` on, a staff member's numbers, rows and trend include only what their scope admits.
- **Awaiting my reply** is a new filter, `awaiting_reply`. It lists the tickets that are not Resolved or Closed and whose newest public message is from the requester's side (no reply yet, a guest's message, a copy recipient's, or a requester's or follower's), so they wait for the help desk. Internal notes do not count. It is `awaiting_reply=true` on `GET /api/v1/tickets` and `awaiting_reply` on MCP `list_tickets`, for staff and administrators only: a requester who sends it is refused, with `403` "awaiting_reply is not available to requesters". The ticket list offers it on Assigned to Me and My Group's Tickets.
- **The health card** (administrators only) sits at the top of the dashboard and lists up to four things that need attention, each with a link to where it is fixed: a newer release is available (release notes, in a new tab); SLA tracking is on but its alerts are off (Admin → System → Email → Notifications → SLA alerts); the passkey requirement is suspended because passkeys are unavailable (Admin → System → Authentication → Multi-factor authentication); and the attachment scanner is unreachable while scanning is on (Admin → System → File Attachments → Malware scanning). When there is nothing to report it is one line, "No problems to report."; if it cannot load, it says so, with **Retry**, and never says all is well. It has no Hide. It reads the banner's security-warnings query and the settings dump, so an administrator's dashboard makes one extra `GET /admin/settings`; it adds no endpoint, no setting and no migration.
- **Migration: one index.** The migration builds one index on the tickets table, for the trend. It changes no data and no setting. It is built inside the migration, not concurrently, so on a very large install it holds writes to the tickets table for the seconds it takes to build.

### Reports: KPIs for Resolution, First Response, SLA, Reopens, Backlog, Volume and Workload (#131)

A **Reports** item in the sidebar, between Tickets and Admin, shows how the desk is doing over a period. Staff and administrators see it; a requester has no Reports item and the endpoint answers them `403`. Every number is counted on the server, live, from the tickets already recorded. Nothing new is stored, and there is **no migration and no new setting**.

- **Staff numbers follow ticket scope.** Administrators count every ticket. Staff count the tickets they could open on the ticket list: with `ticket_scope_enforced` on, those reported by them, assigned to them or to one of their groups, or in a category or type their groups cover.
- **Each measure, in one line.** Volume compares tickets **created** in the period with tickets **resolved** in it. The other period measures count the tickets **finished** in the period: resolved, or closed without ever being resolved.
  - **Time to resolve**: from creation to finishing, less the time Pending, as a median and a 90th percentile. Time in Resolved before a reopen is included.
  - **First response**: the median time to the first response, as the SLA measured it, less the time Pending before it.
  - **SLA attainment**: the share of tracked tickets, those with a current SLA record when they finished (a ticket whose SLA was removed, by a priority change, a reclassification or a reopen, is left out), whose response and resolution targets were both met.
  - **Reopen rate**: the share of finished tickets that were reopened at least once.
  - **Backlog**: open tickets by age in whole days since creation, in four buckets: 0 to 2, 3 to 7, 8 to 30 and over 30.
  - **Workload**: open tickets by assignee and by group, with a row for tickets with no person and one for tickets with no group.
- **Time to resolve excludes Pending.** Time a ticket spends Pending is not counted, so a ticket held for a customer is not shown as slow.
- **First response and SLA attainment need SLA tracking.** A ticket is timed only while SLA tracking is on, so these figures cover only tickets timed while it was on. The page says so when tracking is off.
- **Reopens before 1.3.0 are not counted.** The reopen count was not kept before this release, so the reopen rate counts reopens from 1.3.0 on.
- **Comparison.** Each figure is set against the previous period of the same length, and that comparison is computed on the server.
- **CSV and images are made in the browser.** **Download CSV** writes the numbers on screen to a file, and **Download image** (on the whole board or on one card) makes a PNG of the page as the browser laid it out. A phone therefore gives a narrower image than a desktop, and the image is cut and wrapped where the screen does. Nothing is sent to the server for either download.

### Ticket List: Views in the Sidebar, a Search View and Who May Open Available (#444, #676)

The ticket list's queues are now views in the sidebar, under **Tickets**: **Assigned to Me**, **My Group's Tickets**, **Available** and **Search**. Search is the one view that covers every ticket you can see. Queue views narrow a search to their queue, as they did in 1.2.

- **API and MCP callers: every value 1.2 accepted means what it meant, with one exception.** The refusals are in the same words (`403` "only admins can use this scope" for `scope=unassigned` and `scope=all`), but a `scope` that is none of the six is now `400 unknown scope` instead of being read as `mine`. The additions are new and additive: `scope=assigned_to_me`, `scope=my_groups` and `scope=visible` on `GET /api/v1/tickets`, and the `held_by` filter (`nobody`, `me` or `others`). A 1.2 server answers an unknown `scope` as `mine` and ignores an unknown parameter; 1.3.0 refuses an unknown `scope` with `400 unknown scope` (see *One set of rules for the web, the API and MCP*). Available stays admin-only until an administrator ticks Staff.
- **MCP `list_tickets`** gains `scope` and `held_by`. An absent `scope` means every ticket you can see, as before, so an existing call returns the same tickets.
- **Administrators.** The Mine / Unassigned / All buttons are replaced by the sidebar views. Mine's tickets are split between Assigned to Me and My Group's Tickets, Unassigned is Available, and All is Search with an empty box.
- **Staff, `ticket_scope_enforced` off.** 1.2 opened on Mine, which was the tickets assigned to you or to one of your groups. The list now opens on **Assigned to Me**, and your groups' tickets are under **My Group's Tickets**. A search typed in a queue view stays in that queue, as in 1.2. **Search** is new: it finds every ticket you can see.
- **Staff, `ticket_scope_enforced` on.** 1.2 opened on everything your scope admits, including unassigned tickets in your categories. That list is now **Search** with an empty box. The queue views are narrower, and unassigned tickets are in **Available** only once **Staff** is ticked (see below). If your staff pick up new tickets themselves, tick **Staff** under Available.
- **Requesters: nothing changes.** Tickets still lists your own tickets, and a requester has no views.
- **Who may open Available: `available_queue_roles`.** A new setting, under **Admin → System → Privacy** as **Available queue**, lists the roles that may open the Available view. Administrators are always ticked, and **Staff** is the other box. Its field is `available_queue_roles` on `PATCH /api/v1/admin/settings`, a list of `admin` and `staff`. It is session-only, so an API key or OAuth client cannot change it. The default is **admins only**: the key is absent on every install, and an absent key means admins only. Nothing is migrated and no setting changes value on upgrade. The control's note about enforcement appears only while **Limit staff to their group scope** is on.
- **Bookmarks and links.** Old ticket-list addresses are translated once when opened. A link with `?scope=mine`, or with no scope, opens Assigned to Me. `?scope=unassigned` opens Available, and `?scope=all` opens Search. A link with search text or filters, and no view, opens Search with them. A view you may not use, for example Available for staff while Staff is not ticked, falls back to Assigned to Me without an error.
- **Who can see what is unchanged.** Administrators, and staff while `ticket_scope_enforced` is off, see every ticket. With it on, staff see only what their groups' scope admits, so a group-scoped staff member still cannot find another group's ticket, in Search or anywhere else.
- No migration and no new index: the new queues test the existing assignee columns.

### Ticket List Filters and Sort

- **Filters on the ticket list API.** `GET /api/v1/tickets` takes optional filters: `reporter_id`, `requester` (free text), `created_after`/`created_before`, `updated_after`/`updated_before`, `priority`, `category_id`, `type_id`, `item_id`, `assignee_user_id`, `assignee_group_id`, `status_id`, `include_closed`, `source_channel` and `sla` (`breached` or `at_risk`), plus `sort` and `order`. `priority`, `status_id` and `source_channel` are repeated keys (at most 20 values each). Filters combine with AND, and each one can only narrow what the caller could already see: a staff member under ticket scope enforcement never gets a ticket outside their scope by naming it. Requesters may filter their own tickets by status, priority, category, type, item and created date, and sort by number, subject, status, priority and created; the rest is `403`.
- **Every existing request returns the same tickets as before**, with these differences:
  - `reporter_id` is open to staff, limited to the tickets they can see. It was administrators only.
  - `reporter_id`, `requester` and `assignee_group_id` now combine with each other and with the other filters. Before, the first one present won and the rest were ignored (so `reporter_id` together with `assignee_group_id` dropped the group). They still ignore `scope`.
  - A search (`q`) on the default "mine" listing, for an administrator or for staff with scope enforcement off, is now ranked by relevance like every other search. It used to be newest first. The same tickets match.
- **New scope: `requester_search:read`.** The free-text `requester` filter from an API key or OAuth client needs it. No existing key has it, and `tickets:read` does not include it: the owner has to add it on purpose. For a staff or administrator credential without it the answer is `403 insufficient_scope`, "this credential does not carry the requester_search:read scope"; a requester's OAuth client gets `403 forbidden`, "requester is not available to requesters". A signed-in staff or administrator session needs no scope. Filtering by `reporter_id` does not need it either. Only keys owned by staff or administrators, and OAuth clients (whose service user is staff), can hold it.
- **`GET /api/v1/me` has `sla_enabled` for staff and administrators**, so a client can tell whether to offer the SLA filter. Requesters, and the public `GET /site`, do not get it. When a request asks for reply search, `GET /api/v1/tickets` can also send `X-Replies-Searched` and `X-Reply-Index` response headers; the body is still a plain array.
- **`sla` and `sort=sla` answer `400` while SLA tracking is off**, "SLA tracking is off", so an empty list is not read as "nothing is breached".
- **MCP `list_tickets` takes the same filters**, with the same checks and the same refusals. New arguments: `reporter_id`, `requester`, `created_after`, `created_before`, `updated_after`, `updated_before`, `type_id`, `item_id`, `assignee_group_id`, `status_ids`, `include_closed`, `source_channel`, `sla`, `sort` and `order`. Lists are JSON arrays. `status_id` (one) and `priority` (one string) still work exactly as before. Free-text `requester` from an API key or OAuth client needs `requester_search:read`, as over REST. What changes for an existing caller:
  - An argument of the wrong type (for example `status_id: 5`, `search_replies: "yes"`, or `limit: "100"`) is now refused with a message. Before, it was skipped: the call returned the tickets it would have narrowed, or used the default page size. This is the owner's decision.
  - A list argument with more than 20 values is refused ("too many status_ids values (max 20)").
  - A requester calling `list_tickets` with `assignee_user_id` is now refused ("assignee_user_id is not available to requesters"), the same as over REST. MCP did not run the requester check before, so that filter worked for them. A requester is refused every filter and sort REST refuses them.
  - The page size is unchanged (20, at most 100).
- **Migrations 000060 and 000061 add indexes only** (`tickets_updated_at_idx`, `tickets_guest_name_trgm_idx`, `tickets_guest_email_trgm_idx`, and `tickets_type_id_idx`, which keeps a staff member's ticket list fast when their group covers one type of a category). No data is changed. They are plain index builds inside the migration (writes to tickets wait while one runs): 000061 took about 6 s and the index is 2.3 MB at 1M tickets. Under *Rolling Back to 1.2.0*: the down migrations drop those four indexes and lose nothing.

### Quarantined Attachments: a Marker in the Ticket List and `list_attachments` Over MCP (#628)

- **Ticket list.** A ticket that holds a quarantined file shows a "Quarantined file" badge beside Priority. The ticket JSON gains `has_quarantined_attachment: true` for staff and administrators, only when true; requesters never receive it. No migration.
- **MCP.** New read tool `list_attachments` (`ticket_id`, a UUID or tracking number; needs `tickets:read`) returns each file's metadata, `virus_name`, `mismatch` and `quarantined`. It returns no file content and makes no reputation lookup. MCP had no attachment tool before.

### Forgot Password by Email (#451)

The sign-in page has a **Forgot password?** link when the server can send email. The person enters their address, is mailed a link, and chooses a new password.

- **Requires email.** With email off (no mail server in force, or the Send email switch off) the link is not shown, and the new endpoint answers `503 email_not_configured`. An administrator setting a password directly still works and is unchanged; it is the route when email is off.
- **Migration 000049** adds `password_reset_tokens`. Only a hash of each link is stored. It does not touch existing data and the down migration drops the table.
- **The link:** works **once**, for **30 minutes**, and a newer request replaces the older link. An account is mailed at most **once per five minutes**, however many requests arrive. A link also stops working if the account's email address changes after it was mailed.
- **Every session of that account is ended** when the password is changed, so anyone holding an old session is signed out.
- **The link does not sign anyone in.** After choosing a password the person goes back to the sign-in page and signs in with the new password **and their second factor**, if they have one.
- **Not for everyone:** nothing is mailed to a disabled or deleted account, to an account that has no password (an SSO account that signs in only through OIDC or SAML, or a local account created without one; "Forgot password" does not give either a password), or, when SAML limits password sign-in to administrators (`saml_enabled`), to anyone who is not an administrator. The page gives the same confirmation either way, so it does not reveal which addresses have accounts.
- **Audit:** each reset writes a `password_reset_by_email` entry for the account, with no actor, next to the existing `password_reset_by_admin`.
- **New endpoints** (public): `POST /api/v1/auth/forgot-password` (always `202`, `429` when asked too often, `503` without email) and `POST /api/v1/auth/reset-password` (`204`, `400` for a password outside 8 to 72 bytes, `422 token_invalid` for a link that does not work). `GET /api/v1/auth/providers` gains `password_reset`. See `docs/api/openapi.yaml`.
- **Rate limits:** both endpoints are counted per client address against `AUTH_RATE_LIMIT_PER_MINUTE`.
- **Link host:** built from `BASE_URL`, never from the request. Make sure it is the address people reach the help desk at.

### OAuth Clients Now Act Through a Service User

Every OAuth client now has a **service user**: an account made with the client, named after it, that the client acts as. Upgrading creates one for each existing client (migration `000041`), named after the client, with the staff role and no groups.

What changes:

- **Clients can now write.** A client holding `tickets:write` creates tickets and replies as its service user, and the audit trail shows the client's name. Before, those calls were refused with `403 user_identity_required`. Nothing else about the scopes changed; a client with only `tickets:read` is still refused.
- **Service users are listed on Admin → Users**, with `service_account: true` and `auth_type: "service"` in the API. They can be renamed (which renames the client too), set to staff or user (never admin), given groups, and disabled; the server refuses the rest on `PATCH /admin/users/{id}` with `409 service_account` (`email`, a `role` of `admin`, and `reset_mfa: true`; none of the request is applied). This is stricter than the first 1.3.0 betas, which accepted a change of address. **Disabling the user stops the client**; enabling it restores it. A service user cannot be deleted on its own: `DELETE /admin/users/{id}` answers `409 service_account` and says to delete the client instead. Deleting the client soft-deletes its user; tickets it wrote keep its name.
- **They never sign in.** No password, no MFA, no passkey, no SSO, no admin role. The database enforces it, and the API answers `409 service_account` to an attempt.
- **They are hidden from assignee pickers and round-robin, do not count as administrators, and are never mailed.** A ticket a client opens sends no requester email.
- **`POST /admin/oauth-clients` now refuses scopes a staff account cannot use. This breaks scripts that create clients with admin-only scopes.** The service user is staff, so a request carrying `audit:read`, `settings:read`/`write`, `users:read`/`write`, `categories:*`, `credentials:*` or any other scope outside what a staff-owned key may hold answers `400 invalid_scope` and creates nothing (the same refusal a staff key gets). Such a scope never opened anything for a client, because the role check refused the request first. The OAuth clients page now offers only the staff scopes. Clients that already exist are not changed and keep working as before; only creating a new one is checked.
- **`POST /admin/oauth-clients` returns `user_id`**; `GET /admin/oauth-clients` returns `user_id` and `groups` for each client.
- **With ticket scope enforcement off, clients behave as before.** Turning it on now tells you, on save, which clients have a service user in no group (they will see no tickets), and the server problems bar (`oauth_clients_without_groups`) keeps listing them until each has a group or is disabled. Add the groups before you turn enforcement on.
- `GET /me` for a client keeps its shape, and a client still cannot reach the password, MFA and passkey routes.

If you downgrade, the `down` migration deletes the service users. Tickets they wrote stay, with no author link.

### Staff Email About Tickets (#441)

Staff are now emailed about their tickets, which 1.2 never did. **On an upgraded install, staff email starts switched off for everyone. Turn it on under Admin → System → Email → Notifications when you're ready.** Migration `000052` stores all three administrator overrides as Off when it finds existing users; a fresh install is unchanged (all three switches on by default). Nothing is sent while email is off (no complete mail server in force, or the Send email switch off).

- **When:** a ticket is assigned to you, a ticket is assigned to a group you belong to, and a requester (an account holder or a guest) replies on a ticket assigned to you. A requester's reply on a group ticket that nobody personally holds goes to the group's members.
- **Not when:** you did it yourself, a colleague replies, or someone adds an internal note. A staff member who filed a ticket and replies on it counts as the requester. A reopen is mailed too: see *Reopening a Ticket (#464)* below.
- **Your choice:** three switches under **Your account → Email about tickets**: *Tickets assigned to me*, *Activity on tickets I'm assigned to or follow* and *My groups' tickets*. The middle switch was called *Activity on my tickets* before followers existed; it is the same setting (`email_notify_activity`) with a new label. A fourth, *SLA alerts*, covers SLA breach and at-risk mail (see *SLA Breach and At-Risk Alerts (#670)*); the three above do not apply to it.
- **Administrators can force a switch on or off for everyone** under **Admin → System → Email → Notifications** (`staff_email_assigned_override`, `staff_email_activity_override`, `staff_email_group_override`: `user`, `on` or `off`, `user` by default). On an upgraded install they start as **Off for everyone** (migration `000052`); an override an administrator had already stored is kept. Turn email on by setting them back to *Use each person's choice* or *On for everyone*. The fourth override, `staff_email_sla_override`, works the same way for SLA alerts (see *SLA Breach and At-Risk Alerts (#670)*).
- OAuth clients' service users are never emailed, even when they are members of a group.
- The emails carry only the ticket's tracking number and a link, like every other email from the help desk. (The SLA alert emails of #670 add one fixed status phrase, such as "Response at risk".)
- Database migration `000042` adds three columns to `users`. It is safe to apply on a running instance.

### Ticket Followers (#441)

Staff and administrators can now **follow a ticket** (a Follow button on the ticket page, or `PUT` and `DELETE /api/v1/tickets/{id}/follow`) and are emailed about its activity: a ticket they follow being assigned, and its requester replying. This is new behaviour, not a change to anything that existed.

- **Followers are emailed under the *Activity on tickets I'm assigned to or follow* switch**, and the administrator's override of it (`staff_email_activity_override`) applies to them. Nobody is emailed about their own change, and nobody is emailed twice for one event whatever mix of assignee, group member and follower they are.
- **People only.** An API key or an OAuth client cannot follow or unfollow. One that holds `tickets:write` (and, for a client, whose service user is staff) gets `403 session_required`; a key or a client without that scope gets `403 insufficient_scope`, and a client whose service user is a `user` and which holds `tickets:write` gets `403 forbidden`. Reading the list, `GET /api/v1/tickets/{id}/followers`, works for staff and administrators, and for a key with `tickets:read`.
- **Staff always see who follows a ticket.** There is no setting to hide the list.
- **Staff and administrators can add another staff member or administrator as a follower, and remove any follower (#695).** On the ticket page, use *Add follower* and the remove button beside a name; over the API, `PUT` and `DELETE /api/v1/tickets/{id}/followers/{userId}` (`204`, idempotent). Session only, like following: an API key or OAuth client that passes the `tickets:write` check gets `403 session_required` (`403 forbidden` for a client whose service user is a `user`), and a requester `403 forbidden`. The person added must be an active staff member or administrator (`422 follower_not_eligible` otherwise) who can see the ticket under ticket scope (`422 follower_cannot_view_ticket` otherwise). **The person added is not emailed**; they hear about later activity like any follower. The audit entry names who added or removed whom (`follower_user_id`), and the opt-in `ticket.followed` and `ticket.unfollowed` webhook events carry the adder as `ActorID` and the person as `user_id`, as they already did. No migration, no setting.
- **Following is audited** (`followed`, `unfollowed`). Administrators see those entries on the ticket's Activity feed and in the admin-wide audit view. **Staff do not see them on a ticket's Activity feed, until an administrator turns on the new setting `staff_can_view_follow_audit`** (Admin → System → Privacy → Audit log: *Staff can view follow history*; off by default, session only). Requesters never see them.
- A follower who can no longer see the ticket (ticket scope was turned on, or their groups changed) is skipped when the mail is sent, and **keeps following**, so they are mailed again if they can see it again.
- **Reassigning a ticket ends the old assignee's follow.** If you followed a ticket you were assigned, and it is then assigned to someone else or to nobody (or your account is deleted, for tickets that are still open), your follow is removed and recorded as `unfollowed` with whoever moved the ticket as the actor. Click Follow again to keep the mail. Moving a ticket between groups does not touch anyone's follow.
- **The assignee is not mailed as a follower, and neither are the members of the assigned group when the group itself is mailed.** The group is mailed for an assignment, and for a requester's reply on a ticket nobody holds. For those, their own switches ("Tickets assigned to me", the group switch) decide, and following changes nothing. If somebody in the group holds the ticket, the group is not mailed for a reply, so a member who follows it is mailed as a follower.
- Database migration `000046` adds the `ticket_followers` table. It is safe to apply on a running instance. Migrations `000043` to `000045` belong to other changes in the same release. Upgrading from 1.2 straight to the final 1.3.0 applies all of them in number order. A database that ran a 1.3.0 beta build containing `000046` before those were merged is a different case: the migration tool only moves forward from the version the database is at, so it would skip `000043` to `000045`. Do not run such a beta database on the final release without checking that those migrations were applied.

### Copy Recipients (CC): new in 1.3.0 (#696)

A ticket can now have **copy recipients** (CCs): other email addresses that hear what the requester hears, see what the requester sees, and may reply in the conversation. A copy may belong to an account or be an address only. Staff, administrators and the requester can add them; a copy cannot add more. Nothing here changes an existing ticket, but four existing answers do change, and an upgrade must be read with them in mind: (1) `POST /api/v1/guest/resend` answered `404` whenever guest submission was off; now it answers `404` only in the Off position, and in *Copy recipients only* it answers `202` and sends a copy its own link. (2) A reply's shape gains `copy_recipient` (null for a reply no copy wrote; `{self}` for a requester, `{email}` for staff), and a copy's link reads `side` and `from_you`. (3) The Closed lock on replies, follow-ups and attachments is decided by the requester side, so a copy on a Closed ticket is refused as a requester is, and a copy's reply on a Resolved ticket inside the reopen window reopens it.
- **Defaults.** On a fresh install copies are on when email is configured, and off on an upgrade from 1.2. A fresh install with email configured starts with the guest position **Copy recipients only** (setup writes `guest_cc_enabled` on and leaves guest submission off); an upgrade reads it as Off. The switch is `ticket_cc_enabled` (Admin → System → General → Tickets → Allow copy recipients on tickets). Its limits are `ticket_cc_max_per_ticket` (10, 1 to 25), `ticket_cc_adds_per_hour` (10, 1 to 50) and `ticket_cc_new_per_address_per_day` (3, 1 to 20), and `ticket_cc_guest_adds_per_day` (100, 4 to 1000, the copies the whole guest side may add in a day). All four limits are on the same settings page, under the switch. The post-upgrade wizard has a Copy recipients step, before *Guest file uploads*. Seven settings keys are new.
- **Uploads from copies are off by default, on every install.** A copy recipient can upload a file, through the copy's own link (the link in a copy's mail) or signed in to the ticket, only while **Allow file uploads from copy recipients** (`ticket_cc_attachments_enabled`, Admin → System → General → Tickets, shown when copy recipients are on) is on. The requester and staff are not copies and are not governed by the switch. It is off when absent, so an upgraded install and a fresh install both start with it off, and neither setup nor the migration writes a row for it. It is independent of **Guests may attach files** (`guest_attachments_enabled`), which still governs only the guest's own link and guest submissions: turning that on does not open uploads from copies. The size and the per-ticket and per-hour upload limits are enabled while either upload switch is on, and they also cover a copy's uploads through its link. The post-upgrade wizard's copy step says where this switch is; it does not set it. With the switch off a copy's upload is the generic `404 not_found`, the answer a bad link gets, through the link or signed in (signed in, a Closed ticket answers the same `404`, before the lifecycle is read), and the copy's link still reads and replies.
- **Guests.** Guests have a third position, **Copy recipients only** (`guest_cc_enabled`), beside *Guest submission* and *Off*. It opens copy links without the anonymous form, and it needs email: the switch is refused without it. The public form has no copy field, so an anonymous form cannot mail arbitrary addresses. In the **Off** position a requester cannot copy at all: adding a copy, or creating a ticket with copies, is refused `403` in the copy-recipients-off words, whatever the address, so a requester cannot learn whether an address has an account. In Off every copy is suspended: a copy reaches no ticket, signed in or by its link, and is mailed nothing; in *Copy recipients only* a copy does not reach a guest's ticket. Staff may add a copy in every position, but a copy added in Off does nothing until the position changes (the settings text says so). An upgraded install that has guest submission off reads as **Off** (copies did not exist before 1.3.0), so its requesters cannot add copies until the position is changed.
- **Who can add, and how.** Staff and administrators on any ticket they can see, and the requester on their own ticket, signed in or through the guest's own link. A copy cannot add copies. Adding is session-only: an API key or an OAuth client that holds `tickets:write` is refused with `403 session_required` (one without it gets `403 insufficient_scope` first), including `cc` on `POST /api/v1/tickets`. (A connection token is accepted on `/mcp` only and gets `401` on `/api`, as with no credential; MCP has no tool that adds a copy recipient.)
- **A staff member copied outside their scope** sees that one ticket as a copy sees it: the requester's view and no staff actions. **Internal notes depend on who added the copy.** If staff or an administrator added it, they can read every internal note on that ticket, while they are staff or an administrator; if the requester added it, they cannot. So `ticket_scope_enforced` does not keep a ticket's notes from a colleague somebody on staff copies in. A staff-only action on that ticket answers `403 forbidden`, the answer a requester gets on their own ticket. The share is audited.
- **Attachments are visible to every copy (documented, not changed).** Files have no internal flag, so a copy sees every file on the ticket, as the requester already does, including a file staff uploaded "for staff". If a file must stay away from copies, do not attach it to a ticket that has copies. An internal flag on files is a separate feature, not in 1.3.0.
- **Mail.** A copy is mailed what the requester is mailed for the same change, plus a notice when it is added (*You have been copied on a ticket*), and nothing else. A staff public reply with *notify customer* on mails the requester and every copy. A copy's reply mails the requester and the other copies, never the writer. The requester's own reply mails no copy, and a guest's reply mails nobody. Internal notes and replies with notify off mail no copy. A copy never receives staff, SLA or account mail. A guest requester's notice that a copy was added names the request page (`/track`), not a sign-in link, and carries no token: it says to use the original link, or to request a fresh one there. Nothing rotates unless the guest asks.
- **Deleted accounts.** An address that only a deleted account holds can be copied again, as an email-only copy with its own link (the account is gone, so the address is no longer anyone's account). Anyone who knows that address can therefore be mailed again: by the requester's side, up to `ticket_cc_new_per_address_per_day` times a day across the help desk, and by staff without that cap. The mail is fixed text and shows nothing of the old account. The person can stop it on one ticket with *Remove me*, which records an opt-out by address that survives deletion. There is no help-desk-wide "never mail me again" in 1.3.0. Decide whether this is acceptable for your users before you turn copies on.
- **Relay limits, and what remains.** Copies are limited per person (an hour), per address across the help desk (a day), per ticket (the cap), and per guest client (an hour, and a share of the guest-side day). Refusals are not given back. Each copy row is also budgeted on what it causes: a copy's mail is 10 an hour per copy row for a change a copy made, and 10 an hour per copy row on a separate budget for a change staff or the requester made, charged at send (a mail over its budget is not sent, is logged as "budget spent", and the change is still stored); and a copy's replies make 20 an hour per copy row, whether by its link or signed in (a reply over it is `429 rate_limited` and is not stored; a reply refused for its body, or by a read-only copy, is not counted). A copy's replies therefore cannot use up the hour that staff's mail to another copy is sent from. These are conservative defaults chosen for 1.3.0, not settings. The keys are `cc-mail:<copy id>`, `cc-mail-staff:<copy id>`, `cc-reply:<copy id>` and `guest-resend:<ticket id>:<copy id>`, all in the rate-limit table. Residuals: the mail budget is per copy row, not per address, so an address copied on several tickets is mailed up to 10 an hour from each row for copy-made changes and up to 10 more for staff's and the requester's; a botnet spread over many client addresses can use up the guest side's day, which only stops guests adding copies until the day rolls over; a guest can still probe whether an address is refused, which the neutral answer `422 cc_address_unavailable` does not hide completely; and a requester who adds an address whose account is already copied under an older address is answered `200` with no new row.
- **Single sign-on (nOAuth).** A copy becomes linked to an account only when that account proves the address (verified sign-in, verified sign-up, or a completed password reset to that address). If your identity provider is multi-tenant, or lets people change their own address while it still reports the address as verified, set `allowed_email_domains`. Otherwise someone at that provider could claim copies addressed to another person's mailbox. This is the trust the help desk already places in that provider for sign-in.
- **Role changes.** A copy's effective access is recomputed from the current role every time it is read. A promotion widens the copy rows that a staff member or administrator added (a staff-granted copy gets staff-level access only while its person is staff or an administrator), and a demotion narrows them again. The dialog does not ask about this. Every role change now writes a `user.role_changed` entry (actor, user, the role before and after, and `cc_grants_widened` and `cc_grants_narrowed`, the number of copy rows whose access changed). It holds counts only, never an address. Before 1.3.0 a role change wrote no entry of its own.
- **Closed tickets.** A copy's reply or attachment on a Closed ticket is refused the way a requester's is. The check reads the ticket under its lock on every path, so a reply or upload cannot slip past a close that happens at the same moment.
- **Erasing an address.** The addresses are kept in `ticket_ccs.email`, `ticket_cc_optouts.email`, `ticket_replies.cc_email`, `attachments.cc_email` and `password_reset_tokens.sent_to`. The rate-limit keys are hashed, and no audit entry, webhook or log line holds an address. To remove one address from the database, take a backup first, then run, with the address lower-cased as `:addr`: `DELETE FROM ticket_ccs WHERE email = :addr;`, `DELETE FROM ticket_cc_optouts WHERE email = :addr;`, `UPDATE ticket_replies SET cc_email = NULL WHERE cc_email = :addr;`, `UPDATE attachments SET cc_email = NULL WHERE cc_email = :addr;` and `UPDATE password_reset_tokens SET sent_to = NULL WHERE sent_to = :addr;`. The conversation keeps its text, and the reply shows no copy address.
- **Link replies.** A guest's reply on a link now carries `side` (`you`, `requester`, `copy` or `support`), from the viewer's seat. `from_you` is true only for the viewer's own words: on a copy's link, a reply by another copy is no longer `from_you`, and a reply by the account requester reads as `requester`, not as `support`. Clients that only read `from_you` see the corrected flag and no new key that they must read.

- **Rolling back.** Migration `000079_ticket_ccs` adds `ticket_ccs` and `ticket_cc_optouts`, the `cc_id` and `revoked_at` columns on guest links, `cc_id` and `cc_email` on replies and attachments, `by_cc` on replies, and `sent_to` on password reset links. Its `down` removes them. The copies, their links and their opt-outs are lost; the conversation keeps its text.

### Webhooks: delivery history and Redeliver (#448)

Admin, Webhooks has a History button per hook: its last 25 deliveries with the outcome, status, attempts and time. No payloads and no error text are kept. Redeliver sends a delivery's event again as a new delivery. A Slack, Teams, Discord or Jira message is rebuilt from the ticket as it is now, so it can differ from the original; a reply's text is sent only if the reply still exists and is public. Raw hooks get the same ids-only body again.

This adds a database table through a migration that runs at start-up.

A retry that is dropped (the hook was disabled, paused because its API key, or that key's owner, is no longer active, or unsubscribed from the event, its ticket filter no longer admits the ticket, or the body cannot be built) now shows in History as **Dropped** with the reason. Before, its entry stayed on "Retrying" for ever. **Migration 000051** adds the `dropped` result and a `drop_reason` column to the history table; existing entries are unchanged, and the down migration turns dropped entries into `other`. The history API adds `result: "dropped"` and a `drop_reason` field, present only on dropped entries. Changing a hook's URL still clears the whole history, as before, so after a URL change you see an empty History rather than a dropped entry (`url_changed` appears only for an attempt that was in flight at that moment).

### Webhooks: Slack and Teams new-ticket messages name the category and who holds it

A `ticket.created` message to a Slack or Teams hook now has up to two more lines under the subject: the classification as `Category > Type > Item` (only the levels the ticket has), and `Group: IT Support · Assignee: Jordan Blake` (only the parts it has), or `Unassigned` when it has neither. In Teams each is a subtle line of the same card, so a long name wraps. Nothing else is added, and Discord, Jira and every other event are unchanged.

Every Slack and Teams hook that gets the message gets both lines, whatever events it lists: who holds a new ticket is a fact about the ticket as filed, including where routing placed it, and is not a separate `ticket.assigned` notice. A later reassignment is not in the created message and still reaches only hooks that list `ticket.assigned`. A Redeliver names the ticket's current holder, as it already uses the current subject.

The names are read when the message is sent, from the ids the ticket was filed with, so a category, group or person renamed in between is named as it is then. The raw JSON body, its fields and the OpenAPI schemas are unchanged, there is no migration, and nothing new is stored. If the names cannot be read the message goes without the lines and the reason is logged.

### Webhooks: choose what each Slack, Teams or Discord message says (#697)

On Admin, Webhooks, a Slack, Teams or Discord hook has a **Message layout** for each event it receives. You choose which lines appear and in what order: subject, category path, group and assignee, priority, status, other changes, and reply text. Each event is Default until you press Customise, which starts from that format's default; tick the lines you want and move them up or down, then Save. Reset to default puts the event back. The first line (the tracking number and what happened) and the link to the ticket are always there, and you write no text of your own. **Nothing changes until you customise an event**: every existing hook sends exactly the messages it sent before, byte for byte. The raw and Jira formats are not affected. The list of lines is the ceiling: no address, note text, ticket description, attachment, custom field value or guest link, and no person's name other than the assignee, can be chosen.

A layout is read at every delivery attempt, like the format and the filter, so an edit while a delivery is retrying changes the message of its next attempt (under the same `X-GHD-Delivery`, signed again). The category path and the group and assignee are names read from the ticket's ids when the message is sent, and only for a layout that has one of those lines. Changing a layout does not ask you to confirm it's you, because it opens no new destination, and the change is audited as event and field names.

API (additive): every webhook response carries `message_layouts` (`{}` when none); `POST` and `PATCH /api/v1/admin/webhooks` accept it (`400 invalid_message_layout`); a new `GET /api/v1/admin/webhooks/message-fields` lists what each event offers and each format's defaults. The audit entries for a webhook gain a `message_layouts` text while it has layouts. **Migration 000088** adds the `webhook_configs.message_layouts` column with a default of `{}`; no data is rewritten.

### Webhooks: a ticket filter (#413)

A hook can now be limited to tickets in chosen categories, priorities or assigned groups (Admin, Webhooks, Ticket filter), or inverted to send for every ticket that does not match. A hook with no filter, which is every hook after the upgrade, behaves exactly as before. The raw payload is not changed by a filter.

It works together with the history above and the retries under Changed behaviour, as follows. An event a hook's filter turns away is not a delivery for that hook: no `X-GHD-Delivery`, no retry, no History entry. The filter is read as it is now, not once. It is tested when an event is fanned out to the hooks, again at every attempt of a queued delivery, and again at Redeliver. If you tighten a filter, deliveries already waiting for a retry that it no longer admits are dropped at their next attempt, without a send or a History entry, the same way a retry is dropped when the hook is disabled, unsubscribed from the event or given a new URL. If you widen it, they still go out. A retry is tested against the ticket as it was when the event happened; a delivery queued before this upgrade has no ticket to test and is sent whatever the filter says. Redeliver tests the ticket as it is now, and is refused with `409 webhook_filter_excludes` when the filter does not admit it (if the hook has a filter and the ticket is gone, the filter cannot be checked and it is refused with `409 webhook_filter_unverifiable`; a hook with no filter is still sent). Nothing about this changes what a hook is sent: the raw payload and the chat messages are the same, and the ticket details used for the test are never put in a body or kept in the History.

Since #506, auto-assignment happens in the create's own transaction, so `ticket.created` carries the routed group and a group condition can match it.

This adds a column to `webhook_configs` through a migration that runs at start-up.

A filter can also name **types and items** (#631), combined with the categories by AND. No migration: the filter is stored as JSON and the two new keys (`type_ids`, `item_ids`) are left out while empty, so existing filters read as before. A filter that could never match, such as a type outside the ticked categories, is refused with `400 contradictory_filter`. If you roll back to a binary without this, it ignores the new keys and the hook widens to every ticket the other conditions allow.

### SLA Breach and At-Risk Alerts (#670)

A breach used to tell nobody: the sweep stamped it and stopped. Now the SLA sweep, which runs every minute, announces each crossing it stamps, by email to staff and to webhooks. A target that reaches 80% of its time while still outstanding is announced as **at risk**. Escalation (tiers, a group lead) is not part of this; it stays with incident management (#408, 1.4).

- **Two webhook events,** `sla.breached` and `sla.at_risk`, both in the `WebhookEvent` enum. Each has a `Payload` of `targets` (`response` and/or `resolution`), `policy_id` and `record_id`, and a null `ActorID`. `sla.breached` also has `at_risk_targets` when the other target reached 80% in the same pass; the key is left out otherwise. A hook on `*` receives both, once the setting below is on. A receiver that switches on `Type` should ignore names it does not know, since these are two it has not seen before. Chat and Jira messages say "SLA breached", "SLA breached; another target at risk" or "SLA at risk", without naming the target; Jira keeps the event name in its `event` key.
- **One notification per ticket per sweep.** Whatever a sweep finds on a ticket is written in one transaction with its stamps, and announced by at most one event. A pass that breaches one target while the other reaches 80% is one `sla.breached` that names both.
- **A hook that lists only `sla.at_risk` is not told of a target that crossed at risk in the same pass as a breach of the other target.** That target's at-risk stamp is set in that pass, so it is not announced later either. A hook that wants every crossing lists `sla.breached` as well as `sla.at_risk`, or `*`.
- **Only fresh crossings are announced.** A crossing is announced only if the sweep stamps it within 15 minutes of its threshold (the target, or 80% of it, on the SLA clock). An older one is stamped silently, so it still shows as breached, and the server logs one count for the pass. This stops a flood: a policy tightened in place, a staff change that re-matches a ticket to a shorter target, a server that was down, SLA tracking turned back on, and the first sweep after an upgrade (which finds open tickets already past 80%) send nothing. A crossing stamped while the setting is off is never announced later.
- **Staff email.** Each person has a fourth switch, **SLA alerts** (`email_notify_sla`), under **Your account → Email about tickets**; it is on by default. Mail goes to the assignee, to the assigned group's members while nobody personally holds the ticket, and to followers. The other three switches do not apply to these alerts. A person gets one mail per notification, and a mixed pass is one mail that says both targets (for example "Response breached; resolution at risk"). Each event has three templates, `staff_sla_breached` and `staff_sla_at_risk`, each with a group and a follower variant, which you can edit like the other staff mail.
- **Two settings have to be on for mail, one for webhooks.** Mail needs `sla_alerts_enabled` **and** the administrator override `staff_email_sla_override` set to *Use each person's choice* or *On for everyone* (under **Admin → System → Email → Notifications**), and SMTP configured. Webhooks need only `sla_alerts_enabled`.
- **The off switch is `sla_alerts_enabled`,** under **Admin → System → Email → Notifications**, in the SLA alerts section. It gates both events, mail and webhooks. Off, the sweep still runs and still stamps breaches and at-risk crossings, and raises nothing.

**Upgrade defaults, and why:**

- **On an upgraded install, `sla_alerts_enabled` is off, and `staff_email_sla_override` is Off for everyone.** Existing `*` webhooks would otherwise start receiving two event names they have never seen, and an instance already running SLA would start announcing on its first sweep after the upgrade. Turn `sla_alerts_enabled` on when your receivers can take the new names. Turn the override back to *Use each person's choice* when staff should be mailed. Webhooks can be on without mail; mail never goes out while `sla_alerts_enabled` is off.
- **On a fresh install, `sla_alerts_enabled` is on and the override is *Use each person's choice*.** Nothing is announced until an administrator has turned on SLA tracking and set up policies or hooks, and an administrator who does expects a breach to be announced.
- **An administrator's own stored value always wins.** The migration only fills in a value that is not set yet.

**After the upgrade, the wizard.** Step 2, *Staff email notifications*, sets the four staff-email overrides together, including `staff_email_sla_override`, to the one choice you make, or leaves them as they are. It does not turn on `sla_alerts_enabled`; that stays under **Admin → System → Email → Notifications**.

Migration `000067` adds `response_at_risk_at` and `resolution_at_risk_at` to `sla_records` (the at-risk stamps, which make each crossing announced once), adds `users.email_notify_sla` (on for every existing account), and stores the two settings above. It is safe to apply on a running instance: the columns are nullable or have a default, and no ticket is rewritten. See *Migrations* for the rollback.

### OAuth Clients: Rotate a Secret (#622)

Admin, OAuth clients, **Rotate secret** (or `POST /api/v1/admin/oauth-clients/{id}/rotate-secret`) replaces a client's secret at once. The old secret and every access token issued under it stop working immediately; the integration needs the new secret, which is shown once. Access tokens issued before this version carry no secret version and stay valid until they expire (at most an hour). So if a client's secret has leaked, rotating it does not stop a token already issued before the upgrade for up to that first hour: delete and recreate the client instead (deleting stops every token at once). No migration.

### The Audit Log Remembers Each Person's Role When an Entry Was Written (#888)

Each Audit Log entry now says which role its actor held when the entry was written, and which role each person its change names held then (a status row says the role of the person who changed the status). The database writes these as the entry is saved, and the role an earlier entry was written under is fixed when the upgrade runs, so a later change never makes it read as if it had always been under the new role. This is the record that the requester masking will read, so a requester later made staff stays hidden on what they did as a requester, and a staff member later made a requester stays named on what they did as staff. **The masked views still read each person's role now in this release**; the change that switches them lands separately, and this note will say so when it does.

- **Entries written before the upgrade** are not stamped. Each person they name or who acted in them reads the role that person held when the upgrade ran. A role change made after the upgrade does not reach them (a role change writes no audit row beyond its own `user.role_changed` entry), so a requester later made staff keeps their earlier entries as a requester's.
- **No background job runs.** Nothing is filled after the server starts, and the upgrade does not rewrite any row.
- **Nothing in the API or an export changes.** The stamps are not sent to a client.

### The Audit Log: Search, Requester Masking and Retention (#629)

- **Search (`q`) now looks further.** On `GET /admin/audit`, `q` still matches the entity type and the action, and now also the display name and email of the actor, and the text of the change details **at the keys the view shows** (never a hidden value such as a ticket subject). `%` and `_` are now matched as text, where they used to act as wildcards. `q` longer than 200 characters answers `400 bad_request`; it used to be accepted. No parameter was added.
- **A requester is not found by name while the admin log masks requester names** (`audit_mask_requester_names`, `admin_log` or `everywhere`, the default), so the search cannot be used to find out who a masked requester is.
- **The mask now covers the ticket's status timeline.** `GET /tickets/{id}/history` sent a requester's display name in `changed_by_name` whatever the setting. Where `audit_mask_requester_names` masks the ticket log (`ticket_log` or `everywhere`) it now sends `"Requester"` with `changed_by_masked: true`; `changed_by_user_id` is unchanged. An integration that reads the name from `/history` sees the label instead.
- **A deleted account reads "Deleted account".** An actor or a user named in a diff whose account was deleted, of any role, is shown as `Deleted account` in both audit views, the status timeline and the diff's `names`, and never by name. Before, an audit entry's actor was left blank and a diff's id was left bare. The id stays everywhere. A client that treats a blank `actor_name` as "deleted" should read the text instead.
- **A change to `audit_mask_requester_names` is an audit entry** (entity `setting`, action `audit_mask_changed`, the value before and after). A save that leaves the value as it was writes none.
- **A change to a security setting is an audit entry** (entity `setting`, action `security_settings_changed`, the administrator as actor). It covers the settings that ask for a fresh sign-in (SSO, MFA, allowed domains, signup, API-key rules, attachment scanning, `audit_retention_days`, MCP connections) through `PATCH /admin/settings`, `PUT /admin/oidc` and `PUT /admin/saml`, and names the settings that changed, never a value. If the entry cannot be written, the settings are not saved.
- **The mask is not protection against the database.** Anyone with direct access to the database can still read requester names.
- **A group assignee is shown by name (#598).** In both audit views `names` now also resolves `assignee_group_id` (archived groups too) for a signed-in session or a key/client with `groups:read`; a deleted group keeps its id. Before, the id was left bare. The id stays in `before`/`after`.
- **The retention purge runs in batches of 5,000** instead of one `DELETE`.
- **Searching the change details needs a date range.** On `GET /admin/audit`, `q` looks in the change details only when the request has both `from` and `to`, at most 90 days apart. Without a range, `q` still matches the entity type, the action and the actor; the response carries `details_searched: false` and `details_skipped_reason: "no_date_range"`. **A request with `q` and a range over 90 days now answers `400` with code `date_range_too_long`**; a long range without `q` is unchanged. The Audit Log page tells the administrator to pick a range and shows the 400 by the date fields. Searching the change details is new in 1.3.0, so this is a limit on a new feature and not a change to anything that worked in 1.2: an integration that wants the details searched sends `from` and `to`, and one that sends `q` with a wide range narrows it or drops `q`. The 90 days carry an hour of slack for a clock change. With `q`, a `from` later than `to` also answers `400` (`invalid_date_range`); without `q` that request still answers an empty list. On 2,000,000 entries over two years a text that matches nothing took 0.6 to 2.1 seconds for the page and 1.8 to 3.0 for the count.

### New Environment Variables (Compose-Forwarded)

The following variables are now honoured when set in `docker/.env`. They are automatically forwarded to the app container and have sensible defaults in Docker Compose:

#### `TRUSTED_PROXIES` (API hardening)

- **Default**: empty.
- **Description**: A comma-separated list of addresses and CIDR ranges of **your own** reverse proxies (`10.0.0.1,192.0.2.0/28`). When the connecting address is in the list, the client's address is taken from `X-Forwarded-For` (every line of the header, read from the right, skipping your proxies; an entry with a port or in brackets is read correctly). Every address-keyed limit (signup, guest forms, forgot password, verify-email) then counts real clients. Only `X-Forwarded-For` is read.
- **Impact**: **List only your own proxies.** A range broad enough to include clients lets those clients name any address they like. An invalid entry stops the server at start, naming it. With it empty, nothing changes and behind a proxy every visitor shares one bucket per route.
- **Sign-in:** one address may hold at most a quarter of the password-check turns. An install behind a proxy that has not set this gives everyone together that quarter. Administrators can list **trusted networks** (System → Authentication) whose sign-ins never wait; that is a different list, of people's networks and not of proxies, and an address on it is not limited at all. An office behind a forward proxy that adds `X-Forwarded-For` can never be exempt.

#### `ACTOR_RATE_LIMIT_PER_MINUTE` (API hardening)

- **Default**: `300`. `0` turns it off; a negative value stops the server at start.
- **Description**: The most authenticated writes (every method but `GET`, `HEAD` and `OPTIONS`) and MCP calls one account may make a minute. Each account has **two buckets of this size**: one for its browser session and one shared by all its API keys and OAuth connections, MCP included, so a leaked key cannot stop its owner from signing out or revoking it, and twenty-five keys are not twenty-five budgets. A refused request counts. A half-signed-in session is not counted.
- **Impact**: **A bulk script that writes through one account more than 300 times a minute gets `429`.** Raise the figure or set `0`.

#### `SETUP_TOKEN` (API hardening)

- **Default**: unset.
- **Description**: When set, first-run setup (the `/setup` page and `POST /api/v1/setup`) needs this value (`setup_token`), so whoever reaches an unconfigured instance first cannot become the administrator without it. **At least 16 characters: the server will not start with a shorter one.** Use a long random value (`openssl rand -hex 24`).
- **Impact**: Unset, setup works as before. `GET /api/v1/setup/status` reports `token_required`.

#### `OAUTH_RATE_LIMIT_PER_MINUTE` (MCP connections)

- **Default**: `600`. `0` turns it off; a negative value stops the server at start.
- **Description**: The most requests a minute `POST /oauth/token` accepts from one client address (one /64 for an IPv6 address). It is counted before any code or refresh token is spent, so a refused request spends nothing. Registration, authorization and revocation have fixed limits of their own (*MCP connections*).
- **Impact**: The default is generous because a hosted assistant refreshes every user's token from a few addresses. **Behind a reverse proxy it needs `TRUSTED_PROXIES` as well**: without it every visitor is the proxy's address and shares one bucket. Raise it for a very large organisation.

#### `AUTH_RATE_LIMIT_PER_MINUTE`

- **Default**: `10`
- **Description**: Failed password attempts per account per minute before a 429 response (sign-in and wrong current passwords on `PATCH /me/password`, each counted separately). `0` disables password-attempt limiting and every per-address budget that shares this figure (signup, verify-email, the guest form, guest field lookup, guest follow-up and resend, forgot and reset password, and the wrong-current-password count with the change form and `/me/reauth`). A negative value stops the server at start, as `ACTOR_` and `OAUTH_` already do. The counters are in the database, so a restart does not clear them and replicas share one budget (see *Rate Limits Are Kept in the Database*).
- **Note**: TOTP verification has its own strict budget (durable on the user row) and is not affected by this setting.

#### `AUTH_THROTTLE_DELAY`

- **Default**: `1s`
- **Description**: How long a login, or a wrong-current-password guess on `PATCH /me/password`, waits before checking the password, for accounts that have spent their failed-attempt budget. Bounds online guessing to the server's bcrypt throughput (roughly 10–15 guesses/second/core). Must be a positive duration (e.g., `1s`, `500ms`, `1m`); cannot be zero at startup.
- **Impact**: A legitimate user who exhausts the budget still succeeds — their correct password is always honoured, just after the delay.

#### `SESSION_SECRET_PREVIOUS` (secrets at rest; command line only)

Read only by `server rotate-secrets`, and never by the server or by the other commands. It is one of the sources of the old `SESSION_SECRET` for that command: the others are the hidden prompt, `--previous-secret-file` and `--previous-secret`, and exactly one may be given. Set it in the environment of the one command you run, never in `.env`. Once `rotate-secrets --confirm` has run, the waiting servers start by themselves and nothing needs restarting. See *Secrets at rest*.

### Retiring and Deleting Custom-Field Options (#603)

A select field's options used to be a list you could only replace. A ticket that held an option you removed kept the value, but the value was no longer in the list. 1.3.0 separates "stop offering this" from "delete this".

- **Retiring.** A retired option is not offered on new tickets or in edits. Tickets that hold it keep their value and keep showing it. The server refuses a write that sets a ticket to a retired option: `400 bad_request` from `PUT /tickets/{id}/custom-fields`, and the warning `retired_option` on ticket creation. **Bring back** (in the options editor, under **Show retired**) puts it in use again.
- **Deleting.** An option can be deleted only while no ticket holds it. The page offers **Delete** only on an option it has counted as unused. The server checks again when the change is saved and answers `409 conflict` ("option is in use; retire it instead") if any ticket holds the value, whichever client sent the change.
- **Renaming** an option that tickets hold retires the old text and adds the new text. Renaming an unused option edits it in place.
- **On the ticket page,** a retired option that a ticket holds stays as the current choice in edit mode, labelled "(retired)" and disabled. The same label appears on a held value that was never one of the options, such as one left behind by removing an option under 1.2.0.
- **In the API,** `options` still holds only the options in use, as a plain list of strings, so every existing reader keeps working. The admin calls also return `retired_options` (absent when empty), and `PATCH /admin/custom-fields/{id}` accepts it as an optional field. A value enters `retired_options` only from `options`, is never in both lists, and a select field keeps at least one option in use (`400 bad_request` otherwise). The ticket routes return it too (`GET /tickets/fields` inside `field_def`, and `GET /tickets/{id}/custom-fields` on each value; absent when empty), to everyone who can read the field, requesters included, so a client can show a held value as retired. On a field that is not a select, both lists are stored as sent and nothing reads them. The API refuses a value that is in both lists, a blank option and a repeated one (`400 bad_request`): see *Custom Fields: The API Now Enforces Required Fields and Three More Rules (#626)* under Breaking changes.
- **API clients that edit select fields** must retire an option that is in use instead of removing it: see *Custom Fields: Three Requests the API Now Refuses (#603)* under Breaking changes.
- **Migration 000059** adds the nullable column that holds the retired list. It is safe on a running instance, and rolling back drops it: see *Rolling Back to 1.2.0*.
- Retiring, bringing back and deleting an option are each recorded in the Audit Log.

### Custom Fields: Warnings on Ticket Creation, New Admin Calls and Audit (#603)

- **`POST /tickets` may report dropped custom-field values.** The response is still `201`. When a value in `custom_fields` was not written, the response gains a `warnings` array with one entry per dropped field: `{"field_id": "...", "reason": "..."}`. The reasons are `invalid_field_id`, `duplicate_field_id` (two keys spell the same field id, for example in upper and lower case; neither is written and each is listed), `not_on_ticket`, `inactive`, `retired_option`, `not_an_option`, `not_a_number`, `too_long` (over the field's length limit; a backstop, since a value over its limit is refused with `400` before the ticket is created: see *Custom Fields: The API Now Enforces Required Fields and Three More Rules (#626)* under Breaking changes), and `not_saved` for a value that could not be written (a database fault; a NUL character is a `400`, not a warning, and a value that is not UTF-8 never arrives, because the JSON decoder replaces its bytes with U+FFFD). `field_id` is the key exactly as the request sent it, and the entries are sorted by it. An empty value means "no value" and is not a warning. The key is absent when nothing was dropped, so a response with nothing dropped is unchanged. A client that ignores unknown keys needs no change. A field the classification requires is the exception: it is refused, not dropped (see *Custom Fields: The API Now Enforces Required Fields and Three More Rules (#626)* under Breaking changes). MCP `create_ticket` reports the same `warnings`; a guest is refused instead of warned (see *Guests and MCP Can Send Custom Fields (#627)*).
- **Three new admin calls**, for the Custom Fields page: `GET /admin/custom-fields/{id}/assignments` (every place a field is attached), `PUT /admin/custom-fields/order` (the order of all fields) and `GET /admin/custom-fields/{id}/usage` (how many tickets hold the field and each of its options). They refuse an administrator's API key with `403 session_required` when it holds the scope the route needs (`categories:read` for the two reads, `categories:write` for the order) and with `403 insufficient_scope` when it does not, and a staff member's key or an OAuth client with `403 forbidden`: use a browser session. The existing custom-field routes still accept them. `PUT /admin/custom-fields/order` takes `field_def_ids`, which must name every definition exactly once; a repeated id is `400 bad_request`, a list that no longer matches the stored fields is `409 conflict` with nothing written, and the answer is the full list in the new order. `GET /admin/custom-fields` and that answer now carry `place_count`, the number of categories, types and items the field is attached to (0 for a field on no form).
- **Every admin change to a custom field is now audited**, in the same transaction as the change: the definition, its options and its attachments, under the entity type `custom_field` and the field's id. The actor is the signed-in administrator; for an API key, the key's owner; for an OAuth client, its service user. Every route that changes a field sits behind the administrator gate, so there is always an actor. Deleting a category, type or item also records each field attachment it removed, in the same statement as the delete. The Audit Log shows the field's name, the option text and the place, which are text an administrator wrote.

### Guests and MCP Can Send Custom Fields (#627)

Until now a ticket filed through the guest form or by an MCP client started with no custom-field values, and the guest form offered no fields.

- **Guests are offered only what an administrator chooses.** Each attachment of a field to a category has a new switch, **Offer to guests**, on Admin → Categories and on the field's **Where it appears** list. It is off for every attachment that exists, so **upgrading changes nothing a visitor sees or can write**. It is available only on a category's own attachment, because the fields a guest is offered are always the category's own, even where *Show Types to guests* and *Show Items to guests* let a guest pick a type or an item (`400 bad_request` on a type or an item). A field reaches guests only while the attachment is also shown on the new-ticket form and the field is active. The switch is `visible_to_guests` on the attachment routes (default `false`), is audited (`custom_field_attachment_changed`), and is migration 000065.
- **New route `GET /api/v1/guest/fields?category_id=`.** No sign-in. It answers `404` when guest submission is off and `429` when asked too often (a per-address budget the size of the sign-in one, counted in the database like every other limit), `400` for a category that is not open to guests, and otherwise a list of the offered fields: `id`, `name`, `field_type`, `options` (in use only) and `required`. It carries nothing else: no sort order, no place, no retired options, and nothing about fields that are not offered.
- **`POST /api/v1/guest/tickets` takes `custom_fields`**, an object of field id to string. A key that is not an offered field (a staff-only field, one on a type, a deactivated one, an id that names nothing, or text that is not an id) is `400 bad_request`, a value the field does not accept is `400`, and so is a missing value for an offered field marked required. Nothing is created and no tracking number is used. A guest is never warned and never partly saved. A field the staff form requires but guests are not offered does not stop a guest filing. The response is still the tracking number alone, and a guest's view of their ticket still shows no custom fields. If the ticket is filed but its values cannot be saved (a database fault), the answer is still `201` with the tracking number, plus `custom_fields_saved: false` and a `notice`: the request was received, some details could not be saved, and the guest should check their email for the ticket link and add the details there. It is not a `500`, and it does not suggest trying again.
- **MCP `create_ticket` takes `custom_fields`** (an object of field id to string), and returns the same `warnings` as `POST /tickets` for what it dropped. A new tool, **`list_ticket_fields`** (`category_id`, optional `type_id` and `item_id`), lists what the new-ticket form would show: the fields that are shown and active, with `id`, `name`, `field_type`, `options`, `required` and the `level` they are attached at. `get_ticket` returns the ticket's `custom_fields` to staff and administrators.
- **Migration 000065** adds `custom_field_assignments.visible_to_guests` (boolean, default false: a constant default, no table rewrite) and `custom_field_defs.max_length` (nullable integer: no row is rewritten, and every field keeps its type's limit), and replaces the index `idx_cfv_field_def` on `ticket_custom_field_values`, which was `(field_def_id, value)`, with one on `(field_def_id, left(value, 255))`. Postgres refuses an index row over about 2,704 bytes, so the old index could not hold the 10,000-character values the new limit allows. The only lookups by value are of a select field's values, never over 255 characters, and the query that does them now states the prefix. The new index is built while the table is locked against writes; on an installation with millions of values, run the migration in a quiet hour.
- **Custom field values over 255 characters in a `text` field** (and over 10,000 in a `textarea`) that a 1.3.0-beta database holds are left as they are: see the length limits under Breaking changes.

### Custom Fields: Staff-Only Fields (#603)

An administrator can now keep a custom field, and every value it holds, from requesters. It is off for every field that exists, so an upgrade changes nothing until someone turns it on.

- **A new setting on the field, `staff_only`** (Admin → Custom Fields, **Who sees it**: *Requester and staff* or *Staff only*; and `staff_only` on `POST` and `PATCH /admin/custom-fields`). A staff-only field does not exist for a requester, for a person copied on the ticket, or for a guest: they are sent neither its definition, nor its name or id, nor any value it holds, on `GET /tickets/fields`, `GET /tickets/{id}/custom-fields`, MCP `list_ticket_fields` and `get_ticket`, and on a ticket's copy views. That holds for a value on a field that is deactivated or no longer attached to the ticket, so reclassifying a ticket never shows a requester what staff wrote. Staff and administrators see and edit it as before, and are sent `staff_only: true` on it (the key is left out when false, so every row a requester is sent keeps exactly the keys it had).
- **A new field defaults to *Requester and staff*,** as every field did. A caller of `POST /admin/custom-fields` that does not send `staff_only` gets the old behaviour, so no API caller changes.
- **A staff-only field is never offered to guests.** `visible_to_guests` on any of its places is `400 bad_request`, and so is making a field staff only while a place offers it to guests (the message names the place; turn **Offer to guests** off there first). The page disables both controls and says why.
- **A requester's follow-up does not carry a staff-only value; a staff member's does.** A value a requester sends for a staff-only field when filing is dropped, as `not_on_ticket`, the answer for an id that names no field. A staff-only required field does not stop a requester filing.
- **Making a staff-only field visible to requesters again shows them every value it holds,** on every ticket. The page asks first and says how many tickets hold a value. The change is audited (`custom_field_visibility_changed`, `staff_only` on each side).
- **Changed (Beta only):** the beta notes said no field is staff only: "a value on a field kept off the new-ticket form is still shown to the requester". That is still true of a field kept off the form. What hides a field is **Staff only**; the editor's hint says so.
- **Migration 000083** adds `custom_field_defs.staff_only` (boolean, default false: a constant default, no table rewrite, no row changed).
- **Rolling back:** the down migration of 000083 **refuses while any field is staff only**, and says so, because dropping the column would show every value those fields hold to requesters on the older release. Clear **Who sees it** on each (which shows their values, on purpose), then roll back. Deleting their values does not lift the refusal by itself: if requesters must not see them, delete the values first and then clear **Who sees it**.

### Custom Fields: Locked Once Resolved (#603)

An administrator can now take a custom field's value out of staff's hands once the ticket has been resolved. It is off for every field that exists, so an upgrade changes nothing until someone turns it on.

- **A new setting on the field, `locked_once_resolved`** (Admin → Custom Fields, **Locked once resolved**; and `locked_once_resolved` on `POST` and `PATCH /admin/custom-fields`). Staff change the value until the ticket is **first resolved**; from then on only an administrator may, and the change is audited as every edit is (`custom_field_changed`). Staff who try get `403 forbidden` ("field "Serial number" is locked: its ticket has been resolved, and only an administrator can change it now") and **nothing in that request is written**, a field that is not locked included. "Resolved" means the ticket is Resolved or Closed now, or was and has been reopened since: **a reopen does not unlock it for staff**. **One limit:** the count of reopens that tells a reopened ticket from a never-resolved one began with 1.3.0 (migration 000047, not back-filled, as for the Reopened badge and the reopen rate). A ticket resolved and reopened under 1.2.x that is still open counts as never resolved, so staff can still change a locked field on it until its next resolve; from then on it is locked.
- **A requester never changes a value after filing, locked or not.** That is the 1.3.0 rule and it does not change. A locked field is filled in when the ticket is filed (by a requester if the form offers it, by staff, by an API caller), and a follow-up copies it, as any other field.
- **A new field defaults to not locked,** as every field was. A caller of `POST /admin/custom-fields` that does not send `locked_once_resolved` gets the old behaviour, and no answer carries a new key unless a field is locked.
- **Who is told.** Staff and administrators are sent `locked_once_resolved: true` on a locked field's definition and on its value rows (the key is left out when false). A requester, a person copied and a guest are never sent it, and the lock hides nothing from them.
- **Audited:** changing it is `custom_field_lock_changed`, `locked_once_resolved` on each side.
- **Migration 000084** adds `custom_field_defs.locked_once_resolved` (boolean, default false: a constant default, no table rewrite, no row changed).
- **Rolling back:** the down migration of 000084 drops the column and does not refuse; the locks are lost, and every field is unlocked after you upgrade again. A rollback that goes on past 000083 still **refuses while any field is staff only** (see *Custom Fields: Staff-Only Fields (#603)*).

### Custom Fields: Required to Resolve (#603)

An administrator can now say, for a place a field is attached to, that a ticket filed there cannot be resolved until the field holds a value. It is off for every place that exists, so an upgrade changes nothing until someone turns it on.

- **A new setting on each place, `required_to_resolve`** (Admin → Custom Fields, **Required to resolve** beside Required on each place; Admin → Categories, the same checkbox on each field; and `required_to_resolve` on `POST` and `PATCH` of the category, type and item assignment routes). It is the **place's** setting, as Required is, so a field can be required to resolve laptops and not printers; the most specific place wins. It does not depend on the new-ticket form: a field kept off the form can still be required to resolve.
- **What it holds back:** a person's move of a ticket from an open status into **Resolved** or **Closed** while an active field its place requires holds no value (empty or spaces). `PATCH /tickets/{id}` with a `status_id`, `POST /tickets/{id}/resolve`, an administrator's `POST /tickets/{id}/close` of a ticket that is not yet Resolved or Closed, and the MCP tool `update_ticket_status` answer `400 bad_request`, naming each field (`custom field "Root cause" is required to resolve this ticket`), and **nothing in the request is saved**. Only Resolved and Closed can be required before; no other status.
- **What it does not hold back:** a move between open statuses, Resolved to Closed (and so every auto-close), a reopen, resolving as a duplicate, a follow-up, and a re-resolve of a ticket that is already Resolved. **Resolve all children** resolves each child on its own terms: a child refused for a missing field is listed with the server's words, and the others resolve.
- **Staff-only and locked fields count.** A field locked once resolved is usually no obstacle: staff fill it in before the ticket is first resolved, which is when the gate stands. **Both settings on one field can trap a ticket**: if it is empty on a ticket that was already resolved (as a duplicate, which is not gated) and then reopened, or if either setting was turned on after the first resolve, staff can neither fill it in (`403`, locked) nor resolve the ticket (`400`, required). An administrator can fill it in, or resolve the ticket as a duplicate. The Custom Fields page says so under a field that has both.
- **A new place defaults to not required to resolve,** as every place was. A caller of the assignment routes that does not send `required_to_resolve` gets the old behaviour. The key is added to the answers of the admin assignment routes (always, `false` by default) and to the rows of `GET /tickets/fields` for staff and administrators; a requester, a person copied and a guest are never sent it, and a requester is never told which field a resolve needs.
- **Audited:** changing it is `custom_field_attachment_changed`, `required_to_resolve` on each side; a place attached with it on says so in `custom_field_attached`. A refused resolve writes nothing.
- **Migration 000085** adds `custom_field_assignments.required_to_resolve` (boolean, default false: a constant default, no table rewrite, no row changed).
- **Rolling back:** the down migration of 000085 drops the column and does not refuse; every gate is lost, and every place gates nothing after you upgrade again. A rollback that goes on past 000083 still **refuses while any field is staff only** (see *Custom Fields: Staff-Only Fields (#603)*).

### Administrators Can Remove One Passkey of Another User (#615)

Until now an administrator who learned that somebody had lost one key could only press **Reset MFA**, which clears the authenticator app and every passkey. **Admin → Users → the user** now lists their passkeys, each with **Remove**.

- **`GET /api/v1/admin/users/{id}/passkeys`** lists them (the same fields as `GET /me/passkeys`; `404` for an unknown account). **`DELETE /api/v1/admin/users/{id}/passkeys/{credId}`** removes one: `204`, `404` for an id that is not that user's (it removes nothing and ends nothing), `403` to an API key or OAuth client (a person signs in; a machine credential may not change how), `409 own_account` for your own id. Neither depends on passkeys being available (#494), so a lost key can be cleaned up while they are off.
- **Every session the user has ends**, whether or not it was their last factor. The key is presumed lost or compromised.
- **Audited** as `passkey_removed_by_admin` on the account, with the administrator and the key's id (not its label). Best effort, like `mfa_reset`.
- **Removing your own passkey now ends the sessions that no longer have a factor.** `DELETE /api/v1/me/passkeys/{id}` used to end none and write nothing. In the same transaction as the delete, it ends every session that proved the removed key and every other session that no longer proves a factor the account holds; single sign-on sessions stay. The session that made the request is kept: it is restricted when it proved that key and another factor remains. When that was the last factor, a non-SSO session owes an enrolment under a role that requires a second step; a single sign-on session keeps its access and is told at its next password sign-in instead. It writes a `passkey_removed` audit entry with the user as the actor (the key's id, not its label). A script that removes a key and expects every other session to end will find only those sessions ended; see *Your own factor changes*. An id that is not the caller's is still `404` and ends nothing; the factor guard is unchanged.
- **Two requests that could each add a second factor to an account that had none now cannot both win.** A password-only session confirming a first authenticator app while another request registered a first passkey, or two passkey registrations at once, could both pass the "no factor yet" check and write. A first factor is now written under a lock on the user row; the loser answers `403 mfa_required`, or `401 session_ended` when the winner has already signed it out, and writes nothing (#617). A session that has proved a factor is unaffected.
- **No migration, no setting.** Rolling back to 1.2.0 loses nothing.

**Limits, stated plainly (#616).** 1.3.0 does not verify attestation: any authenticator is accepted, so an operator cannot require hardware keys. That is deliberate, not a backlog item: synced passkeys send no attestation, so enforcing it would mean hardware keys only. See Passkeys in `DESIGN.md`. The per-role passkey requirement is described next.

### Require a Passkey for a Role (#616)

**Admin → System → Authentication → General → Multi-factor authentication** has a new row, **Require passkeys for roles** (setting `passkey_required_roles`, a list of `admin`, `staff` and `user`; empty after the upgrade, so nothing changes until you tick a role). People in a ticked role must finish **every** sign-in with a passkey.

- **An authenticator app code is not enough for them.** It still proves a factor, but does not let them in. Someone with a passkey registered is asked for it (even if they also have an authenticator). Someone with only an authenticator enters the code and then registers a passkey. Someone with neither registers a passkey; they are never sent to set up an authenticator app.
- **A browser on the cleanup screen in a ticked role, on an account with an authenticator app and no passkey, verifies with the code and is then taken to register a key.**
- **A ticked role is also MFA-required.** The "Require MFA for roles" box for that role shows checked and disabled. Your stored MFA list is not changed: untick the passkey requirement and the role is exactly as required as before. Like the MFA list, it has no effect while **Require a second step** is off.
- **It applies at each person's next sign-in.** Sessions already open are not ended.
- **Single sign-on.** A SAML or OIDC user in a ticked role is let in only when the identity provider says the sign-in used a passkey. That is recognised for **Microsoft Entra ID only**: OIDC `amr` containing `fido` or `hwk`, or SAML `authnmethodsreferences` containing `fido` or `hwk` together with `http://schemas.microsoft.com/claims/multipleauthn`. Okta and Google Workspace values are not confirmed and are not accepted; their users are sent to use, or register, a passkey on this help desk after the single sign-on (the browser lands on `/login?sso_step=...` instead of `/`). That step has a **Start over** button for a visitor with no live sign-in behind it (a bookmark, or the window ran out): it returns to the ordinary sign-in form.
- **Paused while passkeys are unavailable** (a `BASE_URL` that is an IP address or a single-label host, see above): nobody could meet the requirement, so authenticator codes are accepted again for those roles, and the administrator banner shows **Passkey requirement suspended**. `GET /api/v1/admin/security-warnings` gains `passkeys.suspended_roles`.
- **API.** `POST /api/v1/auth/local/login` and `POST /api/v1/auth/verify-email` gain `passkey_enrollment_needed`. It is false for every role not ticked. `mfa_needed` together with `passkey_enrollment_needed` means: verify the code, then register a key. `passkey_required_roles` is a setting machine credentials cannot change.
- **Rolling back** to a release before this one ignores the setting; the migration only adds a row.
- **A registered key cannot be bypassed or replaced from the sign-in.** While a ticked-role sign-in is owed a key the account already has, no other factor (an authenticator code, or a single sign-on provider's MFA assertion) lets that session register another key or delete one: both answer `403 passkey_required` until the key itself is used. Registering is open only to a sign-in that is owed a first key.
- **Recovery.** If someone loses their key: an administrator removes it (**Admin → Users**) or resets their MFA, and the person then registers a new key at their next sign-in; they can enter an authenticator code and register a key only when they have none. A sole administrator does the same through another administrator, or runs `reset-factors` on the server.
- **You cannot newly tick your own role without a passkey.** Saving the list so that your own role becomes ticked is refused (`400 bad_request`, "register a passkey first") unless you have at least one passkey registered, whether or not **Require a second step** is on. The point is that you do not require a passkey of your own role before you have shown you can hold one: if you cannot create a passkey on your device or browser, you would be stuck at the registration step at your next sign-in. Any other edit is never refused, including ticking or unticking other roles, unticking your own role, saving the list unchanged, and changing other roles while yours stays ticked. The check does not tell whether your key still works, so it does not help if you lose your key later; that is the recovery above. While passkeys are unavailable (a bad `BASE_URL`) an administrator with no passkey cannot register one, so cannot newly tick their own role until that is fixed; a key registered earlier still counts. The settings page sends the whole form, so if another administrator unticks your role after you loaded the page and you have no passkey, any save from that stale page is refused until you reload.
- **Forced password change.** A ticked-role account that must change its password and holds an authenticator but no key enters the code, changes the password, then registers a key. One that already holds a key uses it first. The change does not extend the time allowed to finish signing in, and a session with no forced change cannot call the password route to get one.

### SAML: MFA Done at Your Identity Provider Can Be Recognised (#538)

**Off until you choose.** A SAML sign-in counts as having proved a second factor, which lets that session add or replace a sign-in factor on the account and spares an authenticator-only account the code before it registers a passkey in a passkey-required role, when the identity provider says MFA ran. Until now the only signal was Microsoft Entra ID's `authnmethodsreferences` attribute. 1.3.0 can also read the `AuthnContextClassRef` of the assertion, under a provider profile you choose.

- **Nothing changes on upgrade.** The new setting `saml_mfa_profile` is `none` until an administrator sets it, in **System, Authentication, SAML**, "MFA claims from your identity provider" (saved by the page's Save changes, and it asks for a fresh proof like the other sign-in settings). The Entra attribute keeps counting whatever the profile is.
- **The four profiles.** `none`: no class is read. `standard`: `MobileTwoFactorContract`, `MobileTwoFactorUnregistered`, `https://refeds.org/profile/mfa` and `http://schemas.microsoft.com/claims/multipleauthn`, the four whose names say two factors. `entra`: the four, plus `TimeSyncToken` (Authenticator code, OATH token) and `SmartcardPKI` (FIDO2 key, device-bound passkey, Windows Hello, multi-factor certificate). `entra-pki-only`: the four plus `SmartcardPKI` alone. Every statement of the assertion must carry a listed class; `unspecified`, `Password`, `PasswordProtectedTransport`, `PreviousSession` and every other single-factor class never count.
- **Check that your provider does not send these values unconditionally.** A hard-coded attribute mapper (for example in Keycloak), or a fixed "authentication context class" setting, makes every sign-in count, password-only ones included. The SAML and OIDC settings pages now say so.
- **A class never makes a sign-in passkey-grade.** A passkey-required role still owes a passkey; passkey-grade stays on the Entra attribute (`fido` or `hwk`).
- **Keycloak is not helped by any SAML profile.** It sends `unspecified` even after a real one-time code. For OIDC see the next section: the OIDC profile reads Keycloak's `amr`.
- **The server does not ask your provider for MFA** (no `RequestedAuthnContext`): the provider decides whether to run it. Asking is planned for 1.4.
- **API.** `PATCH /admin/settings` accepts `saml_mfa_profile` (`none`, `standard`, `entra`, `entra-pki-only`; anything else is `400 invalid_saml_mfa_profile`). It is a step-up key, so the settings policy lists it (28 step-up settings with it, 29 with `oidc_mfa_profile` below). A machine credential neither writes nor reads it.
- **Rolling back** to a release before this one ignores the setting; no migration.

### OIDC: MFA Done at Your Identity Provider Can Be Recognised, and Entra's Passkey Values Are Matched (Stage 4)

**Off until you choose.** An OIDC sign-in counts as having proved a second factor, which lets that session add or replace a sign-in factor on the account and spares an authenticator-only account the code before it registers a passkey in a passkey-required role, when the identity provider says MFA ran. Until now the only signals were the literal `amr` value `mfa` and, as a passkey, `fido` or `hwk`. 1.3.0 can also read the `acr` claim and a combination of `amr` values, under a provider profile you choose, the way SAML can read the authentication context (#538).

- **Nothing changes on upgrade.** The new setting `oidc_mfa_profile` is `none` until an administrator sets it, in **System, Authentication, OIDC**, "MFA claims from your OIDC provider" (saved by the page's Save changes, and it asks for a fresh proof like the other sign-in settings). `none` reads exactly what was read before: `mfa`, and `fido` or `hwk` as a passkey.
- **The three profiles.** `none`: as before. `standard`: also an `acr` of exactly `https://refeds.org/profile/mfa` (the REFEDS MFA profile). `factors`: also `amr` that names two different kinds of method: knowledge (`pwd`, `pin`, `kba`), possession (`otp`, `swk`, `hwk`, `sc`) or inherence (`face`, `fpt`, `iris`, `retina`, `vbm`). Keycloak's AMR mapper sends `["pwd","otp"]` after a one-time code, which `factors` reads as two. `pwd` alone, `pwd` with `pin` (one kind twice), `sms`, `tel`, `mca`, `geo`, `rba`, `wia`, `x509`, a numeric `acr` such as Keycloak's `1`, and values a provider invents never count.
- **Keycloak recipe.** Add the "Authentication Method Reference (AMR)" mapper to the client's ID token. In the browser flow give the username and password step the reference `pwd` and the one-time-code (or WebAuthn) step `otp`, and nothing else any reference. Choose `factors`. Or keep `none` and give the one-time-code step the reference `mfa`, as the 1.3 beta documented. **Never give the password step `mfa` or `otp`**: password-only sign-ins would count.
- **Check that your provider does not send these values unconditionally.** A hard-coded claim mapper (`amr` fixed to `["mfa"]`), or a reference set on a step that does not run a second factor, makes every sign-in count. The OIDC settings page says so beside the select.
- **A class never makes a sign-in passkey-grade.** A passkey-required role still owes a passkey after `["pwd","otp"]` or the REFEDS `acr`; only `fido` or `hwk` in `amr` is passkey-grade, as before.
- **SAML: a passkey sign-in at Microsoft Entra ID now counts as one.** Entra sends every `authnmethodsreferences` value except `multipleauthn` under `http://schemas.microsoft.com/ws/2008/06/identity/authenticationmethod/` (for example `.../authenticationmethod/fido`). Only the bare words `fido` and `hwk` matched, so a real tenant's passkey sign-in was not recognised and a passkey-required role was asked for a local passkey after it. Both spellings match now. Nothing is loosened beyond that: the namespace must be exactly Microsoft's, in lower case, and `multipleauthn` must still be present.
- **API.** `PATCH /admin/settings` accepts `oidc_mfa_profile` (`none`, `standard`, `factors`; anything else is `400 invalid_oidc_mfa_profile`). It is a step-up key and session-read-only: a machine credential neither writes nor reads it. The settings policy lists it, so the count of step-up settings is 29.
- **Rolling back** to a release before this one ignores the setting; no migration.

### OAuth Client and Webhook Changes Are Audited

Creating and deleting an OAuth client, and creating, editing and deleting a webhook, now write to the Audit Log (**Admin → System → Audit Log**), the way issuing and revoking an API key already does. Until now they left no entry.

- **What is written.** Entity types `oauth_client` and `webhook`; actions `oauth_client_created`, `oauth_client_deleted`, `oauth_client_secret_rotated`, `webhook_created`, `webhook_updated`, `webhook_deleted` and `webhook_reapproved` (re-approving a webhook paused by its API key). The actor is the signed-in administrator, or the owner of the API key that changed a webhook. An OAuth client has no edit call, so it has no update action beyond the secret rotation. Renaming its service user on Admin → Users renames the client too, and that rename is not audited (`PATCH /admin/users/{id}` writes no audit entry).
- **In the same transaction as the change.** A client or webhook change whose audit entry cannot be written is not made, and the request fails with a `500`. API key entries are still best effort.
- **No secret and no URL token is stored.** A client's entry holds its name, scopes and service user id, never its secret. A webhook's entry holds the URL's **host only**, its events, whether it is on, its payload format, its ticket filter (ids and priorities) and whether a signing secret is set. An edit that replaces the URL or the signing secret is marked `url_changed` or `signature_changed`; the old and new values are not recorded. An edit that repeats what is stored writes no entry. A re-approval carries the same fields plus `key_linked` (true before if an API key was still tied to the hook, false after).
- **The Audit Log page** offers `oauth_client` and `webhook` in its entity-type filter, and shows a client's name and scopes, or a hook's host and events, as a line on every row of those two entity types (on creates and deletes it is what names the client or hook, since they have no diff).
- **Not covered:** entries are not written for changes made before the upgrade.
- **No migration, no setting.** Rolling back to 1.2.0 loses nothing: the entries stay in the `audit_log` table, which 1.2.0 has no page for, and show again after you upgrade.

### Search Can Include Replies (Migration 000062)

- **Search can include replies.** With "Search replies" on (the default on the ticket list), a search also matches the conversation: a ticket matches when **one** reply holds every word of the search. Words found in different replies do not combine, and neither do words in a reply and in the subject. Words match as prefixes, as they do in the subject and description. A result found this way shows a short excerpt and says whether it came from a public reply or an internal note. The excerpt names no author.
- **Requesters' searches never match internal notes.** Staff and administrators search public replies and internal notes. A requester, and any role the help desk does not recognise, searches public replies only, and never sees an excerpt of an internal note, even on a ticket that matched by its subject. Which replies are searched comes from the person's role on the server. No request parameter or MCP argument can change it: an `include_internal` parameter is ignored.
- **API.** `search_replies=true` on `GET /api/v1/tickets`, and `search_replies` on MCP `list_tickets`, with `q`. It is **off unless asked for**, so every existing request returns the tickets it returned before. A ticket that matched through a reply carries a `reply_match` object (`reply_id`, `internal`, `created_at`, `snippet`). The key is absent for any other ticket. `snippet` is the reply's own text with each matched word wrapped in the control characters U+0002 and U+0003, not HTML. A requester receives `reply_match` too; for them `internal` is always `false`.
- **Migration 000062 adds a column, and the running server fills it.** The migration changes no existing data and takes no time at any size (**about 15 ms with 5,000,000 replies**): it adds a nullable `ticket_replies.body_tsv` column, which rewrites nothing, and a trigger that fills it for every reply written or edited from then on. **On an instance with many replies, reply search is not available for a while after the first start of 1.3.0.** The rest of the help desk is up at once. Once the server is running it fills the column for the replies that already exist, a thousand at a time with a short pause between batches, and then builds two indexes with `CREATE INDEX CONCURRENTLY`, which does not block writes. Until the last index is valid, a search with "Search replies" on is answered from subject, description and ticket number only, and says so (the page shows "Reply search is still being prepared"; MCP `list_tickets` adds a second text block). The job holds one database connection from the pool for the whole time it runs, and a second one during each index build, so on a small host a quarter to a half of the pool is in use until it finishes (the pool has one connection per processor core, at least four). The server log says when it starts ("reply search: filling the search column ...") and when it finishes ("reply search is ready"). Nothing has to be done beforehand; on a very large table, raising `maintenance_work_mem` first is worth doing (below).
  - **Measured** on PostgreSQL 17 in Docker, on a shared Mac that was heavily loaded by other work (load average 20 to 50 on 10 cores), so read the times as upper bounds. Replies were generated English text, 1,235 characters on average, with a few identifier-like words in each. With **1,139,000 replies** (1.3 GB of text) on 200,000 tickets: the migration took about **15 ms**; the fill ran at about **1,100 replies per second** (17 minutes); the two indexes took about **5 minutes** (reply search came on 23 minutes after the start). With **5,250,000 replies** on 1,000,000 tickets: the migration took about **15 ms**; the fill ran at about **700 replies per second** over its first 2.2 million replies (about 55 minutes, while the machine was also running other heavy work); looking over the finished column took 1 minute and the second index 21 seconds. The large index took **47 minutes** with `maintenance_work_mem` at 1 GB; an attempt with the default of 64 MB was 14% done after 16 minutes and was stopped (the machine's load differed between the two, so this is not an exact ratio). As a rule of thumb, plan for the fill to take **15 to 25 minutes per million replies** on shared or modest hardware, and the large index several times as long again on a table too big to keep in memory.
  - **On a large table, raise `maintenance_work_mem` before you upgrade (optional, recommended).** The large index is the slow step and it is much faster with more memory. The server gives its own index builds 256 MB, in a session of their own that is reset afterwards; it only raises the setting, so a larger value that you set is kept. For a table of millions of replies set it higher first, for example `ALTER SYSTEM SET maintenance_work_mem = '1GB'; SELECT pg_reload_conf();` (or in `postgresql.conf`), using the times above as a guide (1 GB took 47 minutes at 5,250,000 replies). Memory is used only while an index is being built, once per build. Take it back down afterwards if you like.
  - **Very large installs: prepare it before you upgrade (optional).** The 1.3.0 image has a command that does the fill and both index builds in the foreground, with progress, so reply search is on the moment 1.3.0 starts. **Run it while 1.2 is still serving:**

    ```
    docker run --rm --network <the network the database is on> \
      -e DATABASE_URL=... <1.3.0 image> prepare-reply-search
    ```

    It needs only `DATABASE_URL`. **Do not put `/app/server` in front:** the image's entrypoint is already the server binary, so the command is the first argument. 1.3.0 refuses to start on an argument it does not know, and says so, rather than start a server that would migrate the database. The command adds the column and its trigger but does **not** record the migration: 1.2 refuses to start on a migration version it has no file for, and is not bothered by the extra column or the trigger (its statements name their columns). Once it has finished, start 1.3.0 as usual: migration 000062 changes nothing, because every statement in it can be repeated, and reply search is already prepared. **Do not start 1.3.0 while the command is still building an index:** the migration's `ALTER TABLE` has no time limit and would wait for the build, holding up the start. Let it finish, or interrupt it. The same command can be run with 1.2 stopped, which is faster, at the cost of the downtime.
    - **Flags:** `--maintenance-work-mem` (default `1GB`; it only raises the setting for the builds, so a larger value you have set stays, and each build prints the value it really uses), `--progress-interval` (default `30s`) and `--batch-size` (default `1000`).
    - **Exit codes:** `0` ready (or already prepared), `1` an error, or an interruption (Ctrl-C or SIGTERM: not a failure, run it again and it carries on where it stopped), `2` bad arguments or flags (`--help` prints the usage and exits `0`), `3` another run, or the 1.3.0 server, is already preparing reply search. Only one can run at a time, and a run that finds another one exits `3` straight away without touching the table.
    - **Locks on a live 1.2 database.** Adding the column and the trigger takes brief exclusive locks on `ticket_replies`, which wait behind open transactions on that table. **A `pg_dump` backup or any other long transaction on `ticket_replies` will delay this step.** The command asks for the locks in short attempts, with a pause between them, so it does not queue ahead of every new reply; it says when it is waiting, and gives up with an error after about six minutes (run it again later, or not during a backup). If the column and trigger are already there it takes no lock at all.
    - The fill and the index build load the database as they do in the background: plan the run for a quiet period.
  - **The fill carries on after a restart.** It reads the table in the order it lies on disk, and a restart starts the walk again from the beginning, skipping the rows already filled. Replicas share one fill: the first to start does the work and the others wait for it.
  - **Extra disk.** The column is stored, so it takes space: on the test text (1.3 GB for 1,139,000 replies) the column took about 1.9 GB, the large index 0.77 GB and the other index 28 MB, taking the table with its indexes from 1.6 GB to 4.9 GB (at 5,250,000 replies from 7.2 GB to 23 GB, the large index being 3.3 GB and the rest the column and the old row versions the fill leaves for autovacuum). Real prose has fewer distinct words than generated text, so expect less, but **allow disk of two to three times your reply text**. The fill rewrites each row once; the old row versions are reused by later writes after autovacuum, but the table file does not shrink afterwards.
  - **What it does to writes.** New replies are never blocked: the fill locks a thousand rows at a time for about a second, and the index builds do not block writes. They do compete for the disk and the processor. In the 1,139,000-reply run, single-row inserts had a median of 2.6 ms before the fill, 2.5 ms during it and 2.1 ms during the index build, and the 95th percentile went from 27 ms to 65 ms during the fill and 23 ms during the build. At 5,250,000 replies, on a machine at a load average of 40 to 85 on 10 cores, the median went from 16 ms to 37 ms and the 95th percentile from 88 ms to 151 ms while the fill ran. After the migration every new reply is also parsed once by the trigger.
  - **Very long replies.** A reply is searched, and excerpted, on its **first 50,000 characters**, which is the limit 1.3.0 puts on a new reply. 1.2.0 had no limit, and Postgres cannot index a megabyte of distinct words, so a longer reply from before the upgrade would otherwise have stopped the fill. Words after the first 50,000 characters of such a reply are not found. If a reply still cannot be indexed, the server leaves its search column empty, writes a log line naming the reply, and carries on.
  - **Limits on every reply search.** It ranks the 2,000 newest matching replies the person may see, so a word that most replies contain does not search a million of them (filters such as status are applied after that cap, so a very common word can miss an older ticket that a filter would have kept); and it runs under a time limit of **five seconds**. If the limit is passed the reply part is dropped and the request is answered from subject, description and ticket number, with the same notice as above. Measured at 1,139,000 replies, 50 results, staff searching every ticket: a word in 30% of replies took 0.31 s, in 10% 0.64 s, in 1% 0.55 s, in 0.1% 0.53 s and in 1 in 25,000 0.25 s, against 0.23 to 0.27 s for the same searches with replies off. Without the cap, the word in 10% of replies took 17 s. At 5,250,000 replies and 1,000,000 tickets on this overloaded machine, the ticket search alone took 0.9 to 2.9 s for common words, a reply search for a word in 0.1% of replies or fewer took 1.4 to 1.9 s, and one for a word in 1% or more did not finish inside the limit (then 2 s, now 5 s) and was answered from ticket text (4.9 to 7.9 s in all with the 2 s limit, because the answer is then computed again without the reply part; with 5 s expect about 5 s plus the ticket-only search, which was not re-measured). **So at millions of replies a very common word can take up to about 5 seconds before the search falls back to ticket text only.** The capped reply part alone took 27 s here: it read about 89,000 pages and the machine could not keep them in memory. It is bound by memory and disk, so size the database server's memory to your replies.
  - **Every ticket list has a time limit too.** A list statement, with or without search text, stops after five seconds and answers `503 list_timeout`. One account runs two lists at once from a browser and one through API keys and connected apps (REST and MCP together); more wait their turn, up to 20 for at most ten seconds. **A script that asks for many pages at once now gets them one after another**, and more than 21 sent at once for one account get `503` for the extra ones.
- Rolling back to 1.2.0 drops the column, its trigger and its indexes and loses no data: see *Rolling Back to 1.2.0*.

### Dark Mode (#709)

The help desk has a dark theme. Each person chooses **Light**, **Dark** or **Match my device** (follow the browser's own light or dark setting, and change with it at sunset). **Every existing account starts on Match my device**, so someone whose computer is set to dark sees the dark theme after the upgrade, and everyone else sees what they saw before. Nobody is asked anything and the post-upgrade wizard has no step for it. There is no administrator setting: it is a personal preference.

- **Where to change it:** the three icons at the bottom of the sidebar (and of the phone menu), beside **Sign out**; or **Your account → Appearance**, which shows the three words. On the sign-in, sign-up, guest and password pages (before anyone is signed in) the same switch is in the top right corner.
- **It follows the person.** The choice is saved to the account (`users.theme`), so it applies on every device. When someone signs in, **the account's value wins** over whatever that browser was showing.
- **The sign-in page remembers the last choice on that browser** (a `ghd.theme` entry in the browser's local storage; it is the only thing stored there for this). It is what the pages before sign-in use, so the screen does not flash the wrong colours, and signing out does not change it. A shared computer therefore shows the last person's choice on the sign-in page; it reveals nothing else about the account.
- **Emails, attachments and exports are not themed.** Emails are drawn by the mail client in the colours they have always had; the **image (PNG) export of a Report is always the light version** whichever theme is on screen, so it prints the same; CSV exports and attachments are unchanged. The preview of an email template (Admin → System → Email → Templates) shows the email as it will be sent, in its own colours, on a dark page too.
- **Light looks very nearly as before, with a few small changes** made so that every text colour reaches the 4.5:1 contrast of WCAG AA in both themes: cards, inputs and outline buttons are now white (they were meant to be; their styles did not apply until this release); ghost buttons get a light gray hover; focus rings are a lighter blue; small gray hint text, red error text and green status text are one shade darker; the yellow warning badge now has dark text. Status colours an administrator chose (Admin → Statuses) are shown exactly as chosen in light; in dark their text is lightened until it reads, and the dot keeps the colour inside a thin ring.
- **API (additive):** `PATCH /api/v1/me/appearance` with `{"theme": "light" | "dark" | "device"}` (a signed-in person only; API keys and OAuth clients are refused, as for the other `/me` settings) answers with the person's `/me` record, and `theme` is now a field of every user the API returns (`/me` and the sign-in answers). A value other than the three is refused with `400 invalid_theme`. Changing it is not written to the audit log.
- **Migration `000071`** adds `users.theme` (`text NOT NULL DEFAULT 'device'`, with a CHECK for the three values). A constant default is a catalogue change: **no table is rewritten**, so it is quick and safe on a running instance. Its down migration drops the column; see *Rolling Back to 1.2.0*.

## Changed behaviour

### A Security Setting That Cannot Be Read Is Enforced Strictly

A stored security setting that cannot be read is never treated as off or empty. This includes values of the wrong type that 1.2 accepted, such as `null`.

1.2 also accepted a switch sent to the API as the text `"true"` or `"false"`, and read both as off. 1.3 reads the text as what it says, **so multi-factor authentication or Require SAML stored as `"true"` is on after the upgrade**. Self-service sign-up and open registration stored as `"true"` stay off, as in 1.2, and are listed in the security warnings: an upgrade never opens sign-up. The settings pages always sent real booleans, so only a script or another API client can have stored text.

| Setting | While it cannot be read |
|---|---|
| Multi-factor authentication, Require SAML, signed SAML requests, staff ticket scope | On |
| Self-service sign-up, open registration | Off |
| Roles that need multi-factor authentication or a passkey | Every role, administrators included |
| Allowed email domains | Sign-up and single sign-on are refused |
| Trusted networks | Nobody is exempt |
| Allowed attachment types | Nothing is allowed |
| Scan policy | `required` |
| Scanner address | Uploads are refused |
| API key maximum lifetime | 1 year |
| Password reset grace period | 1 day |

The security warnings name each such setting. Save it again to repair it.

**If an administrator cannot sign in**, run `docker compose exec app /app/server unlock <email>` on the server. Sign in with the printed password, enrol an authenticator app if asked, then save the settings again. Unlocking an administrator also takes administrators off the list of roles that need a passkey, whether or not the list can be read, so no passkey device is needed. The command says so and records the old and new list in the audit log. Put the requirement back once the administrator has a passkey.

### Status Colors and the Site Name Are Checked

A status color must be empty, `#rgb` or `#rrggbb` when you set or change it (`400 bad_request`); a color saved before stays until you change it. The site name can no longer hold control, zero-width or text-direction characters (`400 invalid_site_name`). A stored name with one keeps working until the settings that include it are saved.

### Only So Many Passwords Are Checked at Once

Password checks use at most half the processors for sign-ins and a quarter for people already signed in. A sign-in that cannot be checked within 5 seconds answers `503 sign_in_busy` with `Retry-After`. One address may hold at most a quarter of the sign-in turns; networks listed under **Trusted networks** (System → Authentication) never wait. During a flood of sign-ins, some real ones get that answer and must try again, so put a per-address limit on `POST /api/v1/auth/local/login` at your reverse proxy.

### Uploads Are Limited and Keep Free Disk Space

A reporting account may upload 20 files an hour (staff are not limited), and any account two at a time; a script that uploads in parallel for one account slows to two. A further upload waits up to 30 seconds for its turn, so next to large uploads it can be answered `429`; retry after the `Retry-After` time. Uploads stop while less than 1 GiB is free on the attachment disk, or a tenth of a disk under 10 GiB, and administrators see why: **an instance whose disk is already below that loses uploads at the upgrade.** File names may no longer hold a zero-width space or a text-direction mark.

### Ticket Mail Is Retried for About a Day

Ticket mail that cannot be sent is now retried for about 24 hours instead of about one. After an outage of hours, the mail still inside its day arrives when the relay is back, and the email warning stays up while mail is waiting. Signup and password-reset mail and webhooks keep the hour.

Ticket mail (and the CSV import's account-created mail, which is retried the same way) that was given up on can be sent again: an administrator sees it under **System, Email** for the 30 days it is kept, with a **Send again** button.

### Settings Are Now Pages Under System (#674)

The settings page is now eight pages in the sidebar under **System**, and Email Templates is no longer a separate page under Integrations: it is the **Templates** tab of **Email**. Nothing else moves. No setting, default, stored value or API changes, and there is no migration.

| Old tab | Now |
| --- | --- |
| General | **General**: Tickets, Ticket lifecycle and Updates. **Guest Access**: Submissions. **Privacy**: Ticket visibility, Available queue, Audit log and Privacy. |
| Branding | **Branding** |
| Authentication | **Authentication** |
| Features | **Features**: SLA. The SLA alerts switch moved to **Email**. |
| Email | **Email**: Notifications (staff email about tickets, and SLA alerts) and Templates. |
| Attachments | **File Attachments** |
| Email Templates (under Integrations) | **Email**, Templates tab |

- **Old addresses redirect.** `/admin/settings` opens **General**. `/admin/email-templates`, with or without `?t=<name>`, opens the Templates tab with the same template. Bookmarks keep working.
- **Each page saves only its own changes.** Save changes sends the settings you changed on that page and nothing else. If you leave a page with unsaved edits, a "Leave without saving?" dialog asks first: choose Stay to keep editing, or Leave without saving to discard them. (Reloading or closing the tab gets the browser's own prompt instead.)
- **The Audit Log item in the sidebar** still opens the audit viewer at `/admin/audit`. The audit settings are on **Privacy**.
- **Authentication has six tabs (#885).** **General** (Allowed email domains, Multi-factor authentication, Passwords, Trusted networks, Registration), **SAML**, **OIDC**, **API** (API keys), **AI / MCP** (AI assistants, the connections switch and its return-address list) and **Connected Apps**. Each tab has its own address: `/admin/settings/authentication/saml`, `…/oidc`, `…/api`, `…/mcp` and `…/connected-apps`. `/admin/settings/authentication` is General, so a bookmark made for SAML opens General and needs one more click. The OIDC form's button is now **Save OIDC config**, and leaving the SAML or OIDC form with typed, unsaved text asks first.

### Admin Pages Grouped Into People, Tickets and Integrations (#594)

In the sidebar, Admin now holds three links, **People**, **Tickets** and **Integrations**, followed by **System** as before. Each opens a page whose sections are tabs: People has Users, Groups and Roles; Tickets has Categories, Statuses, Tags, Custom Fields, Canned Responses and Routing; Integrations has API Keys, OAuth Clients and Webhooks. Every page keeps its address, so bookmarks and links keep working, and nothing else changes: no setting, permission or API, and no migration. On a phone you can move between the pages of a hub with the tabs, without opening the menu.

### The Server Refuses Command-Line Arguments It Does Not Know

**The server binary used to ignore any command-line argument it did not recognise and start anyway. It now prints the commands it has (`reset-factors`, `unlock`, `prepare-reply-search`, `rotate-secrets`, `adopt-secrets-key`, `unseal-secrets` and `email-twins`, which lists address twins and, with `rename` or `retire`, resolves one) and exits with status `2`, without starting.** If your container or service definition passes extra arguments to the server (a `command:` or `args:` line, a leftover flag, or `/app/server` repeated after the image's own entrypoint), remove them: the server is configured by its environment, and the only arguments it takes are those commands. This is so that a mistyped command, such as `docker run <image> /app/server prepare-reply-search`, cannot start a full server that migrates the database. A container with no arguments is unchanged.

### Custom Fields: Order, Deactivation and Where a Field Appears (#603)

- **Field order changes on upgrade.** On both the new-ticket form and the ticket page, fields are grouped by level: the category's first, then the type's, then the item's. Within each level they are sorted by field number (`sort_order` on the definition), then by name.
  - On the new-ticket form, the order within each level changes from the order the fields were attached to the field number.
  - The ticket page used to show one list sorted by field number. It is now grouped by level.
  - **An install where every field has number 0 becomes alphabetical within each level.** To set an order, drag the fields on **Admin → Custom Fields**.
- **The attachment `sort_order` is ignored.** The assignment routes still accept, store and return it, so no caller breaks, but nothing orders by it. No data is changed.
- **Deactivated fields no longer appear on the new-ticket form**, and nobody can change them, a clear included: `PUT /tickets/{id}/custom-fields` answers `400 bad_request`, and on ticket creation the value is dropped and reported in `warnings`. A value already stored still shows, read-only, on the ticket. A deactivated field with no value is not shown. The Custom Fields page hides deactivated fields unless **Show inactive** is on (the API list still includes them). Reactivating restores the field as it was.
- **A field attached at more than one level is shown once**, at its most specific level (item over type over category), with that level's settings. The API now refuses a new overlapping attachment (`409 conflict`; see *#626* under Breaking changes). One already saved stays, and the most specific still decides.
- **Staff now see empty fields** on the ticket page: every active field the ticket has, and every deactivated field that holds a value. Requesters see fields that hold a value. Guests see none.
- **`PUT /tickets/{id}/custom-fields` writes all entries or none.** One refused entry now writes nothing from that request. A request in which two keys spell the same field id (upper and lower case, say) answers `400 bad_request` ("field_def_id is listed twice") instead of keeping one of them. The ticket page sends only the fields that changed.
- **`GET /tickets/fields` returns one entry per field,** at its most specific level, in the order above. `field_def.sort_order` now carries the field's real number; it used to be 0 in this response.
- **"Required on new-ticket form" is now enforced by the server for every caller** (see *Custom Fields: The API Now Enforces Required Fields and Three More Rules (#626)* under Breaking changes).
- **Migration 000059** adds the nullable column `custom_field_defs.retired_options`. No row is rewritten. See *Retiring and Deleting Custom-Field Options (#603)*.

### Follow-ups of Closed Tickets: Eight Limits Fixed (#625)

Follow-ups of closed tickets (#349) shipped in the betas with eight recorded limits. All eight are fixed in 1.3.0. The eighth: **a follow-up now carries its original's custom-field values.** For staff and administrators (REST `POST /tickets/{id}/follow-up`, MCP `create_follow_up`) every value whose field applies to the follow-up's category, type and item is copied. For a requester (an account holder, or a guest through their link) only the fields the new-ticket form shows are copied, so a field the form hides from requesters is not handed to their new ticket. A value the field no longer accepts (a retired option, a limit lowered since, a deactivated field) is left out. The copy is **not atomic with the follow-up**: it runs after the follow-up is committed, and if it fails (a database fault) the follow-up stands without its values and the failure is only in the server log. It is not retried. A follow-up is still not held to the required-field rule (see *Custom Fields: The API Now Enforces Required Fields and Three More Rules (#626)* under Breaking changes), but it now usually satisfies it, because it carries the values.

- **A hand-made link no longer uses up a requester's one follow-up.** Until now any `parent_child` link out of a closed ticket counted, so a staff member who linked a closed ticket as the parent of another ticket refused the requester's follow-up. The link row now says whether the follow-up action made it (`follow_up` on `GET /tickets/{id}/links`), and only such a link counts. **Migration `000064`** adds the column and marks each existing `parent_child` link as a follow-up only when both tickets belong to one requester (the same account, or the same guest address), which every real follow-up does. A hand-made link between different people's tickets is not marked, so a requester it used to refuse can now open a follow-up, and the closed ticket's page never names another person's ticket. It is quick: a catalogue change, then an update of the `parent_child` rows only.
- **A guest's follow-up has its own mail.** It said "We have received your ticket", for a ticket the guest did not file. It now says "We have opened a new ticket to follow up on your earlier one", with the new tracking number and a working link. It is a new editable template, **Follow-up ticket opened**, on **Admin → System → Email → Templates**, so wording an administrator changed for "Ticket received" does not reach it. A new template starts at the shipped text; edit it if you edit the others.
- **The follow-up button goes once it has been used.** The single-ticket read of a closed ticket gains `follow_up` (`{id, tracking_number}`), and the guest ticket read gains `has_follow_up`. The ticket page shows a requester the link to the follow-up instead of a button that would be refused; a guest is told one exists and to look for the mail. Both are new keys, so a client that ignores unknown keys needs no change.
- **A follow-up of a ticket whose reporter's account was deleted is `409 reporter_deleted`**, not `400 bad_request`. A script that matched the 400 will see a 409 with a new code, and a message that says to restore the account or open a new ticket.
- **A lost double-submit no longer takes a tracking number.** The number is drawn after the locked check for a requester's one follow-up, so the request that loses the race takes none. A number can still be lost to a rollback or a retried transaction, which is what a sequence does.
- **Expired guest links are deleted.** An hourly sweep removes guest tokens past their thirty days. They already did nothing once expired; this stops a closed ticket collecting one row for every mail sent on it.
- **Staff and administrators get the reply box on a closed ticket**, with the words "Replying does not reopen this ticket". The API always allowed a reply, a note or an attachment there; the page hid the box.

### Reopening a Ticket (#464)

A reopen is any move from Resolved or Closed back to an open status: a requester's reply on a Resolved ticket (an account holder, or a guest), a status change by staff or an administrator (`PATCH /tickets/{id}`, or MCP `update_ticket_status`), and `POST /tickets/{id}/reopen`. Until now a reopen changed the status and nothing else. It now does five things, all in the same transaction as the status change:

- **The ticket is flagged.** `reopen_count` (new on the ticket JSON for staff and administrators only, omitted when 0, never reset) counts reopens, and staff and administrators see a **Reopened** badge on the ticket and in the queue while the ticket is open. It goes away when the ticket is resolved again. Tickets reopened before the upgrade start at 0.
- **The priority goes up one level on the first reopen only** (low, medium, high, critical; critical stays). This is a behaviour change on an existing action: a ticket that used to keep its priority through a reopen now gets a `priority_changed` entry and a new priority, and can match a different SLA policy. Later reopens do not raise it again.
- **The SLA starts over**, on every reopen (the priority rise is the first reopen only). The earlier record is kept, the ticket shows the **SLA restarted** badge (staff and administrators), and the audit log gets `sla_restarted`. Nothing happens to the SLA while SLA tracking is switched off. Before this, a reopened ticket kept its old record, which could already be met or breached.
- **Staff are emailed**: the assignee (under *Activity on tickets I'm assigned to or follow*), the assigned group's members (under *My groups' tickets*, only while nobody personally holds the ticket, as for a reply) and the ticket's followers (under the activity switch, whoever holds it), once each, and never the person who reopened it. A group member of a held ticket hears about a reopen only if they follow it. The administrator's overrides apply. On an upgraded install nobody receives these until an administrator turns staff email on under Admin → System → Email → Notifications.
- **A status change out of Resolved or Closed is now audited as `reopened`** beside `status_changed`, and **raises the `ticket.reopened` webhook event**, which it did not before. A webhook subscribed to `ticket.reopened` will see it for those changes as well as for a requester's reply and `POST /reopen`.

- **A priority change can no longer undo a restart.** If a ticket's priority is moved to one with no SLA policy and later to one with a policy, the new SLA record resumes from the clock it left, or from the ticket's last reopen if that is later (it used to start from the ticket's creation, which could erase a restart). A reopen is remembered as a restart point even when it lands on a priority with no policy. The older record's met and breach marks are not copied. A ticket that never had an SLA record still starts from creation.


Database migration `000047` adds `tickets.reopen_count` (an integer, default 0), `last_reopened_at` and `paused_seconds_at_last_reopen`. It is safe to apply on a running instance.

### MCP `add_reply`: Public Replies Now Email the Requester

**Behaviour change.** Until now a public reply posted through the MCP `add_reply` tool was saved but never emailed to the requester, although DESIGN.md says it is and the REST reply does it. From 1.3.0 it is: the guest's address (with a guest link) or the reporting account's address, the same as a REST reply.

- Anything you have connected over MCP, including AI agents, can now send mail to your customers. Review which credentials have `tickets:write` before upgrading.
- Internal notes (`internal: true`) still send nothing.
- MCP has no `notify_customer` switch; a public reply always notifies. Use an internal note for anything that should not reach the requester.
- **REST change, staff and administrators only:** a staff member or administrator who replies publicly on a ticket they filed themselves is no longer emailed a copy of their own reply. Before, they were. This applies over REST and MCP. Webhook subscribers see it too: the reply event's `reporter_email` is empty in that case.
- **Unchanged for requesters:** an ordinary user replying on their own ticket still gets the email copy, as before. Replies on other people's tickets are unchanged.

### One Change, One Event: Webhooks and Staff Email (#506)

A change to a ticket is now **one event**, written to the notification queue in the same database transaction as the change. Before, each field changed was its own event, announced after the change had committed; a crash in between lost the notification. No migration, and no setting to change.

**Webhook receivers**

- **One delivery per change, per hook.** A hook subscribed to `*`, or to several names, used to get two or three deliveries for one click (a `PATCH` of status, assignee and priority; a reopen; a reply that reopens). It now gets one, with `X-GHD-Event` and `Type` set to the first name, in this order, that the hook subscribes to: `ticket.created`, `ticket.reopened`, `ticket.resolved`, `ticket.closed`, `ticket.status_changed`, `ticket.assigned`, `ticket.priority_changed`, `ticket.classified`, `ticket.replied`, `ticket.note_added`, `ticket.linked`. A hook subscribed to a single name is told that name, with the body it always had.
- **A receiver that switches on `Type` can miss a kind.** The body does not list the other kinds. A requester's reply that reopens a ticket arrives as `ticket.reopened` only, so a receiver that handles just `ticket.replied` will not see that reply. If you need more than the label, read the ticket through the API by `TicketID`.
- **The same status move has the same names from every door.** A move into Resolved is `ticket.status_changed` and `ticket.resolved`; into Closed, `ticket.status_changed` and `ticket.closed`; out of Resolved or Closed into an open status, `ticket.status_changed` and `ticket.reopened`. So `ticket.status_changed` now also fires for the Resolve button, the Close button, the auto-close and a requester's reopening reply, and `ticket.resolved` and `ticket.closed` now also fire for a `PATCH` of `status_id`.
- **New events:** `ticket.priority_changed` and `ticket.classified` (category, type or item). A hook subscribed to `*` starts receiving them. Neither body has a `Payload`; read the ticket by `TicketID`. They can be selected in Admin → Webhooks and are in the `WebhookEvent` enum.
- **A status change to the status the ticket already has announces nothing about status, and records nothing** (no history row, no audit entry). 1.2.x sent `ticket.status_changed` for it. That holds for a `PATCH` or an MCP `update_ticket_status` that repeats the current status, Resolved included: a `PATCH` that repeats Resolved and assigns someone sends `ticket.assigned` only, and the guest is not mailed or given a new link. Only the Resolve button on an already-Resolved ticket, with new notes, is still a resolution: it sends `ticket.resolved` only.
- **The body is unchanged**: ids only, as before. No tracking number, no kinds, no version flag.
- Chat and Jira messages include reply text only for a hook that subscribes to `ticket.replied` (or `*`), and Jira includes the ticket's status name only for a hook that subscribes to a status event (`ticket.status_changed`, `ticket.resolved`, `ticket.closed` or `ticket.reopened`); a hook on `ticket.reopened` alone gets its Reopened message without the reply, as in 1.2.x. Internal notes are never included.
- Chat and Jira formats add one line under the headline naming the change's other kinds ("Also: assigned, priority changed"), but only kinds that hook subscribes to; a hook subscribed to a single name gets no such line. Jira gains an optional `also` key under the same rule.
- Rows queued before the upgrade are delivered as they were.
- **Chat messages for `ticket.priority_changed` and `ticket.classified`** are headed "Priority changed" and "Reclassified". They name no value (no priority, category or type name).
- **A routed new ticket's `ticket.assigned` delivery names no actor** (`ActorID` is null), as in 1.2.x: routing is the system's act, not the creator's. The `ticket.created` delivery for the same ticket still carries the creator. A hook subscribed to both is told `ticket.created`, with the creator.

**Ticket behaviour**

- **`PATCH /tickets/{id}` is all or nothing.** The status, assignee, classification and priority are applied in one transaction. A refusal partway through now leaves the whole request unapplied; before, the steps ahead of it were already saved.
- **Auto-assignment happens in the create's transaction.** A new ticket is announced once, as created and assigned.
- **An assignment that changes nothing announces nothing (changed from 1.2.x).** Assigning a ticket to the user and group it already has, or clearing an already-unassigned ticket, used to send `ticket.assigned` and the assignee's email again. It now sends neither, as with a same-status or same-priority change. The audit entry for the request is still written, as it is for a same-status move.
- **Reclassifying announces `ticket.classified`**, and a priority change announces `ticket.priority_changed`. Reclassifying still writes no audit entry.

**Staff email**

- Who is mailed is decided by the server when it first picks the change up, a moment after the commit, not on the request. At most one mail goes to any address in one change (compared without case); when a guest's address is also a staff member's, the staff mail is the one sent. A person who qualifies for several reasons in one change gets one mail: the first of assigned, reopened, requester replied whose switch is on. Mail queued before the upgrade is sent as it is.
- **A failed lookup of a ticket's followers or of a group's members retries the whole change.** Before, the mail to those people was dropped without a retry, and only a failed read of staff accounts was retried. Nobody is mailed from a partial answer, so a retry does not mail anyone twice. A lookup that keeps failing holds back every mail for that change, the requester's included: the change is tried 8 times in all over about an hour, then the row is marked failed. The error in the log is "staff email: could not work out who to notify".
- **A slow split can no longer send the same mail twice.** If working out who to mail took longer than the 5-minute claim, a second worker could split the same change again after the first one's mail had gone out. The second now finds the change already taken and queues nothing.
- A guest may get a different template: the first of created, reopened, resolved, replied, status changed that the change carries. A `PATCH` to Resolved now says "We have resolved", and a status change that reopens says "We have reopened".

### Webhooks: failed deliveries are retried (#448)


A delivery that fails with a connection error, DNS or TLS failure, timeout, 5xx or 429 is tried again, 30 seconds doubling to an hour, 8 attempts in all. A `Retry-After` header from the receiver is honoured up to an hour. A blocked (internal) address and any other status, such as 400 or 404, are not retried. If you change a hook's URL, deliveries still waiting for the old address are dropped, and so are deliveries waiting for an event the hook no longer lists.

Every delivery now carries two headers: `X-GHD-Delivery`, a UUID that stays the same across the retries of one delivery (use it to drop a repeat), and `X-GHD-Event`, the event name. The signature headers are unchanged.

(Beta only.) A hook is no longer sent an event again because another hook's delivery could not be queued, or because the worker restarted after queueing: the rows are queued and the fan-out row taken in one transaction. A delivery sent but not recorded before a restart can still arrive twice, so keep dropping repeats by `X-GHD-Delivery`.

### Writes That Used to Announce Nothing (#630)

Five writes changed a ticket and told nobody: removing a link, uploading an attachment, following, unfollowing, and the bulk unassignments when a user is deleted. Each now raises its event in the same database transaction as the change, as every other ticket event does. No migration.

**If you have a webhook on "All events" (`*`), or one with an empty event list, read this.** It starts receiving two new events:

- **`ticket.unlinked`**: a link was removed. Sent for the ticket the link was on (the source), like `ticket.linked`. `Payload` has `target_id` and `link_type`. No email.
- **`ticket.attachment_added`**: a file was uploaded to a ticket, by staff, the requester or a guest. `Payload` has `attachment_id`; read the ticket through the API for the file's name and size. **No email is sent for an upload**: a file usually comes with a reply, which already mails. An upload and a reply sent with it are two deliveries.
- **Deleting a user now sends `ticket.assigned`**, one delivery per open ticket that moved, with the deleting administrator as the actor. 1.2.x and the earlier 1.3 betas sent nothing. A group delete moves no ticket now, so it sends nothing (see *A Group That Tickets Use Can No Longer Be Deleted*). **No staff email goes out for these**: nobody is told "assigned to you" about a ticket nobody assigned to them. The follow that goes with a deleted user's assignment is announced as `ticket.unfollowed`, below.

If a receiver switches on the event name and treats an unknown name as an error, it will now see these. To keep a hook as it was, list the events it wants by name in Admin → Webhooks instead of "All events".

**Opt-in only: `ticket.followed` and `ticket.unfollowed`.** A hook receives these **only if it lists them by name**. "All events" does not include them, and neither does an empty list: who follows a ticket is personal, and the audit of follows is hidden from staff by default. In Admin → Webhooks they are in their own group under the event list and can be ticked together with All events. `Payload` has `user_id`, the person's id and never their name; look them up through the users API. No email is sent. A follow that was removed because the ticket was reassigned, or its follower deleted, is announced too, as an unfollow riding on the reassignment's own delivery: a hook that lists `ticket.assigned` and not `ticket.unfollowed` is told only `ticket.assigned`, with the body it always had. A hook that lists both (or `*` and `ticket.unfollowed`) is still told `ticket.assigned`, since that is the first name it subscribes to, and that body also carries `Payload.user_id`, the person who unfollowed.

**`reply_id` on replies and notes.** The raw body of `ticket.replied` and `ticket.note_added` now has `Payload.reply_id`, so a receiver can tell which reply a delivery means. It is an id; the text is still not sent. Hooks that read only the keys they know are unaffected.

**Other behaviour.**

- Removing a link that does not exist still answers 204 and announces nothing.
- Adding and removing a link each write an audit entry (`linked`, `unlinked`) on the source ticket. Links made before the upgrade have none.
- History and Redeliver list and replay the new names. A hook that no longer lists `ticket.followed` or `ticket.unfollowed` by name is refused a replay (`409 webhook_not_subscribed`), even if it is on "All events".
- Chat and Jira messages are headed "Unlinked from ...", "Attachment added", "Ticket followed" and "Ticket unfollowed". They name no file and no person.
- The new names are in the `WebhookEvent` enum in `docs/api/openapi.yaml`.

**Rolling back.** There is no migration and nothing is stored that needs undoing. A hook that lists one of the new names keeps it in its list; an older version never sends those events.

### Admin API: data left behind, half-applied edits and path checks (#419)

Scripts and API keys that call the admin API can see these changes. Nothing needs doing in the admin UI.

- **Deleting a category, type or item also deletes its custom-field assignments** (a category's include those of its types and items). They used to be left behind, pointing at a record that no longer existed. Assignments left over from deletes made on earlier versions are removed once by migration 000039 (those whose category, type or item no longer exists); it cannot be undone, and the rows it removes pointed at nothing.
- **Deleting a group that a ticket holds is refused**, so no ticket loses its group. A group no ticket holds is deleted with one `group_deleted` audit entry, in the same transaction as the delete.
- **`PATCH /admin/users/{id}` checks every field before it writes any.** `{"disabled": true, "email": "bad"}` answers 400 and leaves the account enabled; it used to disable the account, end its sessions and then answer 400. The same goes for an email another account holds (409) and a change that would remove the last active administrator (400): both are refused before anything is written, where `{"reset_mfa": true, "role": "user"}` on the only administrator used to clear their factors and then answer 400.
- **The last administrator who can sign in cannot be disabled, demoted or deleted** (400), even when other administrators exist. An administrator with no password, whose single sign-on is not set up or not working, no longer counts. The way back from the server, `unlock <email>`, is never refused for this.
- **Soft-deleted accounts answer 404** to `PATCH /admin/users/{id}` (for any body, `{}` included, which used to answer 200 with the deleted record) and to `POST /admin/users/{id}/password` (which used to set the deleted account's password and answer 204).
- **The body is checked before the account** on the password reset and on PATCH: a session's malformed body answers 400 before the account is looked at (404 for a deleted one). Before, an API key aimed at an administrator or a deleted account got 403 or 404 before its body was looked at, while a session got the 400. In 1.3.0 an API key or OAuth client never reaches these checks: the router refuses it first (403 `insufficient_scope` for every administrator's key minted today, `session_required` for a key stored with the legacy `users:write` scope, `forbidden` for a staff member's key and an OAuth client).
- **Mismatched ids in a URL answer 404.** `/categories/{id}/types/{typeId}` (PATCH, DELETE), the item routes under it, and all nine custom-field assignment routes now require every id to exist and to belong to the one before it, and an assignment to belong to the scope in the path. Before, only the deepest id was read, so a wrong parent id was ignored. Creating an assignment for a category, type or item that does not exist answers 404 (it used to store an assignment for nothing), and listing the items of an unknown type, or the assignments of an unknown category, type or item, answers 404 (it used to answer an empty list).

### Answers that now say something different (#421)

The rest of the #421 changes to scripts and integrations change what an answer says.

- **A NUL character in free text is `400`, not `500`.** A NUL (or invalid UTF-8) in a ticket's `subject`, `description`, `guest_name` or `guest_phone`, or in a reply `body`, reached Postgres, which refuses it: a `500`, and for a create a tracking number already taken, so a gap in the numbering. It is now `400 bad_request` naming the field, before anything is written. Nothing else changed: every other character (tabs, newlines, escape codes) is accepted and stored as given, as before.
- **A NUL (or invalid UTF-8) in a value that is looked up, filtered or written gets the route's usual answer, not a `500` with an error in the log.** A value Postgres cannot store names nothing, so a lookup is a miss, and a filter, a name or a field value is refused; nothing is queued. Outside `PATCH /admin/settings` (below), in a JSON request body a value that is not UTF-8 is stored with U+FFFD in place of its bytes, as the route always did (a value in a query string, such as a passkey name, is refused instead), and a lone surrogate escape gets the same answer: a probe of each admin write with a raw invalid byte or a lone surrogate answered `201` (category, group, custom field, SLA policy, status, canned response) or `200` (`PUT /admin/oidc`). Per route: `POST /auth/oauth/token` with a `client_id` that holds one is `401 invalid_client` (Beta only: 1.2 answered any lookup error that way already); a ticket id or tracking number in `/tickets/{id}` and its subroutes, and in MCP, is `404` or the MCP not-found answer (From 1.2 for the lookup; the MCP wording is Beta only); `q` on `GET /tickets` and MCP `list_tickets` is `400 bad_request` (From 1.2), and `requester` on them is `400` (Beta only); `q` on `GET /tags` is `400 bad_request` (From 1.2; a `q` that is not UTF-8 is still `200`, as before); `display_name` on setup is `400 bad_request` (From 1.2), and on verify-email it is `400` (Beta only); the same display-name check refuses with a `400` `POST /admin/users` and `PATCH /admin/users/{id}` (From 1.2: 1.2 faulted on a NUL there too), and an OIDC sign-in whose `sub` claim or name claim holds a NUL is sent back to the sign-in page with `invalid_id_token`, whether it would create, adopt or refresh an account, before any other check of the sign-in (From 1.2, where it was a `500` `internal_error`; in the Beta every path but a new account with a NUL name answered `/login?error=internal_error`), and so is a re-authentication (Beta only); the first category's name on setup is `400` (Beta only); `notes` on resolve and a tag `name` are `400` (From 1.2); `resolution_notes` on a duplicate link is `400` (Beta only); a guest form's custom field value is `400` and nothing is filed (guest custom fields are 1.3.0 features); a staff create with a NUL in a custom field value is `400` and files nothing, where 1.2 filed the ticket and dropped the value silently (From 1.2); MCP `create_ticket` with one is a tool error and files nothing (Beta only: MCP had no custom fields in 1.2); a value that is not UTF-8 cannot arrive, since the JSON decoder replaces its bytes with U+FFFD and the value is stored with that character, so it is never reported as `not_saved`; `PUT /tickets/{id}/custom-fields` is `400` for a NUL (From 1.2: 1.2 answered `400` with the database's error text); an administrator's write of a category, type, item, group, custom field, SLA policy, status or canned response with a NUL in a name, description, option, colour or body is `400 bad_request` (From 1.2); `PATCH /admin/settings` with a NUL, or a string that is not UTF-8 or holds a lone surrogate escape, in any string of any value is `400 bad_request` and writes nothing, where 1.2 answered `500` and could already have written the keys before it (From 1.2; a secret key such as `oidc_client_secret` was stored in the Beta, and is now refused); `PUT /admin/oidc` with one in `issuer_url`, `client_id` or `client_secret` is `400` and saves nothing (From 1.2; the secret was saved in the Beta); a passkey `name` with a NUL or bytes that are not UTF-8 is `400` before the challenge is taken, so the same answer finishes with a good name (Beta only: passkeys are new in 1.3.0); `POST /guest/resend` stays `202`, and no longer logs an error or queues anything (Beta only).
- **`GET /api/v1/auth/providers`** is served as `application/json` (it had no content type). `oidc` and `saml` now mean "loaded and working", not "switched on": an identity provider that did not answer shows `false`, and SAML shows `true` whenever it is loaded, whatever `saml_enabled` says. `local` is still always `true`; the new `local_admin_only` is `true` when `saml_enabled` limits password sign-in to administrators.
- **`GET /api/v1/admin/oidc` and `/admin/saml`** gain `live`. `configured: true, live: false` means "saved, not working". `configured` is unchanged. (For OIDC, `live` also needs the loaded provider to have been built from the saved settings: see *OIDC: an https issuer, a save that must load, an hourly retry, and the redirect URL*.)
- **`GET /api/v1/auth/signup/status`**: `open_registration` is now what is in force, so it reads `false` when an allowed-domains list limits signup, even with the open-registration setting on. The new `restricted_by_domain_list` says why. Who can sign up is unchanged.
- **`Retry-After` on a `429`** from the sixty-second login, signup and guest limits is now the seconds left in the refused key's own window (1 to 60) instead of always 60. The MFA lock says the time left on the lock (it said 900).
- **A server crash inside a request** answers the JSON `500 internal_error` body instead of an empty body.
- **Passkey sign-in and registration (`.../passkey/finish`, `.../register/finish`)** answer `500` when the server cannot write the session (they said `400 no_challenge`), and refuse a body over 64 KiB with `413 too_large`.
- **`POST /api/v1/me/mfa/enroll/confirm`** answers `500` when the server cannot save the factor (it said `400 invalid_code`). A wrong code and an enrolment that was never started are still `400 invalid_code`.
- **`POST /api/v1/guest/resend`** accepts an empty body (it was `400`). Malformed JSON is still `400`.
- **`DELETE /api/v1/tickets`** is `405` as before. Its `Allow` header carries `GET` and `POST` as two header lines, which is what the server always sent; clients that read only the first line saw `GET`.

### Rate Limits Are Kept in the Database (#621)

Every rate limit now counts in the database (migration 000063, table `rate_limit_counters`) and not in the memory of the server process. Before, a restart cleared every count, and each replica of a multi-instance deployment counted on its own, so N replicas allowed N times the limit. Now a restart changes nothing, and replicas share one count.

- **What moved:** the sign-in, signup, guest-form, forgot-password and wrong-current-password budget (`AUTH_RATE_LIMIT_PER_MINUTE`, per account for sign-in and per address for the rest); `reporter_email` (40 an hour per staff member); guest uploads (per ticket, per hour) and the 20-per-hour refused-upload budget; the guest link resend (one per ticket per five minutes); the forgot-password mail (one per account per five minutes); and the email template test send (5 per 10 minutes per administrator). The attachment reputation lookup's daily budget is unchanged: it is a courtesy cap and stays in memory.
- **Each key has a window of its own.** Before, every key shared one window that was cleared all at once, so a key first used near the end of it got a nearly empty budget for the rest, and `Retry-After` described the limiter and not the caller. Now a key's window opens at its first attempt, and `Retry-After` on a `429` is the time left in that key's window. A limit is stricter in the case that used to leak: nobody gets a fresh budget just because another key's window ended.
- **A database that cannot be reached refuses.** If the counter cannot be read or written, the request answers `500` and nothing is mailed or filed. Sign-in and the other routes need the database anyway.
- **Housekeeping.** Rows whose window has ended are deleted every five minutes, and a key that comes back is replaced in place, so the table holds about one row for every key used in the last window. The table does grow with traffic from callers who choose their own keys (an email address typed into the sign-in form): a burst of ten thousand made-up addresses is ten thousand short-lived small rows, gone within the next sweep after the minute is up.
- **Replicas should keep their clocks in step.** A window's end is decided by the clock of the replica that opened it. A few seconds of difference moves when a window ends by a few seconds, which none of these limits is sensitive to; keep NTP on as you would anyway.
- **Rolling back:** see *Rolling Back to 1.2.0*. The counters are dropped, which resets every limit.

### Email addresses must be ASCII

New accounts, sign-ins that create or link an account, and password resets refuse an address containing non-ASCII characters. Signup, administrator create and edit (when the address changes), a typed `reporter_email` and guest submission answer `400`; a first-time SAML or OIDC sign-in redirects to `/login?error=invalid_email` (or `domain_not_allowed` when an allowed-domains list is set and the domain is not ASCII). Addresses must be ASCII so that they compare reliably.

- **Existing accounts** keep signing in, by their identity provider subject and by password. An administrator can still rename them or change their role. They cannot be reset by typing the address, and a sign-in that carries a non-ASCII address keeps the stored one. A guest whose ticket holds a non-ASCII address can no longer ask for a new link by typing it; follow-ups on that ticket still work.
- **Allowed domains:** entries must be ASCII. Saving an entry with a non-ASCII character is refused with `400`; use the `xn--` form for an internationalised domain. If you already have such an entry, replace it.
- **Existing users with a non-ASCII domain:** an allowed-domains list is compared with the `xn--` form of such a domain, so putting `xn--bcher-kva.de` in the list admits `a@bücher.de`. This only widens matching. It matters for OIDC (checked on every sign-in). To find the accounts: `SELECT email FROM users WHERE oidc_subject <> '' AND split_part(email,'@',2) ~ '[^\x01-\x7f]';`. The save-time `400` names the `xn--` form for an entry you typed in Unicode (#620).
- **What to check:** `SELECT count(*) FROM users WHERE email ~ '[^\x01-\x7f]'`. Zero means nothing changes for you.

### SAML: Accounts Could Sign In Only Once With Entra; Fixed, and a Deleted Account's Address Can Be Used Again

**What was wrong.** The help desk asked the identity provider for a *transient* NameID, and Microsoft Entra ID answers that with a new random value at every sign-in. The NameID is the key of the account (`users.saml_subject`), so the first sign-in created the account and every later one looked like a new person whose address was already taken: "Another account here already uses the email address your identity provider sent." In effect a SAML account worked for exactly one sign-in. Other identity providers that hand out a different NameID each time failed the same way.

**What changed.**

- **The sign-in request now asks for a persistent NameID** (`urn:oasis:names:tc:SAML:2.0:nameid-format:persistent`), and the SP metadata says so. Entra then sends a stable identifier for each user and application. The format in the request overrides the setting in the Entra application, so there is nothing to change there. Download the SP metadata again only if your identity provider keeps a copy of it.
- **Existing SAML accounts reconnect at their next sign-in, by email address.** When the NameID is one no account knows but a live account that SAML created holds the address in the assertion, that account is relinked to the new NameID and signed in. Its role, groups and tickets are untouched. This repairs every account created before 1.3.0 without any step from you, and it keeps an identity provider that still sends a different NameID each time working. A disabled account is still refused (`account_disabled`) and is not relinked.
- **An administrator who has a help desk password confirms a new SAML identity with it (Beta only; new for 1.2 installs).** If a SAML sign-in arrives under a NameID the account does not know, and the account is an administrator with a password, the administrator is no longer signed in on the identity provider's word. The login page asks them to sign in once with their help desk email and password (and their authenticator or passkey if they have one), and then links the new identity. An administrator with no help desk password is relinked as before, and nothing changes for other accounts. Expect this once for every such administrator whose account was created before 1.3.0 (its stored NameID was a transient one), and at every SAML sign-in if your identity provider still issues transient NameIDs. If an administrator sees the prompt without having just signed in with SAML, they should choose **Start over** and tell you: someone at your identity provider is asserting their address. The audit log records each prompt as `saml_relink_prompted` on the account (no actor) and the link as `saml_relinked` with `local_proof`. No migration. Rolling back leaves nothing behind: a 1.3.0 binary ignores the extra session value.
- **A local administrator, a service account and an account tied to OIDC are never taken over.** ("Local" means one SAML did not create or link: an administrator that SAML created or linked, or that was linked and promoted later, is reconnected by address like any SAML account; see *Trust* below.) An address held by a live local administrator or a live account tied to OIDC still refuses the SAML sign-in, now with `account_link_refused` (*OIDC and SAML: one rule for who may be linked, and an administrator's way out of a binding*, below; a disabled account answers `account_disabled` first); an address held by a service account refuses it with `email_taken`. (A live, enabled local staff or user account is linked at its first SAML sign-in instead: see *SAML: the first sign-in links an existing local account* under Breaking changes.) For `account_link_refused` the login page says the identity could not be linked to the existing account with that address; for `email_taken` it says an account with that address already exists and was not created by single sign-on (or is held by a removed account); both tell the person to ask an administrator.
- **A deleted SAML account is gone.** If someone whose SAML-created account was deleted signs in through SAML again, they get a new account (role User). The old row stays, with its id, tickets and audit history; its address becomes `deleted-<id>@invalid` and its SAML subject is cleared, in the same transaction that creates the new account. Both rows get an audit entry (`email_released`, `replaced_deleted_user`; ids only). A deleted *local* account still blocks its address.
- **An administrator can create an account over a deleted one.** `POST /admin/users` (Admin → Users → New user) with an address that only deleted accounts hold, of any kind, releases the address the same way (the old row also gives up its SAML and OIDC subjects) and creates the account in one step; before, it answered `409 email_taken` with no way forward in the web interface. **To bring a deleted SAML or OIDC user back, they sign in through the same provider.** The New user form makes a *local* account; a non-administrator made that way is linked at their first SAML sign-in (see *SAML: the first sign-in links an existing local account*). An address held by a live account still answers `409 email_taken`, and its message is now "an account with that email address already exists". Self-signup and guest submission still treat a deleted account's address as taken.
- **Two first sign-ins of one person at once** (a double click, two tabs) now end with one account and no error.
- **Addresses are matched ignoring case, on every door.** Accounts written before 1.2.0 can have a mixed-case address; this release lower-cases them and stops a second account being made beside one. See *Email addresses ignore case*.
- **After a retirement, search by the old address stops finding that row.** The retired row shows `deleted-<id>@invalid`, so the audit log and ticket search by the old address no longer reach it. Its history is reached by the row's id.

**An identity provider that refuses persistent.** It answers the request with a SAML status error (`InvalidNameIDPolicy`). The sign-in then lands on the login page with "Your identity provider cannot issue the persistent identifier this help desk asks for. Ask an administrator to check the single sign-on setup." Allow persistent identifiers for the application at the provider. Any other failed response is a `303` to `/login?error=saml_refused`.

**What your identity provider must send.** A NameID (opaque is fine) and the person's address as an attribute (`email`, `mail`, the LDAP `mail` OID or Entra's `…/claims/emailaddress`). Without the address an opaque NameID cannot name a mailbox, and a first sign-in is refused with `invalid_email` (also when an allowed-domains list is set).

**Trust.** Reconnecting by address makes the identity provider's address attribute the identity for every SAML-created account. Anyone who can make the provider assert an address can sign in as the SAML-created account that holds it, a promoted administrator who has no help desk password and an account later given a password or MFA (other than an administrator) included; an administrator who has a password confirms a new identity with it first (see above). Check which attribute is mapped to the address and that users cannot edit it at the provider. The first sign-in link (see *SAML: the first sign-in links an existing local account*) rests on the same attribute. A local administrator (one SAML did not create or link), a service account and an account tied to OIDC are never taken over by address.

**Not verified here:** sign-in against a real Microsoft Entra ID tenant. The persistent request, the matching and the race are tested against Postgres and the library, not against Entra.

**See which accounts this concerns** (read only):

```sql
-- every SAML-created account; each one has a stored NameID that may be a dead transient value
SELECT id, email, role, disabled, deleted_at, left(saml_subject, 12) AS subject_start, created_at
FROM users WHERE saml_subject <> '' ORDER BY created_at;

-- addresses stored with capitals (written before 1.2.0): migration 000090 lower-cases them
SELECT id, email, deleted_at FROM users WHERE email <> lower(email);

-- one person, whatever state the row is in
SELECT id, email, role, disabled, deleted_at, saml_subject <> '' AS saml_created, password_hash <> '' AS has_password
FROM users WHERE lower(email) = lower('person@example.com');

-- addresses already retired by the rule above (deleted accounts that gave their address up)
SELECT id, email, deleted_at FROM users WHERE email LIKE 'deleted-%@invalid' ORDER BY deleted_at;
```

### OIDC and SAML: one refusal table, readable logs, and small OIDC fixes

What changes for you if you run OIDC or SAML. Nothing here changes who may sign in.

- **Every OIDC callback refusal is logged once, with its code.** One WARN line, `OIDC sign-in refused`, with `code` and, where there is something to say, a `reason`. Until now most refusals (an expired or wrong-audience ID token, `account_disabled`, `account_link_refused`, `email_not_verified`, `email_taken`, `domain_not_allowed`) wrote nothing. No address, subject or name is in the line. Search your log for `OIDC sign-in refused` when someone says they were bounced.
- **The identity provider's error text is cut to 200 bytes.** The WARN line for an `error` or `error_description` that came back from the provider used to hold whatever was sent, up to about 1 MB (anyone can start a sign-in and write that query). Both are now cut at 200 bytes, and an ellipsis marks the cut.
- **A code the provider refuses to exchange is `code_rejected`, at WARN.** `invalid_grant` at the token endpoint (a tampered or already used code, or another client's) used to show "Something went wrong" and log at ERROR, so anyone could write ERROR lines. The login page now says the provider did not accept the sign-in and to start again. Any other refusal at the token endpoint (a wrong or expired client secret is `invalid_client`, or the endpoint is down) is still `internal_error` and still ERROR, now one line with the provider's error code (cut) and the HTTP status and nothing else from its answer.
- **The Require SAML refusal is the same line.** `OIDC sign-in refused: SAML is required for this role` (INFO, with `role` and `subject_sha256`) is now the WARN line above with `code=saml_required` and the same `role` and `subject_sha256`. If you alert on the old INFO message, change the match.
- **`email_verified` may be the string `"true"`.** AWS Cognito sends it that way, and every sign-in from such a provider was an internal error. Only the boolean `true` and the string `"true"` count; any other value means "not verified", as before.
- **`azp` and `iss` are checked when present.** An ID token whose `azp` names another client, or an authorization response whose `iss` parameter (RFC 9207, sent by Keycloak) is not the issuer you configured, is refused as `invalid_id_token`. A provider that sends neither is unaffected.
- **A browser that started an OIDC sign-in and went no further gets `401`, not `403`,** from the API for the ten minutes the sign-in state lives. A client that waits for `401` before sending the person to sign in now works.
- **Turning on "Require SAML for staff and users" warns when OIDC is loaded.** Staff and users who sign in through OIDC are refused too (administrators keep it). The settings save says so in its `warning`, and the login page labels the OIDC button "Sign in with OIDC (administrators only)" while the setting is on.
- **SAML: a fault at `/api/v1/auth/saml/complete` is the login page's message.** A database fault or an unreadable sign-in policy (`allowed_email_domains`, `passkey_required_roles`) used to answer a JSON `500` that a browser shows raw. It is now `303` to `/login?error=internal_error` with one ERROR line (`SAML sign-in failed`), as the OIDC callback has always done. A script that read the `500` from this route needs to read the redirect.
- **SAML: a request with `SAMLart` is refused at the ACS** (`303` to `/login?error=saml_refused`). The library would have called your identity provider's artifact resolution endpoint, with no timeout, for anyone who posted one. The help desk does not support the artifact binding and does not advertise it, so nothing that worked stops.

### OIDC and SAML: one rule for who may be linked, and an administrator's way out of a binding

OIDC and SAML now ask the same question the same way when a person arrives under a subject the
help desk does not know and an account already holds their address. What changes:

- **One refusal code, `account_link_refused`, for "this account cannot be linked", on both.** A SAML
  sign-in whose address belongs to an **administrator** or to an account **bound to OIDC** used to
  answer `/login?error=email_taken`; it now answers `account_link_refused`, as OIDC always did (a
  disabled account answers `account_disabled` first). A
  script or a support page that matched `email_taken` for those two cases needs the new code. A
  **service account** and a **deleted** local account still answer `email_taken` on both providers: their
  address is not available (a deleted account a provider created is that provider's to recreate: see the entry below).
- **OIDC matches the address ignoring case, as SAML does.** Every stored address is lower case from this release (see *Email addresses ignore case*), so a local account whose address the provider sends in other capitals is linked at its owner's first OIDC sign-in. A known subject whose provider now sends another account's address, in any capitals, is refused `email_taken` and nothing is written.
- **An OIDC link is audited**: `oidc_linked` on the account (actor: the account; `oidc_subject_changed:
  true`; never the subject or the address), as `saml_linked` already was.
- **The link is refused if the account's address changed while it was being linked.** The guarded write
  asks again that the account still holds the address, which only the SAML write did. Two tabs signing
  the same person in at once now end with one link and no error on OIDC too.
- **`allowed_email_domains` is asked of every SAML sign-in**, as it was of every OIDC sign-in that carried a verified address. An OIDC sign-in whose token carries none (an unverified address, or no claim) is now judged by the address the account holds, so it no longer gets in when the list excludes it. Until
  now SAML asked it only of a new account and of a link. **After the upgrade a person who already signs
  in by SAML, and whose address is not on a non-empty list, is refused `domain_not_allowed`.** Check the
  list under Settings before you upgrade. An empty list is unrestricted, as before.
- **Administrators that exist when you upgrade are exempt from the allowed-domain list.** Since this
  release the list is asked of every SAML and OIDC sign-in. So that an administrator who signs in only
  through single sign-on, with an address outside the list, is not locked out, every administrator account
  present at upgrade is marked **Exempt from the allowed-domain list** (Admin → Users → the account;
  migration 000089). Administrators you create or promote afterwards are not exempt, and neither is the
  first administrator of a new install. **The case to check:** an administrator who has no password,
  signs in through SAML or OIDC, and whose address is not on your list. They keep signing in because of the
  exemption. If you end it, they are refused `domain_not_allowed` and have no way in until another
  administrator exempts them again or you run `server unlock <email>` on the server. Saving a list that
  excludes a non-exempt administrator with a single sign-on identity now answers with a warning that names
  them (and says which have no password), and a save that would leave no administrator able to sign in is
  refused (`400`). Ending an exemption is guarded the same way. Review the exemptions after upgrading: one
  you do not need is a door the list does not close. Demoting an administrator clears the exemption. New
  route `PUT /api/v1/admin/users/{id}/domain-exemption` (`{"exempt": true|false}`; administrators only,
  session only, asks for a fresh proof, never on your own account), audited as
  `user.domain_exemption_changed`. The admin user views gain `domain_exempt`; **Domain exempt** badges the
  users list.
- **New: clear an account's binding.** An account bound to one provider that signs in through the other
  is still refused. An administrator clears the binding on the user page (**Clear binding**), or with
  `DELETE /api/v1/admin/users/{id}/sso-binding`. The next sign-in through either provider then links the
  account by address. Administrators only, session only (an administrator's API key is refused `403 insufficient_scope`, since no key can be issued `users:write`; a key stored with that legacy scope gets `403 session_required`; a staff member's key and an OAuth client `403 forbidden`), asks
  for a fresh proof (`403 reauth_required`), and is recorded as `sso_binding_cleared`. It signs nobody
  out and changes nothing else. An administrator with no password is refused (`400`): the binding is
  their only way in, and an administrator is never linked.

### Single sign-on: a link belongs to its identity provider

Each linked account now records the identity provider it was linked at: the SAML entity ID or the OIDC issuer.

- **At the upgrade, links to your configured provider keep working.** Existing links are recorded as that provider. The exceptions, refused until you clear them, are OIDC links with no issuer set at the upgrade, SAML links with no metadata URL or XML set then, and SAML links whose metadata URL or XML is changed before the server has once loaded it (for example because the provider was unreachable). If you moved to that provider from another one in the past, use **Clear binding** on accounts still linked at the earlier one; they link again at their next sign-in.
- **When you change the provider**, the save tells you how many accounts are linked at the old one. They cannot use single sign-on until you clear those links: one at a time with **Clear binding** on the user's page, or all together with **Clear links** beside the old provider in the settings. Either way asks for your password, a passkey or an authenticator code each time, and is not open to API keys, OAuth clients or MCP. Each person is then linked by address at their next sign-in, with their role and tickets as they were.
- **Changing or clearing a provider ends no existing session.** People signed in through the old one stay signed in until their session expires. If you no longer trust that provider, disable the accounts concerned, which signs them out.
- **Administrators are not linked again.** They sign in with their password, so give every administrator one before the change. An administrator with no password is left linked when you clear, and named. A change that would leave no administrator able to sign in is refused.
- **When the same provider gets a new name**, choose to keep its accounts when you save, or send `keep_links_from` with the old name to `PUT /admin/saml` or `PUT /admin/oidc`. Recorded as `sso_links_kept`. Saving this way asks for your password, a passkey or an authenticator code every time, as **Clear links** does; single sign-on does not count.
- `GET /admin/saml` and `GET /admin/oidc` also return `links`, the number of accounts linked at each provider.

### OIDC: a deleted person's next sign-in makes a new account, as SAML always did

A person whose OIDC account was deleted used to be answered `email_taken` until an administrator
recreated the account by hand. Their next OIDC sign-in now creates a new account (role `User`) when a
first sign-in would be allowed: a verified address on `allowed_email_domains`. The old row keeps its
id, its tickets and its history, gives up its address (it becomes `deleted-<id>@invalid`) and its
subjects, and is audited as `email_released` and `replaced_deleted_user`, exactly as for SAML. A deleted
local account, a deleted account only the other provider created, and a service account still answer
`email_taken`. If you rely on a deleted person staying locked out of OIDC, disable the account instead.

The same person may come back with an address that a live local account holds. Their sign-in then adopts
that account (the usual rules: enabled, not an administrator, no subject yet), and the deleted row that
still holds their OIDC subject is retired in the same transaction: its address becomes
`deleted-<id>@invalid`, its subjects are cleared, its tickets and history stay on it, and it is audited
as `email_released` and `replaced_deleted_user` as above. Before, the unique index on the subject refused
this sign-in as `account_link_refused` every time. A live account that holds the subject still refuses.

### OIDC: an https issuer, a save that must load, an hourly retry, and the redirect URL

OIDC now follows the rules SAML's metadata URL already had, and both providers fetch through one
client. **Check these before you upgrade if you run OIDC.**

- **A new OIDC issuer URL must be `https`, with no exception for `localhost`.** `PUT /admin/oidc` and
  `PATCH /admin/settings` refuse another scheme, or none, with `400 invalid_url` before anything is
  fetched. **An issuer already stored over `http` keeps working**, and saving the same issuer again
  (to change the client id, say) is not refused. Administrators see a banner, "The OIDC issuer URL is
  not https" (`oidc_issuer_http` in `GET /admin/security-warnings`), because the discovery document,
  the client secret and the sign-in code travel in the clear. If you test against a local provider over
  `http`, put it behind `https` (a self-signed certificate works if the server trusts it: see below).
- **An https issuer whose discovery document names an endpoint that is not `https` is refused**
  (`authorization_endpoint`, `token_endpoint`, `jwks_uri`), at start-up and on every save. Some
  providers behind a proxy publish `http://` endpoints when the proxy does not pass the original
  scheme (Keycloak: set the hostname and "proxy headers" so it knows it is served over https). A
  stored `http` issuer is not held to this.
- **An https issuer never follows a redirect to `http`**, in discovery, the key set or the token
  exchange. The client secret and the code are never sent in the clear after a redirect.
- **A save whose provider cannot be loaded is refused and stores nothing** (`400 invalid_oidc_config`,
  on `PUT /admin/oidc` and on `PATCH /admin/settings`, when the body leaves OIDC enabled and sets
  `oidc_enabled`, the issuer, the client id or the client secret). Before, the save was stored with
  a 200 "could not be reached" warning, and a restart then left OIDC off. A script that sent a save
  while the provider was down now gets the `400`, and the running provider is untouched. Switching OIDC
  off needs no discovery. A private CA is trusted by the server, not by this form: add the CA to the
  server's trust store (for example `SSL_CERT_FILE`), as the message says.
- **`live` on `GET /admin/oidc` means the loaded provider was built from the saved settings.** A saved
  issuer that is not what is running (another replica saved since, or the provider has not loaded the
  save yet) is `live: false`. `redirect_url` is now always the one in use.
- **An issuer that was down comes back by itself.** The hourly tick that refreshes SAML metadata also
  loads the saved OIDC settings while OIDC is enabled and not live. After a failed try it tries again
  on the next tick, then waits 1, then 3, then 7 ticks (so about every eight hours at most). Nothing is fetched when OIDC is off or
  already loaded, and a provider still loaded after another replica switched OIDC off is unloaded by the same tick.
- **The default redirect URL is no longer stored.** It is `BASE_URL` plus `/api/v1/auth/oidc/callback`,
  computed when the provider is built, so moving the instance moves it. A redirect URL already stored
  (by you, or by the first save of an earlier release, which stored the default) is used as it is:
  after you change `BASE_URL`, administrators see a banner ("The OIDC redirect URL is not this
  instance's address", `oidc_redirect_url_differs`) naming both. Registering the new address at your
  provider is not enough while the stored one is set: sign-in keeps sending the stored one. Press "Use this
  instance's address" in the banner (or set `oidc_redirect_url` to an empty string in the settings), then
  register the new address at your provider. Saving the OIDC settings also clears a stored redirect URL that
  equals today's default, so an install whose default was frozen by an earlier release stops being frozen at
  its next save.

### SAML and sign-in settings (#618, #619)

- **(From 1.2.) A refused SAML response is no longer a bare "Forbidden" page.** `POST /api/v1/auth/saml/acs` answers every refusal with `303` to `/login?error=saml_refused`, and the login page says the answer could not be accepted. The reason is logged once, at WARN (`SAML sign-in refused`, with `path` and `reason`: the first 200 bytes of the text and an ellipsis when it was cut, so at most 203), and the response XML is no longer logged. A replayed assertion is one WARN line, and an assertion the server could not record is one ERROR line, not two lines each.
- **(From 1.2.) The SP metadata no longer advertises single logout or the HTTP-Artifact binding**, neither of which the help desk supports. If your identity provider was registered from older metadata, clear its single logout URL for this application (Keycloak: "Logout Service POST Binding URL"; also its artifact binding URL). Until then, a sign-out at the identity provider lands on `/login?error=saml_logout_unsupported` and **does not sign the person out of the help desk**. New route: `POST /api/v1/auth/saml/slo`.
- **(From 1.2.) On https, the SAML request-tracking cookie is now actually deleted** after a successful sign-in (it was left to expire after 90 seconds).
- **A SAML assertion can be used once.** The library accepted the same signed response again for about 90 seconds; it is now refused (a redirect to `/login?error=saml_refused`) on its second use, on every replica. An identity provider that reuses assertion IDs breaks the SAML specification and will be refused from its second sign-in. If the database cannot record the assertion, sign-in fails rather than going ahead.
- **The IdP metadata URL is read every hour,** not only at start and on save. A signing certificate your IdP removes stops being trusted by itself; a *new* signing certificate is never applied by the refresh (see below), so a certificate rollover needs one administrator re-save. Pasted XML is never refreshed: paste the new metadata when your IdP changes its signing certificate. Because this runs unattended and decides which certificate can sign people in, it is limited:
  - **https only.** An `http://` metadata URL is never refreshed (and a redirect away from https is refused). Administrators see a warning ("SAML metadata is not refreshed automatically"); use an `https://` URL. Saving an http URL is now refused (see *SAML: the identity provider's metadata URL must be https* under Breaking changes); one stored before the upgrade still loads.
  - **Same EntityID.** Refreshed metadata for a different entity ID is not applied.
  - **A new signing certificate is never applied by the refresh.** The refresh applies metadata only if its signing certificates are the ones in use or fewer (a removed certificate stops being trusted on its own). If the metadata adds a certificate, whether beside the old one or replacing it, nothing from it is applied, SAML keeps working on the saved configuration, and administrators see a red notice: "The identity provider published a new signing certificate. Re-save the SAML settings to trust it", with the new certificate's SHA-256 fingerprint and expiry to compare with your identity provider's. Saving the SAML settings again (Admin → System → Authentication, SAML) trusts it. **So a certificate rollover needs one administrator re-save after your identity provider publishes the new certificate, and before the old one expires** (the expiry banner starts 30 days ahead).
  - **Fetched metadata with no signing certificate, or one that cannot be read, is not loaded** (the library would fail every sign-in), at startup, on a manual save and on the hourly refresh, as pasted XML always was. The hourly refresh keeps the running configuration and administrators see a notice; saving such a URL by hand is refused (`400 invalid_saml_metadata` on `PUT /admin/saml`, `400 bad_request` on the settings PATCH) and nothing is saved; a save that does not set the URL still saves, warns that the metadata could not be loaded, and keeps the running configuration.
  - A change you saved on another replica is loaded within the hour without these tests, since it is your own change. If your IdP was unreachable when the server started, each hourly tick retries the load as a save does. An `https` URL that redirects to `http` is refused on every load, so it stays unloaded until the redirect stops or an administrator saves the final `https` address. Once the IdP or proxy stops redirecting, the next hourly retry or a restart loads it (see *SAML: the identity provider's metadata URL must be https*).
  - A database read that fails during the hourly tick leaves SAML as it is.
  - A SAML save can wait up to 15 seconds once an hour while the refresh fetches your metadata.
- **Reloads no longer race.** Saving SAML or OIDC settings, the settings PATCH and the hourly refresh take turns, so a slow older reload cannot overwrite a newer save.
- **New banner and API fields:** `GET /api/v1/admin/security-warnings` gains `saml_idp_certificate: {expires_at, expired}`, present when the IdP's signing certificate expires within 30 days or has expired, and `saml_metadata_refresh: {problem, new_certificates}` (`http_url`, `entity_id_changed`, `new_certificate` or `metadata_invalid`; `new_certificates` is a list of `{sha256, expires_at}`), present when the hourly refresh cannot run or declined what it fetched.
- **Authentication page: the SAML form is always shown.** It no longer waits for a switch. "Save SAML config" is what turns SAML on. The switch is now "Require SAML for staff and users": it only turns off password and OIDC sign-in for staff and users (administrators keep both; an OIDC sign-in by anyone else is refused with `saml_required` and creates no account), and is saved by the page's own Save. The page shows the Entity ID and the ACS URL to give your identity provider, each with a copy button. An unsaved edit on any System page now survives the page refetching its settings, which happens after "Save SAML config" and whenever the browser window regains focus (for example when the certificate file picker closes); before, any refetch reset the edit. An edit made while the page's own Save is still running is kept too.
- **`GET /admin/saml` gains `sp_acs_url`** (the ACS URL, next to `sp_metadata_url`). **`PATCH /admin/settings`** that leaves `saml_enabled` on while SAML is not loaded still succeeds but answers `200` with a `warning`: staff and users cannot sign in until SAML is loaded or the switch is turned off. `PUT /admin/saml` says the same when its save leaves SAML not loaded while the switch is on.
- **You no longer create the SAML service-provider certificate and key yourself.** Admin → System → Authentication → SAML: save the identity provider's metadata and the server generates the pair (a self-signed RSA 2048 certificate, valid ten years, CN the host of `BASE_URL`, organisation "Go Help Desk"; the key is never shown or returned). The page shows "Generated automatically" with the expiry and a download of the public certificate for an identity provider that wants it; **Replace…** uploads your own pair (certificate and key together), **Regenerate** makes a new one (the identity provider must be given the new certificate if it pinned the old one). **An upgraded installation that already has a certificate and key keeps them**: the pair you uploaded is never replaced, and nothing runs at upgrade. Only a save that has IdP metadata and no stored pair generates one, and only `PUT /admin/saml` does (`PATCH /admin/settings` does not). API: `PUT /admin/saml` accepts `cert_pem` and `key_pem` as before (both or neither; one alone is still `400 invalid_cert_key`) and a new `regenerate_cert: true`, and `GET /admin/saml` gains `cert_not_after` and `cert_generated`. A generation or regeneration is an audit entry (entity `setting`, action `saml_cert_generated` or `saml_cert_regenerated`; the certificate's expiry and SHA-256 fingerprint, never the key). A script that sent both fields keeps working; one that sent metadata with no pair, which used to leave SAML unloaded, now gets SAML loaded with a generated pair. Authentication requests are still not signed.
- **"Staff and users cannot sign in" is now a server problem.** While "Require SAML for staff and users" is on and SAML is not loaded (the IdP metadata, certificate or key is missing, or the metadata could not be loaded), administrators see a red notice in the server problems bar and on the dashboard's health card, linking to System → Authentication → SAML. It goes away by itself when SAML loads or the switch is turned off; nothing to restart. `GET /admin/security-warnings` gains `saml_required_not_loaded: {reason}` (`incomplete` or `not_loaded`), present only in that state. Nothing is shown while the switch is off.
- **Pasted metadata with `encoding="UTF-16"`** (or any declared encoding) is accepted.
- **`PATCH /admin/settings` now loads SAML and OIDC changes** into the running server, as `PUT /admin/saml` and `PUT /admin/oidc` do; before, they took effect at the next restart. When the new configuration cannot be loaded, the response is `200` with a `warning` and the running configuration is kept.
- **(Beta only.) Saving OIDC no longer shows the identity provider's answer.** When `PUT /admin/oidc` cannot reach the provider, the `warning` is "OIDC config saved, but the identity provider could not be reached. Check the issuer URL and the server log."; the reason is in the server log.
- **Not checked here:** sign-in against a real Microsoft Entra ID tenant (#619 part 4) needs a person with a tenant. It is not verified.

### Admin API: additive and corrected answers (#419, response half)


- **`auth_type` reports OIDC.** New values: `oidc`, `local+oidc`, `saml+oidc` and `local+saml+oidc`. `local`, `saml` and `both` (password plus SAML) keep their meaning for accounts without OIDC. Accounts that change value: an account that signs in only through OIDC, or has a password and OIDC, used to read `local`; an account with SAML and OIDC used to read `saml`; and one with a password, SAML and OIDC used to read `both`. A client that switches on `auth_type` with a fixed list of values needs to handle the new ones.
- **`visible_on_new` on a new field assignment:** the API default is still false when omitted. The database column default (it was true) is now false too (migration 000040); existing rows are untouched.
- **`GET /admin/sla/policies` is ordered by severity** (critical, high, medium, low, then policies with no priority), then by name. It was ordered by the priority text, which put `low` before `medium`.
- **`POST /admin/oauth-clients` returns `id`** (the record id that `DELETE` takes), beside `client_id` and `client_secret`.
- **`PATCH /admin/users/{id}` returns the real `passkey_count`**; it always said 0.
- **`PATCH /admin/webhooks/{id}` returns the saved row.** After a URL change `last_delivery` is `null`; it showed the old receiver's result.
- **`PATCH /admin/custom-fields/{id}` returns the saved, trimmed row.** `POST` and `PATCH /admin/statuses` return the status's real `ticket_count`; they said 0.
- **A blank webhook `secret` on `PATCH` still clears it**, by design and for administrators only; now documented in the API spec and DESIGN.md.

### Ticket and Settings API Responses (#420)

Changes a script or integration may notice:

- `POST /tickets` now answers with the ticket after routing, so `assignee_user_id` / `assignee_group_id` are filled in when a routing rule or the auto-assign setting applied. Before, they were absent until the ticket was fetched again.
- `POST /tickets/{id}/replies` now includes `author_name` in the reply, as the reply list does.
- `PATCH /tickets/{id}` with no body at all is now the same as `{}`: nothing changes, and the answer is `200` with the ticket. Before, it was `400`. Malformed JSON is still `400`.
- `PATCH /admin/settings` now refuses JSON `null` (`400`) for `attachment_scan_address`, `attachment_allowed_types` and the four `attachment_reputation_*_enabled` toggles. Before, `null` was stored and read as "unset" or "off". To clear the scanner address, send an empty string. To restore the default allowed types, send the list you want.
- `PATCH /admin/settings` now refuses an `allowed_email_domains` value that is not a list of strings, `null` included (`400 bad_request`). Before, it was stored and read as an empty list, which is unrestricted. To clear the list, send `[]`. A value stored earlier is not changed and still reads as empty. To check: `SELECT value FROM settings WHERE key = 'allowed_email_domains';` should show a list of quoted domains, or `[]`, or no row. If it shows anything else, send the list you want with `PATCH /admin/settings`.
- `PATCH /admin/settings` now refuses (`400`) a role in `mfa_enforced_roles` other than `admin`, `staff` or `user` (a name already stored is still accepted), and a `null` or non-string value for `site_name`, `oidc_redirect_url` and the three reputation API keys. Send `""` to clear a text setting. To check the stored roles: `SELECT value FROM settings WHERE key = 'mfa_enforced_roles';`; a misspelt name there enforces MFA on nobody.
- The six choice settings in `PATCH /admin/settings` (`closed_reopen_policy`, `audit_mask_requester_names`, `attachment_scan_policy`, `attachment_infected_handling`, `attachment_mismatch_handling`, `attachment_reputation_refresh`) now answer their own error code for every refusal: `invalid_closed_reopen_policy`, `invalid_audit_mask_requester_names`, `invalid_scan_policy`, `invalid_infected_handling`, `invalid_mismatch_handling`, `invalid_reputation_refresh`. Before, `null` and a value of the wrong type (a number, a boolean) answered `bad_request` for most of them. The status is still `400`, and the messages are unchanged. A script that matched on `bad_request` for these needs to match the specific code instead.
- Every route under `/tickets/{id}` now accepts a tracking number (for example `GHD-2026-000001`) as well as a UUID. Before, only `GET /tickets/{id}` did; the others answered `400` with `bad_request` or `invalid_id` ("invalid ticket ID"). Those two `400`s no longer exist. A UUID works exactly as before.

### Antivirus Scanning: Banner for Offline Policies

Administrators see a banner on the admin panel with the exact fix when any attachment exists, no scan policy was ever saved, and no scanner address is set:

1. Add `COMPOSE_PROFILES=antivirus` and `CLAMAV_ADDR=tcp://clamav:3310` to `docker/.env`
2. Run `docker compose up -d`
3. Confirm the scanner address in Admin → System → File Attachments

The banner reads:

> Attachments are not being scanned. To turn scanning back on, add `COMPOSE_PROFILES=antivirus` and `CLAMAV_ADDR=tcp://clamav:3310` to `docker/.env`, run `docker compose up -d`, then confirm the scanner address under System → File Attachments. To keep scanning off, choose "Do not scan" there.

The scanner address counts as set if it is set on the File Attachments page or in the environment. Admin → System → File Attachments also shows the scanner's policy, whether an address is configured, whether it answers, and what that means for uploads.

Explicitly choosing "Do not scan" in the policy dropdown clears the banner. The exception is documented in DESIGN.md ("The one exception (#459)", in the attachment scanning section) — until a policy is explicitly set, the banner warns about unscanned uploads even in "off" mode.

### `APP_ENV` Variable (Removed from Documentation)

The `APP_ENV` environment variable no longer has any effect. Setting it is harmless and will not break anything, but it is no longer documented. If you set it in your `.env`, you can safely ignore it or remove it; the server logs a single info message at startup whenever it is set, whatever its value. The log level is controlled by `LOG_LEVEL`.

### Attachment Storage Check (`ATTACHMENT_DIR`)

At startup the server checks that `ATTACHMENT_DIR` (default `/data/attachments`, fixed to the `attachments` volume under Compose) exists and can be written to. If it cannot:

- the server logs a warning and administrators see a banner, "Attachment uploads are disabled", with the reason;
- every upload (staff, requester and guest) is refused with `503 attachments_unavailable` until the directory is fixed. Everything else runs, and attachments already stored can still be downloaded while the directory is readable;
- the check repeats on each upload, so fixing the permissions needs no restart.

Before this, an unwritable directory showed up as a failed upload partway through.

**Docker Compose installs fix the owner for you.** The server runs as uid 100 / gid 101, and on a fresh Linux host Docker creates the bind-mounted `docker/data/attachments` as `root:root`, which the server cannot write to. The compose file now runs a short `attachments-init` container before the app starts; it creates the directory if it is missing and sets its owner to 100:101 when it is not already (it leaves a directory that is already right alone, so a restart does not touch every stored file). Nothing to do on an upgrade from 1.2: the directory already has that owner. If you do not use the compose file, make `ATTACHMENT_DIR` writable by uid 100 / gid 101 yourself, for example `chown -R 100:101 /path/to/attachments`.

### Tickets Left Assigned to a Deleted User Go Back to the Queue (#524)

In 1.2.x, deleting a user left their open tickets pointing at them. Such a ticket showed as "Unassigned" on its page, was not in the unassigned queue, and was in nobody's "assigned to me". 1.3.0's delete returns the user's open tickets to the queue (and writes an `unassigned` audit entry for each); **migration `000053` does the same, once, for the tickets a 1.2.x delete had already stranded.**

- **Which tickets:** open ones (neither Resolved nor Closed) whose assignee is a deleted user. Resolved and Closed tickets are history and keep the person who handled them. A **disabled** user is still in the user list, so their tickets are left alone.
- **What you see afterwards:** those tickets are in the unassigned queue, and each has an `unassigned` entry on its Activity feed and in the admin audit view, naming the deleted user it had. The entry has **no actor**, because no person ran the migration. Their `updated_at` is set to the time of the upgrade.
- **Nothing else changes.** No mail is sent, no webhook or event is raised, and no SLA clock moves. A group assignment needs nothing. (This is about the migration. A user delete done after the upgrade is announced to webhooks, one `ticket.assigned` per ticket, with no staff mail: see "Writes That Used to Announce Nothing (#630)". A group delete after the upgrade moves no ticket: see "A Group That Tickets Use Can No Longer Be Deleted; Archive It".)
- **Rolling back:** the `down` migration does nothing. The tickets stay unassigned; the audit entries record who they had.

### The Audit Log Page Is for Administrators Only

Staff no longer have the **Audit Log** page, and `GET /api/v1/admin/audit` answers a member of staff `403` on every credential: a session, an API key, or an OAuth client acting as a staff-level service user. In the 1.3.0 betas staff could open it, narrowed to ticket entries in their ticket scope; that never shipped in a release before 1.3.0. Staff read **the history on each ticket** instead (the Activity panel; `GET /tickets/{id}/audit` and `/history`), which is unchanged and keeps its existing gates: the change-history and follow-history settings, and ticket scope. The admin-wide view, and the entries on accounts, settings and credentials in it, are for administrators.

- **Staff keys can no longer be given `audit:read`.** It opens nothing for staff, so it is refused like any other administrator-only scope (`400 invalid_scope`, on `POST /me/api-keys` and on a key issued for a staff member). A staff key that already holds it keeps it, and it does nothing: the route answers `403` by role, whatever scope the key carries. An administrator's key with `audit:read` works as before.
- **The nav.** Staff see Dashboard and Tickets. Administrators find the page under **Admin → System → Audit Log**; `/admin/audit` sends staff to the dashboard, as the other admin pages do.
- **No migration, no setting.** MCP has no admin-wide audit tool, so nothing changes there.

### Replies and Internal Notes Appear in Activity and the Audit Log

Replies and internal notes now appear in a ticket's Activity panel as "Erik Test replied publicly" or "Erik Test added an internal note", with the time and no text, and in the admin audit view as `reply_added` and `note_added`. **From the upgrade on:** replies and notes written before it are not backfilled and do not appear.

- **No words are recorded.** The entry holds the author, the time, the reply's id and whether it was internal. The text stays in the conversation, under its existing visibility rules.
- **Who sees it:** the same people who see Activity today, staff and administrators. A requester still gets 403 on the feed. A requester's or guest's reply shows as "Requester (name hidden)" or "A guest" under the existing `audit_mask_requester_names` setting. Staff see them on the ticket's own Activity feed; the admin audit view is administrators only.
- **Hide them if they crowd the log.** The admin audit page has a **Hide replies and notes** checkbox (API: `exclude_action`, repeatable).
- **Webhooks, MCP and email are unchanged.** The audit actions are separate from the `ticket.replied` and `ticket.note_added` webhook events.
- **No migration.** Replies and notes are capped on their own in the feed (the newest 500), so a long conversation cannot push the ticket's other history off it.

### The Audit Log Says Who a Ticket Was Assigned To

- `assigned` and `unassigned` entries written by a person now carry the assignee ids before and after. Entries written before the upgrade do not have them and cannot be completed.

### An SLA Target Reached Exactly Now Counts as Breached

A response or resolution that lands at exactly its target (elapsed time equal to the policy's minutes, to the second) is now recorded as breached, and the background sweep stamps a ticket whose clock reaches the target without waiting for it to pass. Before, the indicator turned red at exactly the target but nothing was recorded until one second later, so a target met at exactly its length showed red and never counted as breached. The record now agrees with the indicator and with DESIGN.md ("at or past 100%"). Breaches already recorded are unchanged, and nothing is recomputed for tickets already responded to or resolved.

### Guest Tickets and MCP Tickets Are Now Routed Like Any Other

Auto-assignment (**Admin → Routing**, and a group's own category and type scope) now runs for every way a ticket can be created. Before, it ran for `POST /tickets` and for the REST follow-ups only; a ticket from the public guest form (`POST /guest/tickets`) and a ticket made with the MCP tools `create_ticket` or `create_follow_up` was left unassigned however the rules were set.

- **What you will see:** if you route tickets, new guest and MCP tickets now arrive assigned to the group or staff member the rules pick, with the same `assigned` entry (no actor) and the same `ticket.created` plus `ticket.assigned` event as a REST ticket. Staff may be mailed about a ticket they would not have been mailed about before.
- **Nothing changes if no routing is set.** With no group rule and no auto-assign group or users, these tickets stay unassigned as before.
- **Existing tickets are not touched.** Only tickets created after the upgrade are routed.
- **A follow-up** is routed on its original's category and type; a guest's own follow-up on the category alone, as before.

### Reclassifying a Ticket Re-matches Its SLA Policy and Is Audited

Changing a ticket's category (`PATCH /tickets/{id}` with `category_id`, or the category picker on the ticket page) now does two things it did not do before, and is refused on a Resolved or Closed ticket (below).

- **The SLA policy is matched again.** A policy is matched on priority and category, so a new category can mean a different policy. Before, the ticket kept the policy of the category it was filed under, and its targets stayed measured against that. Now the new category's policy takes over, in the same change. **The clock is not restarted**: the time already elapsed still counts, and a target already met stays met, exactly as when staff change a priority. Only a reopen restarts a clock. If no policy matches the new category, the ticket shows no SLA from then on; if the old record had none and the new category has one, the ticket gets one whose clock runs from its creation, so it can already be breached.
- **It is audited.** A `classified` entry now appears on the ticket's Activity feed and in the admin audit view, with who changed it, the old and new category, type and item (as ids), and what happened to the SLA. It is written in the same transaction as the change. Before, a reclassification left no entry. Changes made before the upgrade are not backfilled.

- **Resolved and Closed tickets can no longer be reclassified.** Changing the category, type or item of a Resolved or Closed ticket now answers `409 ticket_closed` for every role, and nothing is written. In 1.2.x staff could reclassify a Closed ticket. A script that does that must reopen the ticket first (or open a follow-up). A `PATCH` that sends no category, type or item is unaffected, and a request that moves a Resolved ticket to an open status and reclassifies it in one go still works. The ticket page shows the classification read-only on these tickets.
- **A change of type or item alone** is audited but never changes the SLA, since a policy is matched on category.
- **If SLA tracking is off**, nothing is re-matched (the entry says `sla_off`).
- **No migration, no setting.** Nothing is recomputed for tickets reclassified before the upgrade.

### The Server Logs Which Migrations Ran (#525)

The server now says what it did to the schema, at startup, before it opens the port. When there are migrations to run, one line comes before them:

- `migrating the database from 21 to 99; this can take minutes, do not stop the server`

and one after:

- `database migrated from 21 to 99`: an upgrade from 1.2.0 (the first number is the version the database was at, the second the version it is at now). A new database says `from 0`. The second number is the newest migration listed under *Migrations in this release*.
- `database schema at 99, no migrations needed`: an ordinary restart.

Both carry `from` and `to` fields as well. Use the last one to check that an upgrade ran before you look anywhere else. Migrations still run on their own, before the server accepts traffic, and a failed one still stops the start with `running migrations: ...`.

## Upgrade steps

1. **Check `BASE_URL`, then take a database backup, and keep `SESSION_SECRET` safe apart from it** (see *Secrets at rest*). `BASE_URL` must be exactly the address people type in the browser, or every browser write is refused, sign-in included (see *API hardening* at the top of Breaking changes). If your administrators sign in only through single sign-on, make sure **before** you upgrade that at least one can sign in with a password, and run the pre-upgrade key query from *Keys follow their owner*. Stop every 1.2 replica before the first 1.3.0 one starts. **Take a database backup.** If the server generates its JWT signing key (`JWT_SECRET` unset, shorter than 32 bytes, or an example value), the key is stored in the database, so every backup contains it: protect backups accordingly.
2. **Check your scripts and receivers against Breaking changes.** In particular: any POST with a JSON body that does not send `Content-Type: application/json`, any misspelt field; any cookie-jar script that runs more than 15 minutes (call `POST /api/v1/me/reauth` first); anything that uses an API key to change settings, statuses, the logo, plugins, OAuth clients or webhooks; any webhook receiver that should verify the V2 signature and then require it; anything that uses an API key to create keys or OAuth clients, write users or groups, set passwords or change emails; any key-creating script that sends no `expires_at`; any raw-JSON webhook receiver that reads more than ids; any SMTP setup that sends a password without TLS or sets `SMTP_USER` against a server with no AUTH; any SAML configuration whose IdP metadata URL is `http://` (change it to https, or paste the XML); any script that files or reclassifies tickets into an archived category, type or item; any script that creates tickets in a category with a required custom field, or attaches one field at more than one level of a category; any requester-role script that edits custom fields, reads links, or reads `assignee_user_id` or `author_id`; any MCP client that reads `subject` or any other string as plain text, sends an argument a tool does not declare, or passes `source_channel`; any script that sends an unknown `scope` to `GET /tickets`; any requester-role script that sets `priority` on `POST /tickets`; any requester or guest script or public form that sends `type_id` or `item_id` (now applied and checked on an upgraded install, so a bad id is `400`); any MCP client that reads `description` from `list_tickets` rows (send `include_description: true`) or sends `limit: 0` or a wrong-typed argument.
3. **Staff email:** on an upgraded install, staff email starts switched off for everyone (migration 000052); turn it on under Admin → System → Email → Notifications when ready. SLA alert mail and SLA webhook events also start off (migration 000067): turn on **SLA alerts** under Admin → System → Email → Notifications when your receivers and staff are ready (see *SLA Breach and At-Risk Alerts (#670)*).
4. **Restart on 1.3.0** (`docker compose up -d` from the `docker/` directory). Migrations run automatically at start-up, in number order. On a large database expect about a minute per 300,000 tickets (a single measurement, so a guide only). Do not stop the server while they run. If you must, use `docker compose stop -t 600`: it lets the running migration finish, and the server then starts no other. While 1.3.0 is a beta, the Compose file pulls the image tagged `1.3.0-beta`, the only tag published for it, and a release candidate or the release itself is a separate tag; when 1.3.0 is released the Compose default changes to `1.3.0` (set `GHD_VERSION` in `docker/.env` to pin either). If you keep your own Compose file, add `stop_grace_period: 30s` to the `app` service: a stop takes up to 15 seconds, and Docker's default of 10 kills the server first.
5. **After the first start:** on a database with many replies, reply search comes on by itself when the background fill and index build are done (see *Search Can Include Replies (Migration 000062)*); OAuth clients fetch a new access token once if the JWT key was replaced; give each OAuth client a group before turning ticket scope enforcement on; tell people who rarely sign in that passwords on an old hash must be reset within 30 days of the first start of 1.3.0 (administrators are exempt).

### If an upgrade was interrupted

A stop signal during an upgrade lets the running migration file finish, starts no other, and logs `stopped at schema N; start the server again to continue`. Start the server again; there is nothing to repair.

A server that was killed, or a migration that failed, can leave the database marked dirty. Every later start is then refused with `database is dirty at schema N: migration ... was interrupted or failed`. Do this:

1. Stop the server. In `psql` (`docker compose exec db psql -U helpdesk -d helpdesk`), wait until no statement of the migration is still running:

   ```sql
   SELECT pid, query_start, left(query, 100) FROM pg_stat_activity
   WHERE datname = current_database() AND state <> 'idle' AND pid <> pg_backend_pid();
   ```

2. Each migration file runs as one transaction, so the named file applied whole or not at all. Look for something it creates (for `000027_sla_frozen_elapsed`, the column `response_elapsed_at_met_seconds` on `sla_records`; `\d sla_records` lists the columns).
3. If it applied: `UPDATE schema_migrations SET dirty = false;`. If it did not: set the version back to the previous file's number, for example `UPDATE schema_migrations SET version = 26, dirty = false;`. There is no 000048 and no 000086, so the file before 000049 is 000047 and the one before 000087 is 000085.
4. Start the server. It runs what is left. If a migration failed, its error is in the log of the start that failed; fix that cause first. If you are not sure whether the file applied, or it creates nothing you can look for, restore the backup instead.

### Migrations

1.2.x ends at migration 000021. Going straight to 1.3.0 applies every later migration in number order, and **there is no migration 000048.** The number was retired while 1.3.0 was being built, so that no pre-release database could skip a migration. Nothing is missing: your database goes from 000047 straight to 000049. (#450 first planned 000048, but #451 merged with 000049 first, and the migration runner never applies a version below the one a database is already at.)

The ones these notes describe: 000038 (webhook ticket filter column), 000039 (removes orphaned custom-field assignments, once, irreversibly), 000040 (`visible_on_new` column default becomes false; existing rows untouched), 000041 (OAuth client service users), 000042 (three staff email columns on `users`), 000043 to 000045 (SLA rematch, the password-rehash clock, `users.must_change_password`), 000046 (`ticket_followers`), 000047 (`tickets.reopen_count`, `last_reopened_at`, `paused_seconds_at_last_reopen`), 000049 (`password_reset_tokens`), 000050 (`api_keys.created_by`, `webhook_configs.api_key_id`; the new #450 settings are rows in the settings table and need no migration), 000051 (the `dropped` webhook result and `drop_reason`), 000052 (stores the three staff email administrator overrides as Off on an install that already has users), 000053 (open tickets still assigned to deleted users go back to the queue; see *Tickets Left Assigned to a Deleted User Go Back to the Queue (#524)*) 000055 (the text format columns; existing text is marked plain; see *Markdown in Ticket Text (#443)*), 000056 (`tickets.source_channel`; every existing ticket is marked `web`; see *Existing Tickets Are Marked `web`, Even If They Came by API or MCP (#130)*), 000057 (`email_template_overrides`, the table that holds edited email wording; see *Administrators Can Edit the Wording of the Emails (#158)*), 000058 (`email_template_overrides.html`, a nullable column; NULL means no HTML part, so every mail stays plain text), 000059 (`custom_field_defs.retired_options`, a nullable JSONB column; see *Retiring and Deleting Custom-Field Options (#603)*) and 000065 (`custom_field_assignments.visible_to_guests`, default false, so no guest is offered a field until an administrator says so; see *Guests and MCP Can Send Custom Fields (#627)*). **Stop every old (1.2 or earlier) instance before 000055 and 000056 run:** both remove a column default, so an instance still on the old version cannot create tickets or replies afterwards. Those that say so are safe to apply on a running instance. 000059 and 000065 are two of them: each adds a column and rewrites no row. So is 000062 (`ticket_replies.body_tsv`, a nullable column and a trigger; see *Search Can Include Replies (Migration 000062)*). 000067 (`sla_records.response_at_risk_at` and `resolution_at_risk_at`, `users.email_notify_sla`, and the settings `sla_alerts_enabled` and `staff_email_sla_override`; see *SLA Breach and At-Risk Alerts (#670)*) adds nullable columns and one column with a default, and inserts settings rows only where the install has none; it rewrites no ticket and is safe to apply on a running instance.

**Migrations 000066 to 000069** are the passkey policy (#616), the SLA alerts (#670), the dashboard's resolved-date index (#675) and the CTI descriptions, in that order. **Migration 000071** is the dark mode choice (#709: `users.theme`, a column with a default, no row rewritten, safe to apply on a running instance); it comes after the migrations before it in the same way. Land them in that order: the migration runner never applies a version below the one a database is already at, so a migration that lands later under a lower number than one already applied is skipped.

**Migration 000070** creates the site icon tables (#708; see *Site icon and home screen (#708)*).

**Migrations 000072 to 000074** are the API hardening: 000072 deletes the API keys of deleted, disabled and requester owners and writes an audit entry per account (irreversible; run the query in *Keys follow their owner* first), 000073 stores signup-link tokens hashed (stop every 1.2 replica before migrating; its rollback deletes the pending signups made since), and 000074 adds `oauth_clients.last_used_at`. The two after them, the audit trail's provenance and the MCP connections' tables, are described under *Migrations in this release*. The runner never applies a version below the one a database is already at: a beta database that saw other numbers for the same features must be rebuilt.

**Migration 000079 `ticket_ccs`** creates the copy recipient tables and the columns on guest links, replies, attachments and password reset links (see *Copy Recipients (CC)*). It has no data step: no copy exists until someone adds one, and no settings row is written. Copies stay off after the upgrade because `ticket_cc_enabled` is absent, and an absent value reads as off.

**Migration 000083 `custom_field_staff_only`** adds `custom_field_defs.staff_only` (default false; see *Custom Fields: Staff-Only Fields (#603)*). The down **refuses while any field is staff only**.

**Migration 000084 `custom_field_locked`** adds `custom_field_defs.locked_once_resolved` (default false; see *Custom Fields: Locked Once Resolved (#603)*). The down drops the column and does not refuse.

**Migration 000085 `custom_field_required_to_resolve`** adds `custom_field_assignments.required_to_resolve` (default false; see *Custom Fields: Required to Resolve (#603)*). The down drops the column and does not refuse.

**Migration 000081 `group_archive`** adds `groups.active` and makes `tickets.assignee_group_id` `ON DELETE RESTRICT`. The down puts `ON DELETE SET NULL` back and drops the column: the archive state is lost, so **every archived group is active again** and can be routed to; group audit entries already written stay in `audit_log`.

**Migration 000082 `cti_levels_on_upgrade`** stores the three #711 switches as on for an upgraded install; its down does nothing.

**Migration 000087 `idempotency_keys`** adds the table of Idempotency-Keys (*Safe retries*). The down drops it: the keys are forgotten, so a client that retries a request sent before the downgrade gets a second ticket or reply, as under 1.2.0, which has no keys.

**Migration 000101 `drop_sla_outbox_rows`** has a down that does nothing: the rows it deleted stay deleted.

**Migration 000099 `first_password_allowed`** drops the CHECK and the column. An imported account that had not yet chosen a password keeps an empty one and reads as a single sign-on account, so Forgot password mails it nothing: an administrator sets a password for it.

**Migration 000102 `temporary_password`** drops the CHECK and the column. A temporary password not yet changed then never expires; it still has to be changed at the next sign-in.

**Migration 000098 `audit_actor_role`** drops its two insert triggers, its four checks, the five stamp columns (`audit_log.actor_role`, `audit_log.named_roles`, `audit_log.role_stamped`, `ticket_status_history.changed_by_role`, `ticket_status_history.role_stamped`), the function `audit_role_read` and the table `audit_role_snapshot`. **Four functions stay**: `audit_named_user_ids`, `audit_named_roles`, `audit_log_stamp_roles` and `ticket_status_history_stamp_role`. Nothing calls them once the triggers are gone, and up replaces them. **The role stamps and the snapshot are lost**: every other field of the entries and status rows stays. A later up takes a new snapshot of the roles held at that time, and the entries written before it then read that snapshot.

**Migration 000097 `sso_link_needs_provider`** drops its two checks and nothing else. Run its down file before 000095's.

**Migration 000096 `smtp_stale_rows`** has a down that does nothing: the rows it deleted stay deleted.

**Migration 000095 `sso_link_provider`** drops `users.saml_provider` and `users.oidc_provider`, and links are used again whichever provider they were made at. Where one identifier is linked at two providers, the account changed last keeps it. See *Single sign-on: a link belongs to its identity provider*.

**Migration 000094 `mfa_lock_count`** drops `users.mfa_lock_count`. Only the count of second-factor locks is lost.

**Migration 000093 `saml_subject_unique`** restores the plain index on `users.saml_subject`. An identity the upgrade cleared stays cleared.

**Migration 000092 `ticket_links_target_index`** drops the index `ticket_links_target_idx`. No data changes.

**Migration 000091 `password_reset_epoch`** drops `password_reset_tokens.account_epoch`: a link mailed before a recovery works again for the rest of its 30 minutes.

**Migration 000090 `email_lower_case`** drops the check `users_email_lower` and nothing else: addresses stay lower case, retired deleted twins stay retired, and the original spellings are lost (restore the backup to get them). See *Email addresses ignore case*.

**Migration 000089 `admin_domain_exemption`** adds `users.domain_exempt` and its CHECK. The down drops both: every administrator's choice is lost, so the allowed-domain list applies to every administrator again, and an administrator who signs in only through single sign-on with an address off the list is refused `domain_not_allowed`. Rolling the binary back to a build without this feature has the same effect. The way back in is `server unlock <email>`, or clearing or extending the list.

**Migration 000088 `webhook_message_layouts`** adds `webhook_configs.message_layouts`. The down drops the column: every hook's layouts are lost and every hook sends its default messages. 000086 is not used (the migration was renumbered from it), so a database at 88 has no version 86 to go back to.

A database that ran a 1.3.0 beta build containing `000046` before `000043` to `000045` were merged would skip them: see *Ticket Followers (#441)*.

If you downgrade, the `down` migration of 000041 deletes the OAuth service users; see *OAuth Clients Now Act Through a Service User*.

## Rolling Back to 1.2.0

Migrations are forward-only as far as the server is concerned: it never runs one backwards, and there is no command for it. **A rollback is possible by hand. It discards everything that only 1.3.0 has, and it removes 1.3.0's security fixes.** Take it only if you must. This procedure was run end to end: a database upgraded from 1.2.0 with 1.3.0 activity on it was taken back to version 21, its schema matched a 1.2.0 database (same tables, columns, indexes and constraints; the one difference is below), and the 1.2.0 server then started on it and signed people in, served tickets, attachments, API keys and OAuth tokens, and kept the replies and tickets written under 1.3.0.

### Security: what you give up

1.2.0 does not have these 1.3.0 fixes, and a rollback runs without them. Weigh that before you start, and put the instance behind your own network controls until you move forward again:

- **Postgres is published on every network interface.** 1.2.0's Compose file publishes the database as `5432:5432` with the password `helpdesk`. Docker handles a published port before the host firewall sees it, so closing the port in `ufw` or `firewalld` does not protect it. 1.3.0 binds it to `127.0.0.1`. **The procedure below edits 1.2.0's Compose file to bind it to loopback and checks the result before it starts anything; do not skip that step.**
- Attachments: the download route refusing a request that is going to be rendered (`Sec-Fetch-Dest`), which is what stops an uploaded file being shown on the help desk's own origin.
- **API keys:** the restrictions in *Staff Can Create Their Own API Keys* (a key can create keys and OAuth clients again, write users and group membership, and change the settings that decide who sees tickets), the expiry every new key needed, and the fix that stopped a key deleting another administrator's key. Also the API hardening: 1.2.0 has no origin check on `/api/` (a page on a sibling site can post with a signed-in person's cookie), no fresh-proof rule for making credentials, lets a key change any setting, create webhooks and delete OAuth clients, signs webhooks over the body alone, has no webhook address range check for 6to4 or Teredo, and keeps signup links unhashed.
- SAML: hand-over cookies that can only be used once.
- MCP: the `Origin` check, the 1 MiB request cap and the binding of an SSE session to the credential that opened it.
- Others listed in these notes, among them the bcrypt cost, the 72-byte password limit, the 5-minute limit on a half-signed-in session, and the `404` for a ticket you may not see.

### What you lose

Each `down` migration undoes its `up`. These are dropped or deleted, and cannot be brought back except from the backup you take first:

- **Nothing from secrets at rest (000078).** Once unsealed, every secret is plaintext again. The down drops `secret_key_check` and `users.mfa_fp`, which hold no data a 1.2.0 install uses.
- **Passkeys** (`webauthn_credentials`, 000029) and **guest links** (`guest_access_tokens`, 000022). People re-register their passkeys; a guest needs a new link.
- **The notification queue** (`notification_outbox`, 000031): any mail or webhook delivery still waiting is gone.
- **Webhook delivery history** (000037), each hook's **payload format** (Slack, Teams, Discord, Jira, 000026), its **ticket filter** (000038), its **message layouts** (000088: hooks send the default messages) and its last-delivery status (000034). Hooks go back to plain JSON.
- **Attachment scan results** (hash, detected type, virus name, quarantine flags, 000023) and the **reputation cache** (000024).
- **SLA**: pause bookkeeping (000025), the frozen elapsed times (000027), and every superseded SLA record (000043), the history a reopen kept.
- **SLA alert stamps and switches** (000067): `sla_records.response_at_risk_at` and `resolution_at_risk_at` are dropped, so the record of which targets were already announced at risk is forgotten (after you upgrade again, a target still at risk is announced only if the sweep finds it fresh, as for any new crossing), and every person's **SLA alerts** switch (`users.email_notify_sla`) is lost. The breach stamps are kept.
- **Dashboard index** (000068): the index `tickets_done_at_idx` is dropped. It is an index only and changes no data, so nothing is lost; 1.2.0 has no query that uses it, and upgrading again recreates it.
- **CTI descriptions** (000069): the `description` column on categories, types and items is dropped, so every description an administrator wrote is lost, and upgrading again starts from none. Nothing else changes; 1.2.0 never shows them.
- **Site icon** (000070): the tables `site_icon` and `site_icon_files` are dropped, so an uploaded icon, its generated files and its colour are lost and cannot be brought back except from the backup you take first; upgrading again starts with the built-in icon. The `site_short_name` row in the settings table is left, as 1.2.0 never reads it. Icons already on someone's home screen stay as they are.
- **Dark mode choice** (000071): the `users.theme` column is dropped, so every person's Light, Dark or Match my device choice is lost, and upgrading again starts everyone on Match my device. Nothing else changes; 1.2.0 has no dark theme and never reads it.
- **Reopen counts and restart points** (000047), **followers** (000046), **password reset links** (000049), the 30-day password clock (000044), the must-change-password flag (000045), **staff email preferences** (000042) and **API key issuer and webhook pause links** (000050).
- **OAuth service users** (000041): the users made for each client are deleted, and the database removes what hangs off them by cascade: their group memberships (and any sessions or API keys they held, though a service user is not meant to have any). The clients keep working without a user, as in 1.2.0. A ticket an OAuth client created with no explicit reporter becomes a guest ticket with no email address, named after the service user's display name (or keeping a guest name it already had); no mail is sent to it in 1.2.0, or after you upgrade again. After you upgrade again, such a ticket cannot be followed up, because it has no reporter and no email address; staff can open a new ticket instead. Replies, status history and the audit log entries a service user made keep their content but lose the link to the user, and a ticket assigned to one loses its assignee.
- **Text formats** (000055): `tickets.description_format` and `ticket_replies.body_format` are dropped. Description and reply text stays, but which posts were written as Markdown is forgotten, so Markdown posts written under 1.3 show as raw source, and 1.2.0 shows everything as plain text.
- **Source channel** (000056): `tickets.source_channel` is dropped, so every recorded `api`, `mcp`, `guest` and `phone` value is lost. Re-upgrading marks every ticket `web` again.
- **Edited email wording** (000057, 000058): the table `email_template_overrides` is dropped, so every edited email, the shared header and footer, and every HTML part go back to the shipped text. The text of each save, HTML included, stays in the `audit_log` table. 1.2.0 has no audit page, so after a rollback it can be read only with SQL; it shows in the Audit Log again after you upgrade again. Rolling back 000058 alone drops only the HTML parts.
- **Retired custom-field options** (000059): the down migration is `DROP COLUMN` on `custom_field_defs.retired_options`, so the retired options are lost. `options` never held them, so each ends up in neither list. The tickets that hold one keep their value and keep showing it. After you upgrade again the option is still in neither list: setting a ticket to it is refused (`400 bad_request`, "not a valid option"), the same as for a value left behind by removing an option under 1.2.0. Add its text back to the field's options if you want it offered again. The audit entry for the retirement stays in the `audit_log` table (1.2.0 has no audit page).
- **Custom fields offered to guests** (000065): the down migration is `DROP COLUMN` on `custom_field_assignments.visible_to_guests`, so every choice of which fields guests are offered is lost. 1.2.0 offers guests none, and the tickets already filed keep their values. After you upgrade again every attachment is off, and each field must be offered again. The same down migration drops `custom_field_defs.max_length`, so the administrators' own limits on a value are lost and each field goes back to its type's. The audit entries that recorded the choices stay in the `audit_log` table. **Long custom-field values are cut** (also 000065): the same down migration puts back the index `(field_def_id, value)`, which cannot hold a value over about 2,704 bytes. So **any value over 2,600 bytes is first cut to its first 650 characters** (at most 2,600 bytes). That includes values the old index could hold only because they compress well (a long run of one character, say): 1.2.0 stored those, and the down migration cuts them too, because the check is on length, not on whether the old index would have accepted the value. The cut text is lost for good. Values of 2,600 bytes or fewer are not touched. Upgrading again does not bring the cut text back.
- **Staff-only custom fields** (000083): the down migration **refuses while any field is staff only** and names where to clear it (Admin → Custom Fields, **Who sees it**), because the column is dropped and 1.2.0 would show those values to requesters. Once none is staff only, the down drops `custom_field_defs.staff_only`, which holds nothing else; every field is requester-and-staff again after you upgrade.
- **Custom fields locked once resolved** (000084): the down migration drops `custom_field_defs.locked_once_resolved`, so every lock is lost and staff may change those values on a resolved ticket again after you upgrade again, each field to be locked again by hand. Nothing is exposed by it, and no value changes. The audit entries that recorded the locks stay in `audit_log`.
- **Custom fields required to resolve** (000085): the down migration drops `custom_field_assignments.required_to_resolve`, so every gate is lost and tickets can be resolved without those fields again after you upgrade again, each place to be set again by hand. Nothing is exposed by it, and no value changes. The audit entries that recorded the settings stay in `audit_log`.
- **API keys deleted by the upgrade** (000072): the down migration does nothing. The keys of deleted, disabled and requester owners that 000072 removed are not restored (a key is stored only as its hash); the `api_keys_revoked` audit entries it wrote stay in `audit_log`. Issue new keys.
- **Pending signups made since the upgrade** (000073): the down migration deletes every pending signup made since the upgrade (the rows with no old-style `token`), because the 1.2.0 column cannot hold them; those people sign up again. Signup links mailed under 1.3.0 stop working. Accounts already verified are not affected. Stop 1.3.0 before you run it, and note that a 1.2 process cannot read a pending signup written by 1.3.0.
- **OAuth client last-used** (000074): `oauth_clients.last_used_at` is dropped, so the "Last used" column starts again at "Never used" after you upgrade. Nothing else changes.
- **Audit provenance** (000075): `audit_log.via`, `credential_kind` and `credential_id`, their three constraints and `audit_log_credential_idx` are dropped. **Every entry's door and credential is lost for good**, those written under 1.3.0 included: the Audit Log shows no "via" chip and no Door filter result, and re-upgrading does not bring them back (the entries carry nothing to rebuild them from). The entries themselves, their actors and their diffs stay.
- **MCP connections** (000076): `oauth_public_clients`, `oauth_grants`, `oauth_authorization_requests` and `oauth_tokens` are dropped, and so are `users.session_epoch` and `sessions.account_epoch`. Before the columns go, every session whose epoch is not its account's is deleted: those are sessions a recovery ended (a password or MFA reset, a disable, sign out everywhere) that only the epoch kept dead, and 1.2.0, which has no epoch, would load them again. **Every connection ends** (each assistant answers `401` and must be connected again from its app, after you upgrade again), every app that registered itself is forgotten, and every pending approval is lost. The two settings rows stay, and 1.2.0 never reads them. Audit entries about connections stay in `audit_log`.
- **Group archive state** (000081): `groups.active` is dropped, so every archived group is active again and can be given tickets and routed to, and the database again sets a group to empty on a ticket when the group is deleted (`ON DELETE SET NULL`). Group audit entries stay in `audit_log`.
- **SAML identities** (000093): the index goes back to a plain one; cleared identities do not come back.
- **Ticket link index** (000092): `ticket_links_target_idx` is dropped. It is an index only, so nothing is lost; upgrading again recreates it.
- **Reset link epoch** (000091): `password_reset_tokens.account_epoch` is dropped; the table itself goes with 000049.
- **Email addresses** (000090): the rule `users_email_lower` is dropped. Every address stays lower case (1.2.0 lower-cases every input, so it expects lower-case rows), the deleted accounts the migration retired stay retired, and the original capitals are not recoverable except from the pre-upgrade backup.
- **Domain exemptions** (000089): `users.domain_exempt` is dropped, so the allowed-domain list applies to every administrator again, and 1.2.0 has no exemption to keep one off it. An administrator who signs in only through single sign-on with an address off a non-empty list is refused; `server unlock <email>` or clearing the list is the way back.
- **Idempotency keys** (000087): the table `idempotency_keys` is dropped, so every key is forgotten. Nothing else is stored in it, and 1.2.0 has no keys; after you upgrade again clients start with none.
- **Used SAML hand-over cookies** (000035): the table `spent_saml_handovers` is dropped. It holds only short-lived replay-protection rows, and 1.2.0 does not make those cookies single-use.
- **Rate-limit counters** (000063): the table `rate_limit_counters` is dropped, so every limit starts again with a full budget. Nothing else is stored in it, and 1.2.0 counts in memory.
- **Ticket list indexes** (000060, 000061): the four indexes `tickets_updated_at_idx`, `tickets_guest_name_trgm_idx`, `tickets_guest_email_trgm_idx` and `tickets_type_id_idx` are dropped. Nothing is lost, and 1.2.0 has no query that uses them; upgrading again recreates them.
- **Which links are follow-ups** (000064): `ticket_links.follow_up` is dropped. The links stay, and under 1.2.0 nothing reads the flag. After you upgrade again the marker is worked out afresh by the same rule, from the tickets' requesters.
- **Audit log search indexes** (000030): three indexes on `audit_log` (by time, actor and action) are dropped. Nothing is lost, and 1.2.0 has no query that uses them; upgrading again recreates them.
- **Reply search column** (000062): `ticket_replies.body_tsv`, its trigger and its two indexes are dropped. It is derived from the reply text, so nothing is lost, and 1.2.0 has no query that uses it. Upgrading again adds the column and the server fills it in the background (see *Search Can Include Replies (Migration 000062)* for how long that takes on a large table).
- **Custom field default** (000040): `custom_field_assignments.visible_on_new` goes back to a column default of `true`. Existing rows are untouched.
- **The generated JWT signing key** (`instance_secrets`, 000036). 1.2.0 needs its own `JWT_SECRET` in `docker/.env`: set a random secret of at least 32 bytes (for example `openssl rand -base64 48`). 1.2.0 only warns about a weak or example secret and signs with whatever you give it, and 1.3.0 discarded published example values as well as short and unset ones, so a value that 1.3.0 ignored is not safe to reuse. Every OAuth client fetches a new token either way.
- Pending signups that 1.3.0 created without a name or password (000032, 000033).
- **Which attachments a guest uploaded** (000054): `attachments.uploaded_by_guest` is dropped. The files stay; the record of who attached them is forgotten.

**Not undone** (they repair or seed data and have no inverse; their `down` does nothing): `000028`, `000039`, `000052`, `000053`, `000072` (the API keys it deleted) and `000080` (the retired beta keys it deleted); `000082` (the three #711 switches it stored) stays too. The three staff-email overrides `000052` stored stay in the settings table, the settings `000067` wrote (`sla_alerts_enabled`, `staff_email_sla_override`) stay too, and the tickets `000053` returned to the queue stay unassigned. 1.2.0 never reads those settings (nor the three #711 switches `000082` stored). Settings rows 1.3.0 wrote stay in the table. Passwords hashed at the new cost still work on 1.2.0.

**Rolling back to an older 1.3 build instead (one without SLA alerts).** The older build has no file for migration 000067 and, like 1.2, will not start on a database at that version, so the 000067 `down` file has to be run first. That step does not touch the notification queue, so SLA rows already queued reach the older build, which has no webhook name and no email template for them: the `sla.*` and `staff.sla_*` rows are dropped silently, no mail or webhook goes out, and SLA alerts stop. A hook on `*` never received them from that build, and a hook that names `sla.breached` or `sla.at_risk` keeps the name in its list but is sent nothing, because the older build discards any event it has no webhook name for before it looks at the hooks.

**One difference from a 1.2.0 database:** `ticket_replies.guest_token` is the last column of the table instead of the fourth. Nothing reads columns by position.

### Procedure

You need a checkout of the **1.3.0** release, because the `down` files live in it (`backend/internal/database/migrations`) and 1.3.0 is deployed from an image, so a checkout may not exist or may be at another version. Check out the release first, from the directory your Compose stack was started in:

```sh
cd go-help-desk
git fetch --tags
git checkout v1.3.0
cd docker
```

0. **Clear Who sees it on every staff-only custom field, first, while the app is still running.** Only needed if any field is staff only (Admin → Custom Fields; the 000083 down refuses while one is, and says so). It has to come first: it is done in the running app, and after step 2 the app waits in maintenance mode instead of running, so it cannot come after the unseal. Do it before step 3 too, not after: the script stops at 000083, and by then 000085 and 000084 have already been rolled back, so the only way on is the backup. Clearing the setting **shows that field's values to requesters on 1.2.0**, on your own hand. If they must stay hidden, delete the values first (on each ticket, or in the database), then clear the setting. Deleting the values alone does not lift the refusal. `rollback.sh` checks for this before it runs anything and stops with the message if a field is still staff only. If the app is already stopped, start it, do this, and go on to step 1.
1. **Stop the app and take a backup.** Do not skip this: the steps below delete data. Until step 5 starts 1.2.0, nothing may start the app: after step 2 a 1.3.0 start waits in maintenance mode and seals nothing, but the rollback is not finished until step 5.

   ```sh
   docker compose stop app
   docker compose exec -T db pg_dump -U helpdesk helpdesk > ../backup-before-rollback.sql
   ```

2. **Unseal the stored secrets, with every replica stopped.** Only needed if any secret is sealed; an install that never stored a secret has none, and the down runs without it. The command refuses while a running server is connected to the database (a waiting server does not count), so it comes after the stop in step 1. Run it in a one-off container of the 1.3.0 image (the Compose file you checked out is 1.3.0's; `--no-deps` keeps `db` as it is and does not start the app), with `SESSION_SECRET` set to the value in use, which Compose reads from `docker/.env`:

   ```sh
   docker compose run --rm --no-deps app unseal-secrets --confirm
   ```

   It writes every secret back as plaintext and leaves the unseal marker in the check row (key id and canary empty) instead of deleting the row. It refuses, and lists the values, if any cannot be opened: unsealing part of them would leave a rollback running with silently broken secrets. Without this step the 000078 down refuses, and says so. **Do not start the app between this step and step 5 (which starts 1.2.0).** A start now waits in maintenance mode (verdict `waiting-unsealed`) and seals nothing, so it does not undo the unseal; the reason to keep it stopped is that the rollback is not finished until step 5. If a start does happen, stop the app again before going on. `rollback.sh` checks for sealed values before it runs anything and stops with a message if there are any; run this step again if it does.

3. **Run the down migrations**, newest first, each in its own transaction, starting from the version the database is at. Save this as `rollback.sh` in `go-help-desk/docker` and run `bash rollback.sh`:

   ```sh
   set -euo pipefail
   MIG=../backend/internal/database/migrations
   PSQL="docker compose exec -T db psql -U helpdesk -d helpdesk -v ON_ERROR_STOP=1"
   current=$($PSQL -Atc "SELECT version FROM schema_migrations")
   case "$current" in ''|*[!0-9]*) echo "database version '$current' is not a number: stop"; exit 1;; esac
   top=$(ls $MIG/*.down.sql | sort | tail -1 | xargs basename | cut -c1-6)
   if [ "$current" -gt $((10#$top)) ]; then
     echo "database is at $current but this checkout stops at $top: check out the release you run (v1.3.0)"; exit 1
   fi
   if [ "$current" -ge 78 ]; then
     sealed=$($PSQL -Atc "SELECT (SELECT count(*) FROM settings WHERE value #>> '{}' LIKE 'enc:v1:%') + (SELECT count(*) FROM webhook_configs WHERE secret LIKE 'enc:v1:%') + (SELECT count(*) FROM users WHERE mfa_secret LIKE 'enc:v1:%')")
     if [ "$sealed" != 0 ]; then
       echo "$sealed stored secret(s) are sealed: run the unseal (step 2) with the app stopped and run this again; nothing was changed"; exit 1
     fi
   fi
   if [ "$current" -ge 83 ]; then
     staff_only=$($PSQL -Atc "SELECT count(*) FROM custom_field_defs WHERE staff_only")
     if [ "$staff_only" != 0 ]; then
       echo "$staff_only custom field(s) are staff only: clear Who sees it on each (step 0) and run this again; nothing was changed"; exit 1
     fi
   fi
   dirty=$($PSQL -Atc "SELECT dirty FROM schema_migrations")
   if [ "$dirty" != f ]; then
     echo "the database is marked dirty: a migration failed part-way; restore the backup, do not continue"; exit 1
   fi
   echo "database is at version $current"
   for f in $(ls $MIG/*.down.sql | sort -r); do
     name=$(basename "$f")
     v=$((10#${name:0:6}))
     if [ "$v" -gt "$current" ]; then continue; fi
     if [ "$v" -le 21 ]; then break; fi
     echo "rolling back $name"
     $PSQL --single-transaction < "$f" || { echo "STOPPED at $name: restore the backup"; exit 1; }
   done
   $PSQL -c "UPDATE schema_migrations SET version = 21, dirty = false"
   ```

   There is no `000048`; the script skips it because there is no file. If it stops, the failed file made no change (it ran in a transaction) but the ones before it did: restore `backup-before-rollback.sql` rather than continue.

4. **Check out 1.2.0 and bind Postgres to loopback, before anything starts.** 1.2.0's Compose file would publish the database on every interface (see *Security* above), so edit it first, then check it. Save this as `bind.sh` in `go-help-desk/docker` and run it with `bash bind.sh`, from the directory you ran `rollback.sh` in:

   ```sh
   set -euo pipefail
   cd ..
   git checkout v1.2.0
   cd docker
   sed -i.bak 's/"5432:5432"/"127.0.0.1:5432:5432"/' docker-compose.yml
   rm -f docker-compose.yml.bak
   cfg=$(docker compose config)
   if [ "$(printf '%s\n' "$cfg" | grep -c 'target: 5432')" != 1 ] \
      || ! printf '%s\n' "$cfg" | grep -B1 'target: 5432' | grep -q 'host_ip: 127.0.0.1'; then
     echo "Postgres is not bound to 127.0.0.1 only: do NOT start the stack"; exit 1
   fi
   echo "ok: Postgres is bound to 127.0.0.1 only"
   ```

   `git checkout v1.2.0` needs a clean working tree, so it also stops you if you have changed tracked files. If the check fails, stop and fix `docker-compose.yml` by hand until `docker compose config` shows `host_ip: 127.0.0.1` on the `5432` binding and no other. Do not use a `docker-compose.override.yml` for this: Compose before 2.24.4 ignores the `!override` tag without a warning and publishes the port on both.

5. **Start 1.2.0**, only once step 4 has printed `ok`. It builds the app from source, the way 1.2.0 did:

   ```sh
   docker compose up -d --build
   ```

   Keep your `docker/.env`, and make sure it has a `JWT_SECRET` as described above: 1.2.0's Compose file refuses to start without one.

6. **Check it.** Sign in as an administrator, open a few tickets, and download an attachment. `SELECT version, dirty FROM schema_migrations` should say `21 | f`. `docker compose port db 5432` should say `127.0.0.1:5432`.

To go forward again, run `git checkout -- docker-compose.yml` in `go-help-desk/docker` to drop the edit from step 4, then `git checkout v1.3.0` (it refuses while the file is changed) and start it: it runs every migration from 22, and says so in the log (`database migrated from 21 to 97`).
