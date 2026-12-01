# Executable Acceptance Matrix

Date: 2026-12-01. Complements [tests.md](tests.md); V/P IDs are not renumbered.
Discovery is not execution. Actual source-bound commands/results belong in
[implementation.md](implementation.md). A partial row does not pass its whole
requirement; consumer and remote gates are not silently skipped into completion.

## Dynamic Attributes And Routing

Native tests start real Core instances, call real gRPC, authenticate with unchanged
native protocol credentials and read distinct loopback backend markers. There is
no Internet, external DNS, guessed route or mock dispatcher in that oracle.
All identities, keys, domains and backends are synthetic. `TestRoute` alone cannot
pass these rows.

| ID | Required stimulus and observation | Executable test |
|---|---|---|
| D01 | Plain -> mode US -> Google bypass + US -> another landing -> missing mode -> plain rollback; same credential reaches AUTO / US / WIRE / other landing / AUTO / AUTO | `app/proxyman/command: TestUserRouteDynamicAttributesNative`, six variants x five transitions |
| D02 | SS2, VLESS TCP, VLESS Mux.Cool, Trojan TLS, ordinary Hy2 and native AnyTLS; TLS verification enabled | D01's six named protocol subtests |
| D03 | RemoveUser + AddUser through gRPC; runtime account has exact new raw bytes and unchanged protocol account material | D01 plus `GetInboundUsers` / protobuf equality |
| D04 | Existing flow is not rewritten; Mux new children before close retain old attrs; Hy2 new streams are refused after account removal while old flows remain; AnyTLS automatic RemoveUser closure is retained | D01 old-flow, cached-child and Hy2 refusal assertions |
| D05 | Same Core/inbound IDs, available zero live AND closing after targeted close; old carrier/children cannot forward or increase backend hits | D01 `closeIdentity` / post-confirmation payload and counter checks |
| D06 | An unrelated user on the same inbound keeps its original socket, credentials and backend across every transition | D01 `control` user; SS2 uses Bob |
| D07 | Noncanonical AddUser returns InvalidArgument before mutation, preserving the current account | D01 before each transition; `TestUserRouteAPIAdmissionBeforeMutation` |
| D08 | TCP and Unix-socket VLESS: change US -> HK, close old, reconnect with same UUID; new marker AND runtime user must change | `TestUserRouteNativeTCPAndUDS` (`tcp`, `unix`) |
| D09 | SS2 UDP uses same local socket/key after session retirement; next packet sees new attrs and cannot match a TCP-only bypass; runtime owner/session count agree | `TestUserRouteDynamicSS2022UDP` |
| D10 | Hot rules change new streams' real backend, not existing flows; bad replacement preserves publication/generation; remove and restore work | `TestUserRouteNativeHotRuleReplacement` |
| D11 | New requests do not increase retired raw Stats; old/new Core domain totals remain exactly four bytes per direction and name the destination, not identity landing | D01 raw Stats; `TestUserRouteDynamicRawDomainCounters` |
| D12 | AND within / OR between groups, overlapping destination classes and order, inbound/network/port constraints, missing/unknown attrs, landing/domain independence, IP-only requests | `app/router: TestUserRoutePolicyIndependentTruthTable`, 1920 independent expected decisions |
| D13 | AsIs / IPOnDemand / IPIfNonMatch, fallback and SkipDNSResolve; exact lookup count, including DNS second-pass routing | `TestUserRouteDNSPolicyAndRetry`, 24 deterministic cases |
| D14 | Alternate attrs while typed rules publish; no stale user frame, mixed raw/compiled generation or mutation on rejection | `TestUserRouteConcurrentTypedReload`, four readers x 500 picks / 100 replacements |
| D15 | SS2 sing-mux over h2mux/smux/yamux: old flow survives removal, old carrier refuses new work, close joins it, fresh carrier with unchanged key gets the new typed route | `common/mux/singmux: TestUserRouteDynamicSingMux`, three native client variants |
| D16 | Native VLESS XUDP over TCP/UDS, active/detached GlobalID conflict preserves old object, targeted retirement then same-credential new-route reattachment | `TestUserRouteNativeXUDPAttributeReattachment` |
| D17 | Automatic protocol removal: positive old owner, same-instance nontruncated zero, no old forwarding and unrelated original TCP/UDP continue | `TestUserRouteAutomaticRemovalVisibility`; blocked protocol callbacks are separate proxy qualification tests |
| D18 | Actual old executable lacks capability; one original gRPC channel re-negotiates a new Core at the same endpoint, with fresh runtime instance IDs | `TestUserRouteOlderCoreReconnect`, explicit frozen executable opt-in |

