<!-- repo-kit: allow length reason="authoritative master specification" -->
# MaaSilverPalace Go 完全重写总体架构规范与工程治理契约

> **执行契约（面向开发者与 AI 编码代理）**：本文档是 `MaaSilverPalace`（《白银之城》自动化平台）由 Python 3.14 运行时整体重写为 **纯 Go (`CGO_ENABLED=0`) 运行时 + MaaFramework 6.0 原生动态库 + 仅开发期 Python 校验工具链** 的唯一权威设计规格（Design Spec）。设计融合 **MaaEnd（终末地 MAA 生产级 Go 运营经验）**、**Comfy-Workbench（编译级 Go AST/Types 门禁与单一配置契约）** 与 **MaaSilverPalace 既有五层单向依赖思想及 Ariadne 路由模型**，严格遵循《AntiRLHF 宪法》（单态演进、零兼容垫片、零过程脚手架残留）。

**一句话目标**：以 **纯 Go (`CGO_ENABLED=0`, `maa-framework-go/v4` + `purego`) 单体二进制 `maasp` + 原生引导器 `MaaSilverPalace`** 彻底替代全部 Python 运行时代码（`src/maasp/`、`agent/*.py`）与 C#/PowerShell/内嵌 Python 打包链路（`OnlineLauncher.cs`、`install_runtime.ps1`、`launch_gui.py` 内嵌环境），原生对接 **MXU (`PI v2.13`)**、支持 **官服 / B服 / 国际服** 多渠道与 **Windows / Linux / macOS / ADB / PlayCover** 跨平台控制器体系，保留并强化 `L0..L4` 五层单向依赖与六大零互导业务域，生产代码严格受 `tools/archgate`、`tools/configgen`、`tools/ifgen`、`.golangci.yml` 与 `15.0%–20.0%` 高信噪比测试预算约束。

---

## 一、实证审计与架构裁决（Superpowers Approaches Analysis）

### 1.1 既有 Python 基线（`e752432`）痛点与 MaaEnd 生产对标

