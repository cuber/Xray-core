# Local Gate Handoff

Executed across 2026-12-01/02, Go 1.27.0 Darwin/arm64. All worker Go/test/fuzz/
vet/formatter sessions exited; local slot released. No further Go edits/tests,
commit/amend/push, production build, approved/pin change, SSH or deployment.

Evidence root remains `../xray-config/.cache/spec028-remediation-20261201/ss2-bounded-close/`.
Frozen Go/mod/sum/proto manifest: `source-final-v3.sha256`, SHA-256:
`e394842e6d7091d2d826efe6eb4a3c67761485ce8a33398524e3375817216bb3`.

| Logs | Actual result |
|---|---|
| 01/02/04 | Compiled old-source real SS2 bound, context/C4 and RPC red failures retained |
| 03/05 | Focused correctness and race20 PASS; later audit additions separately retested |
| 06-09 | Format red/diff retained; two test-file blank lines fixed; format PASS |
| 10/12/13 | Interrupted/brief-overlap runs retained, not accepted as full serial PASS; exact owned-process cleanup audited |
| 14/15 | Serial default affected AnyTLS and full remaining owning race3 PASS; earlier seven fully completed package PASS results retained |
| 16 | Complete full-Core FAIL: only platform environment test; 115 packages PASS |
| 17/18/19 | External-env/leak and missing-audit real red -> green, SS2 focused rerun and strict format PASS |
| 20 | One complete **v2** full-Core command exit0, Dec2 00:04:40-00:21:47; 116 packages PASS, 1613 top-level / 4260 test PASS events, 77 real skip events |
| 21 | Final platform/audit/SS2 focused default race3 PASS |
| 22 | Naturally completed tagged owning FAIL only at threshold RPC initial prerequisite; all other completed package PASS results retained |
| 23/24 | Corrected **whole router/command** default/tagged race3 PASS, 42.796s/40.820s; 50/40ms, 15s and strict eligible/share assertions unchanged |
| 25/26 | Affected AnyTLS tagged race3 PASS 37.373s; full go vet exit0 |
| 27/28 | Each fuzz ran 60s: identity 2,983,145 executions PASS60.623s; expression 3,172,184 PASS60.439s |
| 29-31 | Strict format, manifest verification, diff check exit0; no Go/test/compiler/helper process remained |

**Pending main:** final current-v3 single-command full count1 exit0. V3 differs
from v2 only in the authorized threshold test prerequisite; log20 is not v3 proof.
Main explicitly deferred that next full run. Real opt-in skips, external 600s/
remote/consumer gates and prior source-bound R3 CPU evidence are not relabeled.
No new public opt-in ran and Surge configuration was untouched.

Commit dependencies: Core026 SS2 bound tests require Core011's new qualification
UDP reader (Core011 now lands first); tracked safety_* helpers and command
user_route_rows_test.go provide other helpers. ClaimUserSessions and claimClose
source hunks must land together. Core007 test fixes are self-contained. Core028
Dispatcher tags/hooks/CPU files require paired + main qualification helpers;
Router tags require main + plan helpers; inbound snapshot requires qualification
helpers. Include both default/tagged search/hook implementations and the complete
private Rule/userPlan production cohort. Detailed symbol/file table is private
`handoff-dependencies.md`. Cross-links among 011/026/007 records need their targets
staged together or deferred; dirty-tree compilation can hide missing staged files.