### Per-Transition Procedure

1. Authenticate with the old account and retain its successful backend socket.
2. Reject a malformed update, then prove the current account/credential unchanged.
3. Remove the exact old raw user; add/read back the new raw user with original
   account material. Do not edit client credentials or restart Core.
4. Check old-flow behavior, Mux cached child identity and Hy2 new-stream refusal
   without interrupting its old business stream before explicit close.
5. Capture Core/inbound IDs, close only the old raw user, and poll both available
   live/closing rows on those same IDs. Repeated close `pending=0` is not proof.
6. Send old-socket payload after confirmation: require failure and no backend hit.
7. Reconnect using the same native client/outbound; require the new marker and
   raw counters, without increasing old identity counters.
8. Exchange payload on the unrelated user's original socket.

Native new-stream recovery uses a three-second retry horizon, checked after a
failed attempt; each dial/exchange has its own one-second bound. A successful
**wrong marker fails immediately**, never retried into a pass. These are serial
Core API tests, not a journaled producer transaction, ambiguous-write retry policy,
fleet-atomic update or production interruption SLA.

## Full V Traceability

Names below refer to real executable tests, not completed receipts. `Partial`
explicitly retains missing subcases. Core-only evidence does not pass a consumer
requirement. Broader owning regressions must run alongside the focused family.

| V IDs | Local evidence | Remaining boundary |
|---|---|---|
| 001/004/005/009/010/030/032 | Leaf `Golden`, `BoundsAndReuse`, both fuzz targets; router `Matcher`; D12 | Shared producer canonicalization is separately adopted |
| 002/011 | `TestUserRouteMatcher`, `TestContractUserMatchingEdges`; D12 | Retain full legacy exact/domain/regexp suite |
| 003/027 | D12, D01/D08/D09 | Synthetic class overlap does not inventory production DAT |
| 006 | `MembershipComparisonBound`, `NoAllocations`; recorded P08 pairs | Partial: full P01-P09 register below |
| 007 | D01 real SS2 auth/backend and D11 raw/domain counters | Not trusting a client-supplied username |
| 008/012 | Reserved-shape static inventory and old matching regressions | Partial/consumer: live inventory and old-Core activation-negative controls |
| 013 | Compiled buckets, `Matcher`, D12 | Partial: counted bucket visits and alternate-index P05 |
| 014 | D13 and owning DNS suite | Partial: P01 counted parse/scan work across passes |
| 015 | Native process-owned TCP socket, attr-bearing original/resolved/SkipDNS cases through Router + Dispatcher | `QualificationDispatcherProcessOriginalResolved`; preserve owning process-routing regressions |
| 016 | D01/D07/D10/D14, `InvalidCompileAndAtomicReload`, `CompiledGenerationOverGRPC` | Consumer single-writer/prevalidation/journal |
| 017 | D14, repeated/race UserRoute family | Partial: retained-memory/contention P06/P09 |
| 018 | `QualificationNativeNestedLoopbackForcedObservation`, `QualificationNativeTypedStaticLoopRefused` | Real Core/tagged probe/loopback HTTP; members and fallback variants, retain owning regressions |
| 019 | `CompiledGenerationOverGRPC`, `NativeBoundIdentityAndRevocation`, `RowsBoundedAndExactPrincipalFilters`, D01 | Default/old state never reconstructed from disk |
| 020 | Existing protobuf/CLI old-field contracts, D18 actual older-service reconnect | Consumer activation must independently reject unavailable capability |
| 021 | D01 plus `Hy2AuthNegativeControl`, `Hy2AuthPublication`, concrete TCP/UDP and VR qualification | See dated Hy2 qualification note; default binary excludes tagged hooks |
| 022 | D01/D08/D09/D15/D16; initializing/conflict/slow-close unit schedules | Native TCP/UDS active/detached reattachment and retained-object preservation are complementary |
| 023 | D11 raw Core counters/domain totals | Consumer: principal aggregation, snapshot/restart/replay exact totals |
| 024 | No Core-only completion claim | Consumer: rendering/reverse grouping/trace/loops/lifecycle/rename parity |
| 025/026 | Reserved transferred work | Excluded; never reuse IDs or count as Core acceptance |
| 028 | D12/D13 and `QualificationDispatcherHeaderWebhookCounts`, `QualificationDispatcherScriptInvocation`, native process cases | Exact invocation/DNS/raw Stats counts, existing Lua/header/metadata regressions retained |
| 029 | `DefenseBeforeStatsAndDefaultRouter`, `RouterDefenseBeforeAnyRuleOrScript` | Retain existing forced/default/Stats regression coverage |
| 031 | SOCKS/HTTP/SS2/AnyTLS/VMess admission families, D07 | Constructor validation differs from credential-auth data-plane acceptance |
| 033 | `QualificationPublicationAndChildAdmission`, `QualificationClaimFencesUncancelledChild`, actual TCP/UDS callbacks and tagged Hy2 auth schedules | Both publication orders and claim/admission fences; see dated inbound/Hy2 notes |
| 034 | D01 only closes selected old objects | Consumer: three-inbound slot diff, compensation/failure matrix |
| 035/036 | Two-user blocked closers, both retirement orders, actual child joining, cross-registry false-zero/retry exhaustion, SS2 automatic cleanup and AnyTLS protocol boundary | Local deterministic qualification supports version 1; release/consumer activation remain separate |
| 037 | `InboundReplacementChangesInstance`, D01/D08 instance checks | Consumer: pending edit interrupted by restart/reconnect/missing fields |
| 038 | Golden Unicode/principal vectors, exact filters/admission/description | Consumer: cross-language profile and collision refusal |
| 039 | `VMessGenerationPreservesRawAndRejectsBeforeLookup` | Preserve legacy generated lowercase behavior |
| 040/041 | No Core-only completion claim | Consumer: lost/blocked response, crash/resume, journal/writer/budget/inverse failure |
| 042 | XUDP `ClaimInitializing`, `ActiveAndDetachedClose`, `CrossOwnerConflict`, `SlowCloseKeepsObligationWithoutHoldingLock`; scoped cancellation and D16 | Native retained object cannot be evicted by another identity; same-instance zero precedes new attachment |
| 043 | `CompiledGenerationOverGRPC`, D10/D14 | Older/default-service negotiation has a separate consumer gate |
| 044 | D01 plain identity restoration | Consumer/remote: ambiguous-edit downgrade block and actual binary downgrade rehearsal |

