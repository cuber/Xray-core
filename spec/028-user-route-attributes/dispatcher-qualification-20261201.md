# Dispatcher Qualification, 2026-12-01

Scope: additive `app/dispatcher/user_route_qualification*_test.go` files only;
no production hooks, router changes, candidate build, SSH, push or commit.
Other agents own router hooks and protocol/ownership changes. Tests use only
synthetic identities, in-memory DNS and loopback sockets; no Internet or real
fleet credentials/hosts. Execution requires the main agent's local test slot.

## Executable Oracles

| Requirement | Test | Evidence boundary |
| --- | --- | --- |
| V015 | `TestUserRouteQualificationDispatcherProcessOriginalResolved` | Real local TCP socket and OS FindProcess positive control, real Dispatcher/Router and concrete DNS wrapper; held source tuple plus in-memory payload, not native authenticated ingress. Original IP + route-only-domain metadata must not resolve; domain-only fallback resolves once; SkipDNSResolve resolves zero times. Darwin/Linux only, other OS explicitly skipped. Does not pretend to test Android destination-dependent process discovery. |
| V018 | `TestUserRouteQualificationNativeNestedLoopbackForcedObservation` | Started Core, native SOCKS5 password authentication carrying raw typed identities, nested fallback/member balancers, real Loopback/Freedom and distinct four-byte loopback backend markers. Separate internal forced-outbound/loopback inputs, reentry guard count, unchanged backend hits on rejection; real HealthPing.Check -> tagged dialer -> Dispatcher -> forced Freedom -> local HTTP204, including an invalid identity negative. No mocked router or dispatcher in this native test. |
| V018 / spec018 | `TestUserRouteQualificationNativeTypedStaticLoopRefused` | Native configuration/start rejects an actual typed-rule -> nested balancer -> loopback cycle; require the specific loop-check error, not arbitrary startup failure. |
| V028 | `TestUserRouteQualificationDispatcherHeaderWebhookCounts` | Counting routing-context GetAttributes access around the real matcher; real HTTP webhook receiver, joined with Router.Close before exact event-count assertions. Match, user miss, header miss, invalid input and actual IPIfNonMatch second pass. This wrapper is not native process-routing evidence. Raw user Stats and webhook identity/destination retained. |
| V028 | `TestUserRouteQualificationDispatcherScriptInvocation` | Real Lua engine invokes one explicit synthetic DNS Query per HandleRoute; counted Router picks and DNS calls must agree; forced and invalid identities invoke neither. This counts actual Lua execution, not an injected callback standing in for Lua. |
| P08 / P01 boundary | `TestUserRouteQualificationDispatcherParseWork` (`xray_testhooks`) | Full Dispatcher admission plus actual Router: parser/view/validator scans and logical search bytes at1/8/64/512 rules, including DNS second pass. Hooked binaries are not allocation/CPU benchmark binaries. |
| P08 | `TestUserRouteQualificationDispatcherAllocationPairs` | Current-tree whole Dispatcher allocation pairs and exact backend/DNS counts. No fixed historical allocation number is accepted as today's frozen result. |
| P08 | `BenchmarkUserRouteQualificationDispatcher` | Self-contained copyable paired file; real synchronous Dispatcher/Router, four-byte buf read/write, in-memory transport/DNS fixtures. No protocol/socket/RTT claim. B/op, allocs/op, DNS/op and CPU recorded by the main agent's serial paired runner. |

Native loopback raw Stats compare the typed identity with an independently
authenticated plain identity traversing the same old wrappers, before forced
or probe requests. This catches an additional typed-only accounting wrapper;
it does not claim legacy loopback accounting counts physical bytes exactly once.
HealthPing's context uses the documented internal-test `core.XrayKey` plus a
typed session; that leg is a real internal observer operation, not an externally
authenticated probe protocol. The separate SOCKS5 exchanges prove real ingress
identity propagation and first/second decision results.

## Frozen Paired Performance

Only `user_route_qualification_paired_test.go` needs copying to the new isolated
pre-feature control worktree at `0f58b539`; it has no dependency on the added
parser package, hooks or any other new test helper. Do not edit an older worktree.

Same-name `legacy_only`, `legacy_late`, `legacy_dns` and `typed_unvisited` run
on both sources and retain the legacy5% CPU budget, with no relaxation. The
three `legacy_*` cases carry no identity attributes. Old Core can
compile an unused typed string as an inert legacy literal, not interpret its
grammar. For late-hit/DNS, compare control `literal_late` / `literal_dns` with
candidate literal controls and `typed_late` / `typed_dns`: same raw identity,
four-byte payload, rule-count dimension, destination and exact selected handler.
Literal controls carry `;mode=us`: they are feature CPU diagnostics and
allocation controls, not legacy5% acceptance or old-Core structured matching.
The candidate's literal controls also include its mandatory admission/defensive
checks. A plain comparison does not isolate matcher cost from admission cost.

The main runner owns process serialization, CPU settings, source freeze, output
files, paired order and benchstat. Example benchmark selectors (run only in an
authorized slot, not concurrently with socket/race workloads):

```sh
# Candidate: full workload and deterministic route/DNS assertions.
go test ./app/dispatcher -run '^$' -bench '^BenchmarkUserRouteQualificationDispatcher$' -benchmem -benchtime=300ms -count=10
# Frozen pre-feature control: exclude the unsupported matching workloads.
go test ./app/dispatcher -run '^$' -bench '^BenchmarkUserRouteQualificationDispatcher/(legacy_only|legacy_late|legacy_dns|typed_unvisited|literal_late|literal_dns)/' -benchmem -benchtime=300ms -count=10
```