| 维度 | Python 基线 (`e752432`) | MaaEnd 生产架构 (`261af40c`) | 本规范最终裁决 |
| --- | --- | --- | --- |
| **终端分发体积与环境脆弱性** | 离线包需捆绑 `python-3.14-embed`、`numpy`、`opencv-python-headless`；在线包需 968 行 C# `OnlineLauncher.cs` + 466 行 `install_runtime.ps1` + `uv.exe` 现场建 `.venv`，极易受杀软、SSL 证书与路径编码干扰 | 终端发布包 **零 Python 运行时**；`agent/go-service` 为 `CGO_ENABLED=0` 纯 Go 单二进制（`purego` 动态加载 `maafw/`），Ubuntu CI 一键交叉编译 Win/Linux/macOS | **运行时 100% 纯 Go (`CGO_ENABLED=0`)**：交付 `agent/maasp(.exe)` 与原生引导器 `MaaSilverPalace(.exe)`（内置 `.syso` 图标与多镜像并发测速下载），彻底废除终端内嵌 Python、`uv.exe`、C# 与 PowerShell 引导脚本 |
| **MaaFramework FFI 符号与生命周期** | Python `maafw` wheel 绑定单一版本；曾踩 `AgentServer` 内误调 `MaaWin32ControllerCreate` 与回调重入死锁 | `maa-framework-go/v4` 要求全量符号一次性解析；回调内二次调用 `Tasker.GetController()` 会销毁前次句柄触发 UAF；多线程并发调用 `Tasker.Stopping()` 会冲乱 IPC Socket | **锁定 `maa-framework-go/v4 v4.0.0`（实测与 `MaaFramework v6.0.0+` 符号表完全兼容）**，并在 `L0` 封装唯一 `platform.Session`：单次获取 `Tasker`/`Controller`、`sync.Mutex` 串行化全部 IPC 与 `Stopping()`、`CacheImageInto` 复用 `*image.RGBA` 帧缓冲；`archgate` `AG-03` 物理封禁外部直接调 `.GetController()` |
| **目录读写分离与进程孤儿防护** | 默认向安装根目录写入 `logs/diag.jsonl` 与配置，macOS `.app` 包或受限目录无法运行；MXU 崩溃时 Agent 可能残留锁死 DLL | `pienv` 解析 `PI_USER_DATA_DIR` 严格分离只读 `InstallDir` 与可写 `UserDataDir`；`parentwatch` 每秒监控父进程句柄并在宿主退出时立即自毁；Windows 重定向 `STD_ERROR_HANDLE` 落盘崩溃栈 | **全量吸收 `pienv` + `InstallDir/UserDataDir` + `parentwatch` + `stderr_windows` + `TaskerSink` 预检**（Auto-HDR 位掩码检测、窗口遮挡双检、宽高比校验、停止态错误过滤） |
| **多服（官服 / B服 / 国际服）与跨平台** | 仅支持 Windows 官服硬编码路径与 Win32 控制器 | `pretask/launchgamepc` 统一建模 `CN` / `Bilibili` / `Global` / `Steam` / `Epic` 注册表、SDK DLL 识别、双阶段唤醒启动器与多端控制器 | **一等公民多渠道与多端控制器**：`config/registry.toml` 与 `internal/platform` 统一建模 `official_cn`、`bilibili_cn`、`global`，支持 SDK 特征识别、B服登录弹窗分支与 `Win32 / Linux / MacOS / Adb / PlayCover` 控制器拓扑 |
| **内部包组织与防腐化治理** | 五层单向 DAG（25.3k LOC Python），但动态语言重构时依赖 Python AST 脚本兜底 | `agent/go-service` 平铺 35+ 业务目录并共享 `pkg/`、`common/` 万能包，功能横向耦合风险高 | **拒绝平铺万能包，融合五层单向 DAG + `Comfy-Workbench` 编译级 `tools/archgate`**：以 `go/packages` + `go/types` + `go/ast` 强制六大领域包零互导、零裸 goroutine、零未登记魔法数字 |
| **图像计算与 Python/原生语言边界** | 为 6 类轻量像素运算引入整个 `opencv-python-headless` + `numpy` | 复杂 3D Navmesh 放 `cpp-algo`（C++），其余识别与求解器放 `go-service` + MaaFW 原生算子 | **纯 Go 视觉算子核 + MaaFW C++ 原生 OCR/TemplateMatch**：审计确认现有全部像素操作（32×18 指纹、零均值单位范数 NCC、小地图圆环 HSV 8 连通域、360° 余弦视锥点积、咖啡工坊 `<4ms` 瓦片匹配与速度前馈 QTE）在纯 Go 下耗时 `<0.3–1.8ms`，零 CGO 即可超越原 Python/NumPy 性能；**Python 严格退居开发期工具链**（`scripts/` 下的 Schema Draft 2020-12 校验、资源门禁 `RG-01..RG-04`、LOC 预算与发布打包编排） |

### 1.2 三种候选方案比选

1. **方案 A：模仿 MaaEnd 平铺 `go-service` + `cpp-algo` 双进程混编（否决）**
   - 《白银之城》当前无 Recast 3D 网格寻路需求，引入 CMake C++ 第二 Agent 进程会使构建复杂度翻倍、破坏 `CGO_ENABLED=0` 单机极速交叉编译，且平铺目录违背零横向耦合原则。
2. **方案 B：仅将 `agent/main.py` 换壳为 Go，复杂求解器（红藤秘弈、3C）保留 Python 子进程（否决）**
   - 终端仍需分发 Python 运行时，且跨进程帧图像序列化开销彻底摧毁 20–30 Hz `CombatKernel` 与 `<4ms` 咖啡工坊实时环路。
3. **方案 C（选定方案）：纯 Go 五层微内核单二进制运行时（`cmd/maasp` + `cmd/launcher`）+ 编译级 `tools/{archgate,configgen,ifgen}` + 开发期轻量 Python 校验脚本**
   - 终端发布包仅含 `MaaSilverPalace(.exe)` / MXU、`maafw/` 原生运行库、`agent/maasp(.exe)`、`interface.json`、`resource/`、`data/`、`locales/`，**零 Python、零 CGO、零 PowerShell**。
   - `cmd/maasp` 单一可执行文件同时承担三种角色：（1）MXU `AgentServer` 守护进程（`maasp <socket_id>` 或 `maasp agent <socket_id>`）；（2）MXU `PI v2.7+` 预任务执行器（`maasp --pretask LaunchGame <option_json>`）；（3）开发者与高阶玩家全功能 `gh` 风格命令行（`maasp <noun> <verb>`）。

