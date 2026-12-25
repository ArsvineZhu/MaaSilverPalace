# 希尔伯特旅馆（Hilbert Hotel）领域模块

隔离的 L3 领域插件（`internal/domain/hilbert/`），负责零精力消耗的有界肉鸽房间流程。所有坐标、ROI、层级/难度按钮与多语系 OCR 关键词均外置于 [data/hilbert/layout.json](../../../data/hilbert/layout.json)（由 [schemas/hilbert.schema.json](../../../schemas/hilbert.schema.json) 校验）。

## 状态机与关键节点（1280×720）

| 状态 | 入口 / 特征 | 动作 |
| --- | --- | --- |
| `TODO_PANEL` | `F2` -> `待办事项` | OCR 动态定位并点击「希尔伯特旅馆」顶栏页签 -> 卡片 `(372, 380)` 传送至旅馆马车，大世界通过前台扫描码 `W` 靠近并按 `F` 入馆 |
| `WEEKLY_REWARD_MODAL` | 交互 `[F]` 后弹出 `每周报酬` | 点击右上关闭 `(1230, 42)` |
| `ZONE_LOBBY` | 3 层级大厅 | `tier 1..3`: `(775, 622)` / `(978, 540)` / `(1130, 462)` |
| `TIER_SELECT` | 难度 I–IV 选择界面（含未完成残局「续订客房」） | 存在残局优先点击 `续订客房 (1150, 648)`；新开局选 `difficulty 1..4` -> `登记入住 (1092, 662)` |
| `ROOM_IDLE` | `进度 X/8`（难度 I）至 `X/12`（难度 IV），`与目标交互后开启战斗` | 若已达目标房间数按 `ESC` 暂停退出，否则按 `F` 开启战斗 |
| `COMBAT_ACTIVE` | `击败所有敌人: x/y`（共享 `(127, 95)` 小地图雷达） | 委托 L1 事件驱动 `CombatKernel`（简化模式连贯长按 `LMB` + 全屏正交十字闪光 & 48kHz WASAPI 进程音频预警 + 紧致 `[RMB]` QTE） |
| `CATALYST_PICK` / `COURTESY_CARD_PICK` | `催化剂选择` / `礼宾卡选择` | 先选卡 `(316/640/964, 400)` 再点 `确认 (1140, 662)` |
| `ROOM_TRANSITION` | `选择一扇门|下一房间|进入下一` / `[F] 钩索` | 若已达目标房间数按 `ESC` 退出，否则按 `F` 钩索并向前走过光门 |
| `PAUSE_MENU` | `暂停中`（`继续` / `保留进度` / `退出战斗`） | 点击 `保留进度 (128, 598)` 安全离开并保留进度 |
| `EXIT_CONFIRM` | `客房寻珍` / `是否结算` | 点击 `确认 (753, 511)` |
| `SETTLEMENT` | `战斗失败` -> `终止并结算` / `住宿中止` -> `退出` | 点击 `终止并结算 (470, 658)` 或 `退出 (527, 657)` 后复位至 `/world/idle` |

## 安全红线与命令

- 默认零精力消耗：`RunHilbert.default_check = false`，不触碰自然精力与付费入口。
- 命令行入口：

```sh
go run ./cmd/maasp combat hilbert --dry-run --json
go run ./cmd/maasp combat hilbert --tier 1 --difficulty 1 --max-rooms 1 --dry-run --json
```
