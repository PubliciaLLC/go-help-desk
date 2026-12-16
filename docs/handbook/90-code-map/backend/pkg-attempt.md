---
title: "Code map: backend/internal/domain/attempt"
type: package
area: code-map
owner_area: backend
status: draft
verified_at: 075d1109ff3de6c45ec3cac99f62bed492af42ca
reviewed_by: ""
code_sources:
  - backend/internal/domain/attempt/**
  - backend/internal/domain/layering_test.go
design_sections:
  - "Rate limits (#621)"
migrations: []
openapi_tags: []
aliases: [attempt package, Taken, CCBudget, layering guard, layering test]
---
# Code map: backend/internal/domain/attempt

`backend/internal/domain/attempt`

## Responsibility

This package holds one type, `Taken`: the outcome of one attempt counted against a budget. It is the domain's half of the attempt counter. The domain names what it reads from a count, and the limiter in `internal/ratelimit` fills it. The package exists so that `internal/domain/ticket` can spend and refund the copy-recipient budgets without importing the limiter, which is infrastructure (#800). It holds no logic and no state. (src: backend/internal/domain/attempt/attempt.go#Taken)

This note also describes the layering guard that keeps the arrangement honest: `backend/internal/domain/layering_test.go`, which fails when any non-test file under `internal/domain` imports a package of this module from outside `internal/domain`.

## Imports

- Used: the standard library only (`time`). (src: backend/internal/domain/attempt/attempt.go#Taken)
- Allowed by [[layering-and-dependencies]]: a leaf of the domain layer. The package imports nothing of the module.
- Forbidden: every package of this module outside `internal/domain`. The guard test fails the build of the suite if one is added (see "The layering guard"). (test: backend/internal/domain/layering_test.go#TestLayering_DomainImportsNothingOutward)

## Key types and functions

| Symbol | Kind | What it does |
|---|---|---|
| `attempt.Taken` | struct | The outcome of one attempt. Fields: `Allowed` (the attempt may go ahead), `Count` (the attempt count in the window this attempt was counted in, this one included; zero when the limiter is off), `Reached` (true for the one attempt whose `Count` is exactly the limit, never again in the same window, never when the limiter is off), `Window` (a `time.Time` that identifies the window, handed back to `Refund`), `RetryAfter` (a `time.Duration` until the key's window ends; zero when the limiter is off; never negative). (src: backend/internal/domain/attempt/attempt.go#Taken) |
| `ratelimit.Taken` | type alias | `type Taken = attempt.Taken`. The limiter returns the very type the domain reads, so no conversion is written anywhere. (src: backend/internal/ratelimit/ratelimit.go#Taken) |
| `ticket.CCBudget` | interface | The two calls the copy-recipient writes make on a budget: `TakeWithLimit(ctx, key, limit) (attempt.Taken, error)` and `Refund(ctx, key, window time.Time) error`. A `*ratelimit.Limiter` satisfies it. (src: backend/internal/domain/ticket/cc_service.go#CCBudget) |
| `ticket.CCDeps` | struct | Holds four `CCBudget` fields (`Hourly`, `Daily`, `Staff`, `GuestDay`). The server fills them with limiters; a budget left unset is a nil interface, which means "no budget". (src: backend/internal/domain/ticket/cc_service.go#CCDeps) |
| `takeCCUnit`, `refundCCUnit` | funcs | Spend one unit of a budget (a nil budget allows everything) and give one back. They are the only domain code that reads an `attempt.Taken`. (src: backend/internal/domain/ticket/cc_service.go#takeCCUnit) (src: backend/internal/domain/ticket/cc_service.go#refundCCUnit) |

### Behaviour the code states

- `CCDeps` must leave a budget unset and never put a nil `*ratelimit.Limiter` in a `CCBudget` field: a nil pointer inside an interface is not a nil interface, so `takeCCUnit`'s `l == nil` test would miss it and the call would reach a nil limiter. (src: backend/internal/domain/ticket/cc_service.go#CCDeps)
- The limiters that fill `CCDeps` are constructed with a positive nominal limit, because `Refund` reads the constructor's limit; the limit each add is held to is passed to `TakeWithLimit` from `CCLimits`. (src: backend/internal/domain/ticket/cc_service.go#CCDeps) (src: backend/internal/ratelimit/ratelimit.go#New)
- A budget error from `TakeWithLimit` is wrapped as "counting a copy attempt" and returned; a refund error is wrapped as "refunding a refused copy attempt". (src: backend/internal/domain/ticket/cc_service.go#takeCCUnit) (src: backend/internal/domain/ticket/cc_service.go#refundCCUnit)
- The server wires the four limiters in one place, `Server.ccDeps`. (src: backend/internal/server/handler_ccs.go#Server.ccDeps)

## The layering guard

`.claude/CLAUDE.md` ("Project layout") says `internal/domain` is the heart of the system and must not import `database`, `server` or any infrastructure package; dependencies point inward. `layering_test.go` turns that into a failing test. It lives in package `domain_test` at `backend/internal/domain/layering_test.go`.

1. `outward(path)` is true when an import path starts with the module path plus `/` and does not start with the module path plus `/internal/domain/`. So `internal/ratelimit`, `internal/antivirus`, `internal/database/userstore`, `internal/dbgen`, `internal/server` and a look-alike such as `internal/domainx` are outward; `context`, a third-party path and any `internal/domain/<package>` are not. (src: backend/internal/domain/layering_test.go#outward) (test: backend/internal/domain/layering_test.go#TestLayering_Outward)
2. `TestLayering_DomainImportsNothingOutward` walks the directory the test runs in (`internal/domain`), parses the imports of every `.go` file that is not a test file, and reports `<file> imports <path>` for each outward import. It parses imports only (`parser.ImportsOnly`), so it is fast and does not type-check. (src: backend/internal/domain/layering_test.go#module) (test: backend/internal/domain/layering_test.go#TestLayering_DomainImportsNothingOutward)
3. Test files are skipped on purpose: some domain tests wire real stores, so a `_test.go` file may import the database packages. This is also why the domain's own tests `attempt_test.go` and `cc_budget_test.go` can import `internal/ratelimit` while the non-test code cannot. (src: backend/internal/domain/layering_test.go#TestLayering_DomainImportsNothingOutward) (test: backend/internal/domain/attempt/attempt_test.go#TestTaken_IsTheLimitersType)
4. The guard looks at imports of this module only. A third-party package in the domain is a separate question and is not tested here. It does not order the domain packages among themselves: `internal/domain/ticket` importing `internal/domain/user` is allowed, and any cycle is the compiler's to refuse. (src: backend/internal/domain/layering_test.go#outward)
5. The guard was added with the change (#800) that removed the two outward edges it found: `domain/ticket` to `internal/ratelimit` and `domain/admin` to `internal/antivirus`. The first is what this package and `CCBudget` replace. The second moved the scan policy type (`antivirus.Policy`) to `domain/attachment` as `ScanPolicy` and `ValidScanPolicy`, leaving aliases in `internal/antivirus` so no caller changes. (src: backend/internal/domain/attachment/scanpolicy.go#ScanPolicy) (src: backend/internal/antivirus/antivirus.go#Policy)

## Who calls it

- `internal/ratelimit` imports `attempt` to alias `Taken`; it has no other dependency in the module. (src: backend/internal/ratelimit/ratelimit.go#Taken)
- `internal/domain/ticket` imports `attempt` in `cc_service.go` for `CCBudget`, `takeCCUnit`, `refundCCUnit` and the `ccDayUnit` bookkeeping. (src: backend/internal/domain/ticket/cc_service.go#ccDayUnit)
- `internal/server` fills `CCDeps` with `*ratelimit.Limiter` values and receives `attempt.Taken` through the alias wherever it calls the limiter (it reads `Allowed`, `Reached` and `RetryAfter`). (src: backend/internal/server/handler_ccs.go#Server.ccDeps)

## Tests

- `backend/internal/domain/attempt/attempt_test.go` (`TestTaken_IsTheLimitersType`): a `ratelimit.Taken` value is assignable to an `attempt.Taken` variable, which only holds when the first is an alias of the second. No database is needed.
- `backend/internal/domain/ticket/cc_budget_test.go`: a compile-time assertion that `*ratelimit.Limiter` satisfies `ticket.CCBudget`, so the server's wiring and the interface cannot drift. It has no test function; the build of the test package is the check.
- `backend/internal/domain/layering_test.go`: `TestLayering_Outward` (the rule on nine sample paths) and `TestLayering_DomainImportsNothingOutward` (the rule on every non-test file under `internal/domain`). Neither needs a database.

## Chapters it serves

- [[copy-recipients]]: the budgets the copy writes spend.
- [[rate-limits]]: what each limiter counts and how long its window lasts.
- [[pkg-ratelimit]]: the limiter that fills `attempt.Taken`.
- [[pkg-ticket]]: the service that reads it.
- [[layering-and-dependencies]]: the layer rule the guard enforces.

## Rebuild checklist

- [ ] Responsibility stated in 2-3 sentences
- [ ] Imports allowed and forbidden listed
- [ ] Every exported type and function a caller uses is listed and cited
- [ ] Callers listed
- [ ] Tests named
- [ ] Chapters linked
- [ ] A rebuild defines `Taken` in the domain with the five fields above, makes the limiter's `Taken` an alias of it, and gives `CCDeps` an interface of the two calls rather than the limiter
- [ ] A rebuild keeps a guard that fails on any outward import by a non-test domain file

## Open questions

> [!question] `.claude/CLAUDE.md` and [[layering-and-dependencies]] (rules 14 and 18, written at an earlier commit) say `domain/ticket` imports `internal/ratelimit` and `domain/admin` imports `internal/antivirus`. At the pinned commit neither is true and the guard test pins that. Those notes and [[pkg-ratelimit]] still describe the earlier state; they are listed for update in the consolidation step. (test: backend/internal/domain/layering_test.go#TestLayering_DomainImportsNothingOutward)
