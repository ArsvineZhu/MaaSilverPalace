# MaaSilverPalace 平台性能画像与通用容错架构

本文汇总 MaaSilverPalace (MaaSP) 平台层在 `maafw==6.0.0`（Python 3.14.11、Windows 10/11、`1280×720` 归一化帧）上的 OCR 推理基准、通用性能瓶颈分类、跨模块优化杠杆与标准防卡死/安全护栏架构。

具体玩法域的离线回放基准、求解器微基准与专属护栏，请查阅 `docs/domains/` 下对应域的 `performance.md`。

---

## 1. 平台 OCR 推理基准（CPU vs DirectML）

基于 24 帧 `1280×720` 实机全图与 74 个局部 HUD ROI 实测（`maafw==6.0.0`、`MaaCommonAssets` ONNX 模型）：

| OCR 模型 | 推理后端 | 冷启动 (ms) | 全帧 `p50 / p95` (ms) | 单 ROI `p50 / p95` (ms) | 平台选型结论 |
| :--- | :--- | ---: | ---: | ---: | :--- |
| `ppocr_v4/en_us` | CPU | 2115.5 | 1600.7 / 3841.5 | 61.4 / 675.7 | 仅英文（中文 0/8）；英文数字与符号易漏首字或 `0`/`O` 混淆 |
| `ppocr_v4/en_us` | DirectML | 2799.1 | 313.2 / 548.3 | 148.1 / 299.5 | 全帧提速 `5.1×`，单小 ROI 反而受 GPU 调度开销拖慢 |
| `ppocr_v6/small` | CPU | 2068.5 | 1758.9 / 2260.3 | 69.8 / 1086.1 | 双语全覆盖（简中 8/8 精确、英文 HUD 优于 `v4/en_us`），适合极碎小 ROI 串行场景 |
| **`ppocr_v6/small`** | **DirectML** | 3012.2 | **399.6 / 676.0** | 215.1 / 445.4 | **全帧比 CPU 快 `4.4×`**；大区域/多行文本收益显著，是双语默认模型 |

---

## 2. 平台级瓶颈分类

1. **碎片化小 ROI 串行 OCR 放大 GPU 调度开销**：
   - DirectML 每次 `run_recognition_direct` 存在约 `~215ms` 的固定 GPU 上传与派发延迟。
   - 若单帧被拆成 10+ 个极小单行 ROI 逐个送入 OCR，DirectML 反而可能慢于 CPU；而合并为 1–3 个较大 ROI（或整块多行文本区）时，DirectML 可稳定释放 `2×–4.4×` 加速。
2. **ONNX 首帧冷启动尖峰（`~2.0–3.0s` 模型加载，端到端首帧可达 `6.5–10.0s`）**：
   - 首次调用 OCR 时 ONNX Runtime 执行图优化与显存/内存初始化，仅影响进程生命周期中的第一次识别，后续常驻 `Resource` / `AgentServer` 复用。
3. **固定长延时 vs 实机动画波动**：
   - 游戏界面切换、结算动画与关卡载入往往占实机墙钟时间 70% 以上。硬编码长 `sleep` 既拖慢吞吐又无法适配帧率波动；过短则会触发误分类或动画期间吞点击。

---

## 3. 通用性能优化杠杆

| 优先级 | 优化方向 | 机制与适用场景 |
| :--- | :--- | :--- |
| **P0** | **同区域合批 OCR + 边界框反拆** | 将空间相邻的 HUD 字段或列表条目合并为 1 个较大 ROI，一次 OCR 后按返回框坐标 `(x, y, w, h)` 映射回各字段，大幅削减推理次数并释放 DirectML 并行优势。 |
| **P1** | **按负载选择执行提供程序（`--ep`）** | 密集小 ROI 未合批前优先使用 CPU 避免 GPU 派发叠加；合批后或大面积多行文本场景优先使用 `directml`（或 `auto`）。 |
| **P1** | **廉价视觉特征前置门控** | 在触发 OCR 之前，先用毫秒级 OpenCV 特征（关键区域色域分布、亮度密度、边缘模板或轻量 `TemplateMatch`）快速筛除无关状态，避免全屏盲扫。 |
| **P2** | **帧指纹去重与事件轮询** | 基于降采样帧指纹检测画面是否变化：静止帧或已知过渡动画期间跳过重复全量 OCR，界面锚点一出现立即响应，取代固定长 `sleep`。 |
| **P2** | **遥测基线纳入回归** | 每次视觉或状态机改动后导出 `RunTelemetry` JSON 与离线基准 `p50`/`p95`，持续监控单步耗时与未知重试次数回退。 |

---

## 4. 平台通用健壮性与安全护栏架构

以下机制作为 L0（`src/maasp/platform/`）通用原语提供给所有上层模块复用：

### 4.1 有界防卡死状态机（`StuckStateTracker`）
- **输入**：每次轮询观测 `(state, frame_fp)` 及可选 `animating: bool` 标记。
- **判定契约**：返回 `StuckDecision(status="ok" | "recover" | "abort", repeats, reason)`：
  - 连续同一 `(state, frame_fp)` 达到 `warn_threshold`（默认 `4`，加载/动画态自动翻倍）触发有界恢复 `recover`（如关闭杂散浮层、重采样确认）。
  - 达到上限 `max_repeats`（默认 `8`，动画态翻倍）或连续 `unknown` 达到 `max_unknown_retries`（默认 `12`）时返回 `abort`，干净终止任务并保留诊断现场，杜绝死循环。

### 4.2 轻量级阶段遥测（`RunTelemetry`）
- 统一采集各识别、决策与动作阶段的毫秒耗时分布（`count`、`total_ms`、`mean_ms`、`p50_ms`、`p95_ms`、`max_ms`），同时统计 `total_nodes`、`state_counts`、`unknown_state_retries` 与 `stuck_recoveries`。
- 支持终端紧凑摘要输出与 JSON 落盘，供离线批量回放与实机长跑分析。

### 4.3 跨模块安全不变量矩阵

| 风险类别 | 平台标准防线 | 实施位置 |
| :--- | :--- | :--- |
| **误耗体力或付费资源** | 默认零消耗双层锁：所有消耗体力（`Free Time` / `空闲行程`）或付费货币的动作默认关闭，仅当用户显式开启才放行 | `assets/interface.json` 选项默认值 + 执行层开关 |
| **后台非侵入 vs 前台操作冲突** | 输入模式分级：默认 `SendMessageWithCursorPos` 后台执行；仅在需要滚轮、拖拽或 3D 操控的受限步骤临时启用 `Seize`，结束后立即 `post_inactive()` | Win32 控制器工厂与 `assets/interface.json` 双控制器配置 |
| **双语 OCR 粘连与变音噪点** | 全平台统一执行 NFKD 变音剥离、空白折叠与小写归一化，兼容 `ppocr_v6/small` 在紧字距与多语种字符集下的输出波动 | OCR 文本匹配器与 `ui_layout.json` 双语锚点 |
| **常驻 IPC 进程状态串扰** | 入口节点强制读取 `pipeline_override` 参数并执行 `session.reset()`，保证多次 GUI 任务运行完全隔离 | `agent/main.py` 与各模块入口节点 |
| **离线回归缺失导致的线上退化** | 借助 `CustomController` 内存帧回放与分层 `pytest` marker（`unit`/`schema`/`ocr`/`slow`），将实机故障帧固化进 CI 门禁 | `scripts/verify_repo.py` 与 `tests/` |
