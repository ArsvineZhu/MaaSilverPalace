# Agent 与开发者工作流

使用 [INDEX.md](../INDEX.md) 与 [ARCHITECTURE_MAP.md](../ARCHITECTURE_MAP.md) 定位模块，使用 [GLOSSARY.md](../GLOSSARY.md) 确认领域术语，架构约束见 [architecture-principles.md](architecture-principles.md)。

## 1. 常用调试与执行入口

- **PI v2 图形界面**：通过 `assets/interface.json` + `agent/main.py` 启动（`agent/pretask_launch.py` 负责 PI v2.7+ UIPI 提权检查与路径探测）。
- **`maasp` 命令行**（统一支持 `--json` 结构体信封）：
  - `maasp daily inspect --json` — 查看能力目录与红线默认值。
  - `maasp daily plan --return-world` — 解析日常执行计划（不发送输入）。
  - `maasp daily run --dry-run` — 离线校验管线与节点完整性。
  - `maasp game goto sp://world/idle --dry-run` — 通过 `AriadneRouter` 校验导航目标。
  - `maasp game observe --json` — 探测运行中的 `UnrealWindow` 窗口。
  - `maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run` — 红藤秘弈干跑（默认跳过领奖）。
  - `maasp minigame coffeehouse --stage 1 --runs 1 --dry-run` — 咖啡工坊干跑（默认跳过领奖）。
  - `maasp combat run --dry-run` — 历练战斗干跑（消耗精力必须显式传 `--allow-stamina`）。
  - `maasp dev compile-interface --check` — 校验 `assets/interface.json` 字节级零漂移。
  - `maasp dev diag --limit 20 --json` — 查看最近结构化诊断事件。

## 2. 分层校验（`scripts/verify_repo.py`）

| 范围 | 命令 | 校验内容 |
| --- | --- | --- |
| 契约与图谱 | `uv run python scripts/verify_repo.py contracts` | `interface_compiler --check`、`gen_architecture_map.py --check` |
| 架构门禁 | `uv run python scripts/verify_repo.py archgate` | `scripts/archgate.py`（`AG-01`..`AG-05`） |
| 资源门禁 | `uv run python scripts/verify_repo.py resgate` | `scripts/resgate.py`（`RG-01`..`RG-04`：单一资源根、体积上限、分组前缀、薄覆盖层、模板存在性） |
| 数据与管线 | `uv run python scripts/verify_repo.py schemas pipelines` | 11 份 Schema（含 `data/` 分片重组与 `maa_pipeline_v2.schema.json`）与递归管线 DAG 检查 |
| 静态质量 | `uv run python scripts/verify_repo.py lint typecheck` | `ruff check`、`ruff format --check`、`basedpyright` |
| 代码量预算 | `uv run python scripts/verify_repo.py loc` | `scripts/loc.py --budget`（`prod_max = 24000`） |
| 自动化测试 | `uv run python scripts/verify_repo.py tests` | `pytest -m "not live"`（含 `tests/test_resource_governance.py`） |
| 终态验收 | `uv run python scripts/verify_repo.py --final` | 并行执行以上全部范围（含 `resgate`） |

## 3. 变更流程

1. 修改 `src/maasp/catalog/` 后执行 `uv run python -m maasp.catalog.interface_compiler --check`。
2. 修改 `assets/resource/` 或 `data/` 后执行 `uv run python scripts/resgate.py` 与 `uv run python scripts/verify_repo.py schemas pipelines`。
3. 增删包、模块、管线、数据分片或 Schema 后执行 `uv run python scripts/gen_architecture_map.py` 刷新 `ARCHITECTURE_MAP.md`。
4. 提交前执行 `uv run python scripts/verify_repo.py --final`，退出码必须为 `0`。
