# `maasp` 命令行与 Agent 集成指南

桌面玩家请直接使用 [README.md](../README.md) 中的 Windows 图形界面。`maasp` 命令行与 `AgentServer` IPC 入口面向 Agent 编排、源码开发、离线排查与无头验证。

## 开发环境准备

```powershell
# Python 3.14+ 与 uv
uv sync
uv run maasp --help
```

统一输出信封支持 `--json`，退出码约定：`0` 成功、`1` 运行失败、`2` 用法错误、`4` 安全红线拦截。

## 常用命令速查

### 日常例程（`daily`）

```powershell
uv run maasp daily inspect
uv run maasp daily plan --tasks mail,estate,todo,pass --return-world --json
uv run maasp daily init-profile config/daily_profile.json
uv run maasp daily run --profile config/daily_profile.json --dry-run --json
```

### 游戏与路由（`game`）

```powershell
uv run maasp game observe --json
uv run maasp game goto sp://world/idle --dry-run --json
uv run maasp game launch --mode check --json
uv run maasp game close --dry-run --json
```

### 小游戏（`minigame`，默认零空闲行程）

```powershell
uv run maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run --json
uv run maasp minigame coffeehouse --stage 1 --runs 1 --dry-run --json

# 显式消耗空闲行程领奖需附加 --allow-free-time
uv run maasp minigame scarlet-gambit --difficulty 1 --runs 1 --claim-rewards --allow-free-time --ep cpu --json
uv run maasp minigame coffeehouse --stage 1 --runs 1 --claim-rewards --allow-free-time --ep cpu --json
```

### 战斗、悬赏与希尔伯特旅馆（`combat`）

```powershell
uv run maasp combat list --json
uv run maasp combat run --category daily_prep --stage fund_raising --dry-run --json
uv run maasp combat bounties --dry-run --json
uv run maasp combat hilbert --dry-run --json

# 实机运行历练并消耗自然精力需显式附加 --allow-stamina
uv run maasp combat run --category equipment_prep --stage wolf_king_hunt --max-runs 1 --allow-stamina --ep cpu --json
```

### 开发、GUI 装配与打包（`dev` / `scripts`）

```powershell
# 启动开发态 MXU GUI（dist/gui/）
uv run python scripts/launch_gui.py

# 构建 Windows 便携发布包与 SHA256SUMS.txt（dist/release/）
uv run python scripts/launch_gui.py --release --version 20261221

# 编译与校验 assets/interface.json
uv run maasp dev compile-interface --check

# 启动 MaaFramework AgentServer IPC 守护进程
uv run maasp dev agent-server <socket_id>

# 全仓 11 项治理与测试终态验收
uv run python scripts/verify_repo.py --final
```

## AgentServer 与目录布局

- IPC 入口：[agent/main.py](../agent/main.py)（调用 `maasp.host.run_agent_server`）
- 启动环境预检入口：[agent/pretask_launch.py](../agent/pretask_launch.py)
- 便携版自动识别根目录 `maafw/`、`resource/` 与 `locales/`，无需安装 `.venv` 或 `uv`。
- 完整 5 层架构规范与代码门禁（`AG-01`..`AG-05`、`RG-01`..`RG-04`）见 [AGENTS.md](../AGENTS.md) 与 [INDEX.md](../INDEX.md)。
