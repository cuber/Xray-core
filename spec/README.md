# Core Specifications

## Numbering

This repository allocates its own IDs independently of other repositories.
`spec/` and `draft/` are separate sequences: use the highest allocated ID in
the same repository and directory plus one (001 when empty). Do not reuse retired
IDs or consult another repository's counter. IDs stay stable after this migration.
Cross-repository references include repository and directory, not a bare number.
Promotion from draft assigns the next spec ID; deferral assigns the next draft
ID. Record the source-to-destination mapping and reserved old ID in the index,
update links, and move rather than duplicate the authoritative documents.

This repository owns the contracts, implementation plans and verification
evidence for its fork-specific features. They do not depend on the configuration
repository to define Core behavior. Deployment records and consumer tests may
reference sibling repositories as integration evidence, not implementation inputs.

| ID | Contract |
|---|---|
| [030](030-route-proxy-identity/spec.md) | Route-scoped encrypted proxy identity: explicitly opted-in TCP-to-local-Unix Freedom dispatches carry authenticated full email/inbound metadata; single-pick isolation and secret-free control plane. Locally implemented/tested with isolated two-platform candidates on2026-12-03; known first-run fixture failure retained, no production pin or deployment. |
| [001](001-core-fork-contracts/spec.md) | Fork inventory, reconstruction and acceptance index |
| [002](002-core-connection-lifecycle/spec.md) | Dispatch and Hy2 connection lifecycle |
| [003](003-core-listeners-uds/spec.md) | Multi-address listeners and Unix sockets |
| [004](004-core-observatory/spec.md) | Probe groups, URLs and health recovery |
| [005](005-core-routing-balancing/spec.md) | Routing control API and weighted scheduling |
| [006](006-user-domain-traffic/spec.md) | Core user/domain recording, bounded buckets, cursor and RPC; aggregation belongs to Sidecar007 |
| [007](007-core-regression/spec.md) | Regression infrastructure and shared fixes |
| [008](008-anytls/spec.md) | AnyTLS inbound/outbound, routing, statistics and control API |
| [009](009-direct-control-listener/spec.md) | Direct control-plane UDS listener without traffic inbounds/routes |
| [010](010-upstream-main-upgrade/spec.md) | Fixed upstream integration, verification and mainline promotion; node rollout remains explicit |
| [011](011-ss2022-safety/spec.md) | Permanent SS2022 authentication, handshake, UDP/session and resource safety contract |
| [012](012-dns-outbound-servers/spec.md) | DNS servers restricted to named outbounds for `targetStrategy` lookups; per-server caches, strict isolation; read-only `DNSService` |
| [013](013-sing-mux-inbound/spec.md) | Opt-in per-inbound sing-mux server for mihomo/sing-box multiplexing; stream parity, bounds, revocation, read-only `GetInboundMuxStats` (promoted from draft003) |
| [014](014-observatory-track/spec.md) | Burst observatory `track`: an outbound's observation follows another outbound's probe, so balancers fail over on one probe per path; read-only `ObservatoryService.GetTrack`, Portal display (approved 2026-10-29, no draft) |
| [015](015-observatory-force-down/spec.md) | Burst observatory force down: a control-plane-owned runtime set of probes that balancers treat as dead (and their `track` followers); `OutboundStatus.force_down*`, `ObservatoryService.Get/SetForceDown`; probing and measured health unchanged (promoted from draft004, approved 2026-10-30) |
| [016](016-weighted-least-ping-fallback/spec.md) | weightedLeastPing fallback: with a `fallbackTag`, a balancer whose candidates are all measured and none alive uses it (W1); otherwise FR-006 unchanged; `GetBalancerInfo` reports `fallback` (approved 2026-11-02, hq la.aaitr.att) |
| [017](017-balancer-fallback-chain/spec.md) | Balancer fallback chains: a `fallbackTag` may name a balancer, nested to any depth; the fallback graph must be acyclic (checked at every publish), each pick resolves on one map with a guard, a connection passes each loopback once; `ListBalancers`, `GetLoopGuards`, `FallbackInfo.chain` (approved 2026-11-05, implemented 2026-11-06; asz.lite `hk-balancer` → `ahk-balancer` → `ctc-balancer`) |
| [018](018-startup-loop-checks/spec.md) | Loops refused before start: a `dialerProxy` cycle (S1) and a possible loop through a loopback (S2) fail `core.New` (`run -test` exit 23), and `AddRule`, `RemoveRule`, `OverrideBalancerTarget` and `AddOutbound` refuse a change that would create one; no new runtime state (approved 2026-11-06) |
| [019](019-balancer-members/spec.md) | Balancers as members: a balancer lists member balancers (`balancers`), each level picks among its own candidates with its own weights, a member's availability and delay bubble up from its level and fallback; members need a fallbackTag and every outbound observed; one acyclic graph of member and fallback edges; `ListBalancers` flat with members and status (approved 2026-11-06) |
| [020](020-balancer-picks/spec.md) | Balancer picks on the control plane: each candidate's status, weight and share, strategy, override/fallback; no pick path changes (2026-11-06). P6–P9 (2026-11-08): `tracked_from`, `reason`, `provenance` and CLI source. P10 (2026-11-19): loaded weightedLeastPing `maxRTT`/`rttTolerance` through additive `weighted_policy`, CLI and Sidecar018 B6/Config022; local verification, production adoption separate |
| [021](021-quic-loss-recovery/spec.md) | QUIC loss recovery and redundancy: opt-in `quicParams` for the delayed-ACK timer, ACK threshold, initial RTT, PTO backoff limit and loss thresholds; byte-identical copies of small and tail datagrams; read-only `HandlerService.GetQuicStats` (loss, PTOs, copies, RTT per handler) and `xray api quicstats`; library changes on the spec022 fork under its own spec001 (approved 2026-11-07) |
| [022](022-quic-go-fork/spec.md) | quic-go fork dependency: `replace github.com/apernet/quic-go => github.com/cuber/quic-go`, first pinned at the upstream base itself (no code change); append-only fork lines (spec023; now `fork/2026-11-07/184d081eef3e`) carry patch series owned by the fork's own specs, carried to a new line with every upstream raise; guard test on the replace (approved 2026-11-07) |
| [023](023-fork-lines/spec.md) | Fork lines for Core and quic-go: append-only `fork/<YYYY-MM-DD>/<12-hex upstream fork point>`, the date the generation was opened (Beijing time); every rebase opens a new line in both forks on the same date; `origin` upstream, `cuber` ours; pins stay hashes, `xray-config/xray-core/line` selects the Core line and `build.sh` checks the quic-go pin's generation; [SOP](023-fork-lines/sop.md), [register](023-fork-lines/lines.md); `develop` became `fork/2026-11-07/0888beb38a9b` (approved 2026-11-07) |
| [024](024-hy2-relay-session/spec.md) | Hy2 relay sessions: a session owner (`hysteriaSettings.session`) keeps a pool of 1–16 connections that scales by open streams and drains without moving flows; relay outbounds (`settings.relay`) send as other users of the same server inbound, negotiated once per connection in `Hysteria-Relay` with each user's own credential and the server client's `relay` list, `0x402` streams and indexed UDP sessions; probes rotate over the pool; refused relays are dead in `track`; `GetQuicStats` session, connection and relay fields (approved 2026-11-08) |
| [025](025-hy2-padding/spec.md) | Hy2 padding switch: opt-in `hysteriaSettings.disablePadding`; each end stops padding only what it sends (client: the authentication request and TCP request headers; server: the authentication response and TCP response headers); unnegotiated and wire-compatible, since receivers already accept zero; relay outbounds follow their session owner; `GetQuicStats` `effective.padding`; never a fleet default, and only inside a WireGuard tunnel (xray-config checks) (approved 2026-11-08; Core side implemented 2026-11-09, consumers and gate pending) |
| [026](026-connection-control/spec.md) | Connection control: the stream worker binds each connection to its user (Hy2 at accept, other protocols at the first dispatch through a per-connection dispatcher) and marks Mux.Cool and sing-mux carriers; `HandlerService.GetConnections` reports live TCP, carriers, Hy2 QUIC connections, streams and UDP sessions and SS-2022 UDP sessions per inbound and per user; `CloseConnections` closes chosen users' objects (a relayed Hy2 user only its streams), bounded and idempotent; `xray api conns` and `connclose` (approved 2026-11-10; Core side implemented 2026-11-10, gate and consumers pending) |
| [027](027-threshold-least-ping/spec.md) | thresholdLeastPing: a new balancer strategy (`maxRTT` required, optional `recoverRTT` hysteresis) that prefers candidates under the limit, then its fallback if that is under the limit, then the fastest usable option, else an explicit blackhole or drop, never the default outbound; decisions computed when observations change and bubbled to dependent balancers, picks read the published pass; every choosable outbound must be observed; runtime policy and decisions in `RoutingService` (approved 2026-11-14, rewritten 2026-11-15; implementation not started) |
| [028](028-user-route-attributes/spec.md) | Structured user route attributes: canonical identity admission, `landing:`/`attr:` AND/OR groups, bounded matching, runtime revocation/compensation contract, per-user closing observation and additive runtime capability; promoted from draft008, Implementing 2026-12-01; [local evidence and remaining gates](028-user-route-attributes/implementation.md), revocation capability held at 0; consumers/production activation separate |
| [029](029-observatory-runtime-config/spec.md) | Observatory runtime configuration: additive read-only `GetProbeConfig`, sanitized normalized burst groups, current subjects, transport/override policy and shared process identity; promoted from draft009, implemented locally 2026-12-03; [local verification and remaining gates](029-observatory-runtime-config/plan.md); production qualification incomplete, no deployment |

