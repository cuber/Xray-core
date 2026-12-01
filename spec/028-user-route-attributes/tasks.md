# Tasks: User Route Attributes

Status: **Implementing**, 2026-12-01. Core increments are in progress; completed tasks
are checked only after their evidence is recorded in [implementation.md](implementation.md).
Consumer/remote adoption remains separately gated. Existing UA/V IDs stay
stable; V-025/V-026 remain reserved for consumer-owned transferred work.
The [executable matrix](acceptance.md) maps dynamic D01-D15 and all V cases to
actual test names, observation oracles and explicit remaining boundaries.

## Core Implementation

- [ ] T001 [US-001/002/003] Freeze source/API/toolchain and compatibility inventory;
  files: baseline test fixtures and design evidence; depends: implementation authorization;
  requirements: UA-1/2/4, C1; tests: V-002/008/011/012/030; evidence: actual baseline
  output, field-number inventory, private reserved-shape inventory and synthetic negative controls.
- [x] T002 [US-001] Add independent reference and versioned cross-language vectors;
  files: leaf parser/router testdata with producer adoption contract; depends: T001;
  requirements: UA-1/2/3, C1; tests: V-001/003/004/005/009/010/032/038/039;
  evidence: hand-labelled delimiter, bare-token order, Unicode and VMess cases, no production parser as oracle.
- [ ] T003 [US-001] Implement bounded no-regex parser/validator in `common/protocol/userroute`;
  depends: T002; requirements: UA-1/2, C1; tests: V-001/004/005/006/030/032,
  P02/03/04/07, identity fuzz; evidence: checked spans, operation counts and allocation/size assertions.
- [x] T004 [US-001] Cover all static/dynamic/direct-protobuf identity admission;
  files: protocol conversion, SOCKS/HTTP, SS2 single/relay, AnyTLS constructor, VMess
  private generator/wrappers, Hy2 relay grant validation; depends: T003;
  requirements: UA-2/4, C1; tests: V-005/016/022/031/039; evidence: rejection before
  mutation, correct error propagation and preserved credential/legacy behavior.
- [ ] T005 [US-001] Implement typed compilation, compatibility and pre-Stats/outer-route defense;
  files: router condition/config/snapshot/dispatcher; depends: T003/T004;
  requirements: UA-3/4/5; tests: V-002/003/007/009/010/011/013/014/015/016/017/018/027/028/029/032,
  expression fuzz; evidence: independent backend/DNS/Stats oracle and unchanged stable public contexts.
- [ ] T006 [US-001/002] Select measured parse-sharing and landing index integration;
  files: private router evaluation and benchmarks, inbound admission benchmarks;
  depends: T005 and T007-T009 correctness fixtures for final acceptance;
  requirements: UA-3, SC-004; tests: V-006/013/014/015/017/028, P01-P09;
  evidence: >=10 paired samples, confidence bounds, escape/stack and scan/lookup/lock counts,
  published complexity/decision; prototype measurements may precede lifetime completion.
- [ ] T007 [US-002] Implement TCP/UDS publication/revalidation and child admission barrier;
  files: inbound workers/ownership/handler lifecycle; depends: T004;
  requirements: UA-6, C3; tests: V-017/018/022/033; evidence: both C3 schedules,
  cancelled child joining and unrelated-user isolation, including pre-bound Hy2 child entry paths.
- [ ] T008 [US-002] Implement Hy2 auth barrier, relay constraint and XUDP ownership/fencing;
  files: Hy2 account/hub, Mux.Cool server/XUDP lifecycle; depends: T007;
  requirements: UA-6, C3; tests: V-021/022/033/042; evidence: initializing/detached/active
  races, VR identity parity, no cross-user reuse/eviction and no network I/O under state locks.
- [ ] T009 [US-002/003] Implement current per-user closing obligations, coherent snapshots and instance IDs;
  files: Core instance initialization/context, inbound ownership/connections,
  QUIC stats, SS2 UDP/XUDP lifecycle;
  depends: T007/T008; requirements: UA-6, C4; tests: V-021/022/035/036/037,
  P09; evidence: both close/retire orders, repeated close cannot hide pending work,
  no unbounded user history or transition gap, same-tag handler replacement detected.
- [ ] T010 [US-003] Add/generate C5 RPC fields and capability/CLI/debug-consumer contract;
  files: common identity proto, Routing/Handler proto/handlers/CLI and spec026 cross-reference;
  depends: T005/T007/T008/T009; requirements: UA-2/3/4/6, CP-1..CP-8, C5;
  tests: V-019/020/035/036/037/038/043; evidence: real started-instance gRPC,
  one-generation raw/compiled rules, default/old servers, field bounds/presence and no secrets.

