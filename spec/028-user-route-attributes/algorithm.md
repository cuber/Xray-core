# Structured User Matching: Algorithm And Cost

Status: **Implementing**, 2026-12-01. Parent: [spec.md](spec.md). This document is
the algorithm/cost contract; [implementation.md](implementation.md) records the
selected integration, actual measurements and remaining qualification. The user
approved local implementation/candidate builds, not production activation.

## 1. Inspected Architecture

Baseline: `9ae56d46eac35d7733e3939b449d3fda58d6edb3`, re-checked and audited 2026-12-01 at
`03c68d16`.
The architecture inventory below describes that frozen pre-implementation source,
not a claim that the candidate still reparses each rule.

- `app/router/condition.go`: `UserMatcher` has independent exact-user/domain maps
  and legacy regexes; `ConditionChan` ANDs rule fields. Currently each domain-user
  match finds the last `@` again, and `NewUserMatcher` returns no `error`.
- `app/router/config.go`: `RoutingRule.BuildCondition` returns `(Condition, error)`
  and `Rule.Apply` delegates to it. `NewUserMatcher` (or its typed constructor) must
  return an error so new syntax/canonical errors fail `BuildCondition`, not become
  silently ignored predicates.
- `app/router/router.go`: `PickRoute` dispatches to `r.script.pickRoute` when a Lua
  routing script is configured, otherwise calls `pickRouteInternal`, which loads one
  immutable rule slice and walks it (`IPIfNonMatch` may walk that same slice again
  after DNS wrapping). `reloadRules` validates new conditions/graphs before atomic
  publication.
- `app/router/loops.go`: spec018 treats every `RoutingRule` field outside `notConditions`
  (except `inbound_tag`) as a condition that may hold, so keeping typed predicates in
  `user_email` preserves static loopback-loop detection automatically.
- `app/dispatcher/default.go`: `DefaultDispatcher.Dispatch` calls `getLink(ctx)` (and
  `DispatchLink` calls `WrapLink`) **before** `routedDispatch` calls `r.PickRoute`,
  registering `user>>>…>>>traffic` counters and `user>>>…>>>online` maps directly from
  `session.Inbound.User.Email`; `routedDispatch` also honors `forcedOutboundTag` and a
  `nil` router without calling `PickRoute`. A defensive invalid-identity backstop placed
  only inside `UserMatcher` or `pickRouteInternal` would run too late to prevent `Stats`
  key pollution or bypass via `forcedOutboundTag` / `r.script`.
- `features/routing/context.go` is marked stable. Its `GetAttributes` means
  connection/content attributes, not account attributes.
- `features/routing/dns/context.go` wraps that interface. Optional methods on an
  underlying concrete type do not automatically survive interface embedding.
  `ProcessNameMatcher` currently type-asserts `*dns.ResolvableContext`; an outer
  identity wrapper can change its behavior even if all ordinary getters forward.
