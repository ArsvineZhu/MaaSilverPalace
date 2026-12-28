# 《白银之城》全局导航状态机与界面拓扑

本文档属于 MaaSilverPalace (MaaSP) **Layer 1（游戏外壳与全局导航）**，基于 `SilverPalace` 简体中文客户端（实测版本号 `1.0.0.36`，`1280×720` 归一化坐标空间，`FramePool` + `SendMessageWithCursorPos` + `ppocr_v6/small`）的实机只读探索建立，为所有 Layer 2 领域模块提供统一的层级状态机模型、标准复位锚定点、预期后置状态契约与跨界回退规则。

顶层分层架构与依赖约束见 [topology.md](../architecture/topology.md)；日常流清查与导入 Pipeline 审计见 [docs/domains/dailies/README.md](dailies/README.md)。

> **模块化交互状态拓扑（单一真相源）**：全游戏运行态 Ariadne 节点、ROI、显式边与自动合成返回边已模块化拆分至 `internal/ariadne/topology/*.json`，逐域 Mermaid 状态图与契约表见 **[docs/domains/topology/README.md](topology/README.md)**（含 [core](topology/core.md)、[dailies](topology/dailies.md)、[hilbert](topology/hilbert.md)、[combat](topology/combat.md)、[bounties](topology/bounties.md)、[coffeehouse](topology/coffeehouse.md)、[scarlet_gambit](topology/scarlet_gambit.md)）。本文保留实机坐标与热键规律备查。

---

## 1. 目录树式层级状态机（Hierarchical State Machine）

全游戏界面按**目录树（HSM）**组织，而非扁平状态机。每个业务域仅挂载并展开自身作用域内的子树（类似 `cd` 进入子目录），退出时沿目录树回退至标准复位锚定点，避免全局状态爆炸与跨模块耦合。

```text
/
├── boot/                              # 客户端启动与登录域（pretask + StartGame_Start）
│   ├── launcher                       # 官方启动器（Qt*QWindow*, 标题「白银之城」）
│   ├── login                          # 标题页（CLICK TO START / 版本号 / 退出）
│   ├── loading                        # 连接中 / 着色器编译 / 重归白银城场景加载（最长约 27s）
│   └── monthly_card                   # [JumpBack] 每日首次登录「新月的特许」小月卡领取弹窗
│
├── world/                             # 大世界主域（3D 锁定光标模式，按 Alt 释放光标）
│   ├── idle                           # ★ 标准顶级复位锚定点（Main World HUD，锚点：功能轮盘）
│   ├── loading                        # 场景切换 / 传送加载页（右下角百分比圈 + 区域简介）
│   ├── camera_calibrated              # 3D 移动前镜头标定态（基于小地图正北罗盘与视锥角闭环校准）
│   └── moving                         # 3D 移动 / 疾跑 / 骑乘 / [F] 交互执行态
│
├── menu/                              # 2D 菜单树（通过 ESC 或大世界快捷键进入）
│   ├── root/                          # ★ 标准 ESC 枢纽复位锚定点（锚点：脱离卡死）
│   │   ├── page1                      # 主菜单第 1 页（17 个瓷砖 + 顶部 5 个工具图标）
│   │   └── page2                      # 主菜单第 2 页（11 个瓷砖 + 左侧翻页箭头 <）
│   ├── mail                           # 邮件（领取全部 / 删除已读）
│   ├── events                         # 城中大事（十四日推演 / 开幕签到等 8 个活动页签）
│   ├── city_trends/                   # 城中动向（空闲行程 300 上限总枢纽）
│   │   ├── universal_affairs          # 万能事务（4 大休闲/小游戏入口横幅）
│   │   └── insider_trade              # 银河商港 · 内幕交换（银币兑换商店）
│   ├── todo/                          # 待办事项（F2 直达，5 个顶部页签）
│   │   ├── roam                       # 城中漫游（日常活跃任务与 20/40/60/80/100 档位）
│   │   ├── trials                     # 历练（精力 240 上限；6 个副本子分类）
│   │   ├── hilbert_hotel              # 希尔伯特旅馆
│   │   ├── hypothetical_lab           # 假想实验
│   │   └── combat_paradigm            # 作战范式
│   ├── pass/                          # 侦探行令（通行证）
│   │   ├── rewards                    # 行录（免费/付费档位）
│   │   └── chronicles                 # 纪事（当日 / 本周 / 本期）
│   ├── estate/                        # 城市地产
│   │   ├── overview                   # 地产总览（当前可领取收益 / 里程碑 / 区域切换）
│   │   └── assist                     # 协助总览（协助派遣 / 流动沙龙）
│   ├── map                            # 世界地图（M 键直达；区域探索度 / 传送锚点 / 快速移动）
│   ├── map_pin                        # 活动地点定位浮层（来自万能事务 -> 右下角「快速移动」）
│   ├── stage_plan                     # 阶段计划（账号阶段目标）
│   ├── commissions                    # 委托（J 键直达；任务追踪）
│   ├── shop                           # 商城（F5 直达；新月的特许 / 礼包 / 兑换，零消费禁区）
│   ├── gacha                          # 破幕（F3 直达；抽卡，零消费禁区）
│   ├── bag                            # 背包（B 键直达）
│   ├── characters                     # 角色（C 键直达）
│   ├── tutorials                      # 教程百科（H 键直达）
│   └── settings                       # 设置（图像 / 声音 / 控制 / 键鼠 / 控制器 / 语言 / 账户）
│
└── minigames/                         # 挂载的独立小游戏与肉鸽子树
    ├── scarlet-gambit/                # 红藤秘弈（挂载 18 状态子机，锚点：/minigames/scarlet-gambit/lobby，子拓扑见 topology/scarlet_gambit.md）
    │   └── lobby                      # 角色大厅（01–06，详见 scarlet-gambit/rules.md）
    ├── coffeehouse/                   # 咖啡工坊（经由 /menu/city_trends/universal_affairs 传送直走入馆，子拓扑见 topology/coffeehouse.md）
    └── hilbert/                       # 希尔伯特旅馆（待办传送落地原地按 F 入馆，子拓扑见 topology/hilbert.md）
```

