---
name: pipeline-guide
description: MaaSilverPalace Pipeline JSON 编写指南。基于 MaaFramework 6.0 协议与 MaaEnd 工程实践，提供识别-操作-再识别、next 轮询、wait_freezes、OCR 完整文本与英文正则、语系覆盖层与场景跳转规范。在编写、修改或审查 assets/resource/**/pipeline/**/*.json 时加载使用。
---

# MaaSilverPalace Pipeline 编写指南

协议字段查 [MaaFramework 任务流水线协议](https://github.com/MaaXYZ/MaaFramework/blob/main/docs/zh_cn/3.1-%E4%BB%BB%E5%8A%A1%E6%B5%81%E6%B0%B4%E7%BA%BF%E5%8D%8F%E8%AE%AE.md)，完整理由见 [docs/coding-standards.md](../../../docs/coding-standards.md)。

## 流程铁律

- **识别 → 操作 → 再识别**：每次点击都基于识别结果，点完通过下一节点识别确认画面已切换；不假设点击必然成功，不连点多个未确认目标。
- **必须基于真实截图**：写节点前先核对 `docs/captures/` 或实机抓帧中的 `roi`、按钮文本和前后页面关系，严禁凭空编造坐标或文本。
- **善用 `next` 轮询**：`next` 只列出当前步骤有证据的正常去向与可处理的弹窗/加载节点，不盲目塞无关全局兜底；不要在动作后的 `next` 里混入 `DirectHit` 破坏轮询，也不要多层嵌套 `DirectHit + DoNothing` 空壳。
- **禁止硬延迟与盲目 `max_hit` / `on_error`**：不用动辄数秒的 `post_delay`、`max_hit` 或 `on_error` 掩盖识别不稳定；修根因（补识别条件、用 `wait_freezes` 或挂载 `[JumpBack]` 加载/弹窗节点）。
- **显式零等待**：协议默认 `rate_limit=1000ms`、`pre_delay/post_delay=200ms`。不需要等待的识别/分发节点显式设 `rate_limit: 0`、`pre_delay: 0`、`post_delay: 0`。

## `wait_freezes` 规则

- 仅在画面未稳定会导致误识别/误点击时使用。
- **`pre_wait_freezes` 必须显式写 `target`**：默认回退 `reco.box` 会退化为纯延迟；`DirectHit` 或 `inverse: true` 节点 `reco.box` 为空，不写 `target` 会被静默跳过。
- **`post_wait_freezes` 仅用于实际动作之后**（如 `Swipe`/`Scroll` 后接列表识别），禁止加在 `DoNothing` 节点上。

## OCR、颜色与多语言覆盖层

- 坐标、ROI、模板图统一以 **1280×720** 为基准；颜色匹配用 HSV（`method: 40`）或灰度（`method: 6`），不卡死精确 RGB。
- OCR `expected` 写完整文本，仅在引擎对特殊符号识别不稳定时截断并在 `doc` 中留存原文。
- 英文条目统一写忽略大小写的宽松正则：以 `(?i)` 开头、空格替换为 `\\s*`、标点用 `.?`（例如 `"(?i)Bounty\\s*Records"`、`"(?i)Beginner.?s\\s*Guide"`）。
- 多语言文本更长时用 `roi_offset: [dx, dy, dw, dh]` 扩宽（第三项 `dw` 是宽度增量，不是右边界）。
- `assets/resource/{zh_cn,en_us}/pipeline/` 覆盖层仅允许 `recognition`、`focus`、`$comment`，且必须与 `base` 的 `roi` 一致。

## 复用与校验

- 优先复用 `navigation/world.json` 中的 `SP_EnsureMainWorld`、`SP_MainWorld_Reached`、`SP_Overlay_Dismiss`、`SP_EscMenu_FromMainWorld`、`SP_EscMenu_Page2_Back` 及 `lifecycle/boot.json` 中的 `SP_StartGame_WaitLoading`。
- 资源子目录禁止以 `_` 开头；单份管线 JSON 保持 `<= 350` LOC 且 `<= 20` 节点；不得在 `next` 与 `on_error` 中出现重复路由。
- 改动后优先在 **MSE / MaaDebugger** 逐节点调试，并运行：
  ```bash
  uv run python scripts/verify_repo.py resgate schemas pipelines
  ```
