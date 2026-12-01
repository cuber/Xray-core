# Requirements Checklist: User Route Attributes

Status: **Approved design**, promoted 2026-12-01 from Core draft008. Checked items mean the design says what
must be built/tested, not that the feature exists or tests passed. Source baseline
and original review are in [promotion review](../promotion-review-20261201.md).

## Design Completeness

- [x] Goals, legacy baseline, US-001..US-003 priorities and SC-001..SC-006 acceptance are explicit.
- [x] UA-1..UA-6 and stable V identifiers are mapped to tasks and owners.
- [x] Exact discriminator, canonical byte/token ordering, missing-fact behavior and old matcher compatibility are defined.
- [x] Numeric V1 bounds and CPU/allocation gates are acceptance criteria, not undefined placeholders.
- [x] All constructors, pre-Stats defense, script/default/forced routes and stable context/DNS behavior are covered.
- [x] PR-01 uses acknowledged slot journaling, inverse remove-new/restore-old, bounded compensation and visible ambiguity.
- [x] A user read is explicitly not a fence for an in-flight timed-out write; no invented exactly-once guarantee.
- [x] PR-02 states publish/revalidate/claim ordering, child ownership and TCP/UDS/Hy2/XUDP barriers without I/O under locks.
- [x] PR-03 chooses per-user current closing obligations, coherent snapshots and Core/inbound instance identity.
- [x] Completion requires callback and owned retirement, not repeated `pending=0` or an absent unsupported row.
- [x] Unicode lowercase profile and generated VMess structured-principal preservation are unambiguous.
- [x] RPC shapes/field numbers are additive proposals, with real-server/older-server/presence/bounds tests.
- [x] CP-1..CP-8 covered; same-generation runtime truth, dated consumer implementation non-goals and activation dependencies stated.
- [x] Consumer desired/edit states remain separate from Core runtime truth; private policy/port retirement stay outside Core.
- [x] Independent labelled/reference vectors, negative controls, deterministic race schedules and real protocol/RPC payload are planned.
- [x] P01-P09 measure whole-path costs, including account checks; no parser-only speed or zero-test pass claim.
- [x] Plan/tasks/risk/rollback/authorization boundaries exist; no implementation task is marked complete.

## Promotion Administration

- [x] User authorized promotion on 2026-12-01: "很好，转正吧".
- [x] Core spec sequence checked: assigned 028; existing AnyTLS spec008 unchanged.
- [x] Authoritative documents moved once, draft008 reserved, Core and affected external navigation updated.

## Implementation / Activation Gates (Not Done)

- [ ] Core implementation, schema generation, targeted/full/race/fuzz/performance evidence.
- [ ] Consumer-owned specs/code adopt C2/C4/C6, including ambiguity and rollback gates.
- [ ] Committed isolated dual-platform build and authorized native/Akile resource/chain qualification.
- [ ] Independent production authorization, actual pre-stage capability and paired recovery/acceptance plan.

Document link/identifier/whitespace checks are reported separately in the follow-up
review. They must not be used to check off any of these runtime gates.
