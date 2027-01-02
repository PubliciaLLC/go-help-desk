# Go Help Desk

A self-hosted help desk for teams that want full control. Single binary, batteries included.

[![License: AGPL v3](https://img.shields.io/badge/License-AGPL_v3-blue.svg)](LICENSE)

![Dashboard](https://raw.githubusercontent.com/PubliciaLLC/go-help-desk/gh-pages/screenshots/02-dashboard.png)

**Documentation: https://gohelpdesk.org.** Install, configuration, upgrade notes, the admin guide and the API reference live there.

---

## What it is

Go Help Desk is an open-source ticket management system. Staff submit and track support requests. Support teams triage, respond, and resolve them. Everything runs on your infrastructure.

- **No cloud required.** PostgreSQL + a single Go binary.
- **No SaaS lock-in.** Your data stays where you put it.
- **Pulls and runs in one command.**

## Features

- CTI classification (Category → Type → Item), custom statuses, linked tickets, and follow-up tickets for closed ones
- Optional descriptions on categories, types and items, shown beneath the Category, Type and Item chooser
- Local, SAML 2.0 and OIDC sign-in; TOTP or passkey as a second factor
- Roles (Admin, Staff, User), groups, and group scoping by CTI category
- Guest submission and self-service signup, both off by default
- Custom fields, tags, canned responses, and full-text search
- Optional SLA tracking, with email and webhook alerts when a target is breached or at risk; resolved tickets close automatically after a configurable reopen window
- A dashboard with your queue; staff and administrators also get the tickets that need attention and a 30-day created-and-resolved trend
- Reports for staff and administrators: time to resolve, first response, SLA attainment, reopens, backlog and volume, exported as CSV or PNG
- API keys for administrators, and for staff when an administrator allows it. Every new key expires, and keys cannot create keys, write users, change settings or create webhooks; those need a signed-in person
- Markdown in tickets: a formatting editor, strict rendering (no raw HTML, no images), and older text left as plain text
- Staff can file a ticket for a requester, an existing user or a typed email address, and mark it as a phone call
- Each ticket records how it arrived (web, API, MCP, guest form or phone); staff see it, requesters do not
- For staff and administrators, ticket list views in the sidebar: Assigned to Me, My Group's Tickets, Available (administrators always; staff when an administrator allows it), and Search over every ticket you can see
- Light and dark themes, or follow the device; each person's choice is saved to their account
- Readable audit log with opt-in retention
- Email notifications, queued with retries. Staff are emailed about their tickets and can follow a ticket
- Staff and administrators can add other staff members and administrators as followers of a ticket, and remove followers
- Administrators can edit the wording of all 24 emails, plus a shared header and footer, with a live check and a test send. Each can have an optional HTML part. Never ticket content
- Reopened tickets are flagged, raised one priority level the first time, and get a fresh SLA clock; staff can change a ticket's priority
- Webhooks (Slack, Teams, Discord and JIRA formats, or raw JSON; Slack and Teams new-ticket messages show the classification and the group or assignee), one delivery per change, retried on failure, with a delivery history and an optional ticket filter
- Attachments: content detection, optional ClamAV scanning and reputation lookups, download only
- REST API (OpenAPI 3.1 reference on the website) and an MCP server for AI assistant integration: 11 tools for staff and administrators, 9 for a requester, who can open, read and answer their own tickets and nothing more
- To keep AI assistants out, an administrator turns off **AI assistants (MCP)** under Admin → System → Authentication. Every `/mcp` request then answers `404`; the REST API and everyone's sign-in are untouched
- A person can connect their own AI assistant from the browser (OAuth 2.1 with PKCE, any role): the assistant gets its own one-hour token, which acts as that person on `/mcp` only and can be revoked from Account → Connected apps. It is off after an upgrade and on for a fresh install; an administrator switches it under **AI assistants (MCP)** and can limit which apps are allowed. `OAUTH_RATE_LIMIT_PER_MINUTE` sets the token endpoint's limit (default 600)

## Quick start

```sh
git clone https://github.com/PubliciaLLC/go-help-desk
cd go-help-desk/docker
cp .env.example .env   # set SESSION_SECRET and BASE_URL (JWT_SECRET is optional)
docker compose up -d
```

This pulls a published image. Nothing is compiled on your machine, and one image name covers both Intel and ARM, including Apple Silicon, because the Docker client picks the right architecture for you.

Open the address you set as `BASE_URL` (`http://localhost:8080` by default). It must be exactly what your browser's address bar shows, scheme, host and port, or sign-in and setup are refused (`403 origin_not_allowed`, naming both addresses). On a fresh database the app redirects to `/setup`, where you create the first admin account. If you set `SETUP_TOKEN` in `docker/.env` (at least 16 characters), setup asks for it, so whoever reaches an unconfigured instance first cannot take it. The setup route is permanently disabled once any user exists.

### Behind a reverse proxy

If nginx, Caddy, Traefik, a load balancer or similar stands in front of the help desk, set `TRUSTED_PROXIES` in `docker/.env` to that proxy's address and restart. Without a proxy, leave it empty.

- **What it does.** To the server, a request through a proxy comes from the proxy. When the proxy's address is listed, the server reads the visitor's own address from the `X-Forwarded-For` header the proxy adds. From any other address the header is ignored, because anyone can write one.
- **If you leave it out.** Every visitor looks like the proxy. The limits that count addresses (signup, guest forms, password reset, sign-ins at busy times) are then shared by everybody, and one visitor can use them up for all.
- **What to list.** The address the proxy connects from, as the server sees it, for example `TRUSTED_PROXIES=10.0.0.1`. Separate several with commas; ranges such as `192.0.2.0/28` work. For a proxy on the Docker host this is usually the gateway of the Docker network, and not `127.0.0.1`. **System → Authentication → Trusted networks** shows the address the server sees you at: before you set the variable that is the proxy's, afterwards it must be your own.
- **What not to list.** Anything but your proxies. A listed address may claim to be any visitor, so a range that includes clients lets them avoid the limits. Make sure nobody can go around the proxy to the published port: with the proxy on the same host, set `HTTP_BIND=127.0.0.1:8080`.
- **The proxy must send the header.** nginx: `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`. Only `X-Forwarded-For` is read.

`TRUSTED_PROXIES` names your proxies. **Trusted networks**, in the admin settings, names the networks people sign in from, whose sign-ins never wait at busy times. Set `TRUSTED_PROXIES` first: behind a proxy the server does not know, everybody has the proxy's address, and trusting that address would exempt everybody. The server refuses that where it can recognise the proxy, which it cannot when the proxy sends no forwarding header.

These are covered on the site:

- Building from source instead (needs Docker Buildx): https://gohelpdesk.org/docs/getting-started#build-from-source
- Pinning a version (`GHD_VERSION`): https://gohelpdesk.org/docs/getting-started#pin-version
- Virus scanning (ClamAV, opt-in): https://gohelpdesk.org/docs/getting-started#config-scanning

## Documentation

- [Getting started and configuration](https://gohelpdesk.org/docs/getting-started#configuration)
- [Admin guide](https://gohelpdesk.org/docs/admin-guide)
- [REST API guide](https://gohelpdesk.org/docs/api) and [API reference](https://gohelpdesk.org/docs/api-reference)
- [MCP server](https://gohelpdesk.org/docs/mcp)
- [Security advisories and reporting](https://gohelpdesk.org/docs/security), and [SECURITY.md](SECURITY.md)

## Backups

An installation is the database, the attached files and `docker/.env`, plus any Compose override files and your reverse proxy and TLS configuration. Back up all of them. The commands run from `docker/`.

```sh
# 1. The database: tickets, accounts and settings.
(umask 077 && docker compose exec -T db pg_dump -U helpdesk helpdesk > helpdesk.sql)
# 2. Attached files and the uploaded logo.
sudo sh -c 'umask 077 && tar -czf attachments.tar.gz data/attachments'
```

The third is `docker/.env`. Keep the `.env` that matches each dump. Its `SESSION_SECRET` opens the secrets stored in the database (webhook signing secrets, single sign-on keys and authenticator app secrets among them), so a restore needs the same value. Keep it apart from the database dump, and keep the dump private.

To restore, check out the release the backup was made with, or a newer one, put `docker/.env` back, and load the dump into an empty database:

```sh
docker compose down &&
sudo mv data/postgres data/postgres.old &&
docker compose up -d --wait db &&
docker compose exec -T db psql -U helpdesk -v ON_ERROR_STOP=1 --single-transaction helpdesk < helpdesk.sql
```

Continue only if this finished without an error. Delete `data/postgres.old` once the restore is checked.

```sh
sudo tar -xzf attachments.tar.gz &&
docker compose up -d
```

On a new machine there is no `data/postgres` to move; skip that line.

## Upgrading

Read the full notes before upgrading: [1.3.0](https://gohelpdesk.org/docs/upgrading-1.3.0) and [1.2.0](https://gohelpdesk.org/docs/upgrading-1.2.0).

**1.3.0**

- ClamAV is opt-in in Docker Compose. An install that relied on it stops scanning unless `docker/.env` sets `CLAMAV_ADDR` and `COMPOSE_PROFILES=antivirus` (#297). [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#clamav)
- The audit log is readable and kept forever by default. Retention is opt-in (#129). [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#audit)
- Signup: the name and password are chosen at email verification, and `POST /api/v1/auth/verify-email` now requires them (#360, #374). [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#signup)
- `guest_submission_enabled` needs a signed-in administrator (#177). [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#guest-setting)
- Reporters can attach files to replies (#175). [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#reporter-attachments)
- Building from source needs Docker Buildx (#297, #301). [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#buildx)
- `PATCH /api/v1/me/password` now needs `current_password`; a 1.2.0 script that sends only the new password fails. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#password-change)
- Guests can no longer upload files until an administrator turns on "Guests may attach files" (off by default, including after an upgrade). [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#guest-attachments)
- `MFA_ENABLED` and `GUEST_SUBMISSION_ENABLED` are removed. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#env-removed)
- Email never sends a password unencrypted, to any server, and sends mail without a password unencrypted only to a private address. Check your SMTP setup before upgrading. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#smtp)
- Accounts that have not signed in within 30 days of the first 1.3.0 start must reset their password. Administrators are exempt. When email is set up, the refused sign-in mails them a reset link. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#password-age)
- Raw JSON webhooks now carry ids only, and internal notes are their own event. A hook now gets one delivery per change, not one per kind of change. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#one-event)
- Staff and administrators can be emailed about their tickets once email is configured. On an upgraded install this starts off; turn it on under System → Email → Notifications. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#staff-email)
- API keys: a key can no longer create API keys or OAuth clients, write users or group membership, change any setting or status, upload a logo or icon, delete OAuth clients, or create or edit webhooks, and a new key needs an expiry. Scripts that do these break. A key lives and dies with its owner: disabling, deleting or demoting an account deletes its keys, and the upgrade deletes the keys of requesters, disabled and deleted accounts. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#api-keys) and [API hardening](docs/upgrade-notes-1.3.0.md#api-hardening-the-address-check-fresh-proof-and-what-keys-can-no-longer-do-read-this-one-first)
- `BASE_URL` must be the address people type in the browser, or every browser write, sign-in included, is refused. Creating credentials (keys, OAuth clients, users, passwords, second factors, webhooks, sign-in settings) asks for a proof of identity from the last 15 minutes; a script that signs in with a cookie jar calls `POST /api/v1/me/reauth` first. JSON requests need `Content-Type: application/json` and refuse unknown fields. Webhook receivers can verify the new timestamped signature (`X-GHD-Signature-V2`) and should then require it. [Details](docs/upgrade-notes-1.3.0.md#api-hardening-the-address-check-fresh-proof-and-what-keys-can-no-longer-do-read-this-one-first)
- After upgrading, the first administrator to sign in sees a one-time wizard for the new settings, and a weekly check for new releases is available but off unless you turn it on. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#after-upgrade-wizard)
- Descriptions and replies can be Markdown. Text written before 1.3.0 stays plain; REST defaults to plain unless it sends `format`, and MCP defaults to Markdown. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#markdown)
- Tickets now record how they arrived. Tickets that exist at upgrade are all marked `web`, even those that came by API or MCP. Sending `source_channel` to the API now fails with `400` (MCP `create_ticket` refuses it too). The one exception is `phone`, from a staff or administrator browser session that is filing for someone else (`reporter_user_id` or `reporter_email`). Stop every 1.2 instance before the upgrade runs. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#source-channel)
- A reply or internal note over 50,000 bytes is refused with `400 body_too_long`. Letters outside basic English and emoji take 2 to 4 bytes each. Longer posts already stored are shown collapsed. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#reply-limit)
- Email addresses must be ASCII, so that they compare reliably. New signups, administrator-created accounts and guest tickets with other characters are refused, and allowed email domains must be ASCII (use the `xn--` form). Existing accounts keep signing in. [Details](https://gohelpdesk.org/docs/upgrading-1.3.0#ascii-email)
- The web, the REST API and MCP now apply the same rules: a key, an OAuth client or an assistant never sees or does more than its owner could on the web. Requesters lose some REST fields and calls the web never offered them, and MCP changes in several ways (strings wrapped as untrusted text, unknown arguments refused, a list of tools per caller). [Details](docs/upgrade-notes-1.3.0.md#one-set-of-rules-for-the-web-the-api-and-mcp)
- People can connect their own AI assistant to `/mcp` (off after an upgrade; an administrator turns it on under AI assistants (MCP)). `/.well-known/` and `/oauth/` now belong to the help desk, so a `security.txt` served from this host must be served by your reverse proxy, and a connection ends when the person's role, password or second factors change. [Details](docs/upgrade-notes-1.3.0.md#mcp-connections-people-connect-their-own-ai-assistant-new-in-130)
- Locked out? `docker compose exec app /app/server unlock you@example.com` on the server. [Details](https://gohelpdesk.org/docs/getting-started#locked-out)

**1.2.0**

- API keys and OAuth clients created through the 1.1.1 admin UI stop working: the UI created them with no scopes, and scopes are enforced from 1.2.0. Credentials created through the API with scopes keep working. Everyone is signed out once, and sessions now last 7 days. [Details](https://gohelpdesk.org/docs/upgrading-1.2.0#credentials)
- Notification email no longer carries ticket content. [Details](https://gohelpdesk.org/docs/upgrading-1.2.0#email)
- Webhooks to private addresses are refused, and existing internal hooks stop silently. [Details](https://gohelpdesk.org/docs/upgrading-1.2.0#webhooks)
- Also: the [GHD tracking prefix](https://gohelpdesk.org/docs/upgrading-1.2.0#tracking-prefix), a [Content-Security-Policy](https://gohelpdesk.org/docs/upgrading-1.2.0#csp), [email validation](https://gohelpdesk.org/docs/upgrading-1.2.0#email-addresses), [staff-only tags](https://gohelpdesk.org/docs/upgrading-1.2.0#tags) and a [TOTP lockout](https://gohelpdesk.org/docs/upgrading-1.2.0#totp).

## Security researchers

Thank you to the researchers who reported vulnerabilities in Go Help Desk and agreed to be credited. Their reports are published as GitHub Security Advisories:

| Advisory | Reported by |
|---|---|
| [GHSA-5g72-m483-3v63](https://github.com/PubliciaLLC/go-help-desk/security/advisories/GHSA-5g72-m483-3v63): unauthenticated MCP ticket access and modification | [EQSTLab](https://github.com/EQSTLab) |
| [GHSA-26xr-728v-639v](https://github.com/PubliciaLLC/go-help-desk/security/advisories/GHSA-26xr-728v-639v): MCP server without authentication | [KezoSec](https://github.com/KezoSec) |
| [GHSA-q9g5-2fp5-hmmx](https://github.com/PubliciaLLC/go-help-desk/security/advisories/GHSA-q9g5-2fp5-hmmx): a regular user could read any ticket's replies and post to other users' tickets | [dizconnectz](https://github.com/dizconnectz) |

Reports whose advisories ship after the final 1.3.0 release are credited when those advisories are published. To report a vulnerability, follow [SECURITY.md](SECURITY.md); credit in the published advisory is the default unless you ask otherwise.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the development setup, tests and pull request process, and [docs/DESIGN.md](docs/DESIGN.md), the specification.

## License

[GNU Affero General Public License v3.0](LICENSE). Modifications, including hosting as a service, must be released under the same license.
