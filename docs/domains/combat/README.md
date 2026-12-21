# 有界竞技场 3D 战斗与历练精力域（Layer 2）

本文档说明 MaaSilverPalace (MaaSP) **L3 战斗域（`src/maasp/domains/combat/`）** 的架构设计、零体力安全护栏、L1 `c3` + L2 `SettingsGuard` 集成方式、24 座 `历练` 精力副本外置目录，以及面向 `希尔伯特旅馆` 等未来有界战斗模式的扩展挂钩。

---

## 1. 分层定位与隔离边界

`src/maasp/domains/combat/` 严格遵守 [AGENTS.md](../../../AGENTS.md) 与 [ARCHITECTURE_MAP.md](../../../ARCHITECTURE_MAP.md) 的五层单向 DAG（`L0 platform <- L1 vision/c3 <- L2 ariadne <- L3 domains <- L4 catalog/host/cli`）：

- **允许依赖**：`maasp.platform`（L0 运行时、配置、遥测与 `InputBus`）、`maasp.vision`（L1 视觉引擎）、`maasp.c3`（L1 `Actuators3C`、`WorldHudSensor`、`MarkerSensor`、`CameraServo`）与 `maasp.ariadne`（L2 `SettingsGuard` 与标准复位锚点）。
- **禁止依赖**：严禁导入兄弟域（`domains/minigames/scarlet_gambit`、`domains/minigames/coffeehouse`、`domains/dailies`、`domains/bounties`）或 L4（`host/`、`catalog/`、`cli/`）。
- **零硬编码原则**：全部 24 座副本定义、5 个分类页签、精力消耗（`30` / `60`）、掉落标签、`1280×720` ROI、点击坐标与双语 OCR 关键词全部外置在 [data/combat/](../../../data/combat/meta_and_categories.json)，并由 Draft 2020-12 Schema [schemas/stamina_stages.schema.json](../../../schemas/stamina_stages.schema.json) 强校验。

---

## 2. 零体力默认护栏（0-Stamina Opt-In Guardrail）

`CombatConfig` 与 `assets/resource/zh_cn/pipeline/stamina.json` 双层强制零体力基线：

1. **显式开启（`enabled=False` 默认）**：`CombatConfig.enabled` 与 `SP_Stamina_CombatRun.attach.enabled` 默认均为 `false`；未显式开启或 `max_runs == 0` 时立即以 `CombatStopReason.OPT_IN_DISABLED` 无操作退出（零点击、零体力消耗）。
2. **自然精力保留下限（`min_stamina_reserve`）**：每次开战前与胜利结算后决定点击 `再次挑战` 还是 `退出` 前，均执行 `can_afford_next_run(current, cost, reserve)` 检查，确保 `current - cost >= min_stamina_reserve`。
3. **补体弹窗硬熔断（`REFILL_GUARD`）**：一旦在 Pipeline（`SP_Stamina_RefillGuard`）或战斗状态机（`ArenaState.REFILL_GUARD`）识别到 `补充精力` / `精力不足` / `恢复精力` 弹窗，立即按 `ESC` 关闭并以 `REFILL_PROMPT_ABORTED` 中止，严禁点击确认或消耗道具/货币。
4. **周本奖励次数护栏**：`重案回顾`（`major_case_review`）每周共享 `3` 次领奖；当 `weekly_attempts_remaining == 0` 且 `allow_weekly_without_rewards=False` 时安全跳过，避免白耗 `60` 精力。

---

## 3. 模块结构与状态机流转

