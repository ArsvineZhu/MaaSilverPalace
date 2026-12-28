# 咖啡工坊（Coffeehouse）规则、HSM 状态机与 720p 视觉规格

## 1. HSM 挂载拓扑与进出路径

咖啡工坊挂载为独立子树 `/minigames/coffeehouse/*`，与 `scarlet_gambit/` 及 `dailies/` 彻底隔离，统一通过 Layer 1 锚点 `/world/idle` 与 `/menu/root/page1` 进出。

- **子树根锚点**：`/minigames/coffeehouse/lobby`（左上标题 `咖啡工坊` `[45, 15, 140, 50]` + 顶栏页签 `日常营业|峰值营业` `[50, 55, 290, 50]`）
- **Pipeline 文件**：[runner.json](../../../../assets/resource/base/pipeline/domains/minigames/coffeehouse/runner.json) 与 [stage_select.json](../../../../assets/resource/base/pipeline/domains/minigames/coffeehouse/stage_select.json)（节点前缀 `Coffeehouse_*`）

### 1.1 标准进入链路（`Scene_GotoCoffeehouse`）

1. `/world/idle` -> `ESC (vk=27)` -> `/menu/root/page1`
2. Click `城中动向` `(300, 399)` -> `/menu/city_trends`
3. Click `万能事务` `(639, 267)` -> `/menu/city_trends/universal_affairs`（4 竖版横幅）
4. Click 左侧第 1 横幅 `咖啡工坊` `(121, 400)`（OCR `咖啡工坊` @ `[50, 480, 150, 75]`）-> `/menu/map_pin`（定位 `爵区莫戈街临河区`，见 `09c_affairs_coffeehouse_pin.png`）
5. Click `快速移动` `(1077, 658)`（`And` 校验右上标题 `咖啡工坊` `[880, 15, 220, 55]` 与按钮 `快速移动` `[1010, 625, 140, 60]`）-> `/world/loading` -> 落地咖啡柜台前（见 `10_world_at_coffeehouse.png`，可见 NPC `白果·咖啡师` 与 3D 悬浮标识 `咖啡工坊` `[516, 276, 88, 28]`）
6. **走近柜台 (`Coffeehouse_WalkToCounter`)**：`And` 校验大世界锚点 `功能轮盘` `[1120, 665, 155, 45]` 与 3D 悬浮标识 `咖啡工坊` `[400, 170, 260, 170]`（防止误匹配规则弹窗），通过 `LongPressKey W (vk=87, 900ms)` 走近至 `[F]` 交互范围
7. **柜台交互 (`Coffeehouse_InteractPrompt`)**：优先于 `Coffeehouse_WalkToCounter` 检测；`And` 校验 `功能轮盘` 与 `[F] 咖啡工坊` `[660, 345, 140, 55]`（见 `11_coffeehouse_interact.png`，`F` `[622, 369]`，文本 `[700, 366, 64, 19]`），按 `F (vk=70)` 进入 `/minigames/coffeehouse/lobby`

### 1.2 标准退出链路（`Scene_ExitCoffeehouse`）

- 在 `/minigames/coffeehouse/lobby`（无论位于 `日常营业` 或 `峰值营业` 页签）点击右上角 `X` `(1230, 40)`（`[1220, 30, 22, 22]`）-> 弹出 **`结束经营` 确认框**（`是否退出咖啡工坊？`，`live_match_07_exit_confirm.png`）-> 由 `Coffeehouse_ConfirmExit` 点击 **`退出`** `(752, 425)`（`[740, 415, 24, 20]`）-> 等待 `/world/loading` -> 回归 `/world/idle`（`Scene_AnyEnterWorld`，兜底 `Scene_EnsureMainWorld`）。
- 作用域 `[JumpBack]` 中断：若首次或误触打开 `咖啡工坊规则说明`（`13a_coffeehouse_rules.png`），由 `Coffeehouse_DismissRulesModal` 点击弹窗右上 `X (903, 224)` 关闭。

