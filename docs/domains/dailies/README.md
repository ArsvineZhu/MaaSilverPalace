# 《白银之城》日常域清单与 Pipeline 实机验收矩阵

本文档属于 MaaSilverPalace (MaaSP) **L3 日常域（`assets/resource/**/pipeline/domains/dailies/`&`internal/domain/`）**，盘点《白银之城》全部日常与周期性玩法系统，记录声明式日常 Pipeline（现位于 `assets/resource/{base,zh_cn}/pipeline/domains/dailies/`）针对实机 `1280×720`与`maafw==6.0.0`+`ppocr_v6/small`的修复与验收结果，以及`maasp`CLI /`DailyProfile` 用法和演进待办。

完整 24 座 `历练` 副本与 `咖啡工坊` 实机目录见 [stamina-and-freetime.md](stamina-and-freetime.md)；有界战斗域见 [docs/domains/combat/README.md](../combat/README.md)；咖啡工坊规则见 [docs/domains/minigames/coffeehouse/rules.md](../minigames/coffeehouse/rules.md)；全局 HSM 见 [docs/domains/navigation-topology.md](../navigation-topology.md)；五层单向 DAG 架构边界见 [docs/architecture/topology.md](../../architecture/topology.md)。

> **默认预设与重跑语义**：一键日常预设定义在 `assets/tasks/preset/DailyRoutine.json`。所有可重跑日常任务**不维护每日跳过账本（zero daily skip ledger）**——每次调用都会按当前游戏画面实际状态幂等执行。

---

## 1. 双体力体系与默认零消耗护栏

实机探索与运行确认，《白银之城》存在**两套彼此独立的体力/行动点货币**，自动化在 `assets/interface.json` 与执行层同时对两者实施**默认零消耗护栏**：

| 货币名称                     |             上限（实测值）             | 主要显示位置（1280×720）                                                                                                | 消耗场景                                                            | 默认自动化策略                                              |
| :--------------------------- | :------------------------------------: | :---------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------ | :---------------------------------------------------------- |
| **`精力`（战斗体力）**       | `240`（实测验收全程 `81/240` 零消耗）  | `/world/idle` 室外右上 `[1157, 92, 75, 19]`、`/menu/todo/trials` `[1054, 27, 76, 24]`、`/menu/map` `[1054, 30, 74, 18]` | `待办事项 -> 历练` 各类材料副本（每次 `30` 精力）与周本             | **默认关闭（Opt-in）**；仅自然精力，禁止使用道具/货币补体   |
| **`空闲行程`（休闲行动点）** | `300`（实测验收全程 `144/300` 零消耗） | `/menu/city_trends` `[1073, 30, 61, 18]`、`/minigames/scarlet-gambit/lobby` `[1085, 30, 81, 18]`                        | `城中动向 -> 万能事务` 领奖（红藤秘弈、咖啡工坊、骑术赛、高危侦破） | **默认关闭（Opt-in）**；红藤秘弈默认 `跳过并退出`（0 消耗） |
| 付费/抽卡货币                |                   —                    | `/menu/shop`、`/menu/gacha`、`/menu/pass`                                                                               | 商城直购、破幕抽卡、通行证 `等级购买` / `查看「真理的蓝图」`        | **硬禁区**；所有日常节点 ROI 严格物理隔离付费按钮           |

---

## 2. 全游戏日常与周期系统清单

按 HSM 挂载路径整理的完整日常与活动系统盘点（实机版本号 `1.0.0.36`）：