---

## 二、目标仓库拓扑、五层单向依赖法则与机器门禁

### 2.1 目标仓库目录树（单态交付，零旧 Python 运行时残留）

```text
MaaSilverPalace/
├── go.mod                              # 单一 Go 模块 github.com/ArsvineZhu/MaaSilverPalace (CGO_ENABLED=0)
├── go.sum
├── .golangci.yml                       # Comfy-Workbench 同级 v2 静态检查配置
├── pyproject.toml                      # 仅含开发期校验依赖 (jsonschema, ruff, basedpyright)
├── uv.lock
├── config/
│   ├── registry.toml                   # 全栈唯一调优阈值、安全参数与多服渠道元数据真相源
│   └── daily_profile.json              # 可选日常编排默认配置模板
├── assets/
│   ├── interface.json                  # tools/ifgen 自动生成的 PI v2.13 清单（字节级零漂移）
│   ├── branding/                       # logo-512.png 与多尺寸 logo.ico
│   ├── locales/
│   │   ├── logo.png
│   │   └── interface/{zh_cn,en_us}.json
│   └── resource/                       # 统一多语系 MAA 资源根（RG-01..RG-04 守护）
│       ├── base/{image,model,pipeline}/
│       ├── zh_cn/pipeline/
│       └── en_us/pipeline/
├── data/                               # 领域分片数据集（运行时可热更，Schema 强校验）
│   ├── bounties/layout.json
│   ├── coffeehouse/ui_layout.json
│   ├── combat/{meta_and_categories.json,stages/*.json}
│   ├── hilbert/layout.json
│   └── scarlet_gambit/{*.json,informants/*.json,ui_layout/*.json}
├── schemas/                            # 14 份 JSON Schema (Draft 2020-12)
├── cmd/
│   ├── maasp/main.go                   # 统一入口：MXU AgentServer / --pretask / maasp CLI
│   └── launcher/                       # 原生纯 Go 在线/离线引导器 MaaSilverPalace(.exe)
│       ├── main.go
│       └── rsrc_windows_amd64.syso     # 由 logo.ico 生成的原生 PE 图标资源
├── internal/
│   ├── contract/                       # [L0a] 零内部依赖叶包：错误码、渠道/控制器枚举、几何值类型、窄端口契约
│   ├── config/                         # [L0b] configgen 生成的强类型快照 generated.go 与 TOML 覆盖加载器
│   ├── platform/                       # [L0c] pienv 路径分离、单次取柄 Session、Viewport 红线、InputBus、DiagStream、ParentWatch、多服启动与系统预检 (*_windows.go / *_other.go)
│   ├── vision/                         # [L1a] 纯 Go 视觉算子核（NCC、HSV 直方图、8 连通域、缩放、32x18 指纹）、可重入 OCR/模板识别、FrameContext 与 LocaleChain
│   ├── c3/                             # [L1b] Actuators3C、小地图罗盘/雷达、QTE 传感器、CameraServo、Homing/Approach/Unstuck 技能与 25Hz CombatKernel
│   ├── ariadne/                        # [L2]  sp:// 状态 URI、topology.json、2D 优先 Dijkstra 路由、栈回退、9 页签 SettingsGuard 与 SP_AriadneGoto
│   ├── domain/                         # [L3]  六大平行孤岛业务域（严禁横向互导！）
│   │   ├── dailies/                    # 邮件/产业/漫游待办/侦探通行证/活动 + DailyProfile 编译器 + FailureCollector 批处理
│   │   ├── combat/                     # 24 座分片历练副本目录、体力保底护栏、BoundedArenaController 与 SP_StaminaCombatRun
│   │   ├── bounties/                   # 零体力悬赏缉录、线索准星 NCC 双击与扇形巡视、SP_BountyRun
│   │   ├── hilbert/                    # 零体力希尔伯特旅馆 10 状态封闭肉鸽状态机、SP_HilbertRun
│   │   ├── coffeehouse/                # <4ms 零 OCR 自模板 NCC+HSV 配料求解、温度/奶泡前馈 QTE、SP_Coffee_MatchLoop
│   │   └── scarletgambit/              # 红藤秘弈 68 知情者/6 角色/9 牌型完整编译器、4 步计分引擎、CRN 蒙特卡洛弃牌 EV、蜡封与商店规划器、3 识别器 + 3 动作
│   ├── catalog/                        # [L4a] 任务、31 项选项（含官服/B服/国际服渠道）、4 套玩家预设、多端控制器与 PI v2 编译器
│   ├── host/                           # [L4b] 唯一 maa.Init/Release 所有者、16 项自定义组件注册、TaskerSink 预检（HDR/遮挡/比例/停止态）、Pretask 分发与组合根
│   └── cli/                            # [L4c] gh 风格 noun-verb 命令行、Socket 自动识别、--json 统一信封（JS 安全整数上限）与退出码映射
├── tools/
│   ├── archgate/                       # 基于 go/packages + go/types + go/ast 的编译级架构门禁 (AG-01..AG-08)
│   ├── configgen/                      # config/registry.toml -> internal/config/generated.go
│   └── ifgen/                          # internal/catalog -> assets/interface.json (及发布根扁平化渲染)
├── tests/
│   └── integration/                    # 基于真实 MaaFramework 6.0 C++ 引擎 + CustomController 的跨层管线回归测试
├── scripts/                            # 开发期/CI 脚本：verify_repo.py, resgate.py, loc.py, gen_architecture_map.py, bundle_release.py
└── docs/                               # 重构后的单一索引文档树（INDEX.md, playbook/, architecture/, game/, domains/, superpowers/）
```