---

## 2. 子树状态机与预期后置跃迁

```mermaid
stateDiagram-v2
    [*] --> world_idle: /world/idle
    world_idle --> map_pin: ESC -> 城中动向 -> 万能事务 -> 咖啡工坊
    map_pin --> counter_approach: Click 快速移动 (1077,658)
    counter_approach --> counter_interact: LongPressKey W (900ms)
    counter_interact --> lobby_daily: ClickKey F (vk=70)

    state "/minigames/coffeehouse" as cf {
        lobby_daily --> lobby_peak: Click 峰值营业 (280,81)
        lobby_peak --> lobby_daily: Click 日常营业 (118,81)
        lobby_daily --> rules_modal: Click (i) 规则
        rules_modal --> lobby_daily: [JumpBack] Click X (903,224)

        lobby_daily --> match_step_beans: 选关 + Click 开始制作 (1111,621)
        lobby_peak --> match_step_beans: Click 开始营业 (1097,627)

        match_step_beans --> match_step_mix: 匹配豆/杯型 + Click 下一步
        match_step_mix --> match_qte_heat: 触发火候控制
        match_step_mix --> match_qte_foam: 触发牛奶打发
        match_step_mix --> match_step_beans: 完成当前杯 -> 下一单
        match_qte_heat --> match_qte_foam: 释放空格完成控火
        match_qte_heat --> match_step_beans: 控火完成 -> 下一单
        match_qte_foam --> match_step_beans: 空格命中金区 -> 下一单

        match_step_beans --> match_paused: 速刷达目标杯数 -> ESC
        match_paused --> match_end_confirm: Click 退出经营
        match_end_confirm --> settlement_reward: Click 确认结束

        match_step_beans --> rating_summary: 倒计时结束
        match_step_mix --> rating_summary: 倒计时结束
        rating_summary --> settlement_reward: Click 空白继续

        settlement_reward --> lobby_daily: 默认 claim_rewards=false -> 跳过并退出
        settlement_reward --> settlement_received: Opt-in 领奖 (非红字)
        settlement_reward --> refill_guard: 意外弹出空闲行程补充
        refill_guard --> lobby_daily: 强制 Click 取消并中止
        settlement_received --> match_step_beans: 连刷 -> 重新挑战
        settlement_received --> lobby_daily: 达到局数 -> 退出结算
    }

    lobby_daily --> world_idle: Click X (1230,40)
    lobby_peak --> world_idle: Click X (1230,40)
```

### 关键预期后置状态契约表

| 起点状态                                          | 动作                                  | 预期后置状态 `expected_states[]`           | `[JumpBack]` 中断                                   | 回退锚点                       |
| :------------------------------------------------ | :------------------------------------ | :----------------------------------------- | :-------------------------------------------------- | :----------------------------- |
| `/menu/city_trends/universal_affairs`             | Click `咖啡工坊 (121, 400)`           | `["/menu/map_pin"]`                        | `Popup_Dismiss`                                     | `/menu/root/page1`             |
| `/menu/map_pin`                                   | Click `快速移动 (1077, 658)`          | `["counter_interact", "counter_approach"]` | `Wait_LoadingExit`                                  | `/world/idle`                  |
| `counter_approach`                                | `LongPressKey W (900ms)`              | `["counter_interact", "counter_approach"]` | —                                                   | `/world/idle`                  |
| `counter_interact`                                | `ClickKey F (vk=70)`                  | `["/minigames/coffeehouse/lobby"]`         | `Coffeehouse_DismissRulesModal`, `Wait_LoadingExit` | `/world/idle`                  |
| `lobby_daily`                                     | Click 关卡卡 + `开始制作 (1111, 621)` | `["match_step_beans"]`                     | `Coffeehouse_DismissRulesModal`                     | `/minigames/coffeehouse/lobby` |
| `settlement_reward`（默认 `claim_rewards=False`） | Click `跳过并退出 (470, 660)`         | `["lobby_daily", "lobby_peak"]`            | `Popup_Dismiss`                                     | `/minigames/coffeehouse/lobby` |
| `refill_guard`（`空闲行程补充`）                  | Click `取消 (525, 509)`               | 立即安全中止任务                           | —                                                   | `/minigames/coffeehouse/lobby` |
| `/minigames/coffeehouse/lobby`                    | Click `X (1230, 40)`                  | `["/world/idle"]`                          | `Wait_LoadingExit`                                  | `/world/idle`                  |

