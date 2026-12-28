# MaaSilverPalace 架构原则与核心符号速查

本规范定义 **MaaSilverPalace (MaaSP)** 在 **MaaFramework 6.0 + Go (`maa-framework-go/v4`) + C++20 (`native/sp_native`)** 下的架构不变量、静态门禁与核心符号参考。

---

## 一、5 层严格单向 DAG

```text
L0  internal/contract, internal/config, internal/platform  (<- native/sp_native 仅在 native_bridge.go 绑定)
 <- L1  internal/vision, internal/c3
 <- L2  internal/ariadne
 <- L3  internal/domain/*
 <- L4  internal/catalog, internal/host, internal/cli
 <- L5  cmd/maasp, cmd/launcher, tools/{archgate, validate_schema.py, capturesync}
```

- **单向依赖与域隔离**：下层严禁导入上层；L3 各 `internal/domain/*` 之间零横向导入，跨域编排只允许出现在 L4 或声明式 Pipeline。
- **C++20 原生实时核边界**：`native/sp_native` 动态库**仅**通过 L0 `internal/platform/native_bridge.go` 加载与调用；Go 侧通过 `sync.RWMutex` 管理句柄生命周期，业务层不直接接触底层 FFI。
- **单一真源（零代码生成）**：`assets/interface.json` 与纯 ASCII `assets/tasks/**/*.json` 为声明式唯一真源；运行态配置直接维护于 `internal/config/config.go`（本地覆盖放未跟踪的 `local.toml`）。

---

## 二、静态门禁与 Schema 契约

### 2.1 `tools/archgate`（`AG-01..04, AG-06`）

| 规则编号  | 强制约束                                                                                                                  | 修复方式                                              |
| :-------- | :------------------------------------------------------------------------------------------------------------------------ | :---------------------------------------------------- |
| **AG-01** | 严格五层单向依赖 DAG；L3 兄弟域与 `cmd/*` 之间禁止横向导入；生产代码禁止导入 `tests/` 或 `tools/`                         | 共享能力下沉至 L1/L2，跨域编排放到 L4 或 Pipeline     |
| **AG-02** | `syscall`、`unsafe`、`os/exec` 与 `golang.org/x/sys/*` 仅限 `internal/platform`、`cmd/launcher`、`tools/`                 | 系统调用与进程拉起封装进 `internal/platform`          |
| **AG-03** | `maa.Init`/`maa.AgentServer*` 仅限 `internal/host`；`GetController()`/`GetResource()` 仅限 `internal/platform/session.go` | 在回调入口构造 `platform.NewSession(...)` 向下传参    |
| **AG-04** | `vision`、`c3`、`ariadne`、`domain/*` 严禁裸起 `go func()` 并发访问会话                                                   | 改为在当前回调线程内串行执行                          |
| **AG-06** | `internal/` 非 CLI 生产代码禁止 `fmt.Print*` / `log.*`                                                                    | 统一调用 `diag.Emit`（`DiagStream`）写入 `diag.jsonl` |

### 2.2 官方 JSON Schema 与 Pipeline 契约（`tools/validate_schema.py`）

- 校验目录 `tools/schema/`：`interface.schema.json`、`interface_import.schema.json`、`interface_config.schema.json`、`pipeline.schema.json`、`custom.action.schema.json`、`custom.recognition.schema.json`。
- 执行入口：`npm run check:schema`（`uv run python tools/validate_schema.py`）与 `npm run check`（`maa-tools check`）。
- Pipeline 与 `assets/interface.json` 必须通过 JSON Schema 校验、节点 DAG 悬空引用检查以及 Custom 动作/识别器双端注册校验。

---

## 三、核心模块与符号速查表

