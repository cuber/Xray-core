# Parser And Router Qualification Follow-Up

Date: 2026-12-01. Scope: Core028 P01-P08 parser/router evidence only; P09,
Dispatcher pairing, inbound ownership and Hy2 qualification have other owners.
Parent contracts: [algorithm.md](algorithm.md), [tests.md](tests.md).

## Status And Authority

The initial editing phase ran no Go test, compilation, SSH, commit or deployment.
The coordinator subsequently granted one exclusive local parser/router slot;
the completed runs and residual risks are recorded below. The slot was explicitly
released after the last escape compilation exited, and later revoked/transferred
by the coordinator. **No further test/compile/benchmark is authorized without a
new slot.** Only this document changed after release.

The existing five-percent/95-percent-confidence and zero-additional-allocation
requirements remain unchanged. Passing the executed correctness/allocation
subsets is not passing the outstanding frozen-control whole-path CPU gate.
No approved binary, pin, production feature or capability is enabled here.

The patch is limited to `common/protocol/userroute/{identity.go,group.go,
testhooks*.go,*qualification*_test.go}`, `app/router/{condition.go,router.go,
user_route_hooks*.go,user_route_qualification*_test.go}` and this document.
Concurrent changes to other workers' files are not this increment.

## Instrumentation Boundary

`testhooks.go` and `user_route_hooks.go` use `!xray_testhooks`: only empty
functions and compile-time constants, no runtime state, atomics, locks, user
references or callbacks. The dedicated tagged variants contain atomic numeric
counters and never retain input strings. No public stable Context/Condition
interface, account, rule-publication structure or parser result layout changes.
`xray_testhooks` is exclusively a qualification test-build option, never a
production/candidate-deployment build tag.

Instrumentation is located at the real operations:

- `IsStructured`, `View.Parse`, and strict `scan` entry, distinguishing recognition,
  full view extraction and validation-only scans;
- every actual `IndexByte`/`LastIndexByte` search used by the identity pipeline;
- each token byte actually visited, each adjacent bare-key/value ordering comparison,
  each checked fact write, membership invocation and binary-search tuple probe;
- actual `Group.Match` entry and predicate execution;
- compiler comparison-sort and adjacent deduplication comparisons;
- actual routing passes/rule visits and landing/attribute-only map lookups.

A successful forward search reports `index+1` logical bytes; a reverse search
reports `len(s)-index`; a miss reports its entire searched slice. These are actual
search-result ranges, **not an input-length substitute and not SIMD instruction,
physical load or machine comparison counts**. Tagged ordering instrumentation
counts the logical common prefix through the first differing byte, separately
from token validation and membership tuple probes. It does not claim how many
bytes the compiler/runtime loads. Go map internal hashing/probes are opaque:
record actual map calls, group visits, CPU and allocations; do not invent hash
comparison counts. Sorting is compile-only; the parser source dependency check,
canonical fact-order assertions and unchanged-span legacy test guard that boundary.

`ResetTestWork`/`ReadTestWork` exist only in the tagged leaf build. They let the
Dispatcher owner measure the real outer backstop without wrapping Context or
inferring work from identity length. Snapshots/resets require a quiescent
qualification workload; tagged counters are not production telemetry. All CPU
and allocation benchmarks use the standard build, not tagged instrumentation.

## Required Qualification Matrix

