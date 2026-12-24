# MaaSilverPalace (MaaSP) 维护指南

MaaSilverPalace 面向《白银之城》（Silver Palace）交付基于 **Go (`CGO_ENABLED=0`) + MaaFramework 6.0 (`maa-framework-go/v4` `purego` FFI)** 的跨平台自动化运行时、PI v2.13 图形界面入口（[assets/interface.json](assets/interface.json)）、原生启动器 `MaaSilverPalace(.exe)` 与唯一命令行控制面 `maasp`。玩家分发包**零 Python 运行时依赖**（Python 仅保留于非分发的开发期 `scripts/` 校验与打包工具）。

文档总索引见 [docs/INDEX.md](docs/INDEX.md)，拓扑统计见 [ARCHITECTURE_MAP.md](ARCHITECTURE_MAP.md)，工程实战与踩坑手册见 [docs/playbook/PLAYBOOK.md](docs/playbook/PLAYBOOK.md)，术语见 [GLOSSARY.md](GLOSSARY.md)，架构规范见 [docs/architecture/principles.md](docs/architecture/principles.md)。

## AntiRLHF 约束

> 行动前阅读并遵循 `docs/agents/antirlhf/CONSTITUTION.zh-CN.md`：直接推进用户侧实际成果，禁止防御性包装、兼容囤积、无证据猜测与过程打卡。

## Go 5 层严格单向 DAG 与编译器级门禁

依赖方向强制为 `L0 contract/config/platform <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli <- L5 cmd/* + tools/*`，由 [tools/archgate](tools/archgate/main.go) 基于 `go/packages` + `go/types` + `go/ast` 静态类型检查强制校验：

- **L0 (`internal/contract`, `internal/config`, `internal/platform`)**：统一错误码与几何契约（`contract`）、`config/registry.toml` 代码生成快照（`config`）、`PI_USER_DATA_DIR` 读写目录分离、单次借用句柄 `Session`（`ipcMu` 串行化 + `CacheImageInto` 零拷贝复用 + 右上角体力 `+` 红线拦截）、`InputBus` / `ForegroundLease`、`parentwatch` 父进程孤儿自毁监控、Windows `STD_ERROR_HANDLE` 崩溃捕获、Auto-HDR 与 64×36 `WindowFromPoint` 遮挡预检、多渠道客户端探测（官服 / B 服 `PCGameSDK.dll` / 国际服）。
- **L1 (`internal/vision`, `internal/c3`)**：两个并列原语支柱——纯 Go 视觉引擎 `vision`（积分图 `TM_CCOEFF_NORMED` 掩码模板匹配、`18×8` 2D HSV 直方图相关性、8-连通域 BFS、`32×18` 帧指纹、NFKD 双语 OCR 归一化与 `LocaleChain`）与 3C 运动控制 `c3`（`Actuators`、`CompassSensor`、`RadarSensor`、`QTESensor`、`CameraServo`、`UnstuckSkill`、`WorldMarkerHomingSkill`、25 Hz `CombatKernel`）。
- **L2 (`internal/ariadne`)**：`Router` 与 `URI`（`sp://...[@spot]`）、2D 优先加权 Dijkstra 导航、含 B 服登录分支 `sp://boot/bilibili_login` 的拓扑图，以及 9 页签环形 `SettingsGuard`。
- **L3 (`internal/domain/{dailies,combat,bounties,hilbert,coffeehouse,scarletgambit}`)**：6 个彼此**零横向导入**的隔离业务域包。
- **L4 (`internal/catalog`, `internal/host`, `internal/cli`) & L5 (`cmd/maasp`, `cmd/launcher`, `tools/*`)**：PI v2.13 确定性 `interface.json` 编译器（`catalog` + `tools/ifgen`）、唯一组合根与 `AgentServer` / `PreflightTaskerSink` / `--pretask` 宿主（`host`）、`gh` 风格薄 CLI（`cli`）、统一 Agent/CLI 二进制（`cmd/maasp`）与内嵌多尺寸 PE 图标的跨平台启动器（`cmd/launcher`）。

### 代码门禁（`AG-01`..`AG-08`）

- **`AG-01`（5 层单向 DAG）**：严格向下依赖，禁止任何反向或跨层倒挂导入。
- **`AG-02`（L3 兄弟域零耦合）**：`internal/domain/<A>` 严禁导入任何其他 `internal/domain/<B>`。
- **`AG-03`（MaaFramework FFI 句柄隔离）**：`.GetController()` 与 `.GetResource()` 仅限 `internal/platform/session.go` 单次调用（防止 `external` Tasker 重复调用引发 UAF）；`maa.AgentServer*` 仅限 `internal/host`；`os/exec`、`syscall`、`golang.org/x/sys`、`unsafe` 仅限 `internal/platform`、`cmd/launcher` 与 `tools/*`。
- **`AG-04`（Agent IPC 并发安全）**：`vision`、`c3`、`ariadne`、`domain/*` 严禁裸起 `go func()`（防止跨协程并发触发 MaaFramework `Transceiver` 响应包错位死锁）。
- **`AG-05`（零 CGO 铁律）**：全仓严禁 `import "C"`，所有平台构建强制 `CGO_ENABLED=0`。
- **`AG-06`（配置单一真相源）**：业务层严禁硬编码 `sp://...` 状态 URI 或重复定义 `config/registry.toml` 已纳管的阈值常量。
- **`AG-07`（务实命名与零兼容残留）**：禁止 `utils`、`helpers`、`common`、`misc`、`legacy`、`compat`、`shim`、`*_old`、`*_bak` 文件或包名。
- **`AG-08`（单文件长度硬上限）**：所有 `.go` 文件 `<= 700` LOC，零豁免。

