# Ariadne 子拓扑：combat

> 对应 `internal/ariadne/topology/30_combat.json` 真相源的拓扑参考文档。

**模块范围**：历练与实时战斗子拓扑：副本选单、阶数确认、战局、领奖弹窗、胜利结算与暂停退出

- 本模块节点数：`7`
- 显式跳转边：`9` 条；路由器隐式合成返回边：`5` 条
- 返回总览：[docs/game/topology/README.md](README.md)

## 1. 交互状态流转图

实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。

```mermaid
flowchart TD
    n_sp___combat_trial_menu["sp://combat/trial_menu\n[stack_view]"]
    n_sp___combat_tier_select["sp://combat/tier_select\n[stack_view]"]
    n_sp___combat_victory["sp://combat/victory\n[stack_view]"]
    n_sp___combat_claim_modal["sp://combat/claim_modal\n[stack_view]"]
    n_sp___combat_pause["sp://combat/pause\n[stack_view]"]
    n_sp___combat_exit_confirm["sp://combat/exit_confirm\n[stack_view]"]
    n_sp___combat_arena["sp://combat/arena\n[anchor]"]
    n_sp___menu_todo(["sp://menu/todo\n(来自 dailies)"])
    n_sp___world_idle_trial_fund_raising(["sp://world/idle@trial.fund_raising\n(来自 core)"])
    n_sp___world_idle(["sp://world/idle\n(来自 core)"])
    n_sp___menu_root_p1(["sp://menu/root/p1\n(来自 core)"])
    n_sp___menu_todo -->|"Click (425,156)"| n_sp___combat_trial_menu
    n_sp___combat_trial_menu -->|"Click (250,157)"| n_sp___menu_todo
    n_sp___combat_trial_menu -->|"快速移动 (trial.fund_raising)"| n_sp___world_idle_trial_fund_raising
    n_sp___world_idle_trial_fund_raising -->|"3C 趋近 (straight_walk) + F"| n_sp___combat_arena
    n_sp___combat_victory -->|"Click (470,658)"| n_sp___world_idle
    n_sp___combat_claim_modal -->|"Click (530,510)"| n_sp___world_idle
    n_sp___combat_arena -->|"Key ESC"| n_sp___combat_pause
    n_sp___combat_pause -->|"Click (115,655)"| n_sp___combat_exit_confirm
    n_sp___combat_exit_confirm -->|"Click (750,435)"| n_sp___world_idle
    n_sp___combat_trial_menu -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___combat_trial_menu -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___combat_tier_select -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___world_idle
    n_sp___combat_pause -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___combat_arena
    n_sp___combat_exit_confirm -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___combat_pause
```

## 2. 节点契约表（1280×720）

| StateURI                   | Kind         | ChromeClass       | ParentURI           | 主 ROI                 | 识别关键词                                                  |
| :------------------------- | :----------- | :---------------- | :------------------ | :--------------------- | :---------------------------------------------------------- |
| `sp://combat/trial_menu`   | `stack_view` | `class_a_full`    | `sp://menu/root/p1` | `[50, 15, 220, 60]`    | ZH: 历练 / 作战范式 ; EN: Trials / Combat Paradigm          |
| `sp://combat/tier_select`  | `stack_view` | `class_c_no_home` | `sp://world/idle`   | `[1020, 635, 180, 42]` | ZH: 进入历练 ; EN: Enter Trial                              |
| `sp://combat/victory`      | `stack_view` | `class_c_no_home` | `sp://world/idle`   | `[360, 635, 220, 48]`  | ZH: 退出历练 ; EN: Exit Trial / Leave Trial                 |
| `sp://combat/claim_modal`  | `stack_view` | `class_c_no_home` | `sp://world/idle`   | `[430, 480, 200, 60]`  | ZH: 放弃奖励 ; EN: Abandon Rewards / Give Up                |
| `sp://combat/pause`        | `stack_view` | `class_c_no_home` | `sp://combat/arena` | `[40, 580, 260, 120]`  | ZH: 退出战斗 / 继续 ; EN: Exit Battle / Resume              |
| `sp://combat/exit_confirm` | `stack_view` | `class_c_no_home` | `sp://combat/pause` | `[430, 250, 420, 140]` | ZH: 是否退出当前战斗 / 战斗暂停中 ; EN: Exit Current Battle |
| `sp://combat/arena`        | `anchor`     | —                 | —                   | `[20, 155, 220, 50]`   | ZH: 击败所有敌人 / 击败 ; EN: Defeat                        |

## 3. 显式跳转边表

| From                                 | To                                   | Trigger       | 参数                                                              | Expected URIs                            | 栈/点位语义                           |
| :----------------------------------- | :----------------------------------- | :------------ | :---------------------------------------------------------------- | :--------------------------------------- | :------------------------------------ |
| `sp://menu/todo`                     | `sp://combat/trial_menu`             | `click`       | xy=[425, 156]                                                     | `sp://combat/trial_menu`                 | —                                     |
| `sp://combat/trial_menu`             | `sp://menu/todo`                     | `click`       | xy=[250, 157]                                                     | `sp://menu/todo`                         | —                                     |
| `sp://combat/trial_menu`             | `sp://world/idle@trial.fund_raising` | `fast_travel` | xy=[1077, 658], spot=trial.fund_raising, settle=1500ms            | `sp://boot/loading`, `sp://world/idle`   | reset->world, spot=trial.fund_raising |
| `sp://world/idle@trial.fund_raising` | `sp://combat/arena`                  | `c3_approach` | skill=trial_fund_raising_entry, mode=straight_walk, settle=2500ms | `sp://combat/arena`                      | —                                     |
| `sp://combat/victory`                | `sp://world/idle`                    | `click`       | xy=[470, 658], settle=1500ms                                      | `sp://boot/loading`, `sp://world/idle`   | reset->world                          |
| `sp://combat/claim_modal`            | `sp://world/idle`                    | `click`       | xy=[530, 510], settle=1000ms                                      | `sp://combat/victory`, `sp://world/idle` | —                                     |
| `sp://combat/arena`                  | `sp://combat/pause`                  | `key`         | key=ESC, settle=800ms                                             | `sp://combat/pause`                      | push                                  |
| `sp://combat/pause`                  | `sp://combat/exit_confirm`           | `click`       | xy=[115, 655], settle=800ms                                       | `sp://combat/exit_confirm`               | push                                  |
| `sp://combat/exit_confirm`           | `sp://world/idle`                    | `click`       | xy=[750, 435], settle=2500ms                                      | `sp://boot/loading`, `sp://world/idle`   | reset->world                          |
