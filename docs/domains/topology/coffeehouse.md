# Ariadne 子拓扑：coffeehouse

> 对应 `internal/ariadne/topology/50_coffeehouse.json` 真相源的拓扑参考文档。

**模块范围**：咖啡工坊子拓扑：万能事务传送、直走入馆、大厅、营业完成结算页与结束经营确认

- 本模块节点数：`3`
- 显式跳转边：`6` 条；路由器隐式合成返回边：`1` 条
- 返回总览：[docs/game/topology/README.md](README.md)

## 1. 交互状态流转图

实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。

```mermaid
flowchart TD
    n_sp___minigame_coffeehouse_settlement["sp://minigame/coffeehouse/settlement\n[stack_view]"]
    n_sp___minigame_coffeehouse_exit_confirm["sp://minigame/coffeehouse_exit_confirm\n[stack_view]"]
    n_sp___minigame_coffeehouse["sp://minigame/coffeehouse\n[anchor]"]
    n_sp___menu_universal_affairs(["sp://menu/universal_affairs\n(来自 dailies)"])
    n_sp___menu_map_pin_coffeehouse(["sp://menu/map_pin@coffeehouse\n(来自 core)"])
    n_sp___world_idle_coffeehouse(["sp://world/idle@coffeehouse\n(来自 core)"])
    n_sp___world_idle(["sp://world/idle\n(来自 core)"])
    n_sp___menu_universal_affairs -->|"Click 咖啡工坊 (121,400)"| n_sp___menu_map_pin_coffeehouse
    n_sp___menu_map_pin_coffeehouse -->|"快速移动 (coffeehouse)"| n_sp___world_idle_coffeehouse
    n_sp___world_idle_coffeehouse -->|"3C 趋近 (straight_walk) + F"| n_sp___minigame_coffeehouse
    n_sp___minigame_coffeehouse_settlement -->|"Click 跳过并退出 (470,658)"| n_sp___minigame_coffeehouse
    n_sp___minigame_coffeehouse -->|"Click (1230,42)"| n_sp___minigame_coffeehouse_exit_confirm
    n_sp___minigame_coffeehouse_exit_confirm -->|"Click (752,425)"| n_sp___world_idle
    n_sp___minigame_coffeehouse_exit_confirm -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___minigame_coffeehouse
```

## 2. 节点契约表（1280×720）

| StateURI                                 | Kind         | ChromeClass       | ParentURI                   | 主 ROI                 | 识别关键词                                                            |
| :--------------------------------------- | :----------- | :---------------- | :-------------------------- | :--------------------- | :-------------------------------------------------------------------- |
| `sp://minigame/coffeehouse/settlement`   | `stack_view` | `class_c_no_home` | `sp://minigame/coffeehouse` | `[360, 95, 560, 160]`  | ZH: 营业完成 ; EN: Business Complete                                  |
| `sp://minigame/coffeehouse_exit_confirm` | `stack_view` | `class_c_no_home` | `sp://minigame/coffeehouse` | `[500, 240, 280, 140]` | ZH: 结束经营 / 是否退出咖啡工坊 ; EN: End Business / Exit Coffeehouse |
| `sp://minigame/coffeehouse`              | `anchor`     | —                 | —                           | `[40, 15, 280, 70]`    | ZH: 咖啡工坊 ; EN: Coffeehouse / Cafe                                 |

## 3. 显式跳转边表

| From                                     | To                                       | Trigger       | 参数                                                          | Expected URIs                                               | 栈/点位语义                    |
| :--------------------------------------- | :--------------------------------------- | :------------ | :------------------------------------------------------------ | :---------------------------------------------------------- | :----------------------------- |
| `sp://menu/universal_affairs`            | `sp://menu/map_pin@coffeehouse`          | `click`       | xy=[121, 400], spot=coffeehouse, OCR=咖啡工坊, settle=1400ms  | `sp://menu/map_pin`                                         | push, spot=coffeehouse         |
| `sp://menu/map_pin@coffeehouse`          | `sp://world/idle@coffeehouse`            | `fast_travel` | xy=[1077, 658], spot=coffeehouse, OCR=快速移动, settle=1500ms | `sp://boot/loading`, `sp://world/idle`                      | reset->world, spot=coffeehouse |
| `sp://world/idle@coffeehouse`            | `sp://minigame/coffeehouse`              | `c3_approach` | skill=coffeehouse_entry, mode=straight_walk, settle=1800ms    | `sp://minigame/coffeehouse`                                 | —                              |
| `sp://minigame/coffeehouse/settlement`   | `sp://minigame/coffeehouse`              | `click`       | xy=[470, 658], OCR=跳过并退出/跳过, settle=1600ms             | `sp://minigame/coffeehouse`, `sp://world/idle`              | —                              |
| `sp://minigame/coffeehouse`              | `sp://minigame/coffeehouse_exit_confirm` | `click`       | xy=[1230, 42], settle=900ms                                   | `sp://minigame/coffeehouse_exit_confirm`, `sp://world/idle` | push                           |
| `sp://minigame/coffeehouse_exit_confirm` | `sp://world/idle`                        | `click`       | xy=[752, 425], settle=2500ms                                  | `sp://boot/loading`, `sp://world/idle`                      | reset->world                   |