| 模块                         | HSM 路径                                              | 玩法定位与产出                                                                                                       |                 体力消耗                 | 入口路径                                                                                        | 核心 UI 锚点与交互动作（1280×720）                                                                                                                                                                         | 当前状态                                                                                                                      |
| :--------------------------- | :---------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------- | :--------------------------------------: | :---------------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------- |
| **每日月卡**                 | `/boot/monthly_card`                                  | 每日首登自动领取「新月的特许」小月卡每日奖励                                                                         |                   `0`                    | 登录自动触发（`__ScenePrivateClaimMonthlyCard`）                                                | `SceneManager/SceneCommon.json` 中 `__ScenePrivateClaimMonthlyCard`（`max_hit: 1, pre_delay: 1200`）自动领奖并关闭蒙层                                                                                     | **Fixed & Live-Verified**（已挂载全局场景中断）                                                                               |
| **邮件**                     | `/menu/mail`                                          | 一键收取系统补偿、运营赠礼与雀鸟邮件附件                                                                             |                   `0`                    | `/menu/root/page1` -> 信封 `(944, 219)`                                                         | 标题 `邮件` `[65, 33]`；左下 `领取全部` `(282, 648)`（避开 `删除已读` `[69, 644]` 与右下 `删除` `[1105, 644]`）                                                                                            | **Fixed & Live-Verified**（实机 `13.84s`，8 节点）                                                                            |
| **活动签到（城中大事）**     | `/menu/events`                                        | 领取 `十四日推演`、`开幕签到` 及限时活动签到奖励（8 个活动页签）                                                     |                   `0`                    | `/menu/root/page1` -> `城中大事 (260, 304)` 或 `/world/idle` 热键 `F1`                          | 标题 `城中大事` `[69, 30]`；前置节点 `ClaimEvents_Check14DayActive` 识别右标题 `十四日推演` `[1073, 142, 140, 32]`；仅点 `^(可领取\|领取\|立即签到\|点击领取)$`，严格跳过 `明日可领` / `待签到` / `已领取` | **Fixed & Live-Verified**（实机 `9.68s`，8 节点）                                                                             |
| **城市地产**                 | `/menu/estate/overview` & `/menu/estate/assist`       | 收取离线挂机累积的盎司/地产币；管理 `协助总览`（`协助` 2/2 派遣与 `流动沙龙`）及 `里程碑`                            |                   `0`                    | `/menu/root/page1` -> `地产 (903, 384)`（3D 切镜 `4–5s`）                                       | 标题 `城市地产` `[68, 29]`；收益区 `当前可领取` 点击 `(169, 111)`；禁用骨架 `ClaimEstate_StagePlanEntry` 已加装 `ToastGuard` 与 `StillOverview` 防误退护栏                                                 | **Fixed & Live-Verified**（普通收益实机 `18.57s`，7 节点；`协助总览` 完成态留待后续补采）                                     |
| **日常活跃（城中漫游）**     | `/menu/todo/roam`                                     | 领取每日活跃任务积分与左侧 `20/40/60/80/100` 档位奖励                                                                |              `0`（仅领奖）               | `/world/idle` 热键 `F2` 或 `/menu/root/page1` -> `待办事项 (371, 304)` -> `城中漫游 (264, 158)` | 次标题 `城中漫游` `[69, 39]`；任务栏 `^领取$` @ `[960, 195, 135, 390]`（精准拒绝 `前往`/`进行中`）；左侧 5 个档位圆心 `(220, 458/400/342/284/226)`                                                         | **Fixed & Live-Verified**（实机 `22.01s`，16 节点）                                                                           |
| **侦探行令（通行证）**       | `/menu/pass/{rewards,chronicles}`                     | 先在 `纪事`（`当日`/`本周`/`本期`）收取经验，再切回 `行录` 领取免费档位奖励                                          |                   `0`                    | `/menu/root/page1` -> `侦探行令 (976, 304)`（动画 `3.5–4.5s`）                                  | 顶栏 Tab 1 `行录 (531, 42)`、Tab 2 `纪事 (592, 42)`；`ClaimPass_ClickClaimAllSafe*` 宽 ROI `[780, 600, 280, 110]` 实测命中 `[918, 648, 49, 20]`，严格位于付费按钮 `查看「真理的蓝图」`（`x=1081`）左侧     | **Fixed & Live-Verified**（实机 `37.07s`，26 节点）                                                                           |
| **小游戏往返挂载：红藤秘弈** | `/world/idle` <-> `/minigames/scarlet-gambit/lobby`   | 通过全局 HSM 边从任意位置导航进入红藤秘弈大厅并在结束后退回大世界                                                    |                   `0`                    | `ESC -> 城中动向 -> 万能事务 -> 红藤秘弈 -> 快速移动 -> WalkToTable -> [F]`                     | `Scene_GotoScarletGambit`（含 `ScarletGambit_WalkToTable` 非侵入 `LongPressKey W 1200ms` 走近牌桌 -> `[F]`）与 `Scene_ExitScarletGambit`（点击 `X (1230, 42)` 返回大世界）                                 | **Fixed & Live-Verified**（挂载 `28.48s` 9/9 节点 0 弹跳；卸载 `7.24s` 3 节点）                                               |
| **历练清体力**               | `/menu/todo/trials`                                   | 消耗自然 `精力` 刷取 5 大分类共 24 座材料/周本副本（详见 [stamina-and-freetime.md](stamina-and-freetime.md)）        |     **`30`/`60` 精力/次**（Opt-in）      | `/world/idle` 热键 `F2` -> `历练 (425, 156)` -> 选子分类 -> `前往`                              | 精力读数 `[1035, 20, 140, 38]`；`CombatStamina_RefillGuard` 硬熔断；`CombatStamina_Loop` + `Arena_CombatKernel` 编排 `SettingsGuard` + `Controls3C`                                                        | **Implemented & Offline-Verified**（24 座副本外置目录 + `domains/combat/*.json` 闭环 + `CombatStamina` 双层零体力护栏已接线） |
| **咖啡工坊**                 | `/minigames/coffeehouse/lobby`                        | 零 OCR 高速 OpenCV（`<4ms`）日常营业配料匹配小游戏（详见 [coffeehouse/rules.md](../minigames/coffeehouse/rules.md)） | 领奖消耗 `空闲行程`（默认跳过 `0` 消耗） | `ESC -> 城中动向 -> 万能事务 -> 咖啡工坊 -> 快速移动 -> WalkToCounter -> [F]`                   | `Scene_GotoCoffeehouse` / `Coffeehouse_MatchLoop` / `Scene_ExitCoffeehouse`（含 `结束经营 -> 退出`）                                                                                                       | **Fixed & Live-Verified**（实机 8/8 杯 3 星通关 `p50=3.77ms`，0 空闲行程消耗并干净返回 `/world/idle`）                        |
| **其余非核心系统**           | `/menu/{stage_plan,commissions,shop,gacha}` 及 Page 2 | 一次性阶段目标、主支线委托、抽卡与付费商城、周常悬赏                                                                 |                `0` / 付费                | ESC 主菜单 Page 1 / Page 2                                                                      | `商城`/`破幕` 严禁自动消费                                                                                                                                                                                 | 不纳入默认日常闭环                                                                                                            |