| Gate | Added evidence |
|---|---|
| P01 | Principal padding 0/64/65536, F=1/8/32/128, R=1/8/64/512, late hit/miss and actual DNS second pass. Compare shared `PickRoute` with a test-only independent candidate that invokes the same production Conditions/parser at each reached matcher. The candidate also performs its own mandatory defensive validation and loads one rules snapshot. No per-user rule generation. |
| P02 | F=0/1/8/32/128: exact fact writes/token visits/key and value ordering counts, canonical span order, and bounded logical scan/ordering work. F=0 remains PLAIN, not a fabricated empty structured identity. |
| P03 | Beginning/middle/end invalid bytes, uppercase, descending/duplicate values/keys, whole-segment rather than bare-token sorting, trailing delimiter and suffix limit+1. Assert exact rejection class, bounded measured work and no exposed partial facts. Common-prefix 32-byte keys/64-byte values retain bare-token order. |
| P04 | The tagged hook independently counts real membership calls/tuple probes for A=1/8/64/512/2048 and F=0/1/8/32/128. Recognition, validation and ordering remain separate from the logarithmic membership bound. Existing comparison-return tests remain unchanged. |
| P05 | Map and sorted-index experiments share compiled groups and an independent fixture-coordinate truth oracle, at G=1/2/8/32/64/128, shared/disjoint landings and hit/miss. Count actual bucket/group/predicate visits, sorted logical comparisons, compiler sorting/dedup work and allocations. Assert only the attribute-only and actual-landing buckets are visited. Preserve legacy domain/exact/regex matching. |
| P06 | Route 100000 distinct 1KiB-principal identities through one Router while doing 100 real AddRule/RemoveRule cycles. Assert 200 successful publications, one remaining compiled rule/two atoms, unchanged matcher map footprint and bounded post-GC live heap/object deltas. No route frame or user history is retained in a published matcher. |
| P07 | Exactly 512 suffix bytes/128 facts, invalid near-limit inputs and limit+1: low-level Validate/Parse/Match must allocate zero; API formatting is a separately labelled benchmark. Assert four uint16 offsets per span (1024-byte array), capacity derivation and untouched spans on legacy reuse. Include the actual formatted Router rejection separately. |
| P08 | Whole PickRoute allocations for legacy, configured-but-unreached, typed late hit/full miss and real DNS second-pass hit/miss at R=1/8/64/512. Compare structured allocations with equivalent legacy paths, not an isolated parser benchmark. A self-contained frozen-compatible whole-Router fixture adds legacy-late/unused-early/DNS-second CPU+B/op controls. Escape analysis and Dispatcher pairing remain required. |

The selected shared implementation currently performs **two recognition calls,
one full View parse and one strict extraction scan per structured PickRoute**,
independent of R and of the second DNS pass. It does not claim one recognition.
The separate Dispatcher validation adds one recognition and one validation-only
strict scan. The independent candidate executes one defensive recognition/scan
plus two recognitions and one full parse per reached structured user matcher.
These expected counts passed the executable tagged checks, including the real
DNS second-pass path. Recognition-only work is not reported as full parsing.

The retention test's 8MiB allowance is for bounded runtime/protobuf noise after
warm-up and explicit GC, not a parser/CPU budget waiver. Retaining 100000 1KiB
principals would exceed 100MiB and fail. Structural publication assertions are
independent of the heap allowance. The coordinator should retain raw memory
deltas and repeat in an otherwise quiet process; benchmark timing does not include GC.

## Executed Evidence

Executed sequentially on Darwin/arm64, Apple M4 Pro. Base HEAD was
`65cc13ba4e9f502943de8872d6ceab5cf524efd3`, with this uncommitted increment and
the other workers' changes. The thirteen owned Go files are bound to the private
`parser-router-source.sha256`; all thirteen hashes still matched after the runs.
This is not a claim that the combined worktree is committed or qualified as a
production candidate.

Private evidence root: `../xray-config/.cache/spec028-remediation-20261201/`.
No test from another package was selected; normal package dependency compilation
is not a separately executed dependency test. Full package runs, not just the
new qualification family, were selected for correctness and race checks.

