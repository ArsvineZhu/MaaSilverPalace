# MaaSilverPalace 编码与 Pipeline 规范

本规范以 [MaaFramework 6.0 协议](https://github.com/MaaXYZ/MaaFramework/blob/main/docs/zh_cn/3.1-%E4%BB%BB%E5%8A%A1%E6%B5%81%E6%B0%B4%E7%BA%BF%E5%8D%8F%E8%AE%AE.md) 为基石，吸收 [MaaEnd](https://github.com/MaaEnd/MaaEnd) 大规模社区协作沉淀的工程实践，结合《白银之城》（UE5）实机特性制定。

> 一句话总纲：**Pipeline 管流程，原生算法核管难点（按问题本质合理选用 Pipeline JSON、Go 或 C++/ONNX）。**

---

## 1. 开发与可观测纪律

本仓库欢迎人类与 AI 协同开发，核心标准是结构清晰、可直接调试、事实可验证：

- **严禁脱离实机瞎编**：任何 Pipeline JSON 的 `expected`、坐标、`roi`、阈值，以及 Go 中的游戏识别/交互参数，必须先在《白银之城》实机或真实截图（`docs/captures/` / 实机抓帧）中观测测量后再写；缺图缺数据时先补采，禁止凭经验或参照其他游戏猜词猜数。
- **非术语全面中文化（方便国内 MAA 开发者）**：所有 Go 代码注释、Pipeline JSON `doc` / `focus`、配置说明，以及非通用技术缩略语（仅保留 `OCR`、`ROI`、`QTE`、`HSV`、`NCC`、`3C`、`FFI`、`IPC`、`DAG` 等通用技术缩略语）的节点命名与描述，统一优先使用简洁直观的**中文**。
- **拒绝黑盒与过度封装**：不要把原本几个 Pipeline 节点就能讲清楚的 2D 菜单流程塞进 Go 状态机；2D 界面跳转与结算流程应完整暴露在 Pipeline JSON 节点图中，便于单步排查。
- **全链路可观测**：每个新建或调整的 Pipeline 节点优先补充简洁中文 `"doc"` 说明（仅关键里程碑节点挂中文 `focus`），联调时结合 `maafw.log`、MSE / MaaDebugger 与 `diag.jsonl` 确认识别框和跳转链路。

---

## 2. Pipeline 低代码规范

### 2.1 识别 → 操作 → 再识别

每一步操作必须建立在真实识别结果之上，并在操作后通过下一个识别节点确认画面变化：

- **推荐**：识别按钮 A → 点击按钮 A → 识别目标界面 B → 操作 B。
- **禁止**：识别首页一次 → 连续硬延迟盲点 A、盲点 B、盲点 C。

### 2.2 善用 `next` 轮询，禁止硬延迟、盲目重试与 `max_hit` 掩盖缺陷

MaaFramework 在未命中 `next` 中任意节点时会持续轮询，直到某节点命中或超时。多数界面切换、淡入动画都会在轮询中自然通过：

- **不要用大额 `post_delay`（如 `1500~4500ms`）换稳定**：加载快时白等、加载慢时照样超时；应让下一个识别节点或 `[JumpBack]` 加载等待节点承接画面变化。
- **不要用 `DirectHit` 破坏 `next` 轮询**：不要在动作后的 `next` 列表末尾塞入 `DirectHit` 抢跑，优先使用 `And` / `Or` 组合识别减少无意义的 `DirectHit + DoNothing` 套壳节点。
- **不要用 `max_hit` 或 `on_error` 掩盖识别失败**：节点死循环或超时通常是识别条件太窄、弹窗未覆盖或 ROI 偏移，应修根因；只有在确需防重入（如一次性前置子步骤）且经过验证时才使用 `max_hit`。
- **显式消除协议默认慢轮询**：MaaFramework 协议默认 `rate_limit = 1000ms`、`pre_delay = 200ms`、`post_delay = 200ms`。不需要等待的纯识别/高频过渡节点建议显式写 `0`，提升执行流畅度。

### 2.3 `wait_freezes` 精确用法

只在「画面未静止会导致误识别或误点击」时使用 `wait_freezes`：

- **`pre_wait_freezes` 必须显式指定 `target` 区域**：默认会退回 `reco.box`，但 `reco.box` 本身已经识别命中，对它比对会退化为纯延迟；`DirectHit` 或 `inverse: true` 节点 `reco.box` 为空，不写 `target` 会被静默跳过。
- **`post_wait_freezes` 仅紧跟实际动作（如 `Swipe` / `Scroll` 后接列表识别）**：禁止在 `"action": "DoNothing"` 节点上添加 `post_wait_freezes`。

### 2.4 处理弹窗、加载与分层场景跳转

好的流程把弹窗、加载与常见中间态视为正常分支，而非异常（可参考 MaaEnd `SceneManager` 双层门面，在 `navigation/scene/` 下通过 `SP_Scene_*` 与 `__ScenePrivate*` 组合挂载）：

```json
{
  "SP_ExampleTask": {
    "next": [
      "SP_Example_TargetReady",
      "[JumpBack]SP_Example_ClickEntry",
      "[JumpBack]SP_EscMenu_FromMainWorld",
      "[JumpBack]SP_Overlay_Dismiss",
      "[JumpBack]SP_StartGame_WaitLoading"
    ]
  }
}
```

- 2D 常规跳转（大世界 ↔ ESC 菜单 ↔ 各日常/玩法界面）优先使用纯 Pipeline `[JumpBack]` / `[Anchor]` 链完成；仅在跨复杂深层场景或 3D 接近边时，才借助 `SP_AriadneGoto`。

### 2.5 分辨率、截图、颜色与目录约定

- **720p 基准**：所有 `roi`、`target`、`box` 与模板图均以 **1280×720** 为基准。截取模板或取色前，务必关闭 Windows Auto-HDR 与显卡滤镜（如 NVIDIA Freestyle）。
- **颜色匹配**：优先使用 HSV（`method: 40`）或灰度（`method: 6`），避免卡死精确 RGB 导致不同 GPU/色域下失效。
- **目录与图完整性**：
  - 资源目录禁止以下划线 `_` 开头（防 Android 打包工具遗漏）。
  - 管线 JSON 按分组子目录放置（`RG-02`）；禁止重复节点 ID 与悬空 `next`/`on_error`/`[Anchor]`（`RG-04`），不设机械的行数或节点数硬上限。

### 2.6 OCR 与可选语系覆盖层

- **`expected` 写完整文本**：不要随手写两个字的碎片。只有 OCR 引擎对特殊符号/百分号稳定度差时才允许截断，并在 `doc` 注明原文。
- **英文采用忽略大小写的宽松正则**：游戏英文标题常全大写且 OCR 词间空格不稳定，统一以 `(?i)` 开头并将空格写为 `\\s*`（如 `"(?i)Bounty\\s*Records"`），标点（撇号、点号、连字符、冒号）用 `.?` 容错。
- **宽度差异用 `roi_offset`**：当其他语系文本更长时，优先通过 `roi_offset: [dx, dy, dw, dh]` 扩宽（注意第三项 `dw` 是**宽度增量**而非右边界）。
- **语系覆盖层按需可选**：`assets/resource/<locale>/pipeline/` 仅为有需要的语系提供增量覆盖，保持与 `base` 一致的 `roi`，不强制为所有文件维持多语系空壳镜像。

---

## 3. Agent（Custom 组件）与原生算法核规范

### 3.1 职责收敛（核心算法与实时控制）

Agent / 原生代码仅承担 Pipeline 无法胜任的高频实时或算法逻辑：
1. **3C 空间导航与镜头控制**（`internal/c3`、`internal/vision`、`internal/ariadne`）
2. **高频实时战斗内核**（QTE 化解/闪避/处决、雷达锁敌、切人/双段大招）
3. **咖啡工坊局内多单配料识别与 QTE**（`internal/domain/coffeehouse`）
4. **红藤秘弈牌局状态识别与组合搜索**（`internal/domain/scarletgambit`）
5. **极薄且无法用 Pipeline 表达的原子原语**（如悬赏线索准星、希尔伯特室内穿门、同谋礼物稀有度槽位挑选、商港预算守卫）

禁止在 Go 中重新实现本可用纯 Pipeline 表达的菜单跳转、大厅选关、弹窗点击与静态领奖流程。

### 3.2 借用句柄生命周期与并发铁律（`maa-framework-go v4`）

`CustomAction.Run` / `CustomRecognition.Run` 与 EventSink 回调收到的 `*maa.Context`、`*maa.Tasker`、`*maa.Controller`、`*maa.Resource` 均为**借用视图**：

- **仅在当前回调内使用**：严禁保存到包级变量、跨回调结构体或后台 goroutine 中。
- **单次获取向下传递（`AG-03`）**：`GetController()` 与 `GetResource()` 全仓仅限 `internal/platform/session.go` 入口调用一次并判空，防止重复调用销毁前序句柄导致释放后使用（UAF）。
- **禁止在 `vision`/`c3`/`ariadne`/`domain/*` 裸起 `go func()`（`AG-04`）**：跨协程并发访问 MaaFramework Agent IPC `Transceiver` 会导致响应包错位死锁。
- **编译期接口断言**：每个 Custom 类型必须在其定义文件中显式声明：
  ```go
  var _ maa.CustomActionRunner      = (*MyAction)(nil)
  var _ maa.CustomRecognitionRunner = (*MyRecog)(nil)
  ```
- **识别未命中返回 `nil, false`**：除非明确需要写入诊断 `Detail`，未命中时不要构造非空 `CustomRecognitionResult`。

### 3.3 结构化诊断与耗时遥测

所有核心 `CustomAction` 必须通过 `diag.Emit(domain, event, fields)` 输出关键状态转移、识别分值、点击/按键决策、耗时埋点与退出原因，使 `dist/gui/debug/diag.jsonl` 可直接复盘问题与剖析性能瓶颈。

### 3.4 五层单向 DAG 与按需技术选型

全仓 Go 依赖保持严格向下：`L0 contract/config/platform ← L1 vision/c3 ← L2 ariadne ← L3 domain/* ← L4 catalog/host/cli ← L5 cmd/* + tools/*`（`AG-01`），`L3` 兄弟域零横向导入。默认构建可使用 `CGO_ENABLED=0` 简化跨平台产物，但不将纯 Go 设为教条——若某个视觉或推理问题适合原生 C++/ONNX（如 MaaFramework 原生 `NeuralNetworkDetect` / `FeatureMatch` 或独立推理组件），可按问题本质合理选用。详细规则见 [docs/architecture/principles.md](architecture/principles.md)。

---

## 4. 调试与热重载工作流

```bash
# 1. 一键装配 dist/gui/ 热开发工作区（自动挂接 resource/data/locales 链接）
uv run setup-workspace

# 2. 仅修改 Pipeline JSON：在本地热工作区或 MSE / MaaDebugger 中重载资源即可，无需重编译

# 3. 修改 Go 代码或 interface.json：重新执行 setup-workspace 增量重编 maasp.exe
uv run setup-workspace

# 4. 提交前按需校验
uv run python scripts/verify_repo.py contracts archgate resgate schemas pipelines
uv run python scripts/verify_repo.py lint build tests
```

---

## 5. 游戏安全红线与提交规范

- **唯一游戏安全红线：不付费，不抽卡**：严禁触发任何真钱充值、直购礼包、`哲石`/`¥` 消费或抽卡/唤灵/招募操作；`1280×720` 右上角 `280×65` 为硬禁点区。体力/空闲行程恢复与商店兑换等常规玩法支持用户可控配置，且在 `interface.json` 默认关闭/不消耗（`default_check: false` / `"none"`）。
- **中文提交规范**：所有提交信息统一使用 `<type>(<scope>): <中文摘要>`（`feat`/`fix`/`refactor`/`perf`/`docs`/`test`/`chore`）。
