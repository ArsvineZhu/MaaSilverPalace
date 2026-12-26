# MaaSilverPalace 文档与仓库总索引

MaaSilverPalace (MaaSP) 是面向《白银之城》（`SilverPalace`）的 **MaaFramework 6.0 + 跨平台原生 Agent（默认 Go `maa-framework-go/v4`，按需兼容 C++/ONNX）** 多渠道（官服 / B 服 / 国际服）模块化自动化平台。全仓遵循 [AGENTS.md](../AGENTS.md) 与 [ARCHITECTURE_MAP.md](../ARCHITECTURE_MAP.md) 的五层单向 DAG（`L0 contract/config/platform <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli <- L5 cmd/* + tools/*`）。

## 1. 根目录入口与核心契约

| 文档 / 文件 | 受众 | 内容概要 |
| :--- | :--- | :--- |
| [README.md](../README.md) / [README.en.md](../README.en.md) | 玩家与社区 | 纯 Go 零 Python 便携版快速上手、多服支持、功能概览与透明 Vibe Coding 欢迎说明 |
| [CHANGELOG.md](../CHANGELOG.md) | 玩家与社区 | 自纯 Go 原生重构首版起的分类更新日志 |
| [docs/templates/CHANGELOG_ENTRY.md](templates/CHANGELOG_ENTRY.md) / [RELEASE_NOTES.md](templates/RELEASE_NOTES.md) | 发布维护 | MAA 风格更新日志与直链下载 Release 正文模板（配 `scripts/render_release_notes.py`） |
| [CONTRIBUTING.md](../CONTRIBUTING.md) | 社区贡献者 | 贡献准则、MSE 逐节点调试、Vibe Coding 与中文提交规范 |
| [AGENTS.md](../AGENTS.md) | 协作者与 Agents | MAA 生态第一性原则（Pipeline 管流程 / 原生算法核管难点）、按需 Skill 入口与验收命令 |
| [docs/coding-standards.md](coding-standards.md) | 全员 | Pipeline 编写规范（`next` 轮询、`wait_freezes`、OCR 英文正则）与 Agent 句柄生命周期规范 |
| [.agents/skills/pipeline-guide/SKILL.md](../.agents/skills/pipeline-guide/SKILL.md) / [go-agent-guide](../.agents/skills/go-agent-guide/SKILL.md) | 协作者与 Agents | 按需加载的 Pipeline 与 Go Agent 实战规范 Skill |
| [ARCHITECTURE_MAP.md](../ARCHITECTURE_MAP.md) | 架构与审查 | 由 `scripts/gen_architecture_map.py` 确定性生成的包清单、管线、数据分片与 Schema 清单 |
| [GLOSSARY.md](../GLOSSARY.md) | 全员 | Go 核心包符号（`Session`、`InputBus`、`CameraServo`、`CombatKernel`、`Router` 等）与术语定义 |
| [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md) | 开源合规 | 上游开源组件与社区资产许可清单 |

## 2. 工程实战手册与避坑沉淀（`docs/playbook/`）

直接提炼自 **MaaEnd 4,400+ 提交生产运营经验**、`maa-framework-go` `purego` FFI 机制与《白银之城》实机标定的权威指南：

| 文档 | 内容概要 |
| :--- | :--- |
| [docs/playbook/PLAYBOOK.md](playbook/PLAYBOOK.md) | **必读主手册**：`GetController()` 单次获取防 UAF、`ipcMu` 防 IPC 串包死锁、`purego` ABI 版本对齐、`CacheImageInto` 零拷贝、`PI_USER_DATA_DIR` 读写分离、`parentwatch` 孤儿自毁、`2^53-1` JSON 安全整数、Auto-HDR 位掩码、64×36 `WindowFromPoint` 遮挡检测、官服/B服/国际服正交适配与右上角 `+` 红线 |
| [docs/playbook/cookbook.md](playbook/cookbook.md) | 高频工程配方：新增 L3 隔离业务域、`base + zh_cn + en_us` 薄语系覆盖层、`internal/host` 双端（`Resource` + `AgentServer`）统一注册、`CustomController` 内存帧 C++ 回归测试与 `MaaDebugger` / `MaaSupport` 联调 |
| [docs/playbook/performance.md](playbook/performance.md) | 性能画像与容错：`ppocr_v6/small`（CPU vs DirectML）实测基准、零拷贝帧缓冲复用、`<5ms` 积分图 NCC + HSV 前置门控、`32×18` 帧指纹去重与 `DiagStream` 结构化遥测 |

## 3. 架构规范、工具链与调研档案（`docs/architecture/` & `docs/research/`）

