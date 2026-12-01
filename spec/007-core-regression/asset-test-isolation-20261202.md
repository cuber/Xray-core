# Asset Test Environment Isolation

Execution date: 2026-12-02, following the full-Core run that started on
2026-12-01. The existing evidence root remains
`../xray-config/.cache/spec028-remediation-20261201/ss2-bounded-close/`;
old names, failed logs and source manifests are not renamed or overwritten.
Status: red/green, corrected default/tagged RPC race3, vet, both 60s fuzzers and
final format/hash checks passed; slot released. Full Core on v2 exited 0.
The later threshold RPC fixture correction is source v3; its whole-Core gate is
explicitly deferred to main's next serial window, not inferred from v2.
No production platform code, dependency or assertion budget
changed. No commit, release build, pin update, SSH or deployment.

## Defect

`common/platform/platform_test.go: TestGetAssetLocation` assumed that both asset
environment names were absent, then used unscoped `os.Setenv` for its explicit
override. A caller's legitimate `XRAY_LOCATION_ASSET` made the default-directory
assertion fail, and the explicit override leaked `xray.location.asset=/xray` into
later tests in the same process. The literal basename `t` could also accidentally
resolve from an installed system asset directory.

`EnvFlag.GetValue` uses LookupEnv: present-but-empty is still an explicit value.
The fix first registers restoration with `t.Setenv(key, "")`, then unsets the
original name and `NormalizeEnvName` alias for the default case. Subtests apply
explicit original-name and alias overrides with `t.Setenv`, and a nested caller
checks that both inherited values are restored exactly. A unique temporary
basename replaces `t`. Executable-directory and explicit `/xray` semantics,
including the Windows path assertion, remain unchanged.

This is test isolation, not a production fallback/empty-value behavior change.
Only `common/platform/platform_test.go` changes in this family. Darwin/arm64
execution does not claim Windows runtime coverage.

## Evidence

| Artifact | Actual result |
|---|---|
| `logs/16-core-default-full.jsonl` | Complete original command exited 1; 115 packages passed, only common/platform TestGetAssetLocation failed. Not relabeled as full-Core PASS |
| `before/platform_test.go` | Original test saved before edits |
| `before/platform_test-regression-red.go` | Original implementation plus the new inherited-environment restoration assertion, retained for the red run |
| `logs/17-platform-env-and-cancel-audit-red.log` | Compiled red with both external asset names set to the existing DAT root: wrong default path and the exact original-name `/xray` leak asserted. Independent command-audit red belongs to Core026 |
| `logs/17-red-source.sha256` | Source bindings for that red run |
| `logs/18-final-focused-green.log` | Same external environment: default, explicit original name, explicit alias, and inherited-value restoration passed; SS2 bound and cancellation-audit focused reruns also passed |
| `logs/19-format-after-final-fixes.log` | Strict fork/upstream format check exited 0 |
| `source-final-v2.sha256` | Frozen Go/mod/sum/proto manifest after platform isolation and the separately authorized Core026 cancellation audit fix |
| `logs/20-core-default-full-final.jsonl` | One complete v2 command exited 0, 00:04:40 to 00:21:47 on December 2; 116 packages passed, 4260 test PASS events, actual opt-in skips retained. Not package-composite acceptance |

The final full command deliberately retains the same actual DAT dependency as
the original run, rather than clearing its external environment to hide the
failure. The DAT files are independently hashed in `dat-assets.sha256`:

```sh
env -u XRAY_TEST_NETWORK -u XRAY_TEST_PROXY -u XRAY_TEST_UDP_PROXY \
  XRAY_LOCATION_ASSET=/Volumes/Linux/opensource/cuber/xray-config/xray/dat \
  go test -json ./... -p=1 -parallel=1 -count=1 -timeout=20m
```

The red and focused green additionally set `xray.location.asset` to that same
existing root, proving isolation of both spellings. No assertion, test-local
timeout, source fixture or production resource is removed to obtain green.
Final results and pending main-owned v3 full gate are in the
[minimal ledger](../028-user-route-attributes/final-local-gates-20261202.md).

## Threshold RPC Prerequisite

The full tagged owning command in log 22 naturally exited 1. Only
`TestThresholdLeastPingOverRPC` failed in its second repetition, at the strict
eligible-loser assertion. The actual RPC reported b's RTT as 61.351125ms,
latched and `max_rtt_exceeded`, correctly above configured maxRTT=50ms. The test
had only waited for primary a; it had not established the premise that b's actual
sample had recovered below 40ms. Initial HTTP probe RTT includes the time held
at the target's release barrier, not only its nominal 20ms sleep.

With explicit narrow authorization, only that initial phase predicate changes:
require primary a and b's known actual RTT below the original recoverRTT=40ms.
The predicate does not wait on WithinLimit, eligible reason or share. The existing
strict eligible/share assertions then run unchanged on that same RPC snapshot.
maxRTT=50ms, recoverRTT=40ms, the 15-second wait deadline and every production
threshold policy remain unchanged. A wrong eligibility/share result on a measured
sub-recovery candidate still fails immediately.

The original test source is preserved as `before/threshold_rpc_contract_test.go`,
and original log 22 is never relabeled as PASS. All other fully completed tagged
owning package PASS events remain their own evidence. Corrected default and
tagged whole router/command race3 regressions run separately; the full AnyTLS
engine is not repeated for this fixture-only change.

`source-final-v3.sha256` differs from v2 only in this test file. Main explicitly
owns the later final serial whole-Core run on v3, and allowed this worker to finish
the targeted/RPC regressions, vet/fuzz and release its slot without another
17-minute full run now. The successful log 20(v2) is **not** proof of whole-Core
exit 0 on v3. Final documentation must retain this outstanding main-owned gate.

## Control Plane

No runtime/configuration/RPC state changes in this test-only increment; no new
Sidecar/Portal field or capability is needed (CP-1/CP-8 non-goal, 2026-12-02).
The concurrent cancellation-audit change is separately owned by
[Core026](../026-connection-control/ss2-bounded-close-20261201.md), not this fix.