### 全局状态流转图

```mermaid
flowchart TD
    BootLogin["/boot/login\n(CLICK TO START)"] -->|"Click (639,507)"| BootLoad["/boot/loading\n(连接中 / 重归白银城 %)"]
    BootLoad -->|"完成加载 (~27s)"| WorldIdle["/world/idle ★\n(主世界锚点: 功能轮盘)"]
    BootLoad -.->|"[JumpBack] 首登弹窗"| MonthlyCard["/boot/monthly_card\n(新月的特许 点击领取)"]
    MonthlyCard -->|"点击领取 + 关闭"| WorldIdle

    WorldIdle -->|"ESC"| MenuP1["/menu/root/page1 ★\n(ESC 枢纽: 城中大事 + 脱离卡死)"]
    MenuP1 -->|"ESC"| WorldIdle
    MenuP1 -->|"Click > (1120,340)"| MenuP2["/menu/root/page2\n(合成 / 侦探联盟等)"]
    MenuP2 -->|"Click < (160,344)"| MenuP1

    MenuP1 -->|"邮件/大事/待办/行令/地产/设置"| MenuChildren["/menu/{mail,events,todo,pass,estate,...}"]
    MenuChildren -->|"ESC (弹栈 1 层)"| MenuP1
    MenuChildren -->|"Click 主页图标 (1179,42)"| WorldIdle

    WorldIdle -->|"直达热键 F1/F2/F3/F5/M/J/H/B/C"| HotkeyChild["/menu/{events,todo,gacha,shop,map,...}"]
    HotkeyChild -->|"ESC (直返大世界)"| WorldIdle

    MenuP1 -->|"Click 城中动向 (300,399)"| CityTrends["/menu/city_trends\n(空闲行程枢纽)"]
    CityTrends -->|"Click 万能事务 (639,267)"| Affairs["/menu/city_trends/universal_affairs\n(咖啡/骑术/红藤/高危)"]
    Affairs -->|"Click 红藤秘弈 (525,400)"| MapPin["/menu/map_pin\n(相关活动地点)"]
    Affairs -->|"Click 咖啡工坊 (121,400)"| MapPin
    MapPin -->|"Click 快速移动 (1077,658)"| WorldLoad["/world/loading"]
    WorldLoad --> WorldIdle

    WorldIdle -->|"镜头校准 (规划)"| CamCal["/world/camera_calibrated"]
    CamCal -->|"WASD / 靠近交互"| WorldIdle

    WorldIdle -->|"牌桌旁按 F (vk=70)"| SGLobby["/minigames/scarlet-gambit/lobby ★"]
    SGLobby -->|"Click X (1230,42) 无二次确认"| WorldLoad
```

---

## 2. 标准复位锚定点（Canonical Reset Anchors）

所有任务、日常串联与异常恢复必须围绕以下 3 类锚定点设计，禁止在不同业务域之间直接交叉跳转。

| 锚定点路径                                             | 角色定位         | 唯一识别锚点（1280×720）                                                                 | 实测得分 | 复位方式                                                                                                                |
| :----------------------------------------------------- | :--------------- | :--------------------------------------------------------------------------------------- | :------: | :---------------------------------------------------------------------------------------------------------------------- |
| **`/world/idle`**                                      | 顶级通用复位锚点 | OCR `功能轮盘` @ `[1120, 665, 155, 45]`（实测 `[1161, 683, 49, 15]`，室内外 HUD 均常驻） |  `1.00`  | 从任意 `/menu/**` 深度点击右上角**通用主页图标 `(1179, 42)`** 一键直达；或逐级按 `ESC` 并在识别到 `功能轮盘` 时立即停止 |
| **`/menu/root/page1`**                                 | 菜单日常串联枢纽 | OCR `脱离卡死` @ `[980, 420, 130, 50]` **且** `城中大事` @ `[240, 295, 110, 45]`         |  `1.00`  | 从 `/world/idle` 按 `ESC`；从 `/menu/root/page2` 点击 `< (160, 344)`；从菜单启动的 1 级子页按 `ESC` 自动回落至此        |
| **子树根锚点**（如 `/minigames/scarlet-gambit/lobby`） | 域内局部复位锚点 | 小游戏自身大厅锚点（如 `红藤秘弈` + `挑战`）                                             |  `1.00`  | 优先在域内完成局部恢复；不可恢复时退出至 `/world/idle`                                                                  |

### 实机验证关键规律：通用顶栏与父栈语义

