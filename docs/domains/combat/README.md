# 有界竞技场 3D 战斗与历练精力域（L3 `internal/domain/combat`）

本文档说明 MaaSilverPalace (MaaSP) **L3 战斗域（`internal/domain/combat/`）** 的架构设计、零体力安全护栏、L1 `c3` + L2 `SettingsGuard` 集成方式、24 座 `历练` 精力副本外置目录，以及面向 `希尔伯特旅馆` 等未来有界战斗模式的扩展挂钩。

---

## 1. 分层定位与隔离边界

`internal/domain/combat/` 严格遵守 [AGENTS.md](../../../AGENTS.md) 的五层单向 DAG（`L0 contract/config/platform <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli`）：

- **允许依赖**：`internal/platform`（L0 运行时、配置、遥测与 `InputBus`）、`internal/vision`（L1 视觉引擎）、`internal/c3`（L1 3C 原语与战斗内核）与 `internal/ariadne`（L2 `SettingsGuard` 与标准复位锚点）。
- **禁止依赖**：严禁导入兄弟域（`internal/domain/scarletgambit`、`coffeehouse`、`bounties`、`hilbert` 等）或 L4（`host/`、`catalog/`、`cli/`）。
- **零硬编码原则**：全部 24 座副本定义、5 个分类页签、精力消耗（`30` / `60`）、掉落标签、`1280×720` ROI、点击坐标与双语 OCR 关键词全部外置在 [data/combat/](../../../data/combat/meta_and_categories.json)，并由 Draft 2020-12 Schema [schemas/stamina_stages.schema.json](../../../schemas/stamina_stages.schema.json) 强校验。

---

## 2. 零体力默认护栏（0-Stamina Opt-In Guardrail）

`CombatConfig` 与 `assets/resource/base/pipeline/domains/combat/` 双层强制零体力基线：

1. **显式开启（`default_check: false` 默认）**：`assets/tasks/CombatStamina.json`（经 `assets/interface.json` 汇总）中 `CombatStamina.default_check` 默认为 `false`、`Stamina_RefillPolicy` 默认为 `"none"`；`Stamina_Category` 提供 6 个分类（`build_target`、`daily_prep`、`potential_explore`、`equipment_prep`、`skill_accum`、`major_case_review`）并级联对应的 `Stamina_Stage_*` 副本选项；CLI `maasp combat run` 未显式传入 `--allow-stamina` 时直接以退出码 `4`（`SAFETY_REDLINE_BLOCKED`）拦截并零操作退出。
2. **自然精力保留下限（`min_stamina_reserve`）**：每次开战前与胜利结算后决定点击 `再次挑战` 还是 `退出` 前，均执行 `can_afford_next_run(current, cost, reserve)` 检查，确保 `current - cost >= min_stamina_reserve`。
3. **补体弹窗硬熔断（`REFILL_GUARD`）**：一旦在 Pipeline（`CombatStamina_RefillGuard`）或战斗状态机（`ArenaState.REFILL_GUARD`）识别到 `补充精力` / `精力不足` / `恢复精力` 弹窗，立即按 `ESC` 关闭并以 `REFILL_PROMPT_ABORTED` 中止，严禁点击确认或消耗道具/货币。
4. **周本奖励次数护栏**：`重案回顾`（`major_case_review`）每周共享 `3` 次领奖；当 `weekly_attempts_remaining == 0` 且 `allow_weekly_without_rewards=False` 时安全跳过，避免白耗 `60` 精力。

---

## 3. 模块结构与状态机流转

| 文件          | 核心职责                                                                                                                                                                   |
| :------------ | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `catalog.go`  | 加载 `data/combat/` 分片目录，提供按规范 ID、本地化名、别名与掉落标签的无硬编码查询                                                                                        |
| `profiles.go` | 加载角色与流派配置（`data/characters/profiles.json`、`data/combat/profiles/archetypes.json`），支持双阶段大招与主 C 槽位策略                                               |
| `arena.go`    | 编排 `SettingsGuard` -> L1 `c3` `CombatKernel` 简化战斗内核 -> `WorldMarkerHomingSkill` 战后领奖信标追踪与超时/卡死恢复，导出 `Arena_CombatKernel` 与 `Arena_RewardHoming` |