Escape-analysis collection is main-owned alongside the frozen whole-Core run;
source inspection/gofmt alone is not escape-analysis, allocation or native proof.
The old480B/12alloc result belongs to its old candidate and is not copied forward.

## Execution Ledger

Executed in the main agent's explicitly granted exclusive local slot. Source
HEAD was `65cc13ba4e9f502943de8872d6ceab5cf524efd3` with the shared uncommitted
qualification/remediation work; that hash alone is not a clean candidate source
identity. This agent changed only the four new dispatcher test files and this
record. Other agents' production changes were neither edited nor attributed to
these tests. `gofmt` parse/format and scoped `git diff --check` passed.

Actual functional commands, excluding CPU benchmarks:

```sh
go test ./app/dispatcher -run '^TestUserRouteQualification' -count=1 -timeout=3m -v
go test -tags xray_testhooks ./app/dispatcher -run '^TestUserRouteQualification' -count=1 -timeout=3m -v
go test -race ./app/dispatcher -run '^TestUserRouteQualification' -count=3 -timeout=5m -v
```

Private raw logs live under the sibling configuration checkout at
`.cache/spec028-remediation-20261201/dispatcher-qualification/`:

| Receipt | Exit / package elapsed | Result |
| --- | --- | --- |
| `ordinary-1.log` | 1 /0.643s | Two member subcases correctly refused startup: the fixture omitted required observation of the `lo` member candidate. Process/header/webhook/script/fallback cases passed. This was a fixture error, not a production bug. |
| `ordinary-2.log` | 0 /0.679s | All six top-level qualification families passed on Darwin; zero skips. |
| `tagged-1.log` | 0 /0.680s | All seven top-level families, including24 complete-dispatch scan subcases, passed; zero skips. |
| `race3-1.log` | 0 /2.063s | Three repetitions of all six ordinary families passed under the race detector; zero skips. |

The corrected member fixture declares a real classic observation of `lo` and
routes its unowned loopback probe to a real loopback HTTP204 server. No fake
observation, relaxed member check, sleep-to-ready or production hook was added.
The separate typed HealthPing positive/invalid-negative checks also traverse
the real tagged dialer and actual Core dispatcher. The specific static cycle
error is asserted for both nested fallback and nested-member shapes.

Current-tree allocation assertions reported17allocs/op for legacy, unvisited,
literal-late and typed-late;20 for literal-DNS and typed-DNS at all four rule
counts. These numbers include this correctness fixture's destination/link
construction and normal logging, not the quiet frozen benchmark's old budget.
They prove current-tree relative allocation parity, not B/op or CPU acceptance.
In the512-rule DNS case,16 actual Dispatcher decisions counted16 full parses,
16 admission scans,16 view scans,48 recognitions,3040 logical search bytes and
16 DNS calls: neither a second full parse per rule nor per DNS pass. Ordinary
performance binaries do not include the tagged atomic counting hooks.

The exclusive slot was released immediately after race3 completed. These Go
files are frozen for the main agent's common fmt/full/build and serial paired
control comparison; no CPU benchmark or candidate build was run here:

| File | SHA-256 at handoff |
| --- | --- |
| `user_route_qualification_test.go` | `b7107b3be7760f9985435ca823f32847519f93705300ad0242a0eb9c71e15aa5` |
| `user_route_qualification_hooks_test.go` | `02aa78ca0354821725afb6ececcb3733755959accaa0f925c3699448d4e06c52` |
| `user_route_qualification_native_test.go` | `9156cf9db80d77d3905e571e80bcfcb98302e8ca50b9513b5b106a15790ba545` |
| `user_route_qualification_paired_test.go` | `3b82c2bffc461421044a237cb32233e215770315af3c187f8fc895f5a772bc86` |

Frozen control compilation/runs, escape analysis, whole-package/full-repository
regression, upstream formatting gate and candidate build remain main-owned.
No result here qualifies other platforms, public-network/protocol matrices,
consumer behavior or deployment. No production defect was discovered by this
dispatcher subset; that is not a claim about the other agents' findings.

### Static Legacy-Budget Addition After First Freeze

At the main agent's request, two new fixture cases were added at rule counts
1/8/64/512: `legacy_late` and `legacy_dns`, both using the unmodified plain
`Qualification@landing` identity. Existing literal names, attribute-bearing
inputs and behavior remain unchanged, preserving earlier log meanings.
AllocationPairs now includes both new cases, rejects attributes in any
legacy fixture, retains exact65-hit/260-byte/no-default/DNS-count oracles,
requires zero additional late-hit allocations, and checks feature DNS
allocations against plain legacy DNS. The original unvisited equality and
frozen legacy5% CPU budget remain intact.

This update was static only: `gofmt` parse/format and scoped diff checks passed;
no Go test, compilation or benchmark was run while another agent owned the
slot. Therefore the preceding PASS receipts apply to the earlier file hashes,
not to these newly added cases. Both files are frozen again for the main run.
The paired file was copied byte-for-byte to the new `0f58b539` control worktree
under the configuration checkout's private cache; source/destination SHA-256:
`f96ece90fe7232a778bb107127792cefcfb469e8d1450a27b3e000302bfde63a`.
The updated ordinary test file SHA-256 is
`270f8b1c6e46df4fc0faffdc1409393a083132c48d8df36ca178e68178682b62`.
