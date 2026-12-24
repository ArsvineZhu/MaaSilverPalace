# MaaSilverPalace 编码与 Pipeline 规范

本规范以 [MaaFramework 6.0 协议](https://github.com/MaaXYZ/MaaFramework/blob/main/docs/zh_cn/3.1-%E4%BB%BB%E5%8A%A1%E6%B5%81%E6%B0%B4%E7%BA%BF%E5%8D%8F%E8%AE%AE.md) 为基石，全面吸收 [MaaEnd](https://github.com/MaaEnd/MaaEnd) 大规模社区协作沉淀的工程实践，结合《白银之城》（UE5）实机特性制定。

> 一句话总纲：**Pipeline 管流程，Go Agent 管难点。**

---

## 1. AI 辅助开发纪律

本仓库欢迎人类与 AI 协同开发，但每一处提交最终由人阅读、调试和维护：

- **禁止无截图、无界面上下文时直接编造 Pipeline**：编写任何识别节点前，必须确认真实游戏画面（`docs/captures/` 或现场截图）、精确 `roi`/模板图及跳转前后界面状态；缺少素材先补采，禁止靠猜测拼凑坐标和文案。
- **拒绝黑盒与过度封装**：不要把原本 5 个 Pipeline 节点就能讲清楚的 2D 菜单流程塞进几百行 Go 循环，更不要提交自己解释不清、无法在 MSE 中单步排查的改动。
- **在调试工具里逐节点验证**：Pipeline 改动优先在 **MaaSupport Extension (MSE)** 或 **MaaDebugger** 里逐节点跑通、确认识别框与跳转链路，不要只在 MXU 里盲跑一次就提交。

---

## 2. Pipeline 低代码规范

### 2.1 识别 → 操作 → 再识别

每一步操作必须建立在真实识别结果之上，并在操作后通过下一个识别节点确认画面变化：

- **推荐**：识别按钮 A → 点击按钮 A → 识别目标界面 B → 操作 B。
- **禁止**：识别首页一次 → 连续硬延迟盲点 A、盲点 B、盲点 C。

### 2.2 善用 `next` 轮询，禁止硬延迟、盲目重试与 `max_hit` 掩盖缺陷

MaaFramework 在未命中 `next` 中任意节点时会持续轮询，直到某节点命中或超时。多数界面切换、淡入动画都会在轮询中自然通过：

- **不要用大额 `post_delay`（如 `1500~4500ms`）换稳定**：加载快时白等、加载慢时照样超时；应让下一个识别节点或 `[JumpBack]` 加载等待节点承接画面变化。
- **不要用 `DirectHit` 破坏 `next` 轮询**：不要在动作后的 `next` 列表末尾塞入 `DirectHit` 抢跑，也不要用多层 `DirectHit + DoNothing` 套壳增加无意义时间线节点。
- **不要用 `max_hit` 或 `on_error` 掩盖识别失败**：节点死循环或超时通常是识别条件太窄、弹窗未覆盖或 ROI 偏移，应修根因；只有在确需防重入（如一次性前置子步骤）且经过验证时才使用 `max_hit`。
- **显式消除协议默认慢轮询**：MaaFramework 协议默认 `rate_limit = 1000ms`、`pre_delay = 200ms`、`post_delay = 200ms`。不需要等待的纯识别/高频过渡节点建议显式写 `0`，提升执行流畅度。

### 2.3 `wait_freezes` 精确用法

只在「画面未静止会导致误识别或误点击」时使用 `wait_freezes`：

- **`pre_wait_freezes` 必须显式指定 `target` 区域**：默认会退回 `reco.box`，但 `reco.box` 本身已经识别命中，对它比对会退化为纯延迟；`DirectHit` 或 `inverse: true` 节点 `reco.box` 为空，不写 `target` 会被静默跳过。
- **`post_wait_freezes` 仅紧跟实际动作（如 `Swipe` / `Scroll` 后接列表识别）**：禁止在 `"action": "DoNothing"` 节点上添加 `post_wait_freezes`。

### 2.4 处理弹窗、加载与分层场景跳转

好的流程把弹窗、加载与常见中间态视为正常分支，而非异常：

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

- 2D 常规跳转（大世界 ↔ ESC 菜单 ↔ 各日常/玩法界面）优先使用纯 Pipeline `[JumpBack]` 链完成；仅在跨复杂深层场景恢复且纯 Pipeline 覆盖不足时，才借助 `SP_AriadneGoto` 兜底。

### 2.5 分辨率、截图、颜色与目录约定

- **720p 基准**：所有 `roi`、`target`、`box` 与模板图均以 **1280×720** 为基准。截取模板或取色前，务必关闭 Windows Auto-HDR 与显卡滤镜（如 NVIDIA Freestyle）。
- **颜色匹配**：优先使用 HSV（`method: 40`）或灰度（`method: 6`），避免卡死精确 RGB 导致不同 GPU/色域下失效。
- **目录与文件边界**：
  - 资源目录禁止以下划线 `_` 开头（防 Android 打包工具遗漏）。
  - 管线 JSON 按分组子目录放置，单文件 `<= 350` LOC、`<= 20` 节点（`RG-01`/`RG-02`）；禁止重复节点 ID 与悬空 `next`/`on_error`（`RG-04`）。

### 2.6 OCR 与多语言覆盖层

- **`expected` 写完整文本**：不要随手写两个字的碎片。只有 OCR 引擎对特殊符号/百分号稳定度差时才允许截断，并在 `doc` 或 `$comment` 注明原文。
- **英文采用忽略大小写的宽松正则**：游戏英文标题常全大写且 OCR 词间空格不稳定，统一以 `(?i)` 开头并将空格写为 `\\s*`（如 `"(?i)Bounty\\s*Records"`），标点（撇号、点号、连字符、冒号）用 `.?` 容错。
- **宽度差异用 `roi_offset`**：当英/韩等语系文本更长时，优先通过 `roi_offset: [dx, dy, dw, dh]` 扩宽（注意第三项 `dw` 是**宽度增量**而非右边界）。
- **语系覆盖层约束（`RG-03`）**：`assets/resource/{zh_cn,en_us}/pipeline/` 仅允许覆写 `recognition`、`focus`、`$comment`，且必须与 `base` 保持相同 `roi`。

---

## 3. Go Agent（Custom 组件）规范

### 3.1 职责收敛（四大核心）

Go Custom 仅承担 Pipeline 无法胜任的高频实时与算法逻辑：
1. **3C 空间导航与镜头控制**（`internal/c3`、`internal/vision`）
2. **高频实时战斗内核**（QTE 化解/闪避/处决、阵容识别、双段大招与简化优先协同）
3. **咖啡工坊局内多单配料识别与 QTE**（`internal/domain/coffeehouse`）
4. **红藤秘弈牌局状态识别与组合搜索**（`internal/domain/scarletgambit`）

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

### 3.3 结构化诊断可观测性

所有核心 `CustomAction` 必须通过 `diag.Emit(domain, event, fields)` 输出关键状态转移、识别分值、点击/按键决策与退出原因，使 `dist/gui/debug/diag.jsonl` 可直接复盘问题，杜绝静默黑盒。

### 3.4 五层单向 DAG 与零 CGO 门禁

全仓依赖严格向下：`L0 contract/config/platform ← L1 vision/c3 ← L2 ariadne ← L3 domain/* ← L4 catalog/host/cli ← L5 cmd/* + tools/*`，`L3` 兄弟域零横向导入，零 CGO（`CGO_ENABLED=0`），单 `.go` 文件 `<= 700` LOC。详细规则索引见 [docs/architecture/principles.md](architecture/principles.md)。

---

## 4. 调试与热重载工作流

```bash
# 1. 一键装配 dist/gui/ 热开发工作区（自动挂接 resource/data/locales 链接）
uv run setup-workspace

# 2. 仅修改 Pipeline JSON：在 MSE / MaaDebugger 中重载资源即可，无需重编译 Go

# 3. 修改 Go 代码或 interface.json：重新执行 setup-workspace 增量重编 maasp.exe（已缓存的 MXU/MaaFW 会自动跳过下载）
uv run setup-workspace

# 4. 提交前按需校验
uv run python scripts/verify_repo.py contracts archgate resgate schemas pipelines
uv run python scripts/verify_repo.py lint tests loc
```

---

## 5. 游戏安全红线与提交规范

- **资产保护红线**：`1280×720` 右上角 `280×65` 为充值 `+` 硬禁点区；凡消耗体力/空闲行程/银币/礼物的任务在 `interface.json` 必须默认不勾选（`default_check: false`），CLI 默认零消耗。
- **中文提交规范**：所有提交信息统一使用 `<type>(<scope>): <中文摘要>`（`feat`/`fix`/`refactor`/`perf`/`docs`/`test`/`chore`）。
