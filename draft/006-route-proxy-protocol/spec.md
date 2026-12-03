# Route-Scoped PROXY Protocol Override

- ID: Core draft006, independent of the specification sequence.
- Date: 2026-11-23.
- Status: **Draft / Deferred**. Research and optional design only; no approval
  to implement, build, change configuration, deploy, commit or push.
- Inspected baseline: `fork/2026-11-07/0888beb38a9b`,
  `b71f8c0b66fd7028fcb17cb293843b7f36e0c932`.
- Scope: whether a matched route could select PROXY v2 forwarding for one
  dispatch instead of requiring a separate Freedom outbound.
- Related contract: [Core003](../../spec/003-core-listeners-uds/spec.md), which
  already owns Freedom's TCP-source-to-Unix forwarding behavior.
- Private operational motivation and possible future cleanup belong to
  [xray-config draft010](../../../xray-config/draft/010-retire-idle-egress-return-loop/spec.md).
  This Core draft contains no production endpoints or credentials.

## Current Need And Decision

2026-12-03 follow-up: a new authenticated local-service consumer was approved
as [Core030](../../spec/030-route-proxy-identity/spec.md), with a strict object
route action, AES-GCM identity TLV and a separately owned receiver. That narrow
contract is authoritative for identity forwarding. This draft's general
Inherit/Disable/Force, v1, remote and UDP extensions remain deferred; do not
implement them as an incidental dependency. The original investigation below
records the2026-11-23 return-loop decision, not an absence of every future need.

The coordinating operations investigation reports that the existing return-loop
consumers now use fresh-IP discovery, cached ASN enrichment and an independent
Cloudflare HTTP/2 passthrough. No active probe references a return path. Remaining
return listeners were ready but idle in the reported socket inspection. This is
dated operational evidence supplied by the deployment owner, not a Core-side
production audit or a promise that future configuration stays unchanged.

Consequently there is **no immediate business need** for a route-PROXY extension.
Retiring idle configuration and designing a new Core facility are separate tasks.
Neither requires deleting the existing return-path or forwarding implementation.
Keep this proposal deferred until a real consumer and the outstanding semantics
below are approved. A dedicated Freedom outbound remains the supported solution.

## Confirmed Current Behavior

Locations below were inspected at the baseline above; line numbers are navigation
hints, not stable API identifiers.

| Layer | Evidence | Finding |
|---|---|---|
| JSON route | `infra/conf/router.go:161,173,196` | `RouterRule` and the field-rule parser have no PROXY forwarding setting. Parsing uses ordinary `json.Unmarshal`. |
| Loaded rule | `app/router/config.proto:14` | `RoutingRule` has matchers, an outbound/balancer target and webhook metadata, but no PROXY override. |
| Route interface | `features/routing/router.go:24` | `Route` exposes routing context, outbound group/tag and rule tag; it has no forwarding action accessor. |
| Router result | `app/router/router.go:53,97,363` | The router selects a target and retains a cloned rule for inspection; retaining a rule does not apply an action. |
| Dispatcher | `app/dispatcher/default.go:455,524` | Selection ends in `handler.Dispatch(ctx, link)`; no route-specific PROXY action is passed. |
| Freedom configuration | `infra/conf/freedom.go:27,194`; `proxy/freedom/config.proto` | `settings.proxyProtocol` belongs to the outbound. Values 1 and 2 enable its existing forwarding path. |
| Header writer | `proxy/freedom/freedom.go:368` | After a successful dial/final-rule check, Freedom writes one header, then starts payload copying. Header construction/write failure closes the connection. |
| Source tuple | `proxy/freedom/proxy_header.go:13` | For TCP source to Unix backend, `forwardingHeader` uses accepted source/local TCP metadata and rejects absent/incompatible metadata. Ordinary TCP backends retain their existing destination semantics; Unix-origin forwarding retains its existing behavior. |

