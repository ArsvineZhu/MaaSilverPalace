# MaaSilverPalace 平台开发手册

本手册面向项目协作者与 Coding Agents，定义在 MaaSilverPalace (MaaSP) 平台上开发任意游戏域模块（日常、小游戏、战斗、大世界等）的端到端工程流程。

所有模块必须遵守 [TOPOLOGY.md](../architecture/TOPOLOGY.md) 的五层单向 DAG 边界（`L0 platform <- L1 vision/c3 <- L2 ariadne <- L3 domains <- L4 catalog/host/cli`）与目录树式分层状态机（HSM）契约，并坚守三项平台基线：**声明式数据驱动**、**`en_us` / `zh_cn` 双语原生支持**、**默认零体力与零付费资源消耗护栏**。

---

## 阶段 0：层级定位、HSM 子树挂载与命名规划

动手前明确新模块的架构归属、状态树挂载点与实现范式：

1. **确定所属架构层**：
   - 全局视觉与 3C 原语（小地图、QTE、寻路、简化战斗内核）属于 **L1 (`src/maasp/vision/`、`src/maasp/c3/`)**；全局启动、大世界主界面、ESC 菜单、设置守卫与路由属于 **L2 (`src/maasp/ariadne/`)**。
   - 具体玩法模块属于 **L3 (`src/maasp/domains/`)**，按范式归入 `dailies/`、`combat/`、`bounties/`、`hilbert/`、`minigames/coffeehouse/` 或 `minigames/scarlet_gambit/`，严禁兄弟域交叉导入。
2. **规划 HSM 子树与标准复位锚点**：
   - 严禁把新模块塞入一张全局扁平状态机；必须作为独立目录子树挂载到父锚点之下（例如 `/menu/<daily>`、`/minigames/<module>/*` 或 `/world/<task>`）。
   - 明确声明三条边界契约：
     - **父级挂载锚点**：从 `/world/idle` 还是 `/menu/root` 进入，退出时如何确定性回退。
     - **子树根锚点**：模块内部的局部复位点（例如模块大厅或 `/world/camera_calibrated`），局部异常先在此恢复，失败后再升级回退至父级锚点。
     - **3D 移动前置校准**：凡涉及大世界 WASD 移动、冲刺或交互的任务，必须先经过 `/world/camera_calibrated` 完成视角/罗盘基准校准，禁止在未知镜头朝向下直接发移动键。
3. **命名空间隔离**：MaaFramework 将多个 `pipeline/*.json` 合并加载进同一 `Resource`，所有节点名与自定义组件名必须带固定前缀（如 `SP_Common_*`、`SP_Daily_*`、`SP_Combat_*`、`SP_World_*` 或各小游戏独立前缀，完整规范见 [TOPOLOGY.md](../architecture/TOPOLOGY.md)）。
4. **声明式 Pipeline v2 优先**：线性菜单、列表领取与固定状态跳转优先使用纯 JSON `OCR` / `TemplateMatch` / `DirectHit` 节点实现；仅当存在复杂状态追踪、组合求解或动态网格解析时，才引入 Python `CustomRecognition` / `CustomAction`。
5. **默认零体力 / 零付费资源护栏**：凡涉及体力（`Free Time` / `空闲行程`）、付费货币或不可逆兑换的分支默认关闭，必须在 `assets/interface.json` 选项层与执行层双重设防。
6. **开源许可红线**：仅允许吸收 MIT / Apache-2.0 / BSD 许可的上游数据或工具约定，并在 [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md) 保留原始版权与许可声明；严禁从 AGPL / GPL 或无许可证仓库复制代码与数据。

---

## 阶段 1：实机探测、720p 采图与后置跃迁表测绘

在**管理员权限**终端中完成实机探索，采集覆盖目标子树全部状态与边界过渡帧的参考截图：

1. **窗口探测**：按 `class_name == "UnrealWindow"` 且 `window_name.startswith("SilverPalace")` 匹配运行中的客户端，确保窗口未最小化。
2. **归一化采图**：使用 `Win32Controller` 配合 `FramePool` 与 `set_screenshot_target_short_side(720)`，输出统一 `1280×720` PNG 参考帧存入 `docs/captures/<domain>/`。
3. **建立预期后置状态跃迁表（禁止盲点）**：
   - 不得只记录裸坐标；每条点击或快捷键边都必须写清四元组 `(from_path, action, expected_post_states[], fallback_anchor)`。
   - 单独盘点当前作用域可能弹出的偶发中断弹窗（如登录后的 `/boot/monthly_card` 月卡每日领取、日切刷新提示、断线重连、首次教程框），将其归入 `[JumpBack]` 中断集合。
4. **采图验收清单**：
   - 覆盖子树全部正常页面、次级弹窗、成功/失败结算页、入口与回退父锚点的完整往返路径。
   - 为每个状态记录唯一视觉或文本锚点（避免与其他状态或过渡动画撞词）及最低动画稳定延时。
   - 若交互依赖滚轮、拖拽或 3D 镜头控制，单独验证是否必须临时切换前台 `Seize` 控制器（详见 [GOTCHAS.md](GOTCHAS.md)）。

---

## 阶段 2：Schema-First 数据建模

禁止在 Python 代码中硬编码游戏词条、数值表、像素 ROI、点击坐标或语言文案。所有结构化事实先定义 Schema，再写数据文件：

