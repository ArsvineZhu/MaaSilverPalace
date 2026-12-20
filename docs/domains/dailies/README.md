# 《白银之城》日常域清单与 Pipeline 实机验收矩阵

本文档属于 MaaSilverPalace (MaaSP) **Layer 2（领域玩法模块 · 日常域）**，盘点《白银之城》全部日常与周期性玩法系统，记录 8 份声明式简体中文 Pipeline（`assets/resource/zh_cn/pipeline/*.json`；叠加红藤秘弈 `scarlet_gambit.json` 全仓 9 份 Pipeline、202 个节点、0 悬空）针对实机 `1280×720` 与 `maafw==6.0.0` + `ppocr_v6/small` 的修复与验收结果，以及 CLI / `DailyProfile` 用法和演进待办。

完整 24 座 `历练` 副本与 `咖啡工坊` 实机目录见 [stamina-and-freetime.md](stamina-and-freetime.md)；有界战斗域见 [docs/domains/combat/README.md](../combat/README.md)；咖啡工坊规则见 [docs/domains/minigames/coffeehouse/rules.md](../minigames/coffeehouse/rules.md)；全局 HSM 见 [docs/game/navigation-topology.md](../../game/navigation-topology.md)；四层架构边界见 [docs/architecture/TOPOLOGY.md](../../architecture/TOPOLOGY.md)。

---

## 1. 双体力体系与默认零消耗护栏

实机探索与运行确认，《白银之城》存在**两套彼此独立的体力/行动点货币**，自动化在 `assets/interface.json` 与执行层同时对两者实施**默认零消耗护栏**：

| 货币名称 | 上限（实测值） | 主要显示位置（1280×720） | 消耗场景 | 默认自动化策略 |
| :--- | :---: | :--- | :--- | :--- |
| **`精力`（战斗体力）** | `240`（实测验收全程 `81/240` 零消耗） | `/world/idle` 室外右上 `[1157, 92, 75, 19]`、`/menu/todo/trials` `[1054, 27, 76, 24]`、`/menu/map` `[1054, 30, 74, 18]` | `待办事项 -> 历练` 各类材料副本（每次 `30` 精力）与周本 | **默认关闭（Opt-in）**；仅自然精力，禁止使用道具/货币补体 |
| **`空闲行程`（休闲行动点）** | `300`（实测验收全程 `144/300` 零消耗） | `/menu/city_trends` `[1073, 30, 61, 18]`、`/minigames/scarlet-gambit/lobby` `[1085, 30, 81, 18]` | `城中动向 -> 万能事务` 领奖（红藤秘弈、咖啡工坊、骑术赛、高危侦破） | **默认关闭（Opt-in）**；红藤秘弈默认 `跳过并退出`（0 消耗） |
| 付费/抽卡货币 | — | `/menu/shop`、`/menu/gacha`、`/menu/pass` | 商城直购、破幕抽卡、通行证 `等级购买` / `查看「真理的蓝图」` | **硬禁区**；所有日常节点 ROI 严格物理隔离付费按钮 |

---

## 2. 全游戏日常与周期系统清单

按 HSM 挂载路径整理的完整日常与活动系统盘点（实机版本号 `1.0.0.36`）：

