# 参与贡献 (Contributing)

非常欢迎任何形式的参与——无论你是遇到问题的普通玩家、想顺手修个坐标的折腾党，还是喜欢用 AI 写代码的开发者。

## 参与方式

1. **普通玩家（零代码）**
   - 直接提 [Issue](../../issues/new/choose) 反馈卡点、误识别、新活动适配需求，或随手贴一张游戏截图。
   - 不需要懂代码，也不用照着术语表硬填，说清楚"想做什么、卡在哪一步"就够了。
2. **资源与识别适配（JSON / 截图）**
   - 修改 `assets/resource/base/pipeline/` 下的流程节点，或 `assets/resource/{zh_cn,en_us}/` 下的语言识别覆盖层、`data/` 下的外置配置表。
   - 改完后跑一遍本地校验确认 JSON 与节点跳转无断链：
     ```bash
     uv run python scripts/verify_repo.py schemas pipelines
     ```
3. **代码与新玩法模块（Python 3.14+）**
   - 仓库采用五层单向依赖架构（`L0 platform` ← `L1 vision/c3` ← `L2 ariadne` ← `L3 domains` ← `L4 catalog/host/cli`），详见 [ARCHITECTURE_MAP.md](ARCHITECTURE_MAP.md) 与 [AGENTS.md](AGENTS.md)。

## 关于 Vibe Coding 与 AI 辅助开发

**本仓库欢迎 Vibe Coding 与 AI 辅助提交。**

如果你使用了 AI 工具（如 Gemini、GPT、Cursor、Codex 等）辅助编写代码或资源配置，请在 PR 描述末尾加一行说明所使用的模型与思考/推理强度，例如：

```text
Assisted by: Gemini 2.5 Pro (high)
Assisted by: GPT-5 (medium)
```

这能让协作过程更透明，也方便 Review 时把注意力放在 AI 容易疏漏的边界条件与实机行为上。

> **协议说明**：本项目采用 [MITNC-1.0](LICENSE)（`LicenseRef-MITNC-1.0`）协议，不接受来自 Anthropic 或由 Claude 系列模型参与生成的提交。

## 结构与行数门禁说明

仓库内包含 `scripts/verify_repo.py`、`tools/loc-budget.toml` 和一套层级/行数检查，它们的定位如下：

- **定位是防 AI Slop，不是官僚考核**：在 Vibe Coding 时代，AI 很容易在几次迭代后顺手写出几百行冗余兼容层、跨层硬耦合、或者把测试堆到比业务代码还长。这些门禁是给 AI（也给我们自己）设的一道护栏，让代码库在高速迭代期依然保持清晰可维护。
- **LOC 上限不是用来锁死发展的**：随着新玩法、新活动接入，代码量自然增长是完全合情合理的。如果某个合理的新功能确实触碰到了 `tools/loc-budget.toml` 的配额，**直接按实际情况调高配额并在 PR 里说明即可**。
- **CI 上的软硬分流**：PR 合并时只对真正会导致运行故障的检查做硬阻断（语法格式、类型错误、Schema/Pipeline 合法性、测试通过）；行数预算与架构规范检查在 PR 阶段仅作为提醒参考，不会无脑卡住你的贡献。

## 唯一硬底线（游戏安全红线）

无论改什么模块，请务必守住以下两条默认护栏：

1. **默认零体力消耗**：默认配置下不消耗 `精力` 与 `空闲行程`（`Free Time`），消耗类任务必须由用户显式开启。
2. **右上角体力 `+` 禁点红线**：涉及右上角坐标点击时遵守 `Viewport` 安全区域校验，避免误触购买/补充体力弹窗。

## 本地开发与校验

```bash
# 1. 同步 Python 3.14 环境与开发依赖
uv sync

# 2. 日常提交前快检（契约 + Schema + Pipeline + Lint + 类型 + 测试）
uv run python scripts/verify_repo.py contracts schemas pipelines lint typecheck tests

# 3. 完整自检（含架构门禁、资源门禁与 LOC 预算）
uv run python scripts/verify_repo.py --final
```

如果你修改了 `src/maasp/` 下的模块结构，顺手跑一下 `uv run python scripts/gen_architecture_map.py` 同步架构图即可。
