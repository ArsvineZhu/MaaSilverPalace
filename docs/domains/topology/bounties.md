# Ariadne 子拓扑：bounties

> 对应 `internal/ariadne/topology/40_bounties.json` 真相源的拓扑参考文档。

**模块范围**：悬赏缉录子拓扑：悬赏缉录、万事公契栏三海报墙与公契详情卡

- 本模块节点数：`3`
- 显式跳转边：`1` 条；路由器隐式合成返回边：`4` 条
- 返回总览：[docs/game/topology/README.md](README.md)

## 1. 交互状态流转图

实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。

```mermaid
flowchart TD
    n_sp___menu_bounties_poster_wall["sp://menu/bounties/poster_wall\n[stack_view]"]
    n_sp___menu_bounties["sp://menu/bounties\n[stack_view]"]
    n_sp___menu_bounties_card["sp://menu/bounties/card\n[stack_view]"]
    n_sp___menu_root_p2(["sp://menu/root/p2\n(来自 core)"])
    n_sp___world_idle(["sp://world/idle\n(来自 core)"])
    n_sp___menu_root_p2 -->|"Click (298,304)"| n_sp___menu_bounties
    n_sp___menu_bounties_poster_wall -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___world_idle
    n_sp___menu_bounties -.->|"合成: 右上 X (1230,42)"| n_sp___menu_root_p2
    n_sp___menu_bounties -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_bounties_card -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___menu_bounties
```

## 2. 节点契约表（1280×720）

| StateURI                         | Kind         | ChromeClass          | ParentURI            | 主 ROI                | 识别关键词                           |
| :------------------------------- | :----------- | :------------------- | :------------------- | :-------------------- | :----------------------------------- |
| `sp://menu/bounties/poster_wall` | `stack_view` | `class_c_no_home`    | `sp://world/idle`    | `[20, 15, 220, 60]`   | ZH: 万事公契栏 ; EN: Bounty Board    |
| `sp://menu/bounties`             | `stack_view` | `class_b_esc_trap`   | `sp://menu/root/p2`  | `[50, 15, 220, 60]`   | ZH: 悬赏缉录 ; EN: Bounty / Bounties |
| `sp://menu/bounties/card`        | `stack_view` | `class_d_back_arrow` | `sp://menu/bounties` | `[520, 250, 160, 45]` | ZH: 悬赏奖励 ; EN: Bounty Reward     |

## 3. 显式跳转边表

| From                | To                   | Trigger | 参数                         | Expected URIs        | 栈/点位语义 |
| :------------------ | :------------------- | :------ | :--------------------------- | :------------------- | :---------- |
| `sp://menu/root/p2` | `sp://menu/bounties` | `click` | xy=[298, 304], settle=1500ms | `sp://menu/bounties` | push        |
