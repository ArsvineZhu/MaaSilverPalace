# MaaSilverPalace 文档中心

MaaSilverPalace（MaaSP）是面向《白银之城》（`SilverPalace`）的 **MaaFramework 6.0 + Go (`maa-framework-go/v4`) / C++20 (`sp_native`)** 多渠道（官服 / B 服 / 国际服）自动化项目。文档按 [Diátaxis](https://diataxis.fr/) 四象限组织：入门指南、操作与排障手册、架构决策与原则、纯事实领域参考。

## 阅读动线速查

| 你的角色                        | 建议起点                                                                                                                                               | 说明                                                        |
| :------------------------------ | :----------------------------------------------------------------------------------------------------------------------------------------------------- | :---------------------------------------------------------- |
| **玩家 / 终端用户**             | [README.md](../README.md) · [QUICKSTART.txt](QUICKSTART.txt)                                                                                           | 下载运行、便携版目录、基础设置与常见问题                    |
| **首次贡献者**                  | [CONTRIBUTING.md](../CONTRIBUTING.md) · [开发环境与工具链](development/tooling.md)                                                                     | 统一基于 **`dev`** 分支协作，装配 `install/` 热开发工作区   |
| **Pipeline / Interface 作者**   | [编码与 Pipeline 规范](development/coding-standards.md) · [maafw-pipeline](../.agents/skills/maafw-pipeline/SKILL.md)                                  | 720p 规范、JSONC、`SceneManager`、`Keymap.json` 与 MSE 校验 |
| **Go / C++20 Agent 引擎开发者** | [架构原则与符号表](architecture/principles.md) · [工程实战手册](development/playbook.md) · [go-agent-guide](../.agents/skills/go-agent-guide/SKILL.md) | 5 层单向 DAG、借用句柄安全、`sp_native` FFI、性能画像与避坑 |

> 协作代理（AI / Coding Agent）请先阅读根目录 [AGENTS.md](../AGENTS.md) 与 [.agents/skills/README.md](../.agents/skills/README.md)。

## 1. 开发与工程手册（`docs/development/`）

| 文档                                                   | 内容概要                                                                                                    |
| :----------------------------------------------------- | :---------------------------------------------------------------------------------------------------------- |
| [coding-standards.md](development/coding-standards.md) | Pipeline JSONC、ProjectInterface V2（`assets/interface.json` + `assets/tasks/`）与 Go / C++20 编码规范      |
| [tooling.md](development/tooling.md)                   | 环境准备、`uv run setup-workspace`、MSE / `@nekosu/maa-tools`、`verify_repo.py` 三档校验与 `bundle_release` |
| [cli-and-agent.md](development/cli-and-agent.md)       | `maasp` CLI、`MaaSilverPalace` 原生启动器、退出码（`0/1/2/3/4`）、`PI_USER_DATA_DIR` 与无头调试流           |
| [playbook.md](development/playbook.md)                 | FFI/句柄安全、Windows OS 陷阱、核心算子性能画像（`LocateMinimapLCN` / `SilverCue`）与新增业务域配方         |

## 2. 架构与设计说明（`docs/architecture/`）

| 文档                                                    | 内容概要                                                                                        |
| :------------------------------------------------------ | :---------------------------------------------------------------------------------------------- |
| [principles.md](architecture/principles.md)             | 5 层单向 DAG、`tools/archgate`（`AG-01..04, AG-06`）、JSON Schema 契约与核心模块/符号速查表     |
| [design-decisions.md](architecture/design-decisions.md) | 核心「为什么这样设计」决策解析：手写 PIv2、SceneManager、前台键鼠、C++20 `sp_native` 与安全红线 |
| [topology.md](architecture/topology.md)                 | 目录树式分层状态机（HSM）建模标准、作用域子树挂载、标准复位锚点与反渗透契约                     |
| [upstream-assets.md](architecture/upstream-assets.md)   | 上游 MIT 开源目录对照、红藤秘弈中英对照与 `ppocr_v6/small` OCR 模型选型参考                     |

## 3. 游戏机制与业务域参考（`docs/domains/`）

| 领域 / 层级         | 文档                                                                                                                                                                                                                                                                                                        | 管线 / Go 包                                  | 内容概要                                                |
| :------------------ | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :-------------------------------------------- | :------------------------------------------------------ |
| **L1 3C 与镜头**    | [3c-and-camera.md](domains/3c-and-camera.md)                                                                                                                                                                                                                                                                | `internal/c3`                                 | 镜头标定、`SettingsGuard`、小地图视锥伺服与简化战斗内核 |
| **L2 全局导航拓扑** | [navigation-topology.md](domains/navigation-topology.md)<br>[topology/README.md](domains/topology/README.md)                                                                                                                                                                                                | `internal/ariadne` / `Scene_NavigateToTarget` | `sp://...` 交互状态拓扑、7 域分片与 `1280×720` 锚点坐标 |
| **L3 日常例程**     | [dailies/README.md](domains/dailies/README.md)<br>[stamina-and-freetime.md](domains/dailies/stamina-and-freetime.md)                                                                                                                                                                                        | `internal/domain/dailies`                     | 邮件、产业、漫游待办、侦探行令、签到与双体力目录        |
| **L3 历练战斗**     | [combat/README.md](domains/combat/README.md)                                                                                                                                                                                                                                                                | `internal/domain/combat`                      | 5 大类 24 座精力副本分片、体力护栏与有界竞技场战斗      |
| **L3 悬赏缉录**     | [bounties/README.md](domains/bounties/README.md)                                                                                                                                                                                                                                                            | `internal/domain/bounties`                    | 万事公契栏接取、线索观察、战斗与大悬赏领奖闭环          |
| **L3 希尔伯特旅馆** | [hilbert/README.md](domains/hilbert/README.md)                                                                                                                                                                                                                                                              | `internal/domain/hilbert`                     | 零体力肉鸽周常：入住、室内穿门、卡牌评分与房间配额      |
| **L3 咖啡工坊**     | [coffeehouse/rules.md](domains/minigames/coffeehouse/rules.md)                                                                                                                                                                                                                                              | `internal/domain/coffeehouse`                 | 720p 布局契约、零 OCR 配料识别与加热/奶泡 QTE           |
| **L3 红藤秘弈**     | [usage.md](domains/minigames/scarlet-gambit/usage.md) · [rules.md](domains/minigames/scarlet-gambit/rules.md) · [cookbook.md](domains/minigames/scarlet-gambit/cookbook.md) · [gotchas.md](domains/minigames/scarlet-gambit/gotchas.md) · [performance.md](domains/minigames/scarlet-gambit/performance.md) | `internal/domain/scarletgambit`               | 难度 I–VIII 计分管线、组合枚举搜索、商店策略与状态机    |

## 4. 发布与仓库模板（`docs/templates/` & 根目录）

| 文档                                                                                                                                                                         | 用途                                        |
| :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------ |
| [templates/BETA_NOTES.md](templates/BETA_NOTES.md) · [templates/CHANGELOG_ENTRY.md](templates/CHANGELOG_ENTRY.md) · [templates/RELEASE_NOTES.md](templates/RELEASE_NOTES.md) | 公测增量、更新日志与正式版 Release 正文模板 |
| [CHANGELOG.md](../CHANGELOG.md) · [SECURITY.md](../SECURITY.md) · [TERMS_OF_SERVICE.md](../TERMS_OF_SERVICE.md) · [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md)        | 版本历史、安全策略、使用条款与第三方许可    |
