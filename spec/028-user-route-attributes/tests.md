# Verification Plan: Structured User Matching

Status: **Implementing / qualification incomplete**, 2026-12-01. Parent:
[spec.md](spec.md), algorithm: [algorithm.md](algorithm.md). This file defines the
full required matrix; [implementation.md](implementation.md) distinguishes actual
new tests/results, frozen baseline evidence and pending consumer/remote gates.
The [executable acceptance matrix](acceptance.md) maps every active V requirement
and the dynamic transition D01-D15 sequence to named tests and explicit gaps.

## 1. Baseline Evidence And Independent Oracle

The design review executed these existing baseline tests successfully:

```sh
# Core, 9ae56d46eac35d7733e3939b449d3fda58d6edb3 (re-checked at 03c68d16)
go test ./app/router -run '^TestContractUserMatchingEdges$' -count=1
# Sidecar, c315cf5c262e255e6f6e990f4ad928cd960b787e
go test -race -run '^TestRouteSyncer' -count=1 .
```

They validate pre-feature behavior, not the new grammar. Preserve the
existing Core exact/domain/regexp vectors and Sidecar rendering cases, including
a principal without `@`. New-grammar evidence is recorded separately in the ledger.

For implementation tests, maintain a small independent semantic reference in
tests only: straightforward strict canonical checks (bare token byte comparison)
plus typed clauses and sets, not the production span/bucket/index code. Hand-labelled
examples must cover valid/invalid inputs—explicitly including `-` and digit sort-order
edges (`a` < `a-b` < `a0`)—so two parsers sharing a whole-segment sort bug cannot
validate one another. Cross-component golden vectors carry raw identity, expression,
normalized facts, parse status and expected result. Use synthetic accounts/landings
and local fixtures only.

## 2. Functional And Compatibility Matrix

V-001 through V-008 retain the original draft's requirement identities, extended
to the approved conjunction syntax rather than the superseded OR-only proposal.
V-025/V-026 are reserved: deployment verification is consumer-owned. V-025 moved
via Config draft012 C01 to deferred Config draft013 R01; V-026 remains Config
draft012 C02 for entry policy/compatibility. Port migration does not block that
work. Do not reuse these IDs or count them as active Core acceptance cases.
The matrix below contains 42 active Core/integration cases (V-001..V-024, V-027..V-044)
and those two reserved rows (V-025, V-026).

