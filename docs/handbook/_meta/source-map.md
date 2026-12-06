---
title: Source map
type: meta
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: ""
---
# Source map

Generated from the code_sources of every note by `go run ./tools/handbookcheck -write-source-map`. Do not edit by hand.

| code path | notes |
|---|---|
<<<<<<< HEAD
| `backend/Dockerfile` | [[runtime-and-processes]] |
| `backend/cmd/server/**` | [[runtime-and-processes]] |
| `backend/cmd/server/auditretention.go` | [[background-jobs]], [[data-audit]] |
| `backend/cmd/server/jwtsecret.go` | [[configuration-loading]], [[data-instance-and-misc]] |
| `backend/cmd/server/main.go` | [[background-jobs]], [[configuration-loading]], [[data-mcp-connections]], [[layering-and-dependencies]], [[product-and-scope]], [[system-context]] |
| `backend/cmd/server/outbox_wiring.go` | [[events-and-outbox]] |
| `backend/cmd/server/passkeys.go` | [[configuration-loading]] |
| `backend/cmd/server/prepare_reply_search.go` | [[search-and-indexes]] |
| `backend/cmd/server/resetfactors.go` | [[transactions-and-atomic]] |
| `backend/cmd/server/sla_wiring.go` | [[background-jobs]] |
| `backend/cmd/server/unlock.go` | [[transactions-and-atomic]] |
| `backend/go.mod` | [[layering-and-dependencies]] |
| `backend/internal/antivirus/**` | [[data-attachments]], [[system-context]] |
| `backend/internal/apierr/**` | [[request-lifecycle]] |
| `backend/internal/apierr/apierr.go` | [[errors-and-envelope]] |
| `backend/internal/config/config.go` | [[configuration-loading]] |
| `backend/internal/config/insecure.go` | [[configuration-loading]] |
| `backend/internal/database/**` | [[layering-and-dependencies]] |
| `backend/internal/database/adminstore/**` | [[data-instance-and-misc]], [[settings-keys]] |
| `backend/internal/database/auditstore/**` | [[data-audit]] |
| `backend/internal/database/authstore/**` | [[data-credentials]], [[data-notifications]] |
| `backend/internal/database/authstore/authstore.go` | [[transactions-and-atomic]] |
| `backend/internal/database/cannedresponsestore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/categorystore/**` | [[data-catalogue-and-groups]] |
| `backend/internal/database/connectionstore/**` | [[data-mcp-connections]] |
| `backend/internal/database/connectionstore/runner.go` | [[transactions-and-atomic]] |
| `backend/internal/database/convert.go` | [[schema-conventions]] |
| `backend/internal/database/customfieldstore/**` | [[data-custom-fields]] |
| `backend/internal/database/db.go` | [[runtime-and-processes]], [[schema-conventions]] |
| `backend/internal/database/dbretry/dbretry.go` | [[transactions-and-atomic]] |
| `backend/internal/database/emailtemplatestore/**` | [[data-notifications]] |
| `backend/internal/database/groupstore/**` | [[data-catalogue-and-groups]] |
| `backend/internal/database/migrate.go` | [[migration-history]], [[runtime-and-processes]] |
| `backend/internal/database/migrations/**` | [[data-audit]], [[data-identity-and-sessions]], [[data-instance-and-misc]], [[data-tickets]], [[erd-overview]], [[migration-history]], [[schema-conventions]], [[search-and-indexes]] |
| `backend/internal/database/migrations/000001_init.up.sql` | [[data-attachments]], [[data-catalogue-and-groups]], [[data-credentials]], [[data-sla]] |
| `backend/internal/database/migrations/000009_custom_fields.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000013_type_category_consistency.up.sql` | [[data-catalogue-and-groups]] |
| `backend/internal/database/migrations/000019_sla_policy_tiers.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000021_search_indexes.up.sql` | [[data-catalogue-and-groups]], [[data-credentials]] |
| `backend/internal/database/migrations/000023_attachment_detection_and_quarantine.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000024_attachment_reputation.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000026_webhook_payload_format.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000027_sla_frozen_elapsed.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000031_notification_outbox.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000034_webhook_last_delivery.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000037_webhook_deliveries.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000039_drop_orphaned_field_assignments.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000040_assignment_visible_on_new_default.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000041_oauth_client_service_users.up.sql` | [[data-credentials]] |
| `backend/internal/database/migrations/000043_sla_record_rematch.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000050_api_keys_created_by.up.sql` | [[data-credentials]], [[data-notifications]] |
| `backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000057_email_template_overrides.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000058_email_template_html.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000059_custom_field_retired_options.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000067_sla_alerts.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000069_cti_description.up.sql` | [[data-catalogue-and-groups]] |
| `backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql` | [[data-credentials]] |
| `backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql` | [[data-credentials]] |
| `backend/internal/database/migrations/000076_mcp_connections.down.sql` | [[data-mcp-connections]] |
| `backend/internal/database/migrations/000076_mcp_connections.up.sql` | [[data-mcp-connections]] |
| `backend/internal/database/outboxstore/**` | [[data-notifications]] |
| `backend/internal/database/outboxstore/outboxstore.go` | [[events-and-outbox]] |
| `backend/internal/database/passwordresetstore/passwordresetstore.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/database/ratelimitstore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/registrationstore/registrationstore.go` | [[data-identity-and-sessions]] |
| `backend/internal/database/replyindex/**` | [[search-and-indexes]] |
| `backend/internal/database/replyindex/replyindex.go` | [[background-jobs]], [[data-tickets]], [[migration-history]], [[transactions-and-atomic]] |
| `backend/internal/database/reputationstore/**` | [[data-attachments]] |
| `backend/internal/database/secretstore.go` | [[data-instance-and-misc]] |
| `backend/internal/database/sessionstore/sessionstore.go` | [[authn-overview]], [[data-identity-and-sessions]] |
| `backend/internal/database/setupstore/**` | [[settings-keys]] |
| `backend/internal/database/setupstore/setupstore.go` | [[transactions-and-atomic]] |
| `backend/internal/database/siteiconstore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/slastore/**` | [[data-sla]] |
| `backend/internal/database/tagstore/tagstore.go` | [[data-tickets]] |
| `backend/internal/database/ticketstore/**` | [[data-tickets]], [[search-and-indexes]] |
| `backend/internal/database/ticketstore/sla_rematch.go` | [[data-sla]] |
| `backend/internal/database/ticketstore/ticketstore.go` | [[data-attachments]] |
| `backend/internal/database/tx.go` | [[schema-conventions]], [[transactions-and-atomic]] |
| `backend/internal/database/txrunner/**` | [[request-lifecycle]] |
| `backend/internal/database/txrunner/txrunner.go` | [[adr-0003-atomic-takes-audit-store]], [[events-and-outbox]], [[transactions-and-atomic]] |
| `backend/internal/database/userstore/**` | [[data-credentials]] |
| `backend/internal/database/userstore/factor_change.go` | [[accepted-risks]] |
| `backend/internal/database/userstore/userstore.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/database/webauthnstore/webauthnstore.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/dbgen/**` | [[schema-conventions]] |
| `backend/internal/domain/**` | [[layering-and-dependencies]] |
| `backend/internal/domain/admin/**` | [[data-instance-and-misc]], [[settings-keys]] |
| `backend/internal/domain/attachment/**` | [[data-attachments]] |
| `backend/internal/domain/audit/**` | [[data-audit]] |
=======
| `backend/internal/atrest/atrest.go` | [[adr-0031-secrets-sealed-under-session-secret]] |
| `backend/internal/database/atreststore/open.go` | [[adr-0031-secrets-sealed-under-session-secret]] |
| `backend/internal/database/migrations/000077_secrets_at_rest.up.sql` | [[adr-0031-secrets-sealed-under-session-secret]] |
| `backend/internal/database/txrunner/txrunner.go` | [[adr-0003-atomic-takes-audit-store]] |
>>>>>>> 47fe9a89 (docs(atrest): secrets at rest in DESIGN, upgrade notes and ADR-0031 (WP9))
| `backend/internal/domain/audit/audit.go` | [[adr-0003-atomic-takes-audit-store]] |
| `backend/internal/domain/auth/**` | [[authn-overview]] |
| `backend/internal/domain/auth/apikey.go` | [[data-credentials]], [[data-identity-and-sessions]] |
| `backend/internal/domain/auth/jwtsecret.go` | [[accepted-risks]], [[data-instance-and-misc]] |
| `backend/internal/domain/auth/oauth.go` | [[data-credentials]] |
| `backend/internal/domain/auth/scope.go` | [[personas-and-roles]] |
| `backend/internal/domain/auth/session.go` | [[data-identity-and-sessions]] |
| `backend/internal/domain/cannedresponse/**` | [[data-instance-and-misc]] |
| `backend/internal/domain/capability/**` | [[threat-model]] |
| `backend/internal/domain/capability/capability.go` | [[personas-and-roles]] |
| `backend/internal/domain/connection/**` | [[data-mcp-connections]] |
| `backend/internal/domain/customfield/**` | [[data-custom-fields]] |
| `backend/internal/domain/emailtemplate/**` | [[data-notifications]] |
| `backend/internal/domain/notification/**` | [[data-notifications]], [[events-and-outbox]] |
| `backend/internal/domain/passwordreset/service.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/domain/plugin/**` | [[data-instance-and-misc]], [[product-and-scope]] |
| `backend/internal/domain/registration/service.go` | [[data-identity-and-sessions]] |
| `backend/internal/domain/siteicon/**` | [[data-instance-and-misc]] |
| `backend/internal/domain/sla/**` | [[data-sla]] |
| `backend/internal/domain/tag/service.go` | [[data-tickets]] |
| `backend/internal/domain/ticket/**` | [[data-tickets]] |
| `backend/internal/domain/ticket/guesttoken.go` | [[data-instance-and-misc]] |
| `backend/internal/domain/ticket/service.go` | [[adr-0002-close-skips-transition-check]], [[data-attachments]] |
| `backend/internal/domain/ticket/store.go` | [[adr-0003-atomic-takes-audit-store]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/ticket.go` | [[adr-0002-close-skips-transition-check]] |
| `backend/internal/domain/user/service.go` | [[transactions-and-atomic]] |
| `backend/internal/domain/user/user.go` | [[personas-and-roles]] |
| `backend/internal/domain/viewer/**` | [[threat-model]] |
| `backend/internal/domain/viewer/viewer.go` | [[personas-and-roles]] |
| `backend/internal/mcp/untrusted.go` | [[threat-model]] |
| `backend/internal/middleware/**` | [[request-lifecycle]], [[threat-model]] |
| `backend/internal/middleware/auth.go` | [[accepted-risks]], [[authn-overview]], [[data-credentials]] |
| `backend/internal/middleware/cleanup_gate.go` | [[authn-overview]] |
| `backend/internal/middleware/connection.go` | [[authn-overview]], [[data-mcp-connections]] |
| `backend/internal/middleware/guestauth.go` | [[authn-overview]] |
| `backend/internal/middleware/reauth.go` | [[authn-overview]] |
| `backend/internal/ratelimit/**` | [[data-instance-and-misc]] |
| `backend/internal/reputation/**` | [[data-attachments]], [[system-context]] |
| `backend/internal/safehttp/**` | [[threat-model]] |
| `backend/internal/safehttp/safehttp.go` | [[accepted-risks]] |
| `backend/internal/server/cleanup_gate.go` | [[accepted-risks]], [[authn-overview]], [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/credentials_audit.go` | [[data-credentials]] |
| `backend/internal/server/doors.go` | [[threat-model]] |
| `backend/internal/server/handler_admin_audit.go` | [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_credentials.go` | [[data-credentials]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_email_templates.go` | [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_plugins.go` | [[product-and-scope]] |
| `backend/internal/server/handler_admin_settings*.go` | [[settings-keys]] |
| `backend/internal/server/handler_admin_sso_guard.go` | [[accepted-risks]] |
| `backend/internal/server/handler_attachments.go` | [[accepted-risks]], [[adr-0004-attachments-download-only]], [[data-attachments]], [[threat-model]] |
| `backend/internal/server/handler_me_apikeys.go` | [[data-credentials]] |
| `backend/internal/server/handler_me_sessions.go` | [[transactions-and-atomic]] |
| `backend/internal/server/handler_oauth_token.go` | [[data-credentials]] |
| `backend/internal/server/handler_tickets.go` | [[adr-0002-close-skips-transition-check]] |
| `backend/internal/server/mcp_challenge.go` | [[data-mcp-connections]] |
| `backend/internal/server/notify/**` | [[data-notifications]] |
| `backend/internal/server/notify/outbox.go` | [[background-jobs]], [[events-and-outbox]] |
| `backend/internal/server/notify/split.go` | [[events-and-outbox]] |
| `backend/internal/server/oauth_server.go` | [[request-lifecycle]] |
| `backend/internal/server/origin_guard.go` | [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/recover.go` | [[errors-and-envelope]], [[request-lifecycle]] |
| `backend/internal/server/respond.go` | [[errors-and-envelope]], [[request-lifecycle]] |
| `backend/internal/server/rootmux.go` | [[product-and-scope]], [[request-lifecycle]], [[system-context]], [[threat-model]] |
| `backend/internal/server/routes.go` | [[authn-overview]], [[request-lifecycle]] |
| `backend/internal/server/security_headers.go` | [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/server.go` | [[adr-0001-concrete-service-pointers]], [[authn-overview]], [[layering-and-dependencies]], [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/spa.go` | [[request-lifecycle]] |
| `backend/internal/server/ticket_access.go` | [[errors-and-envelope]], [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/viewer.go` | [[personas-and-roles]] |
| `backend/internal/testutil/migrationcheck.go` | [[migration-history]] |
| `backend/internal/testutil/txrunner.go` | [[transactions-and-atomic]] |
| `backend/internal/ui/**` | [[product-and-scope]], [[runtime-and-processes]] |
| `backend/internal/updatecheck/**` | [[settings-keys]], [[system-context]] |
| `backend/internal/updatecheck/updatecheck.go` | [[background-jobs]] |
| `backend/queries/**` | [[schema-conventions]], [[search-and-indexes]] |
| `backend/queries/attachment_reputation.sql` | [[data-attachments]] |
| `backend/queries/audit.sql` | [[data-audit]] |
| `backend/queries/audit_feed.sql` | [[data-audit]] |
| `backend/queries/auth.sql` | [[data-credentials]], [[data-notifications]] |
| `backend/queries/canned_responses.sql` | [[data-instance-and-misc]] |
| `backend/queries/categories.sql` | [[data-catalogue-and-groups]] |
| `backend/queries/custom_fields.sql` | [[data-custom-fields]] |
| `backend/queries/email_templates.sql` | [[data-notifications]] |
| `backend/queries/groups.sql` | [[data-catalogue-and-groups]] |
| `backend/queries/guest_tokens.sql` | [[data-instance-and-misc]] |
| `backend/queries/instance_secrets.sql` | [[data-instance-and-misc]] |
| `backend/queries/oauth_connections.sql` | [[data-mcp-connections]], [[transactions-and-atomic]] |
| `backend/queries/outbox.sql` | [[data-notifications]], [[events-and-outbox]] |
| `backend/queries/password_reset.sql` | [[data-identity-and-sessions]] |
| `backend/queries/pending_registrations.sql` | [[data-identity-and-sessions]] |
| `backend/queries/plugins.sql` | [[data-instance-and-misc]] |
| `backend/queries/rate_limit.sql` | [[data-instance-and-misc]] |
| `backend/queries/sessions.sql` | [[authn-overview]], [[data-identity-and-sessions]] |
| `backend/queries/settings.sql` | [[data-instance-and-misc]] |
| `backend/queries/site_icon.sql` | [[data-instance-and-misc]] |
| `backend/queries/sla.sql` | [[data-sla]] |
| `backend/queries/status_history.sql` | [[data-tickets]] |
| `backend/queries/statuses.sql` | [[data-tickets]] |
| `backend/queries/tags.sql` | [[data-tickets]] |
| `backend/queries/ticket_followers.sql` | [[data-tickets]] |
| `backend/queries/tickets.sql` | [[data-attachments]], [[data-tickets]] |
| `backend/queries/users.sql` | [[data-credentials]], [[data-identity-and-sessions]], [[data-mcp-connections]], [[transactions-and-atomic]] |
| `backend/queries/webauthn.sql` | [[data-identity-and-sessions]] |
| `backend/queries/webhook_deliveries.sql` | [[data-notifications]] |
| `backend/sqlc.yaml` | [[layering-and-dependencies]], [[schema-conventions]] |
| `docker/**` | [[runtime-and-processes]] |
| `docker/docker-compose.yml` | [[system-context]] |
| `frontend/src/pages/attachments-download-only.test.tsx` | [[adr-0004-attachments-download-only]] |