The 2026-10-17 mainline review keeps feature boundaries stable rather than
splitting AnyTLS inbound/outbound or merging traffic listeners003 with direct
API009. Their ownership, rollback and verification differ. Spec007 remains the
shared regression/fix owner, not one numbered spec per narrow bug. Spec010's
current contract is now separated from its
[initial investigation](010-upstream-main-upgrade/initial-investigation-20261004.md);
historical Draft/auth restrictions do not override later explicit adoption.

The verified `rebase/main-20261014` runtime is promoted to `develop` on
2026-10-17; see [promotion and code-identity boundaries](010-upstream-main-upgrade/main-promotion-20261017.md).
On 2026-11-07 `develop` became the line `fork/2026-11-07/0888beb38a9b`; branches, generations and pins
follow [spec023](023-fork-lines/spec.md).
The original candidate worktree and its exact rollback bundles remain frozen.
Current feature contracts are maintained by their
owning specs; dated acceptance remains bound to its tested revisions. Candidate
integration/release progress is recorded in [spec010](010-upstream-main-upgrade/implementation.md),
not inferred from the imported source fork's historical PASS results.
The consumer half of former Core006 is now
[Sidecar007](../../xray-sidecar/spec/007-domain-traffic-aggregation/spec.md).
Spec010 tracks upstream migration and integration; spec011 owns the lasting
SS2022 safety contract. Existing requirement IDs and frozen evidence stay stable.