| Log | Exit/result | Reported package times (leaf / router) |
|---|---|---|
| `parser-router-normal.log` | 0 / PASS; 123 top-level PASS records, no skips | 0.430s / 1.306s |
| `parser-router-tagged.log` | 0 / PASS; 131 top-level PASS records, no skips | 0.434s / 1.958s |
| `parser-router-race.log` | 0 / PASS; complete packages, no race report or skips | 1.475s / 5.611s |
| `parser-router-tagged-race.log` | 0 / PASS; complete packages, no race report or skips | 1.678s / 7.683s |
| `parser-router-bench10.log` | 0 / PASS; 146 cases, exactly 10 samples each (1460 complete records) | 11.093s / 167.296s |
| `parser-router-escape-leaf.log` | 0 / compiler diagnostics; no tests selected | 0.526s / 0.502s |
| `parser-router-escape-router.log` | 0 / compiler diagnostics; no tests selected | router 3.287s |

Package times exclude some tool startup/compilation. All launched processes have
exited. No Core release binary was built, no SSH was used and no commit/push or
deployment occurred. The initial suggested race `count=3` was not executed:
the granted slot instead ran each **complete** normal/tagged package race suite
once. Do not cite three repetitions from the earlier command proposal.

### Counted Work And Retention

- P01: all 192 principal/fact/rule/hit-or-miss/DNS combinations passed. At
  K=65562, S=406, F=128, R=512 with DNS retry, the shared Router performed
  2 recognitions, 1 parse and 133159 logical search bytes. The independent
  candidate performed 2049 recognitions, 1024 parses and 136421998 logical
  search bytes. The separate admission backstop measured 1 recognition,
  1 validation-only scan and 67182 logical search bytes. These counts come from
  executed operations, not multiplication of input length by the expected R.
- P02/P03: exact rejection classes, invalid beginning/middle/end, canonical
  bare-token ordering and capacity tests passed. The F=128 leaf example wrote
  128 facts, visited 270 token bytes, compared 7 adjacent keys and 120 adjacent
  values, with 239 logical ordering bytes. The 32-byte-key/64-byte-value
  common-prefix fixture recorded 1 key comparison, 2 value comparisons and
  160 logical ordering bytes. Legacy reuse left the fact array unchanged.
- P04: all A/F combinations passed the actual tuple-probe bound, independently
  of recognition, validation, ordering and landing lookup counts.
- P05: all semantic/oracle/zero-allocation and visit checks passed. At 128
  disjoint landings, map lookup made 2 bucket calls and visited exactly 1 group;
  sorted lookup made 2 index lookups/15 logical comparisons and visited 1 group.
  With all 128 alternatives sharing a landing, both actually visited 128 groups.
  Reversed compiler input at G=128 recorded 139 sorting comparisons and 127
  adjacent dedup comparisons, not an all-pairs simplification.
- P06: 100000 unique 1KiB-principal identities plus 100 real AddRule/RemoveRule
  cycles passed. The final generation advanced by 200, with one live typed rule,
  one alternative/two atoms and unchanged matcher map shape. Normal post-GC
  live-heap delta was -136 bytes/-3 objects; tagged delta was -584 bytes/-7
  objects. This supports no retained user-history growth in this workload, not
  a universal heap claim for every protocol/component.

### Allocation And Timing Results

All 146 benchmark cases completed ten standard-build samples at `-cpu=1` and
`-benchtime=100ms`. The seven near-limit valid/invalid leaf cases and sentinel
diagnostic path were consistently **0 B/op, 0 allocs/op**. Formatting was kept
separate: the generic formatted API-error benchmark used 112 B/2 allocations;
the actual formatted Router rejection used 360 B/4 allocations. Invalid detection
itself was not charged with those API diagnostic allocations.

| Whole PickRoute case, at every R=1/8/64/512 | B/op | allocs/op |
|---|---:|---:|
| Legacy late hit | 80 | 1 |
| Typed configured but not reached | 80 | 1 |
| Typed late hit | 80 | 1 |
| Typed complete miss | 0 | 0 |
| Legacy DNS second-pass hit | 144 | 2 |
| Typed DNS second-pass hit | 144 | 2 |
| Typed DNS second-pass miss | 64 | 1 |

