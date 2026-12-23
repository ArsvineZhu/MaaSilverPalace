# MaaSilverPalace 架构规范

本规范定义 MaaSilverPalace 在 **Go (`CGO_ENABLED=0`) + MaaFramework 6.0 (`maa-framework-go/v4`)** 下的硬性工程不变量。每条规则均由编译器或自动化门禁直接判定。

## 一、门禁分级与零兼容残留

1. **门禁强度优先序**：Go 编译期类型与可见性约束 > `go/packages` + `go/types` + `go/ast` 静态语义门禁（`tools/archgate`） > Draft 2020-12 JSON Schema 与 DAG 引用门禁（`scripts/resgate.py`、`scripts/verify_repo.py`）。
2. **单态结构（零兼容层）**：每个概念在全仓只保留唯一实现与唯一真源。旧 Python 运行时（`src/`、`agent/`、`assets/setup/`）整体移除，严禁引入 `legacy`、`compat`、`shim`、`*_old`、`*_bak` 或泛化垃圾桶包名（`utils`、`helpers`、`common`、`misc`）。
3. **事故即门禁**：来自 MaaEnd 生产运营与实机排查的高危事故（如 `GetController()` 重复调用 UAF、Agent IPC 并发死锁、右上角 `+` 误触、薄覆盖层丢失 `roi`）全部固化为编译期/CI 机检规则。

## 二、5 层严格单向 DAG（`AG-01`..`AG-05`）

```text
L0  internal/contract, internal/config, internal/platform
 <- L1  internal/vision, internal/c3
 <- L2  internal/ariadne
 <- L3  internal/domain/{dailies, combat, bounties, hilbert, coffeehouse, scarletgambit}
 <- L4  internal/catalog, internal/host, internal/cli
 <- L5  cmd/maasp, cmd/launcher, tools/{configgen, archgate, ifgen}
```

- **单向依赖（`AG-01`）**：下层严禁导入上层。
- **领域横向隔离（`AG-02`）**：L3 六个业务域彼此零交叉导入；跨域编排只允许出现在 L4 `catalog` / `host` / `cli` 或声明式管线入口。
- **特权能力收口（`AG-03`）**：
  - `.GetController()` 与 `.GetResource()` 仅限 `internal/platform/session.go`；
  - `maa.AgentServer*` 仅限 `internal/host`；
  - `os/exec`、`syscall`、`golang.org/x/sys`、`unsafe` 仅限 `internal/platform`、`cmd/launcher` 与 `tools/*`。
- **单通道 IPC 串行化（`AG-04`）**：`vision`、`c3`、`ariadne`、`domain/*` 严禁启动 `go func()` 并发访问会话。
- **纯 Go 零 CGO（`AG-05`）**：全仓禁止 `import "C"`，确保单机交叉编译 Windows / Linux / macOS 零 C 工具链依赖。

## 三、单一真相源与资源契约（`AG-06`..`AG-08`, `RG-01`..`RG-04`）

1. **配置代码生成**：`config/registry.toml` 经 `tools/configgen` 生成 `internal/config/generated.go`（`--check` 保证零漂移）；业务层严禁硬编码已注册阈值或裸 `sp://...` 字符串（`AG-06`）。
2. **接口清单确定性编译**：`assets/interface.json` 经 `tools/ifgen` 校验与编译，发布阶段通过 `ifgen --release` 生成扁平化根目录 `interface.json`。
3. **体积与密度预算**：
   - 单 `.go` 文件 `<= 700` LOC（`AG-08`）；
   - 单管线 JSON `<= 350` LOC 且 `<= 20` 节点（`RG-01`）；
   - 单数据分片 JSON `<= 600` LOC（`RG-01`）；
   - 生产代码总预算 `<= 28,500` LOC，测试代码占生产代码比例严格维持在 **`15.0%`–`20.0%`**（`scripts/loc.py --budget`）。
