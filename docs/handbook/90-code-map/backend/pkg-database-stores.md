---
title: "Database store packages"
type: package
area: code-map
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
owner_area: backend
code_sources:
  - backend/internal/database/*store/**
  - backend/internal/database/txrunner/**
  - backend/internal/database/replyindex/**
design_sections: []
migrations: []
openapi_tags: []
aliases: [store packages, stores table, database stores]
---
# Database store packages

`backend/internal/database/*store` (23 packages), with the two packages that sit beside them, `txrunner` and `replyindex`

## Responsibility

Each store package is an adapter. It implements the persistence a domain package declares as an interface, by calling the generated queries in [[pkg-dbgen]], and it converts rows to domain types. A store holds no rule of its own that the domain does not already state. Apart from `cmd/server`, `txrunner` and `internal/testutil`, the packages that import both a domain package and `dbgen` are the store packages; this is the layering rule in [[layering-and-dependencies]] rule 4. Two packages sit beside the stores: `txrunner`, which runs the ticket and audit writes of one change in one transaction and the outbox, and `replyindex`, which prepares the reply-search index with hand-written SQL.

**Spec:** no DESIGN.md heading names these packages. The rules a store enforces are in the feature chapters linked from each row. DESIGN.md wins on conflict.

## Imports

- Allowed: `internal/dbgen` (every store), `internal/database` (the converters, the transaction helpers, and the secret store), `internal/database/dbretry` (retry), `internal/database/auditstore` (an audit row written in the same transaction), and the domain package whose interface the store implements. Three stores and `atreststore` also import `internal/atrest` (the sealing of stored values, see Rule 8) and `internal/domain/admin` for its secret keys and `ErrSecretKeyMissing`. A store also imports the other domain packages whose types its rows carry (the table lists them); it implements the interface of one. (src: backend/internal/database/txrunner/txrunner.go#Runner)
- Eleven store packages import `auditstore` (see the table), and `txrunner` imports `ticketstore` and `auditstore`. Besides `auditstore`, three store packages import another store package: `userstore` imports `sessionstore` (for `DecodeData`), `webauthnstore` imports `userstore` (for `CallerMayAddPasskey` and `EndOthersOnFirstFactor`), and `authstore` imports `userstore`. (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession)
- `ratelimitstore` and `reputationstore` implement interfaces of L2 packages (`internal/ratelimit`, `internal/reputation`) rather than of a domain package.
- Forbidden: `internal/server`, `internal/mcp` and `internal/middleware`, which the layering rule keeps out of L2 and out of the stores.

## The stores table

Columns: the store package (folder under `backend/internal/database/`); the constructor or constructors; the domain or L2 package it adapts (its non-test imports); the interface assertion found, where the code has one; and whether `cmd/server` builds it. Every row is a store package in the folder list. A "wired" row means `cmd/server/main.go` constructs it at start-up (`run`), directly or through a server option.

| Store | Constructors | Adapts (domain or L2 package) | Interface assertion found | Wired |
|---|---|---|---|---|
| `adminstore` | `New`, `NewWithDB`, and the method `WithKey` (the instance key for the secret settings) | `admin`, `audit`, `atrest` | comment only: "implements admin.Store, admin.ManyGetter and admin.SPPairStore" | yes |
| `auditstore` | `New`, and `NewWithPurgeBatchForTest` for a test | `audit` (used by `txrunner` and by stores that write audit rows) | none found | yes |
| `authstore` | `New`, `NewWithDB`, and the method `WithKey` (the instance key for webhook signing secrets) | `auth`, `user`, `notification`, `audit`, `admin`, `atrest` | none found | yes |
| `cannedresponsestore` | `New` | `cannedresponse` | none found | yes |
| `categorystore` | `New`, `NewWithDB` (audited archive, restore and delete run in their own transaction) | `category`, and `audit` through `auditstore` | none found | yes |
| `connectionstore` | `New(q)` (Store), `NewRunner(db)` (Runner) | `connection`, `audit` | none in non-test code (`contract_test.go` asserts `connection.Store` and `connection.Atomic`); a comment on the runner says it "is a connection.Atomic" | yes |
| `customfieldstore` | `New(q, db)` | `customfield`, `audit` | none found | yes |
| `emailtemplatestore` | `New`, `NewWithDB` | `emailtemplate`, `audit` | none found | yes |
| `groupstore` | `New`, `NewWithDB` (update and delete run in their own transaction) | `group`, `audit` (imported directly; the rows are written through `auditstore`) | none: a comment only, "Store implements group.Store", and `StaffScopeForUser` "is group.ScopeLoader" | yes |
| `outboxstore` | `New`, `NewWithDB(db)` | `notification` | `notification.Outbox`, `notification.Splitter`, `notification.HealthReader` | yes |
| `passwordresetstore` | `New`, `NewWithDB` | `passwordreset`, `user`, `connection`, `audit` | none found | yes |
| `ratelimitstore` | `New` | `internal/ratelimit` | none found | yes |
| `registrationstore` | `New` | `registration` | none found | yes |
| `reputationstore` | `New` | `internal/reputation` | `reputation.Store` | yes |
| `sessionstore` | `New(q, hashKey, blockKey, opts)`, and the method `Store.WithDB` (gives the store a `*sql.DB` to open its own transactions on) | `auth`, `user` | none found | yes |
| `setupstore` | `New(q, db)` | `admin`, `user` | none found | yes (as a server option) |
| `siteiconstore` | `New`, `NewWithDB(db)` | `siteicon`, `audit` | none found | yes (as a server option) |
| `slastore` | `New` | `sla`, `ticket` | none found | yes |
| `tagstore` | `New` | `tag` | none found | yes |
| `ticketstore` | `New`, `NewWithDB`, and the method `WithReplyLimits` (test-only: it sets the reply cap and timeout that `New` sets to `DefaultReplyCap` (2000) and `DefaultReplyTimeout` (5 s)) | `ticket`, `notification`, `report`, `user` (it no longer imports `group`) | `report.Store` | yes |
| `userstore` | `New`, `NewWithDB`, and the method `WithKey` (the instance key for TOTP secrets) | `user`, `audit`, `connection`, `webauthn`, `auth`, `admin`, `atrest` (and `sessionstore`, for `DecodeData`) | none found | yes |
| `atreststore` | functions `Open`, `Adopt`, `Rotate` and `Unseal`, each taking the `*sql.DB` and the key (`Rotate` takes the old and the new key; no constructor) | none: it reads and rewrites the stored values through `dbgen`, using `admin` for the secret keys, `atrest` for the sealing, and `auditstore` (with `audit`) for the audit entries it writes | none found | yes (`Open` at start-up in `cmd/server/main.go`; the other three in the `secrets` command) |
| `webauthnstore` | `New`, `NewWithDB` | `webauthn`, `user` (and `userstore`, for two of its helpers) | `webauthn.Store` | yes |

The count of rows is 23 (counted with `ls -d internal/database/*store`). Constructor lists come from the function names in each package. A constructor that takes a `*sql.DB` (`NewWithDB`, or a second argument) can open its own transaction; one that takes only the queries does not.

> [!question] Only four stores have an interface assertion in non-test code (`outboxstore`, `reputationstore`, `ticketstore`, `webauthnstore`), written as `var _` or a `_ X = (*Store)(nil)` line. The other stores satisfy their domain interface without a compile-time assertion; the compiler checks them where `cmd/server` passes them in. This note does not list which domain interface each unasserted store meets, because the wiring in `cmd/server` is the only place that shows it.

### Non-store packages

| Package | What it is | Wired |
|---|---|---|
| `txrunner` | `Runner` and `New(db, channels, wake)`: runs one change's writes (`ticketstore` and `auditstore` through the `ticket` and `audit` interfaces, plus notification changes) in one transaction and drives the outbox. It is a separate package because `ticketstore` imports `internal/database`. (src: backend/internal/database/txrunner/txrunner.go#New) | yes |
| `replyindex` | `Preparer` and `New(db, log)`: builds the reply-search index and its trigger with hand-written DDL. It runs hand-written DDL and `SET LOCAL` statements, and takes its own advisory lock (`LockKey`). It is not the only package outside `dbgen` that runs hand-written SQL: `atreststore` does too (see Security notes). (src: backend/internal/database/replyindex/replyindex.go#New) (src: backend/internal/database/replyindex/replyindex.go#LockKey) | yes (a background run and a command) |
| `dbretry` | the retry rule; see [[pkg-database]]. | used by two stores (`authstore`, `userstore`), `txrunner`, and `database.InTxRetry`, through which the other retried store writes go |

### Other exported symbols

The constants and types that callers and rebuilders need from the store packages. The values are the ones the code sets.

| Package | Symbol | What it is |
|---|---|---|
| `auditstore` | `ProvenanceFromContext` | Reads the audit provenance (via, credential kind, credential id) from a context (src: backend/internal/database/auditstore/auditstore.go#ProvenanceFromContext). |
| `authstore` | `WebhookConfig`, `WebhookDelivery`, `WebhookAttempt`, `WebhookDeliveryRecord` | The webhook row types the store returns (src: backend/internal/database/authstore/authstore.go#WebhookConfig) (src: backend/internal/database/authstore/authstore.go#WebhookDelivery) (src: backend/internal/database/authstore/authstore.go#WebhookAttempt) (src: backend/internal/database/authstore/authstore.go#WebhookDeliveryRecord). |
| `authstore` | `SecretUnreadableReason` | "Its signing secret cannot be read; set a new one", the paused reason of a hook whose secret does not open (src: backend/internal/database/authstore/authstore.go#SecretUnreadableReason). |
| `authstore` | `PausedReason` | "Its API key, or that key's owner, is no longer active", the paused reason of a hook whose key is inactive (src: backend/internal/database/authstore/authstore.go#PausedReason). |
| `authstore` | `WebhookHistoryLimit` | 25: deliveries kept per hook (src: backend/internal/database/authstore/authstore.go#WebhookHistoryLimit). |
| `authstore` | `WebhookConfig.MessageLayouts`, `WebhookConfig.LayoutsUnreadable` | The per-event message layouts of a chat hook (#697), read from `webhook_configs.message_layouts`. `MessageLayouts` is nil when the stored object is empty (every hook made before #697), and the hook then sends each event as its format's default. `LayoutsUnreadable` is set, and `MessageLayouts` left nil, when the stored value does not decode; unlike an unreadable filter that is not an error, so the hook still sends its default messages and the dispatcher logs it. Create and update marshal `MessageLayouts` and write it with the row (src: backend/internal/database/authstore/authstore.go#WebhookConfig.MessageLayouts) (src: backend/internal/database/authstore/authstore.go#WebhookConfig.LayoutsUnreadable) (test: backend/internal/database/database_test.go#TestAuthstore_WebhookMessageLayoutsRoundTrip) (test: backend/internal/database/database_test.go#TestAuthstore_UndecodableLayoutsReadAsDefault). |
| `ratelimitstore` | `SweepBatch` | 5000: how many expired rows one `DELETE` removes in the counter sweep (src: backend/internal/database/ratelimitstore/store.go#SweepBatch). |
| `setupstore` | `ErrAlreadyConfigured` | "setup has already been completed" (src: backend/internal/database/setupstore/setupstore.go#ErrAlreadyConfigured). |
| `setupstore` | `DefaultCategoryName` | "General": the first category's name when setup gives none (src: backend/internal/database/setupstore/setupstore.go#DefaultCategoryName). |
| `setupstore` | `FirstAdmin` | The type setup creates the first administrator from (src: backend/internal/database/setupstore/setupstore.go#FirstAdmin). |
| `ticketstore` | `CC` | An alias of `ticket.CCRecord` (src: backend/internal/database/ticketstore/ccs.go#CC). |
| `ticketstore` | `ErrNotFound`, `TicketNotFoundError` | The ticket not-found error, and the exact error `GetByID` and `GetByTrackingNumber` return for a missing ticket (src: backend/internal/database/ticketstore/ticketstore.go#ErrNotFound) (src: backend/internal/database/ticketstore/ticketstore.go#TicketNotFoundError). |
| `ticketstore` | `DefaultReplyCap`, `DefaultReplyTimeout` | 2000 replies and 5 s: the limits a reply search that includes replies runs under (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyCap) (src: backend/internal/database/ticketstore/ticketstore.go#DefaultReplyTimeout). |
| `ticketstore` | `IdempotencySweepBatch` | 5000: how many expired Idempotency-Key rows one `DELETE` removes (src: backend/internal/database/ticketstore/idempotency.go#IdempotencySweepBatch). |
| `userstore` | `ErrNotFound` | The not-found error for an account (src: backend/internal/database/userstore/userstore.go#ErrNotFound). |
| `sessionstore` | `DecodeData` | Decodes stored session data into `auth.SessionData` (src: backend/internal/database/sessionstore/sessionstore.go#DecodeData). |
| `replyindex` | `Ready`, `LockKey`, `NextRetry`, `Result` | `Ready` reports whether reply search is ready; `LockKey` is the advisory lock a runner holds; `NextRetry` is the wait after the current one, twice as long, up to a maximum; `Result` says what one `Prepare` pass did (src: backend/internal/database/replyindex/replyindex.go#Ready) (src: backend/internal/database/replyindex/replyindex.go#LockKey) (src: backend/internal/database/replyindex/replyindex.go#NextRetry) (src: backend/internal/database/replyindex/replyindex.go#Result). |
| `atreststore` | `Report` | What `Open` did: `KeyID`, `Created` (the check row was written), `Rekeyed` (the row named another key and no stored value was sealed under it), `Sealed` (plaintext secrets sealed), `Unreadable` (locations sealed under this key that do not open). `cmd/server` logs it and hands it to `Server.SetSecretsAtRest` (src: backend/internal/database/atreststore/open.go#Report). |
| `atreststore` | `RotateReport`, `AdoptReport`, `UnsealReport` | What each secrets command did, or would do without `--confirm`: `RotateReport` has `Current`, `Applied`, `Rotated`, `Sealed`, `Unreadable` and `ByLocation`; `AdoptReport` has `Applied`, `Discarded` and `Sealed`; `UnsealReport` has `Applied` and `Unsealed` (src: backend/internal/database/atreststore/ops.go#RotateReport) (src: backend/internal/database/atreststore/ops.go#AdoptReport) (src: backend/internal/database/atreststore/ops.go#UnsealReport). |
| `atreststore` | `ErrServerConnected`, `ErrNeitherKey`, `ErrNothingToAdopt`, `ErrUnreadableSecrets`, `ErrNoCheck`, `ErrUnsealed` | The refusals of the secrets commands: a server is connected; neither key opens the stored secrets; the current key already opens them; a stored secret does not open (unseal refuses rather than restore half); there is no check row yet; `ErrUnsealed` is the check row being the unseal marker, where nothing is sealed under any key and rotation refuses. `ErrWaitingServerConnected` was removed: a waiting server no longer blocks the unseal (src: backend/internal/database/atreststore/ops.go#ErrServerConnected). |
| `userstore` | `FromRow`, `CallerMayAddPasskey`, `EndOthersOnFirstFactor` | `FromRow` converts a user row for a store that reads it inside a larger query (`authstore`); the other two are the helpers `webauthnstore.CreateFromSession` calls (Rule 7) (src: backend/internal/database/userstore/userstore.go#FromRow) (src: backend/internal/database/userstore/factor_change.go#CallerMayAddPasskey) (src: backend/internal/database/userstore/factor_change.go#EndOthersOnFirstFactor). |
| `replyindex` | `PublicIndex`, `InternalIndex` | The names of the two reply-search indexes the preparer builds: `tickets_reply_tsv_public_idx` and `tickets_reply_tsv_internal_idx` (declared after verified_at) (src: backend/internal/database/replyindex/replyindex.go#ContentIndex). |

## Who calls it

- `cmd/server/main.go` (`run`) builds each store and passes it to a domain service or a server option. (src: backend/cmd/server/main.go#run)
- The domain packages call the stores only through their own interfaces, never by package name.
- `internal/testutil` builds some stores for the integration tests (for example `txrunner.go` calls `ticketstore.New` and `auditstore.New` with a test queries object). (src: backend/internal/testutil/txrunner.go#JoiningTxRunner.InTx)

## Rules

1. A store implements the interface its domain package declares. The layering note states the rule (see [[layering-and-dependencies]] rule 4). (src: backend/internal/database/ticketstore/ticketstore.go#Store)
2. Stores that call `database.InTx` run their multi-statement writes in one transaction, so a failure rolls them back. The callers found by grep are `setupstore`, `passwordresetstore`, `webauthnstore`, `sessionstore` (its `WithDB` form) and `userstore` (in `userstore.go` and `factor_change.go`); `ticketstore` reads its KPI report in one `database.InSnapshot`, and `authstore` calls `database.LockForCredentialWrite`. Six stores have an `inTx` helper of their own, each one line calling `database.InTxRetry`, which retries a deadlock: `adminstore`, `authstore`, `categorystore`, `customfieldstore`, `groupstore` and `siteiconstore`. (src: backend/internal/database/tx.go#InTx) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.inTx)
3. The ticket change path builds `auditstore.New(q)` on the same transactional queries as the ticket store, so the audit row commits or rolls back with the change. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)
4. `Runner.InTx` runs `runOnce` inside `dbretry.Do`. `runOnce` begins one transaction, runs the caller's function with the ticket store, the audit store and a fresh `notification.Changes`, writes one outbox row per channel that carries each event (`enqueue`, using `notification.Carries`), and commits. A commit that fails returns an error that wraps both `ticket.ErrCommitUnknown` and the driver's error, because the change may have been saved: REST answers it `outcome_unknown` and MCP says the change may have been saved (#740). The wake function runs only after a commit that queued rows. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce) (src: backend/internal/database/txrunner/txrunner.go#Runner.enqueue) (src: backend/internal/domain/ticket/store.go#ErrCommitUnknown)

> [!question] `runOnce` returns the commit failure wrapped as `ErrCommitUnknown`, and `Runner.InTx` runs it inside `dbretry.Do`. So a commit that fails with a deadlock (40P01) or serialization failure (40001) is retried, although the wrapped error says the change may have been saved. This note does not decide whether that retry is safe. (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx) (src: backend/internal/database/dbretry/dbretry.go#Do)

5. `Runner.InTx` retries a deadlock or serialization failure through `dbretry.Do` (up to three attempts, see [[pkg-database]]). `authstore`, `userstore`, `txrunner` and `internal/database` import `dbretry` in non-test code; the other retried store writes call `database.InTxRetry`, and not all of them are listed here. (src: backend/internal/database/dbretry/dbretry.go#Do) (src: backend/internal/database/txrunner/txrunner.go#Runner.InTx)
6. `outboxstore` asserts that it implements `notification.Outbox`, `notification.Splitter` and `notification.HealthReader`. (src: backend/internal/database/outboxstore/outboxstore.go#Store)
7. `webauthnstore.CreateFromSession` writes a passkey in one transaction. It locks the account row, refuses a stale session, and refuses a second key when `firstOnly` is set and the account already holds a factor. It then calls `userstore.CallerMayAddPasskey`, writes the credential, and, for an account that held no factor, calls `userstore.EndOthersOnFirstFactor`, which returns how many sessions ended. (src: backend/internal/database/webauthnstore/webauthnstore.go#Store.CreateFromSession) (test: backend/internal/database/userstore/factor_change_test.go#TestCreateFromSession_FirstPasskey_EndsEveryOtherUnprovenSessionKeepsSSO)

8. Three stores seal values at rest under the instance key, which `cmd/server` gives each one with `WithKey`. `adminstore` seals the secret settings (`admin.IsSecretKey`). `authstore` seals webhook signing secrets, under the location `webhook_configs.secret/<id>`. `userstore` seals TOTP secrets, under `users.mfa_secret/<id>`, and writes `users.mfa_fp` (the fingerprint of the plaintext) in the same statement. A store with no key refuses a secret write with `admin.ErrSecretKeyMissing`. A sealed value that does not open reads as unset: a setting as `admin.ErrSecretUnreadable` (left out of a listing), a webhook as a paused hook with `SecretUnreadable` set, and a TOTP secret as no secret, so verification fails closed. Every sealed write calls `database.SealSecret` (`backend/internal/database/seal.go`), which share-locks the check row and refuses with `admin.ErrSecretKeyChanged` when the row names another key or none. (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (src: backend/internal/database/userstore/totp_seal.go#revealMFA) (test: backend/internal/database/adminstore_atrest_test.go#TestAdminStore_WithoutKeyRefusesSecretWrite) (test: backend/internal/database/webhook_atrest_test.go#TestWebhookSecret_NoKeyRefusesSecretWrite) (test: backend/internal/database/userstore/userstore_atrest_test.go#TestUserStore_SwappedMFASecretsFailClosed)
9. `userstore.Store.AcceptTOTPStep` records a TOTP step as the last one accepted and clears the attempt count, in one `UPDATE` (`queries/users.sql#AcceptTOTPStep`). It reports true only when the account is not deleted, has MFA enabled, still holds the secret (matched by its fingerprint `mfa_fp`, because the stored value is sealed), and the step is after the stored one (or none is stored). Two concurrent accepts of one code let exactly one win. (src: backend/internal/database/userstore/userstore.go#Store.AcceptTOTPStep) (src: backend/queries/users.sql:836) (test: backend/internal/database/userstore/totp_step_test.go#TestAcceptTOTPStep_OnlyOneOfTwoConcurrentAcceptsWins) (test: backend/internal/database/userstore/totp_step_test.go#TestAcceptTOTPStep_RefusesAStepAtOrBeforeTheLast) (test: backend/internal/database/userstore/totp_step_test.go#TestAcceptTOTPStep_RefusesWhenTheSecretChanged)
10. `atreststore.Open` runs at every start, in `cmd/server/main.go` before the stores are built, under an advisory lock. It reads the `secret_key_check` row. When that row does not name this key, it looks for a sealed value under another key: if it finds one, it refuses the start and changes nothing; if it finds none, it writes or re-keys the canary. When the row names this key, the canary must open. Then it seals any secret still stored in clear and reports the values that do not open. (src: backend/internal/database/atreststore/open.go#Open) (src: backend/internal/database/atreststore/open.go#open) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyWithNothingSealedRekeysCanary) (test: backend/internal/database/atreststore/open_test.go#TestOpen_FirstStartWritesCanaryAndSealsEveryLocation)
11. `groupstore` archives, restores, renames and deletes a group in one transaction on its own database handle (`NewWithDB`), writing the audit entry in that transaction through `auditstore`. `Update` locks the group row (`GetGroupForUpdate`), changes it and writes an entry only when `active` changes (`group.ActiveChangeEntry`). `Delete` locks the row, counts the tickets that hold the group after the lock, refuses with `group.ErrInUse` ("archive it instead") when there is one, writes `group.DeletedEntry`, then deletes; a ticket assigned in the meantime meets the database's `ON DELETE RESTRICT` (migration 000081), which is mapped to the same `ErrInUse` answer. A failed entry fails the change (#748). `GroupNames` reads the names of many group ids in one statement (`GetGroupNamesByIDs`), archived groups included, and leaves an id with no row out of the map without an error: the audit log and the ticket activity feed use it to show a group's name beside its id (#598), only to a viewer who may read groups (`mayReadGroups`). (src: backend/internal/database/groupstore/groupstore.go#Store.GroupNames) (test: backend/internal/database/groupstore/groupstore_names_test.go#TestGroupStore_GroupNames) (src: backend/internal/database/groupstore/groupstore.go#Store.Update) (src: backend/internal/database/groupstore/groupstore.go#Store.Delete) (src: backend/internal/database/groupstore/txn.go#lockGroup) (src: backend/internal/database/groupstore/txn.go#writeAudit) (test: backend/internal/database/group_archive_test.go#TestGroupArchive_WritesOneEntryOnATransition)
12. `categorystore` does the same for categories, types and items: `UpdateCategory`, `UpdateType` and `UpdateItem` lock the row and write an archive or restore entry only when `active` changes, with the node's path before and after (`activeChange`); each delete counts the tickets (and, for a category, the SLA records) that use the node, locks the row, writes the deleted entry (`deletedEntry`), then deletes; a foreign-key violation is mapped to the in-use error. The lock is what makes two concurrent archives write one entry (#748). (src: backend/internal/database/categorystore/audit.go#activeChange) (src: backend/internal/database/categorystore/audit.go#deletedEntry) (src: backend/internal/database/categorystore/audit.go#Store.inTx)
13. `ticketstore` holds the copy-recipient rows (#737): `InsertCC` (the requester's add), `UpsertCC` (staff's add or raise), `ListCCs`, `CountCCs`, `DeleteCC` (which cascades to the copy's guest tokens), the opt-out calls (`AddCCOptOut`, `ClearCCOptOut`, `IsCCOptedOut`), `LinkedCCFor`, the copy's own link (`CreateCCGuestToken`, `DeleteCCGuestTokens`, `TicketAndCCByGuestToken`, `RevokedCCLinkByToken`) and the writes behind conversion of an email-only copy on proof (`CCAccount`, `EmailOnlyCCsForUpdate`, `LockCCRow`, `LinkCC`, `RevokeCCTokens`, `RepointCCTokens`). `ListCopiedTicketIDs` takes the account and a `guest_tickets` flag: it returns the tickets the account is linked to as a copy recipient and leaves out a guest's tickets (those with a `guest_email`) unless the flag is true, which `filterParams` sets from `f.Copies.Reaches(true)` (src: backend/queries/ticket_ccs.sql:75). The rules are in the ticket domain; the store reads and writes the rows it names. (src: backend/internal/database/ticketstore/ccs.go#Store.InsertCC) (src: backend/internal/database/ticketstore/cc_convert.go#Store.LinkCC)
14. `userstore` writes a `user.role_changed` audit entry in the same transaction as a role change that applied, with the role before and after and counts of the account's copy rows whose tier moved (`cc_grants_widened`, `cc_grants_narrowed`; counts only, no address). When the change dropped an administrator's allowed-domain exemption (the statement clears it on a demotion), the same entry also carries `domain_exempt` true before and false after, so the demotion needs no second entry. Both reset paths use `ClearFactors`. (src: backend/internal/database/userstore/userstore.go#Store.writeRoleChanged) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetUserRoleUnlessLastAdmin_DemotionClearsExemption)
15. A store that reads a session or an account by a caller-supplied key refuses a key Postgres cannot compare (a NUL byte or invalid UTF-8) as a miss before it queries (`database.StorableText`, in `authstore` for an OAuth client id and `ticketstore` for a tracking number). `sessionstore` (`Store.New`, reached through `Get`) returns an error for a session row that cannot be read, other than no row (which is a fresh session), so the middleware can answer 500 and not "signed out" (#742). (src: backend/internal/database/authstore/authstore.go#Store.GetWithUser) (src: backend/internal/database/sessionstore/sessionstore.go#Store.New)
16. `ticketstore` keeps the Idempotency-Key claims of ticket create and reply (1.3.0; the table is `[[data-tickets#idempotency_keys]]`). `ClaimIdempotencyKey` runs `INSERT ... ON CONFLICT DO NOTHING` and reports true only when it wrote one row, so a taken key does not abort the transaction; when the conflicting row belongs to a transaction still running, Postgres waits for it and the claim then writes (it rolled back) or does nothing (it committed). `GetIdempotencyKey` reads a claim with no age filter (a key is kept at least 24 hours and the sweep removes it later), reports found false when there is none, and fails when the stored hash is not 32 bytes. `DeleteExpiredIdempotencyKeys` removes keys older than a cutoff in batches of `IdempotencySweepBatch` (5000), oldest first, each batch its own statement with `FOR UPDATE SKIP LOCKED`, so replicas need no lock between them; a failure part way returns the count so far with the error and the next sweep carries on. `GetReplyByID` reads one reply with its author's name, which the replay of a reply needs. (src: backend/internal/database/ticketstore/idempotency.go#Store.ClaimIdempotencyKey) (src: backend/internal/database/ticketstore/idempotency.go#Store.GetIdempotencyKey) (src: backend/internal/database/ticketstore/idempotency.go#Store.DeleteExpiredIdempotencyKeys) (src: backend/internal/database/ticketstore/idempotency.go#Store.GetReplyByID) (src: backend/queries/idempotency_keys.sql:1) (test: backend/internal/database/ticketstore/idempotency_test.go#TestClaimIdempotencyKey_ASecondClaimOfTheSameKeyIsRefused) (test: backend/internal/database/ticketstore/idempotency_test.go#TestClaimIdempotencyKey_WaitsForAnInFlightClaim) (test: backend/internal/database/ticketstore/idempotency_test.go#TestDeleteExpiredIdempotencyKeys_DeletesOnlyOlderThanTheCutoffInBatches)
17. Every email address is stored in lower case. `users.email` has been `UNIQUE` since migration 000001 and carries `CHECK (email = lower(email))` since migration 000090, so an address is unique ignoring case over every row, deleted ones included. Every lookup and release that takes an address lowers it in SQL, so a caller that forgets to is still right, and the lookups use the index. The writes (`Create`, `Update`, `UpdateProfile`, `SyncFederated`) store the address as given: the domain lowers it first (`user.ValidateEmail`), and the CHECK `users_email_lower` refuses one that is not lower case. (src: backend/internal/database/migrations/000001_init.up.sql:12) (src: backend/internal/database/migrations/000090_email_lower_case.up.sql:57) (src: backend/queries/users.sql:16) (src: backend/internal/domain/user/user.go#ValidateEmail) (test: backend/internal/database/userstore/email_case_test.go#TestUserEmailDoors_StoreLookupsLowerTheInput) (test: backend/internal/database/userstore/email_case_test.go#TestUserEmailDoors_LookupsUseTheIndex)
18. `userstore.Store.CreateReleasingDeleted` frees what a deleted account holds, then creates, in one transaction. The `user.ReleaseScope` argument says which deleted rows the create may free: `ReleaseAnyDeleted` (an administrator creating an account) frees any deleted row that holds the address, `ReleaseSAMLCreated` only one with a SAML subject, `ReleaseOIDCCreated` only one with an OIDC subject. A freed row's address becomes `deleted-<id>@invalid` and both its subjects are cleared; a deleted row that holds the OIDC subject of the new account is freed whatever its address is. The ids come back for the audit. A live holder of the address, in any capitals, is refused by the unique index, so the caller reports it as taken. (src: backend/internal/database/userstore/userstore.go#Store.CreateReleasingDeleted) (src: backend/queries/users.sql:1088) (src: backend/internal/domain/user/store.go#ReleaseScope) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_ADeletedOIDCAccountIsRecreated)
19. `userstore` writes the SSO bindings with the rules asked again at the write, not only by the caller, so a row that changed in between is not linked on the strength of the older read. `LinkSAMLSubject` (`LinkLocalUserToSAMLSubject`) binds a SAML subject to a live, enabled, non-administrator, non-service local account that still holds the address and has neither subject. `RelinkSAMLSubjectFrom` is the compare-and-swap an administrator's confirmed relink uses: it changes the subject only when the account still holds the subject the prompt saw, and no other account holds the new one. `AdoptOIDCSubject` retires a deleted account holding the subject in the same transaction (`ReleaseDeletedOIDCSubject`), returns its ids, binds the subject to the account that still holds the address, and answers `user.ErrAccountLinkRefused` when a live account already carries the subject (unique violation 23505); an account that no longer meets the rules returns false with no error and the retirement rolls back. `ClearSSOBinding` clears both subjects of a live account in one statement and reports which were there; it refuses an administrator with no password hash, and writes nothing else (no role, password, factor, session or epoch change). (src: backend/internal/database/userstore/userstore.go#Store.LinkSAMLSubject) (src: backend/internal/database/userstore/userstore.go#Store.RelinkSAMLSubjectFrom) (src: backend/internal/database/userstore/userstore.go#Store.AdoptOIDCSubject) (src: backend/internal/database/userstore/userstore.go#Store.ClearSSOBinding) (src: backend/queries/users.sql:1068) (test: backend/internal/database/userstore/sso_link_writes_test.go#TestLinkWritesAskTheSameRules) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestRelinkSAMLSubjectFrom) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_AdoptingRetiresADeletedHoldersSubject) (test: backend/internal/database/userstore/oidc_signin_test.go#TestOIDCSignIn_AdoptingRefusesALiveHoldersSubject)
20. `userstore.Store.SetDomainExemption` sets the allowed-domain exemption (`users.domain_exempt`, migration 000089) of a live administrator and writes its `user.domain_exemption_changed` entry (before and after `domain_exempt`) in the same transaction, so an entry the database refuses undoes the flag. It returns false, writing nothing and auditing nothing, when the account is not a live administrator or already holds the value; the service reads the account to say which. No session ends. A new or promoted account starts with the flag off. (src: backend/internal/database/userstore/userstore.go#Store.SetDomainExemption) (src: backend/queries/users.sql:545) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetDomainExemption_WritesTheFlagAndOneEntry) (test: backend/internal/database/userstore/domain_exempt_test.go#TestSetDomainExemption_RolledBackWithItsEntry) (test: backend/internal/database/userstore/domain_exempt_test.go#TestDomainExempt_NewAndPromotedStartOff)
21. `customfieldstore` carries the 1.3.0 field rules with the rows it writes and reads: a field definition's `StaffOnly` and `LockedOnceResolved` flags (migrations 000083 and 000084) and an assignment's `RequiredToResolve` flag (migration 000085); the list queries and the ticket's value list return the two definition flags beside each value. The store applies none of the three rules itself: they are the custom-field domain's (see [[custom-fields]]). (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.CreateFieldDef) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.CreateAssignment) (src: backend/internal/database/customfieldstore/customfieldstore.go#Store.ListValuesForTicket)
22. `tagstore.GetByName` returns an error that wraps `tag.ErrNotFound` for a name with no row, so a caller can tell a miss from a fault; before this the miss came back as the raw `sql.ErrNoRows`. `tagstore.Create` answers a name another request inserted first with that row, not an error (the query is `ON CONFLICT (name) DO UPDATE`), so two people adding one new tag at once both get it (S-9). (test: backend/internal/database/tagstore/race_test.go#TestResolve_ConcurrentNewNameBothGetTheSameTag) (test: backend/internal/database/tagstore/tagstore_test.go#TestCreate_ExistingNameReturnsTheRow) (src: backend/internal/database/tagstore/tagstore.go#Store.GetByName) (test: backend/internal/database/tagstore/tagstore_test.go#TestGetByName_UnknownIsErrNotFound)
23. `connectionstore.DeleteGrantsForUser` takes the account row lock an approval holds, then deletes the person's connections and every one of their approval requests, spent or not, as two statements, so an approval that committed while it waited is seen. Run it in `Runner.InTx`; on its own the lock ends with the first statement. (src: backend/internal/database/connectionstore/store.go#Store.DeleteGrantsForUser) (test: backend/internal/database/connectionstore/store_test.go#TestDeleteGrantsForUser_DeletesEveryApprovedRequestSpentOrNot)

> [!question] Rule 5 does not list every store write that retries. The imports show that `dbretry` is used; which call sites are wrapped was not traced for each store.

## Edge cases

1. `txrunner` on a change that queued no outbox rows: the transaction still commits, and `wake` is not called. No test pins this. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)

> [!question] No test pins this. The branch is in `runOnce` (`queued && r.wake != nil`). (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)

2. The reply-search index preparation: `run` starts it in a goroutine (`go replyindex.New(...).Run(...)`), so start-up does not wait for it. (src: backend/cmd/server/main.go#run) (`TestRun_StartsEveryBackgroundJob`)

> [!question] Whether the server serves requests before the index exists is not traced in this note. (src: backend/cmd/server/main.go#run)

## Flows

Not applicable: the stores are adapters; the flows they take part in are in [[transactions-and-atomic]] and [[events-and-outbox]]. The transaction shape of a ticket change, which uses `txrunner`, is:

```mermaid
sequenceDiagram
    participant S as ticket service
    participant R as txrunner.Runner
    participant T as ticketstore (in tx)
    participant A as auditstore (in tx)
    participant O as outbox (in tx)
    S->>R: InTx(fn)
    R->>R: begin transaction
    R->>T: fn writes the ticket
    R->>A: fn writes the audit entry
    R->>O: enqueue one row per channel per event
    R->>R: commit
    R-->>S: return; wake outbox if rows were queued
```

Caption: one change written in one transaction by `txrunner`, retried by `dbretry` on a deadlock. (src: backend/internal/database/txrunner/txrunner.go#Runner.runOnce)

## Interfaces

### REST

Not applicable: the stores have no routes.

### MCP tools

Not applicable.

### UI

Not applicable.

## Configuration

Not applicable: no store reads settings or environment variables. The session store's cookie options come from `cmd/server` through the `sessions.Options` argument.

## Events and audit

The stores write the audit entries and outbox rows that their domain packages pass to them; the events they carry are in [[events-and-outbox]] and the audit actions in [[data-audit]].

## Security notes

- Every store statement goes through a `dbgen` query with bound parameters. The exceptions are the hand-written DDL and `SET LOCAL` statement in `replyindex` (see [[layering-and-dependencies]] Security notes), and the hand-written statements of `atreststore`: an advisory lock (`SELECT pg_advisory_xact_lock($1)`, with a bound key, taken by `open` in `atreststore/open.go` and by `begin` in `atreststore/ops.go`) and a count of the connections of the server application in `pg_stat_activity`, which the secrets commands use as a fence (`begin` in `atreststore/ops.go`).
- `sessionstore` is built with the hash and block keys as arguments. (src: backend/internal/database/sessionstore/sessionstore.go#New)

## Tests that pin it

Most store tests sit in `backend/internal/database/` (the top-level test files, for example `database_test.go`) and need Postgres. The DB-free test in this area is in `dbretry` (see [[pkg-database]]). The names below were read in the file; their bodies were not all read for this note.

- `backend/internal/database/database_test.go#TestTicketStore_CreateAndGet`: ticket create and read (name only).
- `backend/internal/database/database_test.go#TestAuditStore_Search`: audit search (name only).
- (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_CommitFailureIsReportedAsUnknown) (test: backend/internal/database/txrunner/txrunner_test.go#TestInTx_RollsBackEveryWrite) (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesADeadlockUpToThreeAttemptsThenReturnsIt) (test: backend/internal/database/txrunner/retry_test.go#TestInTx_RetriesOnlyDeadlockAndSerializationFailure): the one-transaction shape, the unknown commit, and the retry (Rules 4 and 5).
- (test: backend/internal/database/ticketstore/idempotency_test.go#TestClaimIdempotencyKey_ARolledBackClaimLeavesTheKeyFree) (test: backend/internal/database/idempotency_atomic_test.go#TestCreate_TheClaimCommitsWithTheTicketOnRealRows) (test: backend/internal/database/idempotency_atomic_test.go#TestCreate_ATakenKeyWritesNothingOnRealRows): the claim of an Idempotency-Key commits or rolls back with the ticket or reply (Rule 16).
- (test: backend/internal/database/userstore/email_case_test.go#TestUserEmailDoors_StoreLookupsLowerTheInput) (test: backend/internal/database/userstore/saml_link_local_test.go#TestSAMLSignIn_LinkReasksTheRulesAtTheWrite) (test: backend/internal/database/userstore/saml_relink_proof_test.go#TestConfirmSAMLRelink): the address rule and the SSO writes (Rules 17 to 20).
- `backend/internal/database/atreststore/rotate_test.go#TestRotate_RefusesWhileAServerIsConnected`: the secrets commands refuse while a server is connected (Postgres needed; body cited).

> [!question] No test pins this for each store. The listing above is a sample. Which stores have a test that pins their transaction behaviour was not counted.

## Rebuild checklist

- [ ] C1 each store's tables are linked to its `data-*` note (see [[moc-data-model]])
- [ ] C2 n/a: no routes
- [ ] C3 n/a: no MCP tools
- [ ] C4 n/a: no settings or environment variables read here
- [ ] C5 rules and edge cases numbered and cited
- [ ] C6 events and audit rows are named in the linked chapters
- [ ] C7 n/a: no pages
- [ ] C8 pinning tests named
- [ ] C9 related ADRs: [[adr-0003-atomic-takes-audit-store]] (the audit store in the same transaction)
- [ ] C10 open questions flagged
- [ ] C11 the table of 23 stores and the two sibling packages is stated here, with the store calls the 1.3.0 features added (Rules 16 to 23)
- [ ] A rebuild gives each domain interface one store with the same transaction behaviour (`txrunner` for a ticket change, `InTx` for multi-statement writes).

## Open questions

> [!question] Nineteen of the 23 stores have no compile-time interface assertion in non-test code (see the stores table). The compile-time check is in `cmd/server` only.

> [!question] `auditstore` is imported by several store packages. Whether each store's audit row shares the change's transaction was not verified for each one in this note. See [[adr-0003-atomic-takes-audit-store]].
