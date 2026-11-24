# Freedom Target DNS And Exact Accounting

Approved2026-11-24: implement the investigation's fix and test sufficiently on
the three Akile hosts. Owning spec012 extends DNS resolution; spec006 continues
to own accounting. No production rollout or general loopback accounting rewrite.

## Problem And Boundary

Real JSON Freedom compatibility parsing moves targetStrategy to socket settings.
Consequently the existing handler-only tagged lookup does not run. Freedom's
final-rule check, actual DialSystem resolution and later PacketWriter lookups
lose the outbound tag. The last two legacy callers also risk using another
instance's global DNS client.

WDA's loopback workaround resolves correctly but re-enters dispatcher.WrapLink,
doubling the shared user's counters and potentially replacing original-domain
attribution with unknown. The recorded4096/4096 versus8192/8192 reproduction is
evidence of the workaround, not evidence that direct Freedom itself double-counts.

Fix the DNS paths so a direct Freedom path is sufficient. Do not delete the JSON
migration, add broad skip-accounting flags, change UDP's session-based domain
accounting, or hide the generic loopback control's existing duplicated counters.

## Implementation

1. Add a context-owned tagged lookup beside LookupForIPContext. It resolves only
   through ResolveDNSClient(ctx); absence of a Core owner fails rather than using
   a package-global client. The legacy no-context helper keeps compatibility.
2. Generic handler targetStrategy passes its explicit own tag to that helper.
3. DialSystem passes a tag only for a Freedom business-target dial, identified
   by the active outbound. Proxy-server lookups for SOCKS/VLESS stay untagged.
   Preserve IPv4/IPv6 strategies, source address, happy-eyeballs and force failure.
4. Freedom finalRules uses that same owner/tag before opening a connection.
   Do not change AsIs/system-resolver behavior or weaken private-IP rules.
5. PacketWriter keeps the request context and a copied own tag. First-domain
   cache seeding and each later domain use the same resolver view. Never derive
   the identity from a mutable parent outbound after a chained dispatch starts.
   Maintain packet drops on forced lookup failure, original reply metadata and
   per-session domain-to-IP stability. No new locks or background maintenance.
6. Preserve non-PacketConnWrapper sequential writers used by dialerProxy. Their
   downstream protocol still owns resolution of forwarded packet destinations;
   test that no upstream tag leaks into those protocol-server lookups.

## Control Plane

This fixes internal lookup provenance, not configuration, policy or new state.
DNSService.ListServers already reports loaded outboundTags and per-view caches;
StatsService already reports user counters and domain buckets. No additive proto
is necessary. Consumers keep their existing Sidecar/Portal fields; a new UI or
capability field is a dated non-goal for this increment. A loaded binding alone
is not acceptance: real JSON requests must increment the correct fixture's
query count, reach its answer and produce exact RPC counters. Unimplemented and
domain-stats-disabled behavior retain their existing meaning.

## Verification Matrix

All new cases run offline using owned temporary DNS/echo/proxy listeners.
No system DNS, active GUI clients or installed service is changed.

| Area | Positive/negative oracle |
|---|---|
| JSON compatibility | top-level targetStrategy, legacy freedom.domainStrategy and explicit sockopt each reach the bound DNS answer; parser migration preserved |
| Views/caches | A/B bound servers plus unrestricted C answer one name differently; actual accepts and query counters identify the view; no cross-cache answer |
| Ownership | two live Cores with different answers, alternating/concurrent requests; initializing a global client cannot redirect either Core |
| Families | IPv4/IPv6 answers and source families; Force failure never queries the unbound server; non-force fallback remains its existing contract |
| finalRules | bound IP denied before dial; alternate DNS answer cannot bypass denial; allowed/private rules unchanged |
| UDP | first and later domains, repeated targets, mixed IP/domain, same IP different ports, failed second lookup and subsequent valid datagram; exact reply metadata |
| Chains | Freedom to/from SOCKS and VLESS; proxy-server lookup stays untagged, business lookup uses the final Freedom tag; TCP and UDP dialerProxy sequential-writer branch exercised |
| UDS/defaults | redirect to Unix bypasses DNS; unbound/default, hosts and FakeDNS precedence unchanged; no missing-owner fallback |
| Accounting | real Stats RPC:4096 bytes each way remain4096, not8192; domain retains its name; compare plain and pre-resolving loopback controls |
| Streams | multiple users/domains concurrently, sniff cache replay and VLESS Mux streams; independent exact totals, no cross-user/domain contamination |
| Disabled stats | user counters remain exact, domain service reports disabled/no buckets; no synthetic enabled flag |
| Control plane | real gRPC DNSService bindings/cache counts agree with query/accept evidence; StatsService counters/bucket sequence are read without resetting |

Each implementation-specific regression must fail on the baseline for its intended
reason. Keep failures and skips; a skipped IPv6 or chain case is not PASS coverage.
UDP domain attribution remains per session, not per datagram. Unsupported
multi-domain accounting is explicitly separate from correct UDP DNS routing.

## Akile Execution And Fences

2026-11-24 read-only access confirmed HK, TK and LA. No prior test processes;
installed Core/Sidecar PIDs: HK506614/506602, TK161312/161296,
LA521282/521251. These observations are not the final activation/test baseline.

Use xrayctl switch's prepared Core-only bundles and migration native-test with
prepared-candidate to execute the same-revision Linux test binary on all three.
Original services/config/certificates/statistics/LA Rathole and muse stay installed
and fenced. Never install the candidate just to execute an isolated test.

Run gate plan against installed revisions; Freedom/socket hot-path changes are
expected L2. Follow its exact output, one heavy suite at a time, rotating over
at least two available Akiles; use baseline and candidate A/B plus the native
DNS/accounting matrix. Record elapsed workload, corruption/failures, quiet-phase
resources and cleanup; timeout or lost final evidence is failure, not an implicit
pass. No production WDA cutover and no normal build artifact replacement.

## Evidence

Implementation and local functional/race regressions are complete; actual
candidate revision/hashes and Akile results remain pending. All new cases run
three race rounds, including the loopback accounting boundary control. Formatting
and vet pass. The full local suite is not green:3830 tests passed,76 conditional
cases skipped and TestHy2LossRecoveryMaxAckDelay failed its20ms wall-clock delta
assertion. A fixed30-run diagnostic reproduced that assertion on unchanged
b71f8c0 (1/30) and candidate (5/30), with no Hy2/QUIC code/test changes. Preserve
this limit independently of the new-feature results; do not claim a green suite.
The historical private reproduction is referenced by xray-config TODO-065; it is
not counted as testing the new candidate. Keep this file's scope stable across
test-only amendments; append executed evidence separately without pretending a
doc-only revision is the tested binary.
