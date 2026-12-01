# Inbound C3/C4 Qualification

Date: 2026-12-01. Parent contracts: [C3/C4](contracts.md),
[V-033/035/036/037](tests.md). Source baseline:
`65cc13ba4e9f502943de8872d6ceab5cf524efd3` on the existing fork line.

Status: the focused single run and twenty race repetitions passed in the
coordinating agent's exclusive local test slot, subsequently released. The
initial fixture timeout is retained below. A subsequent explicitly authorized
SS2 red/green qualification is recorded separately below. No broad package
suite, artifact build, commit, public-network probe or deployment was run.

## Scope

- Modified only `app/proxyman/inbound/user_route_lifecycle_test.go` and added
  `user_route_qualification_test.go`, `user_route_snapshot_test.go` plus this note.
- The later authorized write-set extension adds only
  `proxy/shadowsocks_2022/user_route_qualification_test.go` and
  `proxy/anytls/user_route_qualification_test.go`. The SS2 production fix belongs
  to the coordinating agent, not this writer.
- No production hook, ownership lock, runtime behavior, public routing Context,
  protobuf, capability version or existing specification file was changed by
  this writer.
- The parallel coordinator owns `user_route_ownership_benchmark_test.go` (P09),
  `app/proxyman/command/user_route_xudp_native_test.go` and protocol removal cases.
  Hy2 transport and parser/router qualification remain separately owned.
- All accounts, domains and addresses are synthetic. Fixtures use `net.Pipe` and
  buf links, not live listeners, external DNS or production credentials.

## Deterministic Gates

All schedules use channels and `testing/synctest`; no wall-clock sleep or polling
loop establishes the ordering. Existing `blockingClose` is reused for blocked
callbacks. An idempotent close wrapper permits natural retirement to finish
while the first control-plane close callback remains blocked.

| Test | Stimulus and required observation |
|---|---|
| `TestUserRouteQualificationPublicationAndChildAdmission` | Both actual TCP/UDS callbacks; ordinary first bind and pre-bound `User()` entry, TCP/UDP dispatch targets, `Dispatch`/`DispatchLink`; removal before publication, claim during a successful lookup, claim after validation/before child admission. The backend must receive zero calls/bytes, the socket must close, and ownership must retire before available zero. |
| `TestUserRouteQualificationClaimFencesUncancelledChild` | Claim after successful revalidation without cancelling the context. The real DefaultDispatcher must refuse child admission on the claimed entry; callback/retirement evidence remains visible until explicitly finished. This isolates the claim fence from the separate context-cancellation check. |
| `TestUserRouteQualificationPreboundExactRevalidation` | The registered exact raw identity precedes lookup. A separately allocated byte-identical account succeeds and forwards four bytes; a replaced identity or principal-case mismatch forwards nothing. |
| `TestUserRouteQualificationActiveChildMustJoin` | A real DefaultDispatcher child echoes four bytes through a buf backend, then blocks. Process retirement and successful close-callback return cannot clear its closing obligation. Only backend-child release permits available zero; subsequent old dispatch/socket payload cannot reach the backend. Both TCP/UDS and first-bound/pre-bound entry paths run. |
| `TestUserRouteQualificationSnapshotCrossRegistryClaim` | A proxy registry callback claims stream/QUIC objects between live and closing reads. Another schedule binds/claims an initially unbound old-user object after its closing set was copied, producing a false per-user zero in the discarded attempt. The returned snapshot must retry, preserve pending ownership and retain the unrelated QUIC user. |
| `TestUserRouteQualificationSnapshotRetryExhaustion` | Exactly four version-invalidated attempts plus one non-authoritative live fallback; `CloseStateAvailable` must remain false. A writer held active also refuses availability. Stable reads recover afterward. |
| `TestUserRouteQualificationUnsupportedIsNotHealthyZero` | No UserManager, no workers, unknown/mixed worker implementations, untracked raw UDP and missing epoch must not advertise available zero. Supported empty TCP/UDS/tracked-UDP controls do advertise it. |
| `TestUserRouteQualificationIndependentBlockedClosers` | Alice and Bob have independent blocked close callbacks. Natural retirement and repeated zero-pending closes must preserve both exact-user obligations. Release either user first: that user's proof completes without hiding or waiting for the other. Final release leaves no retained ownership history. |
| `TestUserRouteClosingRemainsVisibleAcrossRepeatedClose` | Existing single-user case now uses a synctest barrier instead of a real-time sleep/poll loop. |