| ID | Case | Required oracle |
|---|---|---|
| V-001 | No attrs, several keys/values, principal without/with/multiple `@`, `+`, `;`, leading spaces, empty principal, empty identity `""` and explicit `@auto;…` | Shared identity vectors; last-`@` rule explicit, non-empty landing required when `;` present, principal byte-preserved; never guess a Portal account from `@` count |
| V-002 | New landing and old domain alias; no-attribute legacy exact/domain/regex, mixed case and legacy non-ASCII (including U+212A) | Match baseline where applicable; `landing:` and `domain:` agree on legacy suffixes; exact raw identities remain case-sensitive; destination domain unaffected |
| V-003 | AND within one alternative, OR between alternatives; AND with inbound/target domain/network | Full truth table, including an alternative whose last atom is false; no OR/AND inversion |
| V-004 | Uppercase suffix, unsorted/repeated keys/values, bare-token byte-order edge (`a=1;a-b=1;a0=1` valid vs whole-segment `a-b=1;a0=1;a=1` rejected, and `attr:a=1;attr:a-b=1;attr:a0=1` in expressions), non-canonical whitespace | Core rejects each non-canonical new identity/expression without repair; canonical bare-token-sorted form succeeds; principal/raw Stats not rewritten; legacy no-attribute case behavior unchanged |
| V-005 | Every delimiter error, empty landing (`alice@;mode=us`), empty/trailing atom/value, invalid ASCII, lengths/counts at limit and limit+1 | Static new account/rule fails `run -test` and startup; runtime update rejects without mutation; no partial attrs or landing-only rescue, panic or truncation |
| V-006 | Parser/matcher and full-router performance, plus `IdentityView` `uint16` span size check | All operation-count, `unsafe.Sizeof`, allocation and scaling gates in section 3; not one wall-time smoke assertion |
| V-007 | Started Core with real SS2 users and chosen loopback backends | Actual route/backend and raw user/domain counters agree; attributes do not depend on trusting client-provided text |
| V-008 | Old Core sees new prefixes/groups or suffixed identities | Demonstrate silent literal acceptance/domain miss; capability gate refuses activation before any producer changes |
| V-009 | `attr:bypass=finance;attr:bypass=google`, one value missing, duplicate atom | Both required; duplicate atom rejected as non-canonical; comma in predicate rejected, canonical comma-list in identity accepted |
| V-010 | Different/same repeated landing atoms; alternative/group raw limits | Both contradictory and duplicate landing atoms reject; raw bounds hold before internal OR-index deduplication |
| V-011 | Regex/raw full identity containing semicolons, whitespace and delimiters | Entire legacy entry preserved; no new splitting/trimming/normalization; typed groups cannot embed regex/literals |
| V-012 | Reserved-prefix literal or legacy suffix collision | Inventory/deploy gate reports it; no automatic reinterpretation or silent rewrite |
| V-013 | Candidate buckets for many landings and attr-only groups | Only matching landing/attr-only groups evaluated; same Boolean answer as independent oracle; outer first-rule order unchanged |
| V-014 | AsIs, IPOnDemand, IPIfNonMatch with deterministic fake DNS, SkipDNSResolve | Exact expected DNS calls and selected route; count parser invocations across both passes under the measured integration choice, without making parse-once a correctness prerequisite |
| V-015 | Process-name condition with original destination versus DNS-resolved destination | Preserve existing concrete ResolvableContext/original-target path; adding attrs must not silently resolve/reclassify it |
| V-016 | Reload/AddRule/AddUser/RemoveRule while requests run; invalid/non-canonical candidate | Each request uses one generation; failure retains old rules/users/counts and live service; no partial mutation; Sidecar prevalidates plan before removing old users |
| V-017 | Concurrent clients, repeated use of one matcher, cancelled/no-match decisions | Race-free; no previous user's attrs or stale frame; bounded memory and deterministic cleanup |
| V-018 | Targeted and nested balancer/fallback, loopback re-entry, spec018 static loop check, forced OB and API TestRoute | Same conditions/first-match/guard/spec018 behavior; each new decision has its own frame; no extra loopback or accounting wrapper |
| V-019 | Real gRPC `GetUserMatcherInfo`, `ListRule`, `GetConnections(user_rows: true, include_closing_users: true)`, rejected invalid user/rule, defensive invalid evaluation and independent `truncated` flags | C5 fields/versions/limits/Unicode profile match actual one-generation runtime; InvalidArgument and preserved live state; raw untrimmed user filter matches leading-space principal; no credentials in new fields |
| V-020 | Older gRPC server or service absent | Unavailable, not empty/healthy; reconnect rechecks capability, not assumed restart; no disk-derived runtime claims |
| V-021 | Ordinary Hy2 attr change: remove/add new attrs while QUIC connection stays open, then close and query per-user live/closing state | Cached owner identity proved before close; same Core/inbound instance has zero live/closing old objects only after actual completion; AuthHTTP publish/revalidate race refused; reconnect gets new attrs; unrelated peers stay alive |
| V-022 | TCP **and Unix-socket (`dsWorker`)** carriers across SS-2022, VLESS Mux.Cool (including `XUDP` `GlobalID`), sing-mux and AnyTLS; Hy2 `relay` attribute prohibition | Both `tcpWorker` and `dsWorker` bind and close `old` carriers/streams; `XUDP` sessions of `(inboundTag, lower(old))` are closed and cross-user/cross-inbound `GlobalID` reattach is refused; Hy2 `relay` rejects mutable attribute identities; unrelated owners preserved |
| V-023 | Raw Stats and user+domain traffic before/after attr change; Sidecar snapshot/restart | Raw identities remain distinct; principal aggregation follows its explicit consumer contract, with exact totals, no replay/recount or lost history |
| V-024 | Sidecar reverse/prefix mapping (`alice` vs `alice@gmail.com@landing-a`), empty-`DefaultRoute` `@auto;…` rendering, Portal grouping, `route_trace.py`, `route_loops.py`, `lifecycle.py`, `route_rename.py` and `cmd/xray-route-match` | Same shared vectors and Core semantics; plain usernames never prefix-collide with email accounts; `route_loops.py` never misses a loop through `landing:`/`attr:` rules; rename/lifecycle tools handle `landing:` |
| V-025 | Reserved; transferred via Config draft012 C01 to deferred Config draft013 R01 | Consumer deployment verification, not a Core test |
| V-026 | Reserved; transferred to Config draft012 C02 | Consumer deployment verification, not a Core test |
| V-027 | Same synthetic domain in multiple domain classes; IP-only/unsniffed requests | First matching rule wins; target domain and identity landing remain independent; no implicit attribute/default or extra DNS lookup |
| V-028 | Existing Lua routing, domain/IP/process conditions, headers attrs, webhook/route metadata | No semantic or invocation-count change; account attrs never overwrite connection/content attrs |
| V-029 | Internal helper/protocol bypasses admission with an invalid reserved-shape identity under normal rules, earlier non-user rule, default path, `forcedOutboundTag` and `routing.script` | Rejected at `DefaultDispatcher` before `getLink`/`WrapLink` creates `user>>>…` `Stats` or `OnlineMap` keys, and rejected with `routing.ErrRouteDropped` in `PickRoute`/`TestRoute`; zero loop-counter increment, zero Core shutdown |
| V-030 | Final-`@` discriminator: `bob@Example.com`, `alice;note@example.com`, `alice;mode=us`, `alice@landing-a;`, `alice@Landing-A;mode=us` | First three remain legacy with baseline semantics; last two reserve the new shape and reject; principal semicolons never activate strict parsing |
| V-031 | All non-`ToMemoryUser` admission paths: SOCKS5/HTTP account maps (JSON, direct protobuf, SOCKS-to-HTTP error propagation), SS-2022 single-user & relay destinations, AnyTLS `server.go` `New` direct protobuf error propagation, VMess `GetOrGenerateUser` | Canonical configured identities admit and route; malformed reserved-shape names fail `run -test`/startup or dynamic lookup without lower-case repair or misleading "email is required" errors; wrong/unconfigured credentials still reject; secrets never parsed as identities |
| V-032 | Valid identity without `mode`, without `bypass`, legacy identity and an unknown generic key | Absent fact predicate is false, not an error/default; other facts still match; Core does not enforce a consumer's mode enum/cardinality; explicit ordered fallback works |
| V-033 | Deterministic barriers after protocol lookup, around binding publication/revalidation, before child admission and around Hy2 SetUser/auth success; TCP and UDS | Both C3 orderings hold; close snapshot owns a published old entry or validation rejects an already removed one; no old payload after successful confirmation, no deadlock or late unowned carrier/child |
| V-034 | UA-6 replacement across three inbounds and regional slots; fail each definitive transition, including compensation | A successful new credential is removed before restoring old; reverse journal order and exact raw account restore; later inverse failure stays reconciling; AnyTLS/SS2 UDP disconnections honestly reported; unchanged slots/connections untouched |
| V-035 | One selected old closer blocked across repeat CloseConnections calls and user-row disappearance, plus an unrelated blocked user | Repeated zero pending cannot confirm; per-user closing remains visible until callback and owned retirement finish; releasing the unrelated user does not complete old and vice versa |
| V-036 | Live-to-closing snapshot interleavings, retirement before callback finish and callback finish before child/initializer join | Never absent from both sets while an obligation exists; zero confirmation occurs only after both complete; overlapping closes count once; no cached TTL-as-completion |
| V-037 | Core restart, second Core in same process, handler replacement under the same tag, gRPC reconnect and absent instance/closing fields | Instance changes interrupt the edit; fresh empty handler cannot complete old work; same-instance reconnect rechecks capability, not assumed restart; unavailable fields never become healthy zero |
| V-038 | Go Unicode lowercase profile: U+212A vs k, I/i/U+0130, non-ASCII principals, whitespace and byte-exact managers | Shared vectors use the declared Go Unicode profile, not JS locale/full case folding; raw principal bytes preserved and colliding slots refused within an inbound; unknown profile blocks rendering |
| V-039 | VMess static and generated identities with uppercase principal, valid structured suffix, malformed uppercase suffix, legacy names and existing cache entries | Validate before lookup; structured raw identity preserved; invalid generator input creates no cache/user and returns no user; legacy generated lowercase behavior unchanged |
| V-040 | Lost/timed-out mutation response followed by a read that overtakes the still-blocked mutation | Read snapshot is not a fence; no inverse/forward retry while outcome ambiguous, no false complete; late original write cannot be followed by an unjournaled conflicting restore |
| V-041 | Producer crash/resume at every journal boundary, newer desired edit and definitively retryable error budgets | Journal durable before mutation; one writer per account; resume only from actual same-instance settled state; no blind replay, all-user gap or unbounded loop; expired budget reports pending/failure |
| V-042 | XUDP initializing/detached/active sessions racing close and same GlobalID from another inbound/user | Owned placeholder precedes dial; initializer cannot publish after claim; cross-owner conflict neither reuses nor evicts another user's link; old link/children stay in closing state until joined |
| V-043 | Capability with no typed rules, hot invalid AddRule, compiler limits, exact loaded groups and old server response | Version/counters/groups describe one immutable generation, never a config guess or partial implementation; raw legacy groups remain unchanged; compile failure leaves generation/counts unchanged |
| V-044 | Consumer-controlled plain-identity rollback with pending closers/unknown edit, then supported Core downgrade rehearsal | Old Core not selected until structured identities are removed and same-instance closing proof obtained; preserved plain rules/credentials and raw historical Stats survive; C6 gates tested before any live rendering |