The added structured frame did not introduce a ~1KiB heap allocation. P07's
zero-allocation leaf target and P08's equal Router allocation sub-gate passed;
this table is not the separate Dispatcher/frozen-control CPU comparison.

Representative map/sorted negative-lookup medians from ten samples (ns/op):

| Alternatives | Layout | Map | Sorted |
|---:|---|---:|---:|
| 1 | Disjoint | 26.655 | 19.250 |
| 8 | Disjoint | 29.530 | 30.690 |
| 128 | Disjoint | 24.005 | 45.840 |
| 1 | Shared landing | 26.160 | 19.235 |
| 8 | Shared landing | 92.920 | 86.475 |
| 128 | Shared landing | 1149 | 1161 |

Both variants were always 0 B/0 allocations. Sorted lookup helped the tiny
single-bucket fixture; map lookup helped the near-limit disjoint fixture.
There is no universally faster index in these measurements. Retain the existing
map pending the coordinator's final choice; no index rewrite is justified by
claiming either deterministic constant-time hashing or a universal sorted win.

For principal padding 4096/F=128/DNS retry, shared versus independent median
times were 2050/5575 ns at R=1, 9072.5/245753 ns at R=64, and
59680/1951204.5 ns at R=512. Both retained the same 144 B/2 allocations.
These are local candidate-choice measurements, not frozen-control confidence
evidence: Go `-count=10` groups consecutive samples rather than alternating
candidate/control order. No <=5% or 95% confidence pass is inferred from them.

### Escape And Inlining: Passed Subset And Open Risk

The default hooks themselves all report `can inline ... cost 0`. The leaf
compiler reports `scan`'s view and `View.Parse`'s receiver as not escaping.
Router diagnostics report the expected returned `Route` escape, raw/view
**content** leakage and formatted error allocations; the structured
`&userEvaluation{...}` does not escape and no local View frame is reported as
`moved to heap`. The observed 80 B/1 allocation and 144 B/2 allocations agree
with the expected Route/DNS result objects, not a hidden span-array allocation.

**Residual instrumentation CPU risk:** although the empty hooks inline, the
added `indexByte` and `compareTokens` thin wrappers do not inline on this compiler:
their costs are 83 and 82 against budget 80. `lastIndexByte` does inline (cost 46).
Do not claim that instrumentation introduced zero CPU overhead solely because
its hooks disappear. No code was changed after slot release; any wrapper
adjustment and rerun requires a new slot. The coordinator's interleaved
frozen-control CPU/Dispatcher qualification must resolve this risk before the
overall performance gate can pass.

## Executed Serial Commands

Executed from the Core root, with output redirected to the corresponding log
above. These commands are historical evidence, **not authorization to rerun**.

```sh
go test ./common/protocol/userroute ./app/router -count=1 -p=1 -parallel=1 -timeout=15m -v
go test -tags=xray_testhooks ./common/protocol/userroute ./app/router -count=1 -p=1 -parallel=1 -timeout=15m -v
go test -race ./common/protocol/userroute ./app/router -count=1 -p=1 -parallel=1 -timeout=15m -v
go test -tags=xray_testhooks -race ./common/protocol/userroute ./app/router -count=1 -p=1 -parallel=1 -timeout=15m -v
go test ./common/protocol/userroute ./app/router -run '^$' -bench '^BenchmarkUserRouteQualification' -benchmem -count=10 -cpu=1 -benchtime=100ms -p=1 -parallel=1 -timeout=15m
go test ./common/protocol/userroute ./app/router -run '^$' -gcflags='github.com/xtls/xray-core/common/protocol/userroute=-m=2' -p=1 -parallel=1
go test ./app/router -run '^$' -gcflags='github.com/xtls/xray-core/app/router=-m=2' -p=1 -parallel=1
```

The last two commands are **test compilations**, not correctness runs. Retain
raw diagnostics for `View`, `pickStructuredRoute`, `userEvaluation`,
`applyUserView`, `pickRouteWithUser`, `Route` and DNS `ResolvableContext`; do not
mistake expected Route/DNS result allocation for a newly escaping 1KiB View.
Each package pattern has its own invocation so compiler flags are not accidentally
passed as another compiler's positional argument.

