# 开发环境、工具链与校验手册

本文覆盖 `MaaSilverPalace` 在 `dev` 分支上的环境搭建、热开发工作区装配、静态检查、三档校验与发布打包命令。

---

## 1. 前置依赖

| 工具             | 最低版本 / 说明                                                     |
| :--------------- | :------------------------------------------------------------------ |
| **Go**           | `1.26+`（`go.mod` 锁定 `go 1.26.0`、`maa-framework-go/v4 v4.0.0`）  |
| **Python + uv**  | Python `>= 3.12`（`pyproject.toml` 声明），通过 `uv` 管理脚本依赖   |
| **Node.js**      | `>= 22`（`package.json` `engines.node`），运行 `@nekosu/maa-tools`  |
| **C++20 工具链** | `CMake` + Windows **MSVC 2022 x64**（优先）或 Linux/macOS Clang/GCC |

---

## 2. 首次拉取与热开发工作区（`install/`）

所有功能与修复统一基于 `dev` 分支开发：

```bash
# 1. 从 dev 切出工作分支
git checkout -b feat/<topic> origin/dev

# 2. 安装 Python 与 Node 开发依赖
uv sync
pnpm install

# 3. 编译 C++20 原生实时核 sp_native（需 CMake + C++20 编译器）
uv run python scripts/build_sp_native.py

# 4. 一键装配 install/ 热重载工作区
uv run setup-workspace
```

`setup-workspace`（`scripts/setup_workspace.py`）会完成：

1. 拉取并缓存 `MaaFramework`、`MXU` 与 `ppocr_v6/small`（`det.onnx` / `rec.onnx`）到工作区；
2. 挂接资源目录（含 `resource_adb`、多语系 `locales` 与 `data`），并部署独立 `install/interface.json` 与 `sp_native` 动态库；
3. 安装 MXU 主程序为 `install/MaaSilverPalace(.exe)`，编译 `cmd/maasp` 至 `install/agent/maasp(.exe)`。

**Windows 注意**：运行 `install/MaaSilverPalace.exe` 需**以管理员身份启动**（避免 UIPI 拦截键鼠消息）；重编报文件占用时先关闭 GUI 与残留 `maasp.exe`。

---

## 3. VS Code MSE 与 `@nekosu/maa-tools`

仓库预置 `.vscode/` 与 `maatools.config.mts`（`interfacePath: 'assets/interface.json'`、`maaVersion: '6.0.0'`）：

- 推荐插件：`nekosu.maa-support`（MSE）与 `golang.go`。
- `vscode.agents` 的键必须与 `assets/interface.json` 的 `agent.child_exec` 完全一致（当前为 `agent/maasp`，经 `assets/agent` 目录链接指向 `install/agent`），值为 `.vscode/launch.json` 中对应的调试会话名 **`MaaSP Go Agent (MSE Debug)`**；MSE 调试会替换 `{AGENT_ID}` 与 `{AGENT_ENV}`。
- 在 MSE 中激活 `assets/interface.json`（而非 `install/interface.json`）。运行过 `setup-workspace` 后工作区会同时发现这两个资源根，请在 MSE 资源根列表中保持选择 `assets/interface.json`；并确认 MaaFramework 版本为 `6.0.x`（与 `maaVersion: '6.0.0'` 一致），可通过命令面板运行 **`Maa: Switch MaaFramework version`** 切换。
- `tools/schema/` 中 `pipeline.schema.json`、`interface.schema.json`、`interface_import.schema.json`、`interface_config.schema.json` 固定同步自 MaaFramework `v6.0.0` 的 `tools/`（不要在未升级运行时版本时直接覆盖为 `main` 分支 schema）；`custom.action.schema.json` 与 `custom.recognition.schema.json` 由本仓库维护，新增或重命名 Custom 组件时与 `internal/host/runtime.go` 同步更新。
- MSE 的任务配置写入被忽略的 `assets/config/`（`mse-*.json` 与镜像 `maa_pi_config.json`）。删除/重命名任务或选项后，若 MSE 控制面板提示找不到任务，删除对应旧任务项或在关闭 MSE 后清空 `assets/config/` 让插件重新生成。
- `@nekosu/maa-tools test` 需要 `maatools.config.mts` 中的 `test.cases`（当前仓库未配置识别截图测试集，`maa-tools test --list` 会报 `test-config-missing`）；实际 MSE 联调使用上述调试 Agent 与实机控制器，流程回归由 Go 集成测试承担。

常用 pnpm 命令（定义于 `package.json`）：

| 命令                     | 实际执行                                      | 用途                                       |
| :----------------------- | :-------------------------------------------- | :----------------------------------------- |
| `pnpm check`             | `maa-tools check`                             | MSE 生态静态校验（含 `mpe-config: error`） |
| `pnpm check:schema`      | `uv run python tools/validate_schema.py`      | 官方 JSON Schema + Pipeline/Interface 校验 |
| `pnpm format`            | `prettier --write "assets/**/*.{json,jsonc}"` | 格式化并排序 Pipeline / Interface JSONC    |
| `pnpm format:check`      | `prettier --check "assets/**/*.{json,jsonc}"` | 检查资源 JSONC 格式漂移                    |
| `pnpm format:docs`       | `prettier --write "**/*.md"`                  | 格式化全部 Markdown 文档                   |
| `pnpm format:docs:check` | `prettier --check "**/*.md"`                  | 检查 Markdown 格式漂移                     |

---

## 4. 三档分层校验（`scripts/verify_repo.py`）