1. **定义 JSON Schema**：在 `schemas/*.schema.json` 中使用 JSON Schema Draft 2020-12 声明数据契约，并注册进 `scripts/verify_repo.py` 的 `schemas` 校验流程。
2. **编写双语数据目录**：
   - 全部逻辑仅认语言无关的 `snake_case` 规范 `id`，不依赖展示文本。
   - 词条同时提供 `names: {"en_us": "...", "zh_cn": "..."}`、`descriptions`、`aliases` 与 OCR 容错 `patterns`。
   - 仅已实机确认的字段标记 `"verified": true`，待实机核验的字段保持 `"verified": false`，严禁凭空编造未观察到的译名。
3. **外置 UI 布局与双语锚点**：将全部 `1280×720` `[x, y, w, h]` ROI、`[x, y]` 点击坐标、颜色原型与 `ocr_anchors.{en_us,zh_cn}` 写入 `ui_layout.json`（或按语种提供 `"overlay": true` 局部覆写）。
4. **执行 Schema 校验**：

```powershell
uv run python scripts/verify_repo.py schemas pipelines
```

确保 Schema 元校验、跨文件 ID 引用、ROI 越界检查、Pipeline v2 语法及悬空节点检查均为 0 错误。

---

## 阶段 3：离线回放 TDD

将纯业务算法（规则引擎、策略决策、数据解析）与 MaaFramework 运行时解耦，保证日常内循环验证在 2 秒内完成：

1. **纯单元测试（`@pytest.mark.unit`）**：直接构造内存数据结构验证核心逻辑与目录解析，不初始化 ONNX / OCR 或 MaaFramework `Resource`。
2. **Schema 与图结构测试（`@pytest.mark.schema`）**：验证 JSON 数据目录、Pipeline 节点引用和 `assets/interface.json` 契约。
3. **离线视觉与状态机回放（`@pytest.mark.ocr` / `@pytest.mark.slow`）**：
   - 使用基于 `CustomController` 的内存帧注入器（`StaticImageController`），将阶段 1 采集的 PNG 直接喂给 MaaFramework `Tasker`。
   - 锁定每张参考帧的状态分类、关键区域读取与端到端状态跳转，不触碰实机窗口即可完成回归验证。
4. **高频内循环验证**：

```powershell
# 契约、AG/RG 门禁、lint、typecheck
uv run python scripts/verify_repo.py contracts archgate resgate lint typecheck
```

---

## 阶段 4：Pipeline v2 编排与双端接入

1. **遵循 MaaFramework 6.0 Pipeline v2 与后置校验规范**：
   - 显式声明 `recognition: {"type": "...", "param": {...}}` 与 `action: {"type": "...", "param": {...}}`。
   - 每次点击或按键后在 `next` 中显式列出 `expected_states[]` 与作用域 `[JumpBack]` 中断处理器（如 `/boot/monthly_card`、通用确认/教程弹窗），弃用旧式 `interrupt`，且不在 `on_error` 中依赖 `[JumpBack]`。
   - `on_error` 必须收敛至本子树根锚点或父级标准复位锚点（`/menu/root`、`/world/idle`），对接 L2 `Ariadne` 导航契约（详见 [docs/game/navigation-topology.md](../game/navigation-topology.md)）。
2. **双端共享注册**：所有自定义识别器与动作通过 L4 `src/maasp/host/` 组合根统一注册，同时服务于：
   - 本地 CLI 与离线回放测试：`maa.resource.Resource`
   - 通用 GUI 宿主（MXU / MFAAvalonia / MaaPiCli）：`maa.agent.agent_server.AgentServer`（经由 `agent/main.py`）
3. **参数驱动与会话隔离**：任务配置通过 `assets/interface.json` 的 `pipeline_override` 注入入口节点；在入口动作中彻底重置会话状态，避免常驻 `AgentServer` 在多次任务间残留旧状态。
4. **卡死保护与耗时遥测**：为循环状态机接入 `StuckStateTracker`（限制连续重复帧与连续未知帧重试次数）和 `RunTelemetry`（记录各阶段延迟与恢复次数），详见 [performance.md](performance.md)。

---

## 阶段 5：受控实机验收

离线回放全部通过后再接触实机游戏窗口：

1. **只读干跑**：先在只读 / `--dry-run` 模式下核实实机状态分类、预期后置跃迁判定与决策日志完全符合预期，零误触。
2. **受控单轮实机运行**：以管理员权限执行单次受控任务（默认关闭体力消耗），核查后台非侵入输入（`SendMessageWithCursorPos` 不抢焦点）、动画等待稳定性、子树退出后正确落回标准复位锚点及退出码 `0`。
3. **沉淀回归样本**：实机中遇到的任何漏识别、误判帧或未覆盖中断弹窗立即保存为离线测试截图，先补复现单测再改实现。

---

## 阶段 6：PR 门禁与分层文档同步

提交 PR 或合入主分支前完成以下核查：

1. 自动格式化与全量验证必须以退出码 `0` 通过：

```powershell
uv run ruff format src agent scripts tests
uv run python scripts/verify_repo.py --final
```

2. 按架构层同步文档（禁止跨层混写）：
   - 新域模块在 `docs/domains/<category>/<module>/` 下维护自身的规格、用法、专属配方与避坑文档。
   - 通用平台级新发现追加到 [GOTCHAS.md](GOTCHAS.md)、[COOKBOOK.md](COOKBOOK.md) 或 [performance.md](performance.md)。
   - L2 全局路径变更同步更新 [docs/game/navigation-topology.md](../game/navigation-topology.md)。
   - 同步更新 [docs/INDEX.md](../INDEX.md) 导航索引，确认全仓库无失效链接。