For a frozen control, copy **only**
`app/router/user_route_qualification_baseline_test.go` unchanged into the
coordinator-owned isolated control source. Pair its benchmark against the same
file on the candidate, at least ten interleaved pairs, fixed machine/toolchain/CPU,
retaining 95% confidence intervals. Do not copy feature-private helper files to
the pre-feature tree. The standalone shared/independent and map/sorted experiments
measure those choices, not the five-percent whole-path frozen-baseline budget.
No index replacement or new performance pass is claimed before those results.

## Reopened Optimization: Compiled Rule Plans

The coordinator reopened implementation after the initial paired measurement.
`paired-summary.json` and all original failed logs remain unchanged. Its first
checker classified all 30 cases with one five-percent rule; the coordinator
subsequently clarified that raw PickRoute microbenchmarks and `literal_*`
fixtures with `Qualification@landing;mode=us` are diagnostics, not plain-legacy
five-percent cases. The whole-path legacy/configured-unused budget, including
the ownership barrier where applicable, remains unchanged. Allocation parity
still applies to structured feature cases. Averroes owns new no-attribute
`legacy_late`/`legacy_dns` paired fixtures; this worker did not edit them.

The earlier non-inlined wrapper risk was separately addressed by main: default
search forwarding lives in `common/protocol/userroute/search.go` under
`!xray_testhooks`, and tagged counting remains separate. This increment preserves
that change and does not modify the leaf parser/search files.

### Selected Implementation

- The only `config.go` change is the explicitly authorized private
  `Rule.userPlan` field. `user_route.go` compiles a private immutable plan before
  the existing Rule is published; there is no second atomic table or feature flag.
- Recursive ConditionChan/type inspection occurs only during compilation.
  The runtime plan preserves the original flattened AND order/short-circuiting.
  Non-user predicates receive the unchanged original concrete Context, including
  DNS ResolvableContext. Rules without a user predicate call their old
  `Condition.Apply` directly.
- Single pure-literal predicates reuse the existing immutable exact-user map;
  other single matchers directly use legacy metadata or the validated view.
  Mixed plans call the original non-user Apply and direct user evaluation in order.
  Raw/regex/typed precedence and outer invalid-identity defense are retained.
- `UserMatcher.applyView` no longer reads landing or searches empty group maps
  when no landing/group predicates exist. No account lookup, persistent user
  cache, global hot lock, public Context/Condition interface or runtime API changes.
- Original Condition/Config objects remain available to the same-generation
  control-plane metadata. Failed reload does not publish a plan; a successful
  reload during DNS resolution does not change an in-flight decision's snapshot.

The runtime recursive `applyUserView` helper was removed. The plans retain only
compiled conditions/maps, never a request view, principal or last matching user.
The existing publication/add/remove and 100000-identity retention checks run
against this implementation without weaker bounds.

### Red/Green And Final Checks

Private logs continue under the same remediation root:

| Log | Actual result |
|---|---|
| `router-plan-before-integration-red.log` | Exit 1, both new integration assertions fail before Rule plans are attached; retained |
| `router-plan-correctness.log` | Exit 0, selected Router UserRoute/Reload family, 0.608s |
| `router-plan-tagged-correctness.log` | Exit 0, same tagged family including counted-work assertions, 1.138s |
| `router-plan-final-race.log` | Exit 0, final selected default family, 2.092s |
| `router-plan-final-tagged-race.log` | Exit 0, final selected tagged family, 4.042s |
| `router-plan-dispatcher-regression.log` | Exit 0, existing flat-plan binary's real header/webhook, script, native process-original/resolved and allocation-pair test groups all PASS |