### 2.2 五层单向依赖 DAG 与编译级门禁矩阵（`tools/archgate`）

严格单向依赖顺序：
`contract` ← `config` ← `platform` ← `{vision, c3}` ← `ariadne` ← `domain/{dailies,combat,bounties,hilbert,coffeehouse,scarletgambit}` ← `catalog` ← `host` ← `cli` ← `cmd/{maasp,launcher}`。
（注：`c3` 可依赖同层基础原语 `vision`，`vision` 不反向依赖 `c3`；`catalog` 仅依赖 `contract` 与 `config`，保持纯声明零副作用。）

| 门禁编号 | 检查层级 | 精确判定规则 |
| --- | --- | --- |
| `AG-01` | `go/packages` 导入图 | 严格向下依赖；`internal/domain/<a>` 严禁导入任何 `internal/domain/<b>` (`a != b`)；任何生产包不得导入 `tools/*` 或 `tests/*` |
| `AG-02` | `go/types` 系统能力收口 | `syscall`、`golang.org/x/sys/*`、`os/exec`、`unsafe` 仅允许出现在 `internal/platform`、`cmd/launcher` 与 `tools/*` |
| `AG-03` | `go/types` Maa 句柄安全 | `maa.Init`、`maa.Release`、`maa.AgentServer*` 仅允许出现在 `internal/host`（及集成测试）；`.GetController()` 与 `.GetResource()` 在生产代码中**仅允许出现在 `internal/platform/session.go`**，从编译期根绝 MaaEnd 发现的二次调用悬垂句柄崩溃 |
| `AG-04` | `go/ast` 并发派生收口 | `*ast.GoStmt`（`go ...`）在 `internal/` 下仅允许出现在 `internal/platform`（父进程监控）与 `internal/host`、`cmd/launcher`（并发镜像测速）；`vision`、`c3`、`ariadne`、`domain/*` 零裸 goroutine，彻底杜绝并发读写同一 Agent IPC Socket |
| `AG-05` | `go/types` 网络监听收口 | `internal/` 生产包禁止调用 `net.Listen*` 开启入站监听 |
| `AG-06` | `go/types` 结构化诊断收口 | `internal/` 下禁止调用 `fmt.Print*` 与 `log.*`（除 `internal/cli` 标准输出渲染外），统一经 `platform.DiagStream` 记录结构化事件 |
| `AG-07` | 文件系统 + `go/ast` 命名纪律 | 禁止 `util`、`utils`、`common`、`helpers`、`misc`、`legacy`、`compat`、`shim` 包名或文件名；禁止 `*_old.go`、`*_bak.go`；单个 `.go` 生产文件硬上限 `<= 700` 行（零豁免） |
| `AG-08` | `go/ast` 零未登记魔法数字 | `internal/{c3,ariadne}/**` 与 `internal/domain/**` 禁止未登记的魔法字面量（除 `-1, 0, 1, 2, 100`、位运算/进制参数及 `tools/archgate/allow.toml` 登记的算法/协议固定常数外），运行时调优阈值一律从 `config.Snapshot` 或 `data/*.json` 读取 |
| `RG-01..04` | `scripts/resgate.py` | 单一资源根 `assets/resource/`、管线 `<= 350` 行且 `<= 20` 节点、数据分片 `<= 600` 行、节点前缀归属、薄语系覆盖层纯度（保留 `roi`）、零悬空节点与模板 |
| `DR-01` | `scripts/verify_repo.py` | `configgen --check`、`ifgen --check`、`gen_architecture_map.py --check` 字节级零漂移 |
| `LOC-01` | `scripts/loc.py` | 生产代码总预算 `<= 28,500` 行，测试代码（含同包 `*_test.go` 单元测试与 `tests/integration` 引擎回归测试）占生产代码比例严格位于 **`15.0%–20.0%`** |

