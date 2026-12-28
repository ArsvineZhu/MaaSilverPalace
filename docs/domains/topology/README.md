# 《白银之城》模块化 UI 交互状态拓扑（Ariadne 真相源）

> 对应 `internal/ariadne/topology/*.json` 真相源的模块化交互拓扑参考文档。

全游戏界面拓扑不再堆叠在单张巨图内，而是按业务域拆分为 **7 个独立 JSON 模块**（共 `51` 个实机状态节点、`49` 条显式跳转边，外加由 `chrome_class` 自动合成的返回与一键主页边），编译期经 `//go:embed topology/*.json` 合并为 Ariadne 运行时图谱；本目录维护与源码分片同步的模块化 Mermaid 参考文档。

## 1. 模块索引（按分类器匹配优先级排序）

> 注意：文件前缀数字决定分类器在同优先级桶内的匹配顺序（例如 `20_hilbert.json` 必须早于 `30_combat.json`，保证旅馆暂停菜单「保留进度」优先于通用战斗暂停「退出战斗」命中）。

| 顺序 | 模块             | 源码分片                                           | 节点数 | 显式边数 | 范围说明                                                                     | 子拓扑图                               |
| :--: | :--------------- | :------------------------------------------------- | -----: | -------: | :--------------------------------------------------------------------------- | :------------------------------------- |
| `01` | `core`           | `internal/ariadne/topology/00_core.json`           |     16 |        8 | 核心外壳：启动、全局浮层、大世界、ESC 枢纽与世界地图                         | [core.md](core.md)                     |
| `02` | `dailies`        | `internal/ariadne/topology/10_dailies.json`        |     14 |       15 | 日常 2D 菜单域：邮件、待办、城中动向、行令、地产、城中大事、商港、发报与成就 | [dailies.md](dailies.md)               |
| `03` | `hilbert`        | `internal/ariadne/topology/20_hilbert.json`        |      6 |        6 | 希尔伯特旅馆子拓扑：楼层大厅、难度入住、暂停保留进度、确认结算与住宿中止离店 | [hilbert.md](hilbert.md)               |
| `04` | `combat`         | `internal/ariadne/topology/30_combat.json`         |      7 |        9 | 历练与实时战斗子拓扑：副本选单、阶数确认、战局、领奖弹窗、胜利结算与暂停退出 | [combat.md](combat.md)                 |
| `05` | `bounties`       | `internal/ariadne/topology/40_bounties.json`       |      3 |        1 | 悬赏缉录子拓扑：悬赏缉录、万事公契栏三海报墙与公契详情卡                     | [bounties.md](bounties.md)             |
| `06` | `coffeehouse`    | `internal/ariadne/topology/50_coffeehouse.json`    |      3 |        6 | 咖啡工坊子拓扑：万能事务传送、直走入馆、大厅、营业完成结算页与结束经营确认   | [coffeehouse.md](coffeehouse.md)       |
| `07` | `scarlet_gambit` | `internal/ariadne/topology/60_scarlet_gambit.json` |      2 |        4 | 红藤秘弈子拓扑：万能事务传送、牌桌入馆、角色大厅与关卡选择                   | [scarlet_gambit.md](scarlet_gambit.md) |

## 2. 跨模块枢纽总览

各业务子拓扑仅通过标准锚点（`sp://world/idle`、`sp://menu/root/p1`、`sp://menu/root/p2`、`sp://menu/todo`、`sp://menu/universal_affairs`）挂载，互不横向耦合。

```mermaid
flowchart LR
    Core["00_core\n启动 / 浮层 / 大世界 / ESC / 地图"]
    Dailies["10_dailies\n日常 2D 菜单 (14 节点)"]
    Hilbert["20_hilbert\n希尔伯特旅馆 (6 节点)"]
    Combat["30_combat\n历练与实时战斗 (7 节点)"]
    Bounties["40_bounties\n悬赏缉录与公契墙 (3 节点)"]
    Coffee["50_coffeehouse\n咖啡工坊 (3 节点)"]
    SG["60_scarlet_gambit\n红藤秘弈 (2 节点)"]
    Core -->|"ESC P1 / P2"| Dailies
    Core -->|"ESC P2 / 大世界公契栏"| Bounties
    Dailies -->|"待办 -> 历练"| Combat
    Dailies -->|"待办 -> 希尔伯特"| Hilbert
    Dailies -->|"万能事务 -> 快速移动"| Coffee
    Dailies -->|"万能事务 -> 快速移动"| SG
    Hilbert -.->|"保留进度 / 住宿中止退出"| Core
    Combat -.->|"退出历练 / 放弃奖励 / 暂停退出"| Core
    Bounties -.->|"公契墙关闭 / 缉录关闭"| Core
    Coffee -.->|"营业完成退出 / 结束经营确认"| Core
    SG -.->|"关卡选择返回 / 大厅关闭 X"| Core
```

## 3. 通用 Chrome 返回语义（路由器自动合成）

`internal/ariadne/router.go` 会为所有 `kind = stack_view` 节点按 `chrome_class` 自动合成标准返回边（若模块内已声明同名显式边则不重复生成）：

| ChromeClass          | 自动合成边规则                                  |
| :------------------- | :---------------------------------------------- |
| `class_a_full`       | A 类完整顶栏（ESC 回父页 + 主页直返大世界）     |
| `class_b_esc_trap`   | B 类 ESC 陷阱（关闭 X 回父页 + 主页直返大世界） |
| `class_c_no_home`    | C 类无主页键（右上 X 关闭回父页）               |
| `class_d_back_arrow` | D 类返回箭头（右上返回箭回父页）                |

## 4. 新增界面或扩展子拓扑步骤

1. 在 `internal/ariadne/topology/<xx>_<domain>.json` 中补充实机截图验证过的 `node`（含 1280×720 `roi` 与多语系 `keywords`）和 `edge`。
2. 在 `internal/ariadne/uri.go` 登记常量，并在 `internal/ariadne/ariadne_test.go` 补一条从新界面回到 `sp://world/idle` 的 Dijkstra 路由断言。
3. 同步更新本文档目录与对应子域 Mermaid 文档，并执行 `uv run python scripts/verify_repo.py --fast` 校验契约。
