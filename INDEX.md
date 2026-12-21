# MaaSilverPalace 仓库索引

MaaSilverPalace 采用 **5 层严格单向 DAG（`L0 platform <- L1 vision/c3 <- L2 ariadne <- L3 domains <- L4 catalog/host/cli`）+ MaaFramework 6.0 PI v2 / AgentServer + `maasp` 唯一命令行** 架构。规则见 [AGENTS.md](AGENTS.md)，术语见 [GLOSSARY.md](GLOSSARY.md)，拓扑统计见 [ARCHITECTURE_MAP.md](ARCHITECTURE_MAP.md)。

## 顶层配置与治理门禁

- [pyproject.toml](pyproject.toml) & [uv.lock](uv.lock) — Python 3.14+ 依赖与 `ruff` / `basedpyright` / `pytest` 配置。
- `config/registry.toml` — 所有可调阈值、超时、容量与路径的单一真相源。
- [tools/loc-budget.toml](tools/loc-budget.toml) — 生产代码总预算（`prod_max = 28500`）与各层上限。
- [tools/length.toml](tools/length.toml) — 单文件长度策略（`.py <= 700` LOC，零豁免）。
- [AGENTS.md](AGENTS.md)、[CONTRIBUTING.md](CONTRIBUTING.md)、[GLOSSARY.md](GLOSSARY.md)、[docs/architecture-principles.md](docs/architecture-principles.md)、[docs/agent-workflow.md](docs/agent-workflow.md) — 治理规范、社区贡献与开发者工作流。

## L0–L3 核心分层（`src/maasp/`）

- `src/maasp/platform/`（**L0**）— Win32 控制器、配置加载、`MaaSPRuntime`、结构化 JSONL 遥测、`InputBus`、`ForegroundLease` 与 `lifecycle`（UIPI 提权检查、路径发现、脱离启动、安全关游）。
- `src/maasp/vision/`（**L1**）— `VisionEngine`、`FrameContext` 与开放 `N` 语系 `LocaleChain`。
- `src/maasp/c3/`（**L1**）— `Actuators3C`、`WorldHudSensor`、`MinimapCompassSensor`、`MarkerSensor`、`CameraServo`、`ApproachSkill`、`UnstuckSkill`、`CombatMotorSkill`。
- `src/maasp/ariadne/`（**L2**）— `AriadneRouter`、`StateURI`（`sp://...`）、2D 优先 Dijkstra 路由与 `@spot` 空间租约（跨场景导航边界）。
- `src/maasp/domains/`（**L3**）— 6 个隔离 `DomainPlugin` 包：
  - `dailies/`（`DAILIES_PLUGIN`）：邮箱、产业、漫游待办、侦探行令、版本活动。
  - `combat/`（`COMBAT_PLUGIN`）：有界 3D 历练副本战斗（默认干跑与 `SettingsGuard` 还原）。
  - `bounties/`（`BOUNTIES_PLUGIN`）：零体力悬赏缉录（子节点 -> 大悬赏 -> 自动领奖）。
  - `hilbert/`（`HILBERT_PLUGIN`）：零体力希尔伯特旅馆有界肉鸽（详见 [docs/domains/hilbert/README.md](docs/domains/hilbert/README.md)）。
  - `minigames/coffeehouse/`（`COFFEEHOUSE_PLUGIN`）：零 OCR 咖啡工坊。
  - `minigames/scarlet_gambit/`（`SCARLET_GAMBIT_PLUGIN`）：红藤秘弈策略求解器与识别器。

- 玩家入口与多语言界面：[README.md](README.md) / [README.en.md](README.en.md) / [docs/cli-and-agent.md](docs/cli-and-agent.md)
- 品牌与 GUI 国际化资产：`assets/branding/`（`logo-512.png`、`logo.ico`）、`assets/locales/`（`logo.png`、`interface/{zh_cn,en_us}.json`）

## L4 表面层与入口（`src/maasp/` & `agent/`）

- `src/maasp/catalog/` — 单一能力目录（`descriptors.py`、`builtin.py`）与 PI v2 确定性编译器（`interface_compiler.py`）。
- `src/maasp/host/` — 唯一组合根（`runtime.py`）、`AgentServer` 宿主（`agent_server.py`）与 PI v2.7+ Pretask 启动编排（`pretask.py`）。
- `src/maasp/cli/` — `gh` 风格薄命令行（`daily run|plan|inspect`、`game goto|observe|launch|close`、`minigame scarlet-gambit|coffeehouse`、`combat list|run|bounties|hilbert`、`dev agent-server|compile-interface|diag|verify`）。
- `agent/main.py` & `agent/pretask_launch.py` — MaaFramework AgentServer IPC 与 PI v2.7+ Pretask 薄入口。

## 资产、分片数据、Schema 与脚本

- `assets/interface.json` — PI v2 图形界面任务、选项、预设与控制器定义（仅引用 `{PROJECT_DIR}/resource/...`，零 `../resource` 越界）。
- `assets/resource/` — 唯一 MAA 资源树：`base/`（`model/ocr/`、`image/{ranks,stamina}/`、`pipeline/{lifecycle,navigation,domains/dailies,domains/combat,domains/minigames/coffeehouse,domains/minigames/scarlet_gambit}/*.json`）及 `zh_cn/`、`en_us/` 等薄语系覆盖层。
- `data/` — 分片顶层领域数据集：`data/combat/`（`meta_and_categories.json`、`stages/*.json`）、`data/bounties/layout.json`、`data/hilbert/layout.json` 与 `data/scarlet_gambit/`（单文件目录、`ui_layout/*.json`、`informants/*.json`），单文件 `<= 600` LOC。
- `schemas/` — 12 份 Draft 2020-12 JSON Schema（含 `maa_pipeline_v2.schema.json` 与分片重组数据集契约）。
- `scripts/archgate.py` — `AG-01`..`AG-05` AST 架构与卫生门禁。
- `scripts/resgate.py` — `RG-01`..`RG-04` 资源树、语系覆盖层纯度、前缀归属与引用完整性门禁。
- `scripts/loc.py` — 生产 LOC 预算与测试比报告器。
- `scripts/gen_architecture_map.py` — 确定性 `ARCHITECTURE_MAP.md` 生成器与 `--check` 校验器。
- `scripts/verify_repo.py` — 分层校验（含 `resgate` 与分片 Schema 校验）及 `--final` 全仓终态验收脚本。
- `tests/` — 单元测试、资源治理门禁测试（`test_resource_governance.py`）、Schema 校验、离线回放与集成测试。
