# MaaSilverPalace 开发者工具链与联调手册

本文面向直接参与代码、Pipeline 与资源开发的贡献者，完整说明 **MaaSilverPalace (MaaSP)** 仓库中所有 Python/Go 工程工具、架构与资源门禁、JSON Schema 契约及 MaaFramework 生态调试器的使用方式。所有命令均已在仓库实机工具源码核验，无需翻阅源码即可直接使用。

---

## 1. 全仓工具速览

| 工具 / 命令 | 实现入口 | 核心职责 | 执行时机 |
| :--- | :--- | :--- | :--- |
| `uv run setup-workspace` | `scripts/setup_workspace.py` | 一键装配 `dist/gui/` 本地热开发工作区（缓存 MXU/MaaFW/OCR、挂接源码链接、编译 `maasp` 与 `MaaSilverPalace`） | 首次拉取仓库、修改 Go 代码或 `interface.json` 后 |
| `uv run python scripts/verify_repo.py` | `scripts/verify_repo.py` | 并行编排全仓 8 大校验域，支持按改动面分层快速校验或 `--final` 全量验收 | 每次修改后、提交 PR 前与 CI 门禁 |
| `uv run python scripts/resgate.py` | `scripts/resgate.py` | 执行 `RG-01..RG-04` 资源目录、节点前缀、`interface.json` 与模板/节点引用完整性检查 | 修改 `assets/`、`data/` 或 `interface.json` 后 |
| `uv run python scripts/gen_architecture_map.py` | `scripts/gen_architecture_map.py` | 自动扫描 Go 包、Pipeline、数据分片与 Schema，生成或 `--check` `ARCHITECTURE_MAP.md` | 增删 Go 包、Pipeline 文件、Schema 或数据文件后 |
| `uv run python scripts/gen_topology_docs.py` | `scripts/gen_topology_docs.py` | 从 `internal/ariadne/topology/*.json` 自动生成或 `--check` 模块化 Mermaid 交互拓扑文档（`docs/game/topology/*.md`） | 增删游戏界面节点或 Ariadne 跳转边后 |
| `uv run python scripts/bundle_release.py` | `scripts/bundle_release.py` | 交叉编译零 Python 跨平台离线包与在线引导包并生成 `SHA256SUMS.txt` | 构建 Win/Linux/macOS 分发产物时 |
| `uv run python scripts/render_release_notes.py` | `scripts/render_release_notes.py` | 计算正式版 / Beta 公测版本号、校验 `CHANGELOG.md`，并分别渲染正式版（MAA 全量）与 Beta（增量要点）发布说明 | 发版流水线或校验更新日志格式时 |
| `go run ./tools/capturesync` | `tools/capturesync/main.go` | 对 `docs/captures/` 实机截图按 UID/名片/好友规则增量脱敏打包，并可选覆盖更新 `fixtures-captures-v1` | 新增实机回放截图需要增量归档时 |
| `go run ./tools/configgen` | `tools/configgen/main.go` | 从 `config/registry.toml` 生成强类型 `internal/config/generated.go` | 修改 `config/registry.toml` 后 |
| `go run ./tools/ifgen` | `tools/ifgen/main.go` | 校验/编译 `assets/interface.json`，或生成发布根目录扁平化 `interface.json` | 修改 `assets/interface.json` 或打包发布时 |
| `go run ./tools/archgate` | `tools/archgate/main.go` | 基于 `go/packages` + `go/types` + `go/ast` 执行 `AG-01..AG-04, AG-06` 静态架构门禁 | 修改 `internal/`、`cmd/` 或 `tools/` 后 |
| `maasp` / `go run ./cmd/maasp` | `cmd/maasp/main.go` | 统一运行时与无头调试 CLI（含 `dev snap`、`dev run-task`、`dev diag`） | 实机抓图、单节点回放与诊断，详见 [cli-and-agent.md](../cli-and-agent.md) |

---

## 2. 本地热开发工作区装配（`uv run setup-workspace`）