1. **全菜单锁死的右上角双图标（跨 8 个界面测量误差 `<= 1px`）**：
   - **主页图标（直返 `/world/idle`）**：中心 **`(1179, 42)`**（实测在 3 层嵌套 `/menu/city_trends/universal_affairs` 点击一次直接跳过 3 级菜单返回 `/world/idle`，`in_world=True, in_esc=False`）。
   - **关闭/返回图标**：中心 **`(1230, 40)`**（1 级子页为四角星 `X`，2 级子页如 `协助总览` 为弯曲返回箭头，功能等同 `ESC` 弹栈 1 层；红藤秘弈大厅 `X` 也在 `(1230, 42)`）。
2. **`ESC` 返回目标取决于进入路径（父栈语义）**：
   - 经由 `/menu/root` 点击进入的子页（如 `邮件`、`城中大事`、`待办事项`、`侦探行令`、`地产`、`阶段计划`、`委托`、`商城`、`地图`、`设置`），按 `ESC` **返回 `/menu/root/page1`**（适合多个菜单日常连续串联，无需反复进出大世界）。
   - 经由 `/world/idle` 快捷键直达的子页（`F1`/`F2`/`F3`/`F5`/`M`/`J`/`H`/`B`/`C`），按 `ESC` **直接返回 `/world/idle`**（不会打开 ESC 菜单）。
3. **禁止盲发多次 `ESC`**：若已到达 `/world/idle` 还多按一次 `ESC`，会反向打开 `/menu/root/page1`。因此复位循环每次按键后必须重新判定 `/world/idle`。

---

## 3. 预期后置状态转移契约表

每条操作边均声明 `(起点路径, 触发动作) -> 预期后置状态[] | [JumpBack] 中断[] | 失败回退锚点`，禁止“盲点不管”。以下转移均已通过 `SendMessageWithCursorPos` 实机验证。