- `common/protocol/user.go`: `MemoryUser` is a simple runtime account, also created
  directly by several protocols outside `ToMemoryUser`: SOCKS/HTTP authenticated
  account maps (`proxy/socks/protocol.go`, `proxy/http/server.go`, with `proxy/socks/server.go`
  currently discarding `http.NewServer`'s error), SS-2022 single-user (`proxy/shadowsocks_2022/inbound.go`)
  and relay destinations (`proxy/shadowsocks_2022/inbound_relay.go`), AnyTLS static
  handler construction (`proxy/anytls/server.go` `New` currently discarding
  `ToMemoryUser`'s error), and VMess `GetOrGenerateUser` (`proxy/vmess/inbound/inbound.go`).
  Adding a lazy global/once cache to `MemoryUser` assumes an immutability or invalidation
  contract it does not currently have.

The proposal therefore keeps matching in the router, places the defensive invalid-identity
backstop at dispatcher entry as well as outer `PickRoute`, preserves original routing
contexts/DNS wrappers and does not add fields to the wire user proto or a cache to
every protocol account. It does not replace the outer first-match routing engine.

## 2. Compile Rules Once

1. Classify the entire entry before parsing it. A plain literal stays a full raw
   identity; `regexp:` stays an opaque legacy regex. Standalone `domain:` is the
   compatibility path. Only new `landing:`/`attr:` entries enter the AND parser.
   Unknown tokens **inside** such a group reject; arbitrary standalone legacy
   names are not newly rejected just because they contain a colon. Generators
   emit known prefixes, rather than relying on permissive literal fallback.
2. Scan the new expression once, recognizing ASCII `;`, `:`, `=` and its typed
   structure. Its submitted canonical form contains no SP/HTAB. Do not use
   regex or infer operators from arbitrary text.
3. Validate prefixes, token grammar, byte/atom/group bounds and each complete
   atom. Errors reject the entire configuration/API update. No regex fallback,
   bad-atom omission or partial rule publication.
4. Check canonical atom order/case in one pass: optional landing first, then unique
   lower-case attribute atoms ordered byte-wise by bare `key` token and then bare
   `value` token (`"a"` < `"a-b"` < `"a0"`, never comparing rendered `"key=value"`
   slices as whole strings, where `'-'` and digits sort below `'='`). Reject
   duplicate/out-of-order atoms or whitespace, rather than fixing them. Multiple
   values of one attribute key remain distinct required predicates (AND).
5. The OR array need not be sorted. Internally sort/bucket its already validated
   clauses and deduplicate identical OR alternatives by adjacent comparison for
   index construction, without rewriting the source. Never do an all-pairs
   implication/subsumption pass or expand AND/OR into a Cartesian product.
6. Build immutable landing buckets: one for each landing named by a conjunction,
   and a separate bucket for attribute-only clauses. Choose a Go map or sorted
   bucket keys after P05 measurements; do not mandate binary landing lookup.
   A landing-only clause marks its bucket as an immediate match; it can subsume
   its own bucket's longer clauses without pairwise comparisons.
7. Keep landing as the first check; then check compiled attribute predicates in
   deterministic key/value order, short-circuiting on the first absent fact.
   Preserve original expressions alongside normalized groups for runtime APIs.

Only the bucket for the actual landing and the attribute-only bucket are visited;
irrelevant landing groups are not all walked for each request. Publication
retains routing-rule order even if pure OR alternatives are internally grouped.
Preserve the existing `domain:` map and no-attribute legacy matching path, rather
than rewriting them to a sorted index. For a valid structured identity, the alias
uses its parsed landing for that map lookup; for legacy input it keeps the current
last-`@` extraction and case behavior, including non-ASCII legacy cases. Whether
different matchers share the parsed landing is a separate measured choice below.

With expression bytes E, A compiled atoms, G clauses and C <= 16 atoms per clause,
compilation is bounded by scanning plus comparison sorting, not A-by-A searching.
All sorts must use a standard worst-case O(n log n) comparison algorithm (including
its fallback), not an unbounded/adversarial quicksort or a hand-written nested loop.
Compilation may allocate. Do not move this work into request processing.

## 3. Strict Parsing And Measured Reuse

The strict parser and its result semantics are required. Sharing an `IdentityView`
across all visited rules is an optimization candidate, not a settled requirement
to change `Rule`/`ConditionChan` internal signatures. Compare:

| Candidate | Cost and impact to measure |
|---|---|
| Independent bounded parse per reached user matcher (plus single pre-dispatch defensive check) | Least plumbing change; may repeatedly scan the principal and suffix as rules/DNS passes grow |
| Shared caller-owned decision-local view | Parse/validate once and reuse across rules and both DNS passes; may change private call paths and escape behavior |

Neither candidate may scan the whole identity separately for each atom. Select
using P01/P08 CPU, allocation and scan-count results, not the suffix cap alone.
The full principal is not bounded by the 512-byte suffix limit. If independent
parsing is selected, record its `O(R*N)` cost and review that tradeoff explicitly;
do not advertise it as parse-once or zero repeated work.

A view holds raw identity, `suffixStart` (`int`, so arbitrary principal lengths never
overflow), suffix-relative `landing` bounds, validity/status, `factCount` and a
fixed-capacity `[128]factSpan` where each `factSpan` stores four `uint16` offsets
relative to `suffixStart` (`keyStart`, `keyEnd`, `valStart`, `valEnd`, 8 bytes per
fact, 1024 bytes total; valid because `suffix <= 512 < 65535`). Never store four
64-bit `int`s per fact (4096 bytes) or eagerly zero unused slots on legacy/no-attribute
requests: only the `0 .. factCount-1` entries written during strict attribute scanning
are read, keeping legacy routing free of multi-kilobyte stack zeroing.

The view is never cached across connections, Mux children, loopback dispatches, rules
generations or users. Rule objects must not store the last user's parsed state.
Where safe, full span extraction can be lazy; that cannot skip defensive validation of a
reserved-shape identity before `Stats` registration or route/default outbound selection.

### Parsing Pipeline

1. Locate the final `@` and check for `;` **after** it. Only that combination
   activates strict validation, including an empty trailing attribute. No `@`,
   or no semicolon after it, means legacy input; do not impose new grammar/bounds
   or reject `bob@Example.com` or `""`. A semicolon in the principal is irrelevant.
   No suffix means no typed landing match, not an invented default landing.
2. For the reserved shape, check suffix length (`<= 512`), find its landing delimiter
   (`;`), require a non-empty `landing` (`1..255` bytes) and validate the new canonical
   representation. Scan attribute bytes once into `[128]factSpan` using `uint16`
   offsets relative to `suffixStart` (never 16-bit offsets into an unbounded principal).
3. Validate lower-case ASCII token alphabets and delimiters. Compare bare tokens
   byte-wise: each key token must be strictly greater than the preceding key token
   (`prevKey < key`); within a key, each value token must be strictly greater than the
   preceding value token (`prevVal < val`). Equality rejects duplicates; descending
   order rejects non-canonical input. Compare adjacent bare tokens only, never whole
   `key=values` segments and never every earlier token.
4. Check key count (`<= 8`), per-key value count (`<= 16`) and derived array capacity
   (`maxFacts = 128`) before every write. The emitted flat fact slice `spans[:factCount]`
   is already sorted and unique by construction. There is **no** sort, union, repair,
   deduplication or non-canonical fallback in Core's identity parser.
5. An error rejects the new identity at admission, without exposing partial facts
   or rescuing a landing-only match. Defensive evaluation reports invalid input
   and drops the request before `Stats` registration or outbound dial; it does not stop
   the running Core. Plain legacy identities without the new format retain their original
   behavior, including legacy domain case matching.

The view refers to the original immutable string. Canonical tokens are compared
directly; do not allocate a normalized username or lowercase the principal. No
`strings.Split`, nested per-request maps, regex, global `sync.Map`, user-keyed LRU,
`sync.Once` in `MemoryUser`, unsafe byte/string aliasing or unbounded cache is
needed. Parser indexes/capacity checks must precede writes.

### Admission Is The Primary Gate

Use the same validator for static account construction and all runtime AddUser
paths, not only `infra/conf` JSON rendering:

- `common/protocol.User.ToMemoryUser()` covers VLESS, Trojan, Hy2, MASQUE, WireGuard,
  classic Shadowsocks, SS-2022 multi-user and dynamic `AddUserOperation`.
- `proxy/anytls/server.go` `New` must propagate the `ToMemoryUser()` error rather than
  discarding it (`m, err := u.ToMemoryUser()`), matching `proxy/anytls/config.go` `Validate`.
- `proxy/socks/server.go` and `proxy/http/server.go` must validate configured account-map
  keys in `NewServer` (including direct protobuf construction), and SOCKS `NewServer` must
  propagate the error returned by `http.NewServer`. Authenticated client names remain
  subject to existing password/account checks; no-auth users keep empty emails.
- `proxy/shadowsocks_2022/inbound.go` (when `config.Email != ""`) and
  `proxy/shadowsocks_2022/inbound_relay.go` (each `RelayDestination.Email`) must validate
  configured identities in their constructors.
- `proxy/vmess/inbound/inbound.go` `GetOrGenerateUser` must validate `email` before
  lookup or constructing a `MemoryUser`. Canonical structured identities keep raw
  principal/identity bytes; only the cache key uses `strings.ToLower`. An error-returning
  private generator rejects malformed input without mutating either manager; compatibility
  wrappers return no user on failure. Legacy generated-user casing remains unchanged.
- Copies of already admitted Hy2 VR identities need no second parse.

Static invalid new identities/expressions make `run -test` and startup fail before
activation; runtime bad user or rule updates return an explicit error and leave the
current service/state in place. Sidecar validates its complete plan before removing
any old identity. The validator targets the identity field, never a credential/auth string.

If an internal helper or future protocol path bypasses admission with an invalid
reserved-shape identity:

1. `DefaultDispatcher.Dispatch` and `DispatchLink` check the inbound user email **before**
   `getLink` / `WrapLink` registers per-user `Stats` counters or `OnlineMap` entries and
   before `forcedOutboundTag` or `r.script` can forward traffic, closing/rejecting the
   request with the validation reason and zero `Stats` key creation.
2. `Router.PickRoute` also checks at its top-level entry (before `r.script` and before
   `pickRouteInternal`), returning `routing.ErrRouteDropped` wrapped with the validation
   reason (never `ErrNoClue`, which `routedDispatch` sends to the default outbound, and
   never incrementing spec017 loop-guard counters). API-only `TestRoute` therefore
   rejects invalid reserved-shape identities identically, even on a router using `r.script`
   or matching an earlier non-user rule. Neither path stops the Core process. Count this
   recognition/validation step in whole-router benchmarks.

## 4. Membership And Honest Complexity

Find a required `(key, value)` by binary search in the sorted unique fact spans.
Do not scan the complete identity or every supplied attribute for each predicate.
With F <= 128, membership needs at most ceil(log2(F+1)) <= 8 tuple comparisons.
Each tuple comparison is bounded by key 32 plus value 64 bytes; landing comparison
is separately bounded by 255 bytes. A missing fact, including an absent `mode`,
returns false; no default is inserted. Invalid new-format input is an explicit
rejection, not an ordinary false predicate.

Use these variables instead of calling everything n:

| Symbol | Meaning |
|---|---|
| K / S / N | Principal / suffix / total identity bytes; N includes locating the suffix, and K is not capped by S <= 512 |
| P | Identity-evaluation invocations across dispatcher/visited rules/DNS passes, including defensive checks; count recognition-only scans and full parses separately |
| F | Canonical unique key/value facts; invalid raw counts are bounded before rejection |
| R | Outer routing rules visited across the actual DNS passes |
| A | Attribute predicate occurrences actually tested across candidate OR groups |
| B | Maximum key/value comparison bytes (96 in V1) |
| H | Maximum landing comparison bytes (255 in V1) |
| b_j | Distinct landing buckets in the j-th visited structured matcher |

One strict parse, validation and view construction is O(N). Each key/value is
scanned and participates in at most two adjacent comparisons; the sum of compared
token lengths is bounded by a constant multiple of the input length. Repeated
keys are not re-compared for every value. Invalid input rejects during the same
bounded scan. No identity sorting branch remains. The complete new-path bound is:

```text
O(P*N + R + sum_j L_j + B*A*log(1+F))

sorted new landing index: L_j = O(H*log(1+b_j))
Go-map new landing index: expected L_j = O(H), not a worst-case O(1) promise
```

This is **not** a claim that all Xray routing is O(1), or that all cost disappears
because V1 has bounds. The outer rule walk, target-domain/IP/process conditions,
legacy exact/domain maps and especially legacy regex have their existing costs.
Repeated attributes in configuration are included in A; large rulesets still cost
work. A shared decision view targets one combined recognition/validation result
(P <= 1 across routing); an independent-parser path can have P proportional to R and
therefore O(R*N) parsing. The implementation decision must state and measure that
difference, including long principals. Map hashing includes key-byte cost and has no
deterministic constant-time guarantee. Neither choice introduces A*F linear attribute
searches, identity sorting, G^2 clause simplification or request-local attribute hash
tables. No whole-ruleset bitset or global interned-ID engine is needed for the bounded
attribute set.

## 5. Integrate Without Hidden Regressions

If benchmarks justify the shared-view candidate, a private prepared-evaluation
entry in built-in `Rule`/`ConditionChan` is one option: pass the frame through the
known concrete `UserMatcher` path and delegate other conditions to `Apply(ctx)`.
Otherwise retain independent bounded evaluation and document its cost. Do not
change the public `Condition` or stable `routing.Context` interfaces for either
choice. Test helpers/standalone matching separately from whole-router calls so
their different frame lifetimes cannot hide repeated parsing.

Do not add an outer routing context wrapper merely to carry this cache. In
particular, do not change `ProcessNameMatcher`'s original-target behavior or
`ResolvableContext` visibility. Do not alter AsIs, DNS retry ordering,
`SkipDNSResolve`, route selection, webhook inputs, balancer picks or loopback
accounting. The Lua-script route path keeps its routing logic after the outer
defensive identity check, and is not silently reimplemented with this DSL.
Parser/compiler use in RPC and static helpers must be shared, but their evaluation
frames are separate from active requests.

Capture compiled matchers with the existing immutable rules snapshot, loaded once
for the decision and used in both DNS passes. Do not publish a separate mutable
attribute-ID registry or a separate atomic feature flag that can describe a
different rules generation. Failed AddRule/reload leaves the previous whole
snapshot intact. No hot-path lock, mutable matcher cache or reference from a
published rule to a user's frame is allowed.

## 6. Allocation And Optimization Gates

- Target: 0 allocations for strict parsing plus matching with a caller-owned view,
  including low-level invalid-input detection (before constructing an API error).
  Measure maximum valid data and rejection, not just a landing-only case.
  API diagnostics may allocate; distinguish them from hot-path validation.
- Verify `unsafe.Sizeof` of `IdentityView` in a unit test (`[128]factSpan` with four
  `uint16` suffix-relative offsets is 1024 bytes plus small header fields, not 4096 bytes
  of 64-bit `int`s) and verify that legacy/no-attribute checks leave the span array
  untouched without per-rule copies or retention beyond the decision.
- Verify escape analysis and **whole-router** allocation deltas. An interface
  wrapper, closure or prepared interface call can move a ~1 KiB view to the heap.
  A zero-allocation microbenchmark alone does not establish a zero-overhead router.
  The common canonical path's target is zero additional router allocations; a
  failure is a performance acceptance gap to fix/review, not a pass by assertion.
- Benchmark legacy-only routing, configured-but-never-reached new rules, late
  hits/full misses, maximum fact sets, shared landing groups and disjoint landing
  buckets. Record B/op and retained heap, not only ns/op.
- Before selecting the integration, compare shared and independent parsing at
  fixed suffix sizes with independently growing principal length/rule count and
  both DNS passes. Before selecting the new landing index, compare map and sorted
  variants at the small group counts actually expected and near compiler limits.
  Preserve the old domain map path in both experiments; record any CPU benefit,
  allocation/stack impact and changed internal signatures in the decision log.
- Include the new connection admission/revocation barriers in P09, separate from
  route-parser complexity: initial binds, pre-bound Hy2 children, Mux/XUDP publication,
  and close/read activity at increasing admitted-account counts. Existing Hy2
  `GetByEmail` scans accounts; do not hide that cost in an O(1) claim or multiply it
  per routing rule. Prefer existing account indexes/lifecycle ownership over a second
  global identity cache. Any index change needs its own Add/Remove/rollback/race tests.
- Do not add pooling, a mutable global cache, perfect hashing, generated machine
  code or a replacement routing engine preemptively. Any extra optimization needs
  measured benefit, ownership/cleanup tests and the same semantic/complexity oracle.

See [tests.md](tests.md) for deterministic operation-count gates and reproducible
benchmarks. No measured throughput/allocation improvement is claimed by this specification.
Connection binding/child fencing and coherent per-user closing snapshots follow
[contracts C3-C4](contracts.md#c3-binding-and-close-linearization); these are not
properties a fast string parser can establish. Shared parser placement is planned
under an independent `common/protocol/userroute` package so admission/router/control
users reuse grammar without introducing an import cycle or changing public contexts.
