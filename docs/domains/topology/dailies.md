# Ariadne 子拓扑：dailies

> 对应 `internal/ariadne/topology/10_dailies.json` 真相源的拓扑参考文档。

**模块范围**：日常 2D 菜单域：邮件、待办、城中动向、行令、地产、城中大事、商港、发报与成就

- 本模块节点数：`14`
- 显式跳转边：`15` 条；路由器隐式合成返回边：`26` 条
- 返回总览：[docs/game/topology/README.md](README.md)

## 1. 交互状态流转图

实线 `-->` 表示模块 JSON 中声明的显式跳转边；虚线 `-.->` 表示 `Ariadne` 根据 `chrome_class` 自动合成的返回/主页边；圆角矩形表示跨模块锚点。

```mermaid
flowchart TD
    n_sp___menu_mail["sp://menu/mail\n[stack_view]"]
    n_sp___menu_todo["sp://menu/todo\n[stack_view]"]
    n_sp___menu_city_trends["sp://menu/city_trends\n[stack_view]"]
    n_sp___menu_universal_affairs["sp://menu/universal_affairs\n[stack_view]"]
    n_sp___menu_detective_pass["sp://menu/detective_pass\n[stack_view]"]
    n_sp___menu_estate["sp://menu/estate\n[stack_view]"]
    n_sp___menu_events["sp://menu/events\n[stack_view]"]
    n_sp___menu_newspaper["sp://menu/newspaper\n[stack_view]"]
    n_sp___menu_accomplices["sp://menu/accomplices\n[stack_view]"]
    n_sp___menu_accomplice_gift["sp://menu/accomplice_gift\n[stack_view]"]
    n_sp___menu_exploration["sp://menu/exploration\n[stack_view]"]
    n_sp___menu_stage_plan["sp://menu/stage_plan\n[stack_view]"]
    n_sp___menu_achievements["sp://menu/achievements\n[stack_view]"]
    n_sp___menu_trade_port["sp://menu/trade_port\n[stack_view]"]
    n_sp___menu_root_p1(["sp://menu/root/p1\n(来自 core)"])
    n_sp___menu_root_p2(["sp://menu/root/p2\n(来自 core)"])
    n_sp___map_world(["sp://map/world\n(来自 core)"])
    n_sp___world_idle(["sp://world/idle\n(来自 core)"])
    n_sp___menu_root_p1 -->|"Click (944,216)"| n_sp___menu_mail
    n_sp___menu_root_p1 -->|"Click (371,304)"| n_sp___menu_todo
    n_sp___menu_root_p1 -->|"Click (260,384)"| n_sp___menu_city_trends
    n_sp___menu_root_p1 -->|"Click (976,304)"| n_sp___menu_detective_pass
    n_sp___menu_root_p1 -->|"Click (904,384)"| n_sp___menu_estate
    n_sp___menu_root_p1 -->|"Click (260,304)"| n_sp___menu_events
    n_sp___menu_root_p1 -->|"Click (519,384)"| n_sp___menu_stage_plan
    n_sp___menu_root_p1 -->|"Click (755,384)"| n_sp___menu_accomplices
    n_sp___menu_root_p1 -->|"Click (976,384)"| n_sp___menu_trade_port
    n_sp___menu_root_p2 -->|"Click (445,304)"| n_sp___menu_exploration
    n_sp___menu_root_p2 -->|"Click (225,384)"| n_sp___menu_newspaper
    n_sp___menu_root_p2 -->|"Click (976,304)"| n_sp___menu_achievements
    n_sp___map_world -->|"Click (100,45)"| n_sp___menu_exploration
    n_sp___menu_city_trends -->|"Click (639,267)"| n_sp___menu_universal_affairs
    n_sp___menu_city_trends -->|"Click (935,390)"| n_sp___menu_trade_port
    n_sp___menu_mail -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_mail -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_todo -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_todo -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_city_trends -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_city_trends -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_universal_affairs -.->|"合成: ESC 弹栈"| n_sp___menu_city_trends
    n_sp___menu_universal_affairs -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_detective_pass -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_detective_pass -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_estate -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_estate -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_events -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_events -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_newspaper -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___menu_root_p2
    n_sp___menu_accomplices -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_accomplices -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_accomplice_gift -.->|"合成: ESC 弹栈"| n_sp___world_idle
    n_sp___menu_accomplice_gift -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_exploration -.->|"合成: 右上关闭/返回 (1230,42)"| n_sp___menu_root_p2
    n_sp___menu_stage_plan -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_stage_plan -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_achievements -.->|"合成: ESC 弹栈"| n_sp___menu_root_p2
    n_sp___menu_achievements -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
    n_sp___menu_trade_port -.->|"合成: ESC 弹栈"| n_sp___menu_root_p1
    n_sp___menu_trade_port -.->|"合成: 主页 (1179,42)"| n_sp___world_idle
```

## 2. 节点契约表（1280×720）