| 起点路径                               | 触发动作                                                                                                      |      实测耗时      | 预期后置状态 `expected_post_states[]`                                                              | 作用域 `[JumpBack]` 中断                                                     | 失败回退锚点                          |
| :------------------------------------- | :------------------------------------------------------------------------------------------------------------ | :----------------: | :------------------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------- | :------------------------------------ |
| `/boot/login`                          | Click `(639, 507)` (`CLICK TO START`)                                                                         |     `2.0–3.5s`     | `["/boot/loading", "/boot/monthly_card", "/world/idle"]`                                           | `Wait_LoadingExit`, `StartGame_ClickMonthlyCard`, `StartGame_DismissOverlay` | 重试点击 `(639, 507)`                 |
| `/boot/loading`                        | 等待（`连接中` -> `重归白银城 60%..96%`）                                                                     | **`~27s`（冷启）** | `["/world/idle", "/boot/monthly_card"]`                                                            | `StartGame_ClickMonthlyCard`, `StartGame_DismissOverlay`                     | 延长等待超时（需 `>= 45s`）           |
| `/world/idle`                          | `Key ESC (vk=27)`                                                                                             |      `~1.0s`       | `["/menu/root/page1", "/menu/root/page2"]`                                                         | `Popup_Dismiss`                                                              | `/world/idle`                         |
| `/world/idle`                          | `Key F1 (vk=112)`                                                                                             |      `~1.2s`       | `["/menu/events"]`                                                                                 | `Popup_Dismiss`                                                              | `/world/idle`                         |
| `/world/idle`                          | `Key F2 (vk=113)`                                                                                             |      `~1.2s`       | `["/menu/todo/trials", "/menu/todo/roam"]`                                                         | `Popup_Dismiss`                                                              | `/world/idle`                         |
| `/world/idle`                          | `Key M (vk=77)`                                                                                               |      `~1.2s`       | `["/menu/map"]`                                                                                    | —                                                                            | `/world/idle`                         |
| `/world/idle`                          | `Key J (vk=74)`                                                                                               |      `~1.2s`       | `["/menu/commissions"]`                                                                            | —                                                                            | `/world/idle`                         |
| `/world/idle`                          | `Key H (vk=72)`                                                                                               |      `~1.2s`       | `["/menu/tutorials"]`                                                                              | —                                                                            | `/world/idle`                         |
| `/world/idle`                          | `Key B/C/F3/F5`                                                                                               |    `~1.2–1.5s`     | 对应 `/menu/{bag,characters,gacha,shop}`                                                           | —                                                                            | `/world/idle`                         |
| `/world/idle`（牌桌旁 `[F] 红藤秘弈`） | `Key F (vk=70)`                                                                                               |      `~3.9s`       | `["/minigames/scarlet-gambit/lobby"]`                                                              | `/world/loading`                                                             | `/world/idle`                         |
| `/menu/root/page1`                     | `Key ESC (vk=27)`                                                                                             |      `~1.0s`       | `["/world/idle"]`                                                                                  | —                                                                            | `/world/idle`                         |
| `/menu/root/page1`                     | Click `> (1120, 340)`                                                                                         |      `~0.8s`       | `["/menu/root/page2"]`                                                                             | —                                                                            | `/menu/root/page1`                    |
| `/menu/root/page2`                     | Click `< (160, 344)`                                                                                          |      `~0.8s`       | `["/menu/root/page1"]`                                                                             | —                                                                            | `/menu/root/page1`                    |
| `/menu/root/page1`                     | Click 邮件信封 `(944, 216)`                                                                                   |      `~1.4s`       | `["/menu/mail"]`                                                                                   | —                                                                            | `/menu/root/page1`                    |
| `/menu/root/page1`                     | Click `城中大事 (298, 319)`                                                                                   |      `~1.6s`       | `["/menu/events"]`                                                                                 | —                                                                            | `/menu/root/page1`                    |
| `/menu/root/page1`                     | Click `城中动向 (300, 399)`                                                                                   |      `~2.2s`       | `["/menu/city_trends"]`                                                                            | —                                                                            | `/menu/root/page1`                    |
| `/menu/root/page1`                     | Click `待办事项 (371, 304)`                                                                                   |      `~1.5s`       | `["/menu/todo/trials", "/menu/todo/roam"]`                                                         | —                                                                            | `/menu/root/page1`                    |
| `/menu/root/page1`                     | Click `侦探行令 (976, 304)`                                                                                   |  **`~3.5–4.5s`**   | `["/menu/pass/rewards"]`                                                                           | 过渡动画等待                                                                 | `/menu/root/page1`                    |
| `/menu/root/page1`                     | Click `地产 (902, 384)`                                                                                       |  **`~4.0–5.0s`**   | `["/menu/estate/overview"]`                                                                        | `ClaimEstate_DismissTutorialConfirm`（首次教程）                             | `/menu/root/page1`                    |
| `/menu/root/page1`                     | Click `阶段计划 (519, 384)` / `委托 (445, 384)` / `商城 (790, 304)` / `地图 (1050, 304)` / `设置 (1038, 216)` |    `~1.4–1.8s`     | 对应 `/menu/{stage_plan,commissions,shop,map,settings}`                                            | —                                                                            | `/menu/root/page1`                    |
| `/menu/city_trends`                    | Click `万能事务 (639, 267)`                                                                                   |      `~1.6s`       | `["/menu/city_trends/universal_affairs"]`                                                          | —                                                                            | `/menu/city_trends`                   |
| `/menu/city_trends`                    | Click `内幕交换 (933, 390)`                                                                                   |      `~1.5s`       | `["/menu/city_trends/insider_trade"]`                                                              | —                                                                            | `/menu/city_trends`                   |
| `/menu/city_trends/universal_affairs`  | Click `红藤秘弈 (525, 400)` 或 `咖啡工坊 (121, 400)`                                                          |      `~1.2s`       | `["/menu/map_pin"]`（显示 `快速移动` `(1077, 658)`）                                               | —                                                                            | `/menu/city_trends/universal_affairs` |
| `/menu/estate/overview`                | Click 右上派遣 `2/2 (1224, 120)`                                                                              |      `~1.2s`       | `["/menu/estate/assist"]`                                                                          | —                                                                            | `/menu/estate/overview`               |
| `/menu/estate/overview`                | Click `计划阶段 (639, 80)`                                                                                    |      `~0.5s`       | **注意**：经验未满时**不切页**，仅弹 Toast `地产经验不足无法升级` 并停留在 `/menu/estate/overview` | —                                                                            | 禁止无条件发 `ESC`                    |
| `/menu/pass/rewards`                   | Click 顶部第 2 图标 `(592, 42)`                                                                               |      `~0.8s`       | `["/menu/pass/chronicles"]`                                                                        | —                                                                            | `/menu/pass/rewards`                  |
| `/menu/**`（任意深度 1–3 层）          | Click 通用主页图标 `(1179, 42)`                                                                               |      `~1.4s`       | `["/world/idle"]`                                                                                  | —                                                                            | 退化为逐层 `ESC`                      |
| `/menu/**`（任意子页）                 | `Key ESC (vk=27)`                                                                                             |    `~1.2–1.6s`     | 父级路径（从 `/menu/root` 进入 -> 弹回上一层；从热键直达 -> 直返 `/world/idle`）                   | `Popup_Dismiss`                                                              | `/world/idle`                         |
| `/minigames/scarlet-gambit/lobby`      | Click `X (1230, 42)`                                                                                          |    `~3.5–8.0s`     | `["/world/loading", "/world/idle"]`（**无退出确认弹窗**，返回红藤牌桌前）                          | —                                                                            | 等待加载至 `功能轮盘`                 |

### 全局 `[JumpBack]` 中断处理器表

| 中断名称                                                                              | 适用作用域              | 识别特征（1280×720）                                                                                                                                   | 处理动作                                           | 备注                                                                             |
| :------------------------------------------------------------------------------------ | :---------------------- | :----------------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------- | :------------------------------------------------------------------------------- |
| `/boot/monthly_card` (`StartGame_ClickMonthlyCard` & `GameBoot_MonthlyCardInterrupt`) | `/boot/**`              | OCR `点击领取` @ `[460, 540, 360, 140]` 或 `Or(新月的特许, 点击空白处继续)`                                                                            | 点击领取/继续，随后由 `Popup_Dismiss` 关闭奖励弹窗 | 实测账号已购「新月的特许」（`14_shop.png`），双节点均已挂载于启动域 `[JumpBack]` |
| `Popup_Dismiss`                                                                       | 全局                    | OCR `点击空白\|点击任意处\|获得奖励\|获得以下` @ `[360, 220, 560, 460]`                                                                                | Click `[640, 660, 40, 20]`                         | 通用领奖结算蒙层关闭                                                             |
| `/world/loading` & `/boot/loading` (`Wait_LoadingExit`)                               | `/boot/**`, `/world/**` | `Or`: `连接中` @ `[540, 70, 200, 70]`、左下 `重归白银城` @ `[0, 560, 260, 140]`、右下百分比 `\d+%` @ `[1195, 630, 75, 55]` 或 `编译着色器\|加载\|登录` | `DoNothing` + `post_delay: 2500`                   | 已修复并覆盖 `~27s` 冷启与切图加载                                               |
| `ClaimEstate_DismissTutorialConfirm`                                                  | `/menu/estate/**`       | OCR `确定` @ `[540, 560, 200, 90]`                                                                                                                     | Click                                              | 首次进入地产的一次性教程框                                                       |
| 断线重连 / 日切刷新（规划）                                                           | 全局                    | OCR `重新连接\|网络异常\|数据已更新\|每日刷新`                                                                                                         | 确认重连后回退至 `/boot/login` 或 `/world/idle`    | 待捕获实机断线与 `04:00` 日切帧后校准 ROI                                        |

