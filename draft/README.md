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
| 006 | Draft / Deferred, 2026-11-23; narrow follow-up approved2026-12-03 | [Route-scoped PROXY protocol override](006-route-proxy-protocol/spec.md): general Inherit/Disable/Force, v1/remote/UDP policy remains deferred. The distinct local encrypted identity action is owned by [spec030](../spec/030-route-proxy-identity/spec.md), not a promotion or implementation of this whole draft. |
| 007 | Draft / Deferred, 2026-11-24 | [Egress-aware observatory tracking](007-egress-aware-observatory/spec.md): one physical Sidecar OB response, independently fresh per-business metadata gates on track, additive runtime visibility and [verification plan](007-egress-aware-observatory/tests.md). Current decision remains independent OB per business, without Core changes; producer policy belongs to Sidecar draft005. No implementation/build/deployment authorized. |
| 008 | Promoted to spec028, 2026-12-01; ID reserved | [Structured user route attributes](../spec/028-user-route-attributes/spec.md): canonical identity/matching, UA-6 runtime revocation and closing-state contracts; Implementing, local candidate only and qualification incomplete. Entry policy and port consolidation stay in Config draft012/draft013. |
| 009 | Promoted to spec029, 2026-12-03; ID reserved | [Observatory runtime configuration](../spec/029-observatory-runtime-config/spec.md): read-only loaded normalized burst groups, sanitized URLs, budgets, current subjects, transport and process identity. Local implementation/verification authorized; no deployment or probe algorithm change. |

Draft009's authoritative spec, plan, tasks and checklist were moved to
[spec029](../spec/029-observatory-runtime-config/spec.md), not copied. Its former ID is reserved;
the next Core spec is 031 (spec030 allocated separately) and the next Core draft is 010. Promotion and local verification do not
authorize production deployment, pin updates or push. A later explicit user authorization permits
one local spec029 append commit and an isolated clean Darwin/Linux candidate build, not replacement
of approved artifacts or changes to the fork line.

Draft008 was integrated and then promoted on 2026-12-01. Its entire authoritative
document set now lives in [spec028](../spec/028-user-route-attributes/spec.md);
the [promotion review](../spec/028-user-route-attributes/promotion-review-20261201.md)
preserves the findings, design resolutions and actual promotion outcome. Do not
recreate a second authoritative copy under draft008. No feature was implemented by promotion.

On 2026-10-05 the user explicitly assigned this proposal draft002 and requested
its installation in the canonical Core repository, not a cache clone. The earlier
[declarative node configuration draft001](../../xray-config/draft/README.md)
remains owned by xray-config (now superseded by its spec010); its documents are not copied here. This explicit
allocation does not establish a shared cross-repository counter. Core draft001
has no allocated proposal; the next Core draft is 010.
