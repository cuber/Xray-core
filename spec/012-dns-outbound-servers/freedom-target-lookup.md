# Freedom Target DNS And Exact Accounting

Approved 2026-11-24: implement the investigation's fix and test sufficiently on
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

2026-11-24 read-only access confirmed HK, TK and LA. Installed Core/Sidecar PIDs
and hashes are fenced by the actual native runs. An argv-prefix-only preflight
cannot exclude older relative-argv workers; historical leftovers are recorded
separately in the operational audit and were not attributed to this candidate.

Use xrayctl switch's prepared Core-only bundles and migration native-test with
prepared-candidate to execute the same-revision Linux test binary on all three.
Original services/config/certificates/statistics/LA Rathole and muse stay installed
and fenced. Never install the candidate just to execute an isolated test.

Run gate plan against the release actually compared; inventorying older installed
revisions does not grant a full upgrade waiver. This increment compares approved
b71f8c0 with candidate c071ae37 and is L2. Follow the output, one heavy suite at a time, rotating over
at least two available Akiles; use baseline and candidate A/B plus the native
DNS/accounting matrix. Record elapsed workload, corruption/failures, quiet-phase
resources and cleanup; timeout or lost final evidence is failure, not an implicit
pass. No production WDA cutover and no normal build artifact replacement.

## Evidence

Implementation and local functional/race regressions are complete. All new cases run
three race rounds, including the loopback accounting boundary control. Formatting
and vet pass. The full local suite is not green: 3830 tests passed, 76 conditional
cases skipped and TestHy2LossRecoveryMaxAckDelay failed its 20ms wall-clock delta
assertion. A fixed 30-run diagnostic reproduced that assertion on unchanged
b71f8c0 (1/30) and candidate (5/30), with no Hy2/QUIC code/test changes. Preserve
this limit independently of the new-feature results; do not claim a green suite.
The historical private reproduction is referenced by xray-config TODO-065; it is
not counted as testing the new candidate. Keep this file's scope stable across
test-only amendments; append executed evidence separately without pretending a
doc-only revision is the tested binary.

Candidate source is c071ae37d71da9621605cc6559f82d78d9e90a88, built through the
wrapper as a clean Darwin/Linux pair; the native Linux scenario executable has
the same clean VCS revision. Both local implementation commits are append-only:
2766d074 (Core006) then c071ae37 (Core012). No push or production activation.

Native HK/TK/LA runs each passed 34 cases/subcases with zero skips/failures,
including the actual DNS/Stats RPC and sequential UDP writer matrix. The config
repository's candidate-pair full suite passed 2502 tests with one unrelated
thresholdLeastPing whole-rehearsal opt-in skip.

Both L2 server rotations passed with domain traffic enabled in baseline and
candidate, two Mihomo versions and sing-box clients. Each case ran 600s chaos,
15s settle, 120s quiet and natural retirement. No corrupt payloads, quiet TCP
failures, panic lines or path notes; nested member traffic exceeded its 10% gate.

| Server/case | Peak G/FD | Peak RSS KiB | Retired G/FD | Retired H2/carriers |
|---|---:|---:|---:|---:|
| HK baseline |1208/240|75612|11/8|0/0|
| HK candidate |1173/234|75880|17/8|0/0|
| LA baseline |1184/237|81976|16/9|0/0|
| LA candidate |1168/229|82300|16/9|0/0|

HK candidate retired RSS was higher, so LA's additional read-only heap samples
were compared too: baseline HeapAlloc 9137392 bytes versus candidate 7943432,
both at NumGC 220, without forcing GC or changing the gate. Peaks were comparable
and FD/goroutines retired; no sustained new resource growth was observed under
this workload. This is not a universal absence-of-leaks proof or a 24h soak.
The supplemental heap observer's SSH interruption is retained as an evidence gap;
resumed explicit queries captured both retirement stages.

Installed services/pins/approved artifacts stayed unchanged. Owned test processes,
temporary directories, upload files and staged candidates were cleaned; frozen
private evidence bundles remain. Historical unrelated test residues were not
silently deleted or claimed clean. No WDA production loopback removal occurred;
that cutover must require this actual Freedom fix, not only a loaded DNS binding.