| 模块 | HSM 路径 | 玩法定位与产出 | 体力消耗 | 入口路径 | 核心 UI 锚点与交互动作（1280×720） | 当前状态 |
| :--- | :--- | :--- | :---: | :--- | :--- | :--- |
| **每日月卡** | `/boot/monthly_card` | 每日首登领取「新月的特许」小月卡每日奖励 | `0` | 登录自动触发（`[JumpBack]`） | `SP_StartGame_ClickMonthlyCard` (`点击领取` @ `[460, 540, 360, 140]`) + `SP_Boot_MonthlyCardInterrupt` (`新月的特许\|点击空白处继续`) | **Fixed & Live-Verified**（已挂载启动域 `[JumpBack]` 并纳入回归） |
| **邮件** | `/menu/mail` | 一键收取系统补偿、运营赠礼与雀鸟邮件附件 | `0` | `/menu/root/page1` -> 信封 `(944, 219)` | 标题 `邮件` `[65, 33]`；左下 `领取全部` `(282, 648)`（避开 `删除已读` `[69, 644]` 与右下 `删除` `[1105, 644]`） | **Fixed & Live-Verified**（实机 `13.84s`，8 节点） |
| **活动签到（城中大事）** | `/menu/events` | 领取 `十四日推演`、`开幕签到` 及限时活动签到奖励（8 个活动页签） | `0` | `/menu/root/page1` -> `城中大事 (260, 304)` 或 `/world/idle` 热键 `F1` | 标题 `城中大事` `[69, 30]`；前置节点 `SP_Events_Check14DayActive` 识别右标题 `十四日推演` `[1073, 142, 140, 32]`；仅点 `^(可领取\|领取\|立即签到\|点击领取)$`，严格跳过 `明日可领` / `待签到` / `已领取` | **Fixed & Live-Verified**（实机 `9.68s`，8 节点） |
| **城市地产** | `/menu/estate/overview` & `/menu/estate/assist` | 收取离线挂机累积的盎司/地产币；管理 `协助总览`（`协助` 2/2 派遣与 `流动沙龙`）及 `里程碑` | `0` | `/menu/root/page1` -> `地产 (903, 384)`（3D 切镜 `4–5s`） | 标题 `城市地产` `[68, 29]`；收益区 `当前可领取` 点击 `(169, 111)`；禁用骨架 `SP_Estate_StagePlan_Entry` 已加装 `ToastGuard` 与 `StillOverview` 防误退护栏 | **Fixed & Live-Verified**（普通收益实机 `18.57s`，7 节点；`协助总览` 完成态留待后续补采） |
| **日常活跃（城中漫游）** | `/menu/todo/roam` | 领取每日活跃任务积分与左侧 `20/40/60/80/100` 档位奖励 | `0`（仅领奖） | `/world/idle` 热键 `F2` 或 `/menu/root/page1` -> `待办事项 (371, 304)` -> `城中漫游 (264, 158)` | 次标题 `城中漫游` `[69, 39]`；任务栏 `^领取$` @ `[960, 195, 135, 390]`（精准拒绝 `前往`/`进行中`）；左侧 5 个档位圆心 `(220, 458/400/342/284/226)` | **Fixed & Live-Verified**（实机 `22.01s`，16 节点） |
| **侦探行令（通行证）** | `/menu/pass/{rewards,chronicles}` | 先在 `纪事`（`当日`/`本周`/`本期`）收取经验，再切回 `行录` 领取免费档位奖励 | `0` | `/menu/root/page1` -> `侦探行令 (976, 304)`（动画 `3.5–4.5s`） | 顶栏 Tab 1 `行录 (531, 42)`、Tab 2 `纪事 (592, 42)`；`SP_Pass_ClickClaimAllSafe*` 宽 ROI `[780, 600, 280, 110]` 实测命中 `[918, 648, 49, 20]`，严格位于付费按钮 `查看「真理的蓝图」`（`x=1081`）左侧 | **Fixed & Live-Verified**（实机 `37.07s`，26 节点） |
| **小游戏往返挂载：红藤秘弈** | `/world/idle` <-> `/minigames/scarlet-gambit/lobby` | 通过全局 HSM 边从任意位置导航进入红藤秘弈大厅并在结束后退回大世界 | `0` | `ESC -> 城中动向 -> 万能事务 -> 红藤秘弈 -> 快速移动 -> WalkToTable -> [F]` | `SP_Goto_ScarletGambit`（含 `SP_SG_WalkToTable` 非侵入 `LongPressKey W 1200ms` 走近牌桌 -> `[F]`）与 `SP_Exit_ScarletGambit`（点击 `X (1230, 42)` 返回大世界） | **Fixed & Live-Verified**（挂载 `28.48s` 9/9 节点 0 弹跳；卸载 `7.24s` 3 节点） |
| **历练清体力** | `/menu/todo/trials` | 消耗自然 `精力` 刷取 5 大分类共 24 座材料/周本副本（详见 [stamina-and-freetime.md](stamina-and-freetime.md)） | **`30`/`60` 精力/次**（Opt-in） | `/world/idle` 热键 `F2` -> `历练 (425, 156)` -> 选子分类 -> `前往` | 精力读数 `[1035, 20, 140, 38]`；`SP_Stamina_RefillGuard` 硬熔断；`SP_StaminaCombatRun` 编排 `SettingsGuard` + `Controls3C` | **Implemented & Offline-Verified**（24 座副本外置目录 + `stamina.json` 24 节点 + `CombatStamina` 双层零体力护栏已接线） |
| **咖啡工坊** | `/minigames/coffeehouse/lobby` | 零 OCR 高速 OpenCV（`<4ms`）日常营业配料匹配小游戏（详见 [coffeehouse/rules.md](../minigames/coffeehouse/rules.md)） | 领奖消耗 `空闲行程`（默认跳过 `0` 消耗） | `ESC -> 城中动向 -> 万能事务 -> 咖啡工坊 -> 快速移动 -> WalkToCounter -> [F]` | `SP_Goto_Coffeehouse` / `SP_Coffee_MatchLoop` / `SP_Exit_Coffeehouse`（含 `结束经营 -> 退出`） | **Fixed & Live-Verified**（实机 8/8 杯 3 星通关 `p50=3.77ms`，0 空闲行程消耗并干净返回 `/world/idle`） |
| **其余非核心系统** | `/menu/{stage_plan,commissions,shop,gacha}` 及 Page 2 | 一次性阶段目标、主支线委托、抽卡与付费商城、周常悬赏 | `0` / 付费 | ESC 主菜单 Page 1 / Page 2 | `商城`/`破幕` 严禁自动消费 | 不纳入默认日常闭环 |

