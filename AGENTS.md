# MaaSilverPalace (MaaSP) 维护指南

MaaSilverPalace 面向《白银之城》（Silver Palace）交付基于 **Python 3.14+ / MaaFramework 6.0** 的自动化运行时、PI v2 图形界面入口（[assets/interface.json](assets/interface.json)）与唯一命令行控制面 `maasp`。仓库入口见 [INDEX.md](INDEX.md)，拓扑统计见 [ARCHITECTURE_MAP.md](ARCHITECTURE_MAP.md)，术语见 [GLOSSARY.md](GLOSSARY.md)，架构规则见 [docs/architecture-principles.md](docs/architecture-principles.md)，工作流见 [docs/agent-workflow.md](docs/agent-workflow.md)。

## AntiRLHF 约束

> 行动前阅读并遵循 `docs/agents/antirlhf/CONSTITUTION.zh-CN.md`：直接推进用户侧实际成果，禁止防御性包装、兼容囤积、无证据猜测与过程打卡。

## 5 层严格单向 DAG 与边界门禁

依赖方向强制为 `L0 platform <- L1 vision/c3 <- L2 ariadne <- L3 domains <- L4 catalog/host/cli`，由 [scripts/archgate.py](scripts/archgate.py) 静态 AST 校验：

- **L0 (`src/maasp/platform/`)**：Win32/`UnrealWindow` 控制器、配置加载与 `config/registry.toml`、结构化 JSONL 诊断流、`InputBus` / `ForegroundLease`、`lifecycle`（UIPI 提权检查、安装路径发现、脱离启动、安全关游）。
- **L1 (`src/maasp/vision/`, `src/maasp/c3/`)**：两个并列原语支柱——`vision`（`VisionEngine`、`FrameContext`、开放 `N` 语系 `LocaleChain`）与 `c3`（`Actuators3C`、`WorldHudSensor`、`MinimapCompassSensor`、`MarkerSensor`、`CameraServo`、`ApproachSkill`、`UnstuckSkill`、`CombatMotorSkill`）。
- **L2 (`src/maasp/ariadne/`)**：`AriadneRouter` 与 `StateURI`（`sp://...`）路由、2D 优先 Dijkstra 导航与 `@spot` 空间租约；跨场景调度归 `Ariadne`，领域内状态机归 MAA 管线。
- **L3 (`src/maasp/domains/`)**：6 个彼此零交叉导入的隔离 `DomainPlugin`：`maasp.domains.dailies`（`DAILIES_PLUGIN`）、`maasp.domains.combat`（`COMBAT_PLUGIN`）、`maasp.domains.bounties`（`BOUNTIES_PLUGIN`）、`maasp.domains.hilbert`（`HILBERT_PLUGIN`）、`maasp.domains.minigames.coffeehouse`（`COFFEEHOUSE_PLUGIN`）、`maasp.domains.minigames.scarlet_gambit`（`SCARLET_GAMBIT_PLUGIN`）。
- **L4 (`src/maasp/catalog/`, `src/maasp/host/`, `src/maasp/cli/`, `agent/`)**：唯一能力目录与 PI v2 编译器（`catalog`）、唯一组合根与 `AgentServer` / Pretask 宿主（`host`）、薄 `gh` 风格命令行（`cli`）与 IPC 入口（`agent/main.py`、`agent/pretask_launch.py`）。

### 代码门禁（`AG-01`..`AG-05`）

- **`AG-01`（DAG 与领域隔离）**：严格向下依赖；零兄弟领域导入；外部模块只能导入领域根 `maasp.domains.<d>`；L2/L3 严禁直接导入 `maa.tasker`（须经 `maasp.vision` / `maasp.platform`）。
- **`AG-02`（务实命名）**：允许 `common.json` 及模块内部 `common.py` / `shared.py`；禁止根级跨层 `src/maasp/utils/` 或 `src/maasp/helpers/` 包；禁止 `legacy`、`compat`、`shim`、`*_old`、`*_bak` 文件名。
- **`AG-03`（能力隔离）**：`ctypes` / `winreg` / `subprocess` 仅限 `src/maasp/platform/` 或 `scripts/`；`maa.agent.agent_server` 仅限 `src/maasp/host/` 或 `agent/main.py`。
- **`AG-04`（类型与配置纪律）**：`src/`、`agent/`、`scripts/`、`tests/` 严禁 `# type: ignore` 或 `# pyright: ignore`；`c3`、`ariadne`、`domains` 禁止对 `config/registry.toml` 已注册键硬编码数值字面量默认参数。
- **`AG-05`（文件长度硬上限）**：所有 `.py` 文件 `<= 700` 行，无豁免注释。

### 资源与数据门禁（`RG-01`..`RG-04`）

统一由 [scripts/resgate.py](scripts/resgate.py) 执行机检，唯一 MAA 资源根为 `assets/resource/{base,<locale>}/`，唯一分片领域数据集根为 `data/{combat,bounties,hilbert,scarlet_gambit}/`：

