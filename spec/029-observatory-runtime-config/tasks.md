# Tasks

- [x] C001 Normalized active effective config snapshot, with no file reads or probe mutation.
- [x] C002 Additive protobuf/RPC, ControlInstanceID and explicit old-observer availability/reason.
- [x] C003 Sanitization/default/override/track/transport and concurrency tests, including real gRPC,
  disk independence, current membership, old method paths and simulated old-server Unimplemented.
- [x] C004 Ordinary/race/vet/affected regressions, formatter and scoped protobuf reproducibility;
  exact counts/skips/failures recorded in [plan.md](plan.md), not a full release gate claim.
- [x] C005 Consumer availability contract and source-bound local evidence; no production deployment.
- [ ] C006 Repository-wide proto header gate: six unchanged HEAD mismatches remain, outside this task.
- [x] C007 Isolated dual-platform build handoff prepared after explicit authorization for one local
  append commit; approved hashes, gates and private receipt location recorded in plan.md. Actual build
  runs after this snapshot is committed/clean and its result belongs to that receipt, not this checkbox.
- [ ] C008 Actual downstream consumer unavailable rendering/integration; separately owned, not a
  Core-only test result. Frozen old executable compatibility is not substituted by the mock service.
- [ ] C009 Production stability/stress qualification remains unauthorized and unrun; isolated candidate
  construction does not imply this gate passed. No push, fork-line or approved artifact/pin change.
