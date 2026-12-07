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
| `backend/cmd/server/auditretention.go` | [[audit]], [[background-jobs]], [[data-audit]] |
| `backend/cmd/server/jwtsecret.go` | [[configuration-loading]], [[data-instance-and-misc]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/cmd/server/main.go` | [[background-jobs]], [[configuration-loading]], [[data-mcp-connections]], [[layering-and-dependencies]], [[mcp-connections]], [[plugins-stub]], [[product-and-scope]], [[sessions-and-jwt]], [[sla-tracking]], [[system-context]], [[ticket-lifecycle]], [[update-check]] |
| `backend/cmd/server/outbox_wiring.go` | [[events-and-outbox]], [[notifications-and-email]] |
| `backend/cmd/server/passkeys.go` | [[configuration-loading]], [[passkeys]] |
| `backend/cmd/server/prepare_reply_search.go` | [[search-and-indexes]], [[ticket-search]] |
| `backend/cmd/server/resetfactors.go` | [[mfa-totp]], [[transactions-and-atomic]] |
| `backend/cmd/server/secrets.go` | [[secrets-and-crypto]] |
| `backend/cmd/server/sla_wiring.go` | [[background-jobs]], [[sla-tracking]] |
| `backend/cmd/server/unlock.go` | [[local-auth-and-passwords]], [[secrets-and-crypto]], [[transactions-and-atomic]] |
| `backend/go.mod` | [[layering-and-dependencies]] |
| `backend/internal/antivirus/**` | [[attachment-scanning]], [[data-attachments]], [[system-context]] |
| `backend/internal/antivirus/antivirus.go` | [[ssrf-and-outbound]] |
| `backend/internal/apierr/**` | [[request-lifecycle]], [[request-policy]] |
| `backend/internal/apierr/apierr.go` | [[error-codes]], [[errors-and-envelope]] |
| `backend/internal/atrest/atrest.go` | [[adr-0031-secrets-sealed-under-session-secret]], [[secrets-and-crypto]] |
| `backend/internal/config/config.go` | [[attachment-scanning]], [[attachment-upload-and-storage]], [[configuration-loading]], [[mcp-server]], [[notifications-and-email]], [[rate-limits]], [[secrets-and-crypto]], [[setup-and-first-run]] |
| `backend/internal/config/insecure.go` | [[configuration-loading]], [[secrets-and-crypto]] |
| `backend/internal/database/**` | [[layering-and-dependencies]] |
| `backend/internal/database/adminstore/**` | [[data-instance-and-misc]], [[settings-keys]], [[settings]] |
| `backend/internal/database/adminstore/adminstore.go` | [[saml]], [[secrets-and-crypto]] |
| `backend/internal/database/atreststore/open.go` | [[adr-0031-secrets-sealed-under-session-secret]], [[secrets-and-crypto]] |
| `backend/internal/database/atreststore/ops.go` | [[secrets-and-crypto]] |
| `backend/internal/database/auditstore/**` | [[audit]], [[data-audit]] |
| `backend/internal/database/authstore/**` | [[data-credentials]], [[data-notifications]] |
| `backend/internal/database/authstore/authstore.go` | [[api-keys]], [[credential-lifecycle]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[transactions-and-atomic]], [[webhooks]] |
| `backend/internal/database/cannedresponsestore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/cannedresponsestore/cannedresponsestore.go` | [[canned-responses]] |
| `backend/internal/database/categorystore/**` | [[cti-classification]], [[data-catalogue-and-groups]] |
| `backend/internal/database/connectionstore/**` | [[data-mcp-connections]], [[mcp-connections]] |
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
| `backend/internal/database/migrations/000022_guest_access_tokens.up.sql` | [[guest-access]] |
| `backend/internal/database/migrations/000023_attachment_detection_and_quarantine.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000024_attachment_reputation.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000026_webhook_payload_format.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000027_sla_frozen_elapsed.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000031_notification_outbox.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000034_webhook_last_delivery.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000036_instance_secrets.up.sql` | [[secrets-and-crypto]] |
| `backend/internal/database/migrations/000037_webhook_deliveries.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000039_drop_orphaned_field_assignments.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000040_assignment_visible_on_new_default.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000041_oauth_client_service_users.up.sql` | [[data-credentials]], [[oauth-clients-and-service-users]] |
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
| `backend/internal/database/migrations/000068_tickets_done_at_index.up.sql` | [[dashboard]] |
| `backend/internal/database/migrations/000069_cti_description.up.sql` | [[data-catalogue-and-groups]] |
| `backend/internal/database/migrations/000070_site_icon.down.sql` | [[branding-and-site-icon]] |
| `backend/internal/database/migrations/000070_site_icon.up.sql` | [[branding-and-site-icon]] |
| `backend/internal/database/migrations/000071_user_theme.down.sql` | [[appearance-dark-mode]] |
| `backend/internal/database/migrations/000071_user_theme.up.sql` | [[appearance-dark-mode]] |
| `backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql` | [[credential-lifecycle]], [[data-credentials]] |
| `backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql` | [[data-credentials]], [[oauth-clients-and-service-users]] |
| `backend/internal/database/migrations/000076_mcp_connections.down.sql` | [[data-mcp-connections]] |
| `backend/internal/database/migrations/000076_mcp_connections.up.sql` | [[data-mcp-connections]] |
| `backend/internal/database/migrations/000077_totp_last_step.up.sql` | [[secrets-and-crypto]] |
| `backend/internal/database/migrations/000078_secrets_at_rest.up.sql` | [[adr-0031-secrets-sealed-under-session-secret]], [[secrets-and-crypto]] |
| `backend/internal/database/outboxstore/**` | [[data-notifications]], [[notifications-and-email]] |
| `backend/internal/database/outboxstore/outboxstore.go` | [[events-and-outbox]] |
| `backend/internal/database/passwordresetstore/passwordresetstore.go` | [[data-identity-and-sessions]], [[local-auth-and-passwords]], [[transactions-and-atomic]] |
| `backend/internal/database/ratelimitstore/**` | [[data-instance-and-misc]], [[rate-limits]] |
| `backend/internal/database/registrationstore/registrationstore.go` | [[data-identity-and-sessions]], [[self-service-signup]] |
| `backend/internal/database/replyindex/**` | [[search-and-indexes]] |
| `backend/internal/database/replyindex/replyindex.go` | [[background-jobs]], [[data-tickets]], [[migration-history]], [[ticket-search]], [[transactions-and-atomic]] |
| `backend/internal/database/reputationstore/**` | [[attachment-reputation]], [[data-attachments]] |
| `backend/internal/database/secretstore.go` | [[data-instance-and-misc]], [[secrets-and-crypto]] |
| `backend/internal/database/sessionstore/**` | [[sessions-and-jwt]] |
| `backend/internal/database/sessionstore/sessionstore.go` | [[authn-overview]], [[data-identity-and-sessions]], [[saml]], [[secrets-and-crypto]] |
| `backend/internal/database/setupstore/**` | [[local-auth-and-passwords]], [[settings-keys]], [[setup-and-first-run]] |
| `backend/internal/database/setupstore/setupstore.go` | [[transactions-and-atomic]] |
| `backend/internal/database/siteiconstore/**` | [[branding-and-site-icon]], [[data-instance-and-misc]] |
| `backend/internal/database/slastore/**` | [[data-sla]], [[sla-tracking]] |
| `backend/internal/database/tagstore/tagstore.go` | [[data-tickets]], [[tags]] |
| `backend/internal/database/ticketstore/**` | [[data-tickets]], [[search-and-indexes]] |
| `backend/internal/database/ticketstore/followers.go` | [[followers-and-activity]] |
| `backend/internal/database/ticketstore/kpi.go` | [[kpi-reports]] |
| `backend/internal/database/ticketstore/sla_rematch.go` | [[data-sla]] |
| `backend/internal/database/ticketstore/ticketstore.go` | [[dashboard]], [[data-attachments]], [[follow-ups-and-linked-tickets]], [[kpi-reports]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]] |
| `backend/internal/database/tx.go` | [[kpi-reports]], [[schema-conventions]], [[transactions-and-atomic]] |
| `backend/internal/database/txrunner/**` | [[request-lifecycle]] |
| `backend/internal/database/txrunner/txrunner.go` | [[adr-0003-atomic-takes-audit-store]], [[events-and-outbox]], [[transactions-and-atomic]] |
| `backend/internal/database/userstore/**` | [[data-credentials]] |
| `backend/internal/database/userstore/factor_change.go` | [[accepted-risks]], [[credential-lifecycle]], [[mfa-totp]], [[passkey-required-roles]], [[passkeys]], [[sessions-and-jwt]] |
| `backend/internal/database/userstore/totp_seal.go` | [[mfa-totp]], [[secrets-and-crypto]] |
| `backend/internal/database/userstore/userstore.go` | [[api-keys]], [[appearance-dark-mode]], [[credential-lifecycle]], [[data-identity-and-sessions]], [[mfa-totp]], [[oidc]], [[saml]], [[transactions-and-atomic]], [[users-and-user-management]] |
| `backend/internal/database/webauthnstore/**` | [[passkeys]] |
| `backend/internal/database/webauthnstore/webauthnstore.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/dbgen/**` | [[schema-conventions]] |
| `backend/internal/domain/**` | [[layering-and-dependencies]] |
| `backend/internal/domain/admin/**` | [[data-instance-and-misc]], [[settings-keys]] |
| `backend/internal/domain/admin/service.go` | [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[groups-and-scope]], [[mcp-server]], [[mfa-totp]], [[passkey-required-roles]], [[saml]], [[secrets-and-crypto]], [[settings]], [[ticket-model-and-statuses]], [[users-and-user-management]] |
| `backend/internal/domain/admin/settings.go` | [[api-keys]], [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[oidc]], [[passkey-required-roles]], [[saml]], [[secrets-and-crypto]], [[settings]] |
| `backend/internal/domain/attachment/**` | [[attachment-upload-and-storage]], [[data-attachments]] |
| `backend/internal/domain/attachment/quarantine.go` | [[attachment-scanning]] |
| `backend/internal/domain/audit/**` | [[audit]], [[data-audit]] |
| `backend/internal/domain/audit/audit.go` | [[adr-0003-atomic-takes-audit-store]] |
| `backend/internal/domain/auth/**` | [[authn-overview]] |
| `backend/internal/domain/auth/apikey.go` | [[api-keys]], [[data-credentials]], [[data-identity-and-sessions]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[self-service-signup]] |
| `backend/internal/domain/auth/jwtsecret.go` | [[accepted-risks]], [[data-instance-and-misc]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/domain/auth/oauth.go` | [[data-credentials]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/domain/auth/oidc.go` | [[oidc]], [[secrets-and-crypto]], [[ssrf-and-outbound]] |
| `backend/internal/domain/auth/saml.go` | [[saml]], [[secrets-and-crypto]], [[ssrf-and-outbound]] |
| `backend/internal/domain/auth/saml_authninstant.go` | [[saml]] |
| `backend/internal/domain/auth/saml_metadata.go` | [[saml]] |
| `backend/internal/domain/auth/saml_spcert.go` | [[saml]], [[secrets-and-crypto]] |
| `backend/internal/domain/auth/scope.go` | [[api-keys]], [[auth-methods-and-scopes]], [[credential-lifecycle]], [[personas-and-roles]] |
| `backend/internal/domain/auth/secondstep.go` | [[mfa-totp]], [[passkey-required-roles]], [[saml]] |
| `backend/internal/domain/auth/session.go` | [[data-identity-and-sessions]], [[fresh-proof-reauth]], [[mfa-totp]], [[passkey-required-roles]], [[saml]], [[sessions-and-jwt]] |
| `backend/internal/domain/auth/sessionkeys.go` | [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/domain/auth/ssofactor.go` | [[oidc]], [[saml]] |
| `backend/internal/domain/cannedresponse/**` | [[canned-responses]], [[data-instance-and-misc]] |
| `backend/internal/domain/capability/**` | [[capability-table]], [[threat-model]] |
| `backend/internal/domain/capability/capability.go` | [[personas-and-roles]] |
| `backend/internal/domain/capability/caps.go` | [[follow-ups-and-linked-tickets]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]] |
| `backend/internal/domain/capability/routes.go` | [[route-map]] |
| `backend/internal/domain/capability/table.go` | [[mcp-server]], [[mcp-tools]], [[ticket-submission-by-role]] |
| `backend/internal/domain/capability/tools.go` | [[auth-methods-and-scopes]], [[follow-ups-and-linked-tickets]], [[mcp-server]], [[mcp-tools]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/capability/twins.go` | [[mcp-server]], [[mcp-tools]] |
| `backend/internal/domain/catalogue/**` | [[cti-classification]] |
| `backend/internal/domain/catalogue/catalogue.go` | [[viewer-layer]] |
| `backend/internal/domain/category/**` | [[cti-classification]] |
| `backend/internal/domain/connection/**` | [[data-mcp-connections]], [[mcp-connections]] |
| `backend/internal/domain/connection/rules.go` | [[auth-methods-and-scopes]], [[secrets-and-crypto]] |
| `backend/internal/domain/customfield/**` | [[custom-fields]], [[data-custom-fields]] |
| `backend/internal/domain/customfield/viewer_rules.go` | [[requester-view-and-visibility]], [[ticket-submission-by-role]] |
| `backend/internal/domain/dashboard/**` | [[dashboard]] |
| `backend/internal/domain/emailtemplate/**` | [[data-notifications]], [[email-templates]] |
| `backend/internal/domain/group/**` | [[cti-linked-groups]], [[groups-and-scope]] |
| `backend/internal/domain/notification/**` | [[data-notifications]], [[events-and-outbox]], [[notifications-and-email]] |
| `backend/internal/domain/notification/changes.go` | [[webhook-payloads]] |
| `backend/internal/domain/notification/channels.go` | [[webhook-payloads]], [[webhooks]] |
| `backend/internal/domain/notification/codec.go` | [[webhooks]] |
| `backend/internal/domain/notification/notification.go` | [[webhook-payloads]] |
| `backend/internal/domain/notification/staff.go` | [[followers-and-activity]] |
| `backend/internal/domain/notification/webhook_filter.go` | [[webhooks]] |
| `backend/internal/domain/passwordreset/**` | [[local-auth-and-passwords]] |
| `backend/internal/domain/passwordreset/service.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/domain/plugin/**` | [[data-instance-and-misc]], [[plugins-stub]], [[product-and-scope]] |
| `backend/internal/domain/registration/**` | [[self-service-signup]] |
| `backend/internal/domain/registration/service.go` | [[data-identity-and-sessions]], [[local-auth-and-passwords]] |
| `backend/internal/domain/report/**` | [[kpi-reports]] |
| `backend/internal/domain/siteicon/**` | [[branding-and-site-icon]], [[data-instance-and-misc]] |
| `backend/internal/domain/sla/**` | [[data-sla]], [[sla-tracking]] |
| `backend/internal/domain/tag/service.go` | [[data-tickets]], [[tags]] |
| `backend/internal/domain/tag/store.go` | [[tags]] |
| `backend/internal/domain/tag/tag.go` | [[tags]] |
| `backend/internal/domain/ticket/**` | [[data-tickets]] |
| `backend/internal/domain/ticket/actor.go` | [[viewer-layer]] |
| `backend/internal/domain/ticket/create_rules.go` | [[cti-classification]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]], [[viewer-layer]] |
| `backend/internal/domain/ticket/events.go` | [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/filter.go` | [[api-conventions]], [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]], [[ticket-search]] |
| `backend/internal/domain/ticket/followers.go` | [[followers-and-activity]] |
| `backend/internal/domain/ticket/followers_test.go` | [[followers-and-activity]] |
| `backend/internal/domain/ticket/guesttoken.go` | [[data-instance-and-misc]], [[guest-access]], [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/list_result.go` | [[ticket-list-views-and-filters]], [[ticket-search]] |
| `backend/internal/domain/ticket/reply_match.go` | [[ticket-search]] |
| `backend/internal/domain/ticket/reply_rules.go` | [[ticket-model-and-statuses]], [[viewer-layer]] |
| `backend/internal/domain/ticket/requester_view.go` | [[attachment-upload-and-storage]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-submission-by-role]], [[viewer-layer]] |
| `backend/internal/domain/ticket/scope.go` | [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]] |
| `backend/internal/domain/ticket/service.go` | [[adr-0002-close-skips-transition-check]], [[attachment-download-only]], [[attachment-upload-and-storage]], [[cti-classification]], [[cti-linked-groups]], [[data-attachments]], [[follow-ups-and-linked-tickets]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]] |
| `backend/internal/domain/ticket/sla_rematch.go` | [[sla-tracking]], [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/statuses_with_counts.go` | [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/store.go` | [[adr-0003-atomic-takes-audit-store]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/ticket.go` | [[adr-0002-close-skips-transition-check]], [[attachment-reputation]], [[attachment-upload-and-storage]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/visibility.go` | [[attachment-upload-and-storage]], [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]], [[viewer-layer]] |
| `backend/internal/domain/user/**` | [[users-and-user-management]] |
| `backend/internal/domain/user/connection_reasons.go` | [[credential-lifecycle]], [[passkeys]] |
| `backend/internal/domain/user/service.go` | [[appearance-dark-mode]], [[credential-lifecycle]], [[idp-lockout-guard]], [[local-auth-and-passwords]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[oidc]], [[passkeys]], [[saml]], [[secrets-and-crypto]], [[ticket-submission-by-role]], [[transactions-and-atomic]] |
| `backend/internal/domain/user/sso_guard.go` | [[idp-lockout-guard]] |
| `backend/internal/domain/user/totp.go` | [[mfa-totp]], [[secrets-and-crypto]] |
| `backend/internal/domain/user/user.go` | [[appearance-dark-mode]], [[local-auth-and-passwords]], [[notifications-and-email]], [[oauth-clients-and-service-users]], [[oidc]], [[personas-and-roles]], [[saml]], [[ticket-submission-by-role]] |
| `backend/internal/domain/viewer/**` | [[groups-and-scope]], [[threat-model]] |
| `backend/internal/domain/viewer/viewer.go` | [[personas-and-roles]], [[viewer-layer]] |
| `backend/internal/domain/webauthn/**` | [[passkeys]] |
| `backend/internal/mcp/classification.go` | [[mcp-server]] |
| `backend/internal/mcp/envelope.go` | [[capability-table]], [[mcp-server]], [[mcp-tools]] |
| `backend/internal/mcp/server.go` | [[error-codes]], [[mcp-server]], [[mcp-tools]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-search]], [[ticket-submission-by-role]] |
| `backend/internal/mcp/untrusted.go` | [[mcp-server]], [[threat-model]], [[xss-and-content]] |
| `backend/internal/middleware/**` | [[request-lifecycle]], [[threat-model]] |
| `backend/internal/middleware/*.go` | [[error-codes]] |
| `backend/internal/middleware/actorlimit.go` | [[api-keys]], [[mcp-server]], [[rate-limits]] |
| `backend/internal/middleware/auth.go` | [[accepted-risks]], [[api-keys]], [[auth-methods-and-scopes]], [[authn-overview]], [[credential-lifecycle]], [[data-credentials]], [[mcp-server]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[passkey-required-roles]], [[request-policy]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/middleware/cleanup_gate.go` | [[authn-overview]], [[sessions-and-jwt]] |
| `backend/internal/middleware/connection.go` | [[auth-methods-and-scopes]], [[authn-overview]], [[data-mcp-connections]], [[mcp-connections]] |
| `backend/internal/middleware/credential.go` | [[viewer-layer]] |
| `backend/internal/middleware/guestauth.go` | [[auth-methods-and-scopes]], [[authn-overview]], [[guest-access]], [[viewer-layer]] |
| `backend/internal/middleware/provenance.go` | [[audit]] |
| `backend/internal/middleware/ratelimit.go` | [[rate-limits]] |
| `backend/internal/middleware/reauth.go` | [[authn-overview]], [[fresh-proof-reauth]] |
| `backend/internal/middleware/viewer.go` | [[viewer-layer]] |
| `backend/internal/ratelimit/**` | [[data-instance-and-misc]], [[local-auth-and-passwords]], [[rate-limits]] |
| `backend/internal/reputation/**` | [[attachment-reputation]], [[data-attachments]], [[system-context]] |
| `backend/internal/reputation/client.go` | [[ssrf-and-outbound]] |
| `backend/internal/safehttp/**` | [[ssrf-and-outbound]], [[threat-model]] |
| `backend/internal/safehttp/safehttp.go` | [[accepted-risks]], [[webhooks]] |
| `backend/internal/server/attachment_storage.go` | [[attachment-upload-and-storage]] |
| `backend/internal/server/audit_names.go` | [[audit]] |
| `backend/internal/server/cleanup_gate.go` | [[accepted-risks]], [[authn-overview]], [[request-lifecycle]], [[sessions-and-jwt]], [[threat-model]] |
| `backend/internal/server/connections.go` | [[error-codes]], [[mcp-connections]], [[oauth-and-well-known]], [[rate-limits]] |
| `backend/internal/server/credentials_audit.go` | [[audit]], [[data-credentials]], [[oauth-clients-and-service-users]], [[webhooks]] |
| `backend/internal/server/doors.go` | [[cti-classification]], [[cti-linked-groups]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[threat-model]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-submission-by-role]], [[viewer-layer]] |
| `backend/internal/server/handler_*.go` | [[error-codes]] |
| `backend/internal/server/handler_admin_audit.go` | [[audit]], [[requester-view-and-visibility]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_connections.go` | [[api-conventions]], [[mcp-connections]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_credentials.go` | [[api-keys]], [[auth-methods-and-scopes]], [[data-credentials]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[transactions-and-atomic]], [[webhooks]] |
| `backend/internal/server/handler_admin_cti.go` | [[cti-classification]] |
| `backend/internal/server/handler_admin_email_templates.go` | [[email-templates]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_groups.go` | [[cti-linked-groups]], [[groups-and-scope]] |
| `backend/internal/server/handler_admin_passkeys.go` | [[passkeys]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_plugins.go` | [[plugins-stub]], [[product-and-scope]] |
| `backend/internal/server/handler_admin_settings*.go` | [[settings-keys]] |
| `backend/internal/server/handler_admin_settings.go` | [[attachment-reputation]], [[attachment-scanning]], [[cti-linked-groups]], [[groups-and-scope]], [[idp-lockout-guard]], [[passkey-required-roles]], [[settings]], [[ticket-model-and-statuses]], [[update-check]] |
| `backend/internal/server/handler_admin_settings_connections.go` | [[mcp-connections]] |
| `backend/internal/server/handler_admin_sso.go` | [[idp-lockout-guard]], [[oidc]], [[saml]] |
| `backend/internal/server/handler_admin_sso_guard.go` | [[accepted-risks]], [[idp-lockout-guard]], [[oidc]], [[saml]] |
| `backend/internal/server/handler_admin_statuses.go` | [[ticket-model-and-statuses]] |
| `backend/internal/server/handler_admin_users.go` | [[api-conventions]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[ticket-submission-by-role]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_webhook_history.go` | [[webhooks]] |
| `backend/internal/server/handler_attachments.go` | [[accepted-risks]], [[adr-0004-attachments-download-only]], [[attachment-download-only]], [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[data-attachments]], [[threat-model]], [[xss-and-content]] |
| `backend/internal/server/handler_auth.go` | [[local-auth-and-passwords]], [[mfa-totp]], [[oidc]], [[passkey-required-roles]], [[saml]], [[sessions-and-jwt]] |
| `backend/internal/server/handler_cannedresponses.go` | [[canned-responses]] |
| `backend/internal/server/handler_connect.go` | [[mcp-connections]] |
| `backend/internal/server/handler_custom_fields.go` | [[custom-fields]] |
| `backend/internal/server/handler_dashboard.go` | [[dashboard]] |
| `backend/internal/server/handler_followers.go` | [[followers-and-activity]] |
| `backend/internal/server/handler_guest.go` | [[attachment-upload-and-storage]], [[cti-classification]], [[cti-linked-groups]], [[follow-ups-and-linked-tickets]], [[guest-access]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-submission-by-role]] |
| `backend/internal/server/handler_logo.go` | [[branding-and-site-icon]], [[headers-and-csp]] |
| `backend/internal/server/handler_me.go` | [[appearance-dark-mode]], [[local-auth-and-passwords]], [[mfa-totp]], [[passkey-required-roles]], [[users-and-user-management]] |
| `backend/internal/server/handler_me_apikeys.go` | [[api-keys]], [[data-credentials]] |
| `backend/internal/server/handler_me_connections.go` | [[mcp-connections]] |
| `backend/internal/server/handler_me_sessions.go` | [[mcp-connections]], [[sessions-and-jwt]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_oauth_token.go` | [[auth-methods-and-scopes]], [[data-credentials]], [[oauth-and-well-known]], [[oauth-clients-and-service-users]], [[request-policy]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/server/handler_oidc.go` | [[oidc]] |
| `backend/internal/server/handler_passkeys.go` | [[mfa-totp]], [[passkey-required-roles]], [[passkeys]], [[request-policy]] |
| `backend/internal/server/handler_password_reset.go` | [[local-auth-and-passwords]] |
| `backend/internal/server/handler_post_upgrade.go` | [[post-upgrade-wizard]] |
| `backend/internal/server/handler_reauth.go` | [[fresh-proof-reauth]] |
| `backend/internal/server/handler_reports.go` | [[kpi-reports]] |
| `backend/internal/server/handler_setup.go` | [[local-auth-and-passwords]], [[secrets-and-crypto]], [[setup-and-first-run]] |
| `backend/internal/server/handler_signup.go` | [[self-service-signup]] |
| `backend/internal/server/handler_site_icon.go` | [[branding-and-site-icon]], [[headers-and-csp]], [[xss-and-content]] |
| `backend/internal/server/handler_sla.go` | [[sla-tracking]] |
| `backend/internal/server/handler_tags.go` | [[tags]] |
| `backend/internal/server/handler_tickets.go` | [[adr-0002-close-skips-transition-check]], [[api-conventions]], [[cti-classification]], [[cti-linked-groups]], [[follow-ups-and-linked-tickets]], [[followers-and-activity]], [[mcp-server]], [[requester-view-and-visibility]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]], [[ticket-submission-by-role]] |
| `backend/internal/server/mcp_challenge.go` | [[data-mcp-connections]], [[mcp-connections]] |
| `backend/internal/server/mcp_list_parity_test.go` | [[parity-matrix]] |
| `backend/internal/server/mcp_origin.go` | [[mcp-server]], [[request-policy]] |
| `backend/internal/server/notify/**` | [[data-notifications]] |
| `backend/internal/server/notify/email.go` | [[email-templates]], [[local-auth-and-passwords]], [[notifications-and-email]], [[ssrf-and-outbound]], [[text-formatting]], [[ticket-submission-by-role]] |
| `backend/internal/server/notify/format.go` | [[text-formatting]], [[webhook-payloads]], [[webhooks]] |
| `backend/internal/server/notify/format_discord.go` | [[text-formatting]], [[webhook-payloads]] |
| `backend/internal/server/notify/format_jira.go` | [[webhook-payloads]] |
| `backend/internal/server/notify/format_slack.go` | [[webhook-payloads]] |
| `backend/internal/server/notify/format_teams.go` | [[text-formatting]], [[webhook-payloads]] |
| `backend/internal/server/notify/html_joined.go` | [[email-templates]] |
| `backend/internal/server/notify/html_validate.go` | [[email-templates]] |
| `backend/internal/server/notify/multi.go` | [[notifications-and-email]] |
| `backend/internal/server/notify/outbox.go` | [[background-jobs]], [[events-and-outbox]], [[notifications-and-email]], [[self-service-signup]], [[webhooks]] |
| `backend/internal/server/notify/split.go` | [[events-and-outbox]], [[notifications-and-email]] |
| `backend/internal/server/notify/staff.go` | [[followers-and-activity]], [[notifications-and-email]] |
| `backend/internal/server/notify/templates.go` | [[email-templates]], [[notifications-and-email]] |
| `backend/internal/server/notify/templates/**` | [[email-templates]] |
| `backend/internal/server/notify/webhook.go` | [[api-keys]], [[secrets-and-crypto]], [[ssrf-and-outbound]], [[webhook-payloads]], [[webhooks]] |
| `backend/internal/server/notify/webhook_body.go` | [[webhook-payloads]], [[webhooks]] |
| `backend/internal/server/oauth_*.go` | [[error-codes]] |
| `backend/internal/server/oauth_authorize.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/oauth_metadata.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/oauth_register.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/oauth_revoke.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/oauth_server.go` | [[headers-and-csp]], [[mcp-connections]], [[oauth-and-well-known]], [[request-lifecycle]], [[route-map]] |
| `backend/internal/server/oauth_token.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/origin_guard.go` | [[mcp-server]], [[request-lifecycle]], [[request-policy]], [[saml]], [[threat-model]] |
| `backend/internal/server/parity_*_test.go` | [[parity-matrix]] |
| `backend/internal/server/recover.go` | [[errors-and-envelope]], [[request-lifecycle]] |
| `backend/internal/server/reputation.go` | [[attachment-reputation]] |
| `backend/internal/server/respond.go` | [[api-conventions]], [[capability-table]], [[error-codes]], [[errors-and-envelope]], [[follow-ups-and-linked-tickets]], [[local-auth-and-passwords]], [[oauth-clients-and-service-users]], [[rate-limits]], [[request-lifecycle]], [[request-policy]], [[ticket-lifecycle]], [[ticket-model-and-statuses]] |
| `backend/internal/server/rootmux.go` | [[mcp-connections]], [[mcp-server]], [[product-and-scope]], [[request-lifecycle]], [[route-map]], [[system-context]], [[threat-model]] |
| `backend/internal/server/route_policy_test.go` | [[route-map]] |
| `backend/internal/server/routes.go` | [[api-keys]], [[attachment-download-only]], [[attachment-upload-and-storage]], [[authn-overview]], [[fresh-proof-reauth]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[passkey-required-roles]], [[passkeys]], [[request-lifecycle]], [[requester-view-and-visibility]], [[route-map]], [[saml]], [[self-service-signup]], [[settings]], [[ticket-submission-by-role]], [[users-and-user-management]] |
| `backend/internal/server/saml_assertion_spender.go` | [[saml]] |
| `backend/internal/server/saml_identity.go` | [[saml]] |
| `backend/internal/server/security_headers.go` | [[api-conventions]], [[attachment-download-only]], [[headers-and-csp]], [[request-lifecycle]], [[threat-model]] |
| `backend/internal/server/server.go` | [[adr-0001-concrete-service-pointers]], [[attachment-reputation]], [[attachment-scanning]], [[authn-overview]], [[idp-lockout-guard]], [[layering-and-dependencies]], [[mcp-server]], [[oidc]], [[request-lifecycle]], [[route-map]], [[saml]], [[threat-model]] |
| `backend/internal/server/sla_wiring.go` | [[sla-tracking]] |
| `backend/internal/server/spa.go` | [[branding-and-site-icon]], [[headers-and-csp]], [[request-lifecycle]] |
| `backend/internal/server/testdata/parity/**` | [[parity-matrix]] |
| `backend/internal/server/text_format.go` | [[text-formatting]], [[ticket-submission-by-role]] |
| `backend/internal/server/ticket_access.go` | [[api-conventions]], [[attachment-upload-and-storage]], [[errors-and-envelope]], [[groups-and-scope]], [[request-lifecycle]], [[requester-view-and-visibility]], [[threat-model]], [[viewer-layer]] |
| `backend/internal/server/ticket_scope.go` | [[followers-and-activity]], [[groups-and-scope]], [[requester-view-and-visibility]], [[viewer-layer]] |
| `backend/internal/server/ticket_view.go` | [[requester-view-and-visibility]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]] |
| `backend/internal/server/tz.go` | [[dashboard]], [[kpi-reports]] |
| `backend/internal/server/viewer.go` | [[groups-and-scope]], [[personas-and-roles]], [[viewer-layer]] |
| `backend/internal/server/webhook_source.go` | [[webhooks]] |
| `backend/internal/testutil/migrationcheck.go` | [[migration-history]] |
| `backend/internal/testutil/txrunner.go` | [[transactions-and-atomic]] |
| `backend/internal/ui/**` | [[product-and-scope]], [[runtime-and-processes]] |
| `backend/internal/updatecheck/**` | [[settings-keys]], [[system-context]], [[update-check]] |
| `backend/internal/updatecheck/updatecheck.go` | [[background-jobs]], [[ssrf-and-outbound]] |
| `backend/queries/**` | [[schema-conventions]], [[search-and-indexes]] |
| `backend/queries/attachment_reputation.sql` | [[attachment-reputation]], [[data-attachments]] |
| `backend/queries/audit.sql` | [[audit]], [[data-audit]] |
| `backend/queries/audit_feed.sql` | [[audit]], [[data-audit]], [[followers-and-activity]] |
| `backend/queries/auth.sql` | [[api-keys]], [[credential-lifecycle]], [[data-credentials]], [[data-notifications]], [[oauth-clients-and-service-users]], [[webhooks]] |
| `backend/queries/canned_responses.sql` | [[canned-responses]], [[data-instance-and-misc]] |
| `backend/queries/categories.sql` | [[cti-classification]], [[data-catalogue-and-groups]] |
| `backend/queries/custom_fields.sql` | [[custom-fields]], [[data-custom-fields]] |
| `backend/queries/email_templates.sql` | [[data-notifications]], [[email-templates]] |
| `backend/queries/groups.sql` | [[cti-linked-groups]], [[data-catalogue-and-groups]], [[groups-and-scope]] |
| `backend/queries/guest_tokens.sql` | [[data-instance-and-misc]], [[guest-access]] |
| `backend/queries/instance_secrets.sql` | [[data-instance-and-misc]] |
| `backend/queries/oauth_connections.sql` | [[data-mcp-connections]], [[mcp-connections]], [[transactions-and-atomic]] |
| `backend/queries/outbox.sql` | [[data-notifications]], [[events-and-outbox]] |
| `backend/queries/password_reset.sql` | [[data-identity-and-sessions]], [[local-auth-and-passwords]] |
| `backend/queries/pending_registrations.sql` | [[data-identity-and-sessions]], [[self-service-signup]] |
| `backend/queries/plugins.sql` | [[data-instance-and-misc]], [[plugins-stub]] |
| `backend/queries/rate_limit.sql` | [[data-instance-and-misc]], [[rate-limits]] |
| `backend/queries/sessions.sql` | [[authn-overview]], [[data-identity-and-sessions]], [[saml]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/queries/settings.sql` | [[data-instance-and-misc]], [[passkey-required-roles]], [[settings]] |
| `backend/queries/setup.sql` | [[setup-and-first-run]] |
| `backend/queries/site_icon.sql` | [[branding-and-site-icon]], [[data-instance-and-misc]] |
| `backend/queries/sla.sql` | [[data-sla]], [[sla-tracking]] |
| `backend/queries/status_history.sql` | [[data-tickets]] |
| `backend/queries/statuses.sql` | [[data-tickets]], [[ticket-model-and-statuses]] |
| `backend/queries/tags.sql` | [[data-tickets]], [[tags]] |
| `backend/queries/ticket_followers.sql` | [[data-tickets]], [[followers-and-activity]] |
| `backend/queries/ticket_reply_search.sql` | [[ticket-search]] |
| `backend/queries/tickets.sql` | [[cti-classification]], [[dashboard]], [[data-attachments]], [[data-tickets]], [[follow-ups-and-linked-tickets]], [[groups-and-scope]], [[kpi-reports]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]] |
| `backend/queries/users.sql` | [[api-keys]], [[appearance-dark-mode]], [[credential-lifecycle]], [[data-credentials]], [[data-identity-and-sessions]], [[data-mcp-connections]], [[idp-lockout-guard]], [[local-auth-and-passwords]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[oidc]], [[post-upgrade-wizard]], [[saml]], [[secrets-and-crypto]], [[transactions-and-atomic]], [[users-and-user-management]] |
| `backend/queries/webauthn.sql` | [[data-identity-and-sessions]], [[passkeys]] |
| `backend/queries/webhook_deliveries.sql` | [[data-notifications]], [[webhooks]] |
| `backend/sqlc.yaml` | [[layering-and-dependencies]], [[schema-conventions]] |
| `docker/**` | [[runtime-and-processes]] |
| `docker/docker-compose.yml` | [[system-context]] |
| `docs/api/openapi.yaml` | [[api-conventions]], [[route-map]] |
| `frontend/e2e-csp/**` | [[headers-and-csp]] |
| `frontend/playwright.csp.config.ts` | [[headers-and-csp]] |
| `frontend/public/theme-init.js` | [[appearance-dark-mode]] |
| `frontend/scripts/csp-server.mjs` | [[headers-and-csp]] |
| `frontend/src/api/client.ts` | [[fresh-proof-reauth]] |
| `frontend/src/api/dashboard.ts` | [[dashboard]] |
| `frontend/src/api/guest.ts` | [[guest-access]], [[text-formatting]] |
| `frontend/src/api/preferences.ts` | [[appearance-dark-mode]] |
| `frontend/src/api/reports.ts` | [[kpi-reports]] |
| `frontend/src/api/setup.ts` | [[setup-and-first-run]] |
| `frontend/src/api/tickets.ts` | [[attachment-download-only]], [[text-formatting]] |
| `frontend/src/components/AppearanceSection.tsx` | [[appearance-dark-mode]] |
| `frontend/src/components/AuditProvenance.tsx` | [[audit]] |
| `frontend/src/components/ConnectedAppsSection.tsx` | [[mcp-connections]] |
| `frontend/src/components/InsecureConfigBanner.tsx` | [[attachment-scanning]], [[update-check]] |
| `frontend/src/components/ReauthDialog.tsx` | [[fresh-proof-reauth]] |
| `frontend/src/components/TagInput.tsx` | [[tags]] |
| `frontend/src/components/TicketText.tsx` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/components/admin/AvailableQueueSection.tsx` | [[groups-and-scope]] |
| `frontend/src/components/admin/UserConnectionsCard.tsx` | [[mcp-connections]] |
| `frontend/src/components/charts/**` | [[kpi-reports]] |
| `frontend/src/components/charts/AreaChart.tsx` | [[dashboard]] |
| `frontend/src/components/charts/VolumeTrend.tsx` | [[dashboard]] |
| `frontend/src/components/charts/geometry.ts` | [[dashboard]] |
| `frontend/src/components/dashboard/**` | [[dashboard]] |
| `frontend/src/components/reports/**` | [[kpi-reports]] |
| `frontend/src/components/theme/**` | [[appearance-dark-mode]] |
| `frontend/src/components/ticket/AttachmentList.tsx` | [[attachment-reputation]] |
| `frontend/src/components/ticket/AuditFeed.tsx` | [[followers-and-activity]] |
| `frontend/src/components/ticket/ClassificationPanel.tsx` | [[cti-classification]] |
| `frontend/src/components/ticket/FollowersPanel.tsx` | [[followers-and-activity]] |
| `frontend/src/components/ticket/ReplyComposer.tsx` | [[canned-responses]] |
| `frontend/src/components/ticket/ReplyMatch.tsx` | [[text-formatting]] |
| `frontend/src/hooks/useSiteBranding.ts` | [[branding-and-site-icon]] |
| `frontend/src/index.css` | [[appearance-dark-mode]] |
| `frontend/src/lib/adminHealth.ts` | [[dashboard]], [[update-check]] |
| `frontend/src/lib/afterUpgrade.ts` | [[post-upgrade-wizard]] |
| `frontend/src/lib/auditDoors.ts` | [[audit]] |
| `frontend/src/lib/auditSearch.ts` | [[audit]] |
| `frontend/src/lib/branding.ts` | [[branding-and-site-icon]] |
| `frontend/src/lib/ctiDescription.ts` | [[cti-classification]] |
| `frontend/src/lib/dashboard.ts` | [[dashboard]] |
| `frontend/src/lib/format.ts` | [[dashboard]], [[kpi-reports]] |
| `frontend/src/lib/kpi.ts` | [[kpi-reports]] |
| `frontend/src/lib/markdown.worker.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownAllowList.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownBackend.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownComponents.tsx` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownCore.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownLimits.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownRunner.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/publicPaths.ts` | [[appearance-dark-mode]] |
| `frontend/src/lib/reauth.ts` | [[fresh-proof-reauth]] |
| `frontend/src/lib/saveFile.ts` | [[kpi-reports]] |
| `frontend/src/lib/statusColor.ts` | [[appearance-dark-mode]] |
| `frontend/src/lib/theme.ts` | [[appearance-dark-mode]] |
| `frontend/src/lib/ticketSearch.ts` | [[ticket-list-views-and-filters]], [[ticket-search]] |
| `frontend/src/lib/updateCheck.ts` | [[update-check]] |
| `frontend/src/pages/AfterUpgradePage.tsx` | [[post-upgrade-wizard]] |
| `frontend/src/pages/ConnectPage.tsx` | [[mcp-connections]] |
| `frontend/src/pages/DashboardPage.tsx` | [[dashboard]] |
| `frontend/src/pages/GuestTicketPage.tsx` | [[guest-access]], [[ticket-submission-by-role]] |
| `frontend/src/pages/GuestTicketViewPage.tsx` | [[guest-access]] |
| `frontend/src/pages/GuestTrackPage.tsx` | [[guest-access]] |
| `frontend/src/pages/NewTicketPage.tsx` | [[ticket-submission-by-role]] |
| `frontend/src/pages/ReportsPage.tsx` | [[kpi-reports]] |
| `frontend/src/pages/SetupPage.tsx` | [[setup-and-first-run]] |
| `frontend/src/pages/TicketDetailPage.tsx` | [[ticket-lifecycle]] |
| `frontend/src/pages/TicketListPage.tsx` | [[ticket-list-views-and-filters]], [[ticket-search]] |
| `frontend/src/pages/admin/AdminAuditPage.tsx` | [[audit]] |
| `frontend/src/pages/admin/CannedResponsesPage.tsx` | [[canned-responses]] |
| `frontend/src/pages/admin/CategoriesPage.tsx` | [[cti-classification]], [[cti-linked-groups]] |
| `frontend/src/pages/admin/GroupsPage.tsx` | [[groups-and-scope]] |
| `frontend/src/pages/admin/RoutingPage.tsx` | [[cti-linked-groups]] |
| `frontend/src/pages/admin/TagsPage.tsx` | [[tags]] |
| `frontend/src/pages/admin/WebhooksPage.tsx` | [[webhooks]] |
| `frontend/src/pages/admin/settings/**` | [[settings]] |
| `frontend/src/pages/admin/settings/BrandingSettingsPage.tsx` | [[branding-and-site-icon]] |
| `frontend/src/pages/admin/settings/ConnectionsSwitchOff.tsx` | [[mcp-connections]] |
| `frontend/src/pages/admin/settings/sections/ConnectedAppsOrgSection.tsx` | [[mcp-connections]] |
| `frontend/src/pages/admin/settings/sections/IconSection.tsx` | [[branding-and-site-icon]] |
| `frontend/src/pages/admin/settings/sections/IdentitySection.tsx` | [[branding-and-site-icon]] |
| `frontend/src/pages/admin/settings/sections/MCPConnectionsSection.tsx` | [[mcp-connections]] |
| `frontend/src/pages/admin/settings/sections/MalwareScanningSection.tsx` | [[attachment-scanning]] |
| `frontend/src/pages/admin/settings/sections/ReputationSection.tsx` | [[attachment-reputation]] |
| `frontend/src/pages/admin/settings/sections/TicketLifecycleSection.tsx` | [[ticket-lifecycle]] |
| `frontend/src/pages/admin/settings/sections/TicketVisibilitySection.tsx` | [[groups-and-scope]] |
| `frontend/src/pages/admin/settings/sections/UpdatesSection.tsx` | [[update-check]] |
| `frontend/src/pages/attachments-download-only.test.tsx` | [[adr-0004-attachments-download-only]], [[attachment-download-only]] |
| `frontend/src/router.tsx` | [[post-upgrade-wizard]], [[settings]], [[setup-and-first-run]] |
| `frontend/src/store/theme.ts` | [[appearance-dark-mode]] |
| `frontend/src/styles/markdown.css` | [[appearance-dark-mode]] |
