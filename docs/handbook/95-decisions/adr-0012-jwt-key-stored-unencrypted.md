---
title: "ADR-0012: A generated JWT signing key is stored unencrypted in instance_secrets"
type: adr
area: decisions
owner_area: security
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/domain/auth/jwtsecret.go
  - backend/cmd/server/jwtsecret.go
  - backend/internal/config/insecure.go
  - backend/queries/instance_secrets.sql
design_sections:
  - Authentication Methods
migrations: ["000036"]
openapi_tags: []
aliases: [ADR-0012, JWT key unencrypted]
---
# ADR-0012: A generated JWT signing key is stored unencrypted in instance_secrets

- **Decision status:** Proposed
- **Date:** 2026-10-13 (the decision first appears in source in commit 739016fe, "#454, #457, #458, #459: startup settings and Docker Compose gaps (notes) (#465)"; the date the decision was taken is not recorded)
- **Decided by:** not recorded. DESIGN cites #454 and names no owner ruling.

## Context

The server signs the JWTs that OAuth clients use for the client-credentials flow. The signing key comes from the `JWT_SECRET` environment variable. When that variable is unset, or shorter than 32 bytes, the server needs a key of its own. Every replica must sign with the same key, or a token issued by one replica is refused by another. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)

DESIGN records the choice to store that generated key in the database, unencrypted, and says not to "fix" it by encrypting. (spec: DESIGN.md, section "Authentication Methods")

## Decision

When `JWT_SECRET` is unset or shorter than 32 bytes, the server generates 32 random bytes and stores them in the `instance_secrets` table under the name `jwt_signing`. A candidate is generated on every start that has a short environment value, and it is discarded when a row already exists, so the stored value is the one generated first. The value is stored unencrypted. The insert is "insert if absent", so when two replicas start together, the first insert wins and both read the same value back. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/queries/instance_secrets.sql:1)

The table's `name` column is `TEXT PRIMARY KEY CHECK (name IN ('jwt_signing'))`, an allow-list, so a second stored secret needs a migration. The `value` column is `BYTEA NOT NULL` with a check that the value is at least 32 bytes. (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:5) (src: backend/internal/database/migrations/000036_instance_secrets.up.sql:6)

The key the server signs with is the base64 text of the stored bytes, in unpadded standard base64, and not the 32 raw bytes. The HMAC key is the bytes of that text. A rebuilder must reproduce this exactly, or tokens will not verify across the two implementations. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret) (src: backend/internal/domain/auth/oauth.go#IssueAccessToken)

A `JWT_SECRET` of 32 bytes or more wins over the stored key. A value that matches one of the example secrets published in the repository, ignoring case and surrounding space, is discarded and treated as unset. A longer value that only looks like a placeholder is used and flagged, not discarded. The server logs a warning when it discards an example value. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret) (src: backend/internal/config/insecure.go#IsExampleSecret) (src: backend/cmd/server/main.go#main)

The key signs only the OAuth client-credentials JWTs. Browser sessions do not use it, and `SESSION_SECRET` does not change it. (spec: DESIGN.md, section "Authentication Methods") (src: backend/internal/middleware/auth.go#BearerAuth)

## Consequences

- Anyone who can read the `instance_secrets` table can sign OAuth client tokens. DESIGN accepts this, because the same database holds session rows, which are more sensitive. (spec: DESIGN.md, section "Authentication Methods")
- Changing `SESSION_SECRET` does not change the key, so no OAuth client's token stops verifying for that reason. Encrypting the stored key with `SESSION_SECRET` would have made that key unreadable on such a change, and the key would then regenerate silently. (spec: DESIGN.md, section "Authentication Methods")
- Deleting the `instance_secrets` row regenerates the key on the next start, and every OAuth client token stops verifying. This ADR does not add a warning for that case. DESIGN does not state one.

> [!question] DESIGN says the key "sits in the same database as session tokens" and calls them more sensitive. The code does not encrypt the key, and it does not restrict the table's read access beyond the database's own roles. Nothing in this note verified a role or grant that limits reads of `instance_secrets`.

## Since then (#729)

Commit #729 seals the other stored secrets under `SESSION_SECRET` (see [[adr-0031-secrets-sealed-under-session-secret]]). DESIGN keeps this key out of that rule and says so in terms: do not seal it the same way. The reasons DESIGN gives are that the server regenerates the key silently when it cannot read it, and that its tokens last one hour. The decision here is unchanged at 8e0829e9. (spec: DESIGN.md, section "Authentication Methods") (src: backend/internal/middleware/auth.go#BearerAuth)

## Alternatives rejected

1. Encrypting the stored key with `SESSION_SECRET`. Rejected in DESIGN, because a change to that secret would lock the key out, and the key would regenerate silently. Every OAuth client would then hold a token the server refuses. (spec: DESIGN.md, section "Authentication Methods")

## Code that enforces it

- `ResolveJWTSecret`: the length check, the generation, the insert-if-absent and the read-back. (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)
- `resolveJWTSecret` in `cmd/server`: discards a published example and calls the domain function. (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret)
- `IsExampleSecret`: recognises the published examples. (src: backend/internal/config/insecure.go#IsExampleSecret)
- `InsertInstanceSecretIfAbsent` and `GetInstanceSecret`: the two queries. (src: backend/queries/instance_secrets.sql:1) (src: backend/queries/instance_secrets.sql:4)

## Tests that pin it

- (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore): a missing key is generated and stored.
- (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_ShortEnv): a short environment value is replaced by a stored key.
- (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_LoserReadsWinnerValue): a replica that loses the insert reads the winner's value.
- (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_EnvWins): a `JWT_SECRET` of 32 bytes or more wins over the stored key.
- (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_ExampleValueNeverSigns): a published example is discarded and never signs.
- (test: backend/cmd/server/jwtsecret_test.go#TestResolveJWTSecret_RealLongValueStillWins): a long value that is not an example is used.
- (test: backend/internal/database/secretstore_test.go#TestResolveJWTSecret_AgainstRealStore_SurvivesRestart): the stored key survives a restart against the real table.
- (test: backend/internal/database/secretstore_test.go#TestSecretStore_InsertIfAbsentRaceCondition): concurrent inserts leave one value.

## Do not "fix"

- Do not encrypt the stored key with `SESSION_SECRET`. DESIGN records why that locks the key out on a secret change.
- Do not replace the base64 text with the raw bytes as the HMAC key. Every issued token would stop verifying.
- Do not make the key per replica. Replicas must read the same row.

## What would reverse it

A decision to hold the signing key in a secret store outside the database, or to require `JWT_SECRET` in every deployment. Either needs a new ADR, and the operator's upgrade path has to cover the existing key.

## Sources

- (spec: DESIGN.md, section "Authentication Methods")
- (src: backend/internal/domain/auth/jwtsecret.go#ResolveJWTSecret)
- (src: backend/cmd/server/jwtsecret.go#resolveJWTSecret)
- (src: backend/internal/config/insecure.go#IsExampleSecret)
- (test: backend/internal/domain/auth/jwtsecret_test.go#TestResolveJWTSecret_GenerateAndStore)
- Introducing commit 739016fe (2026-10-13), cited for the date only.