Each implementation commit owns its corresponding numbered spec; a spec may have
multiple cohesive increments. Shared prerequisites precede their consumers, and
research-only draft commits remain separate from runtime implementation.
The [2026-10-14 split](001-core-fork-contracts/history-split-20261014.md) records
the recent six-to-ten increment mapping and unchanged runtime-tree proof.
AnyTLS remains
last in the original 001-008 reconstruction. Later features allocate new IDs.
001 is the cross-feature index, not a separate runtime feature.
On 2026-09-27 the user authorized repository-local renumbering: old global
005/006/007/008/009/010/011/012 map to local 001/002/003/004/005/006/007/008.
Historical hashes, requirement IDs, test names and evidence filenames remain
provenance, not allocations in the new sequence. Next spec: 031; next draft: 010.

[Route-scoped encrypted identity](030-route-proxy-identity/spec.md) was approved
2026-12-03 with an explicit specification-first instruction. It owns a narrow
local-stream identity action inspired by draft006, not that draft's broader
numeric route overrides, remote forwarding or UDP proposal. Local source and
candidate verification are recorded in its evidence; production pin and
deployment remain separate. Its receiver belongs to
Sidecar030 and its private integration to Config056, independently numbered.

[Observatory Runtime Configuration](029-observatory-runtime-config/spec.md) was promoted from
Core draft009 to spec029 on 2026-12-03 at the user's implementation request. Draft009 stays reserved;
the authoritative spec, plan, tasks and checklist were moved, not duplicated. Local Core implementation
and verification are authorized. A later explicit authorization permits one local append commit and
the standard wrapper's isolated clean Darwin/Linux candidate build; deployment, push, fork-line changes
and approved artifact/consumer pin updates remain excluded. Probe/route behavior is unchanged.
The optional [route-scoped PROXY override](../draft/006-route-proxy-protocol/spec.md)
is Core draft006 (2026-11-23), deferred without implementation or deployment authority.
The optional [egress-aware OB/track metadata](../draft/007-egress-aware-observatory/spec.md)
is Core draft007 (2026-11-24), deferred with a verification plan and Sidecar
draft005 companion. Current operation keeps independent business OB and leaves
Core unchanged; the draft is not an implementation backlog item.
[Structured user route attributes](028-user-route-attributes/spec.md) were promoted
from Core draft008 to spec028 on 2026-12-01 (operator: "很好，转正吧"). Draft008
remains reserved. The authoritative documents were moved once, including their
[promotion review](028-user-route-attributes/promotion-review-20261201.md),
[contracts](028-user-route-attributes/contracts.md), plan, tasks and checklist.
Spec028 is Implementing; its first Core candidate is committed locally, while
consumer adoption has not started. The [executable matrix](028-user-route-attributes/acceptance.md)
and implementation ledger distinguish passed local checks from outstanding gates.
Private entry policy/explicit forwarding remains in xray-config draft012, and port
consolidation stays separately deferred in Config draft013. Promotion changes no
runtime source, binary, config or service and grants no deployment/push authority.
Core spec008 remains AnyTLS.
The [thresholdLeastPing contract](027-threshold-least-ping/spec.md) (first written as a leastPing maxRTT setting, renamed and rewritten 2026-11-15) was promoted from draft005 to spec027
on 2026-11-14 after design clarification and the operator's promotion request. Draft005 remains reserved;
the authoritative documents were moved, not duplicated. It is not implemented and does not authorize deployment.
Core draft002 was promoted to [spec010](010-upstream-main-upgrade/spec.md)
on 2026-10-14 following explicit implementation authorization.