- **`RG-01`（单一根与体积上限）**：禁止顶层遗留 `resource/` 目录；`assets/resource/**/pipeline/**/*.json` 必须 `<= 350` LOC 且 `<= 20` 个节点（非 `$` 顶层键）；`data/**/*.json` 必须 `<= 600` LOC。
- **`RG-02`（分组子目录与节点前缀归属）**：禁止平铺 `pipeline/*.json`；管线目录仅限 `lifecycle/`、`navigation/`、`domains/dailies/`、`domains/combat/`、`domains/bounties/`、`domains/hilbert/`、`domains/minigames/coffeehouse/`、`domains/minigames/scarlet_gambit/`，并强制校验节点 ID 前缀归属。
- **`RG-03`（基拓扑与薄语系覆盖层纯度）**：`<locale>`（非 `base`）覆盖文件与节点必须存在于 `base` 同路径文件中，且仅允许 `recognition`、`focus`、`$comment` 键（严禁 `next` / `on_error` / `action` / `attach`）；若 `base` 节点的 `recognition.param` 含 `roi`，覆盖层替换 `recognition` 时必须显式保留 `roi`。`assets/interface.json` 的每个 `resource[*].path` 必须以 `{PROJECT_DIR}/resource/base` 开头，仅引用 `{PROJECT_DIR}/resource/...`（零 `../resource` 越界），并覆盖全部 `task[*].entry`。
- **`RG-04`（唯一性、DAG 完整性与模板存在性）**：`base` 与各 `<locale>` 层内禁止重复节点 ID；禁止悬空 `next` / `on_error` / `[Anchor]` 目标；`recognition` 内全部 `template`（含 `all_of` / `any_of` 嵌套）必须存在于 `assets/resource/base/image/<tpl>` 或 `assets/resource/<locale>/image/<tpl>`。

旧 `src/maasp/game/`、`src/maasp/composition.py` 与顶层 `resource/` 必须删除，不留桥接或别名。

## 安全红线与资产保护

- **玩家优先预设与付费隔离**：MXU 图形界面提供面向真实玩家的预设（`DailyRoutine` / `QuickCollect` / `CombatAndRoguelike` / `ScarletGambitOnly`，每个预设均列出全部 12 项任务），勾选任务即实际执行、不设无意义干跑开关；红藤秘弈与咖啡工坊默认领奖（仍保留跳过领奖选项供刷漫游活跃）。CLI 自动化脚本保留 `--dry-run` 与显式开关保护。
- **严禁误触付费与右上角 `+` 充值入口**：识别 ROI 必须与付费解锁、购买等级、补体确认弹窗及右上角 `+` 按钮物理隔离。
- **UIPI 与后台输入规范**：Win32 控制器在 `assets/interface.json` 必须声明 `permission_required: true`；默认截图 `FramePool`，默认输入 `SendMessageWithCursorPos`；仅在拖拽/滚动/3D 视角伺服时经 `ForegroundLease` 临时切换 `Seize` 并立即调用 `post_inactive()`。**严禁在 `AgentServer` 进程内动态调用 `MaaWin32ControllerCreate`（`create_win32_controller`）**——`AgentServer` 未实现该 API，必须复用宿主传入的 `context.tasker.controller`。
- **资源与数据目录规范**：仅通过原子变更维护 `assets/resource/` 与 `data/`，并受 `RG-01..RG-04` 与 12 份 JSON Schema 约束。
- **双语宣传图与打包图标**：`README.md` 与 `README.en.md` 分别引用独立的中英文功能卡（`docs/images/feature-card.png` 与 `docs/images/feature-card-en.png`）；便携版发布包通过 `scripts/launch_gui.py` 纯 Win32 PE 资源 API 将多尺寸 `assets/branding/logo.ico` 写入 `MaaSilverPalace.exe`。
- **单一真相源**：所有能力、任务、选项与 CLI 动词统一定义于 `src/maasp/catalog/`；可调阈值与超时统一登记于 `config/registry.toml`。`assets/interface.json` 与 `ARCHITECTURE_MAP.md` 由编译器/生成器校验字节级零漂移。

## 调试界面与验证命令

日常调试优先通过 **PI v2 GUI（`assets/interface.json` + `agent/main.py`）** 与 **`maasp <noun> <verb>` CLI**（支持 `--json` 统一信封与退出码 `0` 成功 / `1` 运行失败 / `2` 用法错误 / `4` 安全红线拦截）。

```sh
uv run python scripts/verify_repo.py contracts archgate resgate  # 契约、AG-01..AG-05 与 RG-01..RG-04
uv run python scripts/verify_repo.py schemas pipelines            # 12 份 Schema（含 data/ 分片重组）与递归管线 DAG
uv run python scripts/verify_repo.py lint typecheck               # ruff check/format 与 basedpyright
uv run python scripts/loc.py --budget                             # 生产 LOC 预算（<= 28,500）与分层统计
uv run python scripts/verify_repo.py --final                      # 全仓终态验收门禁
```
