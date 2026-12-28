# 悬赏缉录域（`internal/domain/bounties/`，L3）

本文档说明 MaaSilverPalace (MaaSP) **L3 悬赏域** 的架构、实机 720p 状态机、零体力安全特性与 CLI/GUI 入口。

## 1. 分层与依赖隔离

- **允许依赖**：`internal/platform`（L0 `InputBus` / `DiagStream`）、`internal/vision`（L1 `Engine`）、`internal/c3`（L1 `CombatKernel`、`WorldMarkerHomingSkill`、`EngageCombatSkill`）、`internal/ariadne`（L2 `SettingsGuard` 与 `/world/idle`）。
- **禁止依赖**：严禁导入任何兄弟域（`internal/domain/combat`、`coffeehouse`、`scarletgambit` 等）或 L4 层。
- **零硬编码数据**：全部 `1280×720` ROI、点击坐标、3 个子节点坐标、目标标记模板与双语 OCR 关键词外置在 [data/bounties/layout.json](../../../data/bounties/layout.json)，由 [schemas/bounties.schema.json](../../../schemas/bounties.schema.json) 强校验。

## 2. 实机 720p 流程与标定坐标

2026-12-21 实机通关「放贷者哈曼特」（先击败左子节点「哈曼特一号」，即解锁中心大悬赏；击破后自动发放 `2000` 声望、`20` 活跃度、`10` 宝石等奖励，零精力消耗）：

| 状态         | 实机触发与精确坐标 (`1280×720`)                                                                                                                                                                                                       |
| :----------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| ESC 菜单翻页 | P1 右侧翻页箭头 `(1126, 355)` -> P2 `悬赏缉录` `(298, 320)`                                                                                                                                                                           |
| 悬赏缉录页   | `前往万事公契栏` `(641, 379)`                                                                                                                                                                                                         |
| 万事公契栏   | 轮播卡片 `接取` / `查看` 位于 `(731, 476)`；翻页 `<` `(346, 652)` / `>` `(935, 652)`                                                                                                                                                  |
| 悬赏详情页   | 中心大悬赏 `(640, 290)`；外围 3 子节点 `(392, 412)` / `(640, 560)` / `(888, 412)`；完成任意前置子节点即盖章 `Complete` 并解锁 `悬赏目标`                                                                                              |
| 追踪与传送   | 右侧面板 `追踪调查` `(1080, 658)` -> 地图 `快速移动` `(1083, 658)`                                                                                                                                                                    |
| 逼近目标     | 落地距目标约 `9–13m`；使用模板 [bounty_target_marker.png](../../../assets/resource/base/image/bounties/bounty_target_marker.png) 配合 L1 `WorldMarkerHomingSkill`（金色圆环前向判定 + `m` 距离 OCR + 自适应步长），防俯仰跳变与走过头 |
| 对话与战斗   | 遇 `[F]` 对话/调查则按 `F` 并以 `Space` 推进；最终均进入与 `历练` 一致的 3D 简化战斗（`击败所有敌人`），复用 L1 `CombatKernel` + QTE 识别                                                                                             |
| 结算         | 子节点 `挑战成功 / 悬赏目标已发现 / 前往 (640, 658)`；大悬赏 `挑战成功 / 悬赏目标已达成`，底部 `返回 (470, 658)` 与 `查看其他悬赏 (808, 658)`                                                                                         |

## 3. Win32 输入边界

与 `combat` 一致：ESC 菜单与万事公契栏 2D 操作走 `SendMessageWithCursorPos` 后台零抢焦点；3D 接近与简化战斗经 `InputBus.WithForegroundLease` 前台 `Seize` + `SendInput` 硬件扫描码执行，并在退出时经 `AttachThreadInput` 恢复原窗口且调用 `SetWindowPos(HWND_NOTOPMOST)`。

## 4. 自定义节点与命令行 / GUI 入口

Go 自定义节点（`internal/host/runtime.go`）：`RunBounties_Init`、`RunBounties_SelectNode`、`RunBounties_WalkToBoard`、`RunBounties_NavigateAndFight`、`RunBounties_ObserveClues`、`RunBounties_ExecuteNode`。

```sh
go run ./cmd/maasp combat bounties --dry-run --json
go run ./cmd/maasp combat bounties --max-bounties 1 --dry-run --json
go run ./cmd/maasp combat bounties --small-only --max-bounties 1 --dry-run --json
```

GUI 任务名：`RunBounties`（`assets/tasks/RunBounties.json`，位于 `daily` 分组 `ClaimTodo` 之前，默认不勾选，选项 `Bounty_Scope`: `all` / `small_only`）。
