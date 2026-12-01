# Implementation Progress: User Route Attributes

Date: 2026-12-01. Status: **Implementing**, not release-qualified or deployed.
The operator requested Core implementation and permitted local commits followed by
isolated Darwin/Linux candidate builds after verification. Do not change approved
artifacts, production services, consumer pins or remotes.

## Baseline

- Source HEAD before implementation: `0f58b539`, runtime tree identical to `03c68d16`.
- Development line: `fork/2026-11-07/0888beb38a9b`; no fetch/rebase/reset.
- Toolchain: Go `go1.27.0 darwin/arm64`, protoc `34.1` (Go header v7.34.1),
  protoc-gen-go `v1.36.11`, protoc-gen-go-grpc `1.6.1`.
- Formal-spec movement and its previously uncommitted documents are preserved.
- Six existing matching/binding/closing/admission baseline tests were rerun before
  source edits: all four selected packages passed. This is not feature acceptance.

## Current Increments

- Added `common/protocol/userroute`: bounded canonical identity spans, exact membership,
  deterministic typed AND groups and versioned synthetic JSON vectors (27 identities,
  14 rejected expressions). An independent simple test oracle does not use span lookup.
- Added validator admission to user conversion and direct SOCKS/HTTP/SS2 constructors,
  AnyTLS conversion-error propagation, VMess generated-identity preservation and
  Hy2 structured-relay rejection. Full constructor/API matrix remains pending.
- Added checked typed compilation, old domain alias behavior, outer-router rejection
  and pre-Stats dispatcher defense. Legacy exported constructor remains compatible;
  production rule building uses the checked constructor.
- TCP/UDS binding, child-work ownership and closing lifecycle are being implemented;
  no revocation capability is advertised before all C3/C4 requirements pass.

## Executed Checks So Far

```sh
go test ./common/protocol/userroute ./app/router ./app/dispatcher \
  -run 'UserRoute|ContractUserMatchingEdges' -count=1
go test ./common/protocol/userroute ./app/router ./app/dispatcher ./app/proxyman/inbound \
  -run 'UserRoute|ContractUserMatchingEdges|BindAtFirstDispatch|CloseBoundedReportsPending|CloseConnectionsSelectsOnlyBoundUsers|RegistryKinds|CloseRaces' -count=1
```

Both commands passed after correcting the test fixture to use the existing Lua
script-file helper and removing an unused import / correcting the loop-counter
tuple assertion. Initial compilation and fixture failures are not protocol failures
or a full-green result. Earlier selected admission packages reported no matching
new tests; those empty selections do not satisfy T004.

Those were incremental checks, not the final result; the continuation below
supersedes this early pending list without erasing its failed fixture runs.

## Continued Implementation

The source/test index tree frozen for the final local regression is
`89dfb1444b313e23a7185a2ae8ece6c5639996b4`. Documentation is updated separately;
this is a Git tree identity, not a release commit or approved artifact pin.

- TCP and Unix-domain workers publish exact bound bytes before current-account
  revalidation. The accepted object's existing ownership mutex fences child
  admission; asynchronous Dispatcher work remains owned until its backend returns.
- Hy2 publishes its QUIC user before revalidation and compares VR copies by exact
  identity rather than pointer. Mutable structured relay grants are rejected.
- SS2 UDP sessions retain initialization, response work and Dispatcher children
  through automatic/control closure. No session close or late-link interruption
  runs under its registry/state mutex.
- XUDP placeholders carry exact owner, inbound and handler epoch before dialing.
  Cross-owner GlobalID conflicts do not reuse or evict a foreign link. Initializers,
  attached/detached response work and slow close callbacks keep current obligations.
  No network I/O runs under the global XUDP state lock.
- Closing observation uses an atomic per-handler mutation epoch across the existing
  registries. A bounded four-attempt coherent read returns unavailable when busy;
  unavailable is not zero. Each obligation lasts until both callback and owned work
  retire; no per-user history/TTL cache was introduced.
- Core and inbound instance IDs are random 128-bit hex identifiers. A real gRPC
  test covers a replacement handler under the same tag and a second Core instance.