```mermaid
flowchart TD
    ENTER["F2 -> 历练 -> 选分类 -> 目标副本\n(trials_select.json + arena_entry.json: CombatStamina_Loop)"]
    ROUTE{"入口路由"}
    MAP["世界地图 快速移动\n(22 座常规副本 · 30 精力)"]
    WEEKLY["周本阶数页 进入历练\n(2 座周本 · 60 精力)"]
    GUARD["SettingsGuard 上下文\n操作模式=简化模式 · 小地图=锁定方向"]
    LOOP["BoundedArenaController 轮询\nclassify_arena_state + StuckStateTracker"]
    COMBAT["COMBAT_ACTIVE\nMMB 锁敌 + Controls3C.simplified_combat_cycle()"]
    CLAIM["CLAIM_REWARDS\n点击领取奖励"]
    WIN{"VICTORY\nruns < max_runs 且\nstamina - cost >= reserve?"}
    RETRY["点击 再次挑战\n重置单局计时器与卡死计数"]
    EXIT["点击 退出 -> 退出 SettingsGuard 还原设置\n-> Scene_EnsureMainWorld (/world/idle)"]
    ABORT["REFILL_GUARD / TIMEOUT / STUCK_ABORT\n按 ESC 或退出 -> 还原设置 -> /world/idle"]

    ENTER --> ROUTE
    ROUTE -->|world_map_fast_travel| MAP --> GUARD
    ROUTE -->|direct_difficulty_select| WEEKLY --> GUARD
    GUARD --> LOOP
    LOOP --> COMBAT --> LOOP
    LOOP --> CLAIM --> LOOP
    LOOP --> WIN
    WIN -->|是| RETRY --> LOOP
    WIN -->|否| EXIT
    LOOP --> ABORT
```

### 与 L1 `c3` 与 L2 `SettingsGuard` 的协作

- 进入战斗前通过 `SettingsGuard` 确保 `设置 -> 战斗 -> 操作模式 = 简化模式` 且 `设置 -> 其他 -> 小地图锁定 = 锁定方向`；无论正常结束、超时、卡死还是任务取消，退出时均确定性还原用户原设置，并将 `VerifiedSettings` 同步至 `platform.LocalStateStore`。
- 战斗循环委托 L1 `internal/c3/` `CombatKernel`（加载 `data/combat/schemes/` 下的 `ComboScheme` 配队手法方案）执行锁敌、连招、基于 `SingleConsumerArbiter` + `PreemptiveExecutor` 的抢占式闪避/化解/处决 QTE、主 C 回切与大招释放，并由 `ExitGuard` 节流退出/暂停状态识别。

---

## 4. 24 座 `历练` 精力副本目录总览

全部条目由 [data/combat/](../../../data/combat/meta_and_categories.json) 分片声明并由 `scripts/verify_repo.py schemas pipelines` 校验：

| 分类 ID             | 中文页签 | 副本数 | 单次精力 | 入口路由         | 副本规范 ID 列表                                                                                                                                      |
| :------------------ | :------- | :----: | :------: | :--------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `daily_prep`        | 日常筹备 |  `3`   |   `30`   | 世界地图快速移动 | `combat_training`（实战锻炼）、`motive_analysis`（动机分析）、`fund_raising`（资金筹集）                                                              |
| `potential_explore` | 潜质探索 |  `7`   |   `30`   | 世界地图快速移动 | `burn_experiment`、`condense_experiment`、`shock_experiment`、`gravity_experiment`、`radiation_experiment`、`purify_experiment`、`corrupt_experiment` |
| `equipment_prep`    | 行装整顿 |  `6`   |   `30`   | 世界地图快速移动 | `wolf_king_hunt`、`inspector_control`、`rebel_unrest`、`rolling_stone_barrage`、`foreign_challenge`、`knights_duel`                                   |
| `skill_accum`       | 手法积累 |  `6`   |   `30`   | 世界地图快速移动 | `hero_path`、`guardian_resilience`、`killer_obsession`、`oracle_of_the_dead`、`savior_aid`、`witness_verdict`                                         |
| `major_case_review` | 重案回顾 |  `2`   |   `60`   | 难度页直入历练   | `eternity_and_instant`（永恒与瞬息）、`farewell_and_immolation`（告别与焚毁）                                                                         |

