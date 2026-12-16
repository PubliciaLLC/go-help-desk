---
title: Code map
type: moc
area: code-map
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
aliases: []
---
# Code map

One note per backend package under `backend/internal` (the database store packages share one note) and one for each frontend source folder that has one (`api`, `components`, `lib`, `pages`, with `pages/admin` in its own note, and `store`): what it owns, what it may import, its key symbols, who calls it and which chapters it serves. Not yet covered: `backend/cmd/server`, and the frontend folders `hooks`, `assets`, `styles` and `test`. Notes for them are not yet written and are not in [[note-inventory]]; the frontend area checklist is not met until they are. The router, `frontend/src/router.tsx`, is covered by [[fe-pages]]; `frontend/src/App.tsx` and `frontend/src/main.tsx` are covered by no note.

Every note below is listed in [[note-inventory]], which gives each note's status.

## Notes

### Backend

- [[pkg-admin]]: backend/internal/domain/admin
- [[pkg-attachment]]: backend/internal/domain/attachment
- [[pkg-attempt]]: backend/internal/domain/attempt
- [[pkg-audit]]: backend/internal/domain/audit
- [[pkg-auth]]: backend/internal/domain/auth
- [[pkg-cannedresponse]]: backend/internal/domain/cannedresponse
- [[pkg-capability]]: backend/internal/domain/capability
- [[pkg-catalogue]]: backend/internal/domain/catalogue
- [[pkg-category]]: backend/internal/domain/category
- [[pkg-connection]]: backend/internal/domain/connection
- [[pkg-customfield]]: backend/internal/domain/customfield
- [[pkg-dashboard]]: backend/internal/domain/dashboard
- [[pkg-emailtemplate]]: backend/internal/domain/emailtemplate
- [[pkg-group]]: backend/internal/domain/group
- [[pkg-notification]]: backend/internal/domain/notification
- [[pkg-passwordreset]]: backend/internal/domain/passwordreset
- [[pkg-plugin]]: backend/internal/domain/plugin
- [[pkg-registration]]: backend/internal/domain/registration
- [[pkg-report]]: backend/internal/domain/report
- [[pkg-siteicon]]: backend/internal/domain/siteicon
- [[pkg-sla]]: backend/internal/domain/sla
- [[pkg-tag]]: backend/internal/domain/tag
- [[pkg-ticket]]: backend/internal/domain/ticket
- [[pkg-user]]: backend/internal/domain/user
- [[pkg-viewer]]: backend/internal/domain/viewer
- [[pkg-webauthn]]: backend/internal/domain/webauthn
- [[pkg-antivirus]]: backend/internal/antivirus
- [[pkg-apierr]]: backend/internal/apierr
- [[pkg-atrest]]: backend/internal/atrest, the cipher for secrets at rest (keys from SESSION_SECRET, sealed envelopes).
- [[pkg-config]]: backend/internal/config
- [[pkg-cmd-server]]: backend/cmd/server, the binary's main package and its operator subcommands.
- [[pkg-database]]: backend/internal/database (core: migrate, tx, txrunner, dbretry, secretstore)
- [[pkg-database-stores]]: backend/internal/database/*store: one table of all store packages
- [[pkg-dbgen]]: backend/internal/dbgen (sqlc output)
- [[pkg-mcp]]: backend/internal/mcp
- [[pkg-middleware]]: backend/internal/middleware
- [[pkg-ratelimit]]: backend/internal/ratelimit
- [[pkg-reputation]]: backend/internal/reputation
- [[pkg-safehttp]]: backend/internal/safehttp
- [[pkg-server]]: backend/internal/server
- [[pkg-notify]]: backend/internal/server/notify
- [[pkg-testutil]]: backend/internal/testutil
- [[pkg-ui]]: backend/internal/ui
- [[pkg-updatecheck]]: backend/internal/updatecheck
- [[pkg-version]]: backend/internal/version

### Frontend

- [[fe-api]]: frontend/src/api
- [[fe-components]]: frontend/src/components
- [[fe-lib]]: frontend/src/lib
- [[fe-pages]]: frontend/src/pages
- [[fe-pages-admin]]: frontend/src/pages/admin
- [[fe-store]]: frontend/src/store

## Related DESIGN.md sections

None directly. [[design-map]] maps every DESIGN.md heading to a note.