- The generated C5 RPCs report bound parsed identities, compiled groups and counts
  from one rule publication, lowercasing profile, rule generation, instance IDs
  and opt-in per-user closing. Filtering precedes independent 4096-row caps;
  opt-in accepts at most 128 distinct nonempty lowercase keys and does not trim
  opaque principal bytes. Invalid user admission returns InvalidArgument before
  mutation; invalid rule replacement leaves the old publication unchanged.
- `api usermatcher` reads capability; `api conns -users -closing-users` reads
  closing state. Absent additive fields remain unavailable in the CLI.
- The stable public routing Context/Condition interfaces, DNS concrete context,
  sniffing, script precedence and legacy regexp matching are unchanged. Private
  evaluation shares one parsed view across all rules and the DNS retry. It lazily
  computes legacy landing once and retains the old landing map.
- Passing the parsed view independently from the lazy string metadata avoids a
  field-insensitive escape: an initial 1232 B/2 allocations per typed Router call
  became the existing 80 B/1 Route allocation. Leaf validation/lookup remain zero
  allocation. Comparison-count tests assert logarithmic membership independently
  of validation work; this does not by itself satisfy all P01-P09 gates.
- Dispatcher reuses the already validated inbound metadata for link wrapping and
  construction of the same concrete routing context. The exported WrapLink
  signature remains a compatibility wrapper; neither Context's public interface
  nor the values supplied to process/DNS/sniffing matchers were changed.

## Regressions Found During Verification

1. The existing semantic-oracle test context embedded a nil routing.Context and
   had no GetUser implementation. The new mandatory outer defense exposed it;
   the fixture now explicitly returns an empty legacy user. Runtime defense was
   not removed to make that fixture pass.
2. An early native test treated a client's immediate EOF as revocation proof.
   The test now waits for same-instance zero-live/zero-closing, then checks that
   the old connection cannot echo backend payload. A client-side proxy's draining
   socket is not evidence of continued user forwarding.
3. Repeated race tests found a real XUDP detach race in the inherited transient
   `ReturnAnError(EOF)` / `Gosched` / `Recover` sequence. A response goroutine not
   yet reading could miss the pulse. The candidate adds optional
   `pipe.Reader.ReadMultiBufferDone`: session cancellation stops only that reader,
   preserves the retained pipe, and reattachment joins the old read loop before
   starting another. The ordinary pipe read path is untouched. Fifty repeated
   race runs of XUDP and scoped cancellation passed after the fix. The initial
   failure and its cascading GlobalID-conflict fixtures remain in the evidence.
4. Early comparison runs overlapped other suites and the TCP whole-path samples
   showed large scheduling/network variance. They are retained, not accepted as
   controlled qualification. Preliminary Dispatcher-only samples showed roughly
   9% CPU overhead versus the frozen control, with unchanged allocations; those
   samples did **not** satisfy the budget. After the complete regression finished,
   a quiet, interleaved comparison passed the whole-path CPU/allocation sub-gate
   below. Other P01-P09 requirements still keep overall SC-004 open.

All newly introduced account/UUID/key fixtures are synthetic. No node credential
or production configuration is part of this public source increment. A private
static inventory counted 53 configuration files and 1077 inbound emails, with
zero reserved suffix shapes. That inventory is not an audit of dynamic accounts
running on the fleet and does not waive the consumer activation inventory.

## Executed Evidence

Private raw logs are retained outside the Core worktree by the operator. Important
runs include:

| Run | Actual outcome |
|---|---|
| Identity fuzz, 60s | PASS, 3,547,462 executions in the first timed run; final recognizer replay retained separately |
| Expression fuzz, 60s | PASS, 8,600,017 executions; independent reference remains separate from span lookup |
| UserRoute family, race count 10 | Initial pass; later extended XUDP fixture found the detach race above |
| XUDP + scoped pipe cancellation, race count 50 | PASS after the detach fix |
| Dispatcher/inbound/Mux/pipe UserRoute, race count 20 | PASS after cancellation fix |
| Owning Router/Handler/Dispatcher/Mux/pipe full race suites | PASS; latest metadata reuse is rerun as its own source-bound increment |
| Native SS2/VLESS-Mux/Trojan/Hy2 bound attributes and close | PASS through real gRPC; backend forwarding fails after confirmed retirement |
| Native VLESS TCP + UDS typed route | PASS through the real original listener and local echo backend, with runtime closing confirmation |
| Core/inbound IDs, admission, row bounds and exact filters | PASS in the native/targeted contract family |
| Full repository, final frozen source | PASS, `go test ./... -count=1 -timeout=15m`; `/tmp/spec028-final-frozen.log`, process exit 0 |
| Protobuf reproduction | PASS: the four generated files reproduce byte-for-byte in a fresh output directory |