---

## 三、核心基础设施与 MaaEnd 生产经验内化设计

### 3.1 `L0` 平台层：单次取柄 `Session`、读写目录分离、孤儿防护与多服生命周期

1. **PI v2.13 环境与读写路径隔离（`internal/platform/pienv.go`）**：
   - 启动时固定 `InstallDir`（优先可执行文件所在父目录或工作目录中包含 `assets/interface.json` 或 `interface.json` 的根路径，兼容开发态 `assets/` 与发布态扁平根目录）。
   - 解析 `PI_USER_DATA_DIR`（必须为绝对路径，未设置时回退至 `InstallDir`）作为唯一可写根 `UserDataDir`，所有运行期产物（`debug/diag.jsonl`、`debug/maasp.stderr.log`、`config/camera_calibration.json`、`config/daily_profile.json`）严格落于 `UserDataDir`。
   - 解析 `PI_CLIENT_LANGUAGE`、`PI_CONTROLLER`、`PI_RESOURCE` JSON，提供零 IPC 开销的 `ControllerKind()`（`win32` / `linux` / `macos` / `adb` / `playcover` / `cloud_web`）判定。

2. **回调安全会话 `platform.Session`（`internal/platform/session.go`）**：
   - 每个 `CustomRecognition` / `CustomAction` 入口调用 `platform.NewSession(ctx, cfg, viewport, diag)`：
     - 仅调用一次 `ctx.GetTasker()` 与 `tasker.GetController()` 并做 `nil` 判空（断开连接时安全返回 false 而非 panic）。
     - 内置 `ipcMu sync.Mutex` 串行化 `Stopping()`、`Capture()`（使用 `ctrl.CacheImageInto(s.frame)` 复用 1280×720 RGBA 缓冲区）、`RunRecognitionDirect()`、`OverridePipeline()` 与一切鼠标键盘 `Post*().Wait()`。
     - 所有点击方法内置 `Viewport.AssertClickSafe(x, y, allowRedline)`：命中右上角体力 `+` 禁区（`x >= W - round(280*scaleY)` 且 `y <= round(65*scaleY)`）且未显式声明 `allowRedline=true` 时，立即调用 `tasker.PostStop()` 并返回 `contract.ErrSafetyRedlineBlocked`（退出码 `4`）。

3. **父进程监控与崩溃诊断保底（`parentwatch_*.go`, `stderr_*.go`）**：
   - Agent 模式下启动 `StartParentWatch`：Windows 持有 `OpenProcess(SYNCHRONIZE, false, ppid)` 句柄每秒执行 `WaitForSingleObject(h, 0)`（规避 PID 复用误判）；POSIX 每秒执行 `syscall.Kill(ppid, 0)` 检测 `ESRCH` 或 `os.Getppid() == 1`，宿主退出立即清理前台租约并退出进程。
   - Windows 下将 `STD_ERROR_HANDLE` 与 `os.Stderr` 双重定向至 `<UserDataDir>/debug/maasp.stderr.log`，入口顶层 `recover()` 转储全协程堆栈并 `Sync()` 落盘。

