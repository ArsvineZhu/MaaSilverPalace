# Ariadne 子拓扑：scarlet_gambit

> 对应 `internal/ariadne/topology/60_scarlet_gambit.json` 真相源的拓扑参考文档。

**模块范围**：红藤秘弈子拓扑：万能事务传送、牌桌入馆、角色大厅与关卡选择

- 本模块节点数：`2`
- 显式跳转边：`4` 条；路由器隐式合成返回边：`1` 条
- 返回总览：[docs/game/topology/README.md](README.md)

## 1. 交互状态流转图

实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。

```mermaid
flowchart TD
    n_sp___minigame_scarlet_gambit_level_select["sp://minigame/scarlet_gambit/level_select\n[stack_view]"]
    n_sp___minigame_scarlet_gambit["sp://minigame/scarlet_gambit\n[anchor]"]
    n_sp___menu_universal_affairs(["sp://menu/universal_affairs\n(来自 dailies)"])
    n_sp___menu_map_pin_scarlet_gambit(["sp://menu/map_pin@scarlet_gambit\n(来自 core)"])
    n_sp___world_idle_scarlet_gambit(["sp://world/idle@scarlet_gambit\n(来自 core)"])
    n_sp___world_idle(["sp://world/idle\n(来自 core)"])
    n_sp___menu_universal_affairs -->|"Click 红藤秘弈 (525,400)"| n_sp___menu_map_pin_scarlet_gambit
    n_sp___menu_map_pin_scarlet_gambit -->|"快速移动 (scarlet_gambit)"| n_sp___world_idle_scarlet_gambit
    n_sp___world_idle_scarlet_gambit -->|"3C 趋近 (straight_walk) + F"| n_sp___minigame_scarlet_gambit
    n_sp___minigame_scarlet_gambit -->|"Click (1230,42)"| n_sp___world_idle
    n_sp___minigame_scarlet_gambit_level_select -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___minigame_scarlet_gambit
```

## 2. 节点契约表（1280×720）

| StateURI                                    | Kind         | ChromeClass          | ParentURI                      | 主 ROI              | 识别关键词                                     |
| :------------------------------------------ | :----------- | :------------------- | :----------------------------- | :------------------ | :--------------------------------------------- |
| `sp://minigame/scarlet_gambit/level_select` | `stack_view` | `class_d_back_arrow` | `sp://minigame/scarlet_gambit` | `[40, 15, 280, 70]` | ZH: 关卡选择 ; EN: Stage Select / Level Select |
| `sp://minigame/scarlet_gambit`              | `anchor`     | —                    | —                              | `[40, 15, 280, 70]` | ZH: 红藤秘弈 ; EN: Scarlet Gambit              |

## 3. 显式跳转边表

| From                               | To                                 | Trigger       | 参数                                                             | Expected URIs                          | 栈/点位语义                       |
| :--------------------------------- | :--------------------------------- | :------------ | :--------------------------------------------------------------- | :------------------------------------- | :-------------------------------- |
| `sp://menu/universal_affairs`      | `sp://menu/map_pin@scarlet_gambit` | `click`       | xy=[525, 400], spot=scarlet_gambit, OCR=红藤秘弈, settle=1400ms  | `sp://menu/map_pin`                    | push, spot=scarlet_gambit         |
| `sp://menu/map_pin@scarlet_gambit` | `sp://world/idle@scarlet_gambit`   | `fast_travel` | xy=[1077, 658], spot=scarlet_gambit, OCR=快速移动, settle=1000ms | `sp://boot/loading`, `sp://world/idle` | reset->world, spot=scarlet_gambit |
| `sp://world/idle@scarlet_gambit`   | `sp://minigame/scarlet_gambit`     | `c3_approach` | skill=scarlet_gambit_entry, mode=straight_walk, settle=1200ms    | `sp://minigame/scarlet_gambit`         | —                                 |
| `sp://minigame/scarlet_gambit`     | `sp://world/idle`                  | `click`       | xy=[1230, 42]                                                    | `sp://boot/loading`, `sp://world/idle` | reset->world                      |
