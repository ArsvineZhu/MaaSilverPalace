# MaaSilverPalace (MaaSP)

基于 **MaaFramework 6.0** 的《白银之城》(`SilverPalace`) 分层模块化、双语（`zh_cn` / `en_us`）自动化平台。

平台采用**四层隔离架构**与**目录树式分层状态机（HSM）**设计：底层统一封装非侵入式 Win32 后台交互（`FramePool` + `SendMessageWithCursorPos`）、`1280×720` 坐标归一化、`ppocr_v6/small` 双语 OCR 与 JSON Schema 校验；上层按玩法域横向隔离日常例程、小游戏及未来战斗/大世界模块，且默认坚守**零体力（`精力` / `空闲行程` / `Free Time`）消耗护栏**。

## 环境要求

- **操作系统**：Windows 10/11（向实机游戏窗口注入输入需以**管理员权限**启动终端）
- **运行环境**：Python 3.14+ 与 [`uv`](https://docs.astral.sh/uv/)
- **游戏客户端**：《白银之城》PC 客户端（窗口类 `UnrealWindow`，标题前缀 `SilverPalace`），保持窗口未最小化（任意 16:9 分辨率自动归一化至 `1280×720`）
- **运行方式**：通过 [assets/interface.json](assets/interface.json) 与 [agent/main.py](agent/main.py) 原生对接 **MXU**、**MFAAvalonia** 与 **MaaPiCli**，亦提供 `maasp` 分层命令行工具

## 快速开始

```powershell
# 安装依赖并同步 maasp 命令行入口
uv sync

# 查看分组命令与子命令帮助
uv run maasp --help

# 探测运行中的 SilverPalace 窗口（只读，不发送输入）
uv run maasp probe

# 查看零体力日常任务清单、生成可重排日常配置并干跑校验
uv run maasp daily --list
uv run maasp daily --init-profile config/daily_profile.json
uv run maasp daily --profile config/daily_profile.json --dry-run

# 查看 24 座历练精力副本目录并离线干跑（实机消耗精力需显式传 --allow-spend-stamina）
uv run maasp daily stamina list
uv run maasp daily stamina run --category daily_prep --stage fund_raising --dry-run

# 离线分析与干跑小游戏（红藤秘弈 / 咖啡工坊，默认 0 空闲行程）
uv run maasp daily minigame sg analyze docs/captures/06_match_board.png --json
uv run maasp daily minigame sg run --difficulty 1 --runs 1 --dry-run
uv run maasp daily minigame coffeehouse run --stage 1 --runs 1 --dry-run

# Layer 1 全局导航与 HSM 子树往返干跑
uv run maasp game goto scarlet-gambit --dry-run
uv run maasp game goto coffeehouse --dry-run

# 运行快速工程校验（JSON Schemas + ruff + basedpyright + 纯单元测试）
uv run python scripts/check.py --fast

# 提交前全量校验（含全截图离线 OCR 回放测试与微基准）
uv run python scripts/check.py --all --bench
```

## 架构分层与域模块矩阵

完整分层设计与目录树式 HSM 契约见 **[docs/architecture/TOPOLOGY.md](docs/architecture/TOPOLOGY.md)**。

| 层级 / 域 | 代码与命名空间 | 当前状态 | 文档入口 |
| :--- | :--- | :--- | :--- |
| **Layer 0 · 平台与运行时** | `src/maasp/platform/` | 已落地（Win32 后台输入、双语 OCR、Schema CI、离线回放与 `RunTelemetry`/`StuckStateTracker`） | [开发手册](docs/platform/PLAYBOOK.md) / [避坑指南](docs/platform/GOTCHAS.md) |
| **Layer 1 · 游戏外壳与 3C 导航** | `src/maasp/game/` · `SP_Common_*` / `SP_*` | 已落地并实机验收（全局 HSM、月卡中断、`O(1)` 复位、小游戏往返、`SettingsGuard`、小地图闭环标定与 `Controls3C`） | [全局导航拓扑](docs/game/navigation-topology.md) / [3C 与镜头](docs/game/3c-and-camera.md) |
| **Layer 2 · 日常例程域** | `src/maasp/domains/dailies/` · `SP_*` | 5 项零体力简中日常已实机验收，支持可重排 `DailyProfile` 与细粒度子项开关 | [日常域验收与清单](docs/domains/dailies/README.md) / [双体力目录](docs/domains/dailies/stamina-and-freetime.md) |
| **Layer 2 · 有界战斗与历练精力** | `src/maasp/domains/combat/` · `SP_Stamina*` | 已落地（24 座外置 `历练` 目录、`BoundedArenaController`、`SettingsGuard` + 简化模式、双层零体力默认护栏） | [战斗域文档](docs/domains/combat/README.md) |
| **Layer 2 · 小游戏：红藤秘弈** | `src/maasp/domains/minigames/scarlet_gambit/` · `SG_*` | 已落地（双语 68 知情者目录、6 角色适配、红藤终局与全离线回放） | [使用指南](docs/domains/minigames/scarlet-gambit/usage.md) / [规则规格](docs/domains/minigames/scarlet-gambit/rules.md) |
| **Layer 2 · 小游戏：咖啡工坊** | `src/maasp/domains/minigames/coffeehouse/` · `SP_Coffee_*` | 已落地并实机验收（`<4ms` 零 OCR 高速配料识别、0 空闲行程闭环与自动进退） | [规则与校准](docs/domains/minigames/coffeehouse/rules.md) |
| **Layer 2 · 大世界与周期战斗扩展** | `SP_Combat_*` / `SP_World_*` | 规划扩展（`希尔伯特旅馆`、`假想实验` 与大世界探索） | [架构拓扑](docs/architecture/TOPOLOGY.md) |

## 仓库结构

```text
.
├── assets/
│   ├── interface.json            # MaaFramework Project Interface v2 清单
│   └── resource/                 # 分层双语资源（base/model/ocr ppocr_v6/small、zh_cn/pipeline）
├── agent/main.py                 # 通用 GUI 宿主的 AgentServer IPC 入口（委托 maasp.composition）
├── resource/                     # 外置 JSON 目录（含红藤秘弈与 stamina_stages.json）及基础 Pipeline
├── schemas/                      # 全部数据目录、DailyProfile 与 Pipeline v2 的 JSON Schema (Draft 2020-12)
├── scripts/                      # check.py（低噪校验）与 catalog_diff.py
├── src/maasp/                    # AST 校验单向依赖的四层 Python 包
│   ├── platform/                 # Layer 0: Win32/Static 控制器、配置、MaaSPRuntime、遥测
│   ├── game/                     # Layer 1: 全局 HSM 导航、SettingsGuard、镜头标定、3C 与关游动作
│   ├── domains/                  # Layer 2: 水平隔离的 dailies/、combat/ 与 minigames/{scarlet_gambit,coffeehouse}/
│   ├── composition.py            # Layer 3: Resource 与 AgentServer 共享注册入口
│   └── cli/                      # Layer 3: maasp 分层 CLI（daily / game / task / probe / capture / bench / agent）
├── tests/                        # 纯单元测试、AST 层级边界测试、Schema 校验与全截图离线回放测试
└── docs/                         # 四层文档体系（architecture / platform / game / domains / captures）
```

## 文档导航

完整文档地图请访问 **[docs/INDEX.md](docs/INDEX.md)**：

- **全项目分层拓扑与 HSM 规范**：[docs/architecture/TOPOLOGY.md](docs/architecture/TOPOLOGY.md)
- **协作者与 Coding Agents 规范**：[AGENTS.md](AGENTS.md)
- **平台开发手册与工程配方**：[docs/platform/PLAYBOOK.md](docs/platform/PLAYBOOK.md) / [docs/platform/COOKBOOK.md](docs/platform/COOKBOOK.md)
- **平台避坑指南与性能架构**：[docs/platform/GOTCHAS.md](docs/platform/GOTCHAS.md) / [docs/platform/performance.md](docs/platform/performance.md)
- **游戏导航拓扑与 3C 镜头基建**：[docs/game/navigation-topology.md](docs/game/navigation-topology.md) / [docs/game/3c-and-camera.md](docs/game/3c-and-camera.md)
- **领域模块文档**：[日常域](docs/domains/dailies/README.md) / [战斗与历练精力](docs/domains/combat/README.md) / [红藤秘弈](docs/domains/minigames/scarlet-gambit/usage.md) / [咖啡工坊](docs/domains/minigames/coffeehouse/rules.md)
- **开源许可与致谢**：[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
