# Tasks

- [x] T001 [US-001] Record approved scope, source facts, wire contract and cross-repository ownership; validate document links and requirement coverage.
- [x] T002 [US-001] Add strict schema/protobuf and action admission -- `infra/conf/router*`, `app/router/config.proto`; V01--V02; integrated ordinary/race passed.
- [x] T003 [US-001] Implement bounded AES-GCM codec with independently fixed fixtures -- ordinary/race and independent vectors passed; see control-plane-codec-20261203.md. Timed fuzz/release gates remain T008.
- [x] T004 [US-001] Bind immutable accepting inbound instance and retain it across logical streams -- session/inbound/Mux/Hy2 boundaries; V03--V04/V07; integrated native ordinary/race passed.
- [x] T005 [US-002] Carry immutable per-dispatch actions through optional fast/slow route decisions, including resets -- router/dispatcher/internal-dial boundaries; V05--V08; integrated ordinary/race passed.
- [x] T006 [US-001] Extend only the Freedom local-stream writer, with one header and strict failures -- V09--V10; integrated writer/native/counter ordinary/race passed.
- [x] T007 [US-003] Implement secret-free ListRule/TestRoute/event output and GetProxyIdentityInfo -- scoped real gRPC ordinary/race passed; see control-plane-codec-20261203.md. Final compatibility review and integrated regression remain T008.
- [x] T008 [US-002] Run local native/race/fuzz/regression/benchmark matrix and record all failures/skips -- local-20261203.md retains the first-run fixture collision and successful repeats; not remote stability or an opt-in acceptance claim.
- [x] T009 [US-003] Authorized local append source and clean isolated two-platform wrapper candidate completed; final source/artifact receipts are in private Config056 local-20261203.md. No approved artifact/pin/push/deploy; remote stability remains separate.
