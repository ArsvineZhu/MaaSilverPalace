# 红藤秘弈 (Scarlet Gambit) 性能画像与容错护栏

本文汇总红藤秘弈（`SG_*`）模块的求解器微基准、全 58 张离线截图回放基准、专属热点诊断及红藤秘弈专属容错护栏矩阵。

通用 OCR 模型（CPU vs DirectML）基准、通用瓶颈分类以及 `StuckStateTracker` / `RunTelemetry` 平台底座设计见 [docs/development/playbook.md](../../../development/playbook.md)。

---

## 1. 求解器纯算法微基准

通过 `go test -count=1 ./internal/domain/scarletgambit/...` 实测：

- **常规 8 张手牌（`C(8, 1..5) = 218` 子集）**：`p50 = 5.32–6.66ms`，`p95 = 16.11–16.65ms`。
- **`05 Argos` 10 张手牌（`C(10, 1..5) = 637` 子集）**：`~1–2ms`（预编译 `EvalContext` 快速路径）。
- **结论**：规则求解器占单回合总耗时不足 `1%`，端到端耗时主要消耗在视觉 OCR 调用次数与游戏动画等待。

---

## 2. 全 58 张实机截图离线基准

对全部 58 张实机 `1280×720` 框架抓帧（`PI_USER_DATA_DIR/debug/` 或 MSE 实时取帧）红藤秘弈样本（`unknown=0`、`boards=13`、`shops=6`、`lobbies=7`）的离线 OCR 耗时对照：

| 阶段指标            | 样本数 |      CPU `p50 / p95 / max` (ms) | DirectML (Py 3.14.11) `p50 / p95 / max` (ms) | DirectML vs CPU                                 |
| :------------------ | -----: | ------------------------------: | -------------------------------------------: | :---------------------------------------------- |
| `state_classify_ms` |     58 |     890.34 / 1605.75 / 10028.92 |                   957.08 / 2407.44 / 6546.31 | 冷启动峰值降 35%，稳态略慢 7%                   |
| `board_read_ms`     |     13 | **1435.42** / 1569.19 / 1575.37 |                  2552.23 / 3010.00 / 3082.93 | DirectML 慢 `1.78×`（多小框 GPU 调度放大）      |
| `shop_read_ms`      |      6 |     3828.02 / 4333.60 / 5124.02 |              **1893.63** / 2070.79 / 2429.14 | **DirectML 快 `2.02×`**（大块多行描述收益明显） |
| `solver_ms`         |     19 |          48.72 / 80.75 / 106.83 |                        44.00 / 84.23 / 85.88 | 基本持平（`<50ms`，可忽略）                     |

---

## 3. 红藤秘弈专属瓶颈与优化方向

1. **`SGShopReader` 多槽位串行读取（CPU `p50 = 3.83s`）**：4 个商店槽位各自执行名称、多行描述与价格 OCR，再加顶部余额、刷新费、知情者数、火漆数，单屏触发近 10 次推理。切换 DirectML 后已降至 `1.89s`，进一步将 2×2 槽位合批可压至 `<1s`。
2. **`SGBoardReader` 碎片化 HUD ROI（DirectML `p50 = 2.55s`）**：牌桌读取拆分为 ~12 个极小单行区域（`You:`、`Opponent:`、`Round`、`Play(N)`、`Discard(N)`、手牌/牌库计数等），DirectML 每次约 `~215ms` 的固定调度开销被放大。将右上角 `Round/You/Opponent` 与底部按钮条分别合批为 1 个大 ROI 后，调用次数可从 ~12 次降至 2–3 次，预计在 DirectML 下压至 `<0.7s`。
3. **局内动画等待**：出牌计分（`4–10s`）、拉格升级全屏动画（`2.5–3.0s`）与关卡载入（`5–8s`）占整局墙钟时间 70% 以上，优先通过界面锚点轮询与帧指纹变化检测缩短空等。
4. **遥测诊断命令**：运行时写入 `<PI_USER_DATA_DIR>/debug/diag.jsonl`，可通过 `go run ./cmd/maasp dev diag --json` 查看。