This is not a claim that routing has no side effects: webhook actions already
exist. The missing capability is specifically a route-selected PROXY preamble.
Adding `proxyProtocol` to a route today does not activate it. Unknown JSON fields
may be silently discarded; `run -test` success proves neither field recognition
nor emitted bytes. Even `DecodeJSONConfigStrict` means strict JSON syntax, not
`DisallowUnknownFields` schema validation (`infra/conf/serial/loader.go:80`).

### UDP And UDS Are Different Boundaries

Freedom treats TCP and Unix stream destinations as streams
(`proxy/freedom/freedom.go:251`). Its current header-writing condition itself
does not exclude UDP: it writes once to the dialed connection before packet
copying. This is not evidence of a per-datagram PROXY contract or of compatibility
with an arbitrary UDP receiver. The pinned `go-proxyproto` v0.15.0 supports UDP
and Unix-datagram address types in v2; its v1 formatter represents non-TCP as
`PROXY UNKNOWN`. Library serialization is not end-to-end UDP support.

The TCP-to-Unix preservation amendment specifically requires an accepted TCP/IP
tuple. It does not make UDP-to-Unix mixed tuples valid, create a Unix datagram
listener, or recover a remote end user's IP through an arbitrary proxy chain.
An ordinary VLESS Mux inlet preserves the accepted carrier tuple, not a different
original-client tuple for every logical stream. HTTP headers are not a trusted
replacement for that metadata. Keep public client-supplied PROXY acceptance off
unless a separate explicit trusted-proxy contract exists.

## Optional Design, Not Implemented

### Policy And Precedence

If promoted, use a typed per-dispatch value with three policy states:

| State | Meaning |
|---|---|
| Inherit | No route override; use the selected Freedom outbound's existing setting. |
| Disable | Explicitly suppress its header for this dispatch, including when the outbound defaults to v2. |
| Force(version) | Require v1 or v2 for this dispatch; v2 is the motivating case. |

A possible JSON spelling is an optional route `proxyProtocol`: absent means
Inherit, `0` means Disable, and `1`/`2` mean Force. **This spelling is proposed,
not supported configuration.** Presence must survive JSON and protobuf parsing;
a scalar whose zero conflates absent with Disable is insufficient. Explicit
null, unknown values and invalid combinations must be rejected, not ignored.
The internal action is a small typed mode/version value, not a string attribute
bag or a copy of Freedom's mutable configuration.

### Ownership And Data Path

1. A matched route returns its immutable typed override through an optional
   typed Route capability, avoiding an unnecessary breaking addition to the
   existing stable `routing.Route` interface. Lua/third-party route providers
   without this capability mean Inherit; no new Lua syntax is assumed.
2. The dispatcher copies the value into an immutable, hop-scoped dispatch
   envelope after selection. Forced-outbound and default-outbound paths start
   with Inherit. A route choice through a balancer retains the matched route's
   action for the selected compatible handler.
3. The selected supported handler resolves the effective value once. Never
   mutate a shared Freedom Config, handler, stream setting, pool or rule. There
   must be no cross-request bleed between simultaneous Force and Disable uses
   of the same outbound.
4. Freedom remains the header writer. The dispatcher does not prefix raw link
   data: that could corrupt a SOCKS/VLESS/TLS handshake or a Mux carrier. Initial
   proposed scope is a Freedom stream backend, including TCP redirected to UDS.
   An explicit action reaching an unsupported protocol/network fails closed;
   it is not silently ignored and does not fall back to the default outbound.
5. Construct the header from trusted inlet metadata using the existing
   `forwardingHeader` contract. Write it exactly once per successfully opened
   backend stream, before application payload. A partial/failed header write
   closes that stream; do not replay on it. A replacement connection owns its
   own header. H2 requests do not each get a header, and pooled connections
   cannot change source identity midway through their lifetime.

### Isolation And Compatibility