New tests cover nested condition order, every short-circuit point, original
plain/DNS context identity, empty/invalid matchers, exact-map defensive rejection,
whole Rule/plan publication, invalid-reload retention and reload during the
actual DNS second pass. Existing independent truth tables, metadata/concurrency,
allocation and bounded-work assertions were not removed or reduced.

Dispatcher binaries were compiled before the coordinator's instruction not to
recompile Averroes' paired file. Subsequent Dispatcher checks and benchmarks used
those existing binaries only. They do not execute the later pure-legacy fixture
additions or qualify the latest combined source. Fresh Router tests cover the
final plan source. `router-plan-final-source.sha256` binds the five router code/
test files and the preserved default `search.go`. No approved build artifact,
source pin, commit, push or deployment changed.

### Measured Choices, Rejected Experiments And Remaining Budget

The same six existing whole-Dispatcher cases were measured with three standard
samples (`-cpu=1`, `-benchtime=150ms`), with every run exiting 0 and allocation
parity unchanged. Feature-input `literal_late/R512` medians were:

| Implementation | ns/op |
|---|---:|
| Before this optimization | 8319 |
| Empty-fact/group guard only | 5769 |
| Flat/exact plan plus guard | 3748 |

Three alternating candidate/frozen-control pairs (`router-plan-pair-*`) measured
the final selected flat/exact implementation. Geometric mean ratios were:

| Existing case | Candidate/control | Meaning |
|---|---:|---|
| `legacy_only/R1` | 1.0302 | Critical legacy budget; three pairs are not qualification |
| `legacy_only/R512` | 1.0986 | Residual concern; R does not lengthen this fixture's reached rule chain |
| `typed_unvisited/R1` | 1.1090 | Residual critical configured-unused concern |
| `typed_unvisited/R512` | 1.0014 | Three-pair diagnostic only |
| `literal_late/R1` | 1.3529 | Structured identity/old exact rule; feature cost diagnostic, not legacy five-percent classification |
| `literal_late/R512` | 0.7468 | Same feature-input diagnostic; large-rule improvement |

All these benchmark pairs retained 480 B/12 allocations. Three pairs do not
establish the required ten-pair/95-percent-confidence whole-path result. In
particular the selected implementation is **not declared to have passed the
critical legacy/configured-unused CPU gate**.

Two extra hypotheses were measured and reverted, rather than accumulating
unproven fast paths:

- Removing one legacy private-call forwarding layer (`router-plan-hot-compare-*`)
  gave hot/flat ratios 1.0410 for legacy R1 and 0.9834 for unused R1, with no
  consistent benefit; the duplicated entry logic was removed.
- A pure-domain-map plan specialization (`router-plan-domain-pair-*`) gave
  domain/flat ratios 1.0856/0.9968 for legacy R1/R512 and 0.9721/1.0039 for unused
  R1/R512. It did not reliably fix the critical cases; both the extra field and
  branches were removed. Its candidate binary/logs are experiments, not the
  final selected source.

A separate three-second single-case sampling run used only existing binaries:
flat-plan legacy R1 was 283.7 ns/op versus control 277.9 ns/op, with allocation
parity. Both raw profiles and `router-plan-*-cpu-top.log` are retained. Sampling
was dominated by `runtime.kevent`; it is not used to attribute nanosecond deltas
or certify the five-percent gate. No further profiling/benchmarks are authorized
after the explicit slot release at the end of this increment.

All processes launched by this worker exited. Source is ready for integration
and the coordinator's combined format/full/race and correctly classified paired
run. After release this worker performs only documentation/static checks.

## Remaining Coordinator Work

- Freeze the combined source only after inbound/Hy2/native-XUDP workers finish.
- Complete Dispatcher/ownership-barrier paired allocations/CPU and interleaved
  frozen-control whole-path confidence evidence, including the real no-attribute
  multirule chains. Do not classify raw microbenchmarks or structured-identity
  feature cases as plain-legacy budget cases. The critical legacy/configured-unused
  five-percent budget remains open, with no waiver.