## Deliberate Boundaries

The pre-bound connection fixture implements the same `User()` contract consumed
by `streamOwnership.accept`; the real worker callbacks and Dispatcher ownership
path are exercised. Its dynamic Go type is not Hy2's private `interConn` or
`InterConn`, so its registry kind is TCP even with a UDP dispatch target.
It does not claim concrete Hy2 stream/UDP construction, AuthHTTP publication or
native UDP delivery acceptance. Those are the parallel Hy2 transport work.

The registry callback is a deterministic interleaving seam, not an SS2/AnyTLS
implementation. Automatic SS2 UDP and AnyTLS `RemoveUser` closing visibility
crosses into their proxy packages and was explicitly handed to the coordinating
agent. Native XUDP reattachment and P09 performance are also separate gates.

## Execution Handoff

The coordinator granted the serial local slot after its preceding process exited
zero. Only the following inbound selection was executed, without overlapping
socket/Go suites:

```sh
go test ./app/proxyman/inbound -run 'TestUserRouteQualification|TestUserRouteClosingRemainsVisibleAcrossRepeatedClose' -count=1 -timeout=2m -v
go test -race ./app/proxyman/inbound -run 'TestUserRouteQualification|TestUserRouteClosingRemainsVisibleAcrossRepeatedClose' -count=20 -timeout=5m
```

The final verbose single run executed nine top-level tests and 64 named subtests.
Both commands exited zero. With `/usr/bin/time -p`, package and complete command
wall-clock times were recorded separately:

| Run | Exit / outcome | Package time | Wall clock | Private log under xray-config `.cache/spec028-remediation-20261201/` |
|---|---|---|---|---|
| Initial single | 1 / FAIL, two-minute fixture timeout | 120.748s | 123.85s | `inbound-qualification-functional.log` |
| Final verbose single | 0 / PASS | 0.689s | 3.60s | `inbound-qualification-functional-final.log` |
| Race, count 20 | 0 / PASS | 1.832s | 5.68s | `inbound-qualification-race20.log` |

The first run stopped at its first publication subcase. Its timeout stack showed
the default asynchronous logger started inside the synctest bubble while using
channels created outside that bubble. This prevented `synctest.Wait` from
observing durable quiescence. It was a fixture failure, not an observed C3/C4
assertion failure or a passed run. The test now installs a synchronous test
logger outside each affected family and restores stdout logging at the original
severity during cleanup. No runtime logger or production behavior was changed.

The first failure remains intact; the passing single run uses a separate file.
The baseline HEAD above stayed unchanged, with this increment and the other
agents' uncommitted work present. No commit/tree promotion is implied.
Whole-package regressions and the coordinator's broader Core028 qualification
remain necessary. This note neither raises `revocation_version` nor declares the
entire Core or consumer matrix done. Both processes exited before the slot was
released; the protocol extension below ran only under later separate grants.

## Protocol Removal Extension

The operator separately authorized two test-only protocol files, without
production hooks. Each subsequent test command required its own exclusive slot;
the earlier inbound slot did not authorize automatically running these packages.

### SS2 Actual Automatic Removal

`TestUserRouteQualificationSS2AutomaticRemovalObligation` uses real SS2 packet
encoding/authentication, the protocol's actual session manager and `EnsureLink`
response worker. It holds a link `Interrupt` callback and a separately admitted
session child behind channel barriers. Both callback-first and child-first
completion orders require the same real session pointer to remain in
`ClosingUserSessions`, while absent from `UserSessions`, until every obligation
finishes. Epoch reads must be coherent. Repeated close cannot double-count;
removed credentials reject and the unrelated authenticated UDP session survives.

