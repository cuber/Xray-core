# Hy2 Deterministic Qualification (2026-12-01)

## Status And Boundary

Implementation and the authorized serial local test sequence are **complete**.
Tests ran only after the main agent granted the slot and released it immediately
after the default-build regression. No candidate/production build, remote
operation, commit or deployment was performed by this work item. The starting
Core revision was `65cc13ba`; other agents' concurrent changes are not part of
this write set.

This supplements V-021/V-033 and C3/C4 with concrete Hy2 transport evidence. It
does not by itself qualify every Core028 producer or enable `revocation_version=1`.
The inbound worker, RPC aggregation, parser, XUDP and consumer gates remain owned
by their existing implementations and tests. Auth/Sidecar/Portal features are not
introduced or treated as Core transport defects here.

## Instrumentation

`hub.go` has three observation points for successful account lookup:

1. `userRouteAuthAfterLookup`: a local ordinary/VR account is available, but
   `SetUser` has not published it to the QUIC registry.
2. `userRouteAuthAfterPublish`: the exact email is published, before the single
   current-account lookup and comparison.
3. `userRouteAuthAfterValidation`: comparison succeeded, before relay negotiation,
   congestion setup, UDP manager startup and the `AuthOK` response.

`user_route_hooks.go` (`!xray_testhooks`) defines empty functions eligible for
inlining. It adds no production callback registry, validator abstraction, hot-path
lock, counter or allocation. `user_route_hooks_enabled.go` (`xray_testhooks`)
defines a test observer published through an atomic pointer; only tagged tests
install one. Tests filter by the exact handler and raw identity, do not run in
parallel, and release their channels before cleanup. All barriers use channels;
timeouts bound failures and certificate validity, not scheduling.

## Negative Control First

`TestUserRouteHy2AuthNegativeControl` is an intentionally invalid **test-only**
authentication analogue. It validates before publication and omits the required
post-publication validation. The test then forces `lookup < R < S < P`, observes
a zero-result claim, resumes the analogue and requires actual stale payload to
reach the native stream callback and be echoed over QUIC. Both ordinary and VR
credential lookup paths must expose this counterexample.

The test passes only when it detects that unsafe behavior. It is not a claimed
production bug, an intentionally failing suite, a fake account registry, or a
hook-controlled production authentication bypass. The production tests use the
real `httpHandler.AuthHTTP` and must reject the same dangerous ordering.

## Authentication Schedule Matrix

`TestUserRouteHy2AuthPublicationSchedules` runs all rows for ordinary and VR
account copies:

| Paused boundary | Forced ordering | Required observation |
|---|---|---|
| After lookup | `lookup < R < S < P` | Claim is zero; post-publication validation observes removal, closes the real connection and does not return usable `AuthOK` |
| After publication | `P < R < S < validation` | Claim selects exactly this QUIC connection; duplicate claim is zero; native close wins before response/UDP startup |
| After validation | `P < validation < R < S < AuthOK` | Already published owner is claimed; even a successful earlier comparison cannot keep the real connection usable |

The second and third rows also finish the actual close callback while the HTTP/3
handler remains channel-blocked. Per-user closing evidence must remain present
until that request and the server retire. The first row checks the missed-snapshot
side of C3, the later rows check its published-owner side; impossible orderings
such as `S < P` while already paused after `P` are not fabricated.

Every row verifies TLS certificate validation and ALPN `h3`, uses loopback UDP and
real HTTP/3 authentication, checks the peer's remote `CONNECTION_CLOSE`, joins the
server, refuses subsequent native streams, observes no target dispatch, and checks
exact-user live/closing retirement. Removed ordinary/VR credentials must also fail
on a fresh QUIC connection. A separate authenticated user exchanges real TCP and
UDP payload before and after the target's removal/close.

## Concrete Pre-Bound TCP And UDP

`TestUserRouteHy2NativePreboundChildren` does not use a `User()` interface double.
It obtains a real server `*interConn` through `httpHandler.StreamDispatcher`, and
a real server `*InterConn` through `udpSessionManager.run`/`feed` after a native
QUIC datagram. Both paths echo distinct payloads before revocation.