### Controlled P08 Sub-Gate

After the final full run exited, no other Go/protocol suite was active. The same
frozen-baseline-compatible `BenchmarkUserRouteDispatcher` was compiled on control
`0f58b539` and the candidate. It executes the real Router + synchronous Dispatcher,
normal context/policy/link wrapping and a checked four-byte buf read/write backend;
there are no sockets, artificial waits or sleeps in this CPU oracle. The separate
TCP/VLESS workload remains a noisy integration supplement, not the CPU oracle.

Ten pairs ran sequentially with `-test.cpu=1 -test.benchtime=150ms`, alternating
which binary ran first per pair. Both used Go `1.27.0` on Apple M4 Pro and the same
default test compiler flags. The ratio is the geometric mean of paired current /
control ns/op; 95% intervals use 10000 paired bootstrap resamples, fixed seed 28.
All paired raw outputs and analysis remain in private `quiet-*.log/json` evidence.

| Whole-path case | Ratio | 95% interval | B/op and allocations | Sub-gate |
|---|---|---|---|---|
| Legacy only | 1.007906 | 1.000217 .. 1.018317 | both 480 B / 12 allocations | PASS |
| Typed rules configured but not reached | 0.998206 | 0.990784 .. 1.004626 | both 480 B / 12 allocations | PASS |

This is not universal throughput evidence, P09's full ownership/contention
matrix or completion of SC-004. Raw-only Router microbenchmarks separately expose
the fixed defensive-check cost; the shared view/lazy landing avoids per-rule
reparsing without hiding that cost in a synthetic network delay.

Native admission tests, negative dispatch/rule tests and untouched routing/protocol
regressions are distinct evidence. No skipped public-network/external-client/soak
test is converted into executed acceptance. A package reporting no selected tests
does not cover that requirement.

## Qualification Still Required

- Complete P01-P09: controlled CPU confidence bounds, counted validation/scans,
  alternate landing-index comparisons, 100000-identity retention and the full
  1/20/200-account ownership/read contention workloads. An allocation pass is not
  a CPU-budget pass; unstable network samples are not a complexity oracle.
- Complete the remaining deterministic Hy2 auth/VR and protocol-specific
  attribute/reconnect/revocation matrix, including the native XUDP transition
  and unsupported/reverse-boundary coverage. Ordinary Hy2, native AnyTLS and
  sing-mux dynamic transitions now have the evidence in the continuation below;
  that does not complete the remaining deterministic auth/VR cases.
- Consumer-owned transaction/recovery/Stats aggregation tests and specifications
  under T011; none of Auth, Sidecar sync or Portal activation is implemented here.
- Separately authorized native/Akile stability, chain, resource and rollback
  qualification, followed by the normal deployment decision.

`grammar_version=1` describes the implemented grammar/admission and compiled
observation. **`revocation_version=0` is intentional**: neither partial closing
support nor a passing subset can activate a producer requiring C3/C4. The
specification remains Implementing, not release-qualified or deployed. Local
candidate construction is not approved-artifact promotion or a waiver of these
remaining gates.

## Dynamic Acceptance Continuation

The operator requested a complete executable acceptance matrix and concrete
dynamic attribute/routing tests. Parent source is local candidate `6a3b7bad`.
The added/extended Go tests are frozen in index tree
`ea601841ae00d1041299379ad7d8f0f1a8d3f4b5`; no runtime `.go`, protobuf, dependency,
credential derivation, approved artifact, producer, node or service was changed
in this continuation. Documentation is recorded separately from that test tree.

[acceptance.md](acceptance.md) maps all active V cases and dynamic D01-D15 to
named tests, actual observation oracles and explicit consumer/qualification gaps.
It distinguishes a completed local assertion from an entire V requirement.

New coverage:

- Six native protocols exercise five serial attribute/landing/plain transitions
  each: SS2, VLESS TCP, VLESS Mux.Cool, Trojan TLS, ordinary Hy2 and AnyTLS.
  Real gRPC RemoveUser/AddUser preserves the account material; a subsequent
  request must return the expected local backend's marker, not merely a planned
  outbound tag. Successful wrong markers fail immediately, without retry.