---

## 4. 红藤秘弈专属容错护栏矩阵

下列护栏均已落地于 `internal/domain/scarletgambit/`（平台遥测位于 `internal/platform/diag.go`）与 `assets/resource/base/pipeline/domains/minigames/scarlet_gambit/`，并由 `tests/` 离线回归锁死：

| 风险场景                         | 落地机制                                                       | 行为与实现要点                                                                                                                                                                                                        |
| :------------------------------- | :------------------------------------------------------------- | :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **未知画面或卡死死循环**         | 状态恢复计数 + Pipeline `states_core.json` / `states_aux.json` | 有界恢复追踪，超上限干净退出并写入 `diag.jsonl`。                                                                                                                                                                     |
| **选关入场动画吞点击**           | `pre_delay` + 右侧面板 OCR 闭环确认                            | `SG_State_LevelSelect` 保留 `450ms` `pre_delay`，点击目标难度后 OCR 校验右侧面板 `Difficulty <Roman>`（最多重试 4 次），确认命中后才点击 `Begin`。                                                                    |
| **选牌未抬升 / 误触**            | 抬升带像素校验 + `Reset` 兜底                                  | 每张目标手牌点击后检测 `lift_y_range`（`[496, 530]`）白色像素确认抬升，必要时单击 `Reset` 重选，避免少选或错选后误点 `Play`。                                                                                         |
| **酒水全屏动画遮挡与误判**       | 商店重现轮询 + 严苛表头锚点                                    | 购买 Drink 后轮询等待 `Table Service` / `桌边服务` 重现再操作下一槽位；`HAND_TYPES_OVERLAY` 强制要求 `"Chips X Integrity"` / 无 `"Level"` 表头，彻底隔离升级动画。                                                    |
| **商店槽位类型混刷**             | 四槽动态分类                                                   | 不按 `slot_index` 写死商品种类；先查双语 `CatalogRegistry`，再联合稀有度字段与描述关键词动态区分 Informant / Drink / Wax Seal。                                                                                       |
| **10 张手牌重叠与 6 槽压缩面板** | 徽标优先 + 动态步进                                            | 手牌数优先读底部 `N/M` 徽标，超过 8 张按 `(total_w - card_w) / (N - 1)` 切分；左侧知情者槽位在 `220px` 固定容器内按 `min(44, span / max(1, N-1))` 计算，同时兼容常规 5 槽与 `02 阿芙` 6 槽。                          |
| **中文同形词与紧字距 OCR 噪点**  | NFKD + 空白归一化 + 描述消歧                                   | 复用平台 NFKD + 去空白归一化，并对近形词（如 `双射之冠` vs `双子之冠`）结合描述文本消歧。                                                                                                                             |
| **版本更新新增未知商店道具**     | 描述规则兜底估算价值                                           | 识别到未收录道具时不中断对局，按描述关键字兜底估算价值并可按配方补充到 `data/scarlet_gambit/`。                                                                                                                       |
| **误耗体力（`Free Time`）**      | 双层默认零体力护栏                                             | `assets/interface.json`（`SG_ClaimRewards: skip`）与 CLI/Action（`claim_rewards=False`）双重默认点击 `Skip and Exit` / `跳过并退出`；已领奖后双按钮界面通过 `post_claim_exit` `(471, 659)` 退出，不误点 `Try Again`。 |
| **后台非侵入 vs 线人拖拽冲突**   | 输入模式分级隔离                                               | 全流程默认 `SendMessageWithCursorPos` 保持后台不抢焦点；仅在显式开启 GUI 选项 `SG_ReorderInformants`（`reorder_informants=true`）时临时启用 `Seize` 拖拽，动作结束立即 `post_inactive()` 释放控制权。                 |
