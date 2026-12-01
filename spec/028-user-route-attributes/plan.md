# Implementation Plan: User Route Attributes

- Status: **Implementing**, 2026-12-01; promoted from Core draft008 earlier that day.
- Contract: [spec.md](spec.md), [algorithm](algorithm.md), [runtime/RPC contracts](contracts.md).
- Execution: [tasks](tasks.md), [tests](tests.md), [executable acceptance](acceptance.md),
  [requirements](checklists/requirements.md).
- Current phase: Core implementation T001-T010; first parser/admission/routing and
  ownership increments are in progress. See [actual progress](implementation.md).
- Authorization: operator requested implementation and allowed local commits plus isolated
  Darwin/Linux candidate builds after tests. No approved artifact/pin replacement, push,
  remote installation, production activation or consumer adoption is authorized.

## Technical Context

Runtime baseline is `03c68d16` on the configured append-only fork line; `38fcaf9c`
and `0f58b539` add design/review documents only. Use the then-current development
line without replacing it with upstream main or rewriting history. The existing
quic-go pin, generated protobuf tool versions and both platform build gates remain.
No protocol wire framing, credential derivation or dependency change is required.

| Boundary | Planned files/packages | Preservation constraint |
|---|---|---|
| Grammar | new leaf `common/protocol/userroute`; `common/protocol/user.go` | No wire User fields, regex in new syntax, principal repair or persistent user cache |
| Admission | SOCKS/HTTP constructors, SS2 single/relay, AnyTLS New, VMess generator, Hy2 relay grant conversion | Direct protobuf and dynamic paths covered; credentials never interpreted as identity |
| Routing | `app/router/condition.go`, `config.go`, `router.go`, private rules snapshot; `app/dispatcher/default.go` | Public Context/Condition unchanged; first-match, process original target, Lua, DNS and loops unchanged |
| Lifetime | Core instance initialization/context, `app/proxyman/inbound/{worker,connections,always}.go`, Hy2 hub/stats and `common/mux` XUDP | One ID per Core/handler, existing ownership reused, short publication locks, I/O outside locks, unchanged unrelated user objects |
| Runtime API | `common/protocol/user_route.proto`, Routing/Handler command proto/handlers/CLI | Additive C5 schema, same existing API services, actual generation/instance truth |
| Consumer adoption | Sidecar/Auth/Config own specs and code | No mutable attributes until both version capabilities, closing support and consumer gates pass |

The leaf parser owns discriminator/validation/span facts; it cannot import router,
command handlers or protocol constructors. Generated identity response messages live
in `common/protocol` and map from parser results in command code. Verify this package
graph before adding code to avoid `ToMemoryUser` import cycles.

## Principles Check

| Principle | Application |
|---|---|
| Explicit intent/facts | Synthetic fixture identities, exact baseline and separate planned versus executed evidence |
| Local traceability | Local implementation and committed source before dual builds; no SSH config editing |
| Compatibility first | All legacy names/regex/DNS/order/counters retained except explicit untrimmed filter correction; reserved-prefix inventory before activation |
| Clear boundaries | Identity parser, target DNS, routing decision, credential, lifecycle and producer desired state remain distinct |
| Real verification | Independent oracle, started-instance RPCs, real protocol/backend counters and deterministic race barriers; no successful empty discovery |
| Visible effects | No implicit account rename, restart, producer enablement, dependency upgrade or deployment |
| Proportionate increments | Cohesive tasks under one Core feature; spec026 lifetime extensions referenced, not a parallel connection-control implementation |

No public stable interface change, global hot lock or new user-history cache is approved
as an implementation shortcut. Any measured need changes the specification/implementation plan
before code adoption, with compatibility and ownership evidence.

## Ordered Implementation Phases

### Phase 0: Inventory And Negative Controls

T001-T002 freeze the actual source/toolchain, current rule/account shapes and API field
numbers. Publish synthetic shared vectors and independent expected outcomes. Keep a
non-feature baseline for old suffix/domain behavior, duplicate credential compensation,
pre-bind interleavings and repeated-close pending semantics. Production identity inventory
is read-only and consumer-owned; no real credentials enter public fixtures.

### Phase 1: Grammar, Admission And Rule Correctness

T003-T005 implement strict bounded parsing and every admission source, then typed groups,
pre-Stats defense, immutable compilation and the existing compatibility path. First verify
correctness without speculative caching. Invalid static configs fail before startup and
invalid API candidates preserve old live state. Capability remains undeclared until the
whole version's contract is implemented.

### Phase 2: Measured Integration Choice

T006 compares caller-owned shared views with independent bounded scans, and landing-map
with sorted buckets, on the same semantic corpus. Run P01-P09 ten paired samples minimum,
record scan/lookup/lock counts and escape/stack analysis, preserve legacy maps. Select the
smallest implementation meeting zero extra common-path allocations and <=5% legacy/unused
whole-path CPU regression. Publish cost bounds including account lookup and both DNS passes.
Inconclusive confidence intervals do not pass; no performance claim from parser timing alone.