| 文件 | 核心符号 | 职责 |
| :--- | :--- | :--- |
| `models.py` | `CombatCategoryId`, `EntryRoute`, `ArenaState`, `CombatStopReason`, `StaminaCategoryEntry`, `StaminaStageEntry`, `CombatConfig`, `CombatRunResult` | 纯数据契约与安全参数解析（`CombatConfig.from_params`） |
| `catalog.py` | `StaminaStageCatalog`, `load_stamina_catalog` | 加载 `resource/data/stamina_stages.json`，提供按规范 ID、本地化名、别名与掉落标签的无硬编码查询 |
| `arena.py` | `BoundedArenaController`, `ArenaExtensionHook`, `classify_arena_state`, `parse_stamina_counter`, `can_afford_next_run` | 编排 `SettingsGuard` -> 状态分类 -> `Controls3C.simplified_combat_cycle()` -> 胜负/重试/退出判定与超时/卡死恢复 |
| `actions.py` | `StaminaCombatAction` (`SP_StaminaCombatRun`), `create_combat_actions`, `describe_module_anchors` | MaaFramework 6.0 `CustomAction` 适配器，供 Layer 3 `composition.py` 注册 |

```mermaid
flowchart TD
    ENTER["F2 -> 历练 -> 选分类 -> 目标副本\n(stamina.json Pipeline v2)"]
    ROUTE{"入口路由"}
    MAP["世界地图 快速移动\n(22 座常规副本 · 30 精力)"]
    WEEKLY["周本阶数页 进入历练\n(2 座周本 · 60 精力)"]
    GUARD["SettingsGuard 上下文\n操作模式=简化模式 · 小地图=锁定方向"]
    LOOP["BoundedArenaController 轮询\nclassify_arena_state + StuckStateTracker"]
    COMBAT["COMBAT_ACTIVE\nMMB 锁敌 + Controls3C.simplified_combat_cycle()"]
    CLAIM["CLAIM_REWARDS\n点击领取奖励"]
    WIN{"VICTORY\nruns < max_runs 且\nstamina - cost >= reserve?"}
    RETRY["点击 再次挑战\n重置单局计时器与卡死计数"]
    EXIT["点击 退出 -> 退出 SettingsGuard 还原设置\n-> SP_EnsureMainWorld (/world/idle)"]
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

### 与 Layer 1 `SettingsGuard` 与 `Controls3C` 的协作

- 进入战斗前，`BoundedArenaController` 在 `use_settings_guard=True` 时通过 `with SettingsGuard(...)` 确保 `设置 -> 战斗 -> 操作模式 = 简化模式` 且 `设置 -> 其他 -> 小地图锁定 = 锁定方向`；无论正常结束、超时、卡死还是任务取消，退出 `with` 块时都确定性还原用户原设置（受 `restore_settings_on_exit` 控制）。
- 战斗循环首帧执行 `Controls3C.lock_on()`，随后循环调用 `Controls3C.simplified_combat_cycle()`（短按/长按 `LMB` 触发简化连招、自动处决、自动大招与自动切人，辅以低频 `E`/`Q` 兜底），并在每次轮询周期检查 `combat_timeout_s`、`StuckStateTracker` 与 `Tasker.stopping`。

---

## 4. 24 座 `历练` 精力副本目录总览

全部条目由 [resource/data/stamina_stages.json](../../../resource/data/stamina_stages.json) 声明并由 `scripts/check.py --schemas` 校验：

| 分类 ID | 中文页签 | 副本数 | 单次精力 | 入口路由 | 副本规范 ID 列表 |
| :--- | :--- | :---: | :---: | :--- | :--- |
| `daily_prep` | 日常筹备 | `3` | `30` | 世界地图快速移动 | `combat_training`（实战锻炼）、`motive_analysis`（动机分析）、`fund_raising`（资金筹集） |
| `potential_explore` | 潜质探索 | `7` | `30` | 世界地图快速移动 | `burn_experiment`、`condense_experiment`、`shock_experiment`、`gravity_experiment`、`radiation_experiment`、`purify_experiment`、`corrupt_experiment` |
| `equipment_prep` | 行装整顿 | `6` | `30` | 世界地图快速移动 | `wolf_king_hunt`、`inspector_control`、`rebel_unrest`、`rolling_stone_barrage`、`foreign_challenge`、`knights_duel` |
| `skill_accum` | 手法积累 | `6` | `30` | 世界地图快速移动 | `hero_path`、`guardian_resilience`、`killer_obsession`、`oracle_of_the_dead`、`savior_aid`、`witness_verdict` |
| `major_case_review` | 重案回顾 | `2` | `60` | 难度页直入历练 | `eternity_and_instant`（永恒与瞬息）、`farewell_and_immolation`（告别与焚毁） |

新增副本只需向 `resource/data/stamina_stages.json` 追加条目并运行 `uv run python scripts/check.py --schemas`，无需修改 Python 代码。

---

## 5. `希尔伯特旅馆` 等封闭波次模式扩展挂钩

`BoundedArenaController` 通过 `ArenaExtensionHook` 协议预留了面向封闭波次战斗（如 `希尔伯特旅馆` 每周 `3000/3000` 积分挑战与 `假想实验`）的无侵入扩展点：

- `should_continue_after_victory(runs_completed, stamina_remaining, stage) -> bool | None`：用于覆盖按体力续刷的策略，例如当周期积分达到 `3000/3000` 时立即停手，或对零体力房间波次连续推进。
- `on_combat_tick(tick_index, controls) -> None`：用于在每轮简化战斗循环前注入特定波次战术（如周期性 `lock_on()` 重定位、指定角色轮换或位移贴近刷新点）。

接入新模式时只需实现该协议并新增对应外置 JSON 关卡表，直接复用 `SettingsGuard`、`Controls3C`、状态分类器与防卡死恢复骨架。

---

## 6. 实机 30 精力标定记录（`资金筹集·四阶`，`1280×720`）

2026-12-20 实机完整跑通一局 `日常筹备 -> 资金筹集·四阶`（消耗 `30` 精力，双倍掉落获 `153,000` 盎司 + `300` 声望），确认以下 720p 实机机制与精确坐标（已同步至 [resource/data/stamina_stages.json](../../../resource/data/stamina_stages.json) 与 [src/maasp/game/controls_3c.py](../../../src/maasp/game/controls_3c.py)）：

| 阶段 | 实机发现与精确坐标 (`1280×720`) |
| :--- | :--- |
| **传送落地 -> 沙漏交互** | 世界地图 `快速移动` `(1084, 658)` 后落地位于沙漏前方 2 步外；按 `W` `750ms` 并等待 `1.0s` 停稳后稳定触发 `[F] 开启历练` (`[706, 366, 57, 19]`)，按 `F` 打开阶数选择页 |
| **阶数选择页** | 与周本共用布局，自动选中最高已解锁阶数；右下 `进入历练` 位于 `(1112, 658)`（点击后无缝进入有界战斗） |
| **战斗中 HUD 与 QTE** | 左上目标 `击败所有敌人: x/10` (`[20, 155, 220, 50]`)、顶部倒计时 (`[585, 100, 120, 38]`)、右侧键位 `简化模式 / 锁定 / 化解 / 闪避` (`[1120, 310, 155, 145]`)；大招动画会短暂隐藏全 HUD；遇敌方慢动作 `[RMB] 化解` QTE 必须发送右键，已在 `Controls3C.simplified_combat_cycle(include_parry=True)` 内联处理 |
| **战后大世界领奖信标** | 常规历练清怪后不直接弹结算窗，而是返回大世界并在场地生成白色 `∞` 领奖信标与书本图标（`reward_book_marker.png` 模板匹配 `0.87–0.93`）；需回头走近触发 `[F] 领取奖励` (`[692, 364, 68, 22]`)，约 5 分钟未领会超时恢复为沙漏且不扣精力 |
| **领取奖励弹窗（1x / 2x）** | 标题 `领取奖励` (`[320, 180, 89, 27]`)，右上精力计数位于 `[1135, 20, 120, 36]`；支持 `x1 消耗30`（单选 `(875, 317)`）与 `x2 消耗60 获取2倍奖励`（单选 `(875, 407)`）；底部 `放弃奖励` `(524, 508)`、`领取奖励` `(754, 508)` |
| **领奖后结算页** | 标题 `历练成功` (`[594, 145, 88, 29]`)；底部左键 `退出历练` `(470, 658)`、右键 `再来一次` `(808, 658)`（上方标注 `消耗：30`） |

---

## 7. 实机 `狼王的狩猎`（`equipment_prep` / `wolf_king_hunt`）与 Win32 输入边界实测

2026-12-21 在《白银之城》UE5 实机（`UnrealWindow`, `1280×720`）完成 `wolf_king_hunt`（掉落艾什莉火装 `火与烬`）全流程标定与验证：

### 7.1 MaaFramework 6.0 后台 vs 前台输入实测矩阵

在游戏窗口失焦（`GetForegroundWindow() != hwnd`）且启用 `set_mouse_lock_follow(True)` 与 `set_background_managed_keys(...)` 的条件下实测 6 种 `Win32Controller` 输入后端：

| 输入后端 | 切人 (`2`) | 普攻 (`LMB`) | 化解 (`RMB`) | 闪避 (`LShift`) | 移动 (`W`) | 相对视角 | 2D `ESC` 菜单 |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| `PostMessageWithWindowPos` | 失败 | 失败 | 失败 | 失败 | 失败 | 失败 | — |
| `SendMessageWithWindowPos` | 失败 | 失败 | 失败 | 失败 | 失败 | 失败 | — |
| `PostMessageWithCursorPos` + `PostMessage` | 失败 | 失败 | 失败 | 失败 | — | 失败 | — |
| `PostMessage` | 失败 | — | — | 失败 | 失败 | 失败 | — |
| `AnchoredTouch` + `PostMessage` | 失败 | 失败 | 失败 | 失败 | — | 不支持 | — |
| `SendMessageWithCursorPos` | 失败 | — | — | — | 失败 | — | **通过** (`diff=56.67`) |

结论与 `MaaEnd`（`Endfield`）一致：2D 界面（邮件、地产、待办、行令、活动、红藤秘弈、咖啡工坊、ESC 菜单）保持 `SendMessageWithCursorPos` 纯后台零抢焦点；UE5 3D 战斗与寻路必须经 `InputBus.foreground_lease()` 前台 `Seize` + `SendInput` 硬件扫描码（`VK_SHIFT -> VK_LSHIFT`, scan `0x2A`）驱动，并在退出与异常路径通过 `AttachThreadInput` 恢复原前台窗口且显式执行 `SetWindowPos(HWND_NOTOPMOST)` 防止窗口置顶残留。

### 7.2 实机战斗与战后领奖标定要点

- **底部居中 2× 放大 QTE 识别**：`hud_rois.center_combat_cue` 覆盖 `[480, 420, 320, 140]`（`2×` 放大 OCR 耗时约 `45–51 ms`）；实测 `['化解']`（RMB）在 `0.21–0.39 s` 清除，`['Shift', '闪避']`（`SendInput` `VK_LSHIFT`）从 `SendMessage` 卡住 16 帧（4.7s）降至 **1 帧（`0.23 s`）清除**。
- **主 C 回切**：简化战斗自动切人后，`main_dps_slot`（`1..4`，CLI `--main-dps-slot` / GUI `Stamina_MainDpsSlot`）在开战与每 12 tick（无 QTE 提示时）通过 `SendInput` 数字键切回主 C。
- **战后信标寻路与走过头防反**：`SendInput` `mouse_delta(200, 0)` 在该游戏视角灵敏度极小（仅 `-1 px`），改用 `SendInput` `A`/`D`/`W` 扫描码按键对准 `reward_book_marker.png` 并触发 `[F] 领取奖励`。实测正前方信标带金色圆环（`56×56` HSV `H∈[14,34], S≥80, V≥140` 达 `370 px`），而身后/走过头贴顶边（`y≈117`）与左右边缘的引导箭头为纯白图标（`0 px`）；`homing.py` 通过 `_is_marker_in_front`（阈值 `>= 40 px`）识别走过头并自动后退/斜退，连续 3 次前向无位移时执行 `S` + 交替 `R/L` + `W` 绕墙恢复。
- **领奖按钮防误触**：`data/combat/meta_and_categories.json` 的 `ocr_keywords.claim_rewards` 已移除 `"放弃奖励"`，且 `classifier.py` 对 `claim_xy` 显式排除 `放弃 / abandon / 取消 / cancel`，防止误点左键弹出放弃确认弹窗。