4. **多渠道客户端发现与启动（`官服` / `B服` / `国际服`）**：
   - `config/registry.toml` 与 `internal/contract` 统一定义三类渠道：
     - `official_cn`（官服）：注册表卸载键、启动器/客户端进程匹配、`UnrealWindow` / `^SilverPalace\s*$`、`CN` 资源包。
     - `bilibili_cn`（B服）：B服启动器/卸载键与游戏目录旁 `PCGameSDK.dll` / `BLPlatform` SDK 特征识别、B服 SDK 登录弹窗检测与等待/跳过衔接、`CN` 资源包。
     - `global`（国际服，含 Steam/Epic URL 协议回退）：国际服注册表/Steam 库路径检测、提权状态下通过 `explorer.exe` 中等完整性令牌降权调用 `steam://` / `com.epicgames.launcher://` URL（规避高完整性污染 WebView2 报错 `0x8007139F`）、`Global-EN` 资源包。
   - 启动器唤醒采用双阶段保障：最小化窗口先 `SW_RESTORE` 并迁回主显示器工作区（规避副屏异构 DPI 导致 `PrintWindow` 缩放错位）；关闭启动器时按父 PID + 创建时间清理同目录残留 WebEngine 子进程。

### 3.2 `L1` 纯 Go 视觉与 3C 空间伺服引擎

- **`internal/vision`**：
  - `Fingerprint32x18(img *image.RGBA) [576]uint8`：盒式下采样至 32×18 并量化亮度 `>>4`，用于帧级幂等缓存与卡死检测。
  - `MatchTemplateNCC(img *image.RGBA, roi Rect, tpl *GrayTemplate, exclude []Rect) MatchResult`：预计算零均值单位范数模板，支持遮罩排除矩形（如排除小地图与右下角技能栏干扰），纯 Go 切片循环单次小 ROI 耗时 `<1.2ms`。
  - `RGBToHSV`、`Hist2DHSV18x8`、`CorrelateHist`：用于咖啡工坊高饱和食材二次校验。
  - `ConnectedComponents8(mask []uint8, w, h int) []Component`：双队列 BFS 8 连通域统计（面积、质心、包围盒），驱动小地图雷达方位解算。
  - `Engine`：封装 `Session.RunRecognitionDirect`（`OCR` 与 `TemplateMatch`），提供按帧指纹绑定的 `FrameContext` ROI 结果记忆化，以及开放语系 `LocaleChain`（`zh_cn` → `en_us` → `base`）。
- **`internal/c3`**：
  - 完整移植并强化 `Actuators3C`（单次 `ForegroundLease` 内完成锁定、弹反、闪避、连击、战技、终结技）、`MinimapCompassSensor`（360° 预计算余弦视锥模板点积 + 抛物线亚度级峰值插值）、`MinimapRadarSensor`（橙色弹反/红色闪避/黄色常态/金边弧线四频段圆环检测）、`CombatQteSensor`、`CameraServo`（正反向对称标定与转向连击阻尼）、`WorldMarkerHomingSkill`、`ApproachSkill`、`UnstuckSkill`（3 阶段翻越脱困）与 25 Hz 零 OCR `CombatKernel`。

### 3.3 `L2` Ariadne 全局路由与 `L4` Pipeline 增强原语