---

## 3. 7 份 `SP_*` Pipeline 修复与实机验收矩阵

全部日常与外壳 Pipeline 已针对 `docs/captures/world/*.png` 固化离线回归（`tests/test_dailies_offline.py`），并在真实《白银之城》客户端（`SilverPalace`、`UnrealWindow`、`zh_cn`、`1280×720`、管理员权限、`maafw==6.0.0`、`ppocr_v6/small`、Python 3.14.11）完成端到端实机验收。

### 3.1 Pipeline 状态总览

| Pipeline 文件 | 节点数 | 状态 | 实机验收耗时 / 节点 | 关键修复与实机验证要点 |
| :--- | :---: | :--- | :---: | :--- |
| `common.json` | 45 | **Fixed & Live-Verified** | `SP_EnsureMainWorld` `3.76s`（3 节点）<br>`SP_Goto_ScarletGambit` `28.48s`（9 节点）<br>`SP_Exit_ScarletGambit` `7.24s`（3 节点） | 修复 `SP_EscMenu_Page2_Back` 宽 ROI `[170,290,920,130]`、`SP_StartGame_WaitLoading`（补齐 `连接中`/`重归白银城`/`\d+%`）、新增 `SP_Boot_MonthlyCardInterrupt` 与 `SP_ReturnWorld_HomeIcon`（`(1179,42)` O(1) 复位）、`SP_EscMenu_FromMainWorld` `post_delay` 提至 `2000ms`、新增 `SP_SG_WalkToTable`（`LongPressKey W 1200ms` -> `[F]`）、双端实现并注册 `SP_CloseGamePC`（`src/maasp/game/actions.py` + `src/maasp/composition.py`） |
| `mail.json` | 7 | **Fixed & Live-Verified** | `13.84s`（8 节点） | 打开 ESC -> 信封 `(944, 219)` -> `领取全部` `(282, 648)` -> ESC 退出 |
| `events.json` | 11 | **Fixed & Live-Verified** | `9.68s`（8 节点） | 新增 `SP_Events_Check14DayActive` 实机命中默认亮金选中态右标题 `[1073, 142, 140, 32]`，精准跳过 `明日可领`/`待签到` 并核查 `开幕签到` |
| `estate.json` | 16 | **Fixed & Live-Verified** | `18.57s`（7 节点） | 稳定等待 3D 切镜 -> 收取普通收益 `(169, 111)`；为禁用骨架 `SP_Estate_StagePlan_Entry` 补齐 `SP_Estate_StagePlan_ToastGuard` 与 `SP_Estate_StagePlan_StillOverview` 防误发 `ESC` 护栏 |
| `todo.json` | 14 | **Fixed & Live-Verified** | `22.01s`（16 节点） | `F2` -> `城中漫游` -> `^领取$` 精准领取活跃任务（拒绝 `前往`/`进行中`）+ 点击 `20/40/60/80/100` 档位 -> ESC 退出 |
| `pass.json` | 16 | **Fixed & Live-Verified** | `37.07s`（26 节点） | 4 个 `SP_Pass_ClickClaimAllSafe*` 放宽 ROI 至 `[780, 600, 280, 110]`，实机在 `纪事`（当日/本周/本期）精确命中 `[918, 648, 49, 20]`，并在 `行录` 严格忽略右侧付费按钮 `查看「真理的蓝图」`（`x=1081`） |
| `stamina.json` | 24 | **Implemented & Offline-Verified** | 离线全截图 OCR 12/12 命中 | 替换旧占位为完整 Pipeline v2（`F2 -> 历练 -> 5 分类 -> 快速移动/进入历练 -> SP_Stamina_RefillGuard -> SP_StaminaCombatRun -> SP_EnsureMainWorld`），默认 `enabled=false` |
| `coffeehouse.json` | 28 | **Fixed & Live-Verified** | 挂载 `26.18s` / 第 1 关 8/8 杯 `39.79s`（`p50=3.77ms`） | `SP_Run_Coffeehouse` 自包含任务、零 OCR 匹配、0 空闲行程护栏与 `SP_Coffee_ConfirmExit` 退出确认 |
| **合计** | **182**（含 `scarlet_gambit.json` 20 节点共 **202**） | **7 份 Live-Verified / 1 份 Offline-Verified** | **零体力 5 日常全套 `106.53s`（76 节点）** | 全程 `unknown_state_retries=0`、`stuck_recoveries=0`、0 精力 / 0 空闲行程 / 0 付费货币消耗 |