新增副本只需向 `data/combat/` 对应分片追加条目并运行 `uv run python scripts/verify_repo.py schemas pipelines`，无需修改 Go 代码。

---

## 5. 封闭波次与复用品类扩展

`希尔伯特旅馆`（`internal/domain/hilbert`）与 `悬赏缉录`（`internal/domain/bounties`）直接复用 L1 `internal/c3/` `CombatKernel`、`SettingsGuard` 与外置布局契约，通过独立 L3 领域包实现各自的状态流程，遵守 `AG-01` 兄弟域零耦合约束。

---

## 6. 实机 30 精力标定记录（`资金筹集·四阶`，`1280×720`）

2026-12-20 实机完整跑通一局 `日常筹备 -> 资金筹集·四阶`（消耗 `30` 精力，双倍掉落获 `153,000` 盎司 + `300` 声望），确认以下 720p 实机机制与精确坐标（已同步至 [data/combat/](../../../data/combat/meta_and_categories.json) 与 [internal/c3/](../../../internal/c3/actuators.go)）：

| 阶段                        | 实机发现与精确坐标 (`1280×720`)                                                                                                                                                                                                                                           |
| :-------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **传送落地 -> 沙漏交互**    | 世界地图 `快速移动` `(1084, 658)` 后落地位于沙漏前方 2 步外；按 `W` `750ms` 并等待 `1.0s` 停稳后稳定触发 `[F] 开启历练` (`[706, 366, 57, 19]`)，按 `F` 打开阶数选择页                                                                                                     |
| **阶数选择页**              | 与周本共用布局，自动选中最高已解锁阶数；右下 `进入历练` 位于 `(1112, 658)`（点击后无缝进入有界战斗）                                                                                                                                                                      |
| **战斗中 HUD 与 QTE**       | 左上目标 `击败所有敌人: x/10` (`[20, 155, 220, 50]`)、顶部倒计时 (`[585, 100, 120, 38]`)、右侧键位 `简化模式 / 锁定 / 化解 / 闪避` (`[1120, 310, 155, 145]`)；大招动画会短暂隐藏全 HUD；遇敌方慢动作 `[RMB] 化解` QTE 必须发送右键，已在 `internal/c3/combat.go` 内联处理 |
| **战后大世界领奖信标**      | 常规历练清怪后不直接弹结算窗，而是返回大世界并在场地生成白色 `∞` 领奖信标与书本图标（`reward_book_marker.png` 模板匹配 `0.87–0.93`）；需回头走近触发 `[F] 领取奖励` (`[692, 364, 68, 22]`)，约 5 分钟未领会超时恢复为沙漏且不扣精力                                       |
| **领取奖励弹窗（1x / 2x）** | 标题 `领取奖励` (`[320, 180, 89, 27]`)，右上精力计数位于 `[1135, 20, 120, 36]`；支持 `x1 消耗30`（单选 `(875, 317)`）与 `x2 消耗60 获取2倍奖励`（单选 `(875, 407)`）；底部 `放弃奖励` `(524, 508)`、`领取奖励` `(754, 508)`                                               |
| **领奖后结算页**            | 标题 `历练成功` (`[594, 145, 88, 29]`)；底部左键 `退出历练` `(470, 658)`、右键 `再来一次` `(808, 658)`（上方标注 `消耗：30`）                                                                                                                                             |

---

## 7. 实机 `狼王的狩猎`（`equipment_prep` / `wolf_king_hunt`）与 Win32 输入边界实测

2026-12-21 在《白银之城》UE5 实机（`UnrealWindow`, `1280×720`）完成 `wolf_king_hunt`（掉落艾什莉火装 `火与烬`）全流程标定与验证：

