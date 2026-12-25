# MaaSilverPalace 工程高频配方 (Cookbook)

本文档提供在 Go + MaaFramework 6.0 架构下扩展业务域、配置可选语系覆盖层、注册双端组件及编写 C++ 引擎回归测试的标准模板。底层红线原理请先阅读 [PLAYBOOK.md](PLAYBOOK.md)。

## 配方 1：新增一个 L3 隔离业务域（`internal/domain/<newdomain>`）

所有玩法域必须满足 `AG-01`（仅依赖 `L0`/`L1`/`L2`，零兄弟域导入）与 `AG-02`（系统调用收口）：

1. **外置布局与 Schema**：
   - 在 `data/<newdomain>/layout.json` 定义 `1280×720` 基准 ROI、点击点与双语 OCR 锚点。
   - 在 `schemas/<newdomain>.schema.json` 添加 Draft 2020-12 校验契约，并在 `scripts/verify_repo.py` 的 `_check_schemas` 登记。
2. **编写领域动作与执行器**：
   - 在 `internal/domain/<newdomain>/` 实现 `maa.CustomActionRunner`（或 `maa.CustomRecognitionRunner`）并加上编译期接口断言，入口第一行统一通过 `platform.NewSession(ctx, a.cfg, a.paths, a.diag)` 构造借用会话（绝不直接调用 `ctx.GetTasker().GetController()`）。
   - 跨场景进退交由 Pipeline `[JumpBack]`/`[Anchor]` 或 `SP_AriadneGoto` 处理，领域包仅处理局部算法或实时控制闭环。
3. **双端统一挂载（`internal/host/runtime.go`）**：
   - 在 `Runtime.buildComponentRegistry` 中注册动作/识别器名，同时服务于 `Resource`（CLI / 集成测试直连路径）与 `AgentServer`（MXU IPC 路径），保证 GUI 与 CLI 100% 同构。
4. **声明管线与界面目录**：
   - 在 `assets/resource/base/pipeline/domains/<newdomain>/` 添加管线，并在 `scripts/resgate.py` 登记节点前缀归属（`RG-02`）。
   - 在 `assets/interface.json` 与 `assets/locales/interface/{zh_cn,en_us}.json` 补充任务项与多语言标签，运行 `go run ./tools/ifgen` 规范化输出。

## 配方 2：配置可选语系覆盖层（`base + zh_cn / en_us`）

MaaFramework 按 `resource[*].path` 顺序叠加目录（如 `["{PROJECT_DIR}/resource/base", "{PROJECT_DIR}/resource/en_us"]`）：

- **2D 状态主流程留在 `base/`**：`assets/resource/{zh_cn,en_us}/pipeline/` 仅按需覆写存在语系差异的节点或补充语系专用分支，不维持无差异空壳镜像。
- **注意保留 `base` 的 `roi`**：MaaFramework C++ 在合并覆盖节点时会整块替换 `recognition.param`；若 `base` 节点指定了 `"roi": [50, 15, 180, 60]`，语系覆盖节点也应保留一致的 `"roi"`（多语言文本变长优先用 `roi_offset` 放宽）。

## 配方 3：使用 `maa.NewCustomController` 编写无窗口 C++ 引擎集成测试

无需真实游戏窗口，即可在 Linux / Windows / macOS 下驱动真实 `libMaaFramework` C++ 管线引擎与 `ppocr_v6` ONNX 推理：

1. 实现 `maa.CustomController` 接口，在 `Screencap()` 中返回不透明 `*image.RGBA`（`1280×720`，所有像素 `A = 255`），在 `Click(x, y)` / `ClickKey(keycode)` 中推进内存模拟状态机。
2. 调用 `rt, err := host.NewRuntime(repoRoot, t.TempDir())` 初始化 MaaFramework 动态库，绑定 `assets/resource/base` 与语系层，注册全部 Go 自定义识别器与动作。
3. 使用 `tasker.PostTask(entry, overrideJSON).Wait()` 验证：
   - `SP_AriadneGoto` 首选快速路由命中且未落入回退节点；
   - 首选路由主动失败时，声明式管线回退链完整收敛至目标状态；
   - 遇到补体红线关键字时立即中止并记录 `SAFETY_REDLINE_BLOCKED`。

## 配方 4：联调 `MaaDebugger` 与 `MaaSupport`

- **VS Code `nekosu.maa-support`**：提供管线节点 `Ctrl+Click` 跳转、重命名与 `1280×720` ROI 框选截图工具。
- **本地验收**：每次提交前运行 `uv run python scripts/verify_repo.py --final`，一次性完成 `configgen`、`ifgen`、`archmap`、`archgate (AG-01..04, AG-06)`、`resgate (RG-01..04)`、JSON Schema、Pipeline DAG 校验、双平台 `golangci-lint`、三系统交叉编译与 Go/C++ 集成测试。