For ordinary and VR account copies, the test removes the old account and admits
replacement attributes with the same synthetic credential. Both existing concrete
children must retain their original exact identity; a fresh authenticated
connection and its TCP/UDP children must acquire the replacement identity. VR
copies are explicitly distinguished from the stored account pointer, so a mistaken
pointer-equality validation cannot pass the positive reconnect check.

The old real QUIC owner is claimed and closed. Two channel-controlled fixture
retirement orders independently test the existing `QuicStatsSet` contract:

- close callback finishes before QUIC registry retirement;
- QUIC registry retires before the close callback finishes.

In either order, the exact old-user closing obligation remains until both finish.
The native TCP/UDP work is joined, echoed byte counts remain exact, the old TCP
stream fails further reads, the UDP feed returns EOF, and no new child dispatch is
possible on the closed connection. Unrelated native TCP/UDP traffic remains usable.
The retirement gate is local to the test fixture; it is not a fourth production
hook. Cross-registry inbound child ownership is intentionally tested by the
separate inbound/RPC gates rather than inferred from QUIC-only census here.

## Serial Execution Plan

Run only after the main agent grants the local test slot. Preserve initial failures
and their logs; do not run another socket workload alongside these commands.

```sh
gofmt -w transport/internet/hysteria/hub.go \
  transport/internet/hysteria/user_route_hooks.go \
  transport/internet/hysteria/user_route_hooks_enabled.go \
  transport/internet/hysteria/user_route_auth_test.go

go test -tags xray_testhooks ./transport/internet/hysteria \
  -run '^TestUserRouteHy2AuthNegativeControl$' -count=1 -timeout=90s -v

go test -tags xray_testhooks ./transport/internet/hysteria \
  -run '^TestUserRouteHy2(AuthPublicationSchedules|NativePreboundChildren)$' \
  -count=1 -timeout=90s -v

go test -race -tags xray_testhooks ./transport/internet/hysteria \
  -run '^TestUserRouteHy2' -count=20 -timeout=10m -v

go test ./transport/internet/hysteria ./proxy/hysteria/account \
  ./transport/internet -count=1 -timeout=10m -v -p=1
```

In the default build, inspect compiler inlining diagnostics for the three empty
functions as a separate serial compile-only check if required by P09. This work
does not claim parser/scan benchmark evidence or whole-Core qualification from
those diagnostics. Runtime behavior, lock structure, admission semantics and
control-plane schema/capability remain unchanged; the control-plane assertions
exercise the existing exact-user QUIC census/closing APIs.

## Execution Ledger

| Check | Result |
|---|---|
| Scoped whitespace checks, including untracked files | PASS |
| `gofmt -l` on the four scoped Go files | PASS (empty output) |
| Default hook inlining | Empty, inlineable bodies reviewed; separate compiler diagnostics NOT RUN |
| Negative-control real-wire counterexample | PASS: ordinary and VR; package 0.555s |
| Ordinary/VR publication schedules | PASS: all six schedules; combined correctness package 0.319s |
| Concrete pre-bound TCP/UDP and both retirement orders | PASS: all four ordinary/VR retirement cases, in the same correctness invocation |
| Tagged repeated race test | PASS: all three tests and their subtests repeated 20 times; package 4.785s |
| Default-build regression | PASS: hysteria 16.038s, account 0.421s, internet 0.493s; zero skipped tests |

The four original logs are retained in the sibling config checkout's private
`.cache/spec028-remediation-20261201/` root:

- `hy2-negative-1.log`
- `hy2-correctness-1.log`
- `hy2-race20-1.log`
- `hy2-default-regression-1.log`

Each command exited zero on its first invocation. The negative control detected
the intended unsafe test-only publication; the real AuthHTTP paths rejected the
revoked identity. No production runtime defect was discovered, no retry replaced
a failed report, and no capability/version was promoted from these local results.
