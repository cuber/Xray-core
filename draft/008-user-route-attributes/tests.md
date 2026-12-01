# Verification Plan: Structured User Matching

Status: **Draft**, 2026-11-27; revised 2026-12-01. Parent: [spec.md](spec.md), algorithm:
[algorithm.md](algorithm.md). Proposed tests do not exist unless labelled baseline.
This documentation update runs no new-feature implementation, build or deployment.

## 1. Baseline Evidence And Independent Oracle

The design review executed these existing baseline tests successfully:

```sh
# Core, 9ae56d46eac35d7733e3939b449d3fda58d6edb3 (re-checked at 03c68d16)
go test ./app/router -run '^TestContractUserMatchingEdges$' -count=1
# Sidecar, c315cf5c262e255e6f6e990f4ad928cd960b787e
go test -race -run '^TestRouteSyncer' -count=1 .
```

They validate current behavior, not the unimplemented new grammar. Preserve the
existing Core exact/domain/regexp vectors and Sidecar rendering cases, including
a principal without `@`. No claim that AND groups or attrs are already working.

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
The matrix below contains 32 active Core/integration cases (V-001..V-024, V-027..V-034)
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
| V-019 | Real gRPC `GetUserMatcherInfo`, `ListRule`, `GetConnections(user_rows: true)`, rejected invalid user/rule, defensive invalid evaluation and `truncated` flag semantics | Strict canonical admission and UA-6 revocation capabilities advertised; InvalidArgument and preserved live state; untrimmed user filter matches leading-space principal; no credentials in new fields |
| V-020 | Older gRPC server or service absent | Unavailable, not empty/healthy; reconnect rechecks capability, not assumed restart; no disk-derived runtime claims |
| V-021 | Ordinary Hy2 attr change: remove/add new attrs while QUIC connection stays open, then `CloseConnections(users: [old])` + `GetConnections(users: [old], user_rows: true)` | Cached owner identity proved before close; `CloseConnections` reports `pending == 0` and closes `old` QUIC conn + UDP sessions; `AuthHTTP` race with concurrent `DelByEmail` refused; reconnect gets `new` attrs; unrelated peers stay alive |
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
| V-033 | Post-lookup / pre-bind handshake race: VLESS/Trojan connection passes `validator.Get` (`old`) and pauses before reading target address while UA-6 `Replace + Close + Confirm` runs, then finishes header and dispatches | `boundDispatcher` detects at first bind that exact `old` is no longer in `UserManager`, cancels/closes the connection and refuses dispatch/Mux.Cool carrier creation; zero leaked `old` route dispatches |
| V-034 | UA-6 end-to-end 5-step protocol, Step 3 compensation and `autoAliasRouting` slot isolation across case-insensitive (SS-2022/VLESS) and byte-exact (AnyTLS/Hy2) managers | Injected `AddUser(new)` failure on one inbound immediately restores `old` on prior inbounds and closes nothing; mixed-case principal `Alice@…` deletes/replaces cleanly on AnyTLS/Hy2 via exact bytes; attribute edit on primary slot leaves regional alias accounts and their active connections untouched |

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
and retained raw results. Compare with `benchstat` when available. Proposed
legacy-only and configured-but-unused CPU regression budget is 5%; review confidence
intervals and repeated samples rather than a single fragile wall-clock assertion.
The numeric budget remains subject to approval/inventory; do not claim universal
throughput across machines or call a failed allocation target passed.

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

## 5. Future Commands After Implementation Authorization

Use a stable new `UserRoute` name family. First prove test/benchmark discovery;
zero matching tests or fuzz targets is not a pass. Commands below are planned,
not executed by writing the draft. Place each fuzz target in its owning package.

```sh
go test ./app/router/... ./infra/conf ./common/protocol ./proxy/socks ./proxy/http ./proxy/anytls ./proxy/shadowsocks_2022 ./proxy/vmess/... ./app/dispatcher ./app/proxyman/... ./transport/internet/hysteria ./common/mux/... -list 'UserRoute'
go test ./app/router/... ./infra/conf ./common/protocol ./proxy/socks ./proxy/http ./proxy/anytls ./proxy/shadowsocks_2022 ./proxy/vmess/... ./app/dispatcher ./app/proxyman/... ./transport/internet/hysteria ./common/mux/... -run 'UserRoute' -count=1
go test -race ./app/router/... ./infra/conf ./common/protocol ./proxy/socks ./proxy/http ./proxy/anytls ./proxy/shadowsocks_2022 ./proxy/vmess/... ./app/dispatcher ./app/proxyman/... ./transport/internet/hysteria ./common/mux/... -run 'UserRoute' -count=10
go test ./app/router -run '^$' -bench 'UserRoute' -benchmem -count=10
go test ./app/router -run '^$' -fuzz '^FuzzUserRouteIdentity$' -fuzztime=60s
go test ./app/router -run '^$' -fuzz '^FuzzUserRouteExpression$' -fuzztime=60s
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
claims; this draft provides the first review evidence and the second design only.