- **`internal/ariadne`**：保留 21 节点、27 条有向边的 `sp://` 状态图（`topology.json`），在此基础上新增 `sp://boot/bilibili_login` 弹窗节点与自动恢复边；两级速度 `Observe()`（`TRAP -> OVERLAY -> BLANK -> expected -> rest`）、加权 Dijkstra（2D 点击 `1.0`、Home 快捷键 `1.5`、地图快传 `4.0`、3C 跑图 `25.0`）、9 页签环形 `SettingsGuard` 与 `SP_AriadneGoto`。
- **吸收 MaaEnd 高杠杆管线组件（注册于 `internal/host`）**：
  - `SP_WindowVisible`（识别器）：检测目标窗口句柄是否存活且非托盘隐藏，解决启动器点开始后隐藏导致截图定格超时问题。
  - `SP_SubTask` / `SP_FailureCollector` / `SP_PipelineOverride`（动作）：提供动态子任务编排、日常批处理失败聚合（遇 `Stopping()` 立即静默退出，不误记失败）与安全的运行时节点参数覆写（默认禁止篡改 `next` 拓扑）。
  - `TaskerSink` 预检钩子：任务启动时按 `pienv.ControllerKind()` 自动执行 Windows Auto-HDR 位掩码告警（每会话一次）、窗口遮挡检测（64×36 `WindowFromPoint` 穿透透明桌宠 + 锁定歌词框矩形重叠）与 16:9 比例核验。

### 3.4 `L3` 六大零互导业务域与 `L4/L5` 交付面

1. **`dailies`**：邮件、产业、漫游活跃、侦探通行证、限时活动 5 大零体力日常及 8 项 `DailyProfile` 编排能力，结合 `FailureCollector` 实现单项超时自动复位回 `/world/idle` 并继续后续任务。
2. **`combat`**：完整加载 `data/combat/` 下 24 座分片历练副本，强制执行最低保留精力护栏、`SettingsGuard`（简化战斗 + 小地图锁北）与 `BoundedArenaController`。
3. **`bounties`**：零体力悬赏缉录全链路（P2 入口 → 悬赏板轮询接取 → 小节点/大悬赏选择 → 地图追踪快传 → `WorldMarkerHomingSkill` 接近 → `clue_eye_marker.png` 准星 NCC 双击与 5 步前后俯仰巡视 → 对话 → `CombatKernel` → 领奖）。
4. **`hilbert`**：零体力希尔伯特旅馆 10 状态封闭肉鸽循环（F2 传送女仆 → 选层/选难度登记 → 房间战斗 → 催化剂/礼遇卡偏好拾取 → 达标房间数自动结算退场）。
5. **`coffeehouse`**：`<4ms` 零 OCR 订单条自模板 0.25× 缩放 NCC + 18×8 HSV 直方图配料匹配、温度红区占比释放 QTE、奶泡金带速度前馈（`lead_factor=0.8`）QTE 与三模式（日常/高峰/速刷活跃）闭环。
6. **`scarletgambit`**：完整实现 68 知情者、6 角色特殊牌堆/经济规则（洛琳 40 张无花牌、格拉蒂亚月/羽双花色、边沁弃牌换内幕无利息、阿尔戈斯 10 张手牌）、9 种牌型与 4 类被动规则改写（同盟/宽容/飞跃/辐射）、双语动态词条编译器与 OCR 正则回退、4 步精确计分引擎、穷举/规范子集搜索 + 固定种子 CRN 蒙特卡洛弃牌期望评估、蜡封消耗品规划器与商店利息惩罚购买/重随求解器，保持 `SGStateClassifier`、`SGBoardReader`、`SGShopReader`、`SGCardAction`、`SGShopAction`、`SGNavigationAction` 六项契约 100% 兼容现有管线。
7. **`catalog` + `ifgen` + `cmd/launcher`**：
   - `assets/interface.json` 新增 `StartGame_Channel`（`official_cn` / `bilibili_cn` / `global`）与跨平台控制器声明（`Win32-Background`、`Win32-Front`、`Linux-Gamescope`、`Linux-ScreenCast`、`MacOS-Front`、`MacOS-Background`、`ADB`、`PlayCover`），Agent 统一指向纯 Go 二进制 `maasp`（零 Python），所有数值上限遵守 JS `Number.MAX_SAFE_INTEGER`（`9007199254740991`）。
   - `scripts/bundle_release.py` 生成与 MXU / MirrorChyan 标准一致的**根目录扁平化发布包**（`interface.json`、`MaaSilverPalace(.exe)`、`maafw/`、`agent/maasp(.exe)`、`resource/`、`data/`、`locales/`），同时支持全量离线包与极速在线引导包（由纯 Go `cmd/launcher` 并发测速拉取 `MXU` + `MaaFramework` + `ppocr_v6` 模型并做 SHA-256 原子校验）。
