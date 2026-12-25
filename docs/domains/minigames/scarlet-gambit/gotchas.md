# 红藤秘弈 (Scarlet Gambit) 已知坑点与避坑指南

本文记录红藤秘弈（`SG_*`）模块在《白银之城》中实机复现并解决的专属 UI、动画、布局与玩法识别陷阱。

Windows UAC/UIPI、`UnrealWindow` 标题空格、150% DPI、Win32 输入模式、`maafw==6.0.0` 与 `ppocr_v6/small` 等平台通用坑点，请查阅 [docs/playbook/PLAYBOOK.md](../../../playbook/PLAYBOOK.md)。

---

## 1. 酒水购买触发全屏升级动画，遮挡商店并诱发误分类

- **现象**：购买 Drink（拉格酒水）后，桌边服务商店立即被持续约 `2.5–3.0s` 的全屏牌型升级动画覆盖（画面中央出现 `"Straight Flush Level 1"` 等文案）。若状态机不等待就继续点击其他槽位会点空；若 `HAND_TYPES_OVERLAY` 仅凭牌型名称匹配，还会将该动画误判为牌型说明弹窗并触发无效关闭点击。
- **解法**：
  1. 购买 Drink 后轮询等待 `Table Service` / `桌边服务` 标题重现，再执行后续商店操作或点击 `Next Round` / `下一回合`。
  2. `HAND_TYPES_OVERLAY` 锚点严格要求 `"Chips X Integrity"` 或不含 `"Level"` 的完整牌型表头，彻底与升级动画隔离。

---

## 2. 商店 Slot 0/1 并非固定刷知情者

- **现象**：实机难度 I 与难度 V 均出现过 Slot 0 刷出 Drink（`Solo Lager`）、Slot 1 刷出 Wax Seal（`Moonlight Fervour`），以及下排槽位刷出 Informant 的情况。按槽位序号假设 `0/1 = Informant` 会将酒水和火漆当成未知知情者。
- **解法**：全部 4 个商店槽位均动态判定商品类型——先查双语目录 `CatalogRegistry`，再综合稀有度字段（`Common`/`Rare`/`Epic`/`Legendary` 与 `普通`/`罕见`/`稀有`/`至高`）、酒水描述关键词（`"increase the level of"` / `"拉格"`）与火漆动词（`"insignia"` / `"transform"` / `"选定传闻"`）分类。

---

## 3. `05 Argos` 10 张重叠手牌不能按总宽推算张数

- **现象**：普通角色 8 张手牌平铺在 `x ∈ [352, 941]`（单卡宽 `73.75px`）。使用 `05 Argos / 尔阁` 时手牌上限增至 `10/10`，但 10 张牌被压缩重叠在同一个水平容器 `x ∈ [345, 947]`（总宽 `603px`），单卡水平步进降至约 `58.8px`。若继续用 `round(total_w / 73.75)` 计算手牌数量，会误判为 8 张牌并把每张牌切偏。
- **解法**：优先从手牌下方 `N/M` 徽标 `[610, 652, 65, 28]` 解析精确手牌数 `N`；当 `N > 8` 时按 `stride = (total_w - card_w) / (N - 1)` 计算每张牌左边界。实测在 `58.8px` 步进下，每张牌左上角的点数字符（`x1+2..26`）与迷你花色图标（`x1+4..22`）仍完全无遮挡。

---

## 4. `02 阿芙 / Alf` 6 槽知情者面板是固定高度压缩容器

- **现象**：常规角色 5 个知情者槽位垂直步进为 `44px`（牌桌 `y=126..302`，商店 `y=185..358`）。若对 `02 阿芙 / Alf`（上限 6 槽）直接向下外推第 6 槽至 `y=346` / `401`，拖拽重排与点击查看会全部落空。
- **根因**：实机 6 槽截图（`docs/captures/zh_cn/14_alf_6_informants_board.png` 与 `15_alf_6_informants_shop.png`）证实左侧知情者面板是固定 `220px` 高容器（`x ∈ [190, 263]`，`click_x = 226`，牌桌 `y ∈ [106, 325]`，商店 `y ∈ [166, 385]`）；满 6 槽时垂直步进自动压缩至 **`36.1px`**。
- **解法**：根据当前槽位数动态计算纵坐标 `y(i) = y_first + i * min(44, (y_last - y_first) / max(1, N - 1))`，6 槽精确中心为牌桌 `y=[125, 161, 197, 234, 270, 306]`、商店 `y=[185, 221, 257, 294, 330, 366]`（已外置在 `data/scarlet_gambit/ui_layout/`）。

---

## 5. 选关界面入场动画吞掉第一次难度点击