---

## 4. 各关键界面 1280×720 坐标与实测锚点

### 4.1 `/boot/login` 登录标题页（`00a_login.png`）

- 客户端版本号：`版本号：1.0.0.36` @ `[22, 669, 120, 23]`
- 启动入口：`CLICK TO START`（OCR 输出 `CLICKTOSTART`）@ `[496, 496, 286, 22]`，中心 **`(639, 507)`**
- 右侧边栏（`x ≈ 1237`）：`16+ 适龄提示` `(1229, 51)`、`公告` `(1237, 172)`、`设置` `(1237, 239)`、`登出` `(1237, 305)`、`修复` `(1237, 373)`、`退出` `[1220, 653, 34, 22]`（`StartGame_TitleIdleWake` 锚点）

### 4.2 `/world/idle` 大世界主界面 HUD（`02_main_world.png` 室内 / `00d_world_after_login.png` 室外）

- **光标模式**：大世界处于 3D 锁定光标态，直接发送普通点击不会触发 HUD 按钮（需按住 `Alt` 释放光标，或直接使用键盘热键）。
- **核心 HUD 坐标**：
  - 左上小地图圆盘：中心 **`(128, 95)`**，内圈半径 `~55px`，罗盘外圈半径 `~62px`（ROI `[55, 22, 146, 146]`）。
  - 小地图外侧快捷提示：`[H]` 教程百科 `(222, 35)`、`[J]` 委托 `(44, 116)`、昼夜时钟盘 `(196, 134)`、当前追踪任务文本 `[60, 155, 160, 65]`。
  - 右上折叠栏与体力：`[Alt]` 图标 `(1225, 68)`；**室外**正下方显示当前战斗精力 `78/240` @ `[1157, 92, 75, 19]`；**室内**（如红藤牌室）隐藏精力条并在 `[930, 33, 112, 33]` 显示场所横幅 `红藤秘弈`。
  - 中央交互提示（靠近目标时）：`[F] 红藤秘弈` @ `[693, 366, 69, 19]`。
  - 左下区域：4 人队伍轮盘 `(135, 585)`、聊天 `[Enter]` `(86, 687)`、`UID` `[29, 700, 101, 13]` 与延迟 `33–45ms`。
  - 右下操作键位：`抓取` `(1220, 577)`、`观察` `(1218, 606)`、`召唤马匹 [V]`（仅室外，`(1207, 605)`）、`冲刺 Shift` `(1211, 635)`、`缓行 Ctrl` `(1212, 661)`、**`功能轮盘 Tab`** `[1158, 678, 86, 22]`（通用 `/world/idle` 锚点）。

### 4.3 `/world/camera_calibrated` 3D 移动前镜头标定规范（面向未来大世界与副本跑图）

实测小地图放大裁剪与 `设置 -> 控制`（`16b_settings_tab2.png`）确认了以下可供闭环镜头标定使用的视觉与控制信号：

1. **正北固定小地图罗盘**：小地图外环固定标注四个方位徽标——`N` `(128, 33)`、`E` `(190, 95)`、`S` `(128, 157)`、`W` `(66, 95)`，地图本身不随视角旋转。
2. **双视觉朝向特征（中心 `(128, 95)`）**：
   - 玩家位置渲染高对比度米金色箭头（指示角色/镜头朝向）。
   - 箭头外侧渲染半透明白金色扇形视锥（直接反映 3D 摄像机水平偏航角 `yaw ∈ [0°, 360°)`）。
   - 任务/路标追踪点以青色菱形停靠在小地图边缘，提供相对目标方位角。
3. **游戏内镜头控制参数（`设置 -> 控制` 实测值）**：
   - `键鼠水平视角灵敏度 = 10`、`键鼠垂直视角灵敏度 = 8`
   - `键鼠角色移动镜头修正 = 开`、`键鼠骑马移动镜头修正 = 开`（移动时镜头自动回正跟随角色朝向）
   - `角色冲刺模式 = 疾跑维持`（按一次 `Shift` 切换疾跑），`马匹冲刺模式 = 按住`
   - 手柄方案存在 `视角/锁定（按下）` (`R3`)；地图 `快速移动`（`/menu/map`）可将角色重置至确定性世界锚点坐标。
4. **标定协议建议**：
   - 进入任何 3D 跑图（如清体力副本找领奖书本 `reward_book_marker.png` 或从传送点走向小游戏 NPC）前，先进入 `/world/camera_calibrated`：
   - 裁剪小地图中心环带 `r ∈ [10, 32]` 计算视锥/箭头极角 `θ_cur`，临时切换前台 **`Seize`** 注入相对鼠标位移（`SendMessageWithCursorPos` 无法驱动 3D 自由视角旋转），闭环收敛至 `|θ_cur - θ_target| < 3°` 后再执行 `WASD` / `Shift` / `F` 序列，结束后立即调用 `post_inactive()` 释放前台焦点。

