---
title: "Code map: backend/internal/atrest"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 8e0829e97b23b8a88ab0a59bf6120f474145f56d
reviewed_by: ""
code_sources:
  - backend/internal/atrest/**
design_sections:
  - "Secrets at rest (1.3.0)"
migrations: ["000078"]
openapi_tags: []
aliases: [atrest package, secrets at rest code map, sealing package]
---
# Code map: backend/internal/atrest

`backend/internal/atrest`

## Responsibility

This package seals a secret before it is stored and opens it when it is read. The key is derived from `SESSION_SECRET`. The package holds no database code and no state beyond the key. It is the cipher half of secrets at rest. The start-time check, the operator commands and the row-level read and write paths live in `backend/internal/database/atreststore` and in the stores that call this package (see [[pkg-database-stores]]). The feature and its rules are in [[secrets-and-crypto]] and [[adr-0031-secrets-sealed-under-session-secret]].

The package comment states the envelope and the binding. A sealed value is `enc:v1:<key id, 16 hex>:<base64url, unpadded, of nonce || ciphertext || tag>`. The nonce is 12 random bytes and the tag is 16 bytes (the AES-GCM sizes that `cipher.NewGCM` gives). The envelope header and the location of the value (for example `settings/oidc_client_secret`) are the associated data, so an edited header, or a value copied to another row, does not open. (src: backend/internal/atrest/atrest.go#Key)

Key derivation (`deriveBytes`):

- The secret must be at least 32 bytes long. The check uses Go `len()`, so it counts bytes, not characters. It refuses with `ErrSecretTooShort`. (src: backend/internal/atrest/atrest.go#deriveBytes) (spec: DESIGN.md, section "Secrets at rest (1.3.0)")
- The AES-256 key is HKDF-SHA256 of the secret, with no salt and the info label `ghd secrets at rest v1`, 32 bytes long. (src: backend/internal/atrest/atrest.go#deriveBytes) (src: backend/internal/atrest/atrest.go#keyLabel)
- The key id is HKDF-SHA256 of the same secret with the info label `ghd secrets key id v1`, 8 bytes long, written as 16 lower-case hex characters. (src: backend/internal/atrest/atrest.go#keyIDLabel) (src: backend/internal/atrest/atrest.go#keyIDLen)
- The labels are part of the key. Changing one orphans every stored secret. The golden-value test pins the derived bytes. (src: backend/internal/atrest/atrest.go#keyLabel) (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_GoldenValues)

## Imports

- Used: `crypto/aes`, `crypto/cipher`, `crypto/hkdf`, `crypto/rand`, `crypto/sha256`, `encoding/base64`, `encoding/hex`, `errors`, `fmt`, `strings` (in `atrest.go`); `encoding/json` (in `json.go`). No module-internal package.
- Allowed by [[layering-and-dependencies]]: a leaf package. The package comment says the standard library only, so that domain and store packages may import it.

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `Key` | type | One derived key: its id (`id`) and an AES-256-GCM AEAD (`aead`). (src: backend/internal/atrest/atrest.go#Key) |
| `DeriveKey` | func | Derives a `Key` from a `SESSION_SECRET` string. Returns `ErrSecretTooShort` for fewer than 32 bytes. (src: backend/internal/atrest/atrest.go#DeriveKey) |
| `Key.ID` | method | The 16-hex key id that every envelope this key seals carries. (src: backend/internal/atrest/atrest.go#Key.ID) |
| `Key.Seal` | method | Encrypts a plaintext for a location. The empty string returns the empty string, and nothing is encrypted. Otherwise it draws a fresh random 12-byte nonce, so sealing the same text twice gives two values. (src: backend/internal/atrest/atrest.go#Key.Seal) |
| `Key.Open` | method | Decrypts an envelope for a location. Returns `ErrNotSealed` when there is no `enc:` prefix, `ErrOtherKey` when the key id differs, and `ErrUnreadable` for any other failure: a malformed envelope, an unknown version, bad base64, a short payload, or an authentication failure. (src: backend/internal/atrest/atrest.go#Key.Open) |
| `Key.ad` | method | The associated data: `enc:v1:<id>`, a NUL byte, then the location. (src: backend/internal/atrest/atrest.go#Key.ad) |
| `IsSealed` | func | Reports whether a string has the `enc:` prefix. Any `enc:` value counts, including a future or damaged envelope, so it fails closed instead of being read as plaintext. (src: backend/internal/atrest/atrest.go#IsSealed) |
| `KeyIDOf` | func | Returns the key id named by a `v1` envelope, without opening it. It returns false unless the id part is exactly 16 characters. (src: backend/internal/atrest/atrest.go#KeyIDOf) |
| `Reveal` | func | Returns the plaintext of a stored value. A value without the `enc:` prefix passes through unchanged (legacy plaintext). A sealed value needs a non-nil key; with a nil key it returns `ErrUnreadable`. (src: backend/internal/atrest/atrest.go#Reveal) |
| `EnvelopeIn` | func | For a stored JSON value, returns the envelope held inside it, when the JSON is a string that starts with `enc:`. (src: backend/internal/atrest/json.go#EnvelopeIn) |
| `IsEmptyJSONString` | func | Reports whether a stored JSON value is the empty string `""`, the value an unset secret setting holds. (src: backend/internal/atrest/json.go#IsEmptyJSONString) |
| `ErrSecretTooShort`, `ErrNotSealed`, `ErrOtherKey`, `ErrUnreadable` | var | The four errors above. Their messages never contain a secret or a value. (src: backend/internal/atrest/atrest.go#ErrUnreadable) (test: backend/internal/atrest/atrest_test.go#TestErrors_NeverContainValueOrPlaintext) |

## Who calls it

- `cmd/server/main.go`: `secretsKey` calls `atrest.DeriveKey` on `SESSION_SECRET` before the migrations run, so a short secret stops the start with the schema untouched. (src: backend/cmd/server/main.go#secretsKey) The start then calls `atreststore.Open` with that key. (src: backend/cmd/server/main.go#run)
- `cmd/server/secrets.go`: the three operator commands derive keys with `DeriveKey`. `rotate-secrets` derives a second key from the old secret it is given (the prompt, a file, a flag or `SESSION_SECRET_PREVIOUS`). (src: backend/cmd/server/secrets.go#rotateSecrets)
- `database/atreststore`: `Key.Seal` and `Key.Open` in the start check, the rotation, the adoption and the unseal. `IsSealed`, `KeyIDOf`, `EnvelopeIn` and `IsEmptyJSONString` classify stored values. `ErrUnsealed` and the verdict `WaitUnsealed` (`waiting-unsealed`) are the answers for the unseal marker, whose check row names no key. (src: backend/internal/database/atreststore/open.go#classify) (src: backend/internal/database/atreststore/rotate.go#rotate)
- `database/adminstore`: `EnvelopeIn`, `Reveal`, `IsEmptyJSONString` and `Key.Seal` for the write-only setting secrets. (src: backend/internal/database/adminstore/adminstore.go#Store.reveal) (src: backend/internal/database/adminstore/adminstore.go#Store.seal) (src: backend/internal/database/adminstore/adminstore.go#Store.Set)
- `database/seal.go` (package `database`): `SealSecret` is the write path of every sealed write. It share-locks the check row and refuses with `admin.ErrSecretKeyChanged` (HTTP `secret_key_changed`) when the row names another key, or none (the unseal marker). (new in this change, in `backend/internal/database/seal.go`, symbol `SealSecret`)
- `database/authstore`: `Reveal` for a webhook signing secret, and `Key.Seal` when one is written. (src: backend/internal/database/authstore/authstore.go#Store.webhookFromRow) (src: backend/internal/database/authstore/authstore.go#Store.sealSecret) (src: backend/internal/database/authstore/authstore.go#webhookSecretLocation)
- `database/userstore`: `Key.Seal` for a TOTP secret (`sealMFA`), and `Reveal` when it is read (`revealMFA`). (src: backend/internal/database/userstore/totp_seal.go#sealMFA) (src: backend/internal/database/userstore/totp_seal.go#revealMFA)

The exact list of which stored values are sealed, and under which location each one is bound, is in [[secrets-and-crypto]] and [[data-instance-and-misc]].

## Tests

- `atrest_test.go` (package `atrest`) pins the derivation, the envelope and the errors. `TestDeriveKey_GoldenValues` pins the derived bytes. `TestDeriveKey_RejectsShortSecret` pins the 32-byte floor. `TestDeriveKey_IndependentOfSessionKeys` checks the key does not depend on the session keys. (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_GoldenValues) (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_RejectsShortSecret) (test: backend/internal/atrest/atrest_test.go#TestDeriveKey_IndependentOfSessionKeys)
- `TestSeal_RoundTrip`, `TestSeal_EmptyStaysEmpty`, `TestSeal_TwiceDiffers` and `TestSeal_EnvelopeShape` pin the seal side. (test: backend/internal/atrest/atrest_test.go#TestSeal_RoundTrip) (test: backend/internal/atrest/atrest_test.go#TestSeal_EmptyStaysEmpty) (test: backend/internal/atrest/atrest_test.go#TestSeal_TwiceDiffers) (test: backend/internal/atrest/atrest_test.go#TestSeal_EnvelopeShape)
- `TestOpen_TamperEveryByteFails`, `TestOpen_HeaderTamperFails`, `TestOpen_WrongKeyIsErrOtherKey`, `TestOpen_OtherLocationFails` and `TestOpen_PlaintextIsErrNotSealed` pin the open side. (test: backend/internal/atrest/atrest_test.go#TestOpen_TamperEveryByteFails) (test: backend/internal/atrest/atrest_test.go#TestOpen_WrongKeyIsErrOtherKey) (test: backend/internal/atrest/atrest_test.go#TestOpen_OtherLocationFails)
- `TestReveal_PlaintextPassesThrough`, `TestReveal_NilKeySealedIsUnreadable` and `TestReveal_OpensSealed` pin `Reveal`. (test: backend/internal/atrest/atrest_test.go#TestReveal_NilKeySealedIsUnreadable)
- `json_test.go` pins `EnvelopeIn` (`TestEnvelopeIn`) and `IsEmptyJSONString` (`TestIsEmptyJSONString`). (test: backend/internal/atrest/json_test.go#TestEnvelopeIn) (test: backend/internal/atrest/json_test.go#TestIsEmptyJSONString)
- The start check, the operator commands and their fences are tested in `database/atreststore` (for example `TestOpen_WrongKeyRefusesAndWritesNothing`, `TestAdopt_RefusesWhileAServerIsConnected`, `TestRotate_ThenStartWithNewKeyIsClean`, `TestUnseal_RefusesIfAnythingUnreadable`, `TestUnseal_RefusesWhileAServerIsConnected`). Those tests use a real database, see [[pkg-database-stores]]. (test: backend/internal/database/atreststore/open_test.go#TestOpen_WrongKeyRefusesAndWritesNothing) (test: backend/internal/database/atreststore/adopt_test.go#TestAdopt_RefusesWhileAServerIsConnected) (test: backend/internal/database/atreststore/rotate_test.go#TestRotate_ThenStartWithNewKeyIsClean) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesIfAnythingUnreadable) (test: backend/internal/database/atreststore/unseal_test.go#TestUnseal_RefusesWhileAServerIsConnected)
- The short-secret refusal before any migration: `TestSecretsKey_MinimumLength` and `TestRun_ShortSessionSecretRefusesBeforeMigrating`. (test: backend/cmd/server/secrets_key_test.go#TestSecretsKey_MinimumLength) (test: backend/cmd/server/secrets_key_test.go#TestRun_ShortSessionSecretRefusesBeforeMigrating)

## Chapters it serves

- [[secrets-and-crypto]]: the feature: what is sealed, under which location, and what the start, rotation, adoption and unseal do.
- [[adr-0031-secrets-sealed-under-session-secret]]: why the secrets are sealed under `SESSION_SECRET`.
- [[adr-0012-jwt-key-stored-unencrypted]]: the JWT signing key is not sealed. It is not in this package.
- [[data-instance-and-misc]]: the `secret_key_check` table that holds the canary.
- [[runtime-and-processes]]: where the start derives the key.

## Rebuild checklist

- [ ] Responsibility stated: a cipher with no database code, keyed from `SESSION_SECRET`
- [ ] Key derivation: HKDF-SHA256, the two labels, 32 bytes for AES-256 and 8 bytes of key id, the 32-byte floor by `len()`
- [ ] Envelope: `enc:v1:<16 hex>:<base64url unpadded>`, 12-byte random nonce, then ciphertext, then the 16-byte tag, AES-256-GCM
- [ ] Associated data: `enc:v1:<id>` NUL location; a value moved to another location does not open
- [ ] The empty string seals to the empty string
- [ ] Errors: four kinds, none containing a value
- [ ] Callers listed and linked
- [ ] Tests named (`atrest_test.go`, `json_test.go`, and the atreststore tests)

## Open questions

> [!question] DESIGN ("Secrets at rest (1.3.0)", Key) and the check (`len()`) both say 32 bytes, but `ErrSecretTooShort`'s message and the comment in `main.go#run` say "32 characters". A SESSION_SECRET of fewer than 32 multi-byte characters can pass the floor. Should the message say bytes? (spec: DESIGN.md, section "Secrets at rest (1.3.0)") (src: backend/internal/atrest/atrest.go#ErrSecretTooShort) (src: backend/cmd/server/main.go#run)