- **现象**：关闭 `--debug` 以生产速度运行时，进入 `LEVEL_SELECT` 后 `Begin` 按钮先于左侧难度列表完成入场动画。若 `pre_delay` 过短（如 `100ms`），点击难度 `I` 会被静默吞掉，随后点 `Begin` 误入默认高亮的高难度。
- **解法**：`SG_State_LevelSelect` 保持 `450ms` `pre_delay`，点击目标难度后必须 OCR 校验右侧信息面板的 `Difficulty <Roman>`（ROI `[955, 85, 220, 50]`），确认命中后再点击 `Begin`（未命中则有限重试最多 4 次）。

---

## 6. 大厅艺术字体角色名易错认，且 `PAUSED_MODAL` 不响应 `ESC`

- **现象**：
  - 大厅左侧大号艺术衬线体角色名 OCR 极易丢字或变形（实测 `02 Alf` 易漏检、`03 Lorin` 读作 `Orin`、`04 Bentham` 读作 `N Bentham`、`05 Argos` 读作 `Argo`、`06 Gratia` 读作 `DGratia`）。
  - `PAUSED_MODAL` 不响应 `ESC` 按键（与可按 `ESC` 关闭的 `RULES_MODAL` 不同）。
- **解法**：
  - 大厅角色识别将角色名与下方清晰印刷体被动技能描述文本（ROI `[85, 200, 315, 185]`）联合校验，并配合 `data/scarlet_gambit/characters.json` 中的容错 `patterns`。
  - 关闭 `PAUSED_MODAL` 显式点击 `Continue` / `继续` `(120, 540)` 或右上角 `X` `(1225, 44)`，不要发送 `ESC`。

---

## 7. 难度 IV+ 终局横幅与难度 V 一次性教程弹窗阻断旧流程

- **现象**：
  - 难度 IV+ 打通第 12 回合后出现双按钮 `Tally` / `Scarlet Finale` 横幅，不再响应点击空白处继续。
  - 首次进入难度 V 会弹出单按钮一次性教程 `Scarlet Gambit - Curio Exchange`（底部仅居中一个 `Confirm`，无 `Cancel`）。
- **解法**：
  - 状态分类器优先在普通 `ROUND_SUCCESS` 之前识别 `SCARLET_FINALE_PROMPT`，并按策略点击 `Tally` `(466, 647)` 或 `Scarlet Finale` `(814, 647)`。
  - 区分 `TUTORIAL_MODAL`（仅有居中 `Confirm` `(640, 673)`）与 `WAX_SEAL_TARGET`（同时存在 `Cancel` 与 `Confirm`），识别到教程弹窗直接点击 `Confirm` 关闭。

---

## 8. 结算领奖后按钮布局变化与线人拖拽前置条件

- **现象**：
  - `REWARD_CLAIM` 未领奖时底部有 3 个按钮（`Skip and Exit (414, 659)`、`Try Again (640, 659)`、`Claim Rewards (866, 659)`）；已领奖或无奖励可领时收缩为 2 个按钮（`Exit (471, 659)` 与 `Try Again (808, 659)`）。若仍沿用三按钮坐标可能误点空白或误触发重开。
  - 开启 GUI 选项 `SG_ReorderInformants`（`reorder_informants: true`）垂直拖拽排序左侧知情者槽位时，默认后台 `SendMessageWithCursorPos` 无法触发 Unreal 拖拽状态机。
- **解法**：
  - 结算页动作按当前按钮集合区分未领奖与已领奖退出坐标（`post_claim_exit: (471, 659)`），默认全程保持零体力消耗不点击 `Claim Rewards`。
  - 知情者垂直拖拽排序仅在显式开启 `SG_ReorderInformants`（`reorder_informants: true`）时临时切换 `Seize` 执行 `post_swipe`，完成后立即调用 `post_inactive()` 释放前台焦点（底层机制见 [docs/playbook/PLAYBOOK.md](../../../playbook/PLAYBOOK.md)）。

---

## 9. 未完成残局进入「关卡选择」页时包含「结算」按钮，易与红藤尽头弹窗混淆

- **现象**：玩家此前保留过未结束牌局（残局）再次进入红藤秘弈时，「关卡选择」页右下角会显示 `当前进度 X/12` 及双按钮 `结算 (1037, 661)` / `继续游戏 (1168, 661)`。若 `SCARLET_FINALE_PROMPT` 仅凭独立关键字 `"结算"` 匹配且排在 `LEVEL_SELECT` 之前，会把残局关卡页误判为红藤尽头弹窗导致卡死。
- **解法**：`scarlet_finale_prompt` 锚点严格要求同时包含 `"红藤尽头"` / `"scarlet finale"`，同时在状态分类器中将 `StateLevelSelect` 置于 `StateScarletFinalePrompt` 之前；进入 `level_select` 时优先检测 `继续游戏` / `当前进度` 并直接点击 `level_select_continue (1168, 661)` 续打残局。
