# `maasp` 命令行、AgentServer 与发布打包指南

桌面玩家请直接使用 [README.md](../README.md) 中的 `MaaSilverPalace(.exe)` 图形界面启动器。统一二进制 `maasp`（源码位于 `cmd/maasp` + `internal/cli`）面向 Agent 编排、PI v2.13 `AgentServer` IPC 守护、Pretask 多服客户端拉起与无头调试。

## 1. 编译与运行（纯 Go `CGO_ENABLED=0`）

```bash
# 编译本地二进制（Linux / macOS / Windows 均强制 CGO_ENABLED=0）
CGO_ENABLED=0 go build -o dist/bin/maasp ./cmd/maasp
CGO_ENABLED=0 go build -o dist/bin/MaaSilverPalace ./cmd/launcher

# 查看帮助与版本
./dist/bin/maasp --help
./dist/bin/maasp --version
```

所有 CLI 命令均支持 `--json` 统一结构化信封（`contract.Envelope`），退出码约定：`0` 成功、`1` 运行失败、`2` 参数/配置错误、`4` 精力/空闲行程红线或 UIPI 提权拦截。

## 2. 三种运行形态（单一二进制 `maasp`）

1. **MXU / PI v2.13 `AgentServer` IPC 守护模式**（由 MXU 自动拉起，单非横杠参数）：
   ```bash
   maasp <socket_id>
   ```
   启动即挂载 `parentwatch` 父进程孤儿自毁监控、Windows `STD_ERROR_HANDLE` 崩溃捕获，并向 `AgentServer` 注册全部 4 项 `CustomRecognition` 与 12 项 `CustomAction`。

2. **PI v2.7+ 多渠道启动 Pretask 模式**（由 `assets/interface.json` 中 `SP_LaunchGame` 调用）：
   ```bash
   maasp --pretask LaunchGamePC '{"channel":"auto"}'
   ```
   支持 `auto` / `official_cn` / `bilibili_cn` / `global`：自动通过 `PCGameSDK.dll` 区分 B 服与官服目录、检索双架构卸载注册表，并在 Windows 提权态下以 `explorer.exe` 中等完整性令牌安全拉起外部 URL 协议。

3. **`gh` 风格人类 / Agent 命令行模式**：

### 日常例程（`daily`）

```bash
maasp daily inspect --json
maasp daily plan --tasks mail,estate,todo,pass --return-world --json
maasp daily init-profile config/daily_profile.json --json
maasp daily run --profile config/daily_profile.json --dry-run --json
```

### 游戏与全局导航（`game`）

```bash
maasp game observe --channel auto --json
maasp game goto sp://world/idle --dry-run --json
maasp game launch --channel bilibili_cn --mode check --json
maasp game close --dry-run --json
```

### 小游戏（`minigame`，CLI 默认零空闲行程保护）

```bash
maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run --json
maasp minigame coffeehouse --stage 1 --runs 1 --dry-run --json

# 显式消耗空闲行程领奖需附加 --allow-free-time
maasp minigame scarlet-gambit --difficulty 4 --runs 1 --claim-rewards --allow-free-time --json
maasp minigame coffeehouse --stage 7 --runs 1 --claim-rewards --allow-free-time --json
```

### 战斗、悬赏与希尔伯特旅馆（`combat`）

```bash
maasp combat list --json
maasp combat run --category daily_prep --stage fund_raising --dry-run --json
maasp combat bounties --scope full --max-bounties 1 --dry-run --json
maasp combat hilbert --max-rooms 12 --dry-run --json

# 实机清体需显式附加 --allow-stamina
maasp combat run --category equipment_prep --stage wolf_king_hunt --max-runs 3 --allow-stamina --json
```

### 开发者与诊断工具（`dev`）

```bash
maasp dev compile-interface --check
maasp dev diag --limit 20 --json
maasp dev agent-server <socket_id>
```

## 3. 本地热开发 GUI 工作区与跨平台便携发布包

### 本地热开发 GUI（`dist/gui/`）

```bash
# 一键装配本地 GUI 工作区（缓存 MXU / MaaFramework，Junction 挂接源码资源并编译 Go 运行时）
uv run setup-workspace

# 常用参数：强制更新组件 / 直连源站 / 装配后启动 / 自定义目录
uv run setup-workspace --update --no-mirror --launch
uv run setup-workspace --dir dist/gui --clean-cache
```

装配后 `dist/gui/resource`、`data`、`locales` 均链接至源码目录，`config/` 保持为独立真实目录（仅硬链接 `registry.toml`）；修改资源后无需重打压缩包，修改 Go 代码后重跑 `uv run setup-workspace` 即可增量更新二进制。Windows 下请以管理员身份运行 `dist/gui/MaaSilverPalace.exe`。

### 跨平台便携发布包构建（零 Python 运行时）

```bash
# 构建 Windows x64 完整便携包 + 在线引导包（dist/release/）
uv run python scripts/bundle_release.py --platform win-x86_64 --bundle both --version dev-20261222

# 构建 Linux x64 / macOS Apple Silicon 离线包
uv run python scripts/bundle_release.py --platform linux-x86_64 --bundle full --version dev-20261222
uv run python scripts/bundle_release.py --platform macos-arm64 --bundle full --version dev-20261222

# 运行全仓终态治理与 C++ 引擎回归门禁
uv run python scripts/verify_repo.py --final
```
