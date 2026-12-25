# MaaSilverPalace (MaaSP) 开发与协作指南

**MaaSilverPalace** 是基于 [MaaFramework 6.0](https://github.com/MaaXYZ/MaaFramework) 与跨平台原生 Agent（默认 Go `maa-framework-go/v4`，按需兼容 C++/ONNX 推理）构建的《白银之城》（Silver Palace）自动化工具。

核心原则遵循 MAA / MaaEnd 生态第一性设计：**Pipeline 管流程，原生算法核管难点（按问题本质合理选用 Pipeline JSON、Go 或 C++/ONNX）。**
- **Pipeline（`assets/resource/base/pipeline/`）**：负责所有 2D 界面跳转、菜单选关、弹窗确认、加载等待与领奖结算，确保节点时间线、识别框和报错路径在 `maafw.log`、MSE 与 MaaDebugger 中完全透明，支持热重载免编译。
- **Agent / 原生算法核（`internal/`）**：仅承载 Pipeline 难以表达的高频实时或算法逻辑——**3C 空间导航与镜头控制、实时战斗内核、咖啡工坊局内多单配料与 QTE、红藤秘弈打牌决策**，以及少量必要的底层辅助组件。
- **项目接口（`assets/interface.json` + `assets/locales/`）**：声明任务列表、选项、多平台控制器、多渠道资源包与 Agent 入口（`agent/maasp`）。

规则全集见 [docs/coding-standards.md](docs/coding-standards.md)，按任务场景加载对应 Skill：
- 编写或修改 Pipeline JSON：读 [.agents/skills/pipeline-guide/SKILL.md](.agents/skills/pipeline-guide/SKILL.md)
- 编写或修改 Go Custom / Agent 代码：读 [.agents/skills/go-agent-guide/SKILL.md](.agents/skills/go-agent-guide/SKILL.md)

## 核心生态约定（避免脱离 MAA 用意）

1. **识别 → 操作 → 再识别**：每步操作都基于识别，点完后通过下一节点识别确认界面已变化，禁止“一次识别连点多处”或假设点击一定生效。
2. **代码库只反映当前与未来，历史由 `git` 记录**：仓库仅保留当前真实架构与未来演进规划，严禁保留历史兼容壳、废弃过渡参数、旧计划或旧文案残留，过往历史统一由 `git` 记录。
3. **严禁脱离实机瞎编**：任何 Pipeline JSON 的 `expected`、坐标、`roi`、阈值，以及 Go 中的游戏识别/交互参数，必须先在《白银之城》实机或真实截图（`docs/captures/` / 实机抓帧）中观测测量后再写；缺图缺数据时先补采，禁止凭经验或参照其他游戏猜词猜数。
4. **非术语全面中文化（方便国内 MAA 开发者）**：所有 Go 代码注释、Pipeline JSON `doc` / `focus`、配置说明，以及非通用技术缩略语（仅保留 `OCR`、`ROI`、`QTE`、`HSV`、`NCC`、`3C`、`FFI`、`IPC`、`DAG` 等通用技术缩略语）的节点命名与描述，统一优先使用简洁直观的**中文**。
5. **善用 `next` 轮询、`[JumpBack]`/`[Anchor]` 与 `wait_freezes`，拒绝硬延迟**：
   - `next` 列表本身就是持续轮询，正常等待转场应通过目标界面识别或 `[JumpBack]` 加载/弹窗节点过关，不要靠堆砌 `post_delay: 2000~4500` 或盲目加 `max_hit` / `on_error` 掩盖识别缺陷。
   - 不需要等待的纯识别/跳转节点显式设置 `rate_limit` / `pre_delay` / `post_delay` 为 `0`；禁止在 `DoNothing` 节点加 `post_wait_freezes`，`pre_wait_freezes` 必须显式指定 `target`。
   - 优先使用 `And` / `Or` 组合识别与 `doc` 说明，避免多层 `DirectHit + DoNothing` 空壳嵌套和在动作后混入 `DirectHit` 破坏 `next` 轮询。
6. **720p 基准与 OCR / 可选语系覆盖层**：
   - 所有坐标、ROI、模板图统一以 **1280×720** 为基准（关闭 HDR 与画面滤镜截取无损原图）；资源子目录名禁止以 `_` 开头。
   - OCR `expected` 写完整文本，仅在识别不稳定时截断并注释原文；英文条目写成 `(?i)` 开头、空格用 `\\s*` 的宽松正则；多语言宽度变化优先用 `roi_offset` 放宽。
   - 语系覆盖层（`assets/resource/<locale>/`）按需可选配置，保持与 `base` 一致的 `roi`，不强制多语系镜像空壳。
7. **Agent 句柄安全、单向架构与可观测性**：
   - 遵循 `maa-framework-go v4` 借用视图规范：所有注册类型必须在定义文件加编译期接口断言（`var _ maa.CustomActionRunner = (*...)(nil)`），`GetController()`/`GetResource()` 仅经 `internal/platform/session.go` 单次获取，未命中识别返回 `nil, false`。
   - `vision`/`c3`/`ariadne`/`domain/*` 严禁裸起 `go func()`（防跨协程触发 Agent IPC 响应错位）；所有核心 `CustomAction` 必须输出关键状态、识别分值与决策的 `diag.Emit` 结构化日志。
   - 严守五层单向依赖 DAG（`L0 contract/config/platform ← L1 vision/c3 ← L2 ariadne ← L3 domain/* ← L4 catalog/host/cli ← L5 cmd/* + tools/*`），细则见 [docs/architecture/principles.md](docs/architecture/principles.md)。

## 游戏安全红线与协作规范

- **唯一游戏安全红线：不付费，不抽卡**：严禁触发任何真钱充值/支付、`哲石`/`¥` 直购或抽卡/唤灵/招募操作；保留 `1280×720` 右上角 `280×65` 硬禁点区拦截；体力/空闲行程恢复与商店兑换等常规玩法支持用户可控配置，默认不消耗（`default_check: false` / `"none"`）。
- **读写分离与输入策略**：只读资产走安装目录，日志/诊断/标定缓存走 `PI_USER_DATA_DIR`；PC 端 2D 界面采用后台键鼠，3D 实时战斗采用前台键鼠（非战斗 3D 移动可按需扩展），重型 ONNX 视觉模型按需扩展。
- **中文提交规范**：提交信息统一采用 `<type>(<scope>): <中文摘要>`（`feat`/`fix`/`refactor`/`perf`/`docs`/`test`/`chore`），直述具体改动。
- **实机与热重载验证**：用 `uv run setup-workspace` 部署 `dist/gui/` 并结合实机日志（`maafw.log`、`diag.jsonl`、`debug/vision/`）与引擎回放验证，不把未经验证的改动写成通过。

## 常用开发与验收命令

```bash
uv run setup-workspace                                              # 一键部署 dist/gui/ 热重载本地工作区（--launch 可直接启动）
uv run python scripts/verify_repo.py --fast                         # 极速校验（< 5s）：contracts + resgate + pipelines（日常改 Pipeline/配置）
uv run python scripts/verify_repo.py --dev                          # 开发期校验（~25s）：contracts + archgate + resgate + schemas + pipelines + lint + tests-fast（go test -short）
uv run python scripts/verify_repo.py --final                        # 发版/合入前全仓终态验收：全量静态校验 + 三平台 build + 完整 C++ MaaFramework 6.0 / ONNX 集成测试
uv run python scripts/verify_repo.py tests-fast                     # 仅运行 Go 快速单元测试（等价 go test -short ./...，跳过耗时 C++ 引擎/ONNX 测试）
uv run python scripts/verify_repo.py tests                          # 仅运行全量 Go 单元 + MaaFramework 6.0 C++ 引擎集成测试（等价 go test -count=1 ./...）
```

文档索引见 [docs/INDEX.md](docs/INDEX.md)，工程避坑手册见 [docs/playbook/PLAYBOOK.md](docs/playbook/PLAYBOOK.md)，拓扑统计见 [ARCHITECTURE_MAP.md](ARCHITECTURE_MAP.md)。