### 资源与数据门禁（`RG-01`..`RG-04`）

统一由 [scripts/resgate.py](scripts/resgate.py) 执行机检，唯一 MAA 资源根为 `assets/resource/{base,zh_cn,en_us}/`，唯一领域数据集根为 `data/{combat,bounties,hilbert,coffeehouse,scarlet_gambit}/`，由 `schemas/` 下 14 份 Draft 2020-12 JSON Schema 校验：

- **`RG-01`**：禁止遗留顶层 `resource/` 或 `src/`；管线 JSON `<= 350` LOC 且 `<= 20` 节点；数据 JSON `<= 600` LOC。
- **`RG-02`**：禁止平铺 `pipeline/*.json`，强制分组子目录与节点 ID 前缀归属。
- **`RG-03`**：`<locale>` 薄覆盖层仅允许 `recognition`、`focus`、`$comment` 且须保留 `base` 的 `roi`；`assets/interface.json` 必须指向纯 Go `{PROJECT_DIR}/../agent/maasp`（发布包经 `ifgen --release` 扁平化为 `agent/maasp`），零 Python 残留令牌，并覆盖多平台控制器（`Win32` / `Linux` / `MacOS` / `Adb` / `PlayCover`）。
- **`RG-04`**：禁止重复节点 ID、悬空 `next`/`on_error`/`[Anchor]` 与缺失识别模板。

## 提交规范与 Pipeline 边界约束

- **中文提交规范**：所有提交信息统一使用 `<type>(<scope>): <中文摘要>`（`feat` / `fix` / `refactor` / `perf` / `docs` / `test` / `chore`），直述具体改动，禁用英文模糊摘要。
- **Pipeline 优先与 CustomAction 收敛**：所有 2D 菜单导航、选关、领奖、弹窗、结算优先使用纯 Pipeline 节点，保障 MaaSupport Extension (MSE) 节点时间线与识别框可见；`CustomAction` 严格收敛到四大核（3C 寻路、战斗内核、咖啡局内配料 QTE、猩红打牌），且主循环必须输出关键状态/分值/决策的 `diag.Emit` 诊断日志。
- **输入后端与扩展包原则**：PC 端专注前台稳定执行；虚拟手柄（ViGEmBus）为可选 3C 加速后端（默认关闭，默认键鼠走视线协同 8 弦对齐）；重型 ONNX 视觉模型（深度/姿态）作为按需扩展包，不塞入 Online 主包。

## 安全红线与资产保护

- **玩家优先预设与多渠道支持**：MXU 界面提供 `DailyRoutine`、`QuickCollect`、`CombatAndRoguelike`、`ScarletGambitOnly` 四套完整 12 任务预设；原生支持**官服（`official_cn`）**、**B 服（`bilibili_cn`，自动识别 `PCGameSDK.dll` 与 B 站登录弹窗）**与**国际服（`global`）**。
- **严禁误触付费与右上角 `+` 充值入口**：`1280×720` 右上角 `280×65` 为 `Session` 级硬性禁点区，未经显式白名单放行一律触发 `SAFETY_REDLINE_BLOCKED`（退出码 `4`）。
- **只读安装区与可写数据区分离**：只读资源走 `InstallDir`，一切日志、诊断流、镜头标定缓存与用户配置走 `PI_USER_DATA_DIR`（`UserDataDir`）。
- **测试防膨胀红线**：测试代码量严格控制在生产代码量的 **`15.0%`–`20.0%`** 区间（`scripts/loc.py --budget` 强制执行）。

## 调试与验证命令

发版前先按 [docs/templates/CHANGELOG_ENTRY.md](docs/templates/CHANGELOG_ENTRY.md) 更新 `CHANGELOG.md` 对应版本段（由 `contracts/changelog` 机检），并使用 `uv run python scripts/render_release_notes.py --next-version` 与 `--version <ver> --dist-dir <dir> --out <file>` 生成版本号及 Release 正文（直链下载表模板见 [docs/templates/RELEASE_NOTES.md](docs/templates/RELEASE_NOTES.md)）。

```bash
uv run python scripts/verify_repo.py contracts archgate resgate  # configgen/ifgen/archmap 零漂移 + AG-01..08 + RG-01..04
uv run python scripts/verify_repo.py schemas pipelines           # 14 份 JSON Schema + 54 份管线 DAG 完整性
uv run python scripts/verify_repo.py lint build                  # gofmt/vet/golangci-lint(Linux+Win) + ruff/pyright + 三系统交叉编译
uv run python scripts/verify_repo.py tests loc                   # Go 单元 + MaaFramework 6.0 C++ 引擎集成测试 + 15%~20% LOC 预算
uv run python scripts/verify_repo.py --final                     # 全仓终态验收门禁
```