---

## 3. Pipeline 验收与对应路径

全部日常与外壳 Pipeline 按分组目录存放在 `assets/resource/{base,zh_cn,en_us}/pipeline/` 下，由 `tests/` 中的 Go 与 MaaFramework 6.0 C++ 引擎回归测试验证，并在实机（`1280×720`、`ppocr_v6/small`）完成端到端验收：

| Pipeline 分组 / 文件                                                                         | 状态              | 关键实机验证要点                                                                                                                                             |
| :------------------------------------------------------------------------------------------- | :---------------- | :----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `navigation/world.json`、`navigation/scene/scene.json`、`lifecycle/{launch,boot,close}.json` | **Live-Verified** | `Scene_EnsureMainWorld`、`Scene_*` 公共门面、`Wait_LoadingExit`（`连接中`/`重归白银城`/`\d+%`）、`GameBoot_MonthlyCardInterrupt` 与 `CloseGame_CloseDesktop` |
| `domains/dailies/mail.json`                                                                  | **Live-Verified** | 打开 ESC -> 信封 `(944, 219)` -> `领取全部` `(282, 648)` -> 退出                                                                                             |
| `domains/dailies/events.json`                                                                | **Live-Verified** | `ClaimEvents_Check14DayActive` 识别右标题 `[1073, 142, 140, 32]`，精准跳过 `明日可领`/`待签到` 并核查 `开幕签到`                                             |
| `domains/dailies/estate.json`                                                                | **Live-Verified** | 稳定等待 3D 切镜 -> 收取普通收益 `(169, 111)`；`ToastGuard` 与 `StillOverview` 防误退护栏                                                                    |
| `domains/dailies/todo.json`                                                                  | **Live-Verified** | `F2` -> `城中漫游` -> `^领取$` 精准领取活跃任务（拒绝 `前往`/`进行中`）+ 点击 `20/40/60/80/100` 档位 -> 退出                                                 |
| `domains/dailies/{pass_entry,pass_scopes}.json`                                              | **Live-Verified** | 宽 ROI `[780, 600, 280, 110]` 精准命中 `一键收取` 并物理隔离右侧付费按钮 `查看「真理的蓝图」`（`x=1081`）                                                    |
| `domains/combat/{arena_entry,trials_select,trials_build_target}.json`                        | **Live-Verified** | `F2 -> 历练 -> 5 分类 / 培养目标 -> 快速移动/进入历练 -> CombatStamina_RefillGuard -> Arena_CombatKernel -> Scene_EnsureMainWorld`，默认零体力安全护栏       |
| `domains/minigames/coffeehouse/{runner,stage_select}.json`                                   | **Live-Verified** | `Coffeehouse_Start` 自包含任务、零 OCR 匹配、0 空闲行程护栏与 `Coffeehouse_ConfirmExit` 退出确认                                                             |
| `domains/minigames/scarlet_gambit/{runner,states_core,states_aux}.json`                      | **Live-Verified** | 红藤秘弈牌桌/商店求解与全流程 2D 状态机                                                                                                                      |

