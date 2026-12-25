# MaaSilverPalace 架构规范

本规范定义 MaaSilverPalace 在 **MaaFramework 6.0 + 跨平台原生 Agent（默认 Go `maa-framework-go/v4`，按需兼容 C++/ONNX）** 下的工程不变量，直接服务于清晰架构、借用句柄安全与可观测性。

## 一、门禁定位与单态结构

1. **门禁服务于架构，不做形式化束缚**：依靠 Go 编译期类型与可见性约束、`tools/archgate`（分层 DAG、特权收口、句柄与并发安全）及 `scripts/resgate.py` / `scripts/verify_repo.py`（Schema 与 Pipeline 引用完整性），不设机械的行数上限或测试占比上限。
2. **单态结构（零兼容层）**：每个概念在全仓保留唯一实现与唯一真源。已移除旧 Python 运行时（`src/`、`agent/`），避免引入无意义兼容垫片。
3. **事故即门禁**：来自 MaaEnd 生产运营与实机排查的高危事故（如 `GetController()` 重复调用 UAF、Agent IPC 并发死锁、右上角 `+` 误触、悬空节点引用）固化为自动检查规则。

## 二、5 层严格单向 DAG（`AG-01`..`AG-04`, `AG-06`）

```text
L0  internal/contract, internal/config, internal/platform
 <- L1  internal/vision, internal/c3
 <- L2  internal/ariadne
 <- L3  internal/domain/*
 <- L4  internal/catalog, internal/host, internal/cli
 <- L5  cmd/maasp, cmd/launcher, tools/{configgen, archgate, ifgen}
```

- **单向依赖（`AG-01`）**：下层严禁导入上层；L3 业务域之间零交叉导入，跨域编排只允许出现在 L4 `catalog` / `host` / `cli` 或声明式管线入口。
- **特权能力收口（`AG-02` / `AG-03`）**：
  - `os/exec`、`syscall`、`golang.org/x/sys`、`unsafe` 仅限 `internal/platform`、`cmd/launcher` 与 `tools/*`（`AG-02`）；
  - `.GetController()` 与 `.GetResource()` 仅限 `internal/platform/session.go`，`maa.AgentServer*` 仅限 `internal/host`（`AG-03`）。
- **单通道 IPC 串行化（`AG-04`）**：`vision`、`c3`、`ariadne`、`domain/*` 严禁启动 `go func()` 并发访问会话。
- **结构化遥测（`AG-06`）**：`internal/` 非 CLI 生产代码通过 `platform.DiagStream` 输出结构化日志，禁止直接使用 `fmt.Print*` / `log.*`。
- **按问题本质技术选型**：默认构建采用 `CGO_ENABLED=0` 便于单机交叉编译，但不将其设为教条——涉及原生 ONNX/C++ 视觉或独立推理能力时按需选用。

## 三、单一真相源与资源契约（`RG-01`..`RG-04`）

1. **配置代码生成**：`config/registry.toml` 经 `tools/configgen` 生成 `internal/config/generated.go`（`--check` 保证零漂移）。
2. **接口清单确定性编译**：`assets/interface.json` 经 `tools/ifgen` 校验与编译，发布阶段通过 `ifgen --release` 生成扁平化根目录 `interface.json`；多语系资源目录作为可选覆盖层按需配置。
3. **资源与管线完整性**：
   - 管线 JSON 按分组子目录放置，遵循节点前缀约定（`RG-02`）；
   - 禁止重复节点 ID、零悬空 `next`/`on_error`/`[Anchor]` 引用，且所有识别模板文件必须存在（`RG-04`）。