### 4.4 `/menu/root` ESC 主菜单坐标表（`03_esc_menu_p1.png` & `04_esc_menu_p2.png`）

#### 顶部信息栏与 5 个工具图标（Page 1 / Page 2 共用）

| 区域     | 图标/文案                  | 1280×720 坐标 / ROI                                       | 说明                                              |
| :------- | :------------------------- | :-------------------------------------------------------- | :------------------------------------------------ |
| 顶部信息 | 声望 / 危情等级 / 游戏时钟 | `声望 [625,177]`、`危情等级 [821,144]`、时钟 `[964,124]`  | 全局账号状态展示                                  |
| 工具 1   | 拍照                       | `(898, 216)`                                              | 相机模式                                          |
| 工具 2   | **邮件信封**               | **`(944, 216)`**（`mail.json` 目标 `[934, 206, 20, 20]`） | 进入 `/menu/mail`                                 |
| 工具 3   | 公告                       | `(990, 216)`                                              | 官方公告                                          |
| 工具 4   | **设置齿轮**               | **`(1038, 216)`**                                         | 进入 `/menu/settings`（7 页签：`Q`/`E` 切换）     |
| 工具 5   | 退出登录（红色电源）       | `(1085, 216)`                                             | 仅退回登录页，不退出进程（关闭进程需 `WM_CLOSE`） |
| 右下按钮 | **脱离卡死**               | `[1012, 438, 62, 19]` 中心 `(1043, 447)`                  | **`/menu/root` 跨页唯一锚点**                     |

#### Page 1 瓷砖矩阵（17 项，`03_esc_menu_p1.png`）

| 区域 | 行  | 瓷砖文案             | OCR 实测框            |   推荐点击中心    | 目标子树                          |
| :--- | :-: | :------------------- | :-------------------- | :---------------: | :-------------------------------- |
| 左块 |  1  | **城中大事**（宽格） | `[272, 309, 52, 21]`  |   `(260, 304)`    | `/menu/events`                    |
| 左块 |  1  | **待办事项**         | `[344, 311, 54, 18]`  |   `(371, 304)`    | `/menu/todo`                      |
| 左块 |  1  | 角色                 | `[430, 313, 30, 15]`  |   `(445, 304)`    | `/menu/characters`                |
| 左块 |  1  | 搭档                 | `[505, 312, 27, 16]`  |   `(518, 304)`    | 搭档界面                          |
| 左块 |  2  | **城中动向**（宽格） | `[272, 390, 56, 18]`  |   `(260, 384)`    | `/menu/city_trends`               |
| 左块 |  2  | 背包                 | `[357, 391, 29, 16]`  |   `(371, 384)`    | `/menu/bag`                       |
| 左块 |  2  | 委托                 | `[429, 390, 32, 20]`  |   `(445, 384)`    | `/menu/commissions`               |
| 左块 |  2  | 阶段计划             | `[490, 390, 58, 18]`  |   `(519, 384)`    | `/menu/stage_plan`                |
| 右块 |  1  | 商城（宽格）         | `[817, 313, 29, 15]`  |   `(790, 304)`    | `/menu/shop`（禁消费）            |
| 右块 |  1  | 破幕                 | `[892, 315, 22, 10]`  |   `(903, 304)`    | `/menu/gacha`（禁消费）           |
| 右块 |  1  | **侦探行令**         | `[950, 313, 52, 15]`  |   `(976, 304)`    | `/menu/pass`                      |
| 右块 |  1  | 地图                 | `[1036, 312, 29, 16]` |   `(1050, 304)`   | `/menu/map`                       |
| 右块 |  2  | 同谋                 | `[742, 391, 28, 16]`  |   `(756, 384)`    | 同谋界面                          |
| 右块 |  2  | 能力映现             | `[804, 393, 52, 14]`  |   `(830, 384)`    | 能力映现                          |
| 右块 |  2  | **地产**             | `[890, 391, 26, 16]`  |   `(903, 384)`    | `/menu/estate`                    |
| 右块 |  2  | 银河商港             | `[952, 393, 53, 14]`  |   `(978, 384)`    | `/menu/city_trends/insider_trade` |
| 右块 |  2  | 线索板               | `[1029, 390, 43, 18]` |   `(1050, 384)`   | 线索板                            |
| 右缘 |  —  | 翻页 `>`             | —                     | **`(1120, 340)`** | `/menu/root/page2`                |

#### Page 2 瓷砖矩阵（11 项，`04_esc_menu_p2.png`）

- 左块 Row 1：`合成` `[210, 313]`、`悬赏缉录` `[272, 313]`、`侦探联盟` **`[344, 311, 54, 18]`**、`城区探索` `[420, 313]`、`切换马匹` `[492, 313]`
- 右块 Row 1：`雀鸟邮件` `[730, 313]`、`教程百科` `[805, 313]`、`记忆宫殿` `[877, 313]`、`成就` `[964, 312]`、`资讯` `[1036, 312]`
- 左块 Row 2：`发报` `[210, 391]`
- 左缘翻页 `<`：中心 **`(160, 344)`**（点击返回 Page 1）
- **节点适配说明**：随着账号进度解锁 `合成` 与 `悬赏缉录`，`侦探联盟` 会右移至第 3 槽（`x=344..398`），`navigation/world.json`（`Scene_Page2Back`）与 `navigation/scene/scene.json`（`__ScenePrivatePreviousMenuPage`）统一使用宽 ROI `[170, 290, 920, 130]` 匹配 `合成|悬赏缉录|侦探联盟|教程百科|成就`。