### 3.2 实机验收摘要

1. **全套零体力日常联跑（`mail,events,estate,todo,pass` + `--return-world`）**：
   - **退出码 `0`**，总耗时 **`106.53s`**，执行 `76` 节点，`unknown_state_retries=0`、`stuck_recoveries=0`。
   - 结束由 `SP_EnsureMainWorld`（`3.76s`）干净回落 `/world/idle`（`功能轮盘` 置信度 `0.999993`）；全程 `精力` 保持 `81/240`、`空闲行程` 保持 `144/300`，零体力、零付费点击。
2. **HSM 子树往返实机验收（`/world/idle <-> /minigames/scarlet-gambit/lobby`）**：
   - 从非牌桌位置 `/world/idle` 执行 `SP_Goto_ScarletGambit`：**退出码 `0`**（`28.48s`，9/9 节点，0 次回弹：`SP_EscMenu_FromMainWorld -> SP_SG_Menu_ClickCityTrends -> SP_SG_Trends_ClickAffairs -> SP_SG_Affairs_ClickSG -> SP_SG_MapPin_FastTravel -> SP_SG_WalkToTable (LongPressKey W 1200ms) -> SP_SG_InteractPrompt ([F]) -> SP_SG_LobbyReached`），准确落地红藤秘弈大厅（`01 红蔷薇`，`空闲行程 144/300` 未消耗）。
   - 执行 `SP_Exit_ScarletGambit`：**退出码 `0`**（`7.24s`，3 节点：`SP_SG_ClickExitX (1230,42) -> SP_MainWorld_Reached`），干净返回 `/world/idle`。

