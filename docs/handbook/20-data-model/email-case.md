---
title: Email addresses ignore case
type: note
area: data-model
owner_area: data
status: draft
verified_at: 8d561888dc32bf10a1a280f5a60c26cc151889e2
reviewed_by: ""
code_sources:
  - backend/internal/database/migrations/000090_email_lower_case.up.sql
  - backend/internal/database/migrations/000090_email_lower_case.down.sql
  - backend/internal/database/migrate.go
  - backend/cmd/server/emailtwins.go
  - backend/cmd/server/emailtwins_fix.go
  - backend/internal/domain/audit/audit.go
  - backend/cmd/server/main.go
  - backend/cmd/server/args.go
  - backend/internal/domain/user/user.go
  - backend/internal/domain/user/service.go
  - backend/internal/domain/user/federation.go
  - backend/internal/domain/passwordreset/service.go
  - backend/internal/domain/registration/service.go
  - backend/internal/domain/ticket/cc.go
  - backend/internal/domain/ticket/cc_convert.go
  - backend/internal/domain/ticket/guesttoken.go
  - backend/internal/domain/ticket/service.go
  - backend/internal/domain/ticket/create.go
  - backend/internal/server/handler_admin_users.go
  - backend/internal/server/handler_tickets.go
  - backend/internal/server/handler_guest.go
  - backend/internal/server/handler_auth.go
  - backend/internal/server/notify/staff.go
  - backend/internal/database/userstore/userstore.go
  - backend/queries/users.sql
  - backend/queries/guest_tokens.sql
  - backend/queries/pending_registrations.sql
design_sections:
  - User Management (Admin)
  - Who may be linked to a single sign-on identity
migrations: ["000001", "000011", "000079", "000090"]
openapi_tags: ["Admin: Users", "Tickets", "Authentication"]
aliases: [email case, users_email_lower, email-twins, lower-case addresses]
---
# Email addresses ignore case

`Boss@Example.com` and `boss@example.com` are one address (owner ruling, 2026-12). Every address is stored in lower case, the schema refuses any other spelling, and the unique index on `users.email` therefore makes an address unique ignoring case across every account, deleted ones included. Every door that takes an address lower-cases what it is given and asks for the lower-case form. This note records the rule, the migration that put it in place (000090), the pre-upgrade command that shows what the migration will do, every door that takes an address, and what an upgrade and a rollback do.

**Spec:** `DESIGN.md`, section "User Management (Admin)" (the paragraph "Email addresses ignore case" and the Delete bullet) and "Who may be linked to a single sign-on identity". This note maps the spec to the code and states what a rebuilder needs. DESIGN.md wins on conflict.

## Scope

In: the column and its rules; `ValidateEmail`; migration 000090 and the Go check that runs before it; `server email-twins`; each door that takes an address; uniqueness across deleted accounts; the upgrade and the rollback.