### Phase 3: Revocation Before Advertising It

T007-T009 implement C3 publication/revalidation/child admission in TCP and UDS, Hy2
authentication/pre-bound work, and XUDP initialization/reattachment. Add C4's current
per-user closing obligation until callback **and** owned retirement finish. Maintain Core
and handler instance identity. Reuse the existing object registries; live/closing coherent
snapshots cannot have an ownership gap. Do not change RemoveUser's automatic close behavior
or count a repeated CloseConnections invocation as completing its predecessor.

### Phase 4: Read-Only Control Plane

T010 adds/generates the C5 schemas with verified tool versions. Real gRPC tests prove
strict admission, one-generation raw/compiled rules, parsed bound identities and separately
available closing state. Version 1 is not exposed before all implementation prerequisites
pass. Older services/fields and unknown instance/profile are unavailable. Default configs
with zero typed rules still report supported capability truthfully.

### Phase 5: Cross-Component Adoption

T011 is an **external activation dependency**, not permission to modify other repositories.
Sidecar must own its journaled replacement/compensation, timeout-ambiguity handling, exact
slot diff, capability gate, actual closing confirmation, Stats aggregation and debug fields.
Auth/Portal own attribute storage/validation and desired-versus-applied/pending display;
Config owns registry, conservative trace/loop/lifecycle tools and acceptance. Allocate their
own specs when that work is authorized; C6 is the dated Core-side implementation non-goal.
No managed-slot or handler mutation competes with the single producer during an edit.

### Phase 6: Release Qualification, Not Automatic Deployment

T012-T014 run targeted/full/race/fuzz/performance and protocol matrices, then commit source
and use the normal dual-platform build wrapper into an isolated candidate directory. Keep
approved artifacts/pins unchanged. Any Akile test-host installation, load gate, remote
acceptance or production activation requires its corresponding explicit authorization and
  normal xrayctl entry, not an ad hoc deploy. Current authorization covers local
  implementation/commits/candidate builds only, not these remote actions.

## Verification And Regression Scope

The full [matrix](tests.md) and task mapping are authoritative. Review/test these existing
features at minimum: legacy exact/domain/regex routes; AsIs/IPOnDemand/IPIfNonMatch DNS
calls; process matcher original-target handling; forced/default/script dispatch; hot rules
and loop checks; SS2 routing/user/domain accounting; VLESS Mux.Cool and XUDP; AnyTLS
sessions/revocation; ordinary/relayed Hy2 owners and UDP; sing-mux; TCP/UDS worker retirement;
spec026 filtered reports, close bounds, overlap and unrelated-user isolation.

Protocol fixtures must include static construction, dynamic API accounts, direct protobuf
construction, malformed inputs, TCP and UDP payload, server-first/cancelled streams and
actual raw counters. Chain coverage includes direct client -> Core, client -> Mux/Hy2
carrier -> routed backend, loopback re-entry and a trunk relay with **no mutable attributes**.
An existing non-feature suite is a regression prerequisite, not proof of new behavior.

Acceptance evidence includes discovery counts, raw commands/results/failures, source and
toolchain, shared-vector version, deterministic schedules, actual RPC/backend output,
counter totals, race/fuzz samples, performance distributions, candidate binary hashes and
explicit skips. No unrun implementation task or consumer gate is checked complete.

## Activation And Recovery Ordering

The eventual consumer rollout must inventory reserved-name collisions, update supported
Core before generating typed rules/identities, verify capability on the actual running
instance and publish rules before enabling rendering. Test one synthetic account, then
bounded cohorts with per-Core acknowledgement. An edit is not fleet-atomic; unknown/pending
nodes remain explicitly incomplete. Preserve exact plain identities, account material and
legacy rule sets for C6 rollback. A pending close/ambiguous mutation blocks downgrade.
Normal deployment keeps actual previous binary/config pairs and the existing interruption
budget; identity editing must never restart Core to satisfy confirmation.

## Risk Register

| Risk | Mitigation / failing gate |
|---|---|
| Collision with reserved suffix/prefix | Inventory + V-008/V-012 before any typed rendering |
| Mutation timeout falsely inverted | C2 unknown state + V-040/V-041; actual read is not a mutation fence |
| Binding or child starts after close snapshot | C3 publication proof + V-033/V-042 under deterministic barriers/race |
| Closing disappears from both views | Coherent C4 snapshot and independent lifecycle flags + V-035/V-036 |
| Same-tag handler or instance replaced | Core/inbound IDs + V-037; no empty-table success |
| Case/profile or generated VMess identity drift | C1 vectors + V-038/V-039; byte-exact raw operations |
| Performance/legacy regression | P01-P09 and full routing/protocol regressions; stop rather than add global caches |
| Producer/UI ahead of Core capability | C5/C6 old-server gates; consumer work explicitly separate |

## Actual Results

Current implementation/verification evidence is recorded in [implementation.md](implementation.md).
The earlier [promotion review](promotion-review-20261201.md) retains its source-bound
baseline evidence; a new passing subset must not be represented as full acceptance.
