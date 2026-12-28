> [!IMPORTANT]
> 请确认本 PR 的目标分支（base）为 **`dev`**。仅版本发布（`dev -> main`）或紧急热修（`hotfix/* -> main`）才允许指向 `main`，否则 CI `branch-gate` 会自动拦截。

## 改了什么

<!-- 简述这次改动的内容、动机或修复的问题 -->

## 怎么验证的

<!-- 例如：实机跑过日常/红藤秘弈，或在 MSE / MaaDebugger 中逐节点核对识别框 -->

- [ ] 目标分支（base）已确认为 `dev`（仅版本发布 `dev -> main` 或紧急热修 `hotfix/* -> main` 才指向 `main`）
- [ ] 已运行 `uv run python scripts/verify_repo.py --fast`（或改动 Go / C++20 代码时运行 `--dev`）并通过
- [ ] 改动 Pipeline / 接口时已运行 `npm run check` 并通过
- [ ] 已在 MSE / MaaDebugger 或实机中完成关键路径验证（如有界面/识别改动，请附截图或关键日志摘要）
- [ ] 已确认未破坏“不付费、不抽卡”安全红线（`Scene_RedlineGuard`），资源消耗选项默认保持 `false` / `"none"`
- [ ] 已确认符合 [LICENSE](https://github.com/ArsvineZhu/MaaSilverPalace/blob/dev/LICENSE)（`AGPL-3.0`）协议，未使用 Anthropic / Claude 参与生成或提交

## AI 协作说明（选填）

<!-- 欢迎 Vibe Coding！如果使用了 AI 辅助，请在下方注明模型与强度，方便 Review 更透明（无任何偏见）。例如：
Assisted by: Gemini 4 Neon (high)
-->
