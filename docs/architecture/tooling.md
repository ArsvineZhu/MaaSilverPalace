# MaaSP 工程工具链与数据驱动标准

本文介绍 MaaSilverPalace 的 Go 编译器级门禁、代码生成工具、14 份 Draft 2020-12 JSON Schema 契约及 MaaFramework 6.x 生态联调工具。

## 1. 本地与 CI 工具链总览

| 工具 / 脚本 | 语言 | 职责与执行时机 |
| :--- | :--- | :--- |
| `go run ./tools/configgen [--check]` | Go | 从 `config/registry.toml` 生成强类型 `internal/config/generated.go` 并校验零漂移 |
| `go run ./tools/ifgen [--check] [--release]` | Go | 校验仓库 `assets/interface.json` 或编译发布包根目录扁平化 `interface.json` |
| `go run ./tools/archgate` | Go | 基于 `go/packages` + `go/types` + `go/ast` 执行 `AG-01..AG-08` 编译期架构门禁 |
| `uv run python scripts/resgate.py` | Python (Dev) | 执行 `RG-01..RG-04` 资源目录、节点前缀、薄覆盖层纯度与模板完整性检查 |
| `uv run python scripts/gen_architecture_map.py` | Python (Dev) | 确定性生成或校验 `ARCHITECTURE_MAP.md`（无时间戳） |
| `uv run python scripts/loc.py --budget` | Python (Dev) | 统计分层代码量，强制校验 `prod_max <= 28500` 与 `15.0% <= test_ratio <= 20.0%` |
| `uv run python scripts/bundle_release.py` | Python (Dev) | 交叉编译纯 Go `maasp` + `MaaSilverPalace` 启动器并组装 Win/Linux/macOS 离线包与在线引导包 |
| `uv run python scripts/verify_repo.py --final` | Python (Dev) | 并行编排全仓 9 大校验域（含双系统 `golangci-lint`、三系统交叉编译与 C++ 引擎测试） |

## 2. 数据分片与 14 份 Draft 2020-12 JSON Schemas

所有游戏规则目录、像素布局与管线拓扑均外置于 `data/` 与 `assets/resource/`，由 `schemas/` 强制校验：

| Schema 文件 | 覆盖目标 | 说明 |
| :--- | :--- | :--- |
| `maa_pipeline_v2.schema.json` | `assets/resource/**/pipeline/**/*.json` | MaaFramework 6.0 Pipeline v2 全量节点识别与动作契约（54 份管线） |
| `daily_profile.schema.json` | 日常档案 JSON | 可重排日常任务开关、次数与安全红线配置 |
| `stamina_stages.schema.json` | `data/combat/*`（分片重组） | 5 大分类 24 座精力副本、消耗与推荐主 C 配置 |
| `bounties.schema.json` | `data/bounties/layout.json` | 悬赏缉录 ROI、点击锚点、子节点坐标与线索模板契约 |
| `hilbert.schema.json` | `data/hilbert/layout.json` | 希尔伯特旅馆入住、催化剂/礼宾卡评分词表与门扉布局 |
| `coffeehouse_layout.schema.json` | `data/coffeehouse/ui_layout.json` | 咖啡工坊 7 关大厅、配料网格、阈值与加热/奶泡 QTE 参数 |
| `ui_layout.schema.json` | `data/scarlet_gambit/ui_layout/*` | 红藤秘弈 `1280×720` 牌桌、商店、徽记颜色原型与双语锚点 |
| `hand_types.schema.json` | `data/scarlet_gambit/hand_types.json` | 9 类牌型基础筹码/诚信度与升级成长 |
| `informants.schema.json` | `data/scarlet_gambit/informants/*` | 68 位情报商声明式 `effects[]` 触发规则 |
| `drinks.schema.json` | `data/scarlet_gambit/drinks.json` | 桌边饮品升级效果与花费 |
| `wax_seals.schema.json` | `data/scarlet_gambit/wax_seals.json` | 火漆印章消耗品目标张数与改造类型 |
| `insignias.schema.json` | `data/scarlet_gambit/insignias.json` | 卡牌徽记与版本（恐惧/狡黠/欢愉）倍率表 |
| `characters.schema.json` | `data/scarlet_gambit/characters.json` | 6 名可选角色卡组与初始资源修正 |
| `chamber_effects.schema.json` | `data/scarlet_gambit/chamber_effects.json` | 难度 I–VIII、回合数、议室词缀与红藤终局规则 |

## 3. MaaFramework 生态联调工具

- **MXU (`MaaXYZ/MXU`)**：官方通用 PI v2.13 桌面 GUI，直接加载 `interface.json` 并通过 IPC 拉起 `agent/maasp`。
- **MaaSupport (`nekosu.maa-support`)**：VS Code 插件，支持管线节点定义跳转、引用查找与 `1280×720` 截图框选裁剪。
- **MaaDebugger / MaaPipelineEditor**：用于实时观察识别框命中详情与可视化审查多文件 `[JumpBack]` 状态图。