### 4.5 大世界直达热键矩阵（实机 `SendMessageWithCursorPos` 逐项验证）

| 快捷键                                   |          VK 码          | 目标路径            | 实测界面标题                                     | 按 `ESC` 返回目标 |
| :--------------------------------------- | :---------------------: | :------------------ | :----------------------------------------------- | :---------------- |
| `ESC`                                    |          `27`           | `/menu/root/page1`  | 主菜单（`城中大事` + `脱离卡死`）                | `/world/idle`     |
| `F1`                                     |          `112`          | `/menu/events`      | `城中大事`                                       | `/world/idle`     |
| `F2`                                     |          `113`          | `/menu/todo/trials` | `待办事项`（默认上次/历练页签）                  | `/world/idle`     |
| `F3`                                     |          `114`          | `/menu/gacha`       | `破幕`（禁止消费）                               | `/world/idle`     |
| `F4`                                     |          `115`          | _(无绑定)_          | 停留在 `/world/idle`                             | —                 |
| `F5`                                     |          `116`          | `/menu/shop`        | `商城`（禁止消费）                               | `/world/idle`     |
| `M`                                      |          `77`           | `/menu/map`         | `世界地图`（显示 `75/240` 与探索度）             | `/world/idle`     |
| `J`                                      |          `74`           | `/menu/commissions` | `委托`（`全部委托`）                             | `/world/idle`     |
| `H`                                      |          `72`           | `/menu/tutorials`   | `教程百科`                                       | `/world/idle`     |
| `B`                                      |          `66`           | `/menu/bag`         | `背包`                                           | `/world/idle`     |
| `C`                                      |          `67`           | `/menu/characters`  | `角色`（带 3D 镜头切换）                         | `/world/idle`     |
| `F`                                      |          `70`           | 附近交互目标        | 例如牌桌旁进入 `/minigames/scarlet-gambit/lobby` | —                 |
| `V` / `Shift` / `Ctrl` / `Tab` / `Enter` | `86`/`16`/`17`/`9`/`13` | 大世界动作          | 召唤马匹（室外）/ 冲刺 / 缓行 / 功能轮盘 / 聊天  | —                 |

---

## 5. 小游戏域接入路径（红藤秘弈 & 咖啡工坊）

实机验证确认，`城中动向 -> 万能事务` 是全部休闲/小游戏（消耗 `空闲行程` 领取奖励）的统一全局入口：

1. **从大世界任意位置进入红藤秘弈（`Scene_GotoScarletGambit`，实机验收 `28.48s`）**：
   - 命令行触发：`go run ./cmd/maasp game goto scarlet-gambit --dry-run`（路线规划）或 `go run ./cmd/maasp dev run-task --entry Scene_GotoScarletGambit`（实机单任务）。
   - `/world/idle` -> `ESC`（`post_delay: 2000ms` 避开菜单淡入竞态）-> `/menu/root/page1`
   - Click `城中动向` `(300, 399)`（等待 `~2.2s`）-> `/menu/city_trends`（显示 `空闲行程 144/300` 及 `地产` / `万能事务` / `内幕交换` / `UP 知名度`）
   - Click `万能事务` `(639, 267)`（等待 `~1.6s`）-> `/menu/city_trends/universal_affairs`（4 个竖版横幅：`咖啡工坊 (121, 400)`、`皇家骑术竞技赛 (324, 400)`、`红藤秘弈 (525, 400)`、`侦破高危人员 (727, 400)`）
   - Click `红藤秘弈` `(525, 400)` -> `/menu/map_pin`（定位 `爵区莫戈街临河区`）
   - Click **`快速移动`** `[1046, 648, 63, 20]` 中心 `(1077, 658)` -> `/world/loading` -> 传送落地于牌桌后方 2–3 步（位于 `[F]` 范围外）-> `ScarletGambit_WalkToTable` 识别 3D 悬浮标识 `红藤秘弈` `[480, 90, 300, 190]` 并以非侵入 `SendMessageWithCursorPos` 发送 `LongPressKey W (vk=87, 1200ms)` 走近牌桌 -> 出现 `[F] 红藤秘弈` -> 按 `F (vk=70)`（实测 `3.9s`）-> **`/minigames/scarlet-gambit/lobby`**（衔接 [scarlet-gambit/rules.md](minigames/scarlet-gambit/rules.md) 中的 18 状态机）。
2. **原地往返与子树卸载（`Scene_ExitScarletGambit`，实机验收 `7.24s`）**：
   - 进入（已停靠红藤牌桌前）：`/world/idle`（可见 `[F] 红藤秘弈` `[693, 366, 69, 19]`）-> `Key F (vk=70)` -> `3.9s` 进入 `/minigames/scarlet-gambit/lobby`。
   - 退出（`go run ./cmd/maasp dev run-task --entry Scene_ExitScarletGambit`）：`/minigames/scarlet-gambit/lobby` -> Click 右上 `X (1230, 42)`（**无确认弹窗**）-> `/world/loading`（`重归白银城`）-> 实机 `7.24s` 返回牌桌前 `/world/idle`。
   - 注意：客户端重启重登后，角色可能出生在牌室外街道（见 `00d_world_after_login.png`），直接运行 `maasp game goto scarlet-gambit` 即可经 `万能事务 -> 红藤秘弈 -> 快速移动 -> WalkToTable` 确定性对齐位置。