`scripts/verify_repo.py` 并发编排 8 个单项校验域，提供 `--fast`、`--dev`、`--final` 三档开关（别名 `fast` / `dev` / `final` / `full`）：

```bash
uv run python scripts/verify_repo.py --fast    # contracts + schemas + pipelines
uv run python scripts/verify_repo.py --dev     # 开发期全检：含 archgate、lint 与 tests-fast
uv run python scripts/verify_repo.py --final   # 终态验收：含三平台交叉编译与完整 C++ 集成测试
uv run python scripts/verify_repo.py [SCOPE ...] [--jobs 4] [--root .] [--json] [--verbose]
```

> `--fast` / `--dev` / `--final` 不可与位置参数 `SCOPE` 同时混用；不传参数时默认执行 `--final`。

### 4.1 校验域一览

| `SCOPE`      | 核心检查内容                                                                             | 适用档位                       |
| :----------- | :--------------------------------------------------------------------------------------- | :----------------------------- |
| `contracts`  | `interface.json` 契约与 `CHANGELOG.md` 规范校验                                          | `--fast` / `--dev` / `--final` |
| `schemas`    | `tools/schema/` 与 `schemas/*.schema.json` 全量校验 `data/` 与 `assets/`                 | `--fast` / `--dev` / `--final` |
| `pipelines`  | 全量 Pipeline JSONC `next` / `on_error` DAG 悬空引用检查                                 | `--fast` / `--dev` / `--final` |
| `archgate`   | `go run ./tools/archgate`（`AG-01..04, AG-06`）                                          | `--dev` / `--final`            |
| `lint`       | `gofmt -l`、`go vet ./...`、`golangci-lint`（若安装）、`ruff`、`basedpyright`            | `--dev` / `--final`            |
| `tests-fast` | `MAASP_DISABLE_OS_INPUT=1 go test -short ./...`                                          | `--dev`                        |
| `build`      | 交叉编译 `cmd/maasp` 与 `cmd/setup`（`linux/amd64`、`windows/amd64`、`darwin/arm64`） | `--final`                      |
| `tests`      | `MAASP_DISABLE_OS_INPUT=1 go test -count=1 ./...`（含 MaaFW C++ 引擎集成测试）           | `--final`                      |

### 4.2 静态架构门禁（`tools/archgate`）

```bash
go run ./tools/archgate [--root .]
```

- **`AG-01`**：强制五层单向 DAG（`L0 ← L1 ← L2 ← L3 ← L4 ← L5`），L3 兄弟域零横向导入，生产代码禁止导入 `tests/` 或 `tools/`。
- **`AG-02`**：`syscall`、`unsafe`、`os/exec` 与 `golang.org/x/sys/*` 仅限 `internal/platform`、`internal/setup`、`cmd/setup` 与 `tools/`。
- **`AG-03`**：`maa.Init` / `maa.AgentServer*` 仅限 `internal/host`；`GetController()` / `GetResource()` 仅限 `internal/platform/session.go`。
- **`AG-04`**：`vision`、`c3`、`ariadne`、`domain/*` 严禁裸起 `go func()` 并发访问会话。
- **`AG-06`**：`internal/` 非 CLI 生产代码禁止调用 `fmt.Print*` / `log.*`，统一使用 `diag.Emit`。

---

## 5. 发布打包与版本说明

```bash
# 构建指定平台完整包（full）或在线引导包（online）或两者（both）
uv run python scripts/bundle_release.py \
  --platform win-x86_64 \
  --bundle both \
  --version 1.1.0 \
  --prebuilt-native-dir <sp_native_out_dir>

# 校验 CHANGELOG.md 与渲染发布正文
uv run python scripts/render_release_notes.py --check-changelog
uv run python scripts/render_release_notes.py --version 1.1.0 --dist-dir dist/release --out dist/release/RELEASE_NOTES.md
```

发布 ZIP 根目录直接包含 `interface.json`、启动器与资源目录，不额外套版本号目录，以便 MXU 自动更新直接覆盖安装目录。手动安装时先创建独立目录，再将 ZIP 内容解压到该目录。

主要参数（`scripts/bundle_release.py`）：

- `--platform`：`win-x86_64`（默认）、`linux-x86_64`、`macos-arm64`；
- `--bundle`：`full`（离线完整包）、`online`（在线引导包）、`both`（默认）；
- `--version`：必填版本号；`--channel`：默认 `dev`；
- `--out-dir`：产物目录（默认 `dist/release`）；`--cache-dir`：上游组件缓存目录；
- `--prebuilt-native-dir`：复用 CI 或本地预编译好的 `sp_native` 动态库目录。

---

## 6. 实机截图 Fixture

原始截图保存在本地 `docs/captures/`。目录按玩法分类，时序采集保留帧编号和对应的元数据。失败截图放在 `on_error_archive/<功能>/`，调试裁图放在 `diagnostic_crops/<功能>/`。

```bash
# 查看新增、变更和移除数量
go run ./tools/capturesync -dry-run

# 增量脱敏并生成分类 ZIP 与索引
go run ./tools/capturesync

# 上传至 fixtures-captures-v1，校验 SHA-256 后清理旧归档
go run ./tools/capturesync -upload
```

分类包输出到 `dist/fixtures/`，索引为 `FIXTURES_INDEX.json`。战斗时序裁图按帧分包，保留同帧的小地图与 QTE 裁图。下载所需分类包后解压到仓库根目录即可。

上传需要已登录的 GitHub CLI。脚本会按内容复用未变化的归档，校验远端摘要后移除已过期的同名分类包和旧总包。新增裁图需先核对是否包含账号信息，并在脱敏规则中登记尺寸和遮盖区域。