| 文档 | 内容概要 |
| :--- | :--- |
| [docs/cli-and-agent.md](cli-and-agent.md) | `maasp` CLI、`MaaSilverPalace` 原生启动器、退出码、环境变量、`dev snap`/`run-task` 与 MSE/MaaDebugger 联调流 |
| [docs/architecture/design-decisions.md](architecture/design-decisions.md) | **核心架构与工程决策解析（Why）**：Pipeline/Go 边界、`SceneManager`、纯键鼠战斗、3C/希尔伯特室内导航、咖啡/同谋/发报/商港实证与安全红线设计理由 |
| [docs/architecture/principles.md](architecture/principles.md) | Go 5 层单向 DAG 约束、配置/目录单一真相源、轻量架构门禁（`AG-01..04, AG-06`）与资源门禁（`RG-01..04`） |
| [docs/architecture/TOPOLOGY.md](architecture/TOPOLOGY.md) | 目录树式分层状态机（HSM）建模标准、作用域子树挂载、标准复位锚点与反渗透契约 |
| [docs/architecture/tooling.md](architecture/tooling.md) | **完整开发者工具手册**：`setup-workspace`、`verify_repo.py` 三层校验、`resgate`、`gen_architecture_map`、`bundle_release`、`configgen`/`ifgen`/`archgate`、20 份 Schema 与联调指南 |
| [docs/architecture/ecosystem.md](architecture/ecosystem.md) | 《白银之城》与 MAA v6 / PI v2 生态调研与架构对标 |
| [docs/architecture/upstream-assets.md](architecture/upstream-assets.md) | 上游 MIT 开源目录对照与 OCR 模型选型参考 |
| [docs/research/2026-12-23-3c-and-3d-navigation-research-dossier.md](research/2026-12-23-3c-and-3d-navigation-research-dossier.md) | 3C 与 3D 空间导航实证研究档案 |
| [docs/research/2026-12-24-gamepad-control-feasibility.md](research/2026-12-24-gamepad-control-feasibility.md) | ViGEmBus 虚拟手柄可行性研究档案（**仅限非战斗 3D 移动/视角研究；实时战斗已切回键鼠**） |
| [docs/research/2026-12-24-maa-ecosystem-and-architecture-comparison.md](research/2026-12-24-maa-ecosystem-and-architecture-comparison.md) | MAA / MaaEnd 生态对标与 Pipeline/原生算法核边界指南 |

## 4. 游戏导航、3C 原语与 6 大业务域（`docs/game/` & `docs/domains/`）

| 领域 / 层级 | 文档 | 管线前缀 / Go 包 | 内容概要 |
| :--- | :--- | :--- | :--- |
| **L1 3C 与镜头** | [docs/game/3c-and-camera.md](game/3c-and-camera.md) | `internal/c3` | `SettingsGuard`、小地图北向视锥闭环伺服（`CameraServo`）、简化战斗 25 Hz 内核与扫描码输入 |
| **L2 全局导航** | [docs/game/topology/README.md](game/topology/README.md)<br>[docs/game/navigation-topology.md](game/navigation-topology.md) | `internal/ariadne` / `SP_Ariadne*` | 模块化 7 域 `sp://...` 交互状态拓扑（自动生成 Mermaid 图谱与零漂移门禁）及 `1280×720` 锚点坐标 |
| **L3 日常例程** | [docs/domains/dailies/README.md](domains/dailies/README.md)<br>[stamina-and-freetime.md](domains/dailies/stamina-and-freetime.md) | `internal/domain/dailies` | 邮件、产业、漫游待办、侦探行令、活动签到编排、双体力目录与三阶段体力/空闲行程跳过状态机 |
| **L3 历练战斗** | [docs/domains/combat/README.md](domains/combat/README.md) | `internal/domain/combat` | 5 大类 24 座精力副本分片目录（`data/combat/`）、体力保底护栏与有界竞技场战斗 |
| **L3 悬赏缉录** | [docs/domains/bounties/README.md](domains/bounties/README.md) | `internal/domain/bounties` | 万事公契栏接取、线索观察 NCC 准星定位 + 战斗子节点 + 大悬赏领奖闭环 |
| **L3 希尔伯特旅馆** | [docs/domains/hilbert/README.md](domains/hilbert/README.md) | `internal/domain/hilbert` | 零体力肉鸽周常：入住、房间清剿、催化剂/礼宾卡评分选择与安全保存退出 |
| **L3 咖啡工坊** | [docs/domains/minigames/coffeehouse/rules.md](domains/minigames/coffeehouse/rules.md) | `internal/domain/coffeehouse` | 720p 布局契约（`data/coffeehouse/ui_layout.json`）、零 OCR 配料识别与加热/打奶泡 QTE |
| **L3 红藤秘弈** | [usage.md](domains/minigames/scarlet-gambit/usage.md) · [rules.md](domains/minigames/scarlet-gambit/rules.md) · [cookbook.md](domains/minigames/scarlet-gambit/cookbook.md) · [gotchas.md](domains/minigames/scarlet-gambit/gotchas.md) · [performance.md](domains/minigames/scarlet-gambit/performance.md) | `internal/domain/scarletgambit` | 难度 I–VIII 完整计分管线、组合枚举搜索、利息保护商店策略与 18 状态机 |

## 5. 按任务快速跳转

- **刚接手项目或准备写新代码**：先看 [AGENTS.md](../AGENTS.md)、[架构与工程决策解析（Why）](architecture/design-decisions.md) 与 [docs/playbook/PLAYBOOK.md](playbook/PLAYBOOK.md)。
- **查找仓库工具、参数与测试门禁**：直奔 [开发者工具链与联调手册](architecture/tooling.md) 与 [CLI 与无头调试指南](cli-and-agent.md)。
- **新增日常、活动、小游戏或战斗模块**：照着 [docs/playbook/cookbook.md](playbook/cookbook.md) 走。
- **排查 Win32 点击失效、Auto-HDR 色偏、B 服识别或 IPC 卡死**：直奔 [docs/playbook/PLAYBOOK.md](playbook/PLAYBOOK.md) 第二、三章。
- **使用命令行调试或构建跨平台便携发布包**：查阅 [docs/cli-and-agent.md](cli-and-agent.md)。