- Old flows have protocol-specific assertions before close. Mux children still
  use the cached carrier identity. Hy2 refuses new streams with a removed cached
  identity while old business streams remain. AnyTLS's automatic removal closure
  is preserved. No protocol lifetime rule was changed to unify the tests.
- Targeted closure requires available zero live AND closing rows with unchanged
  Core/handler IDs. Old payload cannot reach a backend after that proof; unrelated
  same-inbound users keep their original socket. Invalid updates reject before
  account mutation. New raw Stats cannot increase the retired raw user's totals.
- Native VLESS TCP and UDS change mode using the same UUID, confirm old retirement,
  and require both a different backend marker and the new runtime bound identity.
- SS2 UDP retains the local socket/key across replacement and routes the next
  packet with new attrs. The TCP-only bypass cannot capture it; runtime owner and
  UDP-session count agree with the replacement account.
- Raw Core domain buckets prove exactly four bytes up/down for each old/new raw
  user and the actual destination, not the identity landing. This does not claim
  Sidecar principal/snapshot aggregation acceptance.
- A real gRPC hot-rule replacement changes new stream routing, preserves existing
  flows, rejects a malformed replacement without publication, removes a rule and
  restores the original rule set, all checked against actual backend responses.
- Native h2mux/smux/yamux over SS2 each test removed-carrier refusal, surviving old
  stream, same-instance closing proof, and reconnect to the new typed route with
  unchanged key material. These use the sing-mux library, not external CLI binaries.
- The independent routing reference checks 1920 combinations of landing, missing /
  known / unknown mode, bypass sets, destination overlap, inbound, network, port
  and IP-only destinations. Twenty-four deterministic DNS cases assert exact
  AsIs/IPOnDemand/IPIfNonMatch/SkipDNSResolve lookup counts, including the second
  matching pass. Four readers exercise 2000 picks during 100 typed replacements
  and rejected replacements, with coherent compiled-generation assertions.

Verification findings retained in the private raw logs:

1. The first native run collided with an already-used UDP port in the inherited
   fixture. Its allocation now checks TCP plus UDP and avoids reusing a selected
   port inside that fixture. This is test infrastructure, not an attr runtime fix.
2. The first truth-table count anchor used 3840 rather than the actual Cartesian
   product 1920. All route answers matched; the arithmetic anchor was corrected.
3. An initial extra-child test incorrectly expected ordinary Hy2 to behave like
   a Mux carrier. Its new stream is refused by current-account revalidation after
   removal. The final test requires that refusal AND continued old-flow payload,
   then explicit connection close/re-authentication to see the new attrs.

Final repeated race run for the frozen Go tree passed:

```sh
go test -race ./app/router/... ./app/proxyman/... ./common/mux/... \
  ./transport/pipe ./transport/internet ./proxy/hysteria/account \
  -run UserRoute -count=5 -timeout=5m
```

The native command package took 103.128s; sing-mux took 42.191s. Outbound-manager
and top-level proxyman packages with no selected tests are explicitly not new
coverage. Initial failures and prior partial runs remain evidence, not erased
or substituted by these passes. Formatting and `go vet ./...` passed.

The final verbose functional run also passed:

```sh
go test ./app/router ./app/proxyman/command ./common/mux/singmux \
  -run UserRoute -count=1 -timeout=3m -v
```

Router took 0.624s, the native Handler package 20.621s and sing-mux 8.985s.
The raw log contains all 30 six-protocol transitions, both TCP/UDS cases, three
sing-mux protocols, UDP/domain-counter/hot-rule cases, 1920 oracle decisions and
24 DNS cases.

The full `go test ./... -count=1 -timeout=15m` run subsequently completed with
process exit 0 on that same frozen Go tree. The dynamic tests and existing
protocol/routing regressions passed together, not only in filtered runs.
Private `spec028-dynamic-20261201` evidence retains `discovery.log`,
`functional-final.log`, `race-five-final.log`, `full.log`, `format.log`,
`vet.log` and the initial failed/partial runs. External conditional tests are
not converted into executed client/stability qualification by that suite pass.

This continuation still does not raise `revocation_version`, implement the
consumer transaction, or authorize remote qualification/deployment. Remaining
rows in the executable matrix remain requirements rather than completion claims.
