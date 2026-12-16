---
title: Package audit
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/audit/**
  - backend/internal/database/auditstore/**
design_sections:
  - Admin-Wide Audit View
migrations: []
openapi_tags:
  - Audit
aliases: [audit package]
---
# Package audit

`backend/internal/domain/audit`

## Responsibility

The package defines what an audit entry is, the store interface that writes and reads entries, the search filter the admin view uses, the rule that shows a change's before and after values only through an allow-list, and the provenance of a write (the door it came through and the credential it used). It does not decide when an entry is written: each domain package writes its own entry in the same transaction as its change. It does not create the table or run the retention sweep; the store and the admin service do.

## Imports

- Allowed: the standard library, and `github.com/google/uuid`. It imports no other module package.
- Forbidden: `internal/database`, `internal/dbgen`, `internal/server`, `internal/middleware`, `internal/mcp`, `internal/config`, and any other infrastructure package. The store is `backend/internal/database/auditstore` (see [[layering-and-dependencies]]).

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Entry` | type | One change: ID, actor (nil for a system action), entity type and ID, action, before and after maps (nil for a create or a delete), time, and the three provenance fields `Via`, `CredentialKind` and `CredentialID` (src: backend/internal/domain/audit/audit.go#Entry) |
| `Store` | interface | `Create`, `ListByEntity`, `ListByEntityActions`, `Search`, `DeleteOlderThan` (src: backend/internal/domain/audit/audit.go#Store) |
| `DetailsSkippedNoRange` | const | `"no_date_range"`, the value the admin response gives for `details_skipped_reason` when a text search had no date range (src: backend/internal/domain/audit/audit.go#DetailsSkippedNoRange) |
| `ActionFilter` | type | `Only` and `Exclude` lists of actions (src: backend/internal/domain/audit/audit.go#ActionFilter) |
| `Page` | type | One page of results, the total (capped), and whether more exist (src: backend/internal/domain/audit/audit.go#Page) |
| `Filter` | type | Optional narrowing for the admin search: entity type, action, actor, date range, text, door, credential, requester masking and excluded actions (src: backend/internal/domain/audit/audit.go#Filter) |
| `Filter.SearchesDetails`, `Filter.DateRangeTooLong`, `Filter.DateRangeReversed`, `Filter.DetailsSkippedReason` | method | The three checks on a text search with a date range (src: backend/internal/domain/audit/audit.go#Filter.SearchesDetails) |
| `TotalCap` | const | 10,000, the most matches a search counts (src: backend/internal/domain/audit/audit.go#TotalCap) |
| `DetailsSearchMaxDays`, `DetailsSearchMaxSpan` | const | 90 days, and 90 days plus one hour as the span limit (src: backend/internal/domain/audit/audit.go#DetailsSearchMaxSpan) |
| `Redact` | func | Returns copies of a before and after map that show only allow-listed keys, with secret-looking keys shown as a placeholder (src: backend/internal/domain/audit/audit.go#Redact) |
| `shownKeys` | var | The allow-list: 111 normalised keys at 075d1109, counted from the map by a throwaway test. A key is added here by the change that writes it (src: backend/internal/domain/audit/audit.go#shownKeys) |
| `SearchableKeys` | func | The keys a text search reads in the change details: the shown keys that do not look like secrets, by their exact spelling, sorted. 111 at 075d1109, one spelling for each shown key (src: backend/internal/domain/audit/search.go#SearchableKeys) |
| `searchSpellings` | var | Each shown key spelled the way its writer writes it, because a direct key lookup in the database is about ten times cheaper than comparing normalised keys (src: backend/internal/domain/audit/search.go#searchSpellings) |
| `Provenance` | type | The door (`Via`), the credential kind and the credential ID of a write (src: backend/internal/domain/audit/provenance.go#Provenance) |
| `Vias`, `ValidVia`, `ViaWeb`, `ViaAPI`, `ViaMCP`, `ViaGuest`, `ViaSystem`, `ViaCLI` | func, const | The six doors: `ViaWeb` = `web` (a person's session), `ViaAPI` = `api` (an API key or OAuth client), `ViaMCP` = `mcp`, `ViaGuest` = `guest`, `ViaSystem` = `system` (scheduled work) and `ViaCLI` = `cli` (a command on the server). A test holds the set equal to migration 000075 (src: backend/internal/domain/audit/provenance.go#Vias) |
| `CredentialKinds`, `ValidCredentialKind`, `CredentialAPIKey`, `CredentialOAuthClient`, `CredentialOAuthToken` | func, const | The three credential kinds: `CredentialAPIKey` = `api_key`, `CredentialOAuthClient` = `oauth_client` and `CredentialOAuthToken` = `oauth_token` (src: backend/internal/domain/audit/provenance.go#CredentialKinds) |
| `WithProvenance`, `ProvenanceFrom` | func | Carry a provenance on a context (src: backend/internal/domain/audit/provenance.go#WithProvenance) |

## Rules

1. `Redact` shows a key only when it is on the allow-list and its value is not a map or a list. A key that looks like a secret is shown as `[redacted]`. Every other key is left out, nested values included. (src: backend/internal/domain/audit/audit.go#Redact) (src: backend/internal/domain/audit/audit.go#redactMap) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_HidesSecretsAndShowsAllowListedFields) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_AnAllowListedKeyWithANestedValueIsLeftOut)
2. A nil map stays nil. A create or delete action has no before or no after. (src: backend/internal/domain/audit/audit.go#redactMap) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_NilInNilOut)
3. The secret test matches case-insensitively and ignores separators. The fragments are `password`, `passwd`, `secret`, `token`, `hash`, `keypem`, `recoverycode` and `backupcode`, plus the suffixes `key` and `pass`. (src: backend/internal/domain/audit/audit.go#isSensitive) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_MatchesRegardlessOfCaseAndSeparators) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_EveryDenylistedNameIsActuallyCaught)
4. A search reads only the keys that `Redact` shows, and none that look like secrets, so a search cannot confirm a hidden value. (src: backend/internal/domain/audit/search.go#SearchableKeys) (test: backend/internal/domain/audit/audit_searchable_test.go#TestSearchableKeys_EveryKeyIsShownByRedact) (test: backend/internal/domain/audit/audit_searchable_test.go#TestSearchableKeys_LeavesOutAShownKeyThatLooksLikeASecret)
5. A text search looks in the change details only when it has both ends of a date range no longer than 90 days and an hour. A range longer than that is refused by `DateRangeTooLong`. A reversed range is refused by `DateRangeReversed`. (src: backend/internal/domain/audit/audit.go#Filter.SearchesDetails) (src: backend/internal/domain/audit/audit.go#Filter.DateRangeTooLong) (test: backend/internal/domain/audit/details_search_test.go#TestFilter_DetailsSearch) (test: backend/internal/domain/audit/details_search_test.go#TestDetailsSearchMaxSpan_IsNinetyDaysAndAnHour)
6. The span limit is 90 days plus one hour, so a range that the page offers across a clock change is not refused. The test pins the constant's value. (src: backend/internal/domain/audit/audit.go#DetailsSearchMaxSpan) (test: backend/internal/domain/audit/details_search_test.go#TestDetailsSearchMaxSpan_IsNinetyDaysAndAnHour)
7. The total for a search is capped at `TotalCap`, and `Page.TotalCapped` says when the cap was reached. (src: backend/internal/domain/audit/audit.go#TotalCap) (test: backend/internal/database/auditstore_total_cap_test.go#TestAuditStore_Search_TotalIsCapped) (DB test)
8. The provenance door is one of six closed values, and a credential kind is one of three. A door outside the set is stored as null, and a kind outside the set, a kind without an id or an id without a kind drops the whole credential; the entry itself is always kept, because an audit write runs inside the business transaction and a refused entry would roll the change back with it. (src: backend/internal/domain/audit/provenance.go#ValidVia) (src: backend/internal/database/auditstore/auditstore.go#provenanceColumns) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_UnknownValuesAreStoredNull) (DB test)
9. The store fills an empty `Via` from the context. An entry written with no provenance in the context is stored with null provenance. `Store.Create` stamps `created_at` with the store's clock (`time.Now()`), not with the entry's own time. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_StoreFillsFromTheContext) (test: backend/internal/database/auditstore/provenance_test.go#TestAuditProvenance_NoneIsNull) (DB tests)
10. `Store.Create` ignores the errors from encoding the before and after maps, and writes the value as null when encoding fails. (src: backend/internal/database/auditstore/auditstore.go#Store.Create) (No test pins this.)
11. The owner's own factor-change entries (S1) show counts, a scope and flags. The allow-list (`shownKeys`) and the searchable spellings both include `sessions_ended`, `caller_restricted`, `caller_ended`, `scope`, `count` and `enrolment_required`. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/domain/audit/search.go#searchSpellings) (test: backend/internal/domain/audit/audit_factor_change_test.go#TestRedact_FactorChangeKeysAreShown) (test: backend/internal/domain/audit/audit_factor_change_test.go#TestSearchableKeys_FactorChangeKeys)
12. The 1.3.0 copy-recipient entries show only ids, fixed words and flags, never the address: `cc_id`, `cc_user_id`, `cc_added_by`, `cc_can_reply`, `cc_staff_grant`, `cc_access`, `cc_user_role`, `cc_outside_scope`, `cc_removed_by`, and for a link `merged` and `cc_linked_via`. Like the other shared names they are shown for every entity type, so no other writer may reuse them. (src: backend/internal/domain/audit/audit.go#shownKeys) (test: backend/internal/domain/audit/audit_searchable_test.go#TestSearchableKeys_EveryShownKeyHasASpelling)
13. A role change shows `role` (before and after) and the counts `cc_grants_widened` and `cc_grants_narrowed`, which say how many copy rows changed tier with it and write no address. (src: backend/internal/domain/audit/audit.go#shownKeys) (test: backend/internal/domain/audit/audit_role_changed_test.go#TestRoleChanged_KeysAreShown)
14. A group, category, type or item that is archived, restored or deleted (#748) writes the node's `group_name` or `cti_path`, text an administrator wrote and never ticket content. A bare `name` stays hidden. (src: backend/internal/domain/audit/audit.go#shownKeys) (test: backend/internal/domain/audit/audit_catalogue_test.go#TestRedact_CatalogueNodeKeysAreShown)
15. A sign-in budget spent on an account (`login_throttled`) shows `count` and `window_seconds`. (src: backend/internal/domain/audit/audit.go#shownKeys) (test: backend/internal/domain/audit/audit_allowlist_internal_test.go#TestRedact_LoginThrottleKeysAreShown)
16. `Store.Search` fetches one row more than the page and asks the count for `TotalCap + 1` matches, so "more than the cap" is told apart from "exactly the cap" without counting further. `HasMore` comes from the extra row, not from the total. (src: backend/internal/database/auditstore/auditstore.go#Store.Search) (test: backend/internal/database/auditstore_total_cap_test.go#TestAuditStore_Search_TotalIsCapped) (DB test)
17. `Store.DeleteOlderThan` deletes in batches of 5,000 rows (`SKIP LOCKED`), stops when a batch is short or the context is cancelled, and returns the running total with an error because committed batches stay deleted. (src: backend/internal/database/auditstore/auditstore.go#Store.DeleteOlderThan) (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_DeletesInBatchesAndReportsTheTotal) (test: backend/internal/database/auditstore/purge_test.go#TestDeleteOlderThan_StopsBetweenBatchesWhenCancelled) (DB tests)
18. The 1.3.0 custom-field rule entries (#603) show three flags, `staff_only`, `locked_once_resolved` and `required_to_resolve`: whether a field is for staff only, whether it is locked to administrators once its ticket is resolved, and whether a place (an assignment) holds back the resolving of a ticket until the field has a value. They are booleans, never ticket content. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/domain/customfield/audit.go#entriesForCreated) (test: backend/internal/domain/audit/audit_searchable_test.go#TestSearchableKeys_EveryShownKeyHasASpelling)
19. A webhook's chat message layouts (#697) are shown as `message_layouts`, one text of event and field names (for example `ticket.created=subject|priority,holder`), enum words an administrator picked from a fixed list. (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/server/credentials_audit.go#webhookState) (test: backend/internal/domain/audit/audit_allowlist_internal_test.go#TestRedact_CredentialKeysAreShown)
20. The single-sign-on entries show only flags and ids, never an address or a subject: `saml_subject_changed` and `oidc_subject_changed` (a binding changed or was cleared), `local_proof` (a SAML administrator relink the administrator confirmed with their help desk password, entry `saml_relinked`), `domain_exempt` (whether an administrator is exempt from the allowed-domain list, on `user.domain_exemption_changed` and on the role change that drops it) and `email_release_reason` (a fixed word, `upgrade_case_twin`, written by migration 000090 for a deleted account that shared an address with another row). (src: backend/internal/domain/audit/audit.go#shownKeys) (src: backend/internal/domain/user/federation.go#Service.ClearSSOBinding) (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_LocalProofIsShown) (test: backend/internal/domain/audit/audit_role_changed_test.go#TestDomainExemption_KeyIsShown) (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_AccountReplacementKeysAreShown)

## Edge cases

1. A free-text field or an undecided field is left out of `Redact`'s output, not shown as a placeholder. (test: backend/internal/domain/audit/audit_redact_test.go#TestRedact_FreeTextAndUndecidedFieldsAreLeftOut)
2. A text search with no date range does not look in the details, and says so in `DetailsSkippedReason`. (src: backend/internal/domain/audit/audit.go#Filter.DetailsSkippedReason) (test: backend/internal/database/auditstore/diffrange_test.go#TestSearch_ChangeDetailsAreSearchedOnlyInsideADateRange) (DB test)

## Who calls it

- Every domain package that writes an audit entry (the domain imports are listed by [[layering-and-dependencies]]).
- `backend/internal/database/auditstore/auditstore.go` implements `Store`.
- Eleven `backend/internal/server` files import the package: `handler_admin_audit.go`, `handler_auth.go`, `handler_me_sessions.go`, `credentials_audit.go`, `handler_admin_credentials.go`, `handler_admin_email_templates.go`, `handler_admin_sso.go`, `handler_site_icon.go`, `handler_tickets.go`, `routes.go` and `server.go`. `handler_admin_audit.go` and `handler_tickets.go` call `Redact` before a diff leaves the server. `internal/mcp/server.go` imports it and sets the MCP door.
- Twelve store packages import it: `adminstore`, `atreststore`, `auditstore`, `authstore`, `connectionstore`, `customfieldstore`, `emailtemplatestore`, `groupstore`, `passwordresetstore`, `siteiconstore`, `txrunner` and `userstore`; so does `internal/testutil/txrunner.go`.
- Domain packages that write entries: `admin`, `category`, `connection`, `customfield`, `emailtemplate`, `group`, `passwordreset`, `siteicon`, `sla`, `ticket` (the copy-recipient files `cc_service.go` and `cc_convert.go` among them) and `user`.
- `backend/cmd/server/main.go` (the `system` door on the root context), `backend/cmd/server/resetfactors.go` and `backend/cmd/server/unlock.go` (the `cli` door) import the package. `auditretention.go` does not; the retention sweep reaches `DeleteOlderThan` through a value passed to it (src: backend/internal/domain/audit/audit.go#Store).
- `backend/internal/middleware/provenance.go` imports the package and sets the door on each request's context, from the actor in one middleware and from a fixed door in the other (src: backend/internal/middleware/provenance.go#Provenance).

## Tests

- `backend/internal/domain/audit/audit_redact_test.go`, `audit_allowlist_internal_test.go`, `audit_searchable_test.go`, `audit_connection_test.go`, `audit_custom_field_changed_test.go`, `audit_catalogue_test.go` and `audit_role_changed_test.go`: the allow-list and the search keys, including the group and CTI node keys, the role-change keys, the domain-exemption flag (`TestDomainExemption_KeyIsShown`) and the relink proof flag (`TestRedact_LocalProofIsShown`).
- `backend/internal/domain/audit/details_search_test.go`: the date-range rules.
- `backend/internal/domain/audit/audit_json_test.go`: the JSON contract of an entry.
- `backend/internal/domain/audit/provenance_test.go`: `TestProvenance_ContextRoundTrip`.
- `backend/internal/domain/audit/audit_siteicon_test.go`: `TestRedact_SiteIconKeysAreShown` (the site-icon keys are not redacted).
- `backend/internal/domain/audit/audit_factor_change_test.go`: the factor-change keys (S1) are shown and searchable.
- `backend/internal/database/auditstore/`: the provenance, purge and search tests (Postgres).

## Chapters it serves

- [[audit]]: the audit trail and the admin audit view.
- [[data-audit]] for the `audit_log` table.
- [[mcp-connections]] for the credential provenance an MCP write records.
- [[adr-0026-audit-access-retention-provenance]] for the access, retention and provenance decisions.
- [[adr-0003-atomic-takes-audit-store]] for why an entry is written in the change's transaction.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked

## Open questions

> [!question] The `Store` comment says implementations "must not return errors for individual entry failures — log and continue". `Store.Create` does return an error, and the email template store writes its entry in the change's transaction and fails the change when the entry fails (test: backend/internal/database/emailtemplatestore/emailtemplatestore_test.go#TestApply_AFailedAuditWriteRollsTheChangeBack). Which rule is meant? (src: backend/internal/domain/audit/audit.go#Store)

> [!question] Rule 10: `Store.Create` discards the encode errors. The project rule is to return errors, not to swallow them (`.claude/CLAUDE.md`, "Error handling"). Confirm whether the discard is intended. (doc: .claude/CLAUDE.md, section "Error handling")
