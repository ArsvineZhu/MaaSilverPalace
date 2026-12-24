# MaaSilverPalace (MaaSP) 开发与协作指南

**MaaSilverPalace** 是基于 [MaaFramework 6.0](https://github.com/MaaXYZ/MaaFramework) 与纯 Go（`CGO_ENABLED=0`，`maa-framework-go/v4` `purego` FFI）构建的《白银之城》（Silver Palace）跨平台自动化工具。

核心原则遵循 MAA / MaaEnd 生态第一性设计：**Pipeline 管流程，Go Agent 管难点。**
- **Pipeline（`assets/resource/base/pipeline/`）**：负责所有 2D 界面跳转、菜单选关、弹窗确认、加载等待与领奖结算，保证在 MaaSupport Extension (MSE) 与 MaaDebugger 中节点时间线、识别框和报错路径完全透明，支持热重载免编译。
- **Go Agent（`internal/`）**：仅承载 Pipeline 难以表达的高频实时或算法逻辑——**3C 空间导航与镜头控制、实时战斗内核、咖啡工坊局内多单配料与 QTE、红藤秘弈打牌决策**，以及少量必要的底层辅助组件。
- **项目接口（`assets/interface.json` + `assets/locales/`）**：声明任务列表、选项、多平台控制器、多渠道资源包（官服 / B 服 / 国际服）与纯 Go Agent 入口（`agent/maasp`）。

规则全集见 [docs/coding-standards.md](docs/coding-standards.md)，按任务场景加载对应 Skill：
- 编写或修改 Pipeline JSON：读 [.agents/skills/pipeline-guide/SKILL.md](.agents/skills/pipeline-guide/SKILL.md)
- 编写或修改 Go Custom / Agent 代码：读 [.agents/skills/go-agent-guide/SKILL.md](.agents/skills/go-agent-guide/SKILL.md)

## 核心生态约定（避免脱离 MAA 用意）

1. **识别 → 操作 → 再识别**：每步操作都基于识别，点完后通过下一节点识别确认界面已变化，禁止“一次识别连点多处”或假设点击一定生效。
2. **禁止无上下文凭空编造 Pipeline**：编写或修改任何识别节点前，必须查看真实游戏截图（`docs/captures/` 或实机抓帧）、确认 `roi` / 模板图与界面跳转关系；缺图缺 `roi` 时先补采，绝不臆造坐标或识别词。
3. **善用 `next` 轮询与 `wait_freezes`，拒绝硬延迟与盲目 `max_hit`**：
   - `next` 列表本身就是持续轮询，正常等待转场应通过目标界面识别或 `[JumpBack]` 加载/弹窗节点过关，不要靠堆砌 `post_delay: 2000~4500` 或盲目加 `max_hit` / `on_error` 掩盖识别缺陷。
   - 不需要等待的纯识别/跳转节点显式设置 `rate_limit` / `pre_delay` / `post_delay` 为 `0`（协议默认 `rate_limit=1000ms`、`pre/post_delay=200ms`）；禁止在 `DoNothing` 节点加 `post_wait_freezes`，`pre_wait_freezes` 必须显式指定 `target`。
   - 避免多层 `DirectHit + DoNothing` 空壳嵌套和在动作后混入 `DirectHit` 破坏 `next` 轮询。
4. **720p 基准与 OCR / 资源规范**：
   - 所有坐标、ROI、模板图统一以 **1280×720** 为基准（关闭 HDR 与画面滤镜截取无损原图）；资源子目录名禁止以 `_` 开头（防 Android 打包遗漏）。
   - OCR `expected` 写完整文本，仅在识别不稳定时截断并注释原文；英文条目写成 `(?i)` 开头、空格用 `\\s*` 的宽松正则；多语言宽度变化优先用 `roi_offset` 放宽。
   - 语系覆盖层（`assets/resource/{zh_cn,en_us}/`）仅覆写 `recognition` / `focus` / `$comment` 并保持与 `base` 一致的 `roi`。
5. **Go Custom 句柄安全与可观测性**：
   - 遵循 `maa-framework-go v4` 借用视图规范：所有注册类型必须在定义文件加编译期接口断言（`var _ maa.CustomActionRunner = (*...)(nil)`），`GetController()`/`GetResource()` 仅经 `internal/platform/session.go` 单次获取，未命中识别返回 `nil, false`。
   - `vision`/`c3`/`ariadne`/`domain/*` 严禁裸起 `go func()`（防跨协程触发 Agent IPC 响应错位）；所有核心 `CustomAction` 必须输出关键状态、识别分值与决策的 `diag.Emit` 结构化日志。
   - 严守五层单向依赖 DAG（`L0 contract/config/platform ← L1 vision/c3 ← L2 ariadne ← L3 domain/* ← L4 catalog/host/cli ← L5 cmd/* + tools/*`）、零 CGO（`CGO_ENABLED=0`）与单文件 `<= 700` LOC（细则见 [docs/architecture/principles.md](docs/architecture/principles.md)）。

## 游戏安全红线与协作规范

- **严禁误触付费与右上角 `+` 充值区**：`1280×720` 右上角 `280×65` 为 `Session` 级硬禁点区；涉及消耗体力/银币/礼物的任务默认关闭（`default_check: false`），CLI 默认零消耗保护。
- **读写分离与输入策略**：只读资产走安装目录，日志/诊断/标定缓存走 `PI_USER_DATA_DIR`；PC 端专注前台稳定执行，虚拟手柄（ViGEmBus）为可选加速后端（默认关闭，默认键鼠走视线协同 8 弦对齐），重型 ONNX 视觉模型作按需扩展包。
- **中文提交规范**：提交信息统一采用 `<type>(<scope>): <中文摘要>`（`feat`/`fix`/`refactor`/`perf`/`docs`/`test`/`chore`），直述具体改动。
- **先在 MSE / 本地热工作区验证**：用 `uv run setup-workspace` 部署 `dist/gui/` 并结合 MaaSupport Extension 逐节点调试，不把未经实机验证的改动写成通过。

## 常用开发与验收命令

```bash
uv run setup-workspace                                          # 一键部署 dist/gui/ 热重载本地工作区（--launch 可直接启动）
uv run python scripts/verify_repo.py contracts archgate resgate # 契约零漂移 + AG-01..08 + RG-01..04
uv run python scripts/verify_repo.py schemas pipelines          # JSON Schema + 全量 Pipeline DAG 校验
uv run python scripts/verify_repo.py lint build                 # gofmt/vet/golangci-lint + ruff/pyright + 三平台零 CGO 编译
uv run python scripts/verify_repo.py tests loc                  # Go 单元 + MaaFramework 6.0 C++ 引擎集成测试 + 15%~20% 测试占比
uv run python scripts/verify_repo.py --final                    # 发版/合入前全仓终态验收
```

文档索引见 [docs/INDEX.md](docs/INDEX.md)，工程避坑手册见 [docs/playbook/PLAYBOOK.md](docs/playbook/PLAYBOOK.md)，拓扑统计见 [ARCHITECTURE_MAP.md](ARCHITECTURE_MAP.md)。