## 3. Complexity And Allocation Gates

Use test-only instrumentation or a counted internal evaluator, not production
Prometheus labels on every comparison. Count suffix scans/bytes, sort calls, tuple
comparisons, bucket/group visits and tested predicates. Counters themselves must
not affect the allocation benchmarks. No synthetic sleep or network RTT is used
as a parser-performance oracle.

| ID | Workload | Deterministic requirement |
|---|---|---|
| P01 | Independently varied principal/suffix sizes, 1/8/64/512 visited rules, hit last/miss and DNS retry | Compare independent parser and shared-view candidates; record recognition/full-parse counts and bytes, including mandatory pre-dispatch/defensive checks. Shared candidate targets one parse; repeated candidate reports its R*N scaling explicitly. Choose integration only after P08 results; no unmeasured signature change |
| P02 | Canonical F=0/1/8/32/128, independent of rule count | Zero identity sort calls; each key/value scanned/compared only a bounded number of times; view already sorted/unique |
| P03 | Descending/mixed-case/duplicate/whole-segment-sorted (`a-b` before `a`) input, invalid byte at beginning/middle/end and at limit+1 | Reject in O(N) validation steps with no repair/sort or partial admission; zero duplicate-union branch |
| P04 | A=1/8/64/512/2048 tested attrs, F=1/8/32/128, all miss last | At most A*ceil(log2(F+1)) fact-search tuple comparisons plus counted ordering work; no A*F scan |
| P05 | New landing maps versus sorted buckets, at representative small and near-limit group counts | Same semantic oracle; unrelated clauses not visited, no G^2 simplification. Compare measured hashing/comparisons and allocations; state expected versus worst-case costs honestly. Existing legacy domain map remains unchanged |
| P06 | Repeat hot add/remove of expressions; 100000 distinct user identities | No persistent per-user entries; published matcher footprint follows current compiled inputs, not historical usernames |
| P07 | Caller-owned strict validator + matcher, canonical and invalid near-limit data | `testing.AllocsPerRun` is zero for bounded low-level validation/matching; report error-formatting allocation separately; assert `uint16` span size (`[128]factSpan` == 1024 bytes) and no per-rule copies; derive capacity from maxKeys*maxValuesPerKey, with checked writes at each boundary |
| P08 | Whole Router + Dispatcher: legacy only, typed configured but not reached, late hit, DNS second pass | Compare B/op and allocs/op to frozen baseline; canonical feature path targets zero additional allocations and no eager multi-KiB stack zeroing on legacy requests; inspect escape analysis, not only microbenchmarks |
| P09 | First bind, pre-bound Hy2 children, Mux/XUDP creation/reattachment and concurrent closing reads with 1/20/200 accounts | Report lookup/lock/scan costs independently of parser work; no per-rule account scan, added global hot lock or user-history growth; no deadlock under slow closers; legacy/unused whole-path budget applies with the barrier enabled |

