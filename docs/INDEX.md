# MaaSilverPalace 文档索引

MaaSilverPalace (MaaSP) 是面向《白银之城》(`SilverPalace`) 的 MaaFramework 6.0 双语模块化自动化平台。全仓库文档遵循 [AGENTS.md](../AGENTS.md) 与 [TOPOLOGY.md](architecture/TOPOLOGY.md) 的五层严格单向 DAG 架构（`L0 platform <- L1 vision/c3 <- L2 ariadne <- L3 domains <- L4 catalog/host/cli`），禁止玩法细节渗透至平台层。

---

## 根目录入口与平台架构

| 文档 | 受众 | 内容概要 |
| :--- | :--- | :--- |
| [README.md](../README.md) / [README.en.md](../README.en.md) | 玩家与社区 | Windows 便携版图形界面快速上手、功能概览、界面预览与常见问题 |
| [docs/cli-and-agent.md](cli-and-agent.md) | Agent 与进阶用户 | `maasp` 命令行速查、打包脚本 `scripts/launch_gui.py` 与 `AgentServer` 集成 |
| [AGENTS.md](../AGENTS.md) | 协作者与 Agents | 五层架构红线、`AG-01..05` / `RG-01..04` 门禁、安全不变量与校验命令 |
| [CONTRIBUTING.md](../CONTRIBUTING.md) | 社区贡献者 | Issue/PR 提交流程、Vibe Coding 与 `MITNC-1.0` 说明、CI 软硬门禁与本地校验 |
| [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md) | 法务与维护者 | 已吸收 MIT 上游项目（`Gloaming02/silverpalace-auto`、`MaaCommonAssets`、`YXHXianYu/MaaSP`）的版权与文件清单 |
| [docs/architecture/TOPOLOGY.md](architecture/TOPOLOGY.md) | 全员必读 | 分层架构拓扑、目录树式 HSM 建模标准、标准复位锚点与反渗透契约 |
| [docs/architecture/ecosystem.md](architecture/ecosystem.md) | 架构与规划 | 《白银之城》开源自动化生态调研、MaaFramework 6.x PI v2 最佳实践与演进路线 |
| [docs/architecture/tooling.md](architecture/tooling.md) | 工程与工具链 | `scripts/verify_repo.py`、`archgate.py`、`resgate.py`、12 份 Draft 2020-12 Schemas 与调试工具 |
| [docs/architecture/upstream-assets.md](architecture/upstream-assets.md) | 开源合规 | 许可合规矩阵、`YXHXianYu/MaaSP` 对齐清单、MIT 目录资产与 OCR 模型评测 |

---

## Layer 0：平台与运行时工程文档（`docs/platform/`）

纯平台级通用文档，适用于全部日常、小游戏、战斗与大世界模块，不含任何单一玩法细节。

| 文档 | 内容概要 |
| :--- | :--- |
| [docs/platform/PLAYBOOK.md](platform/PLAYBOOK.md) | 新增任意域模块的端到端工程流程（HSM 子树挂载 -> 720p 采图与后置跃迁表 -> Schema 建模 -> 离线回放 TDD -> Pipeline v2 双端接入 -> 实机验收 -> PR 门禁） |
| [docs/platform/COOKBOOK.md](platform/COOKBOOK.md) | 平台级高频配方：`zh_cn` + `en_us` 分层资源叠加、`Resource` + `AgentServer` 双端注册、Pipeline v2 `[JumpBack]` 规范、`CustomController` 离线回放与 `MaaDebugger`/`MaaSupport` 调试 |
| [docs/platform/GOTCHAS.md](platform/GOTCHAS.md) | Windows UAC/UIPI、`UnrealWindow` 标题尾随空格、150% DPI、Win32 输入模式、临时 `Seize`、`CustomController.connected`、`MaaDbgControlUnit.dll`、`ppocr_v6/small` 与 `AgentServer` 常驻状态等平台坑点 |
| [docs/platform/performance.md](platform/performance.md) | `ppocr_v4` vs `ppocr_v6/small`（CPU / DirectML）基准、碎片 ROI 瓶颈诊断、通用优化杠杆以及 `StuckStateTracker` / `RunTelemetry` / 零体力护栏架构 |

---

## Layer 1：游戏外壳与全局导航（`docs/game/`）

| 文档 | 内容概要 |
| :--- | :--- |
| [docs/game/navigation-topology.md](game/navigation-topology.md) | 《白银之城》目录树式全局 HSM（`/boot/*`、`/world/{idle,camera_calibrated,moving}`、`/menu/root` 与子域挂载）、标准复位锚点、预期后置状态跃迁表与 1280×720 坐标 |
| [docs/game/3c-and-camera.md](game/3c-and-camera.md) | Layer 1 3C 控制与镜头基础设施：`SettingsGuard`（快照/接管/还原）、北向小地图视锥闭环标定（`/world/camera_calibrated`）、`Controls3C` 简化模式战斗原语与 Win32 输入对比矩阵 |

---

## Layer 2：领域玩法模块（`docs/domains/`）

### 日常例程域（`docs/domains/dailies/`）

| 文档 | 命名空间 | 内容概要 |
| :--- | :--- | :--- |
| [docs/domains/dailies/README.md](domains/dailies/README.md) | `SP_Daily_*` / `SP_*` | 全部日常玩法盘点、零体力简中日常与 HSM 往返实机验收矩阵、可重排 `DailyProfile`、`maasp daily` / `maasp game` CLI 用法与演进待办 |
| [docs/domains/dailies/stamina-and-freetime.md](domains/dailies/stamina-and-freetime.md) | `SP_ClaimStamina` / `SP_Coffee_*` | `历练` 6 类 24 座精力副本、`咖啡工坊` 空闲行程小游戏与其余城市/好感活动完整实机目录与消耗规则 |