### 3.2 实机验收摘要

1. **全套零体力日常联跑（`mail,events,estate,todo,pass` + `--return-world`）**：
   - **退出码 `0`**，总耗时 **`106.53s`**，执行 `76` 节点，`unknown_state_retries=0`、`stuck_recoveries=0`。
   - 结束由 `Scene_EnsureMainWorld`（`3.76s`）干净回落 `/world/idle`（`功能轮盘` 置信度 `0.999993`）；全程 `精力` 保持 `81/240`、`空闲行程` 保持 `144/300`，零体力、零付费点击。
2. **HSM 子树往返实机验收（`/world/idle <-> /minigames/scarlet-gambit/lobby`）**：
   - 从非牌桌位置 `/world/idle` 执行 `Scene_GotoScarletGambit`：**退出码 `0`**（`28.48s`，9/9 节点，0 次回弹：`Scene_FromMainWorld -> ScarletGambit_MenuClickCityTrends -> ScarletGambit_TrendsClickAffairs -> ScarletGambit_AffairsClickSG -> ScarletGambit_MapPinFastTravel -> ScarletGambit_WalkToTable (LongPressKey W 1200ms) -> ScarletGambit_InteractPrompt ([F]) -> ScarletGambit_LobbyReached`），准确落地红藤秘弈大厅（`01 红蔷薇`，`空闲行程 144/300` 未消耗）。
   - 执行 `Scene_ExitScarletGambit`：**退出码 `0`**（`7.24s`，3 节点：`ScarletGambit_ClickExitX (1230,42) -> Scene_AnyEnterWorld`），干净返回 `/world/idle`。

### 3.3 关键边界与实机防护闭环

| 机制 / 管线                                                           | 实机问题与根因                                                     | 当前落地实现与验证                                                                                                                      |
| :-------------------------------------------------------------------- | :----------------------------------------------------------------- | :-------------------------------------------------------------------------------------------------------------------------------------- |
| `pass_entry.json` / `pass_scopes.json` `一键收取` 隔离                | 窄 ROI 紧贴黑边易导致 `ppocr_v6/small` 丢首字                      | 放宽 4 处 `ClaimPass_ClickClaimAllSafe*` ROI 至 `[780, 600, 280, 110]`（右边界 `x=1060 < 1081` 物理隔离付费按钮），离线与实机均精确命中 |
| `events.json` 默认高亮 `十四日推演` 识别                              | 亮金选中态叠加立绘干扰左侧栏 OCR                                   | 新增前置节点 `ClaimEvents_Check14DayActive` 识别右标题 `[1073, 142, 140, 32]`，实机精确命中                                             |
| `lifecycle/boot.json` & `navigation/scene/scene.json` 加载与 ESC 竞态 | 冷启 `连接中` / `%` 加载页及 `ESC` 淡入动画抢跑                    | `Wait_LoadingExit` / `__ScenePrivateWaitLoading` 扩展 `Or` 识别 `连接中` / `重归白银城` / `\d+%`；ESC 菜单节点显式配置稳定延时          |
| `navigation/world.json` & `scene.json` ESC 第 2 页翻页                | 高进度账号解锁 `合成`/`悬赏缉录` 将 `侦探联盟` 右移至 `[344, 311]` | `Scene_Page2Back` 与 `__ScenePrivatePreviousMenuPage` ROI 扩展至 `[170, 290, 920, 130]`                                                 |
| `navigation/venues_sg.json` 快速移动落点在 `[F]` 范围外               | `ScarletGambit_MapPinFastTravel` 传送后角色位于牌桌后方直通走廊    | 新增 `ScarletGambit_WalkToTable` 识别 3D 悬浮标识 `红藤秘弈` 并直走靠近触发 `[F]`                                                       |
| `estate.json` `计划阶段` 无弹窗误退                                   | 经验不足仅原地弹 Toast 不切页，后续 `ESC` 会误关地产界面           | 保持默认禁用并配备 `ClaimEstate_StagePlanToastGuard` + `ClaimEstate_StagePlanStillOverview` 双重防误退护栏                              |
| `lifecycle/close.json` `CloseGame_CloseDesktop` 注册                  | 需兼顾独立关闭客户端与热键退出                                     | 在 `internal/host/components.go` 实现并经 L4 `internal/host/` 统一注册到 `Resource` 与 `AgentServer`                                    |

