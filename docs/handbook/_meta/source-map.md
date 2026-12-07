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
| `backend/Dockerfile` | [[runtime-and-processes]] |
| `backend/cmd/server/**` | [[runtime-and-processes]] |
| `backend/cmd/server/auditretention.go` | [[background-jobs]], [[data-audit]] |
| `backend/cmd/server/jwtsecret.go` | [[configuration-loading]], [[data-instance-and-misc]] |
| `backend/cmd/server/main.go` | [[background-jobs]], [[configuration-loading]], [[data-mcp-connections]], [[layering-and-dependencies]], [[plugins-stub]], [[product-and-scope]], [[sla-tracking]], [[system-context]], [[ticket-lifecycle]] |
| `backend/cmd/server/outbox_wiring.go` | [[events-and-outbox]], [[notifications-and-email]] |
| `backend/cmd/server/passkeys.go` | [[configuration-loading]] |
| `backend/cmd/server/prepare_reply_search.go` | [[search-and-indexes]], [[ticket-search]] |
| `backend/cmd/server/resetfactors.go` | [[transactions-and-atomic]] |
| `backend/cmd/server/sla_wiring.go` | [[background-jobs]], [[sla-tracking]] |
| `backend/cmd/server/unlock.go` | [[transactions-and-atomic]] |
| `backend/go.mod` | [[layering-and-dependencies]] |
| `backend/internal/antivirus/**` | [[attachment-scanning]], [[data-attachments]], [[system-context]] |
| `backend/internal/apierr/**` | [[request-lifecycle]] |
| `backend/internal/apierr/apierr.go` | [[errors-and-envelope]] |
| `backend/internal/atrest/atrest.go` | [[adr-0031-secrets-sealed-under-session-secret]] |
| `backend/internal/config/config.go` | [[attachment-scanning]], [[attachment-upload-and-storage]], [[configuration-loading]], [[notifications-and-email]] |
| `backend/internal/config/insecure.go` | [[configuration-loading]] |
| `backend/internal/database/**` | [[layering-and-dependencies]] |
| `backend/internal/database/adminstore/**` | [[data-instance-and-misc]], [[settings-keys]] |
| `backend/internal/database/atreststore/open.go` | [[adr-0031-secrets-sealed-under-session-secret]] |
| `backend/internal/database/auditstore/**` | [[data-audit]] |
| `backend/internal/database/authstore/**` | [[data-credentials]], [[data-notifications]] |
| `backend/internal/database/authstore/authstore.go` | [[transactions-and-atomic]], [[webhooks]] |
| `backend/internal/database/cannedresponsestore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/cannedresponsestore/cannedresponsestore.go` | [[canned-responses]] |
| `backend/internal/database/categorystore/**` | [[cti-classification]], [[data-catalogue-and-groups]] |
| `backend/internal/database/connectionstore/**` | [[data-mcp-connections]] |
| `backend/internal/database/connectionstore/runner.go` | [[transactions-and-atomic]] |
| `backend/internal/database/convert.go` | [[schema-conventions]] |
| `backend/internal/database/customfieldstore/**` | [[custom-fields]], [[data-custom-fields]] |
| `backend/internal/database/db.go` | [[runtime-and-processes]], [[schema-conventions]] |
| `backend/internal/database/dbretry/dbretry.go` | [[transactions-and-atomic]] |
| `backend/internal/database/emailtemplatestore/**` | [[data-notifications]], [[email-templates]] |
| `backend/internal/database/groupstore/**` | [[cti-linked-groups]], [[data-catalogue-and-groups]], [[groups-and-scope]] |
| `backend/internal/database/migrate.go` | [[migration-history]], [[runtime-and-processes]] |
| `backend/internal/database/migrations/**` | [[data-audit]], [[data-identity-and-sessions]], [[data-instance-and-misc]], [[data-tickets]], [[erd-overview]], [[migration-history]], [[schema-conventions]], [[search-and-indexes]] |
| `backend/internal/database/migrations/000001_init.up.sql` | [[data-attachments]], [[data-catalogue-and-groups]], [[data-credentials]], [[data-sla]] |
| `backend/internal/database/migrations/000009_custom_fields.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000013_type_category_consistency.up.sql` | [[data-catalogue-and-groups]] |
| `backend/internal/database/migrations/000014_ticket_search.up.sql` | [[ticket-search]] |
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
| `backend/internal/database/migrations/000062_reply_search.up.sql` | [[ticket-search]] |
| `backend/internal/database/migrations/000064_ticket_links_follow_up.up.sql` | [[follow-ups-and-linked-tickets]] |
| `backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000067_sla_alerts.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000069_cti_description.up.sql` | [[data-catalogue-and-groups]] |
| `backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql` | [[data-credentials]] |
| `backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql` | [[data-credentials]] |
| `backend/internal/database/migrations/000076_mcp_connections.down.sql` | [[data-mcp-connections]] |
| `backend/internal/database/migrations/000076_mcp_connections.up.sql` | [[data-mcp-connections]] |
| `backend/internal/database/migrations/000078_secrets_at_rest.up.sql` | [[adr-0031-secrets-sealed-under-session-secret]] |
| `backend/internal/database/outboxstore/**` | [[data-notifications]], [[notifications-and-email]] |
| `backend/internal/database/outboxstore/outboxstore.go` | [[events-and-outbox]] |
| `backend/internal/database/passwordresetstore/passwordresetstore.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/database/ratelimitstore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/registrationstore/registrationstore.go` | [[data-identity-and-sessions]] |
| `backend/internal/database/replyindex/**` | [[search-and-indexes]] |
| `backend/internal/database/replyindex/replyindex.go` | [[background-jobs]], [[data-tickets]], [[migration-history]], [[ticket-search]], [[transactions-and-atomic]] |
| `backend/internal/database/reputationstore/**` | [[attachment-reputation]], [[data-attachments]] |
| `backend/internal/database/secretstore.go` | [[data-instance-and-misc]] |
| `backend/internal/database/sessionstore/sessionstore.go` | [[authn-overview]], [[data-identity-and-sessions]] |
| `backend/internal/database/setupstore/**` | [[settings-keys]] |
| `backend/internal/database/setupstore/setupstore.go` | [[transactions-and-atomic]] |
| `backend/internal/database/siteiconstore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/slastore/**` | [[data-sla]], [[sla-tracking]] |
| `backend/internal/database/tagstore/tagstore.go` | [[data-tickets]], [[tags]] |
| `backend/internal/database/ticketstore/**` | [[data-tickets]], [[search-and-indexes]] |
| `backend/internal/database/ticketstore/followers.go` | [[followers-and-activity]] |
| `backend/internal/database/ticketstore/sla_rematch.go` | [[data-sla]] |
| `backend/internal/database/ticketstore/ticketstore.go` | [[data-attachments]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]] |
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
| `backend/internal/domain/admin/service.go` | [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[groups-and-scope]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/admin/settings.go` | [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]] |
| `backend/internal/domain/attachment/**` | [[attachment-upload-and-storage]], [[data-attachments]] |
| `backend/internal/domain/attachment/quarantine.go` | [[attachment-scanning]] |
| `backend/internal/domain/audit/**` | [[data-audit]] |
| `backend/internal/domain/audit/audit.go` | [[adr-0003-atomic-takes-audit-store]] |
| `backend/internal/domain/auth/**` | [[authn-overview]] |
| `backend/internal/domain/auth/apikey.go` | [[data-credentials]], [[data-identity-and-sessions]] |
| `backend/internal/domain/auth/jwtsecret.go` | [[accepted-risks]], [[data-instance-and-misc]] |
| `backend/internal/domain/auth/oauth.go` | [[data-credentials]] |
| `backend/internal/domain/auth/scope.go` | [[personas-and-roles]] |
| `backend/internal/domain/auth/session.go` | [[data-identity-and-sessions]] |
| `backend/internal/domain/cannedresponse/**` | [[canned-responses]], [[data-instance-and-misc]] |
| `backend/internal/domain/capability/**` | [[threat-model]] |
| `backend/internal/domain/capability/capability.go` | [[personas-and-roles]] |
| `backend/internal/domain/capability/caps.go` | [[follow-ups-and-linked-tickets]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]] |
| `backend/internal/domain/capability/table.go` | [[ticket-submission-by-role]] |
| `backend/internal/domain/capability/tools.go` | [[follow-ups-and-linked-tickets]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/catalogue/**` | [[cti-classification]] |
| `backend/internal/domain/category/**` | [[cti-classification]] |
| `backend/internal/domain/connection/**` | [[data-mcp-connections]] |
| `backend/internal/domain/customfield/**` | [[custom-fields]], [[data-custom-fields]] |
| `backend/internal/domain/customfield/viewer_rules.go` | [[requester-view-and-visibility]], [[ticket-submission-by-role]] |
| `backend/internal/domain/emailtemplate/**` | [[data-notifications]], [[email-templates]] |
| `backend/internal/domain/group/**` | [[cti-linked-groups]], [[groups-and-scope]] |
| `backend/internal/domain/notification/**` | [[data-notifications]], [[events-and-outbox]], [[notifications-and-email]] |
| `backend/internal/domain/notification/channels.go` | [[webhooks]] |
| `backend/internal/domain/notification/codec.go` | [[webhooks]] |
| `backend/internal/domain/notification/staff.go` | [[followers-and-activity]] |
| `backend/internal/domain/notification/webhook_filter.go` | [[webhooks]] |
| `backend/internal/domain/passwordreset/service.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/domain/plugin/**` | [[data-instance-and-misc]], [[plugins-stub]], [[product-and-scope]] |
| `backend/internal/domain/registration/service.go` | [[data-identity-and-sessions]] |
| `backend/internal/domain/siteicon/**` | [[data-instance-and-misc]] |
| `backend/internal/domain/sla/**` | [[data-sla]], [[sla-tracking]] |
| `backend/internal/domain/tag/service.go` | [[data-tickets]], [[tags]] |
| `backend/internal/domain/tag/store.go` | [[tags]] |
| `backend/internal/domain/tag/tag.go` | [[tags]] |
| `backend/internal/domain/ticket/**` | [[data-tickets]] |
| `backend/internal/domain/ticket/create_rules.go` | [[cti-classification]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]] |
| `backend/internal/domain/ticket/events.go` | [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/filter.go` | [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]], [[ticket-search]] |
| `backend/internal/domain/ticket/followers.go` | [[followers-and-activity]] |
| `backend/internal/domain/ticket/followers_test.go` | [[followers-and-activity]] |
| `backend/internal/domain/ticket/guesttoken.go` | [[data-instance-and-misc]], [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/list_result.go` | [[ticket-list-views-and-filters]], [[ticket-search]] |
| `backend/internal/domain/ticket/reply_match.go` | [[ticket-search]] |
| `backend/internal/domain/ticket/reply_rules.go` | [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/requester_view.go` | [[attachment-upload-and-storage]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-submission-by-role]] |
| `backend/internal/domain/ticket/scope.go` | [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]] |
| `backend/internal/domain/ticket/service.go` | [[adr-0002-close-skips-transition-check]], [[attachment-download-only]], [[attachment-upload-and-storage]], [[cti-classification]], [[cti-linked-groups]], [[data-attachments]], [[follow-ups-and-linked-tickets]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]] |
| `backend/internal/domain/ticket/sla_rematch.go` | [[sla-tracking]], [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/statuses_with_counts.go` | [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/store.go` | [[adr-0003-atomic-takes-audit-store]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/ticket.go` | [[adr-0002-close-skips-transition-check]], [[attachment-reputation]], [[attachment-upload-and-storage]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/visibility.go` | [[attachment-upload-and-storage]], [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]] |
| `backend/internal/domain/user/service.go` | [[ticket-submission-by-role]], [[transactions-and-atomic]] |
| `backend/internal/domain/user/user.go` | [[notifications-and-email]], [[personas-and-roles]], [[ticket-submission-by-role]] |
| `backend/internal/domain/viewer/**` | [[groups-and-scope]], [[threat-model]] |
| `backend/internal/domain/viewer/viewer.go` | [[personas-and-roles]] |
| `backend/internal/mcp/server.go` | [[text-formatting]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-search]], [[ticket-submission-by-role]] |
| `backend/internal/mcp/untrusted.go` | [[threat-model]] |
| `backend/internal/middleware/**` | [[request-lifecycle]], [[threat-model]] |
| `backend/internal/middleware/auth.go` | [[accepted-risks]], [[authn-overview]], [[data-credentials]] |
| `backend/internal/middleware/cleanup_gate.go` | [[authn-overview]] |
| `backend/internal/middleware/connection.go` | [[authn-overview]], [[data-mcp-connections]] |
| `backend/internal/middleware/guestauth.go` | [[authn-overview]] |
| `backend/internal/middleware/reauth.go` | [[authn-overview]] |
| `backend/internal/ratelimit/**` | [[data-instance-and-misc]] |
| `backend/internal/reputation/**` | [[attachment-reputation]], [[data-attachments]], [[system-context]] |
| `backend/internal/safehttp/**` | [[threat-model]] |
| `backend/internal/safehttp/safehttp.go` | [[accepted-risks]], [[webhooks]] |
| `backend/internal/server/attachment_storage.go` | [[attachment-upload-and-storage]] |
| `backend/internal/server/cleanup_gate.go` | [[accepted-risks]], [[authn-overview]], [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/credentials_audit.go` | [[data-credentials]], [[webhooks]] |
| `backend/internal/server/doors.go` | [[cti-classification]], [[cti-linked-groups]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[threat-model]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-submission-by-role]] |
| `backend/internal/server/handler_admin_audit.go` | [[requester-view-and-visibility]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_credentials.go` | [[data-credentials]], [[transactions-and-atomic]], [[webhooks]] |
| `backend/internal/server/handler_admin_cti.go` | [[cti-classification]] |
| `backend/internal/server/handler_admin_email_templates.go` | [[email-templates]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_groups.go` | [[cti-linked-groups]], [[groups-and-scope]] |
| `backend/internal/server/handler_admin_plugins.go` | [[plugins-stub]], [[product-and-scope]] |
| `backend/internal/server/handler_admin_settings*.go` | [[settings-keys]] |
| `backend/internal/server/handler_admin_settings.go` | [[attachment-reputation]], [[attachment-scanning]], [[cti-linked-groups]], [[groups-and-scope]], [[ticket-model-and-statuses]] |
| `backend/internal/server/handler_admin_sso_guard.go` | [[accepted-risks]] |
| `backend/internal/server/handler_admin_statuses.go` | [[ticket-model-and-statuses]] |
| `backend/internal/server/handler_admin_users.go` | [[ticket-submission-by-role]] |
| `backend/internal/server/handler_admin_webhook_history.go` | [[webhooks]] |
| `backend/internal/server/handler_attachments.go` | [[accepted-risks]], [[adr-0004-attachments-download-only]], [[attachment-download-only]], [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[data-attachments]], [[threat-model]] |
| `backend/internal/server/handler_cannedresponses.go` | [[canned-responses]] |
| `backend/internal/server/handler_custom_fields.go` | [[custom-fields]] |
| `backend/internal/server/handler_followers.go` | [[followers-and-activity]] |
| `backend/internal/server/handler_guest.go` | [[attachment-upload-and-storage]], [[cti-classification]], [[cti-linked-groups]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-submission-by-role]] |
| `backend/internal/server/handler_me_apikeys.go` | [[data-credentials]] |
| `backend/internal/server/handler_me_sessions.go` | [[transactions-and-atomic]] |
| `backend/internal/server/handler_oauth_token.go` | [[data-credentials]] |
| `backend/internal/server/handler_sla.go` | [[sla-tracking]] |
| `backend/internal/server/handler_tags.go` | [[tags]] |
| `backend/internal/server/handler_tickets.go` | [[adr-0002-close-skips-transition-check]], [[cti-classification]], [[cti-linked-groups]], [[follow-ups-and-linked-tickets]], [[followers-and-activity]], [[requester-view-and-visibility]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]], [[ticket-submission-by-role]] |
| `backend/internal/server/mcp_challenge.go` | [[data-mcp-connections]] |
| `backend/internal/server/notify/**` | [[data-notifications]] |
| `backend/internal/server/notify/email.go` | [[email-templates]], [[notifications-and-email]], [[text-formatting]], [[ticket-submission-by-role]] |
| `backend/internal/server/notify/format.go` | [[text-formatting]], [[webhooks]] |
| `backend/internal/server/notify/format_discord.go` | [[text-formatting]] |
| `backend/internal/server/notify/format_teams.go` | [[text-formatting]] |
| `backend/internal/server/notify/html_joined.go` | [[email-templates]] |
| `backend/internal/server/notify/html_validate.go` | [[email-templates]] |
| `backend/internal/server/notify/multi.go` | [[notifications-and-email]] |
| `backend/internal/server/notify/outbox.go` | [[background-jobs]], [[events-and-outbox]], [[notifications-and-email]], [[webhooks]] |
| `backend/internal/server/notify/split.go` | [[events-and-outbox]], [[notifications-and-email]] |
| `backend/internal/server/notify/staff.go` | [[followers-and-activity]], [[notifications-and-email]] |
| `backend/internal/server/notify/templates.go` | [[email-templates]], [[notifications-and-email]] |
| `backend/internal/server/notify/templates/**` | [[email-templates]] |
| `backend/internal/server/notify/webhook.go` | [[webhooks]] |
| `backend/internal/server/notify/webhook_body.go` | [[webhooks]] |
| `backend/internal/server/oauth_server.go` | [[request-lifecycle]] |
| `backend/internal/server/origin_guard.go` | [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/recover.go` | [[errors-and-envelope]], [[request-lifecycle]] |
| `backend/internal/server/reputation.go` | [[attachment-reputation]] |
| `backend/internal/server/respond.go` | [[errors-and-envelope]], [[follow-ups-and-linked-tickets]], [[request-lifecycle]], [[ticket-lifecycle]], [[ticket-model-and-statuses]] |
| `backend/internal/server/rootmux.go` | [[product-and-scope]], [[request-lifecycle]], [[system-context]], [[threat-model]] |
| `backend/internal/server/routes.go` | [[attachment-download-only]], [[attachment-upload-and-storage]], [[authn-overview]], [[request-lifecycle]], [[requester-view-and-visibility]], [[ticket-submission-by-role]] |
| `backend/internal/server/security_headers.go` | [[attachment-download-only]], [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/server.go` | [[adr-0001-concrete-service-pointers]], [[attachment-reputation]], [[attachment-scanning]], [[authn-overview]], [[layering-and-dependencies]], [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/sla_wiring.go` | [[sla-tracking]] |
| `backend/internal/server/spa.go` | [[request-lifecycle]] |
| `backend/internal/server/text_format.go` | [[text-formatting]], [[ticket-submission-by-role]] |
| `backend/internal/server/ticket_access.go` | [[attachment-upload-and-storage]], [[errors-and-envelope]], [[groups-and-scope]], [[request-lifecycle]], [[requester-view-and-visibility]], [[threat-model]] |
| `backend/internal/server/ticket_scope.go` | [[followers-and-activity]], [[groups-and-scope]], [[requester-view-and-visibility]] |
| `backend/internal/server/ticket_view.go` | [[requester-view-and-visibility]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]] |
| `backend/internal/server/viewer.go` | [[groups-and-scope]], [[personas-and-roles]] |
| `backend/internal/server/webhook_source.go` | [[webhooks]] |
| `backend/internal/testutil/migrationcheck.go` | [[migration-history]] |
| `backend/internal/testutil/txrunner.go` | [[transactions-and-atomic]] |
| `backend/internal/ui/**` | [[product-and-scope]], [[runtime-and-processes]] |
| `backend/internal/updatecheck/**` | [[settings-keys]], [[system-context]] |
| `backend/internal/updatecheck/updatecheck.go` | [[background-jobs]] |
| `backend/queries/**` | [[schema-conventions]], [[search-and-indexes]] |
| `backend/queries/attachment_reputation.sql` | [[attachment-reputation]], [[data-attachments]] |
| `backend/queries/audit.sql` | [[data-audit]] |
| `backend/queries/audit_feed.sql` | [[data-audit]], [[followers-and-activity]] |
| `backend/queries/auth.sql` | [[data-credentials]], [[data-notifications]], [[webhooks]] |
| `backend/queries/canned_responses.sql` | [[canned-responses]], [[data-instance-and-misc]] |
| `backend/queries/categories.sql` | [[cti-classification]], [[data-catalogue-and-groups]] |
| `backend/queries/custom_fields.sql` | [[custom-fields]], [[data-custom-fields]] |
| `backend/queries/email_templates.sql` | [[data-notifications]], [[email-templates]] |
| `backend/queries/groups.sql` | [[cti-linked-groups]], [[data-catalogue-and-groups]], [[groups-and-scope]] |
| `backend/queries/guest_tokens.sql` | [[data-instance-and-misc]] |
| `backend/queries/instance_secrets.sql` | [[data-instance-and-misc]] |
| `backend/queries/oauth_connections.sql` | [[data-mcp-connections]], [[transactions-and-atomic]] |
| `backend/queries/outbox.sql` | [[data-notifications]], [[events-and-outbox]] |
| `backend/queries/password_reset.sql` | [[data-identity-and-sessions]] |
| `backend/queries/pending_registrations.sql` | [[data-identity-and-sessions]] |
| `backend/queries/plugins.sql` | [[data-instance-and-misc]], [[plugins-stub]] |
| `backend/queries/rate_limit.sql` | [[data-instance-and-misc]] |
| `backend/queries/sessions.sql` | [[authn-overview]], [[data-identity-and-sessions]] |
| `backend/queries/settings.sql` | [[data-instance-and-misc]] |
| `backend/queries/site_icon.sql` | [[data-instance-and-misc]] |
| `backend/queries/sla.sql` | [[data-sla]], [[sla-tracking]] |
| `backend/queries/status_history.sql` | [[data-tickets]] |
| `backend/queries/statuses.sql` | [[data-tickets]], [[ticket-model-and-statuses]] |
| `backend/queries/tags.sql` | [[data-tickets]], [[tags]] |
| `backend/queries/ticket_followers.sql` | [[data-tickets]], [[followers-and-activity]] |
| `backend/queries/ticket_reply_search.sql` | [[ticket-search]] |
| `backend/queries/tickets.sql` | [[cti-classification]], [[data-attachments]], [[data-tickets]], [[follow-ups-and-linked-tickets]], [[groups-and-scope]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]] |
| `backend/queries/users.sql` | [[data-credentials]], [[data-identity-and-sessions]], [[data-mcp-connections]], [[transactions-and-atomic]] |
| `backend/queries/webauthn.sql` | [[data-identity-and-sessions]] |
| `backend/queries/webhook_deliveries.sql` | [[data-notifications]], [[webhooks]] |
| `backend/sqlc.yaml` | [[layering-and-dependencies]], [[schema-conventions]] |
| `docker/**` | [[runtime-and-processes]] |
| `docker/docker-compose.yml` | [[system-context]] |
| `frontend/src/api/guest.ts` | [[text-formatting]] |
| `frontend/src/api/tickets.ts` | [[attachment-download-only]], [[text-formatting]] |
| `frontend/src/components/InsecureConfigBanner.tsx` | [[attachment-scanning]] |
| `frontend/src/components/TagInput.tsx` | [[tags]] |
| `frontend/src/components/TicketText.tsx` | [[text-formatting]] |
| `frontend/src/components/admin/AvailableQueueSection.tsx` | [[groups-and-scope]] |
| `frontend/src/components/ticket/AttachmentList.tsx` | [[attachment-reputation]] |
| `frontend/src/components/ticket/AuditFeed.tsx` | [[followers-and-activity]] |
| `frontend/src/components/ticket/ClassificationPanel.tsx` | [[cti-classification]] |
| `frontend/src/components/ticket/FollowersPanel.tsx` | [[followers-and-activity]] |
| `frontend/src/components/ticket/ReplyComposer.tsx` | [[canned-responses]] |
| `frontend/src/components/ticket/ReplyMatch.tsx` | [[text-formatting]] |
| `frontend/src/lib/ctiDescription.ts` | [[cti-classification]] |
| `frontend/src/lib/markdown.worker.ts` | [[text-formatting]] |
| `frontend/src/lib/markdownAllowList.ts` | [[text-formatting]] |
| `frontend/src/lib/markdownBackend.ts` | [[text-formatting]] |
| `frontend/src/lib/markdownComponents.tsx` | [[text-formatting]] |
| `frontend/src/lib/markdownCore.ts` | [[text-formatting]] |
| `frontend/src/lib/markdownLimits.ts` | [[text-formatting]] |
| `frontend/src/lib/markdownRunner.ts` | [[text-formatting]] |
| `frontend/src/lib/ticketSearch.ts` | [[ticket-list-views-and-filters]], [[ticket-search]] |
| `frontend/src/pages/GuestTicketPage.tsx` | [[ticket-submission-by-role]] |
| `frontend/src/pages/NewTicketPage.tsx` | [[ticket-submission-by-role]] |
| `frontend/src/pages/TicketDetailPage.tsx` | [[ticket-lifecycle]] |
| `frontend/src/pages/TicketListPage.tsx` | [[ticket-list-views-and-filters]], [[ticket-search]] |
| `frontend/src/pages/admin/CannedResponsesPage.tsx` | [[canned-responses]] |
| `frontend/src/pages/admin/CategoriesPage.tsx` | [[cti-classification]], [[cti-linked-groups]] |
| `frontend/src/pages/admin/GroupsPage.tsx` | [[groups-and-scope]] |
| `frontend/src/pages/admin/RoutingPage.tsx` | [[cti-linked-groups]] |
| `frontend/src/pages/admin/TagsPage.tsx` | [[tags]] |
| `frontend/src/pages/admin/WebhooksPage.tsx` | [[webhooks]] |
| `frontend/src/pages/admin/settings/sections/MalwareScanningSection.tsx` | [[attachment-scanning]] |
| `frontend/src/pages/admin/settings/sections/ReputationSection.tsx` | [[attachment-reputation]] |
| `frontend/src/pages/admin/settings/sections/TicketLifecycleSection.tsx` | [[ticket-lifecycle]] |
| `frontend/src/pages/admin/settings/sections/TicketVisibilitySection.tsx` | [[groups-and-scope]] |
| `frontend/src/pages/attachments-download-only.test.tsx` | [[adr-0004-attachments-download-only]], [[attachment-download-only]] |