`pyproject.toml` 将 `scripts/setup_workspace.py` 注册为 `setup-workspace` 命令，用于在 `dist/gui/`（可通过 `--dir` 自定义）装配可热重载的桌面图形界面环境。

### 2.1 常用命令与全部参数

```bash
uv sync                              # 首次安装 Python 开发期脚本依赖（jsonschema/ruff/basedpyright）
uv run setup-workspace               # 首次自动拉取 MXU、MaaFramework、OCR 模型，挂接链接并编译 Go 二进制
uv run setup-workspace --launch      # 装配完成后直接拉起 MaaSilverPalace 图形界面
uv run setup-workspace --skip-build  # 仅刷新资源链接与运行库，跳过 Go 编译与 interface.json 生成
uv run setup-workspace --update      # 强制重新下载并覆盖 MXU 与 MaaFramework 组件
uv run setup-workspace --no-mirror   # 跳过国内镜像，直连 GitHub 源站
```

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--dir <path>` | `dist/gui` | 目标热开发工作区目录 |
| `--update` | `false` | 忽略 `version.json` 状态记录，强制重新解压 MXU 与 MaaFramework |
| `--no-mirror` | `false` | 禁用 `gh-proxy.org` / `ghfast.top` / `gh-proxy.com` / jsDelivr 加速镜像，直连 GitHub |
| `--version <str>` | `dev-local` | 注入 Go 二进制 `contract.Build` 与 `interface.json` 的本地构建版本号 |
| `--cache-dir <path>` | `dist/cache` | 上游组件（MXU、MaaFW、`det.onnx`、`rec.onnx`）下载缓存目录 |
| `--clean-cache` | `false` | 装配前清空 `--cache-dir`（修复疑似损坏缓存时使用） |
| `--skip-build` | `false` | 跳过 `maasp` / `MaaSilverPalace` 编译与 `ifgen` 生成 |
| `--launch` | `false` | 装配就绪后自动启动 `MaaSilverPalace(.exe)` |

### 2.2 工作区目录链接与 `dist/gui/` 产物结构

`setup-workspace` 会先在仓库 `assets/resource/base/model/ocr/` 补齐 `det.onnx` 与 `rec.onnx`（最小校验体积 `512 KB`），若父目录存在 `../.toolchains/maafw-<platform>` 则直接复用本地 MaaFramework 工具链。工作区内的目录映射策略如下：

- **Windows 目录 Junction（`mklink /J`） / Linux·macOS 符号链接**：
  - `dist/gui/resource` → `assets/resource`
  - `dist/gui/data` → `data`
  - `dist/gui/locales/interface` → `assets/locales/interface`（`dist/gui/locales/` 保持为真实目录并实体拷贝 `logo.png`，以满足 MXU `update_tray_icon` 路径安全校验）
  - **热重载效果**：修改模板图片或 `data/*.json` 后重新启动任务即可生效；修改 Pipeline JSON 后，在 **MSE / `MaaDebugger`** 中会立即按文件重载，在 **MXU** 中由于启动时将管线缓存于内存，需在 MXU 内重新加载资源或重启 MXU 生效（无需重编 Go）。
- **独立的真实 `dist/gui/config/` 目录**：
  - `config/` **不会**挂接为目录链接，防止 MXU 运行时写入用户配置 `config/config.json` 污染 Git 工作区；仅将 `config/registry.toml` 硬链接（或兜底复制）至 `dist/gui/config/registry.toml`。
- **生成的运行时与产物**：
  - `dist/gui/MaaSilverPalace(.exe)`（`cmd/launcher`）、`dist/gui/agent/maasp(.exe)`（`cmd/maasp`）、`dist/gui/interface.json`（经 `tools/ifgen --release` 扁平化编译）、`dist/gui/maafw/`、`dist/gui/version.json` 与 MXU 主程序。

### 2.3 Windows 管理员权限与常见排查

- **Windows 必须以管理员身份运行**：《白银之城》客户端（`UnrealWindow`）以较高权限运行时，Windows UIPI 安全机制会拦截普通权限进程投递的后台键鼠消息与 `SendInput` 扫描码。请右键**以管理员身份运行** `dist/gui/MaaSilverPalace.exe`（或从管理员终端启动）。
- **重编报「文件被占用 / 写入二进制失败」**：`maasp.exe` 或 `MaaSilverPalace.exe` / `MXU.exe` 正在运行并锁定文件。先关闭 GUI 窗口（若仍残留，确认任务管理器中无 `maasp.exe`）再重跑 `uv run setup-workspace`。
- **下载报错或压缩包校验失败**：先加 `--clean-cache` 清空损坏缓存，或配合 `--no-mirror` 直连 GitHub。

---

## 3. 三档分层验证入口（`scripts/verify_repo.py`）

`verify_repo.py` 使用多线程（默认 `--jobs 4`）并行调度 9 个校验域：`contracts`、`archgate`、`resgate`、`schemas`、`pipelines`、`lint`、`build`、`tests-fast`、`tests`，并提供 `--fast` / `--dev` / `--final` 三档互斥开关（也可直接传档位别名 `fast`、`dev`、`final`、`full` 或任意单项 `SCOPE`）。

### 3.1 三档检验与全部参数

```bash
uv run python scripts/verify_repo.py --fast    # 极速检查 (< 5s)：contracts + resgate + pipelines
uv run python scripts/verify_repo.py --dev     # 开发期全检 (~15-25s)：静态全检 + lint + tests-fast
uv run python scripts/verify_repo.py --final   # 终态全量验收：含三平台交叉编译与完整 C++ MaaFW/ONNX 集成测试
uv run python scripts/verify_repo.py [SCOPE ...] [--jobs 4] [--root .] [--json] [--verbose]
```

> 注：`--fast`/`--dev`/`--final` 不可与位置参数 `SCOPE` 同时混用；不传任何档位与 `SCOPE` 时默认等价于 `--final`。

| 校验域（`SCOPE`） | 实际执行的检查 | 所属档位 |
| :--- | :--- | :--- |
| `contracts` | `configgen --check` + `ifgen --check` + `gen_architecture_map.py --check` + `gen_topology_docs.py --check` + `render_release_notes.py --check-changelog` | `--fast` / `--dev` / `--final` |
| `resgate` | `python scripts/resgate.py`（`RG-01..04`） | `--fast` / `--dev` / `--final` |
| `pipelines` | 全量 `assets/resource/**/pipeline/**/*.json` `next`/`on_error` DAG 悬空检测 | `--fast` / `--dev` / `--final` |
| `archgate` | `go run ./tools/archgate`（`AG-01..04, AG-06`） | `--dev` / `--final` |
| `schemas` | `schemas/*.schema.json`（Draft 2020-12）全量校验 `data/` 分片重组与全部 Pipeline JSON | `--dev` / `--final` |
| `lint` | `gofmt -l` + `go vet ./...` + （若存在）`golangci-lint`（`linux/amd64` & `windows/amd64`）+ `ruff check/format` + `basedpyright` | `--dev` / `--final` |
| `tests-fast` | `MAASP_DISABLE_OS_INPUT=1 go test -short ./...`（快速单元测试，跳过耗时 C++ 引擎/ONNX 集成测试） | `--dev` |
| `build` | `CGO_ENABLED=0` 交叉编译 `cmd/maasp` 与 `cmd/launcher`（`linux/amd64`、`windows/amd64`、`darwin/arm64`） | `--final` |
| `tests` | `MAASP_DISABLE_OS_INPUT=1 go test -count=1 ./...`（全量单元 + MaaFramework 6.0 C++ 引擎/ONNX 集成测试） | `--final` |

> 若本机存在 `.toolchains/go/bin` 或 `.toolchains/maafw-linux-x86_64` / `dist/gui/maafw`，`verify_repo.py` 会自动将其注入 `PATH` 与 `MAAFW_BINARY_PATH`，并强制设置 `PYTHONUTF8=1` 与 `CGO_ENABLED=0`。

### 3.2 什么时候跑哪一档？

1. **改完 Pipeline JSON、模板图、`config/registry.toml` 或 `interface.json`（`< 5s` 极速反馈）**：
   ```bash
   uv run python scripts/verify_repo.py --fast
   ```
   如需同时验证 `data/*` 与 Pipeline Schema，补跑 `uv run python scripts/verify_repo.py schemas pipelines`。
2. **日常修改 Go 代码或 Python 工具脚本（`~15–25s` 开发期闭环）**：
   ```bash
   uv run python scripts/verify_repo.py --dev
   ```
3. **发版或提交 PR 合入前（全仓终态验收）**：
   ```bash
   uv run python scripts/verify_repo.py --final
   ```

### 3.3 常见报错与修复方式

- `contracts/configgen` 失败：修改了 `config/registry.toml` 但未重新生成，运行 `go run ./tools/configgen`。
- `contracts/interface-json` 失败：`assets/interface.json` 格式或排序漂移，运行 `go run ./tools/ifgen`。
- `contracts/archmap` 失败：增删了 Go 包、Pipeline 或 Schema，运行 `uv run python scripts/gen_architecture_map.py`。
- `contracts/topology-docs` 失败：修改了 `internal/ariadne/topology/*.json` 但未同步文档，运行 `uv run python scripts/gen_topology_docs.py`。
- `lint/gofmt` 失败：运行 `gofmt -w cmd internal tools tests`。
- `tests/go-test` 中 `TestLive*` / MaaFW 集成测试失败或跳过：检查 `MAAFW_BINARY_PATH` 是否指向包含 `MaaFramework` 动态库的目录（例如先运行 `uv run setup-workspace` 生成 `dist/gui/maafw`）。

---

## 4. 资源、结构与文档生成门禁

### 4.1 资源与引用完整性门禁（`scripts/resgate.py`）

```bash
uv run python scripts/resgate.py [--root .] [--json]
```

| 规则编号 | 检查内容 | 常见报错与修法 |
| :--- | :--- | :--- |
| **RG-01** | 禁止残留旧版顶层 `resource/` 或 `src/` 目录；校验 `assets/resource/**/pipeline/**/*.json` 与 `data/**/*.json` 为合法 JSON 对象 | 删除残留旧目录；修复 JSON 语法错误或确保根节点为 `{...}` |
| **RG-02** | 禁止在 `pipeline/` 根目录平铺 `.json`，必须放在已授权的分组子目录（如 `lifecycle/`、`navigation/`、`domains/dailies/` 等）且节点名必须匹配所属前缀（如 `SP_Newspaper_`、`SP_Hilbert_`、`SG_`） | 将文件移入对应子目录，并按文件归属前缀重命名节点 |
| **RG-03** | 校验 `assets/interface.json`：禁止残留 `python`/`.py`/`pretask_launch`；`agent.child_exec` 在仓库内必须为 `{PROJECT_DIR}/../agent/maasp`；控制器类型限于 `Win32`/`Linux`/`MacOS`/`Adb`/`PlayCover`；资源 `path[0]` 必须为 `{PROJECT_DIR}/resource/base` 且目录存在；所有 `task[].entry` 必须存在于 `base` 节点中 | 补齐缺失入口节点或修复 `interface.json` 路径声明 |
| **RG-04** | 同语系层内禁止重复节点 ID；禁止悬空 `next`、`on_error` 或 `[Anchor]...` 引用；所有识别器中的 `template` 图片文件必须存在于 `base/image/` 或当前语系 `image/` 下 | 删除重复节点名；补全缺失的目标节点或将裁剪好的 720p PNG 放入 `image/` 目录 |

### 4.2 轻量架构静态门禁（`tools/archgate`）

```bash
go run ./tools/archgate [--root .]
```

`archgate` 基于 Go AST 与类型检查器执行 5 项不变量检查（违反时退出码为 `1`，配置错误为 `2`）：

| 规则编号 | 强制约束 | 修复方式 |
| :--- | :--- | :--- |
| **AG-01** | 严格五层单向依赖 DAG（`L0 ← L1 ← L2 ← L3 ← L4 ← L5`）；L3 各 `internal/domain/*` 之间及 `cmd/*` 之间禁止横向导入；生产代码禁止导入 `tests/` 或 `tools/` | 将共享能力下沉到 `L1 (vision/c3)` 或 `L2 (ariadne)`，跨域编排放到 `L4` 或 Pipeline |
| **AG-02** | `syscall`、`unsafe`、`os/exec` 与 `golang.org/x/sys/*` 仅允许出现在 `internal/platform`、`cmd/launcher` 与 `tools/` | 将系统调用或进程拉起封装进 `internal/platform` |
| **AG-03** | `maa.Init`、`maa.Release`、`maa.AgentServer*` 仅限 `internal/host`；`Tasker.GetController()` 与 `Tasker.GetResource()` 仅限 `internal/platform/session.go` 单次调用 | 在 Custom 组件入口构造 `platform.NewSession(...)`，通过 `*platform.Session` 间接访问 |
| **AG-04** | `vision`、`c3`、`ariadne`、`domain/*` 生产代码严禁出现 `go func()` 并发启动协程（防止多协程触发 Agent IPC `Transceiver` 响应包错位死锁） | 改为在当前回调线程内串行执行 |
| **AG-06** | `internal/` 非 CLI 生产代码禁止调用 `fmt.Print*` 或标准库 `log.*` | 改为调用 `platform.DiagStream`（`diag.Emit`）写入 `diag.jsonl` |

### 4.3 架构拓扑图生成（`scripts/gen_architecture_map.py`）

```bash
uv run python scripts/gen_architecture_map.py           # 确定性重写根目录 ARCHITECTURE_MAP.md（无时间戳）
uv run python scripts/gen_architecture_map.py --check   # 仅校验零漂移，有差异返回退出码 1
```

支持 `--root <dir>` 与 `--output <path>`。每当增删 Go 业务域包、Pipeline 文件、数据分片或 JSON Schema 后，运行一次即可同步刷新 `ARCHITECTURE_MAP.md`。

---

## 5. 配置与接口生成工具（`tools/configgen` & `tools/ifgen`）

### 5.1 `tools/configgen`

从单一真相源 `config/registry.toml` 生成强类型 Go 结构体与默认配置 `internal/config/generated.go`：

```bash
go run ./tools/configgen            # 重新生成 internal/config/generated.go
go run ./tools/configgen --check    # 校验零漂移，不同步时返回退出码 1
```

可选参数：`--registry <path>`（默认 `config/registry.toml`）、`--out <path>`（默认 `internal/config/generated.go`）、`--check`。本地机器覆盖参数不要改入 `registry.toml`，请放在未跟踪的 `local.toml`（仓库根目录或 `PI_USER_DATA_DIR`）。

### 5.2 `tools/ifgen`

编译、排序并校验 `assets/interface.json`（含安全红线默认关闭校验 `ValidateSafeDefaults`）：

```bash
go run ./tools/ifgen                                        # 原地规范化并校验 assets/interface.json
go run ./tools/ifgen --check                                # 校验零字节漂移
go run ./tools/ifgen --out dist/gui/interface.json --release --version dev-local   # 生成扁平化发布根目录版 interface.json
```

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--path <file>` | `assets/interface.json` | 输入 `interface.json` 路径 |
| `--out <file>` | `""`（覆盖 `--path`） | 指定输出文件路径 |
| `--version <str>` | `""` | 覆盖输出文档的 `version` 字段（常用于打包注入短版本号） |
| `--release` | `false` | 切换为发布根目录扁平路径：`agent.child_exec = "agent/maasp"`，资源路径转为 `./resource/...` |
| `--check` | `false` | 仅做字节级一致性和安全红线校验，不写文件 |

---

## 6. 跨平台打包与发版工具（`bundle_release.py` & `render_release_notes.py`）

### 6.1 `scripts/bundle_release.py`

交叉编译纯 Go（`CGO_ENABLED=0`）`maasp` 与 `MaaSilverPalace` 启动器，自动装配 MXU（`v2.13.1`）、MaaFramework（`v6.0.0`）与 `ppocr_v6/small` 模型（或仅生成 `setup/bootstrap_manifest.json` 在线引导包），并更新 `SHA256SUMS.txt`：

```bash
uv run python scripts/bundle_release.py --platform win-x86_64 --bundle both --version 0.1.0-dev.261225.01
uv run python scripts/bundle_release.py --platform linux-x86_64 --bundle full --version 0.1.0-dev.261225.01
uv run python scripts/bundle_release.py --platform macos-arm64 --bundle full --version 0.1.0-dev.261225.01
```

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--platform` | `win-x86_64` | 目标平台：`win-x86_64`、`linux-x86_64`、`macos-arm64`、`macos-x86_64` |
| `--bundle` | `both` | 打包形态：`full`（离线完整包）、`online`（在线轻量引导包）、`both` |
| `--version` | **必填** | 发布版本号（写入 `BUILD_INFO.json`、`interface.json` 与压缩包文件名） |
| `--channel` | `dev` | 写入 `BUILD_INFO.json` 的构建渠道标识 |
| `--out-dir` | `dist/release` | 产物与 `SHA256SUMS.txt` 输出目录 |
| `--cache-dir` | `dist/cache` | 上游压缩包与 OCR 模型缓存目录 |
| `--root` | 仓库根目录 | 覆盖工作区根目录 |

### 6.2 `scripts/render_release_notes.py`

管理正式版（`N.N.N`，`>= 1.0.0`）与公测版（`<next_patch>-beta.<YYYYMMDD>.<4位尾号>`，兼容 MXU 自动更新与 Mirror 酱 `beta` 通道）版本号、`CHANGELOG.md` 校验与两套发布正文渲染：

```bash
uv run python scripts/render_release_notes.py --latest-semver      # 读取最新正式 SemVer（取 git 标签与 pyproject.toml 较高者）
uv run python scripts/render_release_notes.py --next-version       # 计算 <next_patch>-beta.<YYYYMMDD>.<4位尾号>
uv run python scripts/render_release_notes.py --preview-beta       # 预览自上次公测/正式版以来的本次增量要点
uv run python scripts/render_release_notes.py --check-changelog    # 校验 CHANGELOG.md 首节为 [Unreleased] 且分类符合 MAA 规范
# 渲染公测版增量说明（dev 分支自动构建使用）
uv run python scripts/render_release_notes.py --beta --version 1.0.1-beta.20261226.7707 --dist-dir dist/release --out dist/release/RELEASE_NOTES.md
# 渲染正式版全量说明（main 分支打 N.N.N 标签使用）
uv run python scripts/render_release_notes.py --version 1.0.0 --dist-dir dist/release --out dist/release/RELEASE_NOTES.md
```

### 6.3 `tools/capturesync`（实机截图增量脱敏存档）

对本地 `docs/captures/` 下的实机回放 PNG 执行哈希增量检测，仅重新脱敏新增或改动的图片（自动遮罩左下角 UID/延迟栏、ESC 菜单名片与好友列表），打包为 `maasp-replay-captures-sanitized-v1.zip` 并可选直接刷新 GitHub Release `fixtures-captures-v1`：

```bash
go run ./tools/capturesync --dry-run   # 仅统计新增/改动/缓存复用数量
go run ./tools/capturesync             # 增量脱敏并生成 dist/release/maasp-replay-captures-sanitized-v1.zip
go run ./tools/capturesync --upload    # 增量脱敏打包并覆盖更新 fixtures-captures-v1 资产与说明
```

---

## 7. 数据分片与 Draft 2020-12 JSON Schemas

所有游戏规则目录、像素布局与管线拓扑均外置于 `data/` 与 `assets/resource/`，由 `schemas/` 强制校验（共 22 份 Schema）：

| Schema 文件 | 覆盖目标 | 说明 |
| :--- | :--- | :--- |
| `maa_pipeline_v2.schema.json` | `assets/resource/**/pipeline/**/*.json` | MaaFramework 6.0 Pipeline v2 全量节点识别、动作与 `"doc"` 契约 |
| `locale_terms.schema.json` | `data/locales/terms.json` | 多语系游戏 OCR 词条注册表（支持 `zh_cn`/`en_us`/`zh_tw`/`ja_jp`/`ko_kr` 及任意新增语系） |
| `prologue.schema.json` | `data/prologue/layout.json` | 一键开荒辅助 ROI、模板阈值与轮询节拍参数 |
| `daily_profile.schema.json` | 日常档案 JSON（`maasp daily init-profile`） | 可重排日常任务开关、次数与安全红线配置 |
| `stamina_stages.schema.json` | `data/combat/*`（分片重组） | 5 大分类 24 座精力副本、消耗与推荐主 C 配置 |
| `combat_profiles.schema.json` | `data/combat/profiles/archetypes.json` | 战斗职业定位与原型配置 |
| `character_profiles.schema.json` | `data/characters/profiles.json` | 角色技能机制（瞬发/两段强化/引导/增益）与大招计时 |
| `bounties.schema.json` | `data/bounties/layout.json` | 悬赏缉录 ROI、点击锚点、子节点坐标与线索模板契约 |
| `hilbert.schema.json` | `data/hilbert/layout.json` | 希尔伯特旅馆入住、催化剂/礼宾卡评分词表与门扉布局 |
| `coffeehouse_layout.schema.json` | `data/coffeehouse/ui_layout.json` | 咖啡工坊 7 关大厅、配料网格、阈值与加热/奶泡 QTE 参数 |
| `newspaper.schema.json` | `data/newspaper/layout.json` | 每日发报 4 栏排版 ROI 与候选卡坐标 |
| `gifting.schema.json` | `data/gifting/layout.json` | 同谋赠礼角色列表、礼物栏槽位几何与稀有度/红心 HSV |
| `milestones.schema.json` | `data/milestones/layout.json` | 城区探索、阶段计划与成就页签布局 |
| `tradeport.schema.json` | `data/tradeport/layout.json` | 银河商港白名单分类、付费红线词库与弹窗余额偏移 ROI |
| `ui_layout.schema.json` | `data/scarlet_gambit/ui_layout/*` | 红藤秘弈 `1280×720` 牌桌、商店、徽记颜色原型与双语锚点 |
| `hand_types.schema.json` | `data/scarlet_gambit/hand_types.json` | 9 类牌型基础筹码/诚信度与升级成长 |
| `informants.schema.json` | `data/scarlet_gambit/informants/*` | 68 位情报商声明式 `effects[]` 触发规则 |
| `drinks.schema.json` | `data/scarlet_gambit/drinks.json` | 桌边饮品升级效果与花费 |
| `wax_seals.schema.json` | `data/scarlet_gambit/wax_seals.json` | 火漆印章消耗品目标张数与改造类型 |
| `insignias.schema.json` | `data/scarlet_gambit/insignias.json` | 卡牌徽记与版本（恐惧/狡黠/欢愉）倍率表 |
| `characters.schema.json` | `data/scarlet_gambit/characters.json` | 6 名可选角色卡组与初始资源修正 |
| `chamber_effects.schema.json` | `data/scarlet_gambit/chamber_effects.json` | 难度 I–VIII、回合数、议室词缀与红藤终局规则 |

---

## 8. 调试与诊断工作流（VS Code MSE、MaaDebugger 与日志分析）

仓库已原生配置 **VS Code + Maa Support Extension（MSE，`nekosu.maa-support`）** 工作区支持，协作者打开仓库即可开箱进行管线编辑、截图裁剪、自定义组件联调与 Go Agent 断点调试：

1. **VS Code Maa Support（MSE）开箱接入与实机联调**：
   - **安装插件**：打开仓库后按推荐安装 `.vscode/extensions.json` 中的 `nekosu.maa-support`（Go 开发者同时安装 `golang.go`）。
   - **准备运行库与 Go Agent（首次必做）**：执行一次 `uv run setup-workspace`（或在 VS Code 按 `Ctrl+Shift+B` 运行 `Build Go Agent for MSE (agent/maasp)`）。脚本会自动准备 `dist/gui/maafw/` 与 `assets/resource/base/model/ocr/`，并将 Go Agent 同步至仓库根目录 `agent/maasp(.exe)`（已加入 `.gitignore`）。`internal/platform/pienv.go` 已专门兼容 MSE 启动方式——即使 MSE 以 `cwd = assets/` 且不传 `MAAFW_BINARY_PATH` 拉起 `../agent/maasp`，也会自动回溯到仓库根加载 `dist/gui/maafw/`、`data/` 与 `config/`，不会再出现 `assets/maafw/MaaFramework.dll` 找不到而崩退的问题。
   - **切换到 MaaFramework 6.0 运行库（关键）**：本仓库 Agent 基于 `maa-framework-go/v4`（MaaFramework 6.0 ABI）。若本机 MSE 默认下载的是 `5.x` 原生库，在 VS Code 命令面板执行 **`Maa: Switch MaaFramework version`**（`maa.native.select-maa`）切换到 **`6.0.x`** 后即可直连并单步运行带 Go Custom 组件的全部任务。
   - **选择正确的资源根**：在 MSE 侧边栏确认激活的是 **`assets/interface.json`**（不要选 `dist/gui/interface.json`）。仓库根的 `maatools.config.mts`（已配置 `maaVersion: '6.0.0'` 与 `vscode.agents` 调试挂载点）和 `.vscode/settings.json` 已预置 `maa.pipelineCompletionV2` 与全部 22 份 JSON Schema。
   - **管线编辑与可视化裁剪**：在 `assets/resource/base/pipeline/**/*.json` 中直接使用 MSE 节点定义跳转、引用查找、Flow/MPE 可视化流程图、截图裁剪工具与单节点调试，结合 [docs/game/topology/README.md](../game/topology/README.md) 查看各域实机交互状态拓扑。
   - **Go Agent Delve 断点调试（可选）**：`maatools.config.mts` 已通过 `vscode.agents` 将 `{PROJECT_DIR}/../agent/maasp` 绑定到 `.vscode/launch.json` 中的 `MaaSP Go Agent (MSE Debug)`（同时支持在本机 `.vscode/mse_config.json` 覆盖 `agent.debug`），可在 VS Code 中对任意 Go `CustomAction` / `CustomRecognition` 下断点调试。
   - **命令行 MSE 静态检查**：改动 Pipeline 或 `interface.json` 后可运行 `npx --yes @nekosu/maa-checker assets/interface.json`（或在 VS Code 终端任务中一键执行），确保全部渠道资源包 `0 errors`。
2. **`MaaDebugger` 逐节点单步验收**：
   - 将 `MaaDebugger` 的资源目录指向 `assets/resource/base`（按需叠加 `zh_cn` / `en_us`），即可实时查看每个节点的 `next` 候选列表、OCR 识别原文、模板分值与命中框，避免只在 MXU 中盲跑全流程。
   - 若某节点需要触发仓库内的 Go Custom 组件（如 `SP_Coffee_MatchLoop`、`SP_AriadneGoto`），可用 `maasp dev run-task` 或直接在 MSE 中执行对应任务。
3. **无头单任务直连与日志三件套（`dist/gui/debug/`）**：
   - 在 `dist/gui/` 运行（或使用 `maasp dev run-task`）后，所有可观测现场落在 `<UserDataDir>/debug/`（热开发模式下即 `dist/gui/debug/`）：
     - `maafw.log`：MaaFramework C++ 引擎原始日志，记录完整 Pipeline 节点跳转轨迹、耗时、OCR 识别字符串与模板匹配分值。
     - `diag.jsonl`：Go Agent `DiagStream` 结构化遥测流（单文件上限 `5 MB` 自动轮转 `3` 份备份），记录状态机转移、识别分值、按键决策以及 `layer="perf"` 的 `PerfSpan` 耗时埋点；可用 `maasp dev diag --limit 30` 快速回看末尾记录。
     - `maasp.stderr.log`：Windows 下 Agent 模式重定向的标准错误与 panic 完整协程栈转储。
     - `debug/vision/` / `on_error` 截图：开启视觉调试或任务异常时留存的现场截图；也可随时用 `maasp dev snap --out debug/snap.png` 抓取当前游戏窗口的 720p 归一化画面。