Keep P04's membership counter separate from P03's validation steps and landing
comparisons; combining them makes a logarithmic bound meaningless. For tiny sets
handle zero correctly instead of hiding a linear loop behind a constant cap.
The oracle complexity asserts counts, while wall time is separately measured.

Benchmarks vary identity length independently from rules/groups/facts and report
each dimension, including principal length separately from suffix length: no
per-user rule generation to manufacture a comparison. Include
legacy raw/regex as separately labelled measurements, outside the new typed-path
bound. Use canonical common-prefix key/value fixtures (including `-` and digit tokens)
and separately measure reverse ordered, uppercase, duplicate-segment and limit+1
rejection paths.

Run at least ten samples on the same machine/toolchain with fixed CPU settings
and retained raw results. Compare with `benchstat` when available. The V1
legacy-only and configured-but-unused CPU regression budget is 5%; review confidence
intervals and repeated samples rather than a single fragile wall-clock assertion.
The V1 budget is <=5% regression for legacy-only/configured-but-unused whole-path
CPU and zero additional common canonical-path allocations. Compare at least ten
paired samples with 95% confidence intervals; an interval crossing the limit is
inconclusive and needs more samples or a documented spec revision, not a pass. Do
not claim universal throughput across machines or call a failed allocation target passed.

## 4. Fuzz And Property Tests

