# Acceptance Matrix

Execution is recorded in [local verification](local-20261203.md),
[native evidence](native-20261203.md) and
[codec/RPC evidence](control-plane-codec-20261203.md); a row's partial coverage
is not its complete release acceptance. IDs and observable invariants remain.
Use real started Core instances where indicated;
an encoder calling its own decoder is not sufficient interoperability evidence.

| ID | Requirements | Test and required observation |
|---|---|---|
| V01 | FR-001--004 | Real config build: missing field keeps old bytes; valid object loads; null/wrong type/v1/unknown field/bad key/UDP/balancer/remote/chained targets fail before activation |
| V02 | FR-003--004 | Actual AddRule plus handler replacement: reject incompatible state, preserve the old published rules; runtime replacement cannot silently emit raw payload |
| V03 | FR-005--006 | Authenticated SS2/VLESS/AnyTLS/Hy2 logical TCP streams to a Unix receiver: exact email, attrs, original inlet/instance; absent user fails, no admin substitution |
| V04 | FR-005--006 | Remove/recreate an inbound with the same tag during a held stream; its old instance never becomes the new instance. Mux client tuples cannot replace authenticated origin |
| V05 | FR-007 | Fast, slow and wrapped router paths choose the same action/tag once; counting matcher/webhook verifies no second selection; IPIfNonMatch semantics remain intact |
| V06 | FR-008 | Race test marked/plain routes and at least two emails concurrently through one Freedom handler; every captured backend prefix matches only that dispatch |
| V07 | FR-008 | Mux.Cool, sing-mux and Hy2 relay child streams retain correct users, each gets one own header; no carrier header or sibling action inheritance |
| V08 | FR-008 | Loopback re-route, forced OB and nested/internal tagged dialing clear the outer action; no proxy authentication or probe bytes are prefixed accidentally |
| V09 | FR-009 | Short-write transport, partial-write failure, cancellation, failed randomness and failed final rule: one bounded write sequence or close; never duplicate header or raw fallback |
| V10 | FR-009 | Original application bytes hash-identical after prefix removal; real HTTP1, h2c, TLS/H2 and a non-HTTP TCP payload. User/domain counters are not wrapped twice |
| V11 | FR-010--011 | Independent fixed-key/fixed-nonce wire vector and receiver fixture; bit flips in prefix/length/address/version/nonce/ciphertext/tag fail authentication |
| V12 | FR-010--011 | Empty/truncated/oversized/duplicate/unknown identity TLVs and claims, malformed protobuf, invalid UTF-8 and invalid required fields fail without plaintext use or panic |
| V13 | FR-011 | Distinct fresh encryption on repeated identical identities, random-source failure, key mismatch/retirement; per-key GCM limit/lifetime is documented, never a reset-counter claim |
| V14 | FR-012 | Real gRPC ListRule/TestRoute/GetProxyIdentityInfo, subscription and inspection clones: loaded action/counters correct, exact canary key/Base64/raw key bytes never escape |
| V15 | FR-012 | Old/missing/unregistered capability reports unavailable; feature-off and feature-on cases use actual started instances, TestRoute causes no encryption or dial |
| V16 | SC-002--004 | Existing Freedom v1/v2/TCP-to-Unix and finalRules; SS2, VLESS, AnyTLS, Hy2/relay, routing/attrs/balancer, user/domain statistics and connection lifecycle regressions |
| V17 | NFR/plan | Race and bounded fuzz for frame/config decoders; benchmarks/allocs on no-action and action paths; goroutine/FD cleanup after cancel/errors |

## Execution Tiers

1. Unit/contract: config, codec fixed vectors, one-pass decision, clone redaction,
   handler compatibility, partial writes and fake-clock boundary cases.
2. Native integration: actual authenticated protocols, both Mux implementations,
   relay/forced/loopback paths, real Unix and TLS receivers, real gRPC, negative
   producer/receiver version combinations. Use reserved example identities only.
3. Release regression: affected packages ordinary/race, repeated focused race,
   bounded single-worker fuzz, whole-repository vet/formatter/protobuf generation
   checks. Keep old-executable prerequisites/skips explicit.
4. Formal candidate: authorized clean-source two-platform wrapper. Before a
   production rollout, Config's stability-check and source-bound Akile plan must
   pass. A local compile or unit PASS cannot replace those gates.

Receiver replay, shared-socket isolation, public job ownership and full
entry-to-coordinator traffic have additional cases in Sidecar030 and Config056.
Failures are retained; WAN flakiness is not solved by replacing required
site evidence with another endpoint or increasing retries without a budget.