### 3.3 历史审计缺陷修复闭环记录

| 缺陷项 | 原根因 | 已落地修复与验证 |
| :--- | :--- | :--- |
| `pass.json` `一键收取` 漏检 | 窄 ROI `[820, 625, 220, 65]` 紧贴黑边导致 `ppocr_v6/small` 丢首字读成 `'键收取'` | 放宽 4 处 `SP_Pass_ClickClaimAllSafe*` ROI 至 `[780, 600, 280, 110]`（右边界 `x=1060 < 1081` 隔离付费按钮），离线与实机均精确命中 |
| `events.json` 默认高亮 `十四日推演` 漏检 | 亮金选中态叠加立绘导致左侧栏漏检 | 新增前置节点 `SP_Events_Check14DayActive` 识别右标题 `[1073, 142, 140, 32]`，实机精确命中 |
| `common.json` 冷启加载漏检与 ESC 竞态 | 旧 `SP_StartGame_WaitLoading` 漏检 `连接中` 与场景 `%` 加载页；`SP_EscMenu_FromMainWorld` `1400ms` 偶发抢跑淡入动画 | `SP_StartGame_WaitLoading` 扩展 `Or` 识别 `连接中` / `重归白银城` / `\d+%`；`SP_EscMenu_FromMainWorld` `post_delay` 提至 `2000ms` |
| `common.json` ESC 第 2 页窄 ROI 越界 | 高进度账号解锁 `合成`/`悬赏缉录` 将 `侦探联盟` 推至 `[344, 311]` | `SP_EscMenu_Page2_Back` ROI 扩展至 `[170, 290, 920, 130]` 匹配 `合成\|悬赏缉录\|侦探联盟\|教程百科\|成就` |
| `common.json` 快速移动落点在 `[F]` 范围外 | `SP_SG_MapPin_FastTravel` 传送后角色位于牌桌后方 2–3 步 | 新增 `SP_SG_WalkToTable` 识别 3D 悬浮标识 `红藤秘弈`，非侵入发送 `LongPressKey W 1200ms` 靠近后触发 `[F]` |
| `estate.json` `计划阶段` 无弹窗误退 | 经验不足仅原地弹 Toast 不切页，后续 `ESC` 会误关地产界面 | 保持默认禁用并新增 `SP_Estate_StagePlan_ToastGuard` + `SP_Estate_StagePlan_StillOverview` 双重防误退护栏 |
| `common.json` 缺少 `SP_CloseGamePC` 注册 | 仅有声明节点、缺少 Python 动作 | 在 `src/maasp/game/actions.py` 实现 `CloseGamePCAction` 并经 `src/maasp/composition.py` 双端注册到 `Resource` 与 `AgentServer` |

---

## 4. 命令行（`maasp` CLI）与日常编排用法

所有日常任务与 Layer 1 全局导航现已统一接入 `maasp` 分层 CLI（源码位于 `src/maasp/cli/` 与 `src/maasp/domains/dailies/registry.py`）：