### 7.1 MaaFramework 6.0 后台 vs 前台输入实测矩阵

在游戏窗口失焦（`GetForegroundWindow() != hwnd`）且启用 `set_mouse_lock_follow(True)` 与 `set_background_managed_keys(...)` 的条件下实测 6 种 `Win32Controller` 输入后端：

| 输入后端                                   | 切人 (`2`) | 普攻 (`LMB`) | 化解 (`RMB`) | 闪避 (`LShift`) | 移动 (`W`) | 相对视角 |      2D `ESC` 菜单      |
| :----------------------------------------- | :--------: | :----------: | :----------: | :-------------: | :--------: | :------: | :---------------------: |
| `PostMessageWithWindowPos`                 |    失败    |     失败     |     失败     |      失败       |    失败    |   失败   |            —            |
| `SendMessageWithWindowPos`                 |    失败    |     失败     |     失败     |      失败       |    失败    |   失败   |            —            |
| `PostMessageWithCursorPos` + `PostMessage` |    失败    |     失败     |     失败     |      失败       |     —      |   失败   |            —            |
| `PostMessage`                              |    失败    |      —       |      —       |      失败       |    失败    |   失败   |            —            |
| `AnchoredTouch` + `PostMessage`            |    失败    |     失败     |     失败     |      失败       |     —      |  不支持  |            —            |
| `SendMessageWithCursorPos`                 |    失败    |      —       |      —       |        —        |    失败    |    —     | **通过** (`diff=56.67`) |

结论与 `MaaEnd`（`Endfield`）一致：2D 界面（邮件、地产、待办、行令、活动、红藤秘弈、咖啡工坊、ESC 菜单）保持 `SendMessageWithCursorPos` 纯后台零抢焦点；UE5 3D 战斗与寻路必须经 `InputBus.foreground_lease()` 前台 `Seize` + `SendInput` 硬件扫描码（`VK_SHIFT -> VK_LSHIFT`, scan `0x2A`）驱动，并在退出与异常路径通过 `AttachThreadInput` 恢复原前台窗口且显式执行 `SetWindowPos(HWND_NOTOPMOST)` 防止窗口置顶残留。

### 7.2 实机战斗音画预警与战后领奖标定要点

- **音画融合早期预警与事件驱动状态树（`internal/c3/alerts.go` + `battle_state.go`）**：开战前自动对游戏进程挂接 L0 纯 Go `WASAPI Process Loopback`（`ProcessAudioTap`，零麦克风占用），结合《白银之城》实机标定的全屏正交十字金/红光（`DetectOrthogonalCrossFlash`）与 `7.8–10.2kHz` 金属预警瞬态（`AnalyzeAudioChimePCM`），以及紧致 `(632,458)` `[RMB] 化解` 模板（正样本 `0.90–0.95`），按 `P0 防反/处决 → P1 生存保命 → P2 贴近锁敌 → P3 连招策略` 无阻塞响应；简化模式下持续长按左键并将大招交由游戏内置「自动释放大招」托管，避免厄什栗等两段大招角色提前引爆强化态。
- **主 C 回切与保命保护窗**：`main_dps_slot`（`1..4`，CLI `--main-dps-slot` / GUI `Stamina_MainDpsSlot`）在开战与非保命切人后稳态回切主 C；触发低血保命切人后保持 `12s` 保护窗并过滤已阵亡槽位，避免主 C 反复切回送死。
- **战后信标与莫比乌斯环 `∞` 归中寻路**：`WorldMarkerHomingSkill` 同时支持常规领奖书图标与无指示器时的白色 `∞` 莫比乌斯环检测（`DetectMobiusRewardBillboard`，兼容近景与远距 `46×9px` 整帧）；若角色离场地中心过远导致 `∞` 超出渲染距离，每完成一轮 `360°` 扫描自动向内场推进触发显现。
- **领奖按钮防误触**：`data/combat/meta_and_categories.json` 的 `ocr_keywords.claim_rewards` 排除 `"放弃奖励"` 与 `放弃 / abandon / 取消 / cancel`，防止误点左键弹出放弃确认弹窗。
