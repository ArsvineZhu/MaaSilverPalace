# Ariadne 子拓扑：hilbert

> 对应 `internal/ariadne/topology/20_hilbert.json` 真相源的拓扑参考文档。

**模块范围**：希尔伯特旅馆子拓扑：楼层大厅、难度入住、暂停保留进度、确认结算与住宿中止离店

- 本模块节点数：`6`
- 显式跳转边：`6` 条；路由器隐式合成返回边：`0` 条
- 返回总览：[docs/game/topology/README.md](README.md)

## 1. 交互状态流转图

实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。

```mermaid
flowchart TD
    n_sp___minigame_hilbert_settlement["sp://minigame/hilbert/settlement\n[stack_view]"]
    n_sp___minigame_hilbert_defeat["sp://minigame/hilbert/defeat\n[stack_view]"]
    n_sp___minigame_hilbert_exit_confirm["sp://minigame/hilbert/exit_confirm\n[stack_view]"]
    n_sp___minigame_hilbert_pause["sp://minigame/hilbert/pause\n[stack_view]"]
    n_sp___minigame_hilbert_tier_select["sp://minigame/hilbert/tier_select\n[stack_view]"]
    n_sp___minigame_hilbert_lobby["sp://minigame/hilbert/lobby\n[anchor]"]
    n_sp___world_idle(["sp://world/idle\n(来自 core)"])
    n_sp___minigame_hilbert_settlement -->|"Click 退出 (527,657)"| n_sp___world_idle
    n_sp___minigame_hilbert_defeat -->|"Click (470,658)"| n_sp___minigame_hilbert_settlement
    n_sp___minigame_hilbert_exit_confirm -->|"Click (753,511)"| n_sp___minigame_hilbert_settlement
    n_sp___minigame_hilbert_pause -->|"Click 保留进度 (118,598)"| n_sp___world_idle
    n_sp___minigame_hilbert_tier_select -->|"Click (1230,42)"| n_sp___minigame_hilbert_lobby
    n_sp___minigame_hilbert_lobby -->|"Click (1230,42)"| n_sp___world_idle
```

## 2. 节点契约表（1280×720）

| StateURI                             | Kind         | ChromeClass       | ParentURI                          | 主 ROI                | 识别关键词                                                                                              |
| :----------------------------------- | :----------- | :---------------- | :--------------------------------- | :-------------------- | :------------------------------------------------------------------------------------------------------ |
| `sp://minigame/hilbert/settlement`   | `stack_view` | `class_c_no_home` | `sp://world/idle`                  | `[420, 15, 440, 80]`  | ZH: 住宿中止 / 住宿完成 / 探索结算 / 探索完成 ; EN: Stay Aborted / Stay Complete / Exploration Complete |
| `sp://minigame/hilbert/defeat`       | `stack_view` | `class_c_no_home` | `sp://minigame/hilbert/settlement` | `[320, 610, 640, 90]` | ZH: 终止并结算 ; EN: End and Settle                                                                     |
| `sp://minigame/hilbert/exit_confirm` | `stack_view` | `class_c_no_home` | `sp://minigame/hilbert/settlement` | `[280, 175, 220, 60]` | ZH: 客房寻珍 ; EN: Room Treasure                                                                        |
| `sp://minigame/hilbert/pause`        | `stack_view` | `class_c_no_home` | `sp://world/idle`                  | `[40, 560, 200, 75]`  | ZH: 保留进度 ; EN: Save Progress                                                                        |
| `sp://minigame/hilbert/tier_select`  | `stack_view` | `class_c_no_home` | `sp://minigame/hilbert/lobby`      | `[980, 620, 240, 80]` | ZH: 登记入住 / 续订客房 ; EN: Check In / Renew Room                                                     |
| `sp://minigame/hilbert/lobby`        | `anchor`     | —                 | —                                  | `[20, 110, 180, 210]` | ZH: 会员特权 / 每周报酬 ; EN: Member Privileges / Weekly Rewards                                        |

## 3. 显式跳转边表

| From                                 | To                                 | Trigger | 参数                                            | Expected URIs                                                              | 栈/点位语义  |
| :----------------------------------- | :--------------------------------- | :------ | :---------------------------------------------- | :------------------------------------------------------------------------- | :----------- |
| `sp://minigame/hilbert/settlement`   | `sp://world/idle`                  | `click` | xy=[527, 657], OCR=退出/退房离店, settle=1800ms | `sp://boot/loading`, `sp://world/idle`, `sp://minigame/hilbert/lobby`      | reset->world |
| `sp://minigame/hilbert/defeat`       | `sp://minigame/hilbert/settlement` | `click` | xy=[470, 658], settle=1000ms                    | `sp://minigame/hilbert/settlement`, `sp://boot/loading`, `sp://world/idle` | —            |
| `sp://minigame/hilbert/exit_confirm` | `sp://minigame/hilbert/settlement` | `click` | xy=[753, 511], settle=1200ms                    | `sp://minigame/hilbert/settlement`, `sp://boot/loading`, `sp://world/idle` | —            |
| `sp://minigame/hilbert/pause`        | `sp://world/idle`                  | `click` | xy=[118, 598], OCR=保留进度, settle=1800ms      | `sp://boot/loading`, `sp://world/idle`, `sp://minigame/hilbert/lobby`      | reset->world |
| `sp://minigame/hilbert/tier_select`  | `sp://minigame/hilbert/lobby`      | `click` | xy=[1230, 42], settle=800ms                     | `sp://minigame/hilbert/lobby`, `sp://world/idle`                           | —            |
| `sp://minigame/hilbert/lobby`        | `sp://world/idle`                  | `click` | xy=[1230, 42], settle=1500ms                    | `sp://boot/loading`, `sp://world/idle`                                     | reset->world |