---

## 4. 命令行（`maasp` CLI）与日常编排用法

所有日常任务与 L2 全局导航现已统一接入 `maasp` 分层 CLI（完整参考见 [docs/development/cli-and-agent.md](../../development/cli-and-agent.md)）：

```powershell
# 查看已注册的零体力日常任务与安全元数据（支持 --json）
go run ./cmd/maasp daily inspect

# 规划日常执行顺序（不触碰实机游戏窗口）
go run ./cmd/maasp daily plan --tasks mail,estate,todo,pass --return-world --json

# 生成并干跑可重排日常配置文件（支持全套任务自由排序与子项配置）
go run ./cmd/maasp daily init-profile config/daily_profile.json
go run ./cmd/maasp daily run --profile config/daily_profile.json --dry-run --json

# 查看历练副本清单、悬赏与希尔伯特旅馆（实机消耗精力需显式传 --allow-stamina）
go run ./cmd/maasp combat list --json
go run ./cmd/maasp combat run --category daily_prep --stage fund_raising --dry-run --json
go run ./cmd/maasp combat bounties --dry-run --json
go run ./cmd/maasp combat hilbert --dry-run --json

# 运行咖啡工坊 / 红藤秘弈（默认 0 空闲行程；领奖需显式传 --allow-free-time）
go run ./cmd/maasp minigame coffeehouse --stage 1 --runs 1 --dry-run --json
go run ./cmd/maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run --json

# L2 游戏生命周期与 Ariadne 状态路由
go run ./cmd/maasp game observe --json
go run ./cmd/maasp game goto sp://world/idle --dry-run --json
go run ./cmd/maasp game launch --mode check_only --json
go run ./cmd/maasp game close --dry-run --json
```

### 推荐日常串联顺序（基于 HSM 锚点）

1. **启动收敛**：`/boot/login` -> `/boot/loading`（带 `StartGame_ClickMonthlyCard` / `GameBoot_MonthlyCardInterrupt` `[JumpBack]`）-> `/world/idle`。
2. **零体力日常收取**：`mail` -> `events`（可选活动签到）-> `estate` -> `todo` -> `pass`（排在活跃任务之后可一次收齐当日纪事经验）。
3. **快速复位大世界**：任意子页通过 `Scene_ReturnHome` 点击右上通用主页图标 `(1179, 42)` O(1) 直返 `/world/idle`。
4. **小游戏与可选消耗型任务**：
   - `红藤秘弈` / `咖啡工坊`：通过 `maasp minigame {scarlet-gambit,coffeehouse}` 执行并默认 `0 空闲行程` 跳过领奖（实机领奖需显式传 `--allow-free-time`）。
   - `历练清体力`：通过 `maasp combat run --allow-stamina` 或 GUI `ClaimStamina` 显式 Opt-in 执行。

---

## 5. 下一阶段待办（Next-Phase Backlog）

| 优先级 | 任务项                                                               | 涉及资产/模块                                                                   | 验收标准                                                                                |
| :----: | :------------------------------------------------------------------- | :------------------------------------------------------------------------------ | :-------------------------------------------------------------------------------------- |
| **P1** | **持续校准战斗结算、悬赏对话与 `希尔伯特旅馆` 高阶事件**             | `internal/domain/{combat,bounties,hilbert}/`、`data/{combat,bounties,hilbert}/` | 隔离插件已落地；持续补充实机异常帧回归、悬赏前置对话分支与肉鸽高阶房间事件              |
| **P2** | **地产 `协助总览` 完成态与次日首登 `/boot/monthly_card` 实机帧补采** | `assets/resource/{base,zh_cn}/pipeline/domains/dailies/`                        | 离线回放同时锁定派遣进行中（严禁误点 `召回`）与派遣完成领奖态，并补齐真实月卡弹窗帧回归 |
| **P2** | **构建 `en_us` 国际服日常叠加层**                                    | `assets/resource/en_us/pipeline/`                                               | 在英文客户端采图校验，确保 `Global-EN` 与 `CN` 资源栈均可运行全套日常任务               |
| **P3** | **扩展 `银城漫步` 好感与其余城市活动模块**                           | `internal/domain/`                                                              | 按五层单向 DAG 边界独立挂载子树，保持默认零精力与零付费货币消耗                         |
