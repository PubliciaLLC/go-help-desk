---
title: "Review: parity-harness (recheck)"
type: review
area: meta
status: draft
verified_at: e732b69b64130313d8a4959069e1ff855a217956
reviewed_by: fable
aliases: []
---
# Review: parity-harness (recheck)

Second-pass accuracy review of the note `parity-harness` (folder `80-testing`) at the pinned
commit, after the fixes for the first review (`parity-harness-review`). Authorisation note (the
parity matrix): zero tolerance. Read against `backend/internal/server/parity_golden_test.go`,
`parity_bodies_test.go`, `parity_rest_test.go`, `parity_harness_test.go`,
`parity_harness_selftest_test.go`, `parity_leakguard_test.go` and the two golden files. The matrix
was not run (shared database). The note was not edited.

## Summary verdict

**FAIL, for the second time.** 24 claims checked: 2 wrong, 1 imprecise, 0 unverifiable.

The three wrong claims of the first review are fixed and the fixes are true. The failure is new,
and it is in one rule the fixer added: Rule 28, which describes `parityProfileSelection`. Two of
its four sentences do not match the code or the golden file. Because the area is zero tolerance,
one wrong claim fails the note. The damage is confined to Rule 28 and the exact replacement text
is below; nothing else in the note was found wrong.

1. **"A connection token ... has no REST rows beyond the base's."** In `rest.golden` the five
   connection callers have 1,235 base rows and 30 `sso_on` rows. `parityRestPlan` sends the six
   single sign-on keys to every caller. The note's own Counts line says "1,235 in base, of 1,265
   across all profiles", so the note contradicts itself.
2. **"Every other caller sends the keys that `parityProfileKeys` returns for its profile and
   persona."** `parityProfileSelection` adds two more sets: for a caller whose persona is
   Anonymous, the Guest persona's keys; and for the requester class (`anon`, `guest`, `req`,
   `oauth_user_role`), every GET key. The second set is most of the profile rows: in
   `rest.golden`, `req` has 92 to 134 rows in each of the 16 profiles and `anon` 92 to 134, where
   `staff` has 1 to 3 outside `scope_on` (68 there). A rebuilder who followed Rule 28 would
   produce a golden several thousand rows short, which is what the feature-specific checklist
   item says cannot happen.

## Recount

| Count | Note | Recount | Verdict |
|---|---|---|---|
| `rest.golden`, `mcp.golden` rows | 22,677 and 4,657 | 22,677 and 4,657 | TRUE |
| Route keys, tool keys | 253, 33 | 253, 33 | TRUE |
| Caller ids in each golden | 49, 49 | 49, 49 | TRUE |
| Profile names in each golden | 18, 18 | 18, 18 | TRUE |
| Connection-caller rows, `rest.golden` | 1,235 base of 1,265 | 1,235 base + 30 `sso_on` | TRUE |
| Connection-caller rows, `mcp.golden` | 165 of 495 | 165 base + 330 | TRUE |
| `harnessSkips` | 11 (6 + 5) | 11 (6 with `paritySSOWhy`, 5 others) | TRUE |

## First-round findings

| First-round finding | State now | Is the fix true in code? |
|---|---|---|
| Rule 6: classes (WRONG) | `5xx` added; `<status>:?` for the rest | yes. `parityClassify`: 500 to 599 is `5xx` with `ok` true; 413, 415, 429 bare; seven statuses with the envelope code; everything else `strconv.Itoa(status) + ":?"`, `ok` false |
| Open question 1: "does not check that each skip has a reason" (WRONG) | now says it checks a real key, a non-empty reason and a 5xx | yes. `require.True(real)`, `require.NotEmpty(t, why)`, `require.GreaterOrEqual(res.Status, 500)` |
| Open question 5: both directions for REST only (WRONG) | deleted | yes |
| Counts: which golden (IMPRECISE) | both goldens named | yes, recount |
| Rule 12: proof window (IMPRECISE) | `parityProofLife`, the window less 30 seconds | yes. `const parityProofLife = auth.RecentAuthWindow - 30*time.Second`; the window is 15 minutes |
| Gaps 1, 4, 5 | Rules 27, 28, 29 added | 27 and 29 true; 28 wrong, see above |

## Claims (new sample)

