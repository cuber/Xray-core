# 连接生命周期任务

## 2026-11-26 VLESS canceled dial

- [x] Reproduce two-second canceled retry in virtual time and real TCP/UDS Core shutdown.
- [x] Add opt-in context-aware backoff; preserve legacy timing and resource ownership.
- [x] Keep accepted callback joins, redirect ownership and all deployment timeouts.
- [ ] Complete targeted race, whole-tree, format/vet, committed dual-platform build and isolated Akile gates.
- [ ] Record verified candidate identity and remaining deployment boundaries.

## 2026-10-15 Hy2 loopback source increment

- [x] Reproduce real auth timeout and capture wildcard/specific-address same-port
  endpoints; retain baseline source contract and deterministic wire failures.
- [x] Preserve explicit IPv4/IPv6 Gateway, dialerProxy, request owner/cancellation
  and shared outbound metadata; run complete Hy2 directory race/vet/format checks.
- [x] Record exact results and inference boundary in
  [owning evidence](hy2-loopback-source-20261015.md); freeze Go source for main.

Final review, commit/pin/build and broader acceptance remain main-owned.

## 2026-10-14 increment

- [x] Extract optional retirement, sender validation and rejected-object cleanup.
- [x] Extract redirect cancellation and all reader interruption forwarding.
- [x] Preserve original code bytes; independently run affected-package race tests.
- [x] Record ownership/dependencies without copying AnyTLS integration contracts.

Whole-tree/build results: [split report](../001-core-fork-contracts/history-split-20261014.md).
The remaining tasks and status statements are historical reconstruction evidence.

- [x] T001 [US-001] 从 001 提取契约和 V-001 至 V-004 稳定编号。
- [x] T002 [US-001] 对照历史重建提交检查内容与依赖，执行原有定向测试。
- [x] T003 [US-001] 记录历史基线 tree 对比；区分基线与后来授权的测试增量。
- [x] T004 [US-001] tests.md 对照实际测试名提供独立复验流程。
- [x] T005 [US-001] 完成 64KiB、真实超时/Interrupt、100 轮并发关闭、响应 packet、
  三入口并行正负向、Hy2 锁隔离与失败清理补测，并执行三轮 race。
- [x] T006 [US-001] 固化 packet 仅响应方向、Cancel 不是 Close、重复 clean 非任意
  client.close 契约；明确全局 FD 与成功 Hy2/NAT 场景不在本次证据内。
- [x] T007 [US-001] 将 spec/plan/tasks/tests/checklist 同步到实际通过结果。
- [x] T008 [US-001] 已通知父流程 002/003 源码冻结；后续仅改文档，提交由父流程处理。

[补测证据](../001-core-fork-contracts/evidence-006-007.md)记录精确命令与退出码。
补测任务完成不表示提交、全平台 CI、全量回归或部署完成；本轮无提交。