Abbreviated test names above use the `TestUserRoute` prefix unless explicitly
named otherwise. Sources are in the respective leaf/router/command/worker/mux
packages indexed by `go test ... -list UserRoute`.

## Performance And External Gates

Full workloads/criteria remain in tests.md. The dated
[parser/router](parser-qualification-20261201.md),
[Dispatcher](dispatcher-qualification-20261201.md) and
[ownership](ownership-qualification-20261201.md) records now supply executable
P01-P09 work/retention/allocation/native cost matrices. Their individual passes
do not substitute for final source-bound frozen-control CPU confidence bounds
and owning/full/race regression. Functional transitions do not clear:

- Final combined whole-path CPU/allocation/escape qualification at the frozen source.
- C2/C6 consumer journals, persistence, capability gating and downgrade.
- Authorized remote native-client chain/stability/resource/restore qualification.

The earlier candidates kept `revocation_version=0`. The combined local C3/C4,
UDS/XUDP and exact-filter qualification now permits the candidate's version 1;
it is not inferred from a candidate build or a serial transition alone. Consumer
implementation and production activation remain independently authorized work.

## Repeatable Runs

Run from Core root; retain source/tree, exit codes and raw failing/passing logs:

```sh
go test ./app/router ./app/proxyman/command -list TestUserRoute
go test ./app/router ./app/proxyman/command -run TestUserRoute -count=1 -timeout=3m -v
go test -race ./app/router/... ./app/proxyman/... ./common/mux/... ./transport/pipe ./transport/internet ./proxy/hysteria/account -run UserRoute -count=5 -timeout=5m
bash .github/check-gofmt.sh
go vet ./...
go test ./... -count=1 -timeout=15m
```

No remote installation, node/producer mutation, pin update, service restart or
public-network probe belongs to these runs. A package reporting no selected
tests is uncovered, not a passed protocol combination.