| # | Claim | Where | Verdict | Evidence |
|---|---|---|---|---|
| 1 | The class list, with `5xx` | Rule 6 | TRUE | `parityClassify` |
| 2 | A 400, 401, 403, 404, 405, 409 or 422 without the envelope is `<status>:?` | Rule 6 | TRUE | `parityErrorCode` returns `""`, falls to the last line |
| 3 | A flagged row fails unless it is a known row | Rules 6, 20 | TRUE | `parityRestCheck` lines 553 to 560 |
| 4 | The judge fails every `5xx` row | Rules 6, 29 | TRUE | `parityJudge`: `if class == "5xx" { return []string{"the answer is a 5xx"}, nil }` |
| 5 | `parityProofLife` is `auth.RecentAuthWindow` less 30 seconds | Rule 12 | TRUE | line 468 |
| 6 | Each skipped key answers 5xx to the administrator | Rule 23 | TRUE | the subtest |
| 7 | Every other key has a request | Rule 23 | TRUE | `require.Equal(t, !skipped, ok, key)` |
| 8 | The method is sent; each `{param}` is filled by `parityParam` | Rule 27 | TRUE | `parityBuild` |
| 9 | `other_key` puts the id of another key in the path | Rule 27 | TRUE | `segs[len(segs)-1] = parityID(fx.keyID)` |
| 10 | "a `?` variant sends that query" | Rule 27 | IMPRECISE (A) | true unless the key's body entry gives a `Query` of its own, which replaces it |
| 11 | Bodies from `parityBodies`; `parityOutBodies` for a caller whose `Out` is set | Rule 27 | TRUE | `if g, out := parityOutBodies[key]; out && c.Out` |
| 12 | A key in `harnessSkips` is not sent | Rule 27 | TRUE | `parityRequest` |
| 13 | A connection token has no REST rows beyond the base's | Rule 28 | **WRONG** | `parityProfileSelection` returns nil for it, but `parityRestPlan` adds `paritySSOKeys()` for every caller; golden: 30 `sso_on` rows |
| 14 | An out-of-scope caller sends only the `ObjectChecked` keys, in `scope_on`; in other profiles only when it is a requester | Rule 28 | TRUE | the `c.Out` branch (skipped keys left out) |
| 15 | Every other caller sends the keys `parityProfileKeys` returns for its profile and persona | Rule 28 | **WRONG** | lines 101 to 112: plus the Guest persona's keys for an Anonymous caller, plus every GET key for `parityRequesterClass` |
| 16 | `parityKnownDisagreements` is an empty map | Security notes | TRUE | `map[string]string{}` |
| 17 | `parityKnownRESTRows` has one entry, SAML ACS in `sso_on`, `403:?` | Rule 21 | TRUE | the slice |
| 18 | `parityKnownLeaks` is an empty map | Security notes | TRUE | line 802 |
| 19-24 | The Counts lines | Counts | TRUE | recount table (the first two lines of the table are one claim each; the rest one each) |

## Gap list

1. `sso_on` rows are sent last, on an environment of their own (`paritySSOProfile`). Still not stated; it is also what Rule 28 forgot.
2. The MCP refusal kinds are still not listed (first review, gap 2).
3. The command to run and where `-update-parity` goes (first review, gap 8).
4. Edge case 6 has its `> [!question]` on the list item's line.

## Required fixes

1. Rule 28, sentences 2 to 4. Old:
   `A connection token is an MCP credential, so it has no REST rows beyond the base's. A caller outside the fixture's scope sends only the keys that capability.ObjectChecked reports in scope_on, and in the other profiles only when it is a requester. Every other caller sends the keys that parityProfileKeys returns for its profile and persona.`
   New:
   `The selection covers the profiles of capability.Profiles; apart from it, every caller sends every unskipped key in the base and the six single sign-on keys in sso_on (parityRestPlan). A connection token is an MCP credential, so the selection gives it no keys: its REST rows are the base's and the six sso_on rows. A caller outside the fixture's scope sends only the unskipped keys that capability.ObjectChecked reports: in scope_on for both such callers, and in every other profile only for the requester (req@other). Every other caller sends the keys that parityProfileKeys returns for the profile and its persona. A caller with no credential (persona Anonymous) also sends the Guest persona's keys. The requester class (anon, guest, req, oauth_user_role) also sends every GET key. Skipped keys are left out.`
   Add the citation `parity_rest_test.go#parityRestPlan` beside the existing one.
2. Rule 27 (optional). Old: `a ? variant sends that query` New:
   `a ? variant sends that query, unless the key's body entry gives a query of its own`

## What I could not check

- The matrix was not run: it needs the shared database, which another agent is using.
- `parityProfileKeys` itself was not read; only how its result is used.