---

## 3. 大厅模式、7 关清单与规则要点

### 3.1 官方规则要点（实机 `13a_coffeehouse_rules.png` 原文）

1. **核心操作**：左侧订单列表以**图标**形式展示顾客需求，右侧配料区选择匹配配料完成制作；连续成功完成订单获得额外营收增益。
2. **三目标与中途退出结算**：日常营业每关包含 3 项营业目标，达成全部目标即可领满奖励；**中途退出时，依旧会结算已完成的目标奖励**（支持「理论与实践」完成 5 杯后 `ESC -> 退出经营 -> 确认` 速刷 1 星结算）。
3. **额外配料零惩罚**：**`超出顾客需求之外的配料并不会影响顾客评价`**。策略层通过 `allow_extra_ingredients`（默认 `True`）在所有必需配料均已选中时直接出餐，避免无谓重置浪费时间。

### 3.2 日常营业 7 关清单与 720p 卡片几何（实机 `12_coffeehouse_lobby.png` / `13b_coffeehouse_stage1.png` 验证）

| 序号 | 规范 ID (`stage_id`)       | 简体中文名 (`zh_cn`) | 卡片点击中心 | 叶片/星级 Y 中心 | 实机备注                                                             |
| :--: | :------------------------- | :------------------- | :----------: | :--------------: | :------------------------------------------------------------------- |
|  1   | `stage_01_intro`           | `入门指南`           | `(153, 165)` |      `180`       | 3 目标：`达到250营收` / `35秒内达成250营收` / `连续订单>2次`；4 客单 |
|  2   | `stage_02_cup_sizes`       | `小杯、中杯、大杯？` | `(153, 236)` |      `251`       | 顺序解锁，加入杯型选择                                               |
|  3   | `stage_03_milk_and_coffee` | `奶与咖的交织`       | `(153, 308)` |      `322`       | 3 目标：`达到450营收` / `35秒内达成450营收` / `连续订单>3次`；6 客单 |
|  4   | `stage_04_bittersweet`     | `苦中亦有甜`         | `(153, 379)` |      `393`       | 顺序解锁（需通关前置关卡）                                           |
|  5   | `stage_05_bold_attempt`    | `大胆的新尝试`       | `(153, 450)` |      `464`       | 顺序解锁                                                             |
|  6   | `stage_06_small_challenge` | `一点小小的挑战`     | `(153, 521)` |      `536`       | 顺序解锁                                                             |
|  7   | `stage_07_theory_practice` | `理论与实践`         | `(153, 592)` |      `607`       | 经典模式最终关；适合 5 杯速刷 1 星                                   |

**零 OCR 大厅卡片解码（实测 `< 0.5ms`，已在 `12` / `13b` 截图全像素验证）**：

- **解锁判定**：卡片右侧淡米色区域 `img[y_star - 25 : y_star + 4, 187 : 225].mean() >= 155.0`（实测已解锁 `207–211`，未解锁锁态 `104.9`）。
- **选中高亮边判定**：卡片左边缘 `img[y_center - 13 : y_center + 13, 33 : 39, 1].max() >= 230`（实测选中卡 `237`，未选中解锁卡 `217–220`）。
- **星级/叶片数判定**：对已解锁关卡，在 `x ∈ (65, 88, 112)`、`y = y_star` 的 `16×18` 块内统计暗色像素 `(patch[:, :, 1] < 100).sum() > 40`（实测满星每枚 `102–107px`，空星 `0px`）。