## Control-Plane Parity

Adopted 2026-10-20 (user: "后续所有对core的改动，都需要考虑控制面，你得记录一套规约").
These rules bind every Core spec and change; a spec that does not satisfy them is
incomplete.

- CP-1 Scope: a change that adds or alters configuration, loaded runtime state,
  selection or scheduling decisions, caches, health, sessions or counters defines
  how the control plane observes it, in a `Control Plane` section of its spec. A
  change with no new observable state says so with the reason (for example an
  internal bug fix).
- CP-2 Runtime truth: report what the running instance loaded and does, through
  Core gRPC. Consumers do not reconstruct runtime state from configuration files
  when Core can report it.
- CP-3 Read-only first: observation RPCs have no side effects. A mutating RPC needs
  its own requirement, authorization, failure and rollback semantics.
- CP-4 Placement: extend the service that owns the feature (Handler, Routing,
  Observatory, Stats, Logger); add a service only for a new feature domain, register
  it in `infra/conf/api.go` and `main/distro/all`, and document its `api.services`
  name. Proto changes are additive; field numbers are never renumbered or reused.
- CP-5 Safety and bounds: a new RPC returns no secret the caller could not already
  read (strip URL userinfo; no user keys), bounds its response by configured
  objects, and holds only short read locks that never stall the data plane.
- CP-6 Compatibility: an older Core answers `Unimplemented`; consumers render
  "unavailable", never a guess, an empty list presented as healthy, or file data.
- CP-7 Tests: a contract test calls the RPC through a real gRPC server on a started
  instance, covering a default configuration and the feature's own state.
- CP-8 Consumers: the same spec family names the Sidecar `/xray-debug` field and the
  Portal presentation (in the Sidecar and Config specs), or records them as a dated
  non-goal. Nodes enable a new service through tracked `api.services`, and
  acceptance covers it where the feature is deployed.

Existing specs adopt these rules when they are next changed.

Approved, Implementing, Implemented and Superseded specs live here. Undecided
proposals belong in `draft/`, not in the implementation backlog. Move documents
when promoting or deferring them; do not maintain duplicate authoritative copies.

Read `spec.md`, the plan, tests and tasks before changing a contract. Record
actual test commands, source revisions, failures and skips. A compiled binary,
an existing test file or a deployment is not by itself proof of acceptance.
Runtime changes require targeted tests, full relevant regressions, race checks,
format checks and supported-platform builds. Integration/deployment authority is
separate from implementation approval. Historical paths and hashes in evidence
remain historical facts; they are not commands to reset the current branch.

The 001-008 documents moved from xray-config on 2026-09-27. Core source and
verification code are unchanged by that documentation migration.

## Paths and Historical Evidence

Current Core source paths and Go commands are relative to this repository root.
Sidecar and configuration integration remain in `../xray-sidecar` and
`../xray-config`; xrayctl deployment/build commands run from xray-config, not
from Core. The Core contracts do not make those repositories runtime inputs.

Historical reports retain their original execution cwd, branch names, commit
hashes, commands, timestamps and outcomes. In particular `../xray-core`,
`../xray-core-spec` and `.cache/...` inside past evidence may be relative to the
then-current xray-config cwd. They are historical provenance, not instructions
to switch the current checkout. Research tables describe their dated baseline,
not necessarily today's dependency versions. Migration does not claim tests
were rerun against newly numbered commits. Shared 001 evidence is included with
the final 008 commit; earlier commits intentionally contain forward references
to that final series index and to later specs.

The original seven-commit reconstruction was adopted on local `develop`; later
increments and their current ownership are recorded in the split report above.
The numbering backup is
`backup/develop-before-local-spec-ids-20260927` at `4a93cc18`.
The earlier documentation-bearing series is `refactor/spec-owned-docs-20260927`.
The untouched pre-migration series is preserved as
`backup/spec-final-pre-docs-20260927` at `cea5d5a1`. See the
[migration record](001-core-fork-contracts/document-migration.md) for invariants.