| 术语 / 模块          | 代码包 / 符号                                                                                               | 定义与职责                                                                                                                                           |
| :------------------- | :---------------------------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------------- |
| 统一契约与错误码     | `internal/contract` (`Fault`, `ErrorCode`, `Rect`)                                                          | L0 零依赖契约，定义 `1280×720` 基准几何、安全整数上限 `2^53 - 1` 与退出码（`0`/`1`/`2`/`3`/`4`）                                                     |
| 强类型运行态配置     | `internal/config` (`Snapshot`)                                                                              | 运行态配置结构体快照，支持从未跟踪的 `local.toml` 覆写本地参数                                                                                       |
| 借用句柄会话         | `platform.Session` (`internal/platform/session.go`)                                                         | 对 `*maa.Context` 的唯一安全封装：单次借用 `GetController()`/`GetResource()`、`ipcMu` 串行化 IPC、`CacheImageInto` 零拷贝复用及 `DecodeActionParams` |
| 单账号本地状态存储   | `platform.LocalStateStore` (`internal/platform/local_state.go`)                                             | 持久化至 `<PI_USER_DATA_DIR>/state/local_state.json`，原子写入与 PID/TTL 陈旧锁恢复，保存镜头标定、设置快照、已确认队伍与解锁提示（无日常跳过账本）  |
| 输入总线与前台租约   | `platform.InputBus` (`internal/platform/inputbus.go`)                                                       | L0 唯一输入协调器；验证前台游戏 HWND/PID，跟踪本动作持有键位，退出/失焦时通过 `ReleaseOwned()` 精确释放                                              |
| 原生桥接与实时核     | `platform.SilverCueHandle` / `LocateMinimapLCN` (`internal/platform/native_bridge.go` + `native/sp_native`) | C++20 桥接层：`SilverCue`（`5ms` WASAPI + 60Hz 视觉融合，`AV=62/62`）与 `LocateMinimapLCN`（`~5.9ms` 4 槽 LRU 底图 LCN 金字塔定位）                  |
| Go 视觉原语引擎      | `vision.Engine` (`internal/vision`)                                                                         | L1 视觉门面：积分图 `TM_CCOEFF_NORMED` 模板匹配、HSV 直方图相关性、8-连通域、帧指纹、`CloneRGBA`/`CloneROI` 与 `LocaleChain` 双语 OCR 归一化         |
| 键位与布局解析       | `c3.ResolveLayout(sess)` (`internal/c3/layout.go`)                                                          | 读取 PI v2 `setting/Keymap.json` 对 `Interface/AutoFight.json` 17 个扁平键位目标的覆盖值，解析为运行期 VK 键位布局                                   |
| 抢占式战斗执行器     | `c3.PreemptiveExecutor` / `c3.SingleConsumerArbiter` (`internal/c3/preempt_executor.go`)                    | 声明式配队战斗执行器：确保单条预警事件只有一个消费者，支持按优先级抢占普攻连招并在取消/切换时通过 `ReleaseOwnedKeys` 清理按键                        |
| 战斗退出守卫         | `c3.ExitGuard` (`internal/c3/exit_guard.go`)                                                                | 活跃战斗 HUD 期间按 `5s` 节流执行退战 OCR，HUD 隐藏时立即检查 `pause_exit_nodes`，区分周本生存、转阶段、结算横幅与领奖信标                           |
| 3D 目标寻路器        | `c3.FindNavigator` (`internal/c3/find_navigator.go`)                                                        | 面向常驻副本、周本与希尔伯特旅馆的 `FIND + TRIGGER` 3D 接近与目标交互驱动                                                                            |
| Ariadne 跨场景路由   | `ariadne.Router` / `ariadne.SettingsGuard` (`internal/ariadne`)                                             | L2 `sp://<area>/<node>` URI 加权 Dijkstra 路由（暴露 `Scene_NavigateToTarget`）；`SettingsGuard` 进战快照/切换简化模式与锁定北向并在退出时无条件还原 |
| L3 隔离业务域        | `internal/domain/{bounties,coffeehouse,combat,dailies,gifting,hilbert,prologue,scarletgambit,tradeport}`    | 彼此零交叉导入（`AG-01`）的 9 个业务包                                                                                                               |
| 接口清单加载器       | `catalog.LoadProject` (`internal/catalog/project.go`)                                                       | 解析并校验手写 `assets/interface.json` 与 `import[]` 任务切片                                                                                        |
| 运行时宿主与双端注册 | `host.Runtime` (`internal/host/runtime.go`)                                                                 | 统一注册全部 Go Custom 动作/识别器，同时服务 `Resource`（CLI / 测试）与 `AgentServer`（GUI IPC），挂载 `PreflightTaskerSink` 预检                    |
| 架构门禁检查器       | `tools/archgate`                                                                                            | 基于 `go/packages` + `go/types` + `go/ast` 的静态检查器（`AG-01..04, AG-06`）                                                                        |