- Recheck final combined source default-build escape/format/full/race after main's
  search forwarding, SS2 removal-lock fix and this compiled-plan increment.
- P09, C3/C4 protocol barriers and remote gates retain their separate owners.
- Update the authoritative overall qualification status only from executed,
  source-bound evidence. This note does not mark SC-004 or Core028 complete.

## Tag-Only Dispatcher Increment (2026-12-01)

The coordinator granted a new exclusive local performance slot after the frozen
increment above. Config052 remains frozen; no production build, commit, push,
SSH or deployment is part of this increment. Worker atomic child admission and
the shallow callback context are unchanged.

Three independently compiled trials were measured and reverted: a pure-domain
map plan with landing computation directly in the matching loop, a bounded
two-pass fused legacy loop, and inline nil-lifecycle admission checks in the
original Dispatcher body. None gave stable short-path improvement. Their source
snapshots, binaries, compile logs and measurements remain in the private Config
evidence root `router-r3-experiments/`; no unsuccessful specialization is retained.

A portable component diagnostic keeps real synchronous Dispatcher/link/four-byte
backend work while substituting only a fixed Router. Both full and fixed modes
run on control `0f58b539` and the candidate; this is attribution, not a substitute
for the whole-path gate. Fixed-Router observations still showed a fixed candidate
cost, so removing a single legacy landing helper was not treated as the full cause.

The retained candidate instead avoids an unnecessary result allocation:

- DefaultDispatcher consumes only outbound tag and rule tag from a successful
  routing result. It does not consume the returned Context, GetRule or
  GetOutboundGroupTags. Public PickRoute still returns the complete Route.
- Optional `PickRouteTags` shares the same selection, validation, snapshot, DNS,
  concrete process context, balancer choice and webhook work. It returns the two
  strings without constructing an 80-byte Route. Script routing retains its
  existing full result and error path, including ErrRouteDropped before Start.
- An Init-only owner identity handshake prevents promoted methods on a wrapper
  embedding `*Router` from bypassing its PickRoute override. Init checks dynamic
  type comparability before interface comparison; noncomparable value plugins
  fall back to the original interface instead of panicking. No request-path
  reflect or type assertion is added, and stable Router/Context interfaces stay
  unchanged. No user-keyed state or global hot lock is introduced.
- Added qualification covers both interfaces, typed/legacy/DNS/miss cases, DNS
  publication during a pick, Script/invalid input, exactly one real webhook per
  decision, old plugins, promoted overrides, noncomparable optional implementations,
  consumed/unused metadata getters, unknown targets, default/drop and forced exits.
  Native process original-IP and DNS/skip-DNS tests now cover both result paths.

Short default-build observations were 277--283 ns for the critical domain/unused
R1 cases and 400 B/11 allocs, versus roughly 280 ns and 480 B/12 allocs on control.
These are not a confidence-gate PASS. The full 66-case ten-pair run is in the new
`paired-r3/` directory, with the unchanged r2 runner and strict 1.05 upper-CI test.
Raw Router and structured feature timings remain diagnostics, not five-percent
eligibility cases; allocation improvements use the existing zero-additional rule.

Default four-package correctness and default race3 passed. Tagged race3 initially
failed one whole-Dispatcher allocation comparison while asynchronous Info output
was active; the original failure is retained. AllocationPairs now uses the same
Error-level fixture logger as paired benchmarks, without changing its assertions.
That assertion then passed tagged race10, the four packages passed tagged race3,
and the final expanded Dispatcher cases passed tagged race3 again. This changes
only measurement isolation, not quiet/error/closing workload thresholds.

### Control Plane

This is an internal result-materialization optimization, not new runtime user
state or a new stable API: Routing RPC, full PickRoute metadata, instance and
generation reporting, services and capability versions are unchanged. No new
Sidecar/Portal field or node api.services setting is required (dated non-goal,
2026-12-01). C2/C4, remote protocol/quiet/closing qualification and final release
status retain their existing owners and gates. The completed local r3 result
below does not certify those separate gates.

