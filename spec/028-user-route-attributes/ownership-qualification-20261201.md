# Native Ownership And Cost Qualification

Date: 2026-12-01. Increment over `65cc13ba` on the existing fork line.
These local receipts do not replace the combined candidate build or remote gates.

## Native Protocol Oracles

- `TestUserRouteNativeXUDPAttributeReattachment`: actual VLESS Mux.Cool frames
  over TCP and UDS, active and detached retained GlobalIDs, real gRPC replacement,
  unchanged credentials, exact backend markers and an unrelated user's original
  connection. Rejection must be terminal, never a timeout or an arbitrary write
  error. A conflict preserves the exact old retained object; same-instance closing
  confirmation removes it before the new identity can reattach to the new route.
- `TestUserRouteAutomaticRemovalVisibility`: actual AnyTLS and SS2 admission,
  positive per-user objects before automatic `RemoveUser`, then nontruncated
  same-instance available zero and no backend forwarding, without an explicit
  close RPC. SS2's unrelated original TCP and UDP sessions both survive.
  UDP nonresponse is not represented as a terminal TCP-close proof.
- `TestUserRouteOlderCoreReconnect`: explicit pre-feature executable, actual gRPC
  unavailable capability, clean control exit, current Core started at the same
  endpoint and the original gRPC channel re-negotiated. Passed in 1.626s using
  the operator's approved pre-feature executable. The first fixture omitted an
  explicit builtin router and correctly received Unimplemented from the default
  feature; the corrected fixture configures a real zero-structured-rule router.
  The public opt-in requires `XRAY_USERROUTE_OLD_CORE`, never a downloaded binary.

The first main-owned native/ownership run failed only a test assumption that an
absent single-user lookup returns no repeated rows: the existing API serializes
an empty item. The test now verifies the actual complete remaining inventory,
without changing that API contract. The original failing log is retained.
The strengthened native cases and ownership matrix passed `-race -count=3`;
package times were 29.616s (command) and 1.987s (inbound).

## P09 Cost Boundaries

`TestUserRouteOwnershipLookupAndContentionMatrix` uses the real VLESS and Hy2
validators at 1/20/200 accounts. Exactly one account lookup occurs per admitted
object, not per cached child. Concurrent close/read paths report unavailable
when incoherent; an explicit stable positive per-user snapshot prevents an
always-unavailable implementation from passing. All completed objects retire.

`BenchmarkUserRouteOwnership` separates raw validator lookup, first binding,
pre-bound revalidation and cached child admission. Pre-bound timing excludes
QUIC/TLS construction. Hy2's existing validator uses `sync.Map.Range` and its
lookup remains worst-case O(accounts); VLESS uses a keyed lookup. Neither is a
per-rule parser scan, and no new global user cache/lock is added to hide the cost.

`BenchmarkUserRouteOwnershipClosingContention` separately measures real ownership
claim/retire and coherent read costs at 1/20/200 live or pending-closing users,
with 1/4 benchmark CPUs. It holds children/callbacks pending without network I/O.
It is not protocol authentication, a blocked network closer latency or a
production RPC-availability SLA. Busy read availability is measured, not assumed.

## Cached Child Allocation Regression

The first P09 measurement found 16 B / 1 allocation on every cached child. The
old pre-feature `observe` returned before rebinding. The new barrier's call to
`bind` passed an escaping email value on each child even though its CAS retained
the original identity. A first attempted early check inside `bind` still allocated
because of parameter escape; that failed receipt is retained too.

The minimal repair checks the already-published email before calling `bind` in
`observe`. It does not skip closing checks, first current-account validation or
owned child admission. `TestUserRouteCachedChildNoAllocation` requires zero
allocations and one total validator call. Combined with the C3/C4 and ownership
matrix it passed `-race -count=20` on the final minimal repair (3.951s).
Final source-bound whole-path/performance qualification remains separate.

## Cached Child Admission CPU

The independently portable `BenchmarkUserRouteBoundPaired` constructs a real
Core/always-on VLESS handler with a nonzero lifecycle epoch and calls the
callback-created bound dispatcher. Its persistent Process stays alive while a
four-byte payload crosses the real mux, Dispatcher, Router and checked backend.
The unchanged fixture also runs at pre-feature control `0f58b539`; control setup
does zero account rechecks and the candidate does exactly one, asserted by an
environment setting that changes assertions only. Every cached child must do
zero further validator lookups at 1/20/200 configured accounts.

That whole-path test exposed a CPU regression not visible in allocation tests:
each child acquired the registry mutex and mutated the global lifecycle epoch.
Child counts are not RPC-visible fields. The repair uses one per-entry atomic
word: a monotonic closed-admission bit plus the outstanding child count. Claim,
natural retirement and stop close the gate under the existing ownership mutex;
a stale admission CAS cannot reopen it. Only a closed gate's last child enters
the epoch/mutex slow path that may remove an observable registry entry. Natural
retirement does not mark an object control-claimed and cannot hide live children.

`TestUserRouteLiveChildDoesNotLockRegistry`,
`TestUserRouteAdmissionGateCannotReopen` and
`TestUserRouteAdmissionConcurrentClose` cover the live unlocked path, stale CAS,
natural-retirement claimability, stop, and both child completion orders. Their
first race20 run passed in 1.888s. Cached bound dispatch delegates cancellation
to the actual Dispatcher admission fence rather than repeatedly walking deep
context chains; `TestUserRouteBoundCachedCancellation` verifies zero backend hits
and preservation of the original live context. The combined race3 run passed in
2.369s before the subsequent shallow callback-context optimization.

A callback-local `context.WithCancel` after metadata construction keeps hot
cancellation checks shallow while preserving parent and child cancellation.
Its cancellation is deferred to callback completion; it is not a routing cache,
timer, new global mutex, or per-request allocation. Full native/race regression
and ten-pair confidence qualification of the final source are still required.
All intermediate benchmark failures remain retained; short samples are not a
passing CPU budget.

## Control Plane

No schema or consumer change. Same-instance, nontruncated available closing
state and real bound identities are the observation oracles. Capability is not
reconstructed from a config file or enabled merely by a test's presence.
After the combined deterministic lifecycle/protocol subset passed, the candidate
exposes revocation version 1. This does not enable producer rendering, replace
release/stability gates or grant production deployment authority.