### 有界竞技场 3D 战斗域（`docs/domains/combat/`）

| 文档 | 命名空间 | 内容概要 |
| :--- | :--- | :--- |
| [docs/domains/combat/README.md](domains/combat/README.md) | `SP_Stamina*` / `SP_Combat_*` | 有界竞技场 3D 战斗架构、双层零体力护栏、`SettingsGuard` + `CombatKernel` 集成与 24 座外置 `历练` 目录（`data/combat/`） |
| [docs/domains/bounties/README.md](domains/bounties/README.md) | `SP_RunBounties` / `SP_Bounty_*` | 零体力悬赏缉录（前置子节点 -> 大悬赏 -> 自动领奖，数据位于 `data/bounties/layout.json`） |
| [docs/domains/hilbert/README.md](domains/hilbert/README.md) | `SP_RunHilbert` / `SP_Hilbert_*` | 零体力希尔伯特旅馆有界肉鸽（数据位于 `data/hilbert/layout.json`） |

### 小游戏域：咖啡工坊（`docs/domains/minigames/coffeehouse/`）

| 文档 | 命名空间 | 内容概要 |
| :--- | :--- | :--- |
| [docs/domains/minigames/coffeehouse/rules.md](domains/minigames/coffeehouse/rules.md) | `SP_Coffee_*` | `咖啡工坊` 规则、720p 实机校准布局、`<5ms` 零 OCR 高速配料识别与 0 空闲行程实机闭环 |

### 小游戏域：红藤秘弈（`docs/domains/minigames/scarlet-gambit/`）

| 文档 | 命名空间 | 内容概要 |
| :--- | :--- | :--- |
| [usage.md](domains/minigames/scarlet-gambit/usage.md) | `SG_*` | `maasp` CLI（`daily minigame sg` 及通用命令）全部参数说明、通用 GUI (`assets/interface.json`) 配置与预设 |
| [rules.md](domains/minigames/scarlet-gambit/rules.md) | `SG_*` | 完整规则、计分顺序、难度 I–VIII 与议室效果、红藤终局、6 名角色卡组、子树 18 状态机与 1280×720 ROI / 截图索引 |
| [cookbook.md](domains/minigames/scarlet-gambit/cookbook.md) | `SG_*` | 零 Python 改动新增商店词条（`catalog_diff.py`）、`maasp daily minigame sg analyze` 离线排查与 JSON 目录扩展 |
| [gotchas.md](domains/minigames/scarlet-gambit/gotchas.md) | `SG_*` | 红藤秘弈专属避坑：拉格升级全屏动画、商店四槽动态混刷、`05 Argos` 10 张重叠手牌、`02 阿芙` 6 槽固定压缩容器、选关动画吞点击与终局/教程弹窗 |
| [performance.md](domains/minigames/scarlet-gambit/performance.md) | `SG_*` | 红藤秘弈求解器微基准、全 58 帧 `maasp bench`（CPU vs DirectML）数据与专属容错护栏矩阵 |

### 规划扩展域与测试基线

- **大世界探索（`SP_World_*`）与周期战斗扩展（`希尔伯特旅馆` / `假想实验`）**：按 [TOPOLOGY.md](architecture/TOPOLOGY.md) 挂载至 `docs/domains/{combat,world}/`，遵循 [PLAYBOOK.md](platform/PLAYBOOK.md) 流程扩展。
- **`docs/captures/`**：覆盖 `en_us`、`zh_cn`、大世界日常（`world/`）、咖啡工坊（`coffeehouse/`）与历练/设置/镜头（`stamina/`）的 1280×720 实机参考截图库（离线回放测试基线，路径保持稳定）。

---

## 按任务快速查找

- **理解项目整体分层与 HSM 规范**：先读 [TOPOLOGY.md](architecture/TOPOLOGY.md)，再查 [AGENTS.md](../AGENTS.md)。
- **开发新的日常、小游戏、战斗或大世界模块**：遵循 [PLAYBOOK.md](platform/PLAYBOOK.md) 与 [navigation-topology.md](game/navigation-topology.md)。
- **排查 Win32 点击失效、DPI 偏移、OCR 模型或 `AgentServer` 状态残留**：查看 [platform/GOTCHAS.md](platform/GOTCHAS.md) 与 [platform/COOKBOOK.md](platform/COOKBOOK.md)。
- **评估通用 OCR 延迟、DirectML 调优与防卡死机制**：查看 [platform/performance.md](platform/performance.md)。
- **了解 3C 简化战斗、镜头闭环标定与设置保护**：查看 [game/3c-and-camera.md](game/3c-and-camera.md) 与 [domains/combat/README.md](domains/combat/README.md)。
- **查看日常模块实机审计与双体力目录**：查看 [domains/dailies/README.md](domains/dailies/README.md) 与 [domains/dailies/stamina-and-freetime.md](domains/dailies/stamina-and-freetime.md)。
- **运行、调优或扩展小游戏模块**：红藤秘弈见 [scarlet-gambit/usage.md](domains/minigames/scarlet-gambit/usage.md) / [rules.md](domains/minigames/scarlet-gambit/rules.md)；咖啡工坊见 [coffeehouse/rules.md](domains/minigames/coffeehouse/rules.md)。