### 3.3 峰值营业（`13c_coffeehouse_peak.png`）

- 顶栏页签 `峰值营业` `[245, 70, 71, 22]`。
- 解锁前右下角显示红色锁定按钮 `需要通关经典模式` `[1041, 616, 105, 19]`；全部 7 关通关后可无尽计时挑战，按营收评分进入结算页。

---

## 4. 局内高速零 OCR 识别与执行管线（`< 5ms`）

咖啡工坊局内为强时间压力玩法，**严禁在对局内循环调用 PaddleOCR**。L3 `internal/domain/coffeehouse/vision.go` 采用纯视觉核架构：

### 4.1 局内两步点单结构 + QTE 节奏

每杯咖啡由最多 4 个子阶段构成：

1. **Step 0 (`beans` · 选豆/基底与杯型)**：
   - 右侧配料网格呈现 **6 格**（`3 列 × 2 行`，索引 `0..5`）。
   - 第 1 行 `j ∈ {0, 1, 2}` 为必需基础配料（对应左侧订单栏 **槽位 0**）；第 2 行 `j ∈ {3, 4, 5}` 为可选附加项（对应订单栏 **槽位 1..3** 中最高分且超过阈值的一项）。
2. **Step 1 (`mix` · 加料与风味)**：
   - 右侧配料网格呈现 **7 格**（`3 列 × 3 行`，索引 `0..6`）。
   - 逐一匹配左侧订单栏 **槽位 1..3**，找出所有超过阈值的配料格索引。
3. **选择确认与出餐 (`下一步`)**：
   - 每个已选配料格右上角亮起绿色勾选角标（偏移 `(+29, -29)`，`10×10` 区域内 `G > 145` 像素数 `>= 14`）。
   - 必需配料全部选中且右下 `下一步` 按钮绿通道高亮（`G > 195`）时点击出餐 `(1073, 659)`。
   - 若出现未需求配料：当 `allow_extra_ingredients=True` 且不影响必需基底时直接继续；当 `allow_extra_ingredients=False` 或选错必需项时点击左下 `重置` 按钮恢复。
4. **时机 QTE（中高阶关卡与峰值营业）**：
   - **控制火候 (`heat`)**：检测右侧竖条精确火候标记 `goal_y`，按住 `Space (vk=32)` 等待指示条上升至 `goal_y + 12..18`（提前约 1 帧）松开空格。
   - **牛奶打发 (`foam`)**：实时跟踪竖条金色目标带（`R > 206, G > 155, B < 195`）中位数 `goal_y` 与移动箭头位置 `arrow_y`，按一阶速度前瞻 `y_pred = arrow_y + 0.8 * clip(dy, -17, 17)` 在 `|y_pred - goal_y| < 12px` 时点按 `Space (vk=32)`。

### 4.2 自模板匹配（Self-Template Matching）+ HSV 融合

游戏左侧订单栏的配料图标与右侧按钮图标本质上是**同源素材的不同缩放尺寸**。基于此特性：

1. **主引擎（Go 积分图自模板匹配，零预设图标、跨语言通用）**：
   - 从当前帧裁剪右侧 `6` 或 `7` 个配料格（`68×70px`），缩放到订单图标尺寸并裁去外框得到自模板。
   - 对左侧 `281×80` 订单带调用 `internal/vision` 的归一化互相关（`TM_CCOEFF_NORMED`），在 4 个槽位水平搜索窗内取极大值构建 `(4, N)` 得分矩阵。
   - **优势**：无需为每一关新解锁配料预录静态模板，自动适配 `zh_cn` 与 `en_us`，实测耗时 **`< 2.0ms`**。
2. **副引擎（HSV 直方图相关性回退/融合）**：
   - 提取每个订单槽与右侧按钮的 HSV 2D（H×S）归一化直方图，用直方图相关性匹配，耗时 **`< 1.0ms`**。