- Independently fuzz raw identity bytes and typed expressions, bounded by explicit
  limits. Include Unicode, invalid UTF-8, NUL/CR/LF, leading/trailing principal spaces,
  ambiguous `@`, empty landing/segments, duplicate floods, `-`/digit key ordering edges,
  semicolons in raw/regex entries and malformed operators.
- Explicitly separate legacy and new-shape corpora using the final-`@`/suffix-`;`
  discriminator. Upper-case legacy emails, no-`@` usernames and principal-only
  semicolons must not be rejected by the strict parser's new bounds. Trailing `;`
  after the last `@` must not escape into the legacy corpus.
- For accepted inputs, compare production matching/status to the independent
  reference and require AND/OR laws and principal byte preservation. In producer
  tests, require canonicalization idempotence (using bare-token byte order) and
  permutation/duplicate-set invariance; submit the raw non-canonical forms separately
  and require Core rejection. Do not mistakenly assert Core normalization as a
  successful parse.
- For invalid configuration, require a build error and unchanged old snapshot;
  for invalid new identities, require admission failure and explicit pre-Stats
  defensive rejection, not landing-only/default rescue. No panic/out-of-bounds access.
- Fuzz the strictly ordered `uint16` suffix-relative span representation, lookup
  boundaries, zero facts, negative lookups before/after the range and long principals
  (`> 64 KiB` in test corpus) proving principal length never overflows `uint16` suffix
  offsets. Keep input-length scaling and comparator-count assertions alongside corpus replay.

## 5. Repeatable Commands

Use a stable new `UserRoute` name family. First prove test/benchmark discovery;
zero matching tests or fuzz targets is not a pass. Execution evidence belongs in
[implementation.md](implementation.md); this command list is not a passing receipt.
Place each fuzz target in its owning package.

```sh
go test ./app/router/... ./infra/conf ./common/protocol/... ./proxy/socks ./proxy/http ./proxy/anytls ./proxy/shadowsocks_2022 ./proxy/vmess/... ./app/dispatcher ./app/proxyman/... ./transport/internet/hysteria ./common/mux/... -list 'UserRoute'
go test ./app/router/... ./infra/conf ./common/protocol/... ./proxy/socks ./proxy/http ./proxy/anytls ./proxy/shadowsocks_2022 ./proxy/vmess/... ./app/dispatcher ./app/proxyman/... ./transport/internet/hysteria ./common/mux/... -run 'UserRoute' -count=1
go test -race ./app/router/... ./infra/conf ./common/protocol/... ./proxy/socks ./proxy/http ./proxy/anytls ./proxy/shadowsocks_2022 ./proxy/vmess/... ./app/dispatcher ./app/proxyman/... ./transport/internet/hysteria ./common/mux/... -run 'UserRoute' -count=10
go test ./app/router -run '^$' -bench 'UserRoute' -benchmem -count=10
go test ./common/protocol/userroute -run '^$' -fuzz '^FuzzUserRouteIdentity$' -fuzztime=60s
go test ./common/protocol/userroute -run '^$' -fuzz '^FuzzUserRouteExpression$' -fuzztime=60s
go test -race ./app/router/... ./features/routing/... ./app/dispatcher ./app/proxyman/... ./common/mux/... -count=1
bash .github/check-gofmt.sh
go vet ./...
go test ./...
```

Protocol matrix, consumer suites, native client checks and rollback evidence are
separate from those unit commands. After committed implementation, use the normal
dual-platform Core build wrapper and authorized Akile stability gates; do not
replace approved binaries or assume a parsed config proves correct routing.

Retain source/toolchain/CPU identity, test names/exit codes, discovery output,
golden-vector version, comparator counts, allocation/heap and benchmark samples,
real RPC/backend evidence, carrier transitions and all skips/failures. Baseline
tests, a design bound and a working optimized implementation are three different
claims; this specification provides the first review evidence and the second design only.

## 6. Task Ownership And Evidence

[tasks.md](tasks.md) maps all UA requirements and V/P cases to Core work or explicitly
consumer-owned gates. V-023/V-024/V-034/V-040/V-041/V-044 require the adopting consumer
specs and actual client behavior; a Core-only unit suite cannot mark them complete.
New vectors/fixtures must distinguish the current pending/count behavior from the
new closing observation, and the old race schedule from the new barrier. Keep expected
failures against the pre-feature tree as negative controls. The implementation ledger
records executed subsets and gaps; no consumer or remote qualification is inferred.
