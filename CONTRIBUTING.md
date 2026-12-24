# 参与贡献

欢迎任何形式的参与——无论你是提反馈的普通玩家、修坐标/写 Pipeline 的资源协作者，还是攻克 3C/算法难点的 Go 开发者。动手前请先通读 [docs/coding-standards.md](docs/coding-standards.md)。

## 你必须理解你的代码

本仓库明确欢迎合理使用 AI 辅助开发，但每一个 Issue 和 PR 最终都由人阅读、审查和长期维护：

- **完全理解**：不借助 AI 也能向 Reviewer 讲清改动做了什么、为什么这样设计、和现有 Pipeline/Agent 如何交互。
- **负责维护**：游戏每次更新都可能变动 UI 与交互，看不懂的代码没人敢接手维护。
- **在调试工具里逐节点验收**：Pipeline 改动请在 [Maa Pipeline Support (MSE)](https://github.com/neko-para/maa-support-extension) 或 [MaaDebugger](https://github.com/MaaXYZ/MaaDebugger) 中逐节点跑通并核对识别框，不要只在 MXU 里盲跑一次就提交。
- **保持简单**：能解决 90% 问题的清晰 Pipeline，永远优于解决 100% 问题的上千行黑盒代码。

### 我们喜欢的 PR

- 修复某个节点在特定分辨率、语言或弹窗下的识别失败
- 用纯 Pipeline 表达 2D 菜单跳转、选关、领奖与弹窗处理；Go Custom 仅处理复杂识别与高频算法
- 补充或修正文档、截图规范与多语言文案（`assets/locales/`）
- 小而清晰的功能增强、单测或 C++ 引擎集成回归测试

### 我们不喜欢的 PR

- 把普通 2D 界面跳转、点击流程写进庞大的 Go Custom 黑盒循环
- 没有真实游戏截图/ROI 依据、凭空让 AI 拼凑的 Pipeline
- 靠硬加 `post_delay`、盲目重试或 `max_hit` 掩盖识别根因的补丁
- 复杂度远超收益的大规模重写，或作者自己讲不清楚的 AI 自动生成 PR

> **协议与 AI 标注说明**：本项目采用 [AGPL-3.0](LICENSE) 协议，不接受来自 Anthropic 或由 Claude 系列模型参与生成的提交。使用其他 AI 工具（如 Gemini、GPT、Codex 等）辅助时，请在 PR 描述末尾注明模型与推理强度（如 `Assisted by: Gemini 2.5 Pro (high)`），对 Review 意见的回复请由你本人撰写。

## 提交规范（中文 Conventional Commits）

为方便社区检索变更历史，**所有提交摘要统一使用中文**，遵循 `<type>(<scope>): <中文摘要>`：

- `feat`：新功能或新玩法（例：`feat(c3): 新增四模态小地图解码器与 90° 正交视锥滤波`）
- `fix`：缺陷修复或实机识别纠偏（例：`fix(bounties): 修复悬赏列表为空时未前往万事公契栏的问题`）
- `refactor`：结构重构；`perf`：性能优化；`docs`：文档更新；`test`：测试补充；`chore`：构建与工程杂项

## 游戏安全红线

1. **右上角 `+` 与付费禁区隔离**：`1280×720` 右上角 `280×65` 为硬禁点区，严禁误触充值、买等级或体力补给确认框。
2. **资源消耗默认关闭**：消耗体力、空闲行程、银币或礼物的任务在 `interface.json` 必须 `default_check: false`；CLI 未显式传参时默认零消耗保护。
3. **无 HDR / 无滤镜 720p 原图**：截取模板图或测量颜色前，务必关闭 Windows Auto-HDR 与游戏滤镜。

## 本地热重载开发与校验

```bash
# 1. 安装开发期校验/打包脚本依赖（玩家分发包零 Python 依赖）
uv sync

# 2. 一键装配本地热重载 GUI 工作区（默认 dist/gui/，自动挂接 resource/data/locales 链接）
uv run setup-workspace            # 首次自动缓存 MXU 与 MaaFramework 到 dist/cache/
uv run setup-workspace --launch   # 装配完成后直接启动 MaaSilverPalace
uv run setup-workspace --update   # 刷新 MXU 与 MaaFramework 组件（--no-mirror 可直连 GitHub）

# 3. 按改动范围执行本地校验
uv run python scripts/verify_repo.py resgate schemas pipelines       # 仅改 Pipeline / 数据表
uv run python scripts/verify_repo.py contracts archgate lint tests   # 改 Go 代码或 interface.json
uv run python scripts/verify_repo.py --final                         # 全仓完整验收
```

> **关于结构与行数门禁**：`tools/archgate` 与 `tools/loc-budget.toml` 用于防止无意义兼容层、跨模块硬耦合和低价值测试膨胀；若新玩法确实需要更多容量，按实际情况调整 `tools/loc-budget.toml` 并在 PR 说明即可。增删包、管线或 Schema 后运行 `uv run python scripts/gen_architecture_map.py` 刷新 `ARCHITECTURE_MAP.md`。