3. **可选模板库引擎**：
   - 支持后续实机抓拍固定配料模板后从外部目录注入，进一步增强低对比度或特效遮挡场景稳定性。

---

## 5. 1280×720 坐标与实机标定状态表

所有像素坐标均外置于 [ui_layout.json](../../../../data/coffeehouse/ui_layout.json)，Go 代码零硬编码。

### 5.1 已实机 720p 验证坐标（实机 `1280×720` 框架抓帧：`PI_USER_DATA_DIR/debug/` 或 MSE 实时取帧）

> **任务选项（`assets/tasks/Coffeehouse.json`）**：核心对局循环由 `Coffeehouse_MatchLoop` 驱动；`Coffee_Runs` 支持 `1` / `2` / `3` / `4` / `5` 局及 `spend_remaining`（清光行程模式，自动锁定 `free_time_refill: "none"` 且仅消耗自然空闲行程）。

| 界面 / 控件                        | 1280×720 ROI / 坐标                                                                                                                    | 验证来源截图                                                           |
| :--------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------- | :--------------------------------------------------------------------- |
| 万能事务 `咖啡工坊` 横幅           | OCR `[50, 480, 150, 75]`，点击 `(121, 400)`                                                                                            | `world/07c_universal_affairs.png`                                      |
| 地图标点 `咖啡工坊` + `快速移动`   | 标题 `[880, 15, 220, 55]`，按钮 `[1010, 625, 140, 60]`，点击 `(1077, 658)`                                                             | `09c_affairs_coffeehouse_pin.png`                                      |
| 柜台 3D 悬浮标识 `咖啡工坊`        | `[400, 170, 260, 170]`（实测 `[516, 276]` / `[429, 221]`）                                                                             | `10_world_at_coffeehouse.png`                                          |
| 柜台交互 `[F] 咖啡工坊`            | `[660, 345, 140, 55]`（实测 `F [622, 369]`，文本 `[700, 366]`）                                                                        | `11_coffeehouse_interact.png`                                          |
| 大厅左上标题 `咖啡工坊`            | `[45, 15, 140, 50]`（实测 `[72, 33, 68, 21]`）                                                                                         | `12_coffeehouse_lobby.png`                                             |
| 页签 `日常营业` / `峰值营业`       | `[50, 55, 130, 50]` / `[210, 55, 130, 50]`                                                                                             | `12_coffeehouse_lobby.png`                                             |
| 空闲行程计数 `146/300`             | `[1070, 22, 110, 36]`（实测 `[1084, 29, 84, 22]`）                                                                                     | `12_coffeehouse_lobby.png`                                             |
| `开始制作` 按钮                    | `[1000, 585, 220, 70]`，点击 `(1111, 621)`                                                                                             | `12_coffeehouse_lobby.png`                                             |
| 大厅右上关闭 `X` & 退出确认 `退出` | 大厅 `X (1230, 40)`；弹窗 `结束经营` `[520, 240, 240, 140]` + `退出 (752, 425)`                                                        | `12_coffeehouse_lobby.png`, `live_match_07_exit_confirm.png`           |
| 规则说明标题 & 关闭 `X`            | 标题 `[340, 190, 260, 60]`，关闭 `[893, 214, 22, 22]` 中心 `(903, 224)`                                                                | `13a_coffeehouse_rules.png`                                            |
| 峰值锁定按钮 `需要通关经典模式`    | `[980, 595, 220, 60]`                                                                                                                  | `13c_coffeehouse_peak.png`                                             |
| 左侧订单图标带（4 槽）             | `[97, 140, 281, 80]`，槽步长 `67.33px`（实测自模板得分 `0.94–0.98`）                                                                   | `live_match_01_step0_beans.png`, `live_match_03_step1_mix.png`         |
| 右侧配料格（3 列 × 2/3 行） & 角标 | `x = 1003.3 + 96.67*(j%3)`，`y = 178.7 + 150.67*(j//3)`，选中角标偏移 `(+29, -29)`                                                     | `live_match_02_step0_selected.png`, `live_match_04_step1_selected.png` |
| 零 OCR Step0/Step1 分类特征        | Row0 白签 `[975, 222, 57, 12]` (`>=120`) + 底暗区 `[970, 570, 250, 45]` (`<=45`) + Row2 `雪顶` `[975, 523, 57, 12]` (`>=55` 为 MIX)    | `live_match_01..04.png`                                                |
| 右下 `[Space] 下一步` 按钮         | 点击 `(1073, 659)`，高亮检测 `[1100, 651, 47, 16]`（亮态 `G=242`）                                                                     | `live_match_02_step0_selected.png`                                     |
| 结算三按钮与红字护栏               | `跳过并退出 (413, 658)`；`重新挑战 (640, 658)`；`领取奖励 (865, 658)`（金底均值 BGR `[157, 197, 212]`）；红字消耗 `[825, 610, 82, 26]` | `live_match_06_settlement.png`                                         |