Out: the account-link rule that decides what happens to an address a subject arrives with ([[sso-shared-signin]]); the table columns in full ([[data-identity-and-sessions#users]]); how the console commands run ([[cli-subcommands]]); the upgrade procedure ([[upgrade-and-rollback]]); the migration list ([[migration-history]]).

## Concepts

- **Stored form**: the lower-case, trimmed address `ValidateEmail` returns. The database refuses anything else in `users.email`. (src: backend/internal/domain/user/user.go#ValidateEmail)
- **Twin**: two rows whose addresses differ only in capitals. A **live twin** pair has two rows with `deleted_at` null (a disabled account is live); a **deleted twin** has a deleted row beside another row.
- **Retire** (release): change a deleted row's address to `deleted-<its id>@invalid` and clear its SAML and OIDC subjects, so another account can have the address. The row keeps its id and everything that points at it. (src: backend/queries/users.sql:1088)

## Data

| Table | Role here (reads, writes, which columns) | Data note |
|---|---|---|
| `users` | `email TEXT NOT NULL UNIQUE` (constraint `users_email_key`, migration 000001), plus the CHECK `users_email_lower`: `email = lower(email)` (migration 000090). Deleted rows hold an address like any other. `email-twins rename` sets `email` and `updated_at` of one row; `email-twins retire` marks one row deleted (rules 35 and 36) | [[data-identity-and-sessions#users]] |
| `ticket_ccs` | `email` carries `CHECK (email = lower(email) AND octet_length(email) <= 254)`; the partial index `ticket_ccs_email_only` serves email-only rows (migration 000079) | [[data-tickets#ticket_ccs]] |
| `ticket_cc_optouts` | `email` carries `CHECK (email = lower(email))` (migration 000079) | [[data-tickets]] |
| `pending_registrations` | unique index `pending_registrations_email_idx` on `lower(email)` (migration 000011), so a repeat signup in other capitals is the same row | [[data-identity-and-sessions#pending_registrations]] |
| `tickets` | `guest_email` has no case rule in the schema: a ticket created before 1.3.0 may hold the capitals a guest typed; new guest addresses are stored lower case. Every comparison of it ignores case | [[data-tickets]] |
| `audit_log` | migration 000090 writes `email_released` entries, one per retired deleted twin; `email-twins rename` and `retire` write the entries of rule 37 | [[data-audit]] |

(src: backend/internal/database/migrations/000001_init.up.sql:12) (src: backend/internal/database/migrations/000079_ticket_ccs.up.sql:8) (src: backend/internal/database/migrations/000011_pending_registrations.up.sql:11) (src: backend/cmd/server/emailtwins_fix.go#renameTwin) (src: backend/cmd/server/emailtwins_fix.go#retireTwin)

## Rules

### The rule and the one validator

1. Every address stored in `users.email` is lower case: the CHECK `users_email_lower` (`email = lower(email)`) refuses any other spelling, whoever writes it. It is the last statement of migration 000090. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_SchemaRefusesAMixedCaseAddress)
2. Because `users.email` is unique over every row and holds only lower case, an address is unique ignoring case over every account, deleted ones included, and an insert that forgot to lower-case is refused by the schema rather than stored as a twin. (src: backend/internal/database/migrations/000001_init.up.sql:12) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_UniqueIgnoringCaseOverDeletedRows) (test: backend/internal/database/userstore/email_case_test.go#TestUserEmailDoors_StoreLookupsLowerTheInput)
3. `ValidateEmail(s)` is the one function that turns typed text into the stored form. It trims; refuses an empty string; refuses any non-ASCII byte; parses with the standard mail-address parser; refuses a display name and an empty address; refuses an address whose quoted local part needs its quotation marks (the result must parse back to itself); and returns the parsed address lower-cased, so angle brackets and needless quotes are gone and the whole address, local part included, is lower case. Every refusal wraps `ErrValidation`. (src: backend/internal/domain/user/user.go#ValidateEmail) (test: backend/internal/domain/user/email_validation_test.go#TestValidateEmail) (test: backend/internal/domain/user/email_ascii_test.go#TestValidateEmail_RefusesNonASCII)
4. `User.Validate` keeps the parsed form, so a user built through `newUser` always carries the stored form, and a create with an address in capitals stores it lower case. (src: backend/internal/domain/user/user.go#User.Validate) (src: backend/internal/domain/user/service.go#Service.newUser)
5. Every store lookup by address lowers its parameter in SQL (`email = lower($1)`), so a caller that forgets to lower-case is still right, and uses the unique index `users_email_key` (no sequential scan). (src: backend/queries/users.sql:42) (src: backend/queries/users.sql:53) (src: backend/queries/users.sql:672) (src: backend/queries/users.sql:1000) (test: backend/internal/database/userstore/email_case_test.go#TestUserEmailDoors_LookupsUseTheIndex)

### Every door that takes an address

6. **Password sign-in.** `verifyPassword` trims and lower-cases the typed address, refuses an address holding a NUL as a miss (with the dummy hash spent), and looks the account up with `GetByEmail` (live, not a service account). The sign-in budget key is the SHA-256 of the same lower-cased, trimmed address, so no capitalisation or padding variant buys a fresh budget. (src: backend/internal/domain/user/service.go#Service.verifyPassword) (src: backend/internal/server/handler_auth.go#loginRateKey) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_PasswordSignInInAnyCapitals)
7. **Forgot password.** `Request` validates the typed address (a string that is not an address queues nothing and the answer is the same) and queues the event with the stored form; `Send` finds the account with `GetByEmail`. The mail goes to the lower-case address. (src: backend/internal/domain/passwordreset/service.go#Service.Request) (src: backend/internal/domain/passwordreset/service.go#Service.Send) (test: backend/internal/server/handler_password_reset_test.go#TestForgotPassword_MatchesTheAddressInAnyCase)
8. **Signup.** `Register` validates, then asks `EmailIsTaken`, which counts deleted rows and compares `email = lower($1)`. A taken address (in any capitals) is answered like a new one (`202`), writes the same pending row and mails nothing. The pending row is unique on `lower(email)`. (src: backend/internal/domain/registration/service.go#Service.Register) (src: backend/queries/users.sql:53) (src: backend/queries/pending_registrations.sql:11) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_SignupForAnExistingAddressInOtherCapitalsMailsNothing)
9. **Administrator create.** `CreateByAdmin` builds the user through `newUser` (stored form) and creates it with `CreateReleasingDeleted`, which first retires any deleted account holding the address (the match is on the lower-cased address). A live holder in any capitals makes the create fail on the unique index, answered `409 email_taken`. (src: backend/internal/domain/user/service.go#Service.CreateByAdmin) (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_AdminCreateInOtherCapitalsIsEmailTaken) (test: backend/internal/database/userstore/admin_create_replaces_deleted_test.go#TestAdminCreate_AddressInOtherCapitalsIsTheSameAddress)
10. **Administrator rename** (`PATCH /admin/users/{id}`). An address that equals the account's own ignoring case and surrounding space is no change (an account stored before addresses had to be ASCII may still be renamed or given a role). Otherwise the address is validated, and unless it equals the lower-cased stored address `EmailIsTaken` is asked: taken is `409 email_taken`. The value written is the stored form, and a unique-index collision at the write is also `ErrEmailTaken`. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser) (src: backend/internal/database/userstore/userstore.go#Store.UpdateProfile) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_AdminRenameOntoAnotherAccountsAddressInOtherCapitalsIsEmailTaken) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_AdminRenameToOwnAddressInOtherCapitalsIsOK)
11. **Single sign-on** (first sign-in, link, adopt, relink, recreate, and the refresh of a known subject). The address the provider sends is validated into the stored form; the holder is looked up with `GetByEmailAnyState` (`email = lower($1)`, any state); the link and adopt statements compare `email = lower(...)` again at the write; a known subject whose address differs only in case is no change; one whose new address is another account's in any capitals is `email_taken` and nothing is written. (src: backend/internal/domain/user/service.go#Service.upsertSAMLOnce) (src: backend/internal/domain/user/service.go#Service.upsertOIDCOnce) (src: backend/internal/domain/user/federation.go#Service.syncKnownIdentity) (src: backend/queries/users.sql:991) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_AddressInOtherCapitalsIsTheSameAddress) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_KnownSubjectOntoAnotherAccountsAddressInOtherCapitals) (test: backend/internal/database/userstore/saml_signin_test.go#TestSAMLSignIn_KnownSubjectAddressInOtherCapitalsIsNoChange) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_KnownSubjectAddressInOtherCapitalsIsNoChange)
12. **Filing for someone** (`reporter_email`, REST `POST /tickets` and MCP `create_ticket`, which resolve it the same way). The typed address is validated into the stored form, then `LookupRequesterByEmail` (`email = lower(...)`, live, enabled, not a service account) finds an account; with none, the ticket is a guest ticket with the stored-form address, subject to guest submission being on while email is on (#858: with email off the switch is not read and the ticket is filed with no link). A service account naming its own address in any capitals files for itself. (src: backend/internal/server/handler_tickets.go#Server.ResolveOnBehalf) (src: backend/queries/users.sql:672) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_TypedAddressIsAGuestTicket) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_TypedAddressOfAnAccountFilesForTheAccount) (test: backend/internal/server/on_behalf_self_test.go#TestResolveOnBehalf_AServiceAccountNamingItsOwnAddressFilesForItself) (test: backend/internal/database/userstore/lookup_requesters_test.go#TestLookupRequesterByEmail_AnyCaseOfTheInput)
13. **Guest tickets.** A new ticket's guest address is validated into the stored form unless it is copied unchanged from the ticket it follows up (a ticket stored before addresses had to be ASCII must still be followed up). Guest matching ignores case: the re-request lookup compares `lower(guest_email) = lower($2)` after validating the typed address, and `sameGuest` compares by ASCII case alone (not Unicode folding, which would make look-alike addresses the same person). (src: backend/internal/domain/ticket/service.go#Service.create) (src: backend/queries/guest_tokens.sql:74) (src: backend/internal/domain/ticket/guesttoken.go#Service.GuestTicketIDFor) (src: backend/internal/server/handler_guest.go#sameGuest)
> [!question] No test against the database pins the capitals of the guest re-request lookup. `GuestTicketIDFor` validates the typed address but passes it on unchanged, so `lower(guest_email) = lower($2)` in `GetTicketIDByTrackingAndGuestEmail` is what matches it in any capitals, typed or stored. The service test (test: backend/internal/domain/ticket/guesttoken_test.go#TestGuestToken_ReRequestNeedsBothHalvesAndStillFindsAClosedTicket) runs against an in-memory store that compares with `strings.EqualFold`, so it pins the fake, not the query.
14. **Copies.** An address added as a copy is normalised by `normaliseCCAddress` (the stored form, at most 254 octets, no retired `.invalid` address); the table refuses anything not lower case; a typed copy of an account's address in other capitals is the account's row, not an email-only row beside it. The conversion of email-only rows when a person proves an address, and the resend lookup, compare ignoring case. (src: backend/internal/domain/ticket/cc.go#normaliseCCAddress) (src: backend/internal/domain/ticket/cc_convert.go#ccConvertible) (src: backend/internal/domain/ticket/guesttoken.go#Service.CCLinkTargetFor) (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_CopyAddInOtherCapitalsLinksTheAccount)
15. **Staff mail.** The staff notification fan-out compares addresses lower-cased and trimmed to send one mail per address. (src: backend/internal/server/notify/staff.go#normalAddress)
> [!question] No test pins the lower-casing in `normalAddress` in particular; it is read from the helper.
16. **Console commands.** `unlock` and `reset-factors` trim and lower-case the typed address and look the account up with `GetByEmail`, so any capitals find it. (src: backend/cmd/server/unlock.go#unlock) (src: backend/cmd/server/resetfactors.go#resetFactors) (test: backend/cmd/server/unlock_test.go#TestConsoleCommands_FindTheAccountInAnyCapitals)
17. **Search.** The admin users list and the ticket and audit searches match an address by case-insensitive substring (`ILIKE`). That is a search, not an identity lookup. (src: backend/queries/users.sql:620) (src: backend/queries/audit.sql:38) (src: backend/queries/tickets.sql:528) (test: backend/internal/server/handler_admin_users_paging_test.go#TestAdminUsers_SearchMatchesNameOrEmailIgnoringCase)

### Uniqueness stays across deleted accounts

18. A deleted account keeps its address: it still holds the unique value, `GetByEmail` hides it (right for signing in), and `EmailIsTaken` does not (right for "can this be registered"). So signup and guest submission treat the address as taken. (src: backend/queries/users.sql:53) (src: backend/queries/users.sql:42) (spec: DESIGN.md, section "User Management (Admin)")
19. A deleted account's address is released only in these ways, each in the same transaction that creates the new account: an administrator creating an account over it (any kind of deleted account); a SAML or OIDC sign-in by the person whose deleted account that provider created ([[sso-shared-signin]]); and migration 000090, for a deleted row that shares an address with another row. Each release changes the old row's address to `deleted-<id>@invalid` and clears both its subjects. (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (src: backend/queries/users.sql:1088) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:33)
20. The create statements that release an address match the lower-cased address, and a live holder in any capitals refuses the create. Two creates racing for one deleted address end with exactly one live account: the loser's release matches nothing and its insert meets the winner's row, a unique violation that the caller reports as taken, never a fault. (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ConcurrentSignInsAfterDeleteMakeOneAccount)

### Migration 000090

21. Migration 000090 runs in this order, in one transaction. (1) It raises an exception, changing nothing, when two live accounts (a disabled account is live) hold one address in different capitals: "migration 000090: N email address(es) are held by more than one live account, differing only in capitals. Run "server email-twins" to list them ... Nothing was changed." (2) It retires every deleted row that shares an address, ignoring case, with another row that ranks before it. (3) It lower-cases every other address. (4) It adds the CHECK. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:22) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RefusesLiveTwins)
22. The row that keeps an address is chosen by this order: the live row first; then the row stored exactly in lower case; then a row SAML did not create (empty `saml_subject`); then the oldest `created_at`; then the lower `id`. Every deleted row ranked after it is retired. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:38) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RetiresDeletedTwinsAndAuditsEach)
23. Each retired row gets one audit entry: entity type `user`, entity the retired row, action `email_released`, no actor, no `via`, and `after` holding exactly `replaced_by_user_id` (the row that keeps the address) and `email_release_reason` `upgrade_case_twin`. No address and no subject is written. A row that keeps its address gets no entry. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:49) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_RetiresDeletedTwinsAndAuditsEach)
24. Lower-casing every other address changes the address only: `updated_at` is not touched and nothing is audited, because nobody changed the account. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:55) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_LowerCasesLegacyAddresses)
25. The server checks for live twins in Go before it hands the database to the migrator. When the database is below version 90 and the build carries 90 or later, `refuseLiveEmailTwins` counts the addresses held by more than one live account (it reads only `users.email` and `users.deleted_at`, which exist at every schema version) and returns the same message as step 21 (1). The refusal comes before golang-migrate writes a version, so the schema stays at the version it was at and is not dirty, and the server exits. A database with no `users` table (SQLSTATE 42P01) passes. The check does not run for a build whose newest migration is below 90, or for a database already at 90. (src: backend/internal/database/migrate.go#refuseLiveEmailTwins) (src: backend/internal/database/migrate.go#migrateReport) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_TwinCheckOnlyWhen090IsPending) (test: backend/internal/database/migrate_twins_test.go#TestMigrate_DeletedTwinsDoNotBlock)
26. The SQL check inside the migration is the belt for a runner that skips the Go check (a database migrated by another tool): it fails with an SQL error and the usual dirty-database recipe applies, at version 89. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:22) (doc: docs/upgrade-notes-1.3.0.md, section "Email addresses ignore case (From 1.2)")
27. The down migration drops the CHECK and nothing else. Addresses stay lower case, the original spellings are kept nowhere, and retired twins stay retired (their `email_released` entries say so). Restoring the pre-upgrade backup is the only way to get the old spellings back. Releases before this one lower-case their input at every door, so they handle lower-case rows. (src: backend/internal/database/migrations/000090_email_lower_case.down.sql:6) (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_DownDropsOnlyTheRule)

### `server email-twins`

28. `email-twins` is one of the server's console subcommands. With no argument it is the listing of rules 29 to 31: read-only, it never migrates, and reads only columns that exist at every schema version, so the new image runs it against the old database before the upgrade. (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/args.go#serverSubcommands) (src: backend/cmd/server/emailtwins_fix.go#emailTwinsCommand) (test: backend/cmd/server/emailtwins_test.go#TestServerArgs_EmailTwinsIsACommand)
29. It lists every row whose address is shared, ignoring case, with another row (live or deleted), ordered by the lower-cased address and then by the migration's own rank. For each group it prints a blank line and the lower-cased address, then one line per row: the id, the stored address (padded to 30), `live` or `deleted`, the role (padded to 8), `created YYYY-MM-DD`, `SAML-created: yes|no`, and `-> keep`, `-> retire` or `-> BLOCKS UPGRADE`. A deleted row ranked first in a group with no live row is `keep`; any other deleted row is `retire`; a live row in a group with more than one live row is `BLOCKS UPGRADE`; any other live row is `keep`. (src: backend/cmd/server/emailtwins.go#twinRows) (src: backend/cmd/server/emailtwins.go#emailTwins) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_DeletedTwinsDoNotBlock)
30. The output starts with an explanation line ("Accounts that hold one address in different capitals. Migration 000090 keeps the first row of each group, retires the deleted rows after it ..."), then the groups, then "N groups, M blocks the upgrade." Under each blocking row it prints the two commands for that id, `email-twins rename <id> <new-address>` and `email-twins retire <id>`, and when a group blocks it prints the instruction to give one account of each blocking group another address, or delete the one not wanted, and run it again. With no twins it prints one line that starts "no twins:" (a database already at 90 prints it too, because the schema refuses twins). Last, when there are any, it prints a line counting addresses that contain characters outside ASCII, because Postgres `lower()` follows the database locale and Go's does not. (src: backend/cmd/server/emailtwins.go#emailTwins) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_NoneExitsZero) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsList_NamesTheCommandsForEachBlockingAccount)
31. The exit status is `1` while any group holds more than one live account (the upgrade would be refused), `0` otherwise, and `2` when the command itself fails (it logs an `email-twins` error line). A script can gate the upgrade on it. (src: backend/cmd/server/main.go#main) (src: backend/cmd/server/emailtwins.go#emailTwins) (test: backend/cmd/server/emailtwins_test.go#TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo)
32. The operator resolves a blocking pair with `email-twins rename` or `email-twins retire` (rules 33 to 38), or with the web UI of the version that is running: rename one account, or delete the one not wanted (it then becomes a deleted twin, which the migration retires). Nothing merges or deletes a live account for them, and no option picks "the older" or "the lower-case" account. (src: backend/cmd/server/emailtwins_fix.go#emailTwinsCommand) (doc: docs/upgrade-notes-1.3.0.md, section "Email addresses ignore case (From 1.2)")
33. `email-twins rename <user-id> <new-address> [--confirm]` and `email-twins retire <user-id> [--confirm]` each act on the one account whose id is named, in one transaction. Each is a dry run unless `--confirm` is given: the work is done and rolled back, so what the dry run reports, counts included, is what `--confirm` does. Each exits 0 on success or a dry run and 2 on a usage mistake, a refusal or a failure, never 1. (src: backend/cmd/server/emailtwins_fix.go#emailTwinsCommand) (src: backend/cmd/server/emailtwins_fix.go#inPlan) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsRename_DryRunThenConfirm) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsRetire_DryRunThenConfirm)
34. Each refuses an account that is not one of a pair, meaning a live account and another live account holding the same address ignoring case: "account <id> is not one of a pair that blocks the upgrade; nothing to do". A deleted account is refused earlier, with its own message ("is deleted" for `rename`, "is already deleted" for `retire`). The pair check runs in the same transaction as the write and locks the live holders of the address, so a rename or delete of the twin that has not committed yet is waited for. They are therefore no general rename or delete, a pair that is already resolved is refused, and on a database already at 000090, where the schema refuses a pair, every live account is refused and nothing changes. (src: backend/cmd/server/emailtwins_fix.go#requireTwin) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsFix_RefuseEverythingAt90) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsFix_TheTwinIsLockedNotJustRead)
35. `rename` validates the new address with `ValidateEmail` (so it is stored lower case), refuses an address that any account holds in any capitals, deleted accounts and the account itself included, and refuses a deleted account. It changes `email` and `updated_at` of that row only: sessions, keys, credentials and tickets stay, and the other account of the pair is not touched. (src: backend/cmd/server/emailtwins_fix.go#renameTwin) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsRename_Refusals) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsRename_DryRunThenConfirm)
36. `retire` deletes the account as the administrator's Delete does: the row, its tickets and its history stay, it stops authenticating, its sessions, API keys, MCP connections and pending approvals are deleted, its open tickets return to the queue and it stops following them, and the last administrator and a service account are refused. It is a second implementation of the web delete, written in SQL that also runs on a 1.2 schema (000021), and `TestEmailTwinsRetire_LeavesWhatTheWebDeleteLeaves` runs the web delete on one account and `retire` on another at schema 89 and compares what they leave (selected columns of the account row, the counts of what it held, the state of its tickets and follows, and the actions audited on the account and its tickets, leaving out the console's own `account_deleted` entry), so a step the web learns and `retire` does not is caught. Both commands are tested at schemas 21 and 89. No webhook or staff mail goes out for the returned tickets, because no server is running. (src: backend/cmd/server/emailtwins_fix.go#retireTwin) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsRetire_LeavesWhatTheWebDeleteLeaves) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsRetire_DryRunThenConfirm)
37. Their audit entries have no actor, the door `cli`, and never hold an account's address or display name. Besides ids, counts and flags, the `email_changed`, `account_deleted`, `unassigned` and `unfollowed` entries carry the console's fixed fields (`actor` `server console`, `source` `cli`, `os_user` and `host`), and the revocation entries carry the fixed reason `deleted`: `rename` writes `email_changed` (with the flag `email_changed`); `retire` writes `account_deleted` (counts of sessions ended, keys and connections revoked and tickets returned to the queue), `api_keys_revoked` and `connections_revoked` when there were any, and `unassigned` and `unfollowed` entries on the tickets. The admin audit view shows the keys `email_changed` and `tickets_unassigned`. (src: backend/cmd/server/emailtwins_fix.go#writeEntry) (src: backend/internal/domain/audit/audit.go#shownKeys) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwinsRetire_DryRunThenConfirm) (test: backend/internal/domain/audit/audit_console_delete_test.go#TestRedact_ConsoleAccountChangeKeysAreShown)
38. Text read from the database (an address, a display name) is printed escaped, so a name with a newline or an escape sequence can neither move the operator's cursor nor forge a line of the report. (src: backend/cmd/server/emailtwins.go#escaped) (test: backend/cmd/server/emailtwins_fix_test.go#TestEmailTwins_StoredTextCannotMoveTheTerminal)

## Edge cases

1. Two live accounts `Boss@Example.com` and `boss@example.com`: the upgrade refuses before touching the schema; the database stays at 89 and not dirty; no row is changed. (test: backend/internal/database/migrate_twins_test.go#TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything)
2. A deleted twin beside a live account: not counted, the deleted row is retired. (test: backend/internal/database/migrate_twins_test.go#TestMigrate_DeletedTwinsDoNotBlock)
3. A legacy `Boss@Example.com` with no twin: lower-cased, nothing else changes, no audit entry, `updated_at` unchanged. (test: backend/internal/database/migration_000090_email_lower_case_test.go#TestMigration090_LowerCasesLegacyAddresses)
4. A legacy administrator stored as `Boss@Example.com` and a federated account whose address later changes to `boss@example.com`: before 000090 they were two addresses to the unique index; after it the legacy row is lower case, the sync is `ErrEmailTaken`, and exactly one live row holds the address. (test: backend/internal/database/migration_000090_n1_test.go#TestMigration090_N1FromLegacyData)
5. An address typed `  STAFF@TEST.LOCAL ` signs in. (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_PasswordSignInInAnyCapitals)
6. A signup for an existing address in other capitals answers `202`, mails nothing and makes no second account. (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_SignupForAnExistingAddressInOtherCapitalsMailsNothing)
7. Renaming an account to its own address in other capitals is no change and the rest of the patch applies. (test: backend/internal/server/handler_email_case_test.go#TestEmailCase_AdminRenameToOwnAddressInOtherCapitalsIsOK)
8. An address with a non-ASCII byte is refused by `ValidateEmail`: a new account, a typed `reporter_email` or a copy is `400`, and a first single sign-on sign-in is `invalid_email`; a reset request queues nothing and is answered like any other address. An account that already holds one can still be renamed or given a role, and a known OIDC subject at such an address signs in with its domain compared in the `xn--` form. (test: backend/internal/server/email_ascii_test.go#TestTypedEmailRoutes_RefuseANonASCIIEmail) (test: backend/internal/server/email_ascii_test.go#TestAdminEdit_ExistingNonASCIIAccount) (test: backend/internal/server/email_ascii_test.go#TestForgotPassword_NonASCIIAddressAnswersLikeAnyOther) (test: backend/internal/server/email_ascii_test.go#TestOIDC_ExistingNonASCIIDomainAccountSignsInWithTheXNForm)
9. On 1.2 an account written before 1.2.0 with capitals could not sign in with its password, reset it or be unlocked (those lookups compared exactly while the input was lower-cased); after migration 000090 it can. (doc: docs/upgrade-notes-1.3.0.md, section "Email addresses ignore case (From 1.2)") (spec: DESIGN.md, section "User Management (Admin)")
> [!question] No test pins edge case 9 in its 1.2 half; it is the upgrade notes' statement about the previous release.

## Flows

```mermaid
flowchart TD
  A[Start: version < 90 and build >= 90] --> B{Two live accounts share an address ignoring case?}
  B -- yes --> X[refuseLiveEmailTwins: server exits, schema unchanged, not dirty]
  B -- no --> C[golang-migrate runs 000090 in one transaction]
  C --> D[Retire deleted twins, audit email_released]
  D --> E[Lower-case every other address]
  E --> F[Add CHECK users_email_lower]
```

Caption: The upgrade across migration 000090. (src: backend/internal/database/migrate.go#migrateReport) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:22)

```mermaid
sequenceDiagram
  participant O as Operator
  participant C as server email-twins
  participant D as Database (old schema)
  O->>C: run with the new image
  C->>D: read users (columns present at every version)
  C-->>O: groups, keep, retire, BLOCKS UPGRADE
  alt exit 1
    O->>O: email-twins rename or retire one account of each blocking group (a dry run, then --confirm), run again
  else exit 0
    O->>O: upgrade
  end
```

Caption: The pre-upgrade check and its resolution. (src: backend/cmd/server/emailtwins.go#emailTwins) (src: backend/cmd/server/emailtwins_fix.go#emailTwinsCommand)

## Interfaces

### REST

Not a route of its own. The doors that apply the rule are listed in rules 6 to 17; the routes are in [[route-map]]. The refusal for a taken address is `409 email_taken`; a malformed address is `400 bad_request`. (src: backend/internal/server/respond.go#handleError)

### MCP tools

`create_ticket` with `reporter_email` resolves the address as REST does (rule 12) ([[mcp-tools]]).

### UI

Admin → Users: the New user form and the edit form show the lower-case address after a save; no other screen is specific to this rule. (src: backend/internal/server/handler_admin_users.go#Server.handleUpdateUser)

## Configuration

No setting and no environment variable. The command is `server email-twins` (in the published image `/app/server email-twins`), run as `docker compose run --rm --no-deps app email-twins`, and `email-twins rename <user-id> <new-address>` and `email-twins retire <user-id>` the same way (a dry run until `--confirm` is added). ([[cli-subcommands]])

## Events and audit

`email_released` (entity type `user`) is written by migration 000090 with `email_release_reason: upgrade_case_twin`, and by the create paths that retire a deleted address, with `replaced_by_user_id` and an actor ([[sso-shared-signin]]). No outbox event. (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:49)

`email-twins rename` and `email-twins retire` write `email_changed`, `account_deleted` and the other entries of rule 37, with no actor and the door `cli`. (src: backend/cmd/server/emailtwins_fix.go#writeEntry)

## Security notes

- Case-insensitive identity closes the twin-account route: `Boss@Example.com` cannot be created beside `boss@example.com`, and an SSO or reporter lookup cannot land on a different account for the same mailbox.
- The `.invalid` retired address cannot receive mail and is refused as a copy address, so a retired row cannot be reached by mail. (src: backend/internal/domain/ticket/cc.go#normaliseCCAddress)
- An address lookup that misses is made to cost the same as one that hits, so lower-casing adds no enumeration oracle. (src: backend/internal/domain/user/service.go#Service.verifyPassword)

## Tests that pin it

- `backend/internal/database/migration_000090_email_lower_case_test.go`, `migration_000090_n1_test.go`, `migrate_twins_test.go`: the migration and the Go check.
- `backend/cmd/server/emailtwins_test.go`: the command's output and exit status.
- `backend/cmd/server/emailtwins_fix_test.go`: `rename` and `retire`: the dry run, the refusals (also at 000090), the parity of `retire` with the web delete at schema 89, the audit entries, the escaping, and the resolution before the upgrade at schemas 21 and 89.
- `backend/internal/domain/audit/audit_console_delete_test.go`: the audit view shows `email_changed` and `tickets_unassigned`.
- `backend/internal/database/userstore/email_case_test.go`: every store lookup lower-cases and uses the index.
- `backend/internal/server/handler_email_case_test.go`: the HTTP doors.
- `backend/internal/database/userstore/saml_signin_test.go`, `oidc_signin_test.go`: the SSO doors.

## Rebuild checklist

- [ ] C1 tables listed and linked
- [ ] C2 routes: none of its own; doors listed
- [ ] C3 MCP twin: `create_ticket` listed
- [ ] C4 no settings or environment variables
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 audit actions `email_released`, `email_changed`, `account_deleted` listed
- [ ] C7 UI: stated
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: none specific
- [ ] C10 open questions flagged
- [ ] C11 facts stated, not only cited
- [ ] `ValidateEmail` is the only way typed text becomes a stored address
- [ ] The CHECK is added last, after the twin check, the retirement and the lower-casing
- [ ] The Go twin check runs before the migrator writes a version
- [ ] `email-twins` exits 1 only when a live pair blocks
- [ ] `email-twins rename` and `retire` are a dry run unless `--confirm`, refuse any account that is not one of a live pair, and write audit entries that hold no account's address or display name

## Open questions

> [!question] DESIGN.md ("User Management (Admin)", "Email addresses ignore case") says "Guest addresses on tickets are stored as typed." The code validates a new ticket's guest address into the stored lower-case form (`Service.create`), and a test asserts a typed `  New.Person@Example.test ` is stored as `new.person@example.test`. Only a ticket stored before 1.3.0 can hold the capitals a guest typed. This note states the code. (src: backend/internal/domain/ticket/service.go#Service.create) (test: backend/internal/server/handler_create_on_behalf_test.go#TestCreateTicket_OnBehalf_TypedAddressIsAGuestTicket)

> [!question] See the callouts under rules 13 and 15 and edge case 9 (behaviour read from the code with no test that pins its capitals).