The first execution found a real production locking defect: `RemoveUser` held
the inbound authorization mutex while calling each selected session's `Close`.
The deliberately blocked `Interrupt` therefore retained that mutex and blocked
unrelated UDP authentication. Both schedules failed the explicit `TryLock`
assertion, not a timeout. The coordinator then collected the exact user's
sessions under the mutex, unlocked and closed them outside it, including an
explicit unlock on the missing-user branch. This agent never edited or reverted
that production file.

Production `inbound_multi.go` Git blob identities:

- Red: `1850401e72052d92f442b50981e29d9c100bac9e`.
- Green: `01c6a5270de542eafb091f54dfe86c00f0d2cbcc`.

All runs below select only this one test. Logs share the private directory used
above and are separate files; the red evidence was not overwritten.

| Run | Exit / outcome | Package time | Wall clock | Log |
|---|---|---|---|---|
| Before fix, count 1 | 1 / expected RED, both lock assertions fail | 0.679s | 2.68s | `ss2-remove-qualification-before.log` |
| After fix, count 1 | 0 / PASS, both schedules | 0.498s | 2.26s | `ss2-remove-qualification-after.log` |
| After fix, race count 20 | 0 / PASS | 1.629s | 4.05s | `ss2-remove-qualification-race20.log` |

```sh
go test ./proxy/shadowsocks_2022 -run '^TestUserRouteQualificationSS2AutomaticRemovalObligation$' -count=1 -timeout=30s -v
go test -race ./proxy/shadowsocks_2022 -run '^TestUserRouteQualificationSS2AutomaticRemovalObligation$' -count=20 -timeout=60s
```

The count-1 command ran twice, once for red and once after the coordinator's fix.
All commands used `/usr/bin/time -p` with stdout/stderr directed to their named
logs. Both granted slots were released immediately after their processes exited;
no other protocol/package was run under either SS2 grant.

### AnyTLS Protocol Boundary

`TestUserRouteQualificationAnyTLSAutomaticRemoveProtocolBoundary` has been
implemented and executed in its own explicitly granted slot. It calls real `newServer`,
`authenticate`, `openStream`, `RemoveUser` and `closeStream`. A gate on an
authenticated connection's `Close` checks that removal has revoked admission,
released the server mutex and preserved its exact protocol connection/user/stream
registration while close or owned stream work is blocked. The unrelated user's
admission remains usable. Both callback/child completion orders are represented.

This fixture manually registers protocol connections and removes those fixture
registrations only during explicit teardown; it does not call `Server.Process`,
start TLS or inject a private inbound worker callback. Thus its protocol-registry
assertions are not an assertion of outer-worker `close_state.available` or a
same-test C4 RPC proof. Keep these evidence layers separate:

1. The executed generic TCP/UDS ownership/closing gates above.
2. This executed protocol-specific blocked-removal test.
3. The coordinator's separately owned native eventual-removal integration.

The SS2 slots did not authorize this run. The coordinator explicitly granted a
later slot for this single new AnyTLS test; no other selection was run:

```sh
go test ./proxy/anytls -run '^TestUserRouteQualificationAnyTLSAutomaticRemoveProtocolBoundary$' -count=1 -timeout=30s -v
go test -race ./proxy/anytls -run '^TestUserRouteQualificationAnyTLSAutomaticRemoveProtocolBoundary$' -count=20 -timeout=60s
```

| Run | Exit / outcome | Package time | Wall clock | Log |
|---|---|---|---|---|
| Verbose count 1 | 0 / PASS, both schedules | 0.596s | 3.51s | `anytls-remove-qualification-functional.log` |
| Race count 20 | 0 / PASS | 1.724s | 5.85s | `anytls-remove-qualification-race20.log` |

