# 希尔伯特旅馆（Hilbert Hotel）领域模块

隔离的 L3 领域插件（`internal/domain/hilbert/`），负责零精力消耗的有界肉鸽房间流程。所有坐标、ROI、层级/难度按钮与多语系 OCR 关键词均外置于 [data/hilbert/layout.json](../../../data/hilbert/layout.json)（由 [schemas/hilbert.schema.json](../../../schemas/hilbert.schema.json) 校验），完整交互状态拓扑与退出边见 [docs/domains/topology/hilbert.md](../topology/hilbert.md)。

Go 自定义节点（`internal/host/runtime.go`）：`RunHilbert_CheckQuota`、`RunHilbert_Init`、`RunHilbert_NavigateRoom`、`RunHilbert_SelectCard`、`RunHilbert_CombatKernel`。

## 四阶段 Pipeline 架构（`hilbert_flow.json`）

管线按 4 个互不重叠的阶段隔离，便于在 Maa Support (MSE) 中逐段定位与单步调试：

1. **会话初始化与分流（`RunHilbert_Run` -> `RunHilbert_Init` -> `RunHilbert_SelectStage`）**：
   - `RunHilbert_Init` 重置 `RuntimeTracker` 的已通房间数（`roomsCleared`）与室内寻路状态（`nav`），并以 `RunHilbert_Run.attach.max_rooms` 作为单次推进房间数唯一真相源（不再用 `CombatNode.max_hit` 硬截断战斗）。
   - 若启动时已身处房间/选卡/战斗/结算中，直接切入阶段 2；否则进入阶段 1。
2. **阶段 1：入馆导航（`RunHilbert_NavigateIntoHotel`）**：
   - 经 `ESC -> 待办事项 -> 希尔伯特旅馆 -> 卡片 (372,380) -> 快速移动` 传送至旅馆马车。
   - **落地无需移动**：实测传送后即在交互范围内，识别大世界 HUD 与 `[F] 希尔伯特旅馆`（`[560, 320, 340, 100]`）直接按 `F` 入馆。
   - 楼层大厅选择目标层级（`tier 1..3`），存在未完成残局优先点 `续订客房 (1150, 648)`，否则选难度后点 `登记入住 (1092, 662)` 进入房间。
3. **阶段 2：局内主循环（`RunHilbert_RoomLoop`）**：
   - 严格只处理房间内状态，顺序为：结算页离店 / 战败终止 / 确认结算 / 暂停保留进度 → 催化剂·礼宾卡·商店选择（`RunHilbert_SelectCard`，使用 `CloneROI` 隔离区域确认选卡状态后提交）→ 房间战斗（`RunHilbert_CombatKernel`，无 `max_hit` 阻断）→ **配额达标按 ESC（`RunHilbert_CheckQuota`）** → 室内寻路穿门（`RunHilbert_NavigateRoom`，基于悬浮房间标签与门洞几何绑定选择目标出口）。
   - `RunHilbert_CheckQuota` 仅在 `roomsCleared >= maxRooms` 且已领完战后选卡、处于安全脱战室内态时命中，按下 `ESC` 进入阶段 3；跨房间时 `RuntimeTracker.SyncRoomNumber` 自动重置室内寻路游标。
4. **阶段 3 & 4：保留进度离店与返回大世界（`RunHilbert_SaveAndExit` -> `RunHilbert_ReturnWorld`）**：
   - 暂停菜单点击 **`保留进度`（`(118, 598)`）** 安全保存楼层进度（严禁误点下方「退出战斗」放弃进度）。
   - `RunHilbert_ReturnWorld` 完整承接 `住宿中止 / 住宿完成` 结算页（点击 `退出 (527, 657)`）、`客房寻珍` 二次确认、`暂停保留进度`、大厅右上 `X (1230, 42)` 与 `Ariadne` 动态拓扑（已接入 `20_hilbert.json`），确定性复位至 `sp://world/idle`。

## 关键状态与锚点（1280×720）

| 状态                                   | 入口 / 特征                                         | 动作                                                                                       |
| :------------------------------------- | :-------------------------------------------------- | :----------------------------------------------------------------------------------------- |
| `WORLD_CARRIAGE`                       | `功能轮盘` + `希尔伯特旅馆` `[560, 320, 340, 100]`  | 原地按 `F (vk=70)` 入馆                                                                    |
| `ZONE_LOBBY`                           | `会员特权\|每周报酬` `[20, 110, 180, 210]`          | `tier 1..3`: `(795, 650)` / `(978, 540)` / `(1130, 462)`                                   |
| `TIER_SELECT`                          | `续订客房` / `登记入住` `[980, 620, 240, 80]`       | 有残局优先点 `续订客房 (1150, 648)`；新开局选难度后点 `登记入住`                           |
| `COMBAT_ACTIVE`                        | `击败所有敌人\|简化模式` `[20, 150, 260, 60]`       | 委托 `RunHilbert_CombatKernel`（胜利后递增 `roomsCleared` 并重置室内寻路）                 |
| `CATALYST_PICK` / `COURTESY_CARD_PICK` | `催化剂选择\|礼宾卡选择\|纪念品选择\|商店`          | `RunHilbert_SelectCard` 评分选卡并确认                                                     |
| `ROOM_NAV`                             | `与目标交互后开启战斗\|选择一扇门\|下一房间`        | 配额未满时委托 `RunHilbert_NavigateRoom`；配额达标时 `RunHilbert_CheckQuota` 按 `ESC` 离店 |
| `PAUSE_MENU`                           | `保留进度` `[40, 560, 200, 75]`                     | 点击 `保留进度 (118, 598)` 安全保存离开                                                    |
| `EXIT_CONFIRM`                         | `客房寻珍` `[280, 175, 220, 60]`                    | 点击 `确认 (753, 511)` 后等待结算页                                                        |
| `SETTLEMENT`                           | `住宿中止\|住宿完成\|探索结算` `[420, 15, 440, 80]` | 点击左下 `退出 (527, 657)` 返回大世界                                                      |

## 安全红线与命令

- 默认零精力消耗：`RunHilbert.default_check = false`，不触碰自然精力与付费入口。
- 命令行入口：

```sh
go run ./cmd/maasp combat hilbert --dry-run --json
go run ./cmd/maasp combat hilbert --tier 1 --difficulty 1 --max-rooms 1 --dry-run --json
```
