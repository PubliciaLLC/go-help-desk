---
title: Source map
type: meta
area: meta
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
---
# Source map

Generated from the code_sources of every note by `go run ./tools/handbookcheck -write-source-map`. Do not edit by hand.

| code path | notes |
|---|---|
| `.dockerignore` | [[docker-and-compose]] |
| `.github/workflows/ci.yml` | [[backend-integration-tests]], [[ci-pipelines]], [[end-to-end-and-csp-tests]], [[test-guards]], [[testing-strategy]] |
| `.github/workflows/dependencies.yml` | [[ci-pipelines]] |
| `.github/workflows/handbook.yml` | [[ci-pipelines]] |
| `.github/workflows/pr-test-guard.yml` | [[ci-pipelines]], [[test-guards]], [[testing-strategy]] |
| `.github/workflows/release.yml` | [[ci-pipelines]], [[release-process]], [[test-guards]] |
| `.github/workflows/site-openapi.yml` | [[backend-integration-tests]], [[ci-pipelines]], [[test-guards]], [[website-and-openapi-sync]] |
| `backend/Dockerfile` | [[docker-and-compose]], [[frontend-architecture]], [[product-and-scope]], [[release-process]], [[runtime-and-processes]] |
| `backend/cmd/server/**` | [[pkg-cmd-server]], [[runtime-and-processes]] |
| `backend/cmd/server/args.go` | [[cli-subcommands]], [[configuration-loading]], [[email-case]], [[product-and-scope]] |
| `backend/cmd/server/auditretention.go` | [[adr-0026-audit-access-retention-provenance]], [[audit]], [[background-jobs]], [[data-audit]] |
| `backend/cmd/server/emailtwins.go` | [[cli-subcommands]], [[email-case]], [[migration-history]] |
| `backend/cmd/server/emailtwins_fix.go` | [[cli-subcommands]], [[email-case]] |
| `backend/cmd/server/idempotency_sweep.go` | [[idempotency-key]], [[ticket-lifecycle]] |
| `backend/cmd/server/jwtsecret.go` | [[adr-0012-jwt-key-stored-unencrypted]], [[configuration-loading]], [[data-instance-and-misc]], [[env-vars]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/cmd/server/main.go` | [[adr-0006-sessions-are-server-rows]], [[adr-0026-audit-access-retention-provenance]], [[background-jobs]], [[cli-subcommands]], [[configuration-loading]], [[data-mcp-connections]], [[email-case]], [[env-vars]], [[layering-and-dependencies]], [[mcp-connections]], [[plugins-stub]], [[product-and-scope]], [[rebuild-guide]], [[schema-changes]], [[sessions-and-jwt]], [[sla-tracking]], [[system-context]], [[ticket-lifecycle]], [[transactions-and-atomic]], [[update-check]], [[upgrade-and-rollback]] |
| `backend/cmd/server/outbox_wiring.go` | [[adr-0025-consumer-is-a-channel-row]], [[background-jobs]], [[events-and-outbox]], [[layering-and-dependencies]], [[notifications-and-email]], [[rebuild-guide]], [[transactions-and-atomic]] |
| `backend/cmd/server/passkeys.go` | [[configuration-loading]], [[passkeys]] |
| `backend/cmd/server/prepare_reply_search.go` | [[cli-subcommands]], [[env-vars]], [[search-and-indexes]], [[ticket-search]] |
| `backend/cmd/server/resetfactors.go` | [[cli-subcommands]], [[mfa-totp]], [[transactions-and-atomic]] |
| `backend/cmd/server/samlsigningoff.go` | [[cli-subcommands]], [[saml]] |
| `backend/cmd/server/secrets.go` | [[adr-0031-secrets-sealed-under-session-secret]], [[cli-subcommands]], [[configuration-loading]], [[env-vars]], [[secrets-and-crypto]], [[upgrade-and-rollback]] |
| `backend/cmd/server/secrets_key_test.go` | [[upgrade-and-rollback]] |
| `backend/cmd/server/sla_wiring.go` | [[background-jobs]], [[sla-tracking]] |
| `backend/cmd/server/unlock.go` | [[cli-subcommands]], [[local-auth-and-passwords]], [[secrets-and-crypto]], [[transactions-and-atomic]] |
| `backend/go.mod` | [[layering-and-dependencies]], [[product-and-scope]] |
| `backend/internal/antivirus/**` | [[attachment-scanning]], [[pkg-antivirus]], [[system-context]] |
| `backend/internal/antivirus/antivirus.go` | [[ssrf-and-outbound]] |
| `backend/internal/apierr/**` | [[pkg-apierr]], [[request-lifecycle]], [[request-policy]] |
| `backend/internal/apierr/apierr.go` | [[error-codes]], [[errors-and-envelope]] |
| `backend/internal/atrest/**` | [[pkg-atrest]] |
| `backend/internal/atrest/atrest.go` | [[adr-0031-secrets-sealed-under-session-secret]], [[rebuild-guide]], [[secrets-and-crypto]], [[upgrade-and-rollback]] |
| `backend/internal/config/**` | [[env-vars]], [[pkg-config]] |
| `backend/internal/config/compose_env_test.go` | [[release-process]] |
| `backend/internal/config/config.go` | [[adr-0011-rate-limits-in-database]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[configuration-loading]], [[mcp-server]], [[notifications-and-email]], [[rate-limits]], [[secrets-and-crypto]], [[setup-and-first-run]], [[system-context]], [[upgrade-and-rollback]] |
| `backend/internal/config/insecure.go` | [[adr-0012-jwt-key-stored-unencrypted]], [[configuration-loading]], [[secrets-and-crypto]] |
| `backend/internal/database/*store/**` | [[pkg-database-stores]] |
| `backend/internal/database/adminstore/**` | [[data-instance-and-misc]], [[pkg-admin]], [[settings]] |
| `backend/internal/database/adminstore/adminstore.go` | [[saml]], [[secrets-and-crypto]], [[settings-keys]], [[transactions-and-atomic]] |
| `backend/internal/database/atreststore/**` | [[data-instance-and-misc]], [[secrets-and-crypto]] |
| `backend/internal/database/atreststore/adopt.go` | [[cli-subcommands]] |
| `backend/internal/database/atreststore/open.go` | [[accepted-risks]], [[adr-0031-secrets-sealed-under-session-secret]], [[cli-subcommands]], [[data-notifications]], [[rebuild-guide]], [[runtime-and-processes]], [[settings]], [[transactions-and-atomic]], [[upgrade-and-rollback]] |
| `backend/internal/database/atreststore/ops.go` | [[adr-0031-secrets-sealed-under-session-secret]], [[cli-subcommands]], [[layering-and-dependencies]], [[runtime-and-processes]], [[transactions-and-atomic]], [[upgrade-and-rollback]] |
| `backend/internal/database/atreststore/rotate.go` | [[cli-subcommands]] |
| `backend/internal/database/atreststore/unseal.go` | [[cli-subcommands]], [[upgrade-and-rollback]] |
| `backend/internal/database/atreststore/unseal_test.go` | [[upgrade-and-rollback]] |
| `backend/internal/database/auditstore/**` | [[audit]], [[data-audit]], [[pkg-audit]] |
| `backend/internal/database/auditstore/auditstore.go` | [[adr-0026-audit-access-retention-provenance]], [[threat-model]] |
| `backend/internal/database/authstore/**` | [[data-credentials]] |
| `backend/internal/database/authstore/authstore.go` | [[adr-0007-security-epoch]], [[adr-0009-credentials-follow-owner]], [[api-keys]], [[credential-lifecycle]], [[data-notifications]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[transactions-and-atomic]], [[webhook-message-layouts]], [[webhooks]] |
| `backend/internal/database/cannedresponsestore/**` | [[data-instance-and-misc]] |
| `backend/internal/database/cannedresponsestore/cannedresponsestore.go` | [[canned-responses]] |
| `backend/internal/database/categorystore/**` | [[cti-classification]], [[data-catalogue-and-groups]], [[pkg-category]] |
| `backend/internal/database/categorystore/audit.go` | [[transactions-and-atomic]] |
| `backend/internal/database/connectionstore/**` | [[data-mcp-connections]], [[mcp-connections]], [[pkg-connection]] |
| `backend/internal/database/connectionstore/runner.go` | [[transactions-and-atomic]] |
| `backend/internal/database/convert.go` | [[pkg-database]], [[schema-conventions]] |
| `backend/internal/database/customfieldstore/**` | [[custom-fields]], [[data-custom-fields]], [[pkg-customfield]] |
| `backend/internal/database/customfieldstore/customfieldstore.go` | [[transactions-and-atomic]] |
| `backend/internal/database/db.go` | [[layering-and-dependencies]], [[pkg-database]], [[runtime-and-processes]], [[schema-conventions]] |
| `backend/internal/database/dbretry/**` | [[pkg-database]], [[request-lifecycle]] |
| `backend/internal/database/dbretry/dbretry.go` | [[events-and-outbox]], [[layering-and-dependencies]], [[secrets-and-crypto]], [[ticket-lifecycle]], [[transactions-and-atomic]] |
| `backend/internal/database/emailtemplatestore/**` | [[email-templates]], [[pkg-emailtemplate]] |
| `backend/internal/database/emailtemplatestore/emailtemplatestore.go` | [[data-notifications]], [[transactions-and-atomic]] |
| `backend/internal/database/groupstore/**` | [[cti-linked-groups]], [[data-catalogue-and-groups]], [[groups-and-scope]], [[pkg-group]] |
| `backend/internal/database/groupstore/txn.go` | [[transactions-and-atomic]] |
| `backend/internal/database/migrate.go` | [[backend-integration-tests]], [[email-case]], [[migration-history]], [[pkg-database]], [[rebuild-guide]], [[runtime-and-processes]], [[schema-changes]], [[upgrade-and-rollback]] |
| `backend/internal/database/migrate_older_source_test.go` | [[schema-changes]], [[upgrade-and-rollback]] |
| `backend/internal/database/migrate_report_test.go` | [[schema-changes]], [[upgrade-and-rollback]] |
| `backend/internal/database/migrations/**` | [[migration-history]], [[pkg-database]], [[schema-changes]], [[search-and-indexes]], [[upgrade-and-rollback]] |
| `backend/internal/database/migrations/000001_init.up.sql` | [[data-attachments]], [[data-audit]], [[data-catalogue-and-groups]], [[data-credentials]], [[data-identity-and-sessions]], [[data-instance-and-misc]], [[data-sla]], [[data-tickets]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000002_saml_settings.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000003_site_settings.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000004_tags.up.sql` | [[data-tickets]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000005_guest_fields.up.sql` | [[data-tickets]] |
| `backend/internal/database/migrations/000006_reply_notify_customer.up.sql` | [[data-tickets]] |
| `backend/internal/database/migrations/000007_status_active.up.sql` | [[data-tickets]], [[schema-conventions]] |
| `backend/internal/database/migrations/000008_ticket_status_history.up.sql` | [[data-tickets]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000009_custom_fields.up.sql` | [[data-custom-fields]], [[erd-overview]] |
| `backend/internal/database/migrations/000010_user_disabled.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000011_pending_registrations.up.sql` | [[data-identity-and-sessions]], [[erd-overview]] |
| `backend/internal/database/migrations/000012_canned_responses.up.sql` | [[data-instance-and-misc]], [[erd-overview]] |
| `backend/internal/database/migrations/000013_type_category_consistency.up.sql` | [[data-catalogue-and-groups]], [[data-instance-and-misc]], [[data-tickets]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000014_ticket_search.up.sql` | [[data-tickets]], [[schema-conventions]], [[ticket-search]] |
| `backend/internal/database/migrations/000015_oidc_subject.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000016_oidc_settings.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000017_oidc_subject_unique.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000018_mfa_failed_attempts.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000019_sla_policy_tiers.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000020_sessions.up.sql` | [[data-identity-and-sessions]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000021_search_indexes.up.sql` | [[data-catalogue-and-groups]], [[data-credentials]], [[data-identity-and-sessions]], [[data-tickets]], [[schema-conventions]] |
| `backend/internal/database/migrations/000022_guest_access_tokens.up.sql` | [[data-instance-and-misc]], [[data-tickets]], [[erd-overview]], [[guest-access]] |
| `backend/internal/database/migrations/000023_attachment_detection_and_quarantine.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000024_attachment_reputation.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000025_sla_pause.up.sql` | [[data-tickets]], [[schema-conventions]] |
| `backend/internal/database/migrations/000026_webhook_payload_format.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000027_sla_frozen_elapsed.up.sql` | [[data-sla]] |
| `backend/internal/database/migrations/000028_repair_resolved_status_invariant.up.sql` | [[data-sla]], [[data-tickets]] |
| `backend/internal/database/migrations/000029_webauthn_credentials.up.sql` | [[data-identity-and-sessions]], [[erd-overview]] |
| `backend/internal/database/migrations/000030_audit_log_search_indexes.up.sql` | [[data-audit]] |
| `backend/internal/database/migrations/000031_notification_outbox.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000032_pending_registrations_no_password.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000033_pending_registrations_no_display_name.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000034_webhook_last_delivery.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000035_spent_saml_handovers.up.sql` | [[data-identity-and-sessions]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000036_instance_secrets.up.sql` | [[data-instance-and-misc]], [[schema-conventions]], [[secrets-and-crypto]] |
| `backend/internal/database/migrations/000037_webhook_deliveries.up.sql` | [[data-notifications]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000038_webhook_ticket_filter.up.sql` | [[data-notifications]], [[schema-conventions]] |
| `backend/internal/database/migrations/000039_drop_orphaned_field_assignments.up.sql` | [[data-custom-fields]], [[erd-overview]] |
| `backend/internal/database/migrations/000040_assignment_visible_on_new_default.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000041_oauth_client_service_users.down.sql` | [[erd-overview]] |
| `backend/internal/database/migrations/000041_oauth_client_service_users.up.sql` | [[data-credentials]], [[data-identity-and-sessions]], [[erd-overview]], [[oauth-clients-and-service-users]], [[schema-conventions]] |
| `backend/internal/database/migrations/000042_staff_email_preferences.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000043_sla_record_rematch.up.sql` | [[data-sla]], [[erd-overview]] |
| `backend/internal/database/migrations/000044_password_rehash_started.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000045_must_change_password.up.sql` | [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000046_ticket_followers.up.sql` | [[data-tickets]], [[erd-overview]] |
| `backend/internal/database/migrations/000047_ticket_reopen_count.up.sql` | [[data-tickets]] |
| `backend/internal/database/migrations/000049_password_reset_tokens.up.sql` | [[data-identity-and-sessions]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000050_api_keys_created_by.up.sql` | [[data-credentials]], [[data-notifications]], [[erd-overview]] |
| `backend/internal/database/migrations/000051_webhook_delivery_dropped.up.sql` | [[data-notifications]], [[schema-conventions]] |
| `backend/internal/database/migrations/000052_staff_email_off_on_upgrade.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000053_unassign_deleted_assignees.up.sql` | [[data-audit]], [[data-tickets]], [[erd-overview]] |
| `backend/internal/database/migrations/000054_attachment_uploaded_by_guest.up.sql` | [[data-attachments]] |
| `backend/internal/database/migrations/000055_text_format.up.sql` | [[data-tickets]], [[schema-conventions]] |
| `backend/internal/database/migrations/000056_ticket_source_channel.up.sql` | [[data-tickets]], [[schema-conventions]] |
| `backend/internal/database/migrations/000057_email_template_overrides.up.sql` | [[data-notifications]], [[erd-overview]] |
| `backend/internal/database/migrations/000058_email_template_html.up.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000059_custom_field_retired_options.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000060_ticket_filter_indexes.up.sql` | [[data-tickets]] |
| `backend/internal/database/migrations/000061_ticket_type_index.up.sql` | [[data-tickets]] |
| `backend/internal/database/migrations/000062_reply_search.up.sql` | [[data-tickets]], [[schema-conventions]], [[ticket-search]] |
| `backend/internal/database/migrations/000063_rate_limit_counters.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000064_ticket_links_follow_up.up.sql` | [[data-tickets]], [[follow-ups-and-linked-tickets]] |
| `backend/internal/database/migrations/000065_custom_field_guest_visible.down.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000065_custom_field_guest_visible.up.sql` | [[data-custom-fields]] |
| `backend/internal/database/migrations/000066_passkey_required_roles.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000067_sla_alerts.up.sql` | [[data-identity-and-sessions]], [[data-instance-and-misc]], [[data-sla]] |
| `backend/internal/database/migrations/000068_tickets_done_at_index.up.sql` | [[dashboard]], [[data-tickets]] |
| `backend/internal/database/migrations/000069_cti_description.up.sql` | [[data-catalogue-and-groups]], [[schema-conventions]] |
| `backend/internal/database/migrations/000070_site_icon.down.sql` | [[branding-and-site-icon]] |
| `backend/internal/database/migrations/000070_site_icon.up.sql` | [[branding-and-site-icon]], [[data-instance-and-misc]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000071_user_theme.down.sql` | [[appearance-dark-mode]] |
| `backend/internal/database/migrations/000071_user_theme.up.sql` | [[appearance-dark-mode]], [[data-identity-and-sessions]] |
| `backend/internal/database/migrations/000072_api_keys_owner_cleanup.up.sql` | [[credential-lifecycle]], [[data-audit]], [[data-credentials]] |
| `backend/internal/database/migrations/000073_pending_registration_token_hash.up.sql` | [[data-identity-and-sessions]], [[schema-conventions]] |
| `backend/internal/database/migrations/000074_oauth_clients_last_used.up.sql` | [[data-credentials]], [[oauth-clients-and-service-users]] |
| `backend/internal/database/migrations/000075_audit_provenance.up.sql` | [[data-audit]], [[erd-overview]] |
| `backend/internal/database/migrations/000076_mcp_connections.down.sql` | [[data-mcp-connections]] |
| `backend/internal/database/migrations/000076_mcp_connections.up.sql` | [[data-identity-and-sessions]], [[data-mcp-connections]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000077_totp_last_step.up.sql` | [[data-identity-and-sessions]], [[secrets-and-crypto]] |
| `backend/internal/database/migrations/000078_secrets_at_rest.down.sql` | [[data-notifications]] |
| `backend/internal/database/migrations/000078_secrets_at_rest.up.sql` | [[adr-0031-secrets-sealed-under-session-secret]], [[data-identity-and-sessions]], [[data-instance-and-misc]], [[erd-overview]], [[schema-conventions]], [[secrets-and-crypto]] |
| `backend/internal/database/migrations/000079_ticket_ccs.up.sql` | [[copy-recipients]], [[data-attachments]], [[data-identity-and-sessions]], [[data-instance-and-misc]], [[data-tickets]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000080_retired_beta_keys.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000081_group_archive.up.sql` | [[data-catalogue-and-groups]], [[data-tickets]], [[erd-overview]], [[schema-conventions]] |
| `backend/internal/database/migrations/000082_cti_levels_on_upgrade.up.sql` | [[data-instance-and-misc]] |
| `backend/internal/database/migrations/000083_custom_field_staff_only.down.sql` | [[custom-field-rules]], [[data-custom-fields]] |
| `backend/internal/database/migrations/000083_custom_field_staff_only.up.sql` | [[custom-field-rules]], [[data-custom-fields]] |
| `backend/internal/database/migrations/000084_custom_field_locked.down.sql` | [[custom-field-rules]] |
| `backend/internal/database/migrations/000084_custom_field_locked.up.sql` | [[custom-field-rules]], [[data-custom-fields]] |
| `backend/internal/database/migrations/000085_custom_field_required_to_resolve.down.sql` | [[custom-field-rules]] |
| `backend/internal/database/migrations/000085_custom_field_required_to_resolve.up.sql` | [[custom-field-rules]], [[data-custom-fields]] |
| `backend/internal/database/migrations/000087_idempotency_keys.down.sql` | [[idempotency-key]] |
| `backend/internal/database/migrations/000087_idempotency_keys.up.sql` | [[data-tickets]], [[erd-overview]], [[idempotency-key]], [[schema-conventions]] |
| `backend/internal/database/migrations/000088_webhook_message_layouts.up.sql` | [[data-notifications]], [[schema-conventions]], [[webhook-message-layouts]] |
| `backend/internal/database/migrations/000089_admin_domain_exemption.up.sql` | [[allowed-email-domains]], [[data-identity-and-sessions]], [[schema-conventions]] |
| `backend/internal/database/migrations/000090_email_lower_case.down.sql` | [[email-case]] |
| `backend/internal/database/migrations/000090_email_lower_case.up.sql` | [[data-audit]], [[data-identity-and-sessions]], [[email-case]], [[schema-conventions]] |
| `backend/internal/database/outboxstore/**` | [[notifications-and-email]] |
| `backend/internal/database/outboxstore/outboxstore.go` | [[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]], [[data-notifications]], [[events-and-outbox]], [[transactions-and-atomic]] |
| `backend/internal/database/passwordresetstore/**` | [[pkg-passwordreset]] |
| `backend/internal/database/passwordresetstore/passwordresetstore.go` | [[data-identity-and-sessions]], [[local-auth-and-passwords]], [[transactions-and-atomic]] |
| `backend/internal/database/ratelimitstore/**` | [[adr-0011-rate-limits-in-database]], [[data-instance-and-misc]], [[rate-limits]] |
| `backend/internal/database/registrationstore/registrationstore.go` | [[data-identity-and-sessions]], [[self-service-signup]] |
| `backend/internal/database/replyindex/**` | [[pkg-database-stores]] |
| `backend/internal/database/replyindex/replyindex.go` | [[adr-0022-replies-append-only]], [[backend-integration-tests]], [[background-jobs]], [[cli-subcommands]], [[data-tickets]], [[layering-and-dependencies]], [[migration-history]], [[runtime-and-processes]], [[search-and-indexes]], [[ticket-search]], [[transactions-and-atomic]] |
| `backend/internal/database/reputationstore/**` | [[attachment-reputation]] |
| `backend/internal/database/reputationstore/reputationstore.go` | [[data-attachments]] |
| `backend/internal/database/secretstore.go` | [[data-instance-and-misc]], [[pkg-database]], [[secrets-and-crypto]] |
| `backend/internal/database/service_account_migration_down_test.go` | [[schema-changes]], [[upgrade-and-rollback]] |
| `backend/internal/database/sessionstore/**` | [[sessions-and-jwt]] |
| `backend/internal/database/sessionstore/sessionstore.go` | [[adr-0006-sessions-are-server-rows]], [[adr-0007-security-epoch]], [[authn-overview]], [[data-identity-and-sessions]], [[saml]], [[secrets-and-crypto]], [[transactions-and-atomic]] |
| `backend/internal/database/setupstore/**` | [[local-auth-and-passwords]], [[setup-and-first-run]] |
| `backend/internal/database/setupstore/setupstore.go` | [[copy-recipients]], [[post-upgrade-wizard]], [[settings-keys]], [[transactions-and-atomic]] |
| `backend/internal/database/siteiconstore/**` | [[branding-and-site-icon]], [[data-instance-and-misc]] |
| `backend/internal/database/siteiconstore/siteiconstore.go` | [[transactions-and-atomic]] |
| `backend/internal/database/slastore/**` | [[data-sla]], [[sla-tracking]] |
| `backend/internal/database/tagstore/tagstore.go` | [[data-tickets]], [[tags]] |
| `backend/internal/database/ticketstore/cc_convert.go` | [[copy-recipients]], [[data-tickets]] |
| `backend/internal/database/ticketstore/ccs.go` | [[copy-recipients]], [[data-tickets]], [[viewer-layer]] |
| `backend/internal/database/ticketstore/followers.go` | [[data-tickets]], [[followers-and-activity]] |
| `backend/internal/database/ticketstore/idempotency.go` | [[data-tickets]], [[idempotency-key]] |
| `backend/internal/database/ticketstore/kpi.go` | [[kpi-reports]] |
| `backend/internal/database/ticketstore/sla_rematch.go` | [[data-sla]], [[sla-tracking]] |
| `backend/internal/database/ticketstore/ticketstore.go` | [[adr-0022-replies-append-only]], [[copy-reach]], [[dashboard]], [[data-attachments]], [[data-tickets]], [[follow-ups-and-linked-tickets]], [[groups-and-scope]], [[kpi-reports]], [[requester-view-and-visibility]], [[search-and-indexes]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]] |
| `backend/internal/database/tx.go` | [[kpi-reports]], [[layering-and-dependencies]], [[pkg-database]], [[schema-conventions]], [[transactions-and-atomic]] |
| `backend/internal/database/txrunner/**` | [[pkg-database-stores]], [[request-lifecycle]] |
| `backend/internal/database/txrunner/txrunner.go` | [[adr-0003-atomic-takes-audit-store]], [[adr-0024-one-event-transactional-outbox]], [[adr-0025-consumer-is-a-channel-row]], [[data-notifications]], [[events-and-outbox]], [[layering-and-dependencies]], [[notifications-and-email]], [[runtime-and-processes]], [[ticket-lifecycle]], [[transactions-and-atomic]] |
| `backend/internal/database/userstore/factor_change.go` | [[accepted-risks]], [[credential-lifecycle]], [[mfa-totp]], [[passkey-required-roles]], [[passkeys]], [[sessions-and-jwt]], [[transactions-and-atomic]] |
| `backend/internal/database/userstore/totp_seal.go` | [[mfa-totp]], [[secrets-and-crypto]] |
| `backend/internal/database/userstore/userstore.go` | [[adr-0005-account-audit-best-effort]], [[adr-0009-credentials-follow-owner]], [[adr-0029-last-admin-credential-guard]], [[allowed-email-domains]], [[api-keys]], [[appearance-dark-mode]], [[copy-recipients]], [[credential-lifecycle]], [[data-credentials]], [[data-identity-and-sessions]], [[email-case]], [[mfa-totp]], [[saml-admin-relink]], [[saml]], [[sso-shared-signin]], [[transactions-and-atomic]], [[users-and-user-management]] |
| `backend/internal/database/webauthnstore/**` | [[passkeys]] |
| `backend/internal/database/webauthnstore/webauthnstore.go` | [[data-identity-and-sessions]], [[transactions-and-atomic]] |
| `backend/internal/dbgen/**` | [[pkg-dbgen]], [[schema-changes]] |
| `backend/internal/dbgen/db.go` | [[schema-conventions]] |
| `backend/internal/domain/admin/**` | [[pkg-admin]] |
| `backend/internal/domain/admin/service.go` | [[adr-0014-fail-closed-defaults]], [[adr-0026-audit-access-retention-provenance]], [[allowed-email-domains]], [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[copy-reach]], [[copy-recipients]], [[credential-lifecycle]], [[data-instance-and-misc]], [[groups-and-scope]], [[layering-and-dependencies]], [[mcp-server]], [[passkey-required-roles]], [[saml]], [[secrets-and-crypto]], [[self-service-signup]], [[settings-keys]], [[settings]], [[sso-mfa-profiles]], [[threat-model]], [[ticket-model-and-statuses]], [[viewer-layer]] |
| `backend/internal/domain/admin/settings.go` | [[adr-0019-settings-one-table]], [[adr-0026-audit-access-retention-provenance]], [[adr-0027-outbound-address-checks]], [[allowed-email-domains]], [[api-keys]], [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[copy-recipients]], [[data-instance-and-misc]], [[oidc]], [[passkey-required-roles]], [[secrets-and-crypto]], [[settings-keys]], [[settings-shell-and-drafts]], [[settings]], [[sso-mfa-profiles]], [[update-check]] |
| `backend/internal/domain/attachment/**` | [[attachment-upload-and-storage]], [[pkg-attachment]] |
| `backend/internal/domain/attachment/detect.go` | [[data-attachments]] |
| `backend/internal/domain/attachment/hash.go` | [[data-attachments]] |
| `backend/internal/domain/attachment/quarantine.go` | [[attachment-scanning]] |
| `backend/internal/domain/attachment/scanpolicy.go` | [[attachment-scanning]], [[pkg-antivirus]] |
| `backend/internal/domain/attempt/**` | [[pkg-attempt]] |
| `backend/internal/domain/attempt/attempt.go` | [[layering-and-dependencies]] |
| `backend/internal/domain/audit/**` | [[audit]], [[pkg-audit]] |
| `backend/internal/domain/audit/audit.go` | [[adr-0003-atomic-takes-audit-store]], [[adr-0026-audit-access-retention-provenance]], [[cli-subcommands]], [[copy-recipients]], [[data-audit]], [[email-case]], [[pkg-cmd-server]], [[runtime-and-processes]], [[secrets-and-crypto]] |
| `backend/internal/domain/audit/provenance.go` | [[adr-0026-audit-access-retention-provenance]], [[data-audit]] |
| `backend/internal/domain/audit/search.go` | [[cli-subcommands]] |
| `backend/internal/domain/auth/**` | [[pkg-auth]] |
| `backend/internal/domain/auth/apikey.go` | [[adr-0008-secrets-stored-as-hashes]], [[api-keys]], [[credential-lifecycle]], [[data-credentials]], [[data-identity-and-sessions]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[self-service-signup]] |
| `backend/internal/domain/auth/idpfetch.go` | [[accepted-risks]], [[adr-0027-outbound-address-checks]], [[idp-outbound-fetch]], [[oidc]], [[saml]], [[sso-shared-signin]], [[ssrf-and-outbound]] |
| `backend/internal/domain/auth/jwtsecret.go` | [[accepted-risks]], [[adr-0012-jwt-key-stored-unencrypted]], [[configuration-loading]], [[data-instance-and-misc]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/domain/auth/oauth.go` | [[data-credentials]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/domain/auth/oidc.go` | [[adr-0027-outbound-address-checks]], [[idp-outbound-fetch]], [[layering-and-dependencies]], [[oidc]], [[secrets-and-crypto]], [[sso-mfa-profiles]], [[ssrf-and-outbound]] |
| `backend/internal/domain/auth/oidc_mfa_profile.go` | [[authn-overview]], [[oidc]], [[settings-keys]], [[sso-mfa-profiles]] |
| `backend/internal/domain/auth/saml.go` | [[adr-0027-outbound-address-checks]], [[idp-outbound-fetch]], [[layering-and-dependencies]], [[login-error-codes]], [[saml]], [[secrets-and-crypto]], [[sso-mfa-profiles]], [[sso-shared-signin]], [[ssrf-and-outbound]] |
| `backend/internal/domain/auth/saml_authncontext.go` | [[authn-overview]], [[saml]], [[sso-mfa-profiles]] |
| `backend/internal/domain/auth/saml_authninstant.go` | [[saml]] |
| `backend/internal/domain/auth/saml_metadata.go` | [[saml]] |
| `backend/internal/domain/auth/saml_reauth.go` | [[saml]] |
| `backend/internal/domain/auth/saml_spcert.go` | [[saml]], [[secrets-and-crypto]] |
| `backend/internal/domain/auth/scope.go` | [[adr-0009-credentials-follow-owner]], [[adr-0026-audit-access-retention-provenance]], [[api-keys]], [[auth-methods-and-scopes]], [[credential-lifecycle]], [[personas-and-roles]] |
| `backend/internal/domain/auth/secondstep.go` | [[mfa-totp]], [[passkey-required-roles]], [[sso-mfa-profiles]] |
| `backend/internal/domain/auth/session.go` | [[adr-0006-sessions-are-server-rows]], [[adr-0010-fresh-proof-for-credentials]], [[authn-overview]], [[data-identity-and-sessions]], [[fresh-proof-reauth]], [[mfa-totp]], [[passkey-required-roles]], [[saml-admin-relink]], [[sessions-and-jwt]], [[sso-mfa-profiles]], [[sso-shared-signin]] |
| `backend/internal/domain/auth/sessionkeys.go` | [[configuration-loading]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/domain/auth/ssofactor.go` | [[authn-overview]], [[oidc]], [[saml]], [[sso-mfa-profiles]] |
| `backend/internal/domain/cannedresponse/**` | [[canned-responses]], [[data-instance-and-misc]], [[pkg-cannedresponse]] |
| `backend/internal/domain/capability/**` | [[adr-0015-capability-table]], [[capability-table]], [[pkg-capability]] |
| `backend/internal/domain/capability/capability.go` | [[adr-0014-fail-closed-defaults]], [[copy-recipients]], [[parity-harness]], [[personas-and-roles]], [[threat-model]], [[viewer-layer]] |
| `backend/internal/domain/capability/caps.go` | [[copy-recipients]], [[follow-ups-and-linked-tickets]], [[parity-harness]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]] |
| `backend/internal/domain/capability/captest/exceptions.go` | [[copy-recipients]], [[parity-harness]] |
| `backend/internal/domain/capability/captest/gates.go` | [[copy-recipients]], [[parity-harness]] |
| `backend/internal/domain/capability/captest/routes.go` | [[copy-reach]], [[copy-recipients]], [[parity-harness]], [[route-map]] |
| `backend/internal/domain/capability/captest/twins.go` | [[mcp-server]], [[mcp-tools]], [[parity-harness]] |
| `backend/internal/domain/capability/table.go` | [[copy-recipients]], [[mcp-server]], [[mcp-tools]], [[parity-harness]], [[ticket-submission-by-role]] |
| `backend/internal/domain/capability/tools.go` | [[adr-0020-mcp-mirrors-the-person]], [[auth-methods-and-scopes]], [[follow-ups-and-linked-tickets]], [[mcp-server]], [[mcp-tools]], [[parity-harness]], [[product-and-scope]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/catalogue/**` | [[cti-classification]], [[pkg-catalogue]] |
| `backend/internal/domain/catalogue/catalogue.go` | [[threat-model]], [[viewer-layer]] |
| `backend/internal/domain/category/**` | [[cti-classification]], [[pkg-category]] |
| `backend/internal/domain/category/audit.go` | [[audit]], [[data-audit]], [[data-catalogue-and-groups]] |
| `backend/internal/domain/category/service.go` | [[data-catalogue-and-groups]] |
| `backend/internal/domain/connection/**` | [[data-mcp-connections]], [[mcp-connections]], [[pkg-connection]] |
| `backend/internal/domain/connection/allowlist.go` | [[adr-0014-fail-closed-defaults]], [[adr-0021-mcp-connections-oauth-pkce]] |
| `backend/internal/domain/connection/grants.go` | [[credential-lifecycle]] |
| `backend/internal/domain/connection/rules.go` | [[adr-0008-secrets-stored-as-hashes]], [[adr-0021-mcp-connections-oauth-pkce]], [[auth-methods-and-scopes]], [[oauth-and-well-known]], [[secrets-and-crypto]] |
| `backend/internal/domain/connection/service.go` | [[adr-0008-secrets-stored-as-hashes]], [[adr-0021-mcp-connections-oauth-pkce]], [[oauth-and-well-known]] |
| `backend/internal/domain/connection/tokens.go` | [[adr-0008-secrets-stored-as-hashes]], [[oauth-and-well-known]] |
| `backend/internal/domain/customfield/**` | [[custom-fields]], [[pkg-customfield]] |
| `backend/internal/domain/customfield/audit.go` | [[custom-field-rules]], [[data-custom-fields]] |
| `backend/internal/domain/customfield/customfield.go` | [[custom-field-rules]], [[data-custom-fields]] |
| `backend/internal/domain/customfield/number.go` | [[data-custom-fields]] |
| `backend/internal/domain/customfield/service.go` | [[custom-field-rules]], [[data-custom-fields]], [[ticket-lifecycle]], [[ticket-submission-by-role]] |
| `backend/internal/domain/customfield/store.go` | [[data-custom-fields]] |
| `backend/internal/domain/customfield/viewer_rules.go` | [[custom-field-rules]], [[data-custom-fields]], [[requester-view-and-visibility]], [[threat-model]], [[ticket-submission-by-role]] |
| `backend/internal/domain/dashboard/**` | [[dashboard]], [[pkg-dashboard]] |
| `backend/internal/domain/emailtemplate/**` | [[email-templates]], [[pkg-emailtemplate]] |
| `backend/internal/domain/emailtemplate/emailtemplate.go` | [[data-notifications]] |
| `backend/internal/domain/group/**` | [[cti-linked-groups]], [[groups-and-scope]], [[pkg-group]] |
| `backend/internal/domain/group/audit.go` | [[audit]], [[data-audit]], [[data-catalogue-and-groups]] |
| `backend/internal/domain/group/service.go` | [[data-catalogue-and-groups]] |
| `backend/internal/domain/layering_test.go` | [[layering-and-dependencies]], [[pkg-attempt]] |
| `backend/internal/domain/notification/**` | [[events-and-outbox]], [[notifications-and-email]], [[pkg-notification]] |
| `backend/internal/domain/notification/changes.go` | [[adr-0024-one-event-transactional-outbox]], [[webhook-payloads]] |
| `backend/internal/domain/notification/channels.go` | [[adr-0025-consumer-is-a-channel-row]], [[data-notifications]], [[webhook-payloads]], [[webhooks]] |
| `backend/internal/domain/notification/codec.go` | [[data-notifications]], [[webhooks]] |
| `backend/internal/domain/notification/message_layout.go` | [[data-notifications]], [[text-formatting]], [[webhook-message-layouts]], [[webhook-payloads]], [[webhooks]] |
| `backend/internal/domain/notification/notification.go` | [[adr-0024-one-event-transactional-outbox]], [[copy-recipients]], [[webhook-payloads]] |
| `backend/internal/domain/notification/staff.go` | [[followers-and-activity]] |
| `backend/internal/domain/notification/webhook_filter.go` | [[webhooks]] |
| `backend/internal/domain/passwordreset/**` | [[local-auth-and-passwords]], [[pkg-passwordreset]] |
| `backend/internal/domain/passwordreset/service.go` | [[adr-0005-account-audit-best-effort]], [[adr-0008-secrets-stored-as-hashes]], [[data-identity-and-sessions]], [[email-case]], [[layering-and-dependencies]], [[notifications-and-email]], [[transactions-and-atomic]] |
| `backend/internal/domain/plugin/**` | [[data-instance-and-misc]], [[pkg-plugin]], [[plugins-stub]], [[product-and-scope]] |
| `backend/internal/domain/registration/**` | [[pkg-registration]], [[self-service-signup]] |
| `backend/internal/domain/registration/service.go` | [[adr-0008-secrets-stored-as-hashes]], [[data-identity-and-sessions]], [[email-case]] |
| `backend/internal/domain/report/**` | [[kpi-reports]], [[pkg-report]] |
| `backend/internal/domain/siteicon/**` | [[branding-and-site-icon]], [[data-instance-and-misc]], [[pkg-siteicon]] |
| `backend/internal/domain/sla/**` | [[data-sla]], [[pkg-sla]], [[sla-tracking]] |
| `backend/internal/domain/sla/sweep.go` | [[background-jobs]] |
| `backend/internal/domain/tag/**` | [[pkg-tag]] |
| `backend/internal/domain/tag/service.go` | [[data-tickets]], [[tags]] |
| `backend/internal/domain/tag/store.go` | [[tags]] |
| `backend/internal/domain/tag/tag.go` | [[tags]] |
| `backend/internal/domain/ticket/**` | [[pkg-ticket]] |
| `backend/internal/domain/ticket/actor.go` | [[copy-recipients]], [[data-tickets]], [[self-service-signup]], [[threat-model]], [[ticket-lifecycle]], [[viewer-layer]] |
| `backend/internal/domain/ticket/assignment.go` | [[cti-linked-groups]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/attachments.go` | [[adr-0023-closed-is-terminal]], [[attachment-download-only]], [[attachment-upload-and-storage]], [[data-attachments]], [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/cc.go` | [[copy-recipients]], [[data-tickets]], [[email-case]], [[requester-view-and-visibility]], [[viewer-layer]] |
| `backend/internal/domain/ticket/cc_convert.go` | [[copy-recipients]], [[data-audit]], [[data-tickets]], [[email-case]] |
| `backend/internal/domain/ticket/cc_link.go` | [[copy-recipients]] |
| `backend/internal/domain/ticket/cc_mail.go` | [[copy-reach]], [[copy-recipients]] |
| `backend/internal/domain/ticket/cc_service.go` | [[copy-recipients]], [[data-audit]], [[data-tickets]], [[follow-ups-and-linked-tickets]], [[layering-and-dependencies]], [[rate-limits]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/create.go` | [[copy-recipients]], [[cti-classification]], [[cti-linked-groups]], [[data-tickets]], [[email-case]], [[follow-ups-and-linked-tickets]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/create_rules.go` | [[adr-0013-viewer-layer]], [[copy-recipients]], [[cti-classification]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]], [[viewer-layer]] |
| `backend/internal/domain/ticket/events.go` | [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/filter.go` | [[copy-reach]], [[copy-recipients]], [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]], [[ticket-search]] |
| `backend/internal/domain/ticket/followers.go` | [[data-tickets]], [[followers-and-activity]] |
| `backend/internal/domain/ticket/followers_test.go` | [[followers-and-activity]] |
| `backend/internal/domain/ticket/guesttoken.go` | [[adr-0008-secrets-stored-as-hashes]], [[copy-recipients]], [[data-instance-and-misc]], [[email-case]], [[guest-access]], [[notifications-and-email]], [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/idempotency.go` | [[accepted-risks]], [[api-conventions]], [[data-tickets]], [[idempotency-key]], [[mcp-server]], [[notifications-and-email]], [[threat-model]], [[ticket-lifecycle]], [[ticket-submission-by-role]], [[viewer-layer]] |
| `backend/internal/domain/ticket/links.go` | [[data-tickets]], [[follow-ups-and-linked-tickets]], [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/list_result.go` | [[ticket-list-views-and-filters]], [[ticket-search]] |
| `backend/internal/domain/ticket/reply.go` | [[adr-0023-closed-is-terminal]], [[copy-recipients]], [[data-tickets]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/reply_match.go` | [[ticket-search]] |
| `backend/internal/domain/ticket/reply_rules.go` | [[adr-0013-viewer-layer]], [[copy-recipients]], [[ticket-model-and-statuses]], [[viewer-layer]] |
| `backend/internal/domain/ticket/requester_view.go` | [[attachment-upload-and-storage]], [[copy-recipients]], [[follow-ups-and-linked-tickets]], [[personas-and-roles]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-submission-by-role]], [[viewer-layer]] |
| `backend/internal/domain/ticket/scope.go` | [[groups-and-scope]], [[requester-view-and-visibility]], [[ticket-list-views-and-filters]] |
| `backend/internal/domain/ticket/service.go` | [[adr-0002-close-skips-transition-check]], [[adr-0023-closed-is-terminal]], [[attachment-download-only]], [[attachment-upload-and-storage]], [[copy-recipients]], [[cti-classification]], [[cti-linked-groups]], [[custom-field-rules]], [[data-attachments]], [[data-tickets]], [[email-case]], [[follow-ups-and-linked-tickets]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/sla_rematch.go` | [[sla-tracking]], [[ticket-lifecycle]] |
| `backend/internal/domain/ticket/status.go` | [[adr-0002-close-skips-transition-check]], [[adr-0023-closed-is-terminal]], [[custom-field-rules]], [[data-tickets]], [[ticket-lifecycle]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/statuses.go` | [[data-tickets]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/statuses_with_counts.go` | [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/store.go` | [[adr-0003-atomic-takes-audit-store]], [[adr-0022-replies-append-only]], [[adr-0024-one-event-transactional-outbox]], [[events-and-outbox]], [[layering-and-dependencies]], [[ticket-lifecycle]], [[transactions-and-atomic]] |
| `backend/internal/domain/ticket/ticket.go` | [[adr-0002-close-skips-transition-check]], [[adr-0023-closed-is-terminal]], [[attachment-reputation]], [[attachment-upload-and-storage]], [[custom-field-rules]], [[data-attachments]], [[data-tickets]], [[follow-ups-and-linked-tickets]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-model-and-statuses]] |
| `backend/internal/domain/ticket/update.go` | [[adr-0002-close-skips-transition-check]], [[cti-classification]], [[custom-field-rules]], [[data-tickets]], [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[ticket-submission-by-role]] |
| `backend/internal/domain/ticket/visibility.go` | [[adr-0013-viewer-layer]], [[attachment-upload-and-storage]], [[copy-reach]], [[copy-recipients]], [[data-tickets]], [[groups-and-scope]], [[personas-and-roles]], [[requester-view-and-visibility]], [[threat-model]], [[ticket-list-views-and-filters]], [[viewer-layer]] |
| `backend/internal/domain/user/**` | [[pkg-user]] |
| `backend/internal/domain/user/connection_reasons.go` | [[credential-lifecycle]], [[passkeys]], [[users-and-user-management]] |
| `backend/internal/domain/user/federation.go` | [[accepted-risks]], [[allowed-email-domains]], [[authn-overview]], [[data-audit]], [[data-identity-and-sessions]], [[email-case]], [[idp-lockout-guard]], [[oidc]], [[saml-admin-relink]], [[saml]], [[sso-shared-signin]], [[users-and-user-management]] |
| `backend/internal/domain/user/service.go` | [[adr-0005-account-audit-best-effort]], [[adr-0009-credentials-follow-owner]], [[adr-0029-last-admin-credential-guard]], [[allowed-email-domains]], [[appearance-dark-mode]], [[credential-lifecycle]], [[email-case]], [[idp-lockout-guard]], [[layering-and-dependencies]], [[local-auth-and-passwords]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[oidc]], [[passkeys]], [[saml-admin-relink]], [[saml]], [[secrets-and-crypto]], [[sso-shared-signin]], [[ticket-submission-by-role]], [[transactions-and-atomic]], [[users-and-user-management]] |
| `backend/internal/domain/user/sso_guard.go` | [[adr-0029-last-admin-credential-guard]], [[allowed-email-domains]], [[idp-lockout-guard]] |
| `backend/internal/domain/user/totp.go` | [[mfa-totp]], [[secrets-and-crypto]] |
| `backend/internal/domain/user/user.go` | [[adr-0007-security-epoch]], [[allowed-email-domains]], [[appearance-dark-mode]], [[email-case]], [[local-auth-and-passwords]], [[notifications-and-email]], [[oauth-clients-and-service-users]], [[personas-and-roles]], [[ticket-submission-by-role]], [[users-and-user-management]] |
| `backend/internal/domain/viewer/**` | [[groups-and-scope]], [[pkg-viewer]] |
| `backend/internal/domain/viewer/viewer.go` | [[adr-0013-viewer-layer]], [[adr-0014-fail-closed-defaults]], [[attachment-upload-and-storage]], [[copy-reach]], [[copy-recipients]], [[personas-and-roles]], [[requester-view-and-visibility]], [[threat-model]], [[viewer-layer]] |
| `backend/internal/domain/webauthn/**` | [[passkeys]], [[pkg-webauthn]] |
| `backend/internal/domain/webauthn/service.go` | [[layering-and-dependencies]] |
| `backend/internal/mcp/**` | [[pkg-mcp]] |
| `backend/internal/mcp/classification.go` | [[mcp-server]] |
| `backend/internal/mcp/envelope.go` | [[capability-table]], [[mcp-server]], [[mcp-tools]], [[viewer-layer]] |
| `backend/internal/mcp/server.go` | [[adr-0013-viewer-layer]], [[adr-0020-mcp-mirrors-the-person]], [[error-codes]], [[errors-and-envelope]], [[idempotency-key]], [[layering-and-dependencies]], [[mcp-server]], [[mcp-tools]], [[request-lifecycle]], [[route-map]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-search]], [[ticket-submission-by-role]], [[transactions-and-atomic]], [[viewer-layer]] |
| `backend/internal/mcp/untrusted.go` | [[adr-0020-mcp-mirrors-the-person]], [[mcp-server]], [[threat-model]], [[xss-and-content]] |
| `backend/internal/middleware/**` | [[pkg-middleware]], [[request-lifecycle]] |
| `backend/internal/middleware/*.go` | [[error-codes]] |
| `backend/internal/middleware/actorlimit.go` | [[adr-0011-rate-limits-in-database]], [[api-keys]], [[errors-and-envelope]], [[mcp-server]], [[rate-limits]], [[threat-model]] |
| `backend/internal/middleware/auth.go` | [[accepted-risks]], [[adr-0006-sessions-are-server-rows]], [[adr-0009-credentials-follow-owner]], [[adr-0017-route-policy-table]], [[api-keys]], [[auth-methods-and-scopes]], [[authn-overview]], [[credential-lifecycle]], [[data-credentials]], [[errors-and-envelope]], [[mcp-server]], [[oauth-clients-and-service-users]], [[passkey-required-roles]], [[personas-and-roles]], [[request-policy]], [[secrets-and-crypto]], [[sessions-and-jwt]], [[threat-model]], [[viewer-layer]] |
| `backend/internal/middleware/cleanup_gate.go` | [[authn-overview]], [[copy-recipients]], [[errors-and-envelope]], [[rate-limits]], [[sessions-and-jwt]], [[threat-model]] |
| `backend/internal/middleware/connection.go` | [[adr-0021-mcp-connections-oauth-pkce]], [[auth-methods-and-scopes]], [[authn-overview]], [[data-mcp-connections]], [[errors-and-envelope]], [[mcp-connections]], [[personas-and-roles]], [[viewer-layer]] |
| `backend/internal/middleware/credential.go` | [[personas-and-roles]], [[viewer-layer]] |
| `backend/internal/middleware/guestauth.go` | [[auth-methods-and-scopes]], [[authn-overview]], [[errors-and-envelope]], [[guest-access]], [[personas-and-roles]], [[viewer-layer]] |
| `backend/internal/middleware/provenance.go` | [[audit]], [[threat-model]] |
| `backend/internal/middleware/ratelimit.go` | [[adr-0011-rate-limits-in-database]], [[env-vars]], [[rate-limits]], [[threat-model]] |
| `backend/internal/middleware/reauth.go` | [[adr-0010-fresh-proof-for-credentials]], [[authn-overview]], [[errors-and-envelope]], [[fresh-proof-reauth]], [[settings]], [[threat-model]] |
| `backend/internal/middleware/viewer.go` | [[adr-0013-viewer-layer]], [[adr-0014-fail-closed-defaults]], [[errors-and-envelope]], [[groups-and-scope]], [[personas-and-roles]], [[threat-model]], [[viewer-layer]] |
| `backend/internal/ratelimit/**` | [[local-auth-and-passwords]], [[pkg-ratelimit]], [[rate-limits]] |
| `backend/internal/ratelimit/ratelimit.go` | [[adr-0011-rate-limits-in-database]], [[data-instance-and-misc]] |
| `backend/internal/ratelimit/tarpit.go` | [[adr-0011-rate-limits-in-database]] |
| `backend/internal/reputation/**` | [[attachment-reputation]], [[pkg-reputation]], [[system-context]] |
| `backend/internal/reputation/circl.go` | [[adr-0030-circl-known-malicious-unread]] |
| `backend/internal/reputation/client.go` | [[adr-0030-circl-known-malicious-unread]], [[ssrf-and-outbound]] |
| `backend/internal/reputation/reputation.go` | [[adr-0030-circl-known-malicious-unread]] |
| `backend/internal/reputation/service.go` | [[adr-0030-circl-known-malicious-unread]], [[data-attachments]] |
| `backend/internal/reputation/worst.go` | [[adr-0030-circl-known-malicious-unread]] |
| `backend/internal/safehttp/**` | [[pkg-safehttp]], [[ssrf-and-outbound]] |
| `backend/internal/safehttp/safehttp.go` | [[accepted-risks]], [[adr-0027-outbound-address-checks]], [[system-context]], [[threat-model]], [[webhooks]] |
| `backend/internal/server/*.go` | [[pkg-server]] |
| `backend/internal/server/attachment_storage.go` | [[attachment-upload-and-storage]] |
| `backend/internal/server/audit_names.go` | [[audit]], [[followers-and-activity]], [[groups-and-scope]] |
| `backend/internal/server/cc_mail.go` | [[copy-reach]], [[copy-recipients]], [[notifications-and-email]], [[rate-limits]] |
| `backend/internal/server/cleanup_gate.go` | [[accepted-risks]], [[authn-overview]], [[copy-recipients]], [[request-lifecycle]], [[sessions-and-jwt]], [[threat-model]] |
| `backend/internal/server/connections.go` | [[error-codes]], [[errors-and-envelope]], [[mcp-connections]], [[oauth-and-well-known]], [[rate-limits]], [[setup-and-first-run]] |
| `backend/internal/server/credentials_audit.go` | [[audit]], [[data-credentials]], [[data-notifications]], [[oauth-clients-and-service-users]], [[webhook-message-layouts]], [[webhooks]] |
| `backend/internal/server/doors.go` | [[adr-0013-viewer-layer]], [[api-conventions]], [[copy-reach]], [[copy-recipients]], [[cti-classification]], [[cti-linked-groups]], [[errors-and-envelope]], [[follow-ups-and-linked-tickets]], [[groups-and-scope]], [[idempotency-key]], [[mcp-server]], [[rate-limits]], [[requester-view-and-visibility]], [[threat-model]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-submission-by-role]], [[viewer-layer]] |
| `backend/internal/server/error_shape_test.go` | [[route-map]] |
| `backend/internal/server/handler_*.go` | [[error-codes]] |
| `backend/internal/server/handler_admin_audit.go` | [[api-conventions]], [[audit]], [[requester-view-and-visibility]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_connections.go` | [[api-conventions]], [[mcp-connections]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_credentials.go` | [[adr-0005-account-audit-best-effort]], [[adr-0008-secrets-stored-as-hashes]], [[adr-0010-fresh-proof-for-credentials]], [[adr-0017-route-policy-table]], [[adr-0027-outbound-address-checks]], [[api-keys]], [[auth-methods-and-scopes]], [[credential-lifecycle]], [[data-credentials]], [[data-notifications]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[transactions-and-atomic]], [[webhook-message-layouts]], [[webhooks]] |
| `backend/internal/server/handler_admin_cti.go` | [[cti-classification]] |
| `backend/internal/server/handler_admin_domain_exemption.go` | [[adr-0029-last-admin-credential-guard]], [[allowed-email-domains]], [[idp-lockout-guard]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_email_templates.go` | [[email-templates]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_admin_groups.go` | [[appearance-dark-mode]], [[cti-linked-groups]], [[groups-and-scope]] |
| `backend/internal/server/handler_admin_groups_catchall.go` | [[cti-linked-groups]], [[groups-and-scope]] |
| `backend/internal/server/handler_admin_passkeys.go` | [[passkeys]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_plugins.go` | [[plugins-stub]], [[product-and-scope]] |
| `backend/internal/server/handler_admin_settings.go` | [[adr-0010-fresh-proof-for-credentials]], [[adr-0019-settings-one-table]], [[allowed-email-domains]], [[attachment-reputation]], [[attachment-scanning]], [[copy-recipients]], [[cti-linked-groups]], [[groups-and-scope]], [[idp-lockout-guard]], [[passkey-required-roles]], [[settings-keys]], [[settings-shell-and-drafts]], [[settings]], [[sso-mfa-profiles]], [[ticket-model-and-statuses]], [[update-check]] |
| `backend/internal/server/handler_admin_settings_connections.go` | [[mcp-connections]], [[settings-keys]] |
| `backend/internal/server/handler_admin_sso.go` | [[allowed-email-domains]], [[idp-lockout-guard]], [[idp-outbound-fetch]], [[oidc]], [[saml]], [[sso-shared-signin]] |
| `backend/internal/server/handler_admin_sso_binding.go` | [[adr-0029-last-admin-credential-guard]], [[sso-shared-signin]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_sso_guard.go` | [[accepted-risks]], [[adr-0027-outbound-address-checks]], [[adr-0029-last-admin-credential-guard]], [[allowed-email-domains]], [[idp-lockout-guard]], [[idp-outbound-fetch]], [[oidc]], [[saml]], [[settings-keys]], [[ssrf-and-outbound]] |
| `backend/internal/server/handler_admin_statuses.go` | [[ticket-model-and-statuses]] |
| `backend/internal/server/handler_admin_users.go` | [[adr-0029-last-admin-credential-guard]], [[allowed-email-domains]], [[api-conventions]], [[appearance-dark-mode]], [[email-case]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[ticket-submission-by-role]], [[users-and-user-management]] |
| `backend/internal/server/handler_admin_webhook_history.go` | [[webhooks]] |
| `backend/internal/server/handler_admin_webhooks.go` | [[adr-0008-secrets-stored-as-hashes]], [[adr-0010-fresh-proof-for-credentials]], [[adr-0027-outbound-address-checks]], [[api-keys]], [[data-notifications]], [[secrets-and-crypto]], [[webhook-message-layouts]], [[webhooks]] |
| `backend/internal/server/handler_attachments.go` | [[accepted-risks]], [[adr-0004-attachments-download-only]], [[adr-0030-circl-known-malicious-unread]], [[attachment-download-only]], [[attachment-reputation]], [[attachment-scanning]], [[attachment-upload-and-storage]], [[copy-recipients]], [[data-attachments]], [[threat-model]], [[transactions-and-atomic]], [[xss-and-content]] |
| `backend/internal/server/handler_auth.go` | [[adr-0006-sessions-are-server-rows]], [[email-case]], [[idp-outbound-fetch]], [[local-auth-and-passwords]], [[login-error-codes]], [[mfa-totp]], [[passkey-required-roles]], [[rate-limits]], [[saml-admin-relink]], [[saml]], [[sessions-and-jwt]], [[sso-mfa-profiles]], [[sso-shared-signin]] |
| `backend/internal/server/handler_cannedresponses.go` | [[canned-responses]] |
| `backend/internal/server/handler_ccs.go` | [[copy-reach]], [[copy-recipients]], [[errors-and-envelope]], [[layering-and-dependencies]], [[ticket-submission-by-role]] |
| `backend/internal/server/handler_closed_mcp_test.go` | [[adr-0023-closed-is-terminal]] |
| `backend/internal/server/handler_closed_readonly_test.go` | [[adr-0023-closed-is-terminal]] |
| `backend/internal/server/handler_connect.go` | [[mcp-connections]] |
| `backend/internal/server/handler_custom_fields.go` | [[custom-field-rules]], [[custom-fields]] |
| `backend/internal/server/handler_dashboard.go` | [[dashboard]], [[viewer-layer]] |
| `backend/internal/server/handler_followers.go` | [[followers-and-activity]] |
| `backend/internal/server/handler_guest.go` | [[attachment-upload-and-storage]], [[copy-recipients]], [[cti-classification]], [[cti-linked-groups]], [[email-case]], [[follow-ups-and-linked-tickets]], [[guest-access]], [[rate-limits]], [[requester-view-and-visibility]], [[text-formatting]], [[ticket-lifecycle]], [[ticket-submission-by-role]] |
| `backend/internal/server/handler_guest_position.go` | [[attachment-upload-and-storage]], [[copy-reach]], [[copy-recipients]], [[guest-access]], [[requester-view-and-visibility]] |
| `backend/internal/server/handler_logo.go` | [[branding-and-site-icon]], [[headers-and-csp]] |
| `backend/internal/server/handler_me.go` | [[appearance-dark-mode]], [[local-auth-and-passwords]], [[mfa-totp]], [[passkey-required-roles]], [[users-and-user-management]], [[viewer-layer]] |
| `backend/internal/server/handler_me_apikeys.go` | [[api-keys]], [[data-credentials]] |
| `backend/internal/server/handler_me_cc_link.go` | [[copy-reach]], [[copy-recipients]] |
| `backend/internal/server/handler_me_connections.go` | [[mcp-connections]] |
| `backend/internal/server/handler_me_sessions.go` | [[credential-lifecycle]], [[mcp-connections]], [[sessions-and-jwt]], [[transactions-and-atomic]] |
| `backend/internal/server/handler_oauth_token.go` | [[auth-methods-and-scopes]], [[data-credentials]], [[oauth-and-well-known]], [[oauth-clients-and-service-users]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/internal/server/handler_oidc.go` | [[allowed-email-domains]], [[login-error-codes]], [[oidc]], [[sso-mfa-profiles]], [[sso-shared-signin]] |
| `backend/internal/server/handler_passkeys.go` | [[mfa-totp]], [[passkey-required-roles]], [[passkeys]] |
| `backend/internal/server/handler_password_reset.go` | [[local-auth-and-passwords]] |
| `backend/internal/server/handler_post_upgrade.go` | [[post-upgrade-wizard]] |
| `backend/internal/server/handler_proof_convert.go` | [[copy-recipients]], [[self-service-signup]] |
| `backend/internal/server/handler_reauth.go` | [[fresh-proof-reauth]] |
| `backend/internal/server/handler_reports.go` | [[kpi-reports]] |
| `backend/internal/server/handler_saml_relink.go` | [[adr-0029-last-admin-credential-guard]], [[authn-overview]], [[data-identity-and-sessions]], [[login-error-codes]], [[saml-admin-relink]], [[saml]] |
| `backend/internal/server/handler_setup.go` | [[env-vars]], [[local-auth-and-passwords]], [[secrets-and-crypto]], [[setup-and-first-run]] |
| `backend/internal/server/handler_signup.go` | [[self-service-signup]] |
| `backend/internal/server/handler_site_icon.go` | [[branding-and-site-icon]], [[frontend-architecture]], [[headers-and-csp]], [[xss-and-content]] |
| `backend/internal/server/handler_sla.go` | [[sla-tracking]] |
| `backend/internal/server/handler_tags.go` | [[tags]] |
| `backend/internal/server/handler_tickets.go` | [[adr-0002-close-skips-transition-check]], [[adr-0022-replies-append-only]], [[api-conventions]], [[copy-recipients]], [[cti-classification]], [[cti-linked-groups]], [[email-case]], [[follow-ups-and-linked-tickets]], [[followers-and-activity]], [[idempotency-key]], [[mcp-server]], [[requester-view-and-visibility]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]], [[ticket-submission-by-role]] |
| `backend/internal/server/jpeg_orientation.go` | [[attachment-upload-and-storage]] |
| `backend/internal/server/mcp_challenge.go` | [[auth-methods-and-scopes]], [[authn-overview]], [[data-mcp-connections]], [[mcp-connections]], [[oauth-and-well-known]], [[request-lifecycle]] |
| `backend/internal/server/mcp_list_parity_test.go` | [[parity-harness]], [[parity-matrix]] |
| `backend/internal/server/mcp_origin.go` | [[adr-0018-one-request-policy]], [[mcp-server]], [[request-lifecycle]], [[request-policy]], [[system-context]], [[threat-model]] |
| `backend/internal/server/notify/**` | [[pkg-notify]] |
| `backend/internal/server/notify/cc_mail.go` | [[copy-recipients]], [[email-templates]], [[events-and-outbox]], [[notifications-and-email]] |
| `backend/internal/server/notify/email.go` | [[copy-recipients]], [[data-notifications]], [[email-templates]], [[env-vars]], [[local-auth-and-passwords]], [[notifications-and-email]], [[ssrf-and-outbound]], [[system-context]], [[text-formatting]], [[ticket-submission-by-role]] |
| `backend/internal/server/notify/format.go` | [[accepted-risks]], [[text-formatting]], [[webhook-message-layouts]], [[webhook-payloads]], [[webhooks]], [[xss-and-content]] |
| `backend/internal/server/notify/format_discord.go` | [[text-formatting]], [[webhook-message-layouts]], [[webhook-payloads]], [[xss-and-content]] |
| `backend/internal/server/notify/format_jira.go` | [[webhook-message-layouts]], [[webhook-payloads]] |
| `backend/internal/server/notify/format_slack.go` | [[text-formatting]], [[webhook-message-layouts]], [[webhook-payloads]], [[xss-and-content]] |
| `backend/internal/server/notify/format_teams.go` | [[text-formatting]], [[webhook-message-layouts]], [[webhook-payloads]] |
| `backend/internal/server/notify/golden_test.go` | [[rebuild-acceptance]] |
| `backend/internal/server/notify/html_joined.go` | [[data-notifications]], [[email-templates]] |
| `backend/internal/server/notify/html_validate.go` | [[data-notifications]], [[email-templates]] |
| `backend/internal/server/notify/layout.go` | [[data-notifications]], [[text-formatting]], [[webhook-message-layouts]], [[webhook-payloads]], [[webhooks]] |
| `backend/internal/server/notify/outbox.go` | [[adr-0024-one-event-transactional-outbox]], [[background-jobs]], [[data-notifications]], [[events-and-outbox]], [[notifications-and-email]], [[runtime-and-processes]], [[self-service-signup]], [[webhooks]] |
| `backend/internal/server/notify/split.go` | [[adr-0024-one-event-transactional-outbox]], [[copy-recipients]], [[data-notifications]], [[events-and-outbox]], [[notifications-and-email]] |
| `backend/internal/server/notify/staff.go` | [[copy-recipients]], [[email-case]], [[followers-and-activity]], [[notifications-and-email]] |
| `backend/internal/server/notify/templates.go` | [[data-notifications]], [[email-templates]], [[notifications-and-email]] |
| `backend/internal/server/notify/templates/**` | [[email-templates]] |
| `backend/internal/server/notify/templates/ticket_cc_added.tmpl` | [[copy-recipients]] |
| `backend/internal/server/notify/templates/ticket_cc_added_notice.tmpl` | [[copy-recipients]] |
| `backend/internal/server/notify/templates/ticket_cc_added_notice_guest.tmpl` | [[copy-recipients]] |
| `backend/internal/server/notify/testdata/chat_golden/**` | [[webhook-message-layouts]] |
| `backend/internal/server/notify/testdata/golden/**` | [[rebuild-acceptance]] |
| `backend/internal/server/notify/webhook.go` | [[adr-0024-one-event-transactional-outbox]], [[adr-0027-outbound-address-checks]], [[adr-0028-no-breaking-changes]], [[api-keys]], [[data-notifications]], [[events-and-outbox]], [[secrets-and-crypto]], [[ssrf-and-outbound]], [[webhook-payloads]], [[webhooks]] |
| `backend/internal/server/notify/webhook_body.go` | [[data-notifications]], [[webhook-payloads]], [[webhooks]] |
| `backend/internal/server/oauth_*.go` | [[error-codes]] |
| `backend/internal/server/oauth_authorize.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/oauth_metadata.go` | [[mcp-connections]], [[oauth-and-well-known]], [[route-map]] |
| `backend/internal/server/oauth_register.go` | [[mcp-connections]], [[oauth-and-well-known]], [[rate-limits]] |
| `backend/internal/server/oauth_revoke.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/oauth_server.go` | [[errors-and-envelope]], [[headers-and-csp]], [[mcp-connections]], [[oauth-and-well-known]], [[request-lifecycle]], [[route-map]], [[system-context]] |
| `backend/internal/server/oauth_token.go` | [[mcp-connections]], [[oauth-and-well-known]] |
| `backend/internal/server/openapi*_test.go` | [[website-and-openapi-sync]] |
| `backend/internal/server/openapi_spec_test.go` | [[route-map]] |
| `backend/internal/server/origin_guard.go` | [[adr-0018-one-request-policy]], [[mcp-server]], [[request-lifecycle]], [[request-policy]], [[saml]], [[system-context]], [[threat-model]] |
| `backend/internal/server/parity_*_test.go` | [[adr-0016-parity-matrix-contract]], [[parity-harness]], [[parity-matrix]], [[rebuild-acceptance]] |
| `backend/internal/server/recover.go` | [[api-conventions]], [[errors-and-envelope]], [[request-lifecycle]] |
| `backend/internal/server/reputation.go` | [[adr-0030-circl-known-malicious-unread]], [[attachment-reputation]], [[data-attachments]], [[pkg-reputation]], [[request-lifecycle]] |
| `backend/internal/server/respond.go` | [[adr-0011-rate-limits-in-database]], [[adr-0018-one-request-policy]], [[allowed-email-domains]], [[api-conventions]], [[capability-table]], [[error-codes]], [[errors-and-envelope]], [[follow-ups-and-linked-tickets]], [[local-auth-and-passwords]], [[oauth-clients-and-service-users]], [[rate-limits]], [[request-lifecycle]], [[request-policy]], [[ticket-lifecycle]], [[ticket-model-and-statuses]], [[transactions-and-atomic]] |
| `backend/internal/server/rootmux.go` | [[api-conventions]], [[frontend-architecture]], [[headers-and-csp]], [[mcp-connections]], [[mcp-server]], [[product-and-scope]], [[rebuild-guide]], [[request-lifecycle]], [[route-map]], [[runtime-and-processes]], [[system-context]], [[threat-model]] |
| `backend/internal/server/route_policy_test.go` | [[adr-0017-route-policy-table]], [[auth-methods-and-scopes]], [[parity-harness]], [[route-map]] |
| `backend/internal/server/routes.go` | [[adr-0010-fresh-proof-for-credentials]], [[adr-0017-route-policy-table]], [[adr-0021-mcp-connections-oauth-pkce]], [[adr-0022-replies-append-only]], [[adr-0026-audit-access-retention-provenance]], [[adr-0029-last-admin-credential-guard]], [[api-keys]], [[attachment-download-only]], [[attachment-upload-and-storage]], [[authn-overview]], [[credential-lifecycle]], [[fresh-proof-reauth]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[passkeys]], [[request-lifecycle]], [[requester-view-and-visibility]], [[route-map]], [[saml-admin-relink]], [[self-service-signup]], [[settings]], [[ticket-submission-by-role]], [[users-and-user-management]], [[viewer-layer]] |
| `backend/internal/server/saml_assertion_spender.go` | [[saml]] |
| `backend/internal/server/saml_identity.go` | [[saml]] |
| `backend/internal/server/saml_refusal_log.go` | [[saml]] |
| `backend/internal/server/security_headers.go` | [[api-conventions]], [[attachment-download-only]], [[end-to-end-and-csp-tests]], [[headers-and-csp]], [[request-lifecycle]], [[system-context]], [[threat-model]] |
| `backend/internal/server/security_headers_worker_test.go` | [[end-to-end-and-csp-tests]], [[testing-strategy]] |
| `backend/internal/server/server.go` | [[adr-0001-concrete-service-pointers]], [[adr-0011-rate-limits-in-database]], [[adr-0017-route-policy-table]], [[adr-0018-one-request-policy]], [[adr-0020-mcp-mirrors-the-person]], [[adr-0021-mcp-connections-oauth-pkce]], [[attachment-reputation]], [[attachment-scanning]], [[authn-overview]], [[copy-recipients]], [[custom-field-rules]], [[idp-lockout-guard]], [[idp-outbound-fetch]], [[layering-and-dependencies]], [[mcp-server]], [[oidc]], [[request-lifecycle]], [[route-map]], [[saml]], [[sso-shared-signin]], [[threat-model]], [[viewer-layer]] |
| `backend/internal/server/server_test.go` | [[backend-integration-tests]], [[parity-harness]] |
| `backend/internal/server/settings_atrest_test.go` | [[backend-integration-tests]] |
| `backend/internal/server/setup_isolated_test.go` | [[backend-integration-tests]] |
| `backend/internal/server/spa.go` | [[branding-and-site-icon]], [[frontend-architecture]], [[headers-and-csp]], [[pkg-ui]], [[product-and-scope]], [[request-lifecycle]], [[system-context]], [[theme-and-no-flash]] |
| `backend/internal/server/sso_parity_test.go` | [[parity-harness]] |
| `backend/internal/server/sso_signin.go` | [[login-error-codes]], [[oidc]], [[saml]], [[sso-shared-signin]] |
| `backend/internal/server/testdata/parity/**` | [[adr-0016-parity-matrix-contract]], [[parity-harness]], [[parity-matrix]], [[rebuild-acceptance]] |
| `backend/internal/server/text_format.go` | [[text-formatting]], [[ticket-submission-by-role]] |
| `backend/internal/server/ticket_access.go` | [[adr-0028-no-breaking-changes]], [[api-conventions]], [[attachment-upload-and-storage]], [[errors-and-envelope]], [[groups-and-scope]], [[request-lifecycle]], [[requester-view-and-visibility]], [[threat-model]], [[viewer-layer]] |
| `backend/internal/server/ticket_scope.go` | [[followers-and-activity]], [[groups-and-scope]], [[requester-view-and-visibility]], [[viewer-layer]] |
| `backend/internal/server/ticket_view.go` | [[requester-view-and-visibility]], [[sla-tracking]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]] |
| `backend/internal/server/tz.go` | [[dashboard]], [[kpi-reports]] |
| `backend/internal/server/viewer.go` | [[adr-0013-viewer-layer]], [[adr-0014-fail-closed-defaults]], [[copy-reach]], [[groups-and-scope]], [[personas-and-roles]], [[viewer-layer]] |
| `backend/internal/server/viewer_test.go` | [[backend-integration-tests]] |
| `backend/internal/server/webhook_source.go` | [[webhooks]] |
| `backend/internal/testutil/**` | [[backend-integration-tests]], [[pkg-testutil]], [[testing-strategy]] |
| `backend/internal/testutil/dbenv/**` | [[env-vars]], [[test-guards]] |
| `backend/internal/testutil/dbenv/dbenv.go` | [[ci-pipelines]], [[parity-harness]], [[schema-changes]], [[upgrade-and-rollback]], [[website-and-openapi-sync]] |
| `backend/internal/testutil/isolateddb.go` | [[schema-changes]] |
| `backend/internal/testutil/migrationcheck.go` | [[migration-history]], [[schema-changes]] |
| `backend/internal/testutil/migrationcheck_test.go` | [[schema-changes]] |
| `backend/internal/testutil/testdb.go` | [[rebuild-acceptance]], [[schema-changes]] |
| `backend/internal/testutil/txrunner.go` | [[transactions-and-atomic]] |
| `backend/internal/ui/**` | [[frontend-architecture]], [[pkg-ui]], [[product-and-scope]], [[runtime-and-processes]] |
| `backend/internal/ui/restricted.go` | [[branding-and-site-icon]], [[headers-and-csp]], [[request-lifecycle]] |
| `backend/internal/updatecheck/**` | [[pkg-updatecheck]], [[system-context]], [[update-check]] |
| `backend/internal/updatecheck/updatecheck.go` | [[background-jobs]], [[runtime-and-processes]], [[ssrf-and-outbound]] |
| `backend/internal/version/**` | [[pkg-version]] |
| `backend/internal/version/version.go` | [[release-process]], [[update-check]], [[website-and-openapi-sync]] |
| `backend/internal/version/version_test.go` | [[release-process]], [[testing-strategy]] |
| `backend/queries/**` | [[pkg-dbgen]], [[schema-changes]], [[schema-conventions]], [[search-and-indexes]] |
| `backend/queries/attachment_reputation.sql` | [[attachment-reputation]], [[data-attachments]] |
| `backend/queries/audit.sql` | [[audit]], [[data-audit]] |
| `backend/queries/audit_feed.sql` | [[audit]], [[data-audit]], [[followers-and-activity]] |
| `backend/queries/auth.sql` | [[adr-0007-security-epoch]], [[adr-0009-credentials-follow-owner]], [[api-keys]], [[credential-lifecycle]], [[data-credentials]], [[data-notifications]], [[erd-overview]], [[oauth-clients-and-service-users]], [[webhooks]] |
| `backend/queries/canned_responses.sql` | [[canned-responses]], [[data-instance-and-misc]] |
| `backend/queries/categories.sql` | [[cti-classification]], [[custom-fields]], [[data-catalogue-and-groups]], [[data-custom-fields]] |
| `backend/queries/custom_fields.sql` | [[custom-fields]], [[data-custom-fields]] |
| `backend/queries/email_templates.sql` | [[data-notifications]], [[email-templates]], [[transactions-and-atomic]] |
| `backend/queries/groups.sql` | [[cti-linked-groups]], [[data-catalogue-and-groups]], [[groups-and-scope]], [[viewer-layer]] |
| `backend/queries/guest_tokens.sql` | [[data-instance-and-misc]], [[email-case]], [[guest-access]] |
| `backend/queries/idempotency_keys.sql` | [[data-tickets]], [[idempotency-key]], [[ticket-lifecycle]] |
| `backend/queries/instance_secrets.sql` | [[adr-0012-jwt-key-stored-unencrypted]], [[data-instance-and-misc]], [[sessions-and-jwt]] |
| `backend/queries/oauth_connections.sql` | [[adr-0007-security-epoch]], [[data-mcp-connections]], [[mcp-connections]], [[transactions-and-atomic]] |
| `backend/queries/outbox.sql` | [[data-notifications]], [[events-and-outbox]], [[notifications-and-email]] |
| `backend/queries/password_reset.sql` | [[adr-0007-security-epoch]], [[data-identity-and-sessions]], [[local-auth-and-passwords]], [[pkg-passwordreset]] |
| `backend/queries/pending_registrations.sql` | [[data-identity-and-sessions]], [[email-case]], [[self-service-signup]] |
| `backend/queries/rate_limit.sql` | [[adr-0011-rate-limits-in-database]], [[data-instance-and-misc]], [[rate-limits]] |
| `backend/queries/secret_key_check.sql` | [[data-instance-and-misc]] |
| `backend/queries/sessions.sql` | [[adr-0006-sessions-are-server-rows]], [[adr-0007-security-epoch]], [[authn-overview]], [[data-identity-and-sessions]], [[saml]], [[secrets-and-crypto]], [[sessions-and-jwt]] |
| `backend/queries/settings.sql` | [[data-instance-and-misc]], [[settings]] |
| `backend/queries/setup.sql` | [[setup-and-first-run]], [[transactions-and-atomic]] |
| `backend/queries/site_icon.sql` | [[branding-and-site-icon]], [[data-instance-and-misc]] |
| `backend/queries/sla.sql` | [[data-sla]], [[sla-tracking]] |
| `backend/queries/status_history.sql` | [[data-tickets]] |
| `backend/queries/statuses.sql` | [[data-tickets]], [[ticket-model-and-statuses]] |
| `backend/queries/tags.sql` | [[data-tickets]], [[tags]] |
| `backend/queries/ticket_ccs.sql` | [[copy-reach]], [[copy-recipients]], [[dashboard]], [[data-tickets]], [[ticket-list-views-and-filters]], [[viewer-layer]] |
| `backend/queries/ticket_followers.sql` | [[data-tickets]], [[followers-and-activity]] |
| `backend/queries/ticket_reply_search.sql` | [[ticket-search]] |
| `backend/queries/tickets.sql` | [[adr-0022-replies-append-only]], [[copy-recipients]], [[cti-classification]], [[dashboard]], [[data-attachments]], [[data-tickets]], [[follow-ups-and-linked-tickets]], [[groups-and-scope]], [[kpi-reports]], [[ticket-lifecycle]], [[ticket-list-views-and-filters]], [[ticket-model-and-statuses]], [[ticket-search]], [[viewer-layer]] |
| `backend/queries/users.sql` | [[adr-0007-security-epoch]], [[adr-0009-credentials-follow-owner]], [[adr-0029-last-admin-credential-guard]], [[allowed-email-domains]], [[api-keys]], [[appearance-dark-mode]], [[credential-lifecycle]], [[data-credentials]], [[data-identity-and-sessions]], [[data-mcp-connections]], [[email-case]], [[idp-lockout-guard]], [[local-auth-and-passwords]], [[mfa-totp]], [[oauth-clients-and-service-users]], [[oidc]], [[post-upgrade-wizard]], [[saml-admin-relink]], [[saml]], [[secrets-and-crypto]], [[sso-shared-signin]], [[transactions-and-atomic]], [[users-and-user-management]] |
| `backend/queries/webauthn.sql` | [[adr-0007-security-epoch]], [[data-identity-and-sessions]], [[passkeys]] |
| `backend/queries/webhook_deliveries.sql` | [[data-notifications]], [[webhooks]] |
| `backend/sqlc.yaml` | [[layering-and-dependencies]], [[pkg-dbgen]], [[schema-changes]], [[schema-conventions]] |
| `docker/**` | [[runtime-and-processes]] |
| `docker/.env.example` | [[docker-and-compose]], [[env-vars]], [[release-process]] |
| `docker/docker-compose.build.yml` | [[docker-and-compose]], [[env-vars]], [[release-process]] |
| `docker/docker-compose.test.yml` | [[backend-integration-tests]], [[ci-pipelines]], [[docker-and-compose]], [[env-vars]], [[testing-strategy]] |
| `docker/docker-compose.yml` | [[docker-and-compose]], [[env-vars]], [[product-and-scope]], [[release-process]], [[system-context]], [[upgrade-and-rollback]] |
| `docs/api/openapi.yaml` | [[route-map]] |
| `docs/upgrade-notes-1.3.0.md` | [[upgrade-and-rollback]] |
| `frontend/components.json` | [[fe-components]], [[frontend-architecture]], [[ui-components]] |
| `frontend/devProxy.ts` | [[frontend-architecture]], [[frontend-unit-tests]] |
| `frontend/e2e-csp/**` | [[end-to-end-and-csp-tests]], [[headers-and-csp]], [[testing-strategy]] |
| `frontend/e2e-csp/worker-under-csp.spec.ts` | [[markdown-pipeline]] |
| `frontend/e2e/**` | [[end-to-end-and-csp-tests]], [[testing-strategy]] |
| `frontend/e2e/admin-hubs.spec.ts` | [[accessibility]], [[small-screens]] |
| `frontend/e2e/admin-nav-sections.spec.ts` | [[small-screens]] |
| `frontend/e2e/after-upgrade.spec.ts` | [[small-screens]] |
| `frontend/e2e/axe-theme.spec.ts` | [[accessibility]], [[ui-components]] |
| `frontend/e2e/categories-touch-targets.spec.ts` | [[small-screens]] |
| `frontend/e2e/connect.spec.ts` | [[accessibility]] |
| `frontend/e2e/connected-apps.spec.ts` | [[accessibility]] |
| `frontend/e2e/copy-recipients.spec.ts` | [[accessibility]] |
| `frontend/e2e/markdown*.spec.ts` | [[markdown-pipeline]] |
| `frontend/e2e/mobile-layout.spec.ts` | [[small-screens]] |
| `frontend/e2e/reauth-dialog.spec.ts` | [[accessibility]] |
| `frontend/e2e/select.spec.ts` | [[ui-components]] |
| `frontend/e2e/theme-pages.spec.ts` | [[accessibility]] |
| `frontend/e2e/ticket-filters.spec.ts` | [[small-screens]] |
| `frontend/e2e/ticket-views.spec.ts` | [[small-screens]] |
| `frontend/eslint.config.js` | [[accessibility]], [[frontend-architecture]], [[frontend-unit-tests]], [[xss-and-content]] |
| `frontend/headMarkers.ts` | [[frontend-architecture]], [[frontend-unit-tests]] |
| `frontend/index.html` | [[accessibility]], [[branding-and-site-icon]], [[frontend-architecture]], [[small-screens]], [[theme-and-no-flash]] |
| `frontend/package.json` | [[end-to-end-and-csp-tests]], [[frontend-architecture]], [[frontend-unit-tests]], [[testing-strategy]], [[ui-components]] |
| `frontend/playwright.config.ts` | [[end-to-end-and-csp-tests]], [[small-screens]], [[testing-strategy]] |
| `frontend/playwright.csp.config.ts` | [[end-to-end-and-csp-tests]], [[headers-and-csp]], [[testing-strategy]] |
| `frontend/public/**` | [[frontend-architecture]] |
| `frontend/public/theme-init.js` | [[appearance-dark-mode]], [[theme-and-no-flash]] |
| `frontend/scripts/csp-server.mjs` | [[end-to-end-and-csp-tests]], [[headers-and-csp]], [[testing-strategy]] |
| `frontend/scripts/screenshots/lightPin.mjs` | [[appearance-dark-mode]], [[frontend-unit-tests]] |
| `frontend/src/**/*.test.ts` | [[frontend-unit-tests]] |
| `frontend/src/**/*.test.tsx` | [[frontend-unit-tests]] |
| `frontend/src/App.tsx` | [[api-client-and-data]], [[frontend-architecture]], [[settings-shell-and-drafts]] |
| `frontend/src/api/**` | [[api-client-and-data]], [[fe-api]] |
| `frontend/src/api/admin.ts` | [[settings-shell-and-drafts]] |
| `frontend/src/api/auth.ts` | [[saml-admin-relink]] |
| `frontend/src/api/client.ts` | [[fresh-proof-reauth]] |
| `frontend/src/api/dashboard.ts` | [[dashboard]] |
| `frontend/src/api/guest.ts` | [[guest-access]], [[text-formatting]] |
| `frontend/src/api/passkeys.ts` | [[passkeys]] |
| `frontend/src/api/preferences.ts` | [[appearance-dark-mode]] |
| `frontend/src/api/reports.ts` | [[kpi-reports]] |
| `frontend/src/api/settingsPolicy.ts` | [[settings-shell-and-drafts]] |
| `frontend/src/api/setup.ts` | [[setup-and-first-run]] |
| `frontend/src/api/tickets.ts` | [[attachment-download-only]], [[idempotency-key]], [[text-formatting]] |
| `frontend/src/components/**` | [[fe-components]] |
| `frontend/src/components/AppearanceSection.tsx` | [[appearance-dark-mode]], [[theme-and-no-flash]] |
| `frontend/src/components/AuditProvenance.tsx` | [[audit]] |
| `frontend/src/components/BrandLogo.tsx` | [[small-screens]] |
| `frontend/src/components/ConnectedAppsSection.tsx` | [[mcp-connections]] |
| `frontend/src/components/InsecureConfigBanner.tsx` | [[attachment-scanning]], [[state-stores]], [[update-check]] |
| `frontend/src/components/Layout.tsx` | [[accessibility]], [[admin-hubs]], [[small-screens]], [[state-stores]] |
| `frontend/src/components/LinkTabs.tsx` | [[accessibility]], [[admin-hubs]], [[settings-shell-and-drafts]], [[small-screens]] |
| `frontend/src/components/ReauthDialog.tsx` | [[accessibility]], [[api-client-and-data]], [[fresh-proof-reauth]] |
| `frontend/src/components/ServerNoticeBar.tsx` | [[small-screens]] |
| `frontend/src/components/TagInput.tsx` | [[tags]] |
| `frontend/src/components/TextLimit.tsx` | [[accessibility]], [[ui-components]] |
| `frontend/src/components/TicketText.tsx` | [[accessibility]], [[markdown-pipeline]], [[text-formatting]], [[xss-and-content]] |
| `frontend/src/components/admin/AvailableQueueSection.tsx` | [[groups-and-scope]] |
| `frontend/src/components/admin/BoundedNumberInput.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/components/admin/CatalogueAuditContext.tsx` | [[audit]] |
| `frontend/src/components/admin/UserConnectionsCard.tsx` | [[mcp-connections]] |
| `frontend/src/components/admin/touchTargets.ts` | [[accessibility]], [[small-screens]] |
| `frontend/src/components/charts/**` | [[kpi-reports]], [[ui-components]] |
| `frontend/src/components/charts/AreaChart.tsx` | [[accessibility]], [[dashboard]] |
| `frontend/src/components/charts/BarChart.tsx` | [[accessibility]] |
| `frontend/src/components/charts/ChartLegend.tsx` | [[dashboard]] |
| `frontend/src/components/charts/VolumeTrend.tsx` | [[dashboard]] |
| `frontend/src/components/charts/geometry.ts` | [[dashboard]] |
| `frontend/src/components/charts/tones.ts` | [[appearance-dark-mode]], [[dashboard]] |
| `frontend/src/components/dashboard/**` | [[dashboard]] |
| `frontend/src/components/editor/**` | [[markdown-pipeline]] |
| `frontend/src/components/editor/MarkdownEditor.tsx` | [[canned-responses]] |
| `frontend/src/components/editor/editorCore.ts` | [[xss-and-content]] |
| `frontend/src/components/reports/**` | [[kpi-reports]] |
| `frontend/src/components/reports/exportElement.ts` | [[appearance-dark-mode]], [[theme-and-no-flash]], [[ui-components]] |
| `frontend/src/components/theme/**` | [[appearance-dark-mode]], [[theme-and-no-flash]] |
| `frontend/src/components/theme/RootShell.tsx` | [[frontend-architecture]], [[routing-and-guards]] |
| `frontend/src/components/theme/ThemeController.tsx` | [[state-stores]] |
| `frontend/src/components/theme/ThemeSwitch.test.tsx` | [[theme-and-no-flash]] |
| `frontend/src/components/theme/ThemeSwitch.tsx` | [[accessibility]], [[small-screens]] |
| `frontend/src/components/ticket/AttachmentList.tsx` | [[attachment-reputation]] |
| `frontend/src/components/ticket/AttachmentReputation.tsx` | [[attachment-reputation]] |
| `frontend/src/components/ticket/AuditFeed.tsx` | [[copy-recipients]], [[followers-and-activity]] |
| `frontend/src/components/ticket/CCChips.tsx` | [[accessibility]], [[copy-recipients]] |
| `frontend/src/components/ticket/CanReplyBox.tsx` | [[accessibility]], [[copy-recipients]] |
| `frontend/src/components/ticket/ClassificationPanel.tsx` | [[cti-classification]] |
| `frontend/src/components/ticket/CopiedOnCard.tsx` | [[accessibility]], [[copy-recipients]] |
| `frontend/src/components/ticket/CustomFieldsPanel.tsx` | [[custom-field-rules]] |
| `frontend/src/components/ticket/FilterDialog.tsx` | [[accessibility]], [[small-screens]] |
| `frontend/src/components/ticket/FollowersPanel.tsx` | [[followers-and-activity]] |
| `frontend/src/components/ticket/GuestCopies.tsx` | [[copy-recipients]], [[guest-access]] |
| `frontend/src/components/ticket/RelationPicker.tsx` | [[accessibility]], [[copy-recipients]], [[small-screens]], [[ticket-list-views-and-filters]] |
| `frontend/src/components/ticket/ReplyComposer.tsx` | [[api-client-and-data]], [[canned-responses]], [[idempotency-key]], [[ticket-lifecycle]] |
| `frontend/src/components/ticket/ReplyMatch.tsx` | [[text-formatting]] |
| `frontend/src/components/ticket/StatusDot.tsx` | [[accessibility]] |
| `frontend/src/components/ui/**` | [[ui-components]] |
| `frontend/src/components/ui/button.tsx` | [[accessibility]] |
| `frontend/src/components/ui/confirm-dialog.tsx` | [[accessibility]] |
| `frontend/src/components/ui/input.tsx` | [[accessibility]] |
| `frontend/src/components/ui/select.tsx` | [[accessibility]] |
| `frontend/src/components/ui/spinner.tsx` | [[accessibility]] |
| `frontend/src/dev-proxy.test.ts` | [[frontend-architecture]] |
| `frontend/src/hooks/useSiteBranding.ts` | [[accessibility]], [[api-client-and-data]], [[branding-and-site-icon]] |
| `frontend/src/index-html.test.ts` | [[frontend-architecture]], [[frontend-unit-tests]] |
| `frontend/src/index.css` | [[accessibility]], [[appearance-dark-mode]], [[theme-and-no-flash]], [[ui-components]] |
| `frontend/src/lib/**` | [[fe-lib]] |
| `frontend/src/lib/adminHealth.ts` | [[dashboard]], [[update-check]] |
| `frontend/src/lib/adminNav.tsx` | [[accessibility]], [[admin-hubs]], [[small-screens]] |
| `frontend/src/lib/afterUpgrade.ts` | [[post-upgrade-wizard]], [[routing-and-guards]] |
| `frontend/src/lib/attachmentLimit.ts` | [[settings-shell-and-drafts]] |
| `frontend/src/lib/auditDoors.ts` | [[audit]] |
| `frontend/src/lib/auditSearch.ts` | [[audit]] |
| `frontend/src/lib/branding.ts` | [[accessibility]], [[branding-and-site-icon]] |
| `frontend/src/lib/ccLink.ts` | [[copy-recipients]], [[end-to-end-and-csp-tests]], [[routing-and-guards]], [[state-stores]] |
| `frontend/src/lib/copyPosition.ts` | [[api-client-and-data]], [[copy-reach]], [[copy-recipients]], [[small-screens]], [[ticket-list-views-and-filters]] |
| `frontend/src/lib/ctiDescription.ts` | [[cti-classification]] |
| `frontend/src/lib/dashboard.ts` | [[dashboard]] |
| `frontend/src/lib/enrolNow.ts` | [[login-error-codes]], [[routing-and-guards]] |
| `frontend/src/lib/everResolved.ts` | [[custom-field-rules]], [[ticket-lifecycle]] |
| `frontend/src/lib/format.ts` | [[dashboard]], [[kpi-reports]] |
| `frontend/src/lib/guestReplyLabel.ts` | [[copy-recipients]] |
| `frontend/src/lib/idempotencyKey.ts` | [[api-client-and-data]], [[idempotency-key]], [[ticket-lifecycle]], [[ticket-submission-by-role]] |
| `frontend/src/lib/kpi.ts` | [[kpi-reports]] |
| `frontend/src/lib/markdown*.ts` | [[markdown-pipeline]] |
| `frontend/src/lib/markdown*.tsx` | [[markdown-pipeline]] |
| `frontend/src/lib/markdown.worker.ts` | [[markdown-pipeline]], [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownAllowList.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownBackend.ts` | [[end-to-end-and-csp-tests]], [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownComponents.tsx` | [[accessibility]], [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownCore.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownLimits.ts` | [[end-to-end-and-csp-tests]], [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/markdownRunner.ts` | [[text-formatting]], [[xss-and-content]] |
| `frontend/src/lib/mfaCleanup.ts` | [[routing-and-guards]] |
| `frontend/src/lib/noticeDismissal.ts` | [[api-client-and-data]], [[state-stores]] |
| `frontend/src/lib/pageBudget.ts` | [[markdown-pipeline]], [[xss-and-content]] |
| `frontend/src/lib/plainRows.ts` | [[markdown-pipeline]] |
| `frontend/src/lib/publicPaths.ts` | [[appearance-dark-mode]], [[routing-and-guards]], [[theme-and-no-flash]] |
| `frontend/src/lib/reauth.ts` | [[api-client-and-data]], [[fresh-proof-reauth]], [[state-stores]] |
| `frontend/src/lib/redirectAllowList.test.ts` | [[routing-and-guards]] |
| `frontend/src/lib/redirectAllowList.ts` | [[routing-and-guards]] |
| `frontend/src/lib/replyByline.ts` | [[copy-recipients]] |
| `frontend/src/lib/returnTo.test.ts` | [[routing-and-guards]] |
| `frontend/src/lib/returnTo.ts` | [[api-client-and-data]], [[routing-and-guards]], [[state-stores]] |
| `frontend/src/lib/saveFile.ts` | [[kpi-reports]] |
| `frontend/src/lib/statusColor.ts` | [[accessibility]], [[appearance-dark-mode]], [[theme-and-no-flash]] |
| `frontend/src/lib/textLimit.ts` | [[ui-components]] |
| `frontend/src/lib/theme-init.test.ts` | [[theme-and-no-flash]] |
| `frontend/src/lib/theme.test.ts` | [[theme-and-no-flash]] |
| `frontend/src/lib/theme.ts` | [[accessibility]], [[appearance-dark-mode]], [[state-stores]], [[theme-and-no-flash]] |
| `frontend/src/lib/ticketSearch.ts` | [[groups-and-scope]], [[ticket-list-views-and-filters]], [[ticket-search]] |
| `frontend/src/lib/updateCheck.ts` | [[update-check]] |
| `frontend/src/lib/useFilterLookups.ts` | [[api-client-and-data]] |
| `frontend/src/lib/useMediaQuery.ts` | [[small-screens]] |
| `frontend/src/lib/utils.ts` | [[ui-components]] |
| `frontend/src/lint-bans.test.ts` | [[accessibility]], [[frontend-architecture]], [[frontend-unit-tests]] |
| `frontend/src/main.tsx` | [[frontend-architecture]] |
| `frontend/src/pages/*.tsx` | [[fe-pages]] |
| `frontend/src/pages/AccountPage.tsx` | [[passkeys]] |
| `frontend/src/pages/AfterUpgradePage.tsx` | [[copy-recipients]], [[post-upgrade-wizard]], [[small-screens]] |
| `frontend/src/pages/ConnectPage.tsx` | [[mcp-connections]] |
| `frontend/src/pages/DashboardPage.tsx` | [[dashboard]] |
| `frontend/src/pages/GuestTicketPage.tsx` | [[guest-access]], [[ticket-submission-by-role]] |
| `frontend/src/pages/GuestTicketViewPage.tsx` | [[accessibility]], [[copy-recipients]], [[guest-access]], [[small-screens]] |
| `frontend/src/pages/GuestTrackPage.tsx` | [[guest-access]] |
| `frontend/src/pages/LoginPage.tsx` | [[login-error-codes]], [[saml-admin-relink]], [[sso-shared-signin]] |
| `frontend/src/pages/NewTicketPage.tsx` | [[api-client-and-data]], [[idempotency-key]], [[ticket-submission-by-role]] |
| `frontend/src/pages/ReportsPage.tsx` | [[kpi-reports]] |
| `frontend/src/pages/SetupPage.tsx` | [[setup-and-first-run]] |
| `frontend/src/pages/TicketDetailPage.tsx` | [[api-client-and-data]], [[small-screens]], [[ticket-lifecycle]] |
| `frontend/src/pages/TicketListPage.tsx` | [[api-client-and-data]], [[copy-recipients]], [[small-screens]], [[ticket-list-views-and-filters]], [[ticket-search]] |
| `frontend/src/pages/admin/**` | [[fe-pages-admin]] |
| `frontend/src/pages/admin/AdminAuditPage.tsx` | [[audit]] |
| `frontend/src/pages/admin/CannedResponsesPage.tsx` | [[canned-responses]] |
| `frontend/src/pages/admin/CategoriesPage.tsx` | [[cti-classification]], [[cti-linked-groups]], [[custom-field-rules]] |
| `frontend/src/pages/admin/CategoryFields.tsx` | [[custom-field-rules]] |
| `frontend/src/pages/admin/CategoryGroups.tsx` | [[cti-linked-groups]] |
| `frontend/src/pages/admin/CustomFieldsPage.tsx` | [[custom-field-rules]] |
| `frontend/src/pages/admin/FieldPlacesSection.tsx` | [[custom-field-rules]] |
| `frontend/src/pages/admin/GroupsPage.tsx` | [[groups-and-scope]] |
| `frontend/src/pages/admin/RolesPage.tsx` | [[personas-and-roles]] |
| `frontend/src/pages/admin/RoutingPage.tsx` | [[cti-linked-groups]] |
| `frontend/src/pages/admin/TagsPage.tsx` | [[tags]] |
| `frontend/src/pages/admin/UserDetailPage.tsx` | [[allowed-email-domains]], [[sso-shared-signin]] |
| `frontend/src/pages/admin/UsersPage.tsx` | [[allowed-email-domains]] |
| `frontend/src/pages/admin/WebhookLayoutFields.tsx` | [[accessibility]], [[api-client-and-data]], [[webhook-message-layouts]] |
| `frontend/src/pages/admin/WebhooksPage.layout.test.tsx` | [[accessibility]] |
| `frontend/src/pages/admin/WebhooksPage.tsx` | [[webhook-message-layouts]], [[webhooks]] |
| `frontend/src/pages/admin/customFields.ts` | [[custom-field-rules]] |
| `frontend/src/pages/admin/settings/**` | [[settings]] |
| `frontend/src/pages/admin/settings/AttachmentSettingsPage.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/AuthenticationSettingsPage.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/BrandingSettingsPage.tsx` | [[branding-and-site-icon]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/ConnectionsSwitchOff.tsx` | [[mcp-connections]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/EmailSettingsPage.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/EmailTemplatesSettingsPage.tsx` | [[email-templates]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/EmailTemplatesTab.tsx` | [[email-templates]] |
| `frontend/src/pages/admin/settings/FeaturesSettingsPage.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/GeneralSettingsPage.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/GuestAccessSettingsPage.tsx` | [[guest-access]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/GuestPositionGroup.tsx` | [[copy-reach]], [[copy-recipients]], [[post-upgrade-wizard]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/PrivacySettingsPage.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/SettingsPageShell.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/SettingsTabs.tsx` | [[admin-hubs]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/buildSettingsPatch.ts` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/emailTabs.ts` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/guestPosition.ts` | [[copy-reach]], [[post-upgrade-wizard]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/primitives.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/sections/AllowedDomainsSection.tsx` | [[allowed-email-domains]] |
| `frontend/src/pages/admin/settings/sections/ConnectedAppsOrgSection.tsx` | [[mcp-connections]] |
| `frontend/src/pages/admin/settings/sections/IconSection.tsx` | [[accessibility]], [[branding-and-site-icon]] |
| `frontend/src/pages/admin/settings/sections/IdentitySection.tsx` | [[branding-and-site-icon]] |
| `frontend/src/pages/admin/settings/sections/MCPConnectionsSection.tsx` | [[mcp-connections]] |
| `frontend/src/pages/admin/settings/sections/MalwareScanningSection.tsx` | [[attachment-scanning]] |
| `frontend/src/pages/admin/settings/sections/OIDCSettingsSection.tsx` | [[settings-shell-and-drafts]], [[sso-mfa-profiles]] |
| `frontend/src/pages/admin/settings/sections/RegistrationSection.tsx` | [[allowed-email-domains]] |
| `frontend/src/pages/admin/settings/sections/ReputationSection.tsx` | [[attachment-reputation]] |
| `frontend/src/pages/admin/settings/sections/SAMLSettingsSection.tsx` | [[settings-shell-and-drafts]], [[sso-mfa-profiles]] |
| `frontend/src/pages/admin/settings/sections/SSOMFAClaimWarning.tsx` | [[settings-shell-and-drafts]], [[sso-mfa-profiles]] |
| `frontend/src/pages/admin/settings/sections/SubmissionsSection.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/sections/TicketLifecycleSection.tsx` | [[ticket-lifecycle]] |
| `frontend/src/pages/admin/settings/sections/TicketVisibilitySection.tsx` | [[groups-and-scope]] |
| `frontend/src/pages/admin/settings/sections/TicketsSection.tsx` | [[copy-recipients]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/sections/UpdatesSection.tsx` | [[update-check]] |
| `frontend/src/pages/admin/settings/sections/attachmentLimits.ts` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/useLeaveGuard.tsx` | [[settings-shell-and-drafts]] |
| `frontend/src/pages/admin/settings/useSettingsDraft.ts` | [[api-client-and-data]], [[settings-shell-and-drafts]] |
| `frontend/src/pages/attachments-download-only.test.tsx` | [[adr-0004-attachments-download-only]], [[attachment-download-only]] |
| `frontend/src/router.*.test.tsx` | [[routing-and-guards]] |
| `frontend/src/router.tsx` | [[fe-pages]], [[frontend-architecture]], [[post-upgrade-wizard]], [[routing-and-guards]], [[settings-shell-and-drafts]], [[settings]], [[setup-and-first-run]] |
| `frontend/src/store/**` | [[fe-store]], [[state-stores]] |
| `frontend/src/store/theme.test.tsx` | [[state-stores]], [[theme-and-no-flash]] |
| `frontend/src/store/theme.ts` | [[appearance-dark-mode]], [[theme-and-no-flash]] |
| `frontend/src/styles/markdown.css` | [[accessibility]], [[appearance-dark-mode]], [[markdown-pipeline]], [[ui-components]] |
| `frontend/src/test/**` | [[frontend-unit-tests]], [[testing-strategy]] |
| `frontend/src/test/setup.ts` | [[frontend-architecture]], [[small-screens]] |
| `frontend/src/test/theme-colours.test.ts` | [[accessibility]], [[appearance-dark-mode]], [[ui-components]] |
| `frontend/src/test/theme-contrast.test.ts` | [[accessibility]], [[appearance-dark-mode]], [[ui-components]] |
| `frontend/tsconfig.app.json` | [[frontend-architecture]], [[frontend-unit-tests]] |
| `frontend/tsconfig.json` | [[frontend-architecture]] |
| `frontend/tsconfig.node.json` | [[frontend-architecture]] |
| `frontend/vite.config.ts` | [[frontend-architecture]], [[frontend-unit-tests]], [[testing-strategy]] |
| `scripts/check-compose-attachments.sh` | [[ci-pipelines]], [[docker-and-compose]] |
| `scripts/check-test-coverage-test.sh` | [[ci-pipelines]], [[test-guards]] |
| `scripts/check-test-coverage.sh` | [[ci-pipelines]], [[test-guards]], [[testing-strategy]] |
| `scripts/ci/server-shards-test.sh` | [[ci-pipelines]], [[test-guards]] |
| `scripts/ci/server-shards.sh` | [[ci-pipelines]], [[test-guards]], [[testing-strategy]] |
| `scripts/ci/show-failures-test.sh` | [[ci-pipelines]] |
| `scripts/ci/show-failures.sh` | [[ci-pipelines]] |
| `scripts/ci/start-smoke-postgres.sh` | [[ci-pipelines]], [[release-process]] |
| `scripts/image-tags-test.sh` | [[release-process]], [[test-guards]] |
| `scripts/image-tags.sh` | [[release-process]] |
| `scripts/test-db.sh` | [[backend-integration-tests]], [[docker-and-compose]], [[testing-strategy]] |
| `tools/handbookcheck/coverage.go` | [[schema-changes]] |
