# 参与贡献

非常欢迎任何形式的参与——无论你是遇到问题的普通玩家、想顺手修个坐标的折腾党，还是习惯用 AI 辅助写代码的开发者。

## 参与方式

1. **普通玩家（零代码）**
   - 直接提 [Issue](../../issues/new/choose) 反馈卡点、误识别、B 服/国际服差异或新活动适配需求，随手贴一张游戏截图即可。
   - 不需要懂代码，也不用照着术语表硬填，说清楚“想做什么、卡在哪一步”就已经非常有用。
2. **资源与识别适配（JSON / 截图）**
   - 修改 `assets/resource/base/pipeline/` 下的流程节点，或 `assets/resource/{zh_cn,en_us}/` 下的语言识别覆盖层、`data/` 下的外置配置表。
   - 改完后跑一遍本地校验确认 JSON 与节点跳转无断链：
     ```bash
     uv run python scripts/verify_repo.py resgate schemas pipelines
     ```
3. **核心代码与新玩法模块（Go `CGO_ENABLED=0`）**
   - 运行时采用纯 Go 五层单向依赖架构（`L0 contract/config/platform` ← `L1 vision/c3` ← `L2 ariadne` ← `L3 domain/*` ← `L4 catalog/host/cli` ← `L5 cmd/*`），语法单一清晰、非常适合人类与 AI 协同维护。
   - 动手前建议快速翻阅 [docs/playbook/PLAYBOOK.md](docs/playbook/PLAYBOOK.md)（沉淀了 MaaEnd 生产运营与 MaaFramework FFI 的关键防坑经验）与 [ARCHITECTURE_MAP.md](ARCHITECTURE_MAP.md)。

## 关于 Vibe Coding 与 AI 辅助开发

**本仓库明确欢迎 Vibe Coding 与 AI 辅助提交。**

如果你使用了 AI 工具（如 Gemini、GPT、Cursor、Codex 等）辅助编写代码或配置，请在每个 PR 描述末尾加一行注明所使用的模型与思考/推理强度，例如：

```text
Assisted by: Gemini 2.5 Pro (high)
Assisted by: GPT-5 (medium)
```

需要特别说明的是：**这绝不是对使用 AI 有偏见**，恰恰相反，本项目自身就是 Agent 协同工程的产物；透明标注只是为了在 Review 时更高效地聚焦 AI 容易疏漏的实机边界条件。

> **协议说明**：本项目采用 [AGPL-3.0](LICENSE) 协议，且不接受来自 Anthropic 或由 Claude 系列模型参与生成的提交。

## 提交规范（Commit Convention）

为方便中文社区与多协作者快速检索变更历史，**所有新提交的摘要统一使用中文**，遵循 `<type>(<scope>): <中文摘要>` 格式：

- `feat`：新功能或新玩法支持（例：`feat(c3): 新增四模态小地图解码器与 90° 正交视锥滤波`）
- `fix`：缺陷修复或实机识别纠偏（例：`fix(bounties): 修复悬赏列表为空时未点击前往万事公契栏的问题`）
- `refactor`：不改变外部行为的结构重构（例：`refactor(coffeehouse): 将大厅选关与结算拆回纯 Pipeline`）
- `perf`：性能优化；`docs`：文档更新；`test`：测试补充；`chore`：构建、发版与工程杂项

## Pipeline 与 CustomAction 职责边界

为保证 MaaSupport Extension (MSE) 的节点时间线、识别框与报错信息对协作者透明：

- **2D 界面流程一律优先使用纯 Pipeline**：登录、菜单进入/退出、选关、领奖、结算关闭、确认弹窗等标准 2D 交互直接通过 Pipeline 节点与 `[JumpBack]` 表达，禁止把整段 2D 流程打包进单个 `DirectHit + CustomAction` 黑盒。
- **CustomAction 严格收敛到四类高频/算法核**：
  1. 3C 空间导航与镜头控制（`Open3C`）
  2. 高频实时战斗内核（QTE 化解/闪避/处决、阵容分析与技能循环）
  3. 咖啡工坊局内高频多单配料识别与 QTE
  4. 猩红博弈打牌博弈器
- **可观测性要求**：所有 `CustomAction` 必须通过诊断通道记录状态切换、关键识别分值、决策依据与退出原因，便于复现与社区排查。

## 结构与行数门禁说明

仓库内包含 `tools/archgate`、`scripts/verify_repo.py` 与 `tools/loc-budget.toml`，它们的定位如下：

- **定位是防止 AI Slop，而不是官僚主义考核**：在 Vibe Coding 时代，AI 很容易在多轮对话后顺手堆出无用兼容层、跨模块硬耦合、或者把低价值测试写得比业务代码还长。编译器级 `archgate` 与测试比例护栏（`15%–20%`）是给 AI 设定的清晰边界，保证项目体量增长后依然低耦合、好维护。
- **LOC 预算不是用来锁死功能发展的**：随着新玩法、新活动加入，代码量增加完全合情合理。如果新功能确实需要更多容量，**直接按实际情况上调 `tools/loc-budget.toml` 并在 PR 中说明即可**。
- **CI 上的软硬分流**：外部 PR 合并时只对真正会导致运行故障的检查做硬阻断（Go 编译通过、静态检查、Schema/Pipeline 合法性、回归测试）；行数预算与架构规范检查在 PR 阶段作为非阻断提醒（Advisory），不会无脑卡住社区贡献。

## 游戏安全红线

无论修改哪个模块，请守住以下两条保护玩家资产的底线：

1. **右上角体力 `+` 与付费禁区隔离**：所有点击均须通过 `Viewport` 右上角 `280×65` 红线校验，严禁误触购买等级、付费解锁或源石/体力补给确认框。
2. **CLI 默认零体力消耗**：桌面 GUI 勾选任务即按玩家意图实机执行；CLI 批处理脚本在未显式传入 `--allow-stamina` / `--allow-free-time` 时默认保持零消耗保护。

## 本地开发与校验

```bash
# 1. 准备 Go 1.24+ 工具链与本地校验脚本依赖（仅开发期校验/打包脚本使用 uv）
uv sync

# 2. 一键装配本地热开发 GUI 工作区（默认输出到 dist/gui/，自动挂接 resource/data/locales 链接）
uv run setup-workspace            # 首次自动拉取 MXU 与 MaaFramework 到 dist/cache/，后续增量跳过下载
uv run setup-workspace --launch   # 装配完成后直接拉起 MaaSilverPalace
uv run setup-workspace --update   # 强制刷新 MXU 与 MaaFramework 运行组件（--no-mirror 可直连 GitHub）

# 3. 日常提交前快检（契约 + Schema + Pipeline + Lint + 三平台 CGO_ENABLED=0 编译 + 测试）
uv run python scripts/verify_repo.py contracts schemas pipelines lint build tests

# 4. 完整自检（含 archgate、resgate 与 LOC / 测试比例预算）
uv run python scripts/verify_repo.py --final
```

若增删了 Go 包、管线文件、数据分片或 Schema，运行 `uv run python scripts/gen_architecture_map.py` 即可自动刷新 `ARCHITECTURE_MAP.md`。涉及可见改动时，按 [docs/templates/CHANGELOG_ENTRY.md](docs/templates/CHANGELOG_ENTRY.md) 同步更新 `CHANGELOG.md` 的 `[Unreleased]` 区块；发版使用 `scripts/render_release_notes.py` 生成短版本号 `0.1.0-dev.<YYMMDD>.<NN>` 与直链 Release 正文。