- A `dialerProxy` hop opens another outbound dispatch directly
  (`transport/internet/dialer.go:147`); a caller's action must not leak into that
  hop's own transport handshake. Explicit Force on Freedom-over-dialerProxy is
  deferred until its logical backend address and single-header ownership are
  defined and tested. Inherit keeps existing chain behavior.
- Each Mux.Cool/sing-mux child starts with its own action scope. Do not inherit
  a previously selected action from the carrier or another child. Backend
  stream headers remain distinct from carrier protocol framing.
- Loopback re-enters `DispatchLink` and copies inbound metadata
  (`proxy/loopback/loopback.go:25`). Reset route-action scope before the new
  route pick; never retain a stale override simply because context is inherited.
  Forwarding-header ownership remains separate from the existing loop guard
  and from duplicate-accounting issues such as Config TODO-065.
- OB uses forced tagged dialing (`app/observatory/burst/ping.go:65`,
  `transport/internet/tagged/taggedimpl/impl.go:15`). It must not inherit a
  previous business route's override. Missing source metadata must not be
  replaced with a fabricated client tuple just to make a probe pass.
- Preserve existing behavior for configurations without the new route field,
  including legacy outbound v1/v2 and UDP behavior. The proposed explicit route
  Force path is initially stream-only; no UDP/per-datagram feature is implied.
- No new statistics wrapper or payload copy belongs to this feature. User and
  user-domain counters retain their payload-only accounting boundary; outbound
  transport counters may include the header as they do today.
- Old Core may silently ignore a new route field. Admission must check explicit
  runtime capability before deploying it; parsing success is not compatibility.

## Control Plane

Any promotion must satisfy [CP-1--CP-8](../../spec/README.md#control-plane-parity):

- **CP-1/2:** expose loaded route override/presence through
  `RoutingService.ListRule`, and the selected action through TestRoute or routing
  decision output. `HandlerService.ListOutbounds` continues reporting the loaded
  outbound default, not a falsely mutated per-request default. Runtime policy
  comes from Core, never consumer reads of configuration files.
- **CP-3/4:** extend existing read-only services with additive typed protobuf
  fields; no new mutation RPC or service is justified. Reserve field numbers
  only during an approved implementation, after checking the current schema.
  Existing AddRule must validate/publish the full action atomically and preserve
  the old rule set on rejection.
- **CP-5:** keep responses bounded by loaded rules/current objects; do not report
  credentials or introduce an unbounded per-request history. Policy selection
  is not proof of successful header emission. If applied/error runtime state is
  added, expose it separately through a bounded existing owner snapshot.
- **CP-6:** distinguish Inherit, Disable and Force in RPCs. Include explicit
  capability/presence so older fields/services render unavailable; a missing
  field must not be displayed as a supported Disable policy.
- **CP-7:** real-gRPC tests cover loaded defaults, all three states, selected
  action, AddRule/RemoveRule and older-server absence. Wire tests independently
  prove what was actually emitted.
- **CP-8:** a future paired Sidecar contract would expose typed route forwarding
  in `/xray-debug` and Config/Portal would render configured override separately
  from outbound default. Implementation of those consumers is a dated non-goal
  for this deferred research (2026-11-23), not an exemption when promoting it.
  Reuse existing enabled services; any changed service requirements must be
  declared in tracked node configuration and acceptance.

## Verification And Promotion Gate

The detailed [test matrix](tests.md) is a plan, not completed acceptance.
Promotion requires a consumer, approval of the JSON/protobuf presence contract,
unsupported-protocol and chain/balancer policy, and a decision on how to expose
selected versus actually applied behavior. Before implementation, write the
normal plan/tasks/checklist under the newly allocated Core spec number and move
this directory rather than maintaining a second authoritative copy.

No implementation, tests, build, pin, node change, deployment or source push is
authorized by this draft. Existing forwarding tests reported by the coordinator
are baseline evidence only; this documentation task did not rerun them.
