# MaaSilverPalace 平台性能画像与容错架构

本文汇总 MaaSilverPalace 在纯 Go (`CGO_ENABLED=0`) + MaaFramework 6.0 (`1280×720` 基准空间) 下的 OCR 与纯 Go 算子延迟画像、零拷贝内存策略及防卡死/安全护栏设计。

## 1. 视觉与推理算子延迟画像

| 算子 / 模型 | 执行后端 | 典型耗时 (`1280×720`) | 适用场景与选型结论 |
| :--- | :--- | ---: | :--- |
| `Session.Capture` (`CacheImageInto`) | `purego` 原地复用缓冲 | `< 0.4 ms`（拷贝开销） | 复用单个 `*image.RGBA`（`3.69 MB`），消除 25 Hz 循环下 ~90 MB/s GC 抖动 |
| `vision.ComputeFingerprint` (`32×18`) | 纯 Go 亮度降采样 | `< 0.15 ms` | 静止帧与过场黑屏（`blank_luma_max = 8.0`）快速去重门控 |
| `vision.CorrelateHSV2D` (`18×8` 直方图) | 纯 Go 零分配直方图 | `< 0.8 ms` | 咖啡工坊订单槽配料色域匹配、小地图与技能槽状态门控 |
| `vision.MatchTemplateNCC`（积分图 + 掩码） | 纯 Go 积分图 `TM_CCOEFF_NORMED` | `1.2 – 4.5 ms` | 咖啡工坊无 OCR 配料网格、悬赏线索准星、大世界菱形信标追踪 |
| `ppocr_v6/small`（单局部 ROI） | MaaFramework ONNX (CPU) | `p50 ~70 ms` | 极小碎片 ROI 串行识别（免去 GPU 单次 ~215 ms 派发开销） |
| `ppocr_v6/small`（全帧 / 合批多行 ROI） | MaaFramework ONNX (DirectML) | `p50 ~400 ms` (`4.4×` 于 CPU) | 红藤秘弈商店多槽词条、大面板多行文本合批识别 |

## 2. 核心性能优化准则

1. **零 OCR 前置门控优先**：高频循环（25 Hz `CombatKernel`、咖啡工坊制作与 QTE、小地图视锥方位角检测）100% 采用纯 Go 像素/积分图 NCC/HSV/连通域算子，禁止在热循环内调用 ONNX OCR。
2. **Ariadne 双速观测（Two-Speed `Observe`）**：`ariadne.Router.Observe` 先探测已知锚点的局部小 ROI，仅当全部局部锚点未命中且非黑屏加载帧时才回退全屏合批扫描，大幅降低跨场景跳转耗时。
3. **同区域合批 OCR + 坐标反拆**：在红藤秘弈面板与商店界面，一次扫描合批区域后在 Go 内存中按边界框 `(X, Y, W, H)` 归属到槽位，避免对 10+ 个小框逐个发起 IPC 识别请求。
4. **帧缓冲复用纪律**：所有只读识别直接消费 `Session.Capture()` 返回的复用缓冲；仅需跨帧对比（如 `UnstuckSkill` 前后位移差分）时才调用 `vision.CloneRGBA`。

## 3. 结构化诊断与防卡死护栏

- **有界重试与自动脱困**：`Ariadne` 路由受 `edge_retry_limit`、`stuck_frame_limit`、`max_route_steps` 与 `esc_unwind_max_steps` 四重上界保护；3D 寻路连续帧指纹静止超过 `stuck_streak_limit` 时自动触发 `UnstuckSkill` 横移/跳跃脱困。
- **环形 JSONL 诊断流（`DiagStream`）**：所有路由跃迁、预检告警（Auto-HDR / 窗口遮挡）、红线拦截与求解器决策统一写入 `<PI_USER_DATA_DIR>/debug/diag.jsonl`（按 `max_stream_bytes` 自动轮转备份），可通过 `maasp dev diag --json` 即时检索。