| StateURI                      | Kind         | ChromeClass       | ParentURI               | 主 ROI              | 识别关键词                                                                         |
| :---------------------------- | :----------- | :---------------- | :---------------------- | :------------------ | :--------------------------------------------------------------------------------- |
| `sp://menu/mail`              | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[50, 15, 180, 60]` | ZH: 邮件 ; EN: Mail                                                                |
| `sp://menu/todo`              | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[50, 15, 240, 60]` | ZH: 待办事项 / 城中漫游 / 希尔伯特 ; EN: To-Do / Todo / City Roam / Roam / Hilbert |
| `sp://menu/city_trends`       | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[50, 15, 240, 60]` | ZH: 城中动向 ; EN: City Trends                                                     |
| `sp://menu/universal_affairs` | `stack_view` | `class_a_full`    | `sp://menu/city_trends` | `[50, 15, 240, 60]` | ZH: 万能事务 ; EN: Universal Affairs                                               |
| `sp://menu/detective_pass`    | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[50, 15, 240, 60]` | ZH: 侦探行令 / 行录 / 纪事 ; EN: Detective Pass / Chronicles                       |
| `sp://menu/estate`            | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[45, 18, 160, 55]` | ZH: 城市地产 ; EN: City Estate / Estate                                            |
| `sp://menu/events`            | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[40, 15, 160, 55]` | ZH: 城中大事 ; EN: City Events / Events                                            |
| `sp://menu/newspaper`         | `stack_view` | `class_c_no_home` | `sp://menu/root/p2`     | `[40, 15, 140, 50]` | ZH: 发报 ; EN: Newspaper / Telegraph                                               |
| `sp://menu/accomplices`       | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[40, 15, 160, 60]` | ZH: 侧写 / 同谋 ; EN: Accomplices / Profile                                        |
| `sp://menu/accomplice_gift`   | `stack_view` | `class_a_full`    | `sp://world/idle`       | `[40, 15, 160, 52]` | ZH: 赠送礼物 ; EN: Give Gift                                                       |
| `sp://menu/exploration`       | `stack_view` | `class_c_no_home` | `sp://menu/root/p2`     | `[40, 15, 160, 52]` | ZH: 城区探索 ; EN: District Exploration / Exploration Progress                     |
| `sp://menu/stage_plan`        | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[40, 15, 160, 52]` | ZH: 阶段计划 ; EN: Stage Plan                                                      |
| `sp://menu/achievements`      | `stack_view` | `class_a_full`    | `sp://menu/root/p2`     | `[40, 15, 160, 52]` | ZH: 成就 ; EN: Achievements                                                        |
| `sp://menu/trade_port`        | `stack_view` | `class_a_full`    | `sp://menu/root/p1`     | `[40, 15, 220, 58]` | ZH: 银河商港 / 内幕交换 ; EN: Trade Port / Insider Exchange                        |

## 3. 显式跳转边表

| From                    | To                            | Trigger | 参数                         | Expected URIs                              | 栈/点位语义 |
| :---------------------- | :---------------------------- | :------ | :--------------------------- | :----------------------------------------- | :---------- |
| `sp://menu/root/p1`     | `sp://menu/mail`              | `click` | xy=[944, 216]                | `sp://menu/mail`                           | push        |
| `sp://menu/root/p1`     | `sp://menu/todo`              | `click` | xy=[371, 304]                | `sp://combat/trial_menu`, `sp://menu/todo` | push        |
| `sp://menu/root/p1`     | `sp://menu/city_trends`       | `click` | xy=[260, 384], settle=1500ms | `sp://menu/city_trends`                    | push        |
| `sp://menu/root/p1`     | `sp://menu/detective_pass`    | `click` | xy=[976, 304]                | `sp://menu/detective_pass`                 | push        |
| `sp://menu/root/p1`     | `sp://menu/estate`            | `click` | xy=[904, 384], settle=1500ms | `sp://menu/estate`                         | push        |
| `sp://menu/root/p1`     | `sp://menu/events`            | `click` | xy=[260, 304]                | `sp://menu/events`                         | push        |
| `sp://menu/root/p1`     | `sp://menu/stage_plan`        | `click` | xy=[519, 384], settle=1500ms | `sp://menu/stage_plan`                     | push        |
| `sp://menu/root/p1`     | `sp://menu/accomplices`       | `click` | xy=[755, 384], settle=1500ms | `sp://menu/accomplices`                    | push        |
| `sp://menu/root/p1`     | `sp://menu/trade_port`        | `click` | xy=[976, 384], settle=1800ms | `sp://menu/trade_port`                     | push        |
| `sp://menu/root/p2`     | `sp://menu/exploration`       | `click` | xy=[445, 304], settle=1500ms | `sp://menu/exploration`                    | push        |
| `sp://menu/root/p2`     | `sp://menu/newspaper`         | `click` | xy=[225, 384], settle=1800ms | `sp://menu/newspaper`                      | push        |
| `sp://menu/root/p2`     | `sp://menu/achievements`      | `click` | xy=[976, 304], settle=1800ms | `sp://menu/achievements`                   | push        |
| `sp://map/world`        | `sp://menu/exploration`       | `click` | xy=[100, 45], settle=1400ms  | `sp://menu/exploration`                    | push        |
| `sp://menu/city_trends` | `sp://menu/universal_affairs` | `click` | xy=[639, 267], settle=1500ms | `sp://menu/universal_affairs`              | push        |
| `sp://menu/city_trends` | `sp://menu/trade_port`        | `click` | xy=[935, 390], settle=1500ms | `sp://menu/trade_port`                     | push        |
