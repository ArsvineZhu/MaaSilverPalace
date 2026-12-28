---
name: go-agent-guide
description: MaaSilverPalace Go Agent 与 C++20 sp_native 项目增量规范。建立在上位通用协议层 maafw-custom 之上，补充四类 Go 算法核、native/sp_native FFI 并发安全、五层 DAG、单次借用 Session、LocalStateStore、17 热键合并与验收命令。编写或修改 internal/ 或 native/sp_native/ 时与 maafw-custom 叠加读取。
---

# MaaSilverPalace Go Agent 与 C++20 原生核增量规范

> **双层关系**：本文件是《白银之城》**项目增量层**，Custom 接口通用语义与生命周期护栏以 [maafw-custom](../maafw-custom/SKILL.md) 为准，本文聚焦本仓库 Go + C++20 架构硬约束。完整工程细节见 [docs/architecture/principles.md](../../../docs/architecture/principles.md) 与 [docs/development/playbook.md](../../../docs/development/playbook.md)。

## 职责边界（4 类 Go 核 + C++20 原生核）

**Pipeline 管流程，原生算法核管难点。** Go 与 C++20 仅承载以下高频实时或算法逻辑：

1. 3C 空间导航与镜头控制（`internal/c3`、`internal/vision`）
2. 高频实时战斗内核（QTE、阵容识别、双段大招与简化协同）
3. 咖啡工坊局内多单配料识别与 QTE（`internal/domain/coffeehouse`）
4. 红藤秘弈牌局识别与组合搜索（`internal/domain/scarletgambit`）
5. **C++20 `native/sp_native`**：`SilverCue` 音画融合与 `LocateMinimapLCN` 缓存式 LCN 金字塔，经 `purego` FFI 调用，句柄读写必须以 **`sync.RWMutex`** 保护。

## 五层单向依赖 DAG（`tools/archgate` 强制校验）

```text
L0 contract/config/platform ← L1 vision/c3 ← L2 ariadne ← L3 domain/* ← L4 catalog/host/cli ← L5 cmd/* + tools/*
```

- `AG-01`..`AG-04`、`AG-06` 自动拦截越层依赖、`L3` 兄弟域耦合与 IPC/句柄违规。
- `vision`/`c3`/`ariadne`/`domain/*` 严禁裸起 `go func()`（`AG-04`），防止跨协程并发触发 Agent IPC 响应错位。

## 接口断言与双端注册

- 每个注册到 MaaFramework 的 Custom 类型必须在**定义文件**中写出编译期接口断言：
  ```go
  var _ maa.CustomActionRunner      = (*MyAction)(nil)
  var _ maa.CustomRecognitionRunner = (*MyRecog)(nil)
  ```
- 新增或重命名组件时必须同步两处：
  1. `internal/host/runtime.go` 双端注册（`BindResource` 与 `RunAgentServer` 内的 `maa.AgentServerRegisterCustom*`）；
  2. `tools/schema/custom.action.schema.json` 或 `tools/schema/custom.recognition.schema.json`。

## 句柄安全与跨帧图像拷贝

- **单次借用 `platform.Session`（`AG-03`）**：`GetController()` 与 `GetResource()` 全仓仅限 `internal/platform/session.go` 创建 `Session` 时各调用一次并判空，禁止在其他文件直接调用。
- **跨帧拷贝**：在下一次截帧（screencap）前，需要留存或比对的图像与区域必须调用 `vision.CloneRGBA` / `platform.CloneROI`，严禁复用借用缓冲。
- 识别未命中时返回 `nil, false`，避免污染识别详情。

## 状态持久化、热键解析与可观测性

- **固定账号本地状态**：`LocalStateStore` 落盘路径为 `PI_USER_DATA_DIR/state/local_state.json`，严禁写入只读安装目录。
- **17 热键运行时合并**：所有 3D / 战斗按键必须通过 `c3.ResolveLayout(sess)` 解析（合并 `Session.NodeActionVK` 与 `config.Input.Keymap`），并由 `InputBus.ReleaseOwned()` 仅释放本进程持有的按键。
- **UI 反馈与结构化诊断**：面向界面的进度/提示走 `_GO_SERVICE_FOCUS_`（`platform.EmitFocus`）；核心 `CustomAction` 主循环必须在启动、状态切换、关键分值与退出原因处调用 `diag.Emit` 输出 JSONL 诊断日志。

## 构建与验收命令

```bash
uv run python scripts/build_sp_native.py      # 编译 C++20 sp_native 动态库
uv run python scripts/verify_repo.py --dev    # 开发期校验（静态门禁 + archgate + lint + tests-fast）
uv run python scripts/verify_repo.py --final  # 发版/合入前全仓终态验收（含三平台构建与 C++ 集成测试）
```
