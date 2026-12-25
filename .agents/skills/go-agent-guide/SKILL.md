---
name: go-agent-guide
description: MaaSilverPalace Go Agent / Custom 组件编写指南。规范 CustomAction 与 CustomRecognition 职责边界、maa-framework-go v4 借用句柄生命周期、编译期接口断言、诊断日志与五层 DAG 约束。在编写、修改或审查 internal/ 下的 Custom 组件、视觉/3C 原语或 host 注册代码时加载使用。
---

# MaaSilverPalace Go Agent 编写指南

完整工程背景见 [docs/coding-standards.md](../../../docs/coding-standards.md) 与 [docs/playbook/PLAYBOOK.md](../../../docs/playbook/PLAYBOOK.md)。

## 职责边界

**Pipeline 管流程，Go 管难点。** Go Custom 严格收敛到四类高频实时或算法核：
1. 3C 空间导航与镜头控制（`internal/c3`、`internal/vision`）
2. 高频实时战斗内核（QTE、阵容识别、双段大招与简化协同）
3. 咖啡工坊局内多单配料识别与 QTE（`internal/domain/coffeehouse`）
4. 红藤秘弈牌局识别与组合搜索（`internal/domain/scarletgambit`）

禁止在 Go 里编写大段本可用纯 Pipeline 表达的 2D 菜单导航、大厅选关、弹窗点击与静态领奖逻辑。所有坐标与图像以 **1280×720** 为基准。

## 编译期接口断言与统一注册

- 每个注册到 MaaFramework 的 Custom 类型必须在**定义该类型的文件**中写出编译期接口校验：
  ```go
  var _ maa.CustomActionRunner      = (*MyAction)(nil)
  var _ maa.CustomRecognitionRunner = (*MyRecog)(nil)
  ```
- 所有 Custom 组件统一在 `internal/host/runtime.go` 中双端注册（`BindResource` 与 `RegisterAgentServer`），注册名必须与 Pipeline 中的 `custom_action` / `custom_recognition` 完全一致。

## 借用句柄生命周期（`maa-framework-go v4`）

回调收到的 `*maa.Context`、`*maa.Tasker`、`*maa.Controller`、`*maa.Resource` 全部是**借用视图**：

- **只在本次回调内使用**：回调返回后对象即失效，禁止存进包级变量、长生命周期结构体或回调返回后仍在运行的 goroutine。
- **单次获取向下传递（`AG-03`）**：`GetController()` 与 `GetResource()` 全仓仅限 `internal/platform/session.go` 创建 `Session` 时各调用一次并判空；重复调用会销毁上一次返回的对象，引发释放后使用（UAF）随机崩溃。
- **禁止裸起 `go func()`（`AG-04`）**：`vision`/`c3`/`ariadne`/`domain/*` 内禁止跨协程并发调用 MaaFramework Agent IPC。
- **识别未命中返回 `nil, false`**：不要在未命中时返回非空的 `CustomRecognitionResult` 污染识别详情（仅明确需要诊断数据时例外）。
- **按需技术选型**：默认构建可使用 `CGO_ENABLED=0` 简化跨平台产物，但不设教条——涉及原生 C++/ONNX 视觉推理时按问题本质选用。

## 可观测性与验证

- 核心 `CustomAction` 主循环必须在启动、状态切换、关键识别分值、执行决策与退出原因处输出 `diag.Emit(domain, event, fields)`，保证 `dist/gui/debug/diag.jsonl` 可独立复盘。
- 严格遵守五层单向 DAG（`L0 contract/config/platform ← L1 vision/c3 ← L2 ariadne ← L3 domain/* ← L4 catalog/host/cli ← L5 cmd/* + tools/*`）与 `L3` 兄弟域零耦合（`AG-01`）。
- 改动 Go 代码后用 `uv run setup-workspace` 增量重编本地热工作区，并执行：
  ```bash
  uv run python scripts/verify_repo.py archgate lint tests
  ```