### Completed R3 Result And Slot Release

`paired-r3/run.py` exited **0 / PASS**: **66 cases, 10 interleaved pairs, zero
failures**, using the unchanged r2 runner (SHA-256
`0a5f5ab0138de96897c9c858a70570403f638de7487c753b1311c8f5c97c78e9`). Every
upper 95% confidence bound is at most 1.05 and every paired allocation observation
has no increase. Original r2 and trial failures remain unmodified.

| Representative case | Ratio | 95% CI |
|---|---|---|
| Whole Dispatcher legacy domain R1 (largest upper bound of all 66) | 1.005335 | [0.992425, 1.019765] |
| Whole Dispatcher pure legacy exact R1 | 0.988780 | [0.982340, 0.996453] |
| Whole Dispatcher typed-configured/unvisited R1 | 0.986279 | [0.970893, 1.000071] |
| Bound legacy R1 / 20 accounts | 0.947375 | [0.939771, 0.954039] |
| Bound typed-unvisited R512 / 20 accounts (largest bound-case upper CI) | 0.959317 | [0.945912, 0.975255] |

Successful non-DNS whole/bound cases now use 400 B/11 allocations rather than
control's 480 B/12 allocations. The raw per-pair values, binary hashes and every
case CI are in `paired-r3/summary.json`; the production/test source snapshot is
`paired-r3/source.sha256` and was rechecked successfully after the run.

The final production changes of this resumed increment are only
`app/dispatcher/default.go` and `app/router/router.go`. Added tests are
`app/dispatcher/user_route_qualification_cpu_test.go`,
`app/dispatcher/user_route_qualification_tags_test.go` and
`app/router/user_route_qualification_tags_test.go`; the existing Dispatcher
qualification file gains both process-result modes and the allocation logger
fixture. `condition.go` and `user_route.go` compare equal to the slot's starting
snapshot; worker, search wrappers and Config052 remain unchanged.

Key final SHA-256 values:

```text
96fe91681a5c042ab6aacb53ff68bead41c847e04b920a58373855d95f0d98c4  app/dispatcher/default.go
896ea845a949bb321fbb5fe814daa2f055616cd28e9a69b74c7f3db8c9ecaa3b  app/router/router.go
2d5f5b17058c380c9c5777175b2af7c321a2f625eec556469b1def55fab5437c  app/dispatcher/user_route_qualification_tags_test.go
c95a07f978a31194cc1975304d1e9c5aa4f10139f5fda150027381e01373056d  app/router/user_route_qualification_tags_test.go
bf732817bfa136d1424e1761478f551411d026276ec4de3511ab6d8276124301  app/dispatcher/user_route_qualification_cpu_test.go
220d2fa9375fc9e6f3b9e99a6a0d752f545e7c8fc7742ecb3d46d599d0164bc1  app/dispatcher/user_route_qualification_test.go
```

All commands launched by this worker have exited. The Go/bench slot was explicitly
released to the coordinator/Volta immediately after checking the PASS and source
hashes; subsequent work is documentation/static only. No fresh raw-Router or
structured-feature CPU timing run was added after release. Earlier raw/feature
observations remain explicitly historical diagnostics, while final structured
allocation/semantic/tagged-race assertions passed. New explicit permission would
be needed to run further diagnostics or Config052 tests.

This closes the **local whole-Dispatcher/bound legacy CPU gate for this exact
candidate**, not the full Core028 release or remote/consumer/quiet/closing gates.

## Cross-Day Handoff (2026-12-02)

The [minimal local-gate ledger](final-local-gates-20261202.md) records the later
SS2 bound/audit and test-isolation follow-up. Original R3 CPU numbers/source hashes
above remain unchanged. Go sources are frozen; the local slot is released. Log20
is whole-Core exit0 on v2 only; main owns the subsequent v3 whole-Core count1 gate.