3. **咖啡工坊（`Coffeehouse_*` 接入点）**：
   - 同路径进入 `/menu/city_trends/universal_affairs` -> Click **`咖啡工坊`** `(121, 400)` -> `/menu/map_pin`（`爵区莫戈街临河区`，见 `07e_coffeehouse_from_affairs.png`）-> Click `快速移动 (1077, 658)`。

---

## 6. 实机参考抓帧索引（实机 `1280×720` 框架抓帧：`PI_USER_DATA_DIR/debug/` 或 MSE 实时取帧）

| 截图文件                                                                            | 对应 HSM 路径                         | 核心覆盖内容                                                                         |
| :---------------------------------------------------------------------------------- | :------------------------------------ | :----------------------------------------------------------------------------------- |
| `00a_login.png`                                                                     | `/boot/login`                         | `CLICK TO START`、版本号 `1.0.0.36`、右侧 `公告/设置/登出/修复/退出`                 |
| `00b_entering.png`                                                                  | `/boot/loading`                       | 登录后 `连接中` + `重归白银城` 加载页（冷启 `~27s`）                                 |
| `00d_world_after_login.png`                                                         | `/world/idle`（室外）                 | 室外 HUD、`78/240` 精力指示、`召唤马匹 V`、白天小地图罗盘                            |
| `00_sg_lobby.png`                                                                   | `/minigames/scarlet-gambit/lobby`     | 红藤秘弈大厅基线（`01 红蔷薇`、`142/300` 空闲行程）                                  |
| `01_exit_sg.png`                                                                    | `/world/loading`                      | 点击 `(1230, 42)` 退出红藤秘弈触发的 `重归白银城` 进度加载页                         |
| `02_main_world.png`                                                                 | `/world/idle`（室内）                 | 红藤牌桌前 `[F] 红藤秘弈`、正北小地图罗盘与 `功能轮盘 Tab`                           |
| `03_esc_menu_p1.png`                                                                | `/menu/root/page1`                    | ESC 主菜单第 1 页全 17 瓷砖 + 顶部 5 工具图标 + `脱离卡死`                           |
| `04_esc_menu_p2.png`                                                                | `/menu/root/page2`                    | ESC 主菜单第 2 页全 11 瓷砖（揭示 `侦探联盟` 坐标右移）                              |
| `05_mail.png`                                                                       | `/menu/mail`                          | 邮件列表、`邮件数：13/1000`、`删除已读` / `领取全部`                                 |
| `06_events.png` / `06b_events_opening.png`                                          | `/menu/events`                        | `城中大事` 8 个左侧页签、`十四日推演` 与 `开幕签到`                                  |
| `07_city_trends.png`                                                                | `/menu/city_trends`                   | `城中动向`（`142/300`、`地产` / `万能事务` / `内幕交换` / `UP 知名度`）              |
| `07b_insider_trade.png`                                                             | `/menu/city_trends/insider_trade`     | `银河商港 · 内幕交换`（`素材` / `礼物` / `红藤秘弈` / `互动家具`）                   |
| `07c_universal_affairs.png`                                                         | `/menu/city_trends/universal_affairs` | 4 大 `万能事务` 竖版入口（`咖啡工坊`、`皇家骑术竞技赛`、`红藤秘弈`、`侦破高危人员`） |
| `07d_sg_from_affairs.png` / `07e_coffeehouse_from_affairs.png`                      | `/menu/map_pin`                       | `红藤秘弈` 与 `咖啡工坊` 的地图定位与 `快速移动` `(1077, 658)`                       |
| `08_todo_default.png` / `08b_todo_roam.png`                                         | `/menu/todo/{trials,roam}`            | `待办事项` 5 顶栏、`培养目标` 与 `城中漫游` 任务/档位圆点                            |
| `09_stamina_daily_prep.png` / `09b_stamina_potential.png` / `09c_stamina_skill.png` | `/menu/todo/trials`                   | `历练` 下 `日常筹备`（3）、`潜质探索`（7）、`手法积累`（6）全部 30 精力副本          |
| `10_pass_rewards.png` / `10b_pass_chronicles.png`                                   | `/menu/pass/{rewards,chronicles}`     | `侦探行令` `行录` 与 `纪事`（含 `一键收取` 窄 ROI 漏首字复现样本）                   |
| `11_estate.png` / `11b_estate_assist.png` / `11c_estate_stage_plan.png`             | `/menu/estate/*`                      | `城市地产` 收益区、`协助总览`（`2/2` / `召回`）、`计划阶段` Toast 陷阱               |
| `12_stage_plan.png` / `13_commissions.png` / `14_shop.png` / `15_world_map.png`     | `/menu/*`                             | `阶段计划`、`委托`、`商城`（确认已购 `新月的特许`）、`世界地图`                      |
| `16_settings.png` / `16b_settings_tab{2,4,5}.png` / `17_hotkey_h.png`               | `/menu/{settings,tutorials}`          | 图像/控制/手柄/语言设置与 `H` 键 `教程百科`                                          |
| `18_main_world_final_parked.png`                                                    | `/world/idle`                         | 红藤往返验证后零体力停靠态确认帧                                                     |