```powershell
# 查看已注册的零体力日常任务与安全元数据（支持 --json）
uv run maasp daily --list

# 离线干跑校验资源包与入口节点（不触碰实机游戏窗口）
uv run maasp daily --tasks mail,events,estate,todo,pass --return-world --dry-run

# 在管理员权限终端运行零体力日常套件并复位 /world/idle（导出遥测 JSON）
uv run maasp daily --tasks mail,events,estate,todo,pass --return-world --telemetry-out logs/live_telemetry_dailies.json

# 生成并干跑可重排日常配置文件（支持全套任务自由排序与子项配置）
uv run maasp daily --init-profile config/daily_profile.json
uv run maasp daily --profile config/daily_profile.json --dry-run

# 查看 24 座历练副本清单并离线干跑（实机消耗精力需显式传 --allow-spend-stamina）
uv run maasp daily stamina list
uv run maasp daily stamina run --category daily_prep --stage fund_raising --max-runs 2 --min-reserve 30 --dry-run

# 运行或分析咖啡工坊 / 红藤秘弈（默认 0 空闲行程）
uv run maasp daily minigame coffeehouse run --stage 1 --runs 1 --dry-run
uv run maasp daily minigame sg run --difficulty 1 --runs 1 --dry-run

# Layer 1 游戏生命周期与全局 HSM 导航
uv run maasp game start --dry-run
uv run maasp game home
uv run maasp game goto scarlet-gambit
uv run maasp game exit scarlet-gambit
uv run maasp game goto coffeehouse
uv run maasp game exit coffeehouse
uv run maasp game close --close-launcher --dry-run

# 直接执行任意单条 MaaFramework Pipeline 节点（SP_* 或 SG_*）
uv run maasp task SP_EnsureMainWorld --dry-run
```

### 推荐日常串联顺序（基于 HSM 锚点）

1. **启动收敛**：`/boot/login` -> `/boot/loading`（带 `SP_StartGame_ClickMonthlyCard` / `SP_Boot_MonthlyCardInterrupt` `[JumpBack]`）-> `/world/idle`。
2. **零体力日常收取**：`mail` -> `events`（可选活动签到）-> `estate` -> `todo` -> `pass`（排在活跃任务之后可一次收齐当日纪事经验）。
3. **快速复位大世界**：任意子页通过 `SP_ReturnWorld_HomeIcon` 点击右上通用主页图标 `(1179, 42)` O(1) 直返 `/world/idle`。
4. **小游戏与可选消耗型任务**：
   - `红藤秘弈` / `咖啡工坊`：通过 `maasp daily minigame {sg,coffeehouse} run` 自包含自动进退并默认 `0 空闲行程` 跳过领奖。
   - `历练清体力`：通过 `maasp daily stamina run --allow-spend-stamina` 或 GUI `CombatStamina` 显式 Opt-in 执行。

---

## 5. 下一阶段待办（Next-Phase Backlog）

| 优先级 | 任务项 | 涉及资产/模块 | 验收标准 |
| :---: | :--- | :--- | :--- |
| **P1** | **有界战斗结算实机校准与 `希尔伯特旅馆` 波次接入** | `src/maasp/domains/combat/`、`resource/data/stamina_stages.json`、`docs/captures/stamina/` | 采集实机战斗结算与 `再次挑战`/`退出` 720p 帧校准 `arena_ui` 坐标，并基于 `ArenaExtensionHook` 接入 `希尔伯特旅馆` 周期积分挑战 |
| **P2** | **地产 `协助总览` 完成态与次日首登 `/boot/monthly_card` 实机帧补采** | `docs/captures/world/`、`assets/resource/zh_cn/pipeline/estate.json`、`common.json` | 离线回放同时锁定派遣进行中（严禁误点 `召回`）与派遣完成领奖态，并补齐真实月卡弹窗帧回归 |
| **P2** | **构建 `en_us` 国际服日常叠加层** | `assets/resource/en_us/pipeline/*.json` | 在英文客户端采图校验，确保 `Global-EN` 与 `CN` 资源栈均可运行全套日常任务 |
| **P3** | **扩展 `银城漫步` 好感与其余城市活动模块** | `src/maasp/domains/` | 按四层边界独立挂载子树，保持默认零精力与零付费货币消耗 |