## Consumer-Owned Activation Dependencies

- [ ] T011 [US-002/003] Adopt independent Sidecar/Auth/Config specs and implementations
  only when separately authorized; depends: C5 contract + their own approvals;
  requirements: UA-4/5/6, C2/C6, CP-8; tests: V-008/012/016/020/023/024/034/038/040/041/044;
  evidence: journaled exact-slot full/delta sync, no ambiguous-write retries, compensation,
  snapshot aggregation, actual capability/closing gate, desired-vs-applied UI and conservative
  route-loop/lifecycle/trace parity. No sibling ID or implementation is allocated by this task list.

## Qualification And Handoff

- [ ] T012 [US-001/002/003] Run all owning-package targeted/full/race/fuzz and performance suites;
  depends: T003-T010; requirements: SC-001..SC-005; tests: all Core-owned active V cases
  plus P01-P09; evidence: non-empty discovery, raw failed/passing/skipped runs and source-bound matrix.
  Consumer-owned cases remain pending until T011, not silently skipped into completion.
- [ ] T013 [US-002/003] Commit accepted source and build isolated Darwin/Linux candidates
  with the normal wrapper; depends: T006/T010/T012 and explicit build/commit authorization;
  requirements: SC-006; evidence: formatting/vet/proto reproducibility, both binaries and
  source metadata/hashes. Do not replace approved artifacts, fetch, change pins or activate services.
- [ ] T014 [US-002/003] Authorized native/Akile stress/chain/rollback qualification and
  consumer handoff; depends: T011/T013 and corresponding remote-test authorization;
  requirements: SC-001..SC-006; tests: full protocol/chain matrix and V-044;
  evidence: real reconnect identities, exact counters, resource/cleanup fences, rollback
  proof and explicit remaining gaps. This is not a production deployment task.

## Coverage Audit

### Dynamic Acceptance Increment (2026-12-01)

These bounded tasks record the operator's follow-up request without checking
the broader T001-T014 requirements complete.

- [x] T015 Map every active V requirement and dynamic D01-D15 to named executable
  tests, observation oracles and explicit Core/consumer/remote gaps in acceptance.md.
- [x] T016 Prove five live identity transitions across six native protocols using
  real gRPC, unchanged credentials, distinct backend markers, exact targeted
  closing/instance proof and unrelated-user isolation (D01-D07).
- [x] T017 Cover dynamic TCP/UDS, SS2 UDP, h2mux/smux/yamux, raw Stats/domain totals
  and hot AddRule/RemoveRule/rejection/restoration (D08-D11/D15).
- [x] T018 Run the independent 1920-case route oracle, 24 exact DNS-call cases and
  concurrent typed publication/user-frame checks (D12-D14).
- [x] T019 Complete the source-bound verbose functional, five-run race, full
  repository, formatting and vet gates; preserve all initial failures and final
  outputs in the implementation ledger. Local build/pin/activation boundaries
  remain those of T013; this task does not grant remote adoption.

### Requirement Mapping

| Requirement | Tasks | Verification |
|---|---|---|
| UA-1 grammar | T001-T003 | V-001/004/005/030; identity oracle/fuzz |
| UA-2 strict admission/canonical bytes | T002-T004/T010/T011 | V-004/005/016/019/029/031/038/039 |
| UA-3 matching/complexity | T003/T005/T006 | V-002/003/006/009/010/011/013/014/015/017/018/027/028/032; P01-P09 |
| UA-4 compatibility/rollback | T001/T004/T005/T010/T011/T014 | V-008/012/020/030/037/044 |
| UA-5 producer/config method | T005/T011 | V-007/016/023/024/027/034/040/041/044 |
| UA-6 all-object revocation | T007-T011/T014 | V-021/022/033/034/035/036/037/040/041/042; P09 |
| CP-1..CP-8 | T009/T010/T011 | V-019/020/023/024/035/036/037/038/043 |

Every active V-001..V-044 case (excluding transferred V-025/V-026) maps above or in
the individual task rows. Readiness checks mark document completeness only; the
unchecked tasks remain the actual implementation/validation state.

2026-12-01 local checkpoint: T002/T004 have their owning parser/admission/VMess/API
tests and synthetic fixtures. Other tasks include additional qualification beyond
their implemented code; their unchecked boxes are intentional. In particular,
current `revocation_version=0`, the remaining performance/Hy2/native cases and
consumer/Akile work prevent an overall completion claim. A permitted local
candidate build does not waive those gates; its source stamp is not promotion.
