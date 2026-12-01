# Drafts

Undecided designs live here, separately from implementation specifications.
Draft IDs increase independently within this repository, starting at 001.
Do not derive them from spec IDs or another repository's IDs. Existing IDs remain
stable. When promoting a draft, allocate the next local spec ID, move its
documents and record the mapping here; never keep two authoritative copies.

| ID | Status | Proposal |
|---|---|---|
| 002 | Promoted 2026-10-14; ID reserved | [spec010: fixed-main upgrade](../spec/010-upstream-main-upgrade/spec.md) |
| 003 | Promoted 2026-10-22; ID reserved | [spec013: sing-mux inbound multiplexing](../spec/013-sing-mux-inbound/spec.md); consumer [Sidecar spec010](../../xray-sidecar/spec/010-entry-multiplex/spec.md), promoted from its draft001 |
| 004 | Promoted 2026-10-30; ID reserved | [spec015: observatory force down](../spec/015-observatory-force-down/spec.md); consumers [Sidecar spec015](../../xray-sidecar/spec/015-cdt-quota-guard/spec.md), [xray-config spec016](../../xray-config/spec/016-ahk-cdt-quota/spec.md) |
| 005 | Promoted 2026-11-14; ID reserved | [spec027: thresholdLeastPing](../spec/027-threshold-least-ping/spec.md): a new balancer strategy with a required RTT limit, optional recoverRTT hysteresis, fallback weighed by its own result, degraded and explicit terminal outcomes, observation-driven decisions; implementation not started |
| 006 | Draft / Deferred, 2026-11-23 | [Route-scoped PROXY protocol override](006-route-proxy-protocol/spec.md): current route/Freedom boundaries, optional typed per-dispatch Inherit/Disable/Force policy, concurrency/chain/Mux isolation, control plane and [verification plan](006-route-proxy-protocol/tests.md). No current active consumer need; no implementation or deployment authorized. |
| 007 | Draft / Deferred, 2026-11-24 | [Egress-aware observatory tracking](007-egress-aware-observatory/spec.md): one physical Sidecar OB response, independently fresh per-business metadata gates on track, additive runtime visibility and [verification plan](007-egress-aware-observatory/tests.md). Current decision remains independent OB per business, without Core changes; producer policy belongs to Sidecar draft005. No implementation/build/deployment authorized. |
| 008 | Draft, audit-revised 2026-12-01 | [Structured user route attributes](008-user-route-attributes/spec.md): explicit format discriminator, generic attributes with bare-token byte order, `landing:`/`attr:` AND/OR groups, strict canonical admission across all account constructors, UA-6 runtime revocation (closing the handshake-bind race, UDS workers and Mux.Cool `XUDP`), pre-Stats defensive checks and control-plane boundaries; [bounded `uint16` span parser and benchmark-gated reuse/indexing](008-user-route-attributes/algorithm.md), [functional/fuzz/complexity/allocation verification](008-user-route-attributes/tests.md). Entry policy/explicit forwarding belongs to xray-config draft012; port consolidation is separately deferred in Config draft013. Documentation only; no implementation/build/deployment authorized. |

Draft008 was integrated into the development line on 2026-12-01. Its
[promotion review](008-user-route-attributes/promotion-review-20261201.md) identifies
three UA-6 correctness gaps to resolve before promotion; this is not an attribute implementation.

On 2026-10-05 the user explicitly assigned this proposal draft002 and requested
its installation in the canonical Core repository, not a cache clone. The earlier
[declarative node configuration draft001](../../xray-config/draft/README.md)
remains owned by xray-config (now superseded by its spec010); its documents are not copied here. This explicit
allocation does not establish a shared cross-repository counter. Core draft001
has no allocated proposal; the next Core draft is 009.