Both commands used `/usr/bin/time -p`. Both processes exited before the slot
was immediately released to Averroes through the coordinating agent. No further
test command is planned or authorized for this writer.

## Execution Inventory

Executed test processes owned by this writer: eight in total, comprising the
three inbound runs, three SS2 runs and two AnyTLS runs in the tables above. Both
initial failures remain recorded. Six final positive processes exited zero. No full package or
repository suite, benchmark, fuzz, vet, build or remote test was run by this writer.

Other executed checks were `gofmt -w` / `gofmt -l` on this writer's Go files,
scoped whitespace checks (`git diff --check` and untracked-file
`git diff --no-index --check /dev/null <file>`), source/status/hash inspection
and log readback/counts. A whitespace-clean `--no-index` comparison still exits
1 because the file is new; it is not recorded as a failed Go test. Main-owned
command/XUDP/benchmark files were inspected read-only, never edited or run here.

## Read-Only Peer Review

Reviewed the coordinator's native XUDP, automatic-removal and ownership-cost
tests without modifying or executing them. Initial findings were reported
before the coordinator revised them:

- A send-side timeout/error could bypass XUDP refusal validation.
- Detached refusal lacked a same-retained-object oracle; a wrong registry's
  available zero was insufficient without checking removal from the XUDP map.
- Concurrent reads could all be unavailable without a stable positive control;
  concurrent close/report costs also needed a separate workload.
- Retirement zero checks omitted nonempty instance IDs and truncation checks.
- Eventual native removal did not establish blocked protocol-close visibility;
  this led to the separately authorized protocol tests above.

Readback of the revised main files confirms send and receive errors pass the
same non-timeout terminal check, retained XUDP pointer/Expiring-state assertions,
map absence after old-user retirement, nonempty same-instance/nontruncated zero
proof, a stable available positive ownership report and a distinct parallel
live/closing cost benchmark. Native positive snapshots are anchored by the
actual target tag, exact old user and protocol-specific nonzero counts; no
wrong API/tag registry was found in those inspected fixtures.

This readback is code review, not a test execution or a performance-budget pass.
The AnyTLS protocol-only boundary remains distinct from actual worker/RPC proof.

## Frozen Handoff

After the AnyTLS slot was released, all five Go test files owned by this writer
were frozen. Only this new evidence document was completed afterward. No further
test expansion, source edit or execution belongs to this handoff. The main
agent's later unified full/race qualification remains separate; in particular,
the earlier inbound runs are not relabelled as tests of subsequent main-owned
runtime changes such as the cached-child allocation optimization.

| File | SHA-256 |
|---|---|
| `app/proxyman/inbound/user_route_lifecycle_test.go` | `c958187977264019a323b6d75790f1c185174c7ad9fe55457e3d1a9d97c4d07b` |
| `app/proxyman/inbound/user_route_qualification_test.go` | `5931ede6b86574150a58e1df931ab9e74df3dfa8dcedb87a665beb894470d862` |
| `app/proxyman/inbound/user_route_snapshot_test.go` | `27d5c3a288ea0c6cd377443e676210b41adc8626313361ee5d86f357ebec8fc5` |
| `proxy/shadowsocks_2022/user_route_qualification_test.go` | `8705d787814634ee4a1bb707b0f88274c85c4d9cb52e20ffffcc99298738d198` |
| `proxy/anytls/user_route_qualification_test.go` | `b6f1c78e5ca047b1daabfde9b79c99cf6063fb55c284721fa785326642083b6f` |

The final writer-owned change list is these five Go test files and this one new
document. The main-owned SS2 production fix, command/native tests, ownership
benchmarks, parser/router and Hy2 transport files were not edited by this writer.

## Control Plane

This increment adds no runtime state or RPC. Its assertions qualify C4's existing
read-only `ConnectionsWithClosing` availability and exact per-user obligations;
unsupported or incoherent reads must not be rendered as a healthy zero. Consumer
adoption and instance-aware gRPC confirmation remain the owning C5/C6 contracts.
