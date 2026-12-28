# 参与贡献

> [!IMPORTANT]
> **分支工作流（必读）**：本仓库所有日常开发、缺陷修复、文档更新与 PR **必须从 `dev` 分支切出并提交到 `base: dev`**，不要向 `main` 提普通 PR（`main` 仅接收版本发布 `dev -> main` 或紧急热修 `hotfix/* -> main`，CI `branch-gate` 会自动拦截）。
>
> ```bash
> git clone -b dev https://github.com/ArsvineZhu/MaaSilverPalace.git
> git fetch origin dev && git checkout -b feat/<topic> origin/dev
> ```

欢迎任何形式的参与——无论你是提反馈的普通玩家、修坐标/写 Pipeline 的资源协作者，还是攻克 3C/算法难点的 Go / C++ 开发者。动手前请先通读 [AGENTS.md](AGENTS.md)、[docs/development/coding-standards.md](docs/development/coding-standards.md)、[docs/architecture/design-decisions.md](docs/architecture/design-decisions.md) 与 [docs/development/tooling.md](docs/development/tooling.md)。

## 你必须理解你的代码

本仓库明确欢迎合理使用 AI 辅助开发，但每一个 Issue 和 PR 最终都由人阅读、审查和长期维护：

- **完全理解**：不借助 AI 也能向 Reviewer 讲清改动做了什么、为什么这样设计、和现有 Pipeline/Agent 如何交互。
- **负责维护**：游戏每次更新都可能变动 UI 与交互，看不懂的代码没人敢接手维护。
- **在调试工具里逐节点验收**：Pipeline 改动请在 [Maa Pipeline Support (MSE)](https://github.com/neko-para/maa-support-extension) 或 [MaaDebugger](https://github.com/MaaXYZ/MaaDebugger) 中逐节点跑通并核对识别框，不要只在 MXU 里盲跑一次就提交。
- **保持简单**：能解决 90% 问题的清晰 Pipeline，永远优于解决 100% 问题的上千行黑盒代码。
- **仓库反映当前与未来，历史由 `git` 记录**：代码库只保留当前真实架构与未来演进规划，不保留历史兼容壳、废弃过渡参数、旧计划或旧文案残留，过往历史统一由 `git` 查询。

### 我们喜欢的 PR

- 修复某个节点在特定分辨率、语言或弹窗下的识别失败
- 用纯 Pipeline 表达 2D 菜单跳转、选关、领奖与弹窗处理；Go / C++20 仅处理复杂识别与高频算法
- 补充或修正文档、多语言文案（`assets/locales/`）
- 小而清晰的功能增强、单测或 C++ 引擎集成回归测试

### 我们不喜欢的 PR

- 把普通 2D 界面跳转、点击流程写进庞大的 Go Custom 黑盒循环
- 没有真实游戏截图/ROI 依据、凭空让 AI 拼凑的 Pipeline
- 靠硬加 `post_delay`、盲目重试或 `max_hit` 掩盖识别根因的补丁
- 复杂度远超收益的大规模重写，或作者自己讲不清楚的 AI 自动生成 PR

> **协议与 AI 标注说明**：本项目采用 [AGPL-3.0](LICENSE) 协议，不接受来自 Anthropic 或由 Claude 系列模型参与生成的提交。使用其他 AI 工具（如 Gemini、GPT、Codex 等）辅助时，请在 PR 描述末尾注明模型与推理强度（如 `Assisted by: Gemini 4 Neon (high)`），对 Review 意见的回复请由你本人撰写。

## 提交规范（中文 Conventional Commits）

为方便社区检索变更历史，**所有提交摘要统一使用中文**，遵循 `<type>(<scope>): <中文摘要>`：

- `feat`：新功能或新玩法（例：`feat(c3): 新增四模态小地图解码器与 90° 正交视锥滤波`）
- `fix`：缺陷修复或实机识别纠偏（例：`fix(bounties): 修复悬赏列表为空时未前往万事公契栏的问题`）
- `refactor`：结构重构；`perf`：性能优化；`docs`：文档更新；`test`：测试补充；`chore`：构建与工程杂项

## 游戏安全红线

1. **不付费、不抽卡**：严禁触发任何真钱充值、支付、直购或抽卡/唤灵/招募操作；语义红线由 `Scene_RedlineGuard` 统一拦截。
2. **资源消耗默认关闭**：消耗体力、空闲行程、银币或礼物的任务选项默认必须为 `false` / `"none"`；CLI 未显式传参时默认零消耗保护。
3. **无 HDR / 无滤镜 720p 原图**：截取模板图或测量颜色前，务必关闭 Windows Auto-HDR 与游戏滤镜；帧统一通过 MaaFramework / MSE / MaaDebugger 或 `PI_USER_DATA_DIR/debug/` 获取。

## 本地热重载开发与校验

```bash
# 1. 安装 Python 开发校验依赖与 Node 工具链（要求 Node.js >= 22）
uv sync
npm install

# 2. 编译 C++20 sp_native 动态库并装配本地热重载工作区（默认 install/）
uv run python scripts/build_sp_native.py
uv run setup-workspace            # 首次自动缓存 MXU、MaaFramework 与 OCR 模型
uv run setup-workspace --launch   # 装配完成后直接启动 MaaSilverPalace

# 3. VS Code + Maa Support (MSE) 管线开发（推荐协作者优先使用）
# 安装推荐扩展 nekosu.maa-support（.vscode/extensions.json 已声明），打开仓库根目录后：
# - 资源根务必选择 assets/interface.json（不要选 install/interface.json）
# - 根目录 maatools.config.mts 与 .vscode/settings.json 已预置 Schema 补全、跳转、截图裁剪与任务执行
npm run format                    # 格式化 assets/**/*.{json,jsonc}
npm run check                     # 运行 maa-tools check 静态检查

# 4. 按改动面三档分层执行本地校验（详见 docs/development/tooling.md）
uv run python scripts/verify_repo.py --fast    # 极速校验：contracts + schemas + pipelines
uv run python scripts/verify_repo.py --dev     # 开发期校验：静态门禁 + archgate + lint + tests-fast
uv run python scripts/verify_repo.py --final   # 发版/合入前全仓终态验收（含三平台构建与 C++ 集成测试）
```

> **关于结构与资源门禁**：`tools/archgate`（`AG-01..04, AG-06`）与 `tools/validate_schema.py` 用于保障五层单向依赖、单次借用 `platform.Session`、句柄/IPC 安全与 Schema 引用完整。全部文档索引见 [docs/README.md](docs/README.md)，工具参数与无头联调命令见 [docs/development/tooling.md](docs/development/tooling.md) 与 [docs/development/cli-and-agent.md](docs/development/cli-and-agent.md)，工程避坑手册见 [docs/development/playbook.md](docs/development/playbook.md)，五层架构原则见 [docs/architecture/principles.md](docs/architecture/principles.md)。