### 5.2 剩余由 1080p 等比换算（`× 2/3`）待中高阶实机微调坐标

以下中高阶关卡专属控件仍沿用 MIT 上游 `2/3` 精确换算，待后续推进至 Stage 3+ 实机时微调：

| 局内控件 / 区域              | 1280×720 换算坐标 / ROI                                                                 | 实机 QA 校准检查项                                                        |
| :--------------------------- | :-------------------------------------------------------------------------------------- | :------------------------------------------------------------------------ |
| 左下重置按钮（2/3/4 格布局） | `x ∈ (231, 319, 407)`，`y = 645`                                                        | 核对不同关卡底栏按钮数对应的重置坐标                                      |
| 控火条 / 打发奶泡条          | 控火标 `[880, 183, 93, 354]`；奶泡金区 `[853, 187, 8, 340]`；箭头 `[803, 160, 44, 393]` | 截取 Stage 3+ 实机控火/奶泡帧，裁剪 `heat_mark` 与 `foam_arrow` 720p 模板 |
| `空闲行程补充` 取消按钮      | `(525, 509)`                                                                            | 保持只点 `取消` 立即停止                                                  |

### 5.3 实机闭环验收记录（Stage 1，零空闲行程消耗）

- **`Scene_GotoCoffeehouse`**：从 `/world/idle` 一跳直达大厅（`ESC -> 城中动向 -> 万能事务 -> 咖啡工坊 -> 快速移动 -> WalkToCounter -> [F] -> Coffeehouse_LobbyReached`），耗时 `26.18s`，零重试。
- **`Coffeehouse_MatchLoop`（`maasp minigame coffeehouse --stage 1 --runs 1`）**：全自动选关、完成全部 **8 杯**点单（含豆/杯型与牛奶/冰块加料，自模板置信度 `0.91–0.98`，实机 40 帧 `p50=3.77ms`），获 3 星满分 `营业完成`，在结算页触发零体力护栏点击 `跳过并退出 (413, 658)` 返回大厅（`149/300 -> 149/300`，消耗 `0` 空闲行程，耗时 `39.79s`）。
- **`Scene_ExitCoffeehouse`（`go run ./cmd/maasp dev run-task --entry Scene_ExitCoffeehouse`）**：识别 `结束经营 -> 退出 (752, 425)` 确认退出并稳定回归 `/world/idle`。

---

## 6. 开源许可归属（MIT）

本模块局内两步点单布局、自模板配料匹配思路、火候/奶泡 QTE 像素追踪及结算红字/补体安全护栏设计参考并适配自 MIT 许可仓库 **`Gloaming02/silverpalace-auto`**（commit `4adeadae3c4447825361ec185c0d352c5e1f01ca`，`coffee/coffee.py` 与 `coffee/使用说明.txt`），完整许可声明登记于仓库根目录 [THIRD_PARTY_NOTICES.md](../../../../THIRD_PARTY_NOTICES.md)。
