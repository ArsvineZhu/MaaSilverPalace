# MaaSilverPalace 分层架构与文档拓扑

本文定义 **MaaSilverPalace (MaaSP)** 面向《白银之城》(`SilverPalace`) 的全项目分层架构、目录树式分层状态机（HSM）建模标准、模块依赖规则、代码演进路径与文档目录拓扑。

核心原则：**按职责严格分层、按玩法域彻底隔离、以目录树方式挂载子状态机、禁止跨层渗透**。红藤秘弈（Scarlet Gambit）仅是 Layer 2 下的一个小游戏挂载子树；任何单一玩法的规则、道具、界面细节不得污染平台层与全局导航层。

---

## 1. 四层架构总览

```mermaid
flowchart TB
    subgraph L3["Layer 3 - 用户界面与分发打包"]
        UI_GUI["通用 MaaFW GUI 宿主\n(MXU / MFAAvalonia / MaaPiCli)"]
        UI_PI["assets/interface.json\nassets/tasks/*.json & locales/"]
        UI_CLI["开发者 CLI\n(maasp daily / game / task / probe / capture / bench)"]
        UI_RES["分层资源包\nassets/resource/{base,zh_cn,en_us}"]
    end

    subgraph L2["Layer 2 - 领域玩法模块 (domains/)"]
        D_DAILY["domains/dailies/\n声明式 Pipeline v2 + DailyProfile\n邮件 / 活动 / 产业 / 待办 / 通行证"]
        D_MINI["domains/minigames/\n有状态算法插件 + JSON 目录\nscarlet_gambit/ · coffeehouse/"]
        D_COMBAT["domains/combat/\n有界竞技场 3D 简化战斗 / 历练精力"]
        D_WORLD["domains/world/ (规划)\n大世界探索 / 跑图 / 采集"]
    end

    subgraph L1["Layer 1 - 游戏外壳与全局导航 (game/)"]
        G_BOOT["启动子树 /boot/*\nlauncher / login / monthly_card 中断"]
        G_WORLD["大世界子树 /world/*\nidle 根锚点 / camera_calibrated / moving"]
        G_MENU["菜单枢纽 /menu/*\nESC 中心锚点 /menu/root 与日常子入口"]
        G_INT["全局中断与复位契约\nJumpBack 弹窗 / 断线 / 日切 / 逐级回退"]
    end

    subgraph L0["Layer 0 - 平台与运行时基础设施 (platform/)"]
        P_CTRL["Win32 / UnrealWindow 控制器\nFramePool + SendMessageWithCursorPos / 临时 Seize\n720p 坐标归一化 / 未来 ChildSession & Adb"]
        P_MAA["MaaFramework 6.0 运行时\nTasker / Resource / AgentServer 共享注册"]
        P_OCR["双语 OCR 基础设施\nppocr_v6/small + NFKD/空白归一化"]
        P_QA["Schema & 离线回放工具链\nDraft 2020-12 / check.py / StaticImageController"]
        P_OBS["可观测与防卡死框架\nRunTelemetry / StuckStateTracker / 零体力护栏"]
    end

    L3 --> L2
    L3 --> L1
    L2 --> L1
    L2 --> L0
    L1 --> L0
```

### 各层职责边界

| 层级 | 目录标识 | 核心职责 | 禁止包含的内容 |
| :--- | :--- | :--- | :--- |
| **Layer 0：平台与运行时** | `platform/` | Win32/`UnrealWindow` 截屏与输入策略、MaaFramework 6.0 `Tasker`/`Resource`/`AgentServer` 集成、双语 OCR 与文本归一化、Draft 2020-12 Schema 与低噪校验（`scripts/check.py`）、`StaticImageController` 离线回放、`RunTelemetry` 与 `StuckStateTracker` 通用恢复框架、默认零体力护栏基线 | 任何特定游戏页面坐标、任何日常任务步骤、任何小游戏规则/卡牌/商店/求解器细节 |
| **Layer 1：游戏外壳与全局导航** | `game/` | 《白银之城》目录树式全局 HSM 骨架（`/boot/*`、`/world/*`、`/menu/root`）、标准复位锚定点、3D 镜头预校准状态（`/world/camera_calibrated`）、全局 `[JumpBack]` 中断处理器、各域子树的挂载与回退契约 | 单一日常任务的内部领奖逻辑、小游戏内部状态机与数值目录 |
| **Layer 2：领域玩法模块** | `domains/` | 按玩法范式横向隔离的挂载子树：`dailies/`（线性菜单，纯声明式 JSON 优先）、`minigames/`（有状态界面，外置 JSON 目录 + Python 求解器）、`combat/` 与 `world/`（规划扩展层） | 跨域直接耦合（例如日常模块引用小游戏状态机，或两个小游戏共享私有模型） |
| **Layer 3：用户界面与分发** | `assets/`、`agent/` | MaaFramework Project Interface v2 清单（`assets/interface.json`）、按域拆分的任务片段（`assets/tasks/*.json`）、界面多语言文案（`assets/locales/`）、`base + zh_cn + en_us` 分层资源叠层、薄 IPC 入口（`agent/main.py`）与开发者 CLI | 业务逻辑、规则计算或未外置的界面像素坐标 |

---

## 2. 目录树式分层状态机（HSM）建模标准

全游戏操作状态机**严禁**平铺为一张无边界的扁平有限状态机（Flat FSM），必须按照**文件系统目录树（Hierarchical State Machine, HSM）**组织：

```mermaid
flowchart TB
    ROOT["/ (SilverPalace Root)"]

    ROOT --> BOOT["/boot"]
    BOOT --> B_LAUNCH["/boot/launcher"]
    BOOT --> B_LOGIN["/boot/login"]
    BOOT --> B_MC["/boot/monthly_card\n[JumpBack 每日月卡中断]"]

    ROOT --> WORLD["/world"]
    WORLD --> W_IDLE["/world/idle\n[标准复位锚点: 全局根锚点]"]
    WORLD --> W_CAM["/world/camera_calibrated\n[3D 移动前镜头基准态]"]
    WORLD --> W_MOVE["/world/moving\n[WASD / 冲刺 / 交互]"]

    ROOT --> MENU["/menu"]
    MENU --> M_ROOT["/menu/root\n[标准复位锚点: ESC 枢纽]"]
    MENU --> M_MAIL["/menu/mail"]
    MENU --> M_EVENTS["/menu/events"]
    MENU --> M_ESTATE["/menu/estate"]
    MENU --> M_TODO["/menu/todo"]
    MENU --> M_PASS["/menu/pass"]
    MENU --> M_STAMINA["/menu/stamina"]

    ROOT --> MINI["/minigames"]
    MINI --> MG_SG["/minigames/scarlet-gambit/*\n[挂载子树 · 锚点 /lobby]"]
    MINI --> MG_CF["/minigames/coffeehouse/*\n[规划挂载子树]"]
```

### 2.1 作用域子树挂载（Scoped Subtree Mounting）
- 每个日常模块或小游戏都是挂载在树节点下的独立子树（例如 `/menu/mail`、`/minigames/scarlet-gambit/{lobby,...}`、`/minigames/coffeehouse/{...}`）。
- **按需展开（`cd` 语义）**：进入某一模块时，识别器与跳转图**仅展开该子树作用域内的节点**；退出模块时沿原路径逐级回退（`cd ..`）至父级复位锚点，不将其他子树的识别锚点暴露在当前作用域中，消除跨玩法误分类。

### 2.2 标准复位锚定点（Canonical Reset Anchors）
每一条自动化任务都必须能从异常或完成态确定性地收敛回已知标准复位锚点，遵循**局部优先、逐级升级**的恢复顺序：

| 锚点路径 | 作用域级别 | 职责与适用场景 |
| :--- | :--- | :--- |
| **`/world/idle`** | 全局顶层锚点 | 大世界主 HUD 就绪状态；所有跨模块编排、任务起止与最高级别兜底复位的统一归宿（对应 `SP_EnsureMainWorld`）。 |
| **`/menu/root`** | 菜单枢纽锚点 | ESC 主菜单界面；连续执行多个基于菜单的日常子树（`/menu/mail` -> `/menu/events` -> `/menu/todo` -> `/menu/pass`）时直接在此枢纽间切换，无需每次退回 `/world/idle` 再重开菜单。 |
| **子树根锚点** | 域内局部锚点 | 例如 `/minigames/scarlet-gambit/lobby` 或 `/world/camera_calibrated`；域内单步卡死或单局结束先尝试在子树根锚点局部恢复，连续恢复失败后再逐级回退到 `/menu/root` 或 `/world/idle`。 |

### 2.3 预期后置状态跃迁契约（Expected Post-State Transition Contracts）
所有输入动作禁止盲点（fire-and-forget），每条边必须显式声明三元组契约：

```text
(from_state, action) -> expected_states[] | [JumpBack] interrupts[] | fallback_anchor
```

- **`expected_states[]`**：动作触发后必须轮询验证的合法目标状态集合（可包含过渡加载态与最终目标态），未命中任一预期状态则判定动作被吞点击或界面未就绪，按有限重试策略重新执行或回退。
- **作用域 `[JumpBack]` 中断处理器**：针对随机或偶发弹窗声明非破坏性中断分支，处理完毕自动回到原跃迁判定：
  - 登录/大世界层：`/boot/monthly_card`（每日月卡领取弹窗）、日切刷新提示、公告/活动首屏弹窗、断线重连弹窗。
  - 域内层：首次进入某难度或玩法时触发的一次性教程弹窗、二级确认框。
- **`fallback_anchor`**：超过重试上限时确定性回退的目标标准复位锚点。

### 2.4 3D 大世界移动前镜头校准阶段（`/world/camera_calibrated`）
针对未来大世界跑图、委托寻路与副本入口交互，在 `/world/` 下将镜头校准建模为正式前置状态：
- **状态流转**：`/world/idle` -> 传送/锚点重置或罗盘/小地图朝向与俯仰角校准 -> **`/world/camera_calibrated`** -> `/world/moving`（WASD / 冲刺 / 交互）。
- **设计目的**：把不可预测的玩家遗留镜头角度隔离在进入移动之前，为所有 3D 跑图与交互脚本提供统一、确定性的相机参考系；任何偏航或受阻恢复都先回到 `/world/camera_calibrated` 重校，再继续移动。

实机验证过的完整《白银之城》HSM 路径、坐标、后置状态跃迁表与回退规则见 [docs/game/navigation-topology.md](../game/navigation-topology.md)。

---

## 3. 依赖流向与反渗透契约

```mermaid
flowchart LR
    L3["Layer 3\nUI & Packaging"] --> L2A["Layer 2\ndomains/dailies"]
    L3 --> L2B["Layer 2\ndomains/minigames/*"]
    L3 --> L1["Layer 1\ngame/"]
    L2A --> L1
    L2B --> L1
    L2A --> L0["Layer 0\nplatform/"]
    L2B --> L0
    L1 --> L0
```

1. **严格单向向下依赖**：高层可调用低层能力（`Layer 3 -> Layer 2 -> Layer 1 -> Layer 0`），低层禁止引用、感知或特化任何高层域模块。
2. **兄弟域零耦合**：`domains/dailies/`、`domains/minigames/scarlet-gambit/` 与未来 `domains/minigames/coffeehouse/`、`domains/combat/` 之间不得互相导入代码、共用私有状态或交叉跳转节点。跨模块流转统一通过 Layer 1 标准复位锚点（`/menu/root` 或 `/world/idle`）中转。
3. **命名空间硬隔离**：MaaFramework 将多个 `pipeline/*.json` 合并加载进同一 `Resource`，所有节点名与自定义识别/动作名必须携带层级或域前缀：
   - Layer 1 全局外壳与导航：`SP_Common_*`（含 `/boot/*`、`/world/*`、`/menu/root` 与全局 `[JumpBack]`）
   - Layer 2 日常例程：`SP_Daily_*`（现有导入节点兼容 `SP_Claim*` / `SP_Mail_*` 等 `SP_*` 前缀）
   - Layer 2 红藤秘弈小游戏：`SG_*`
   - Layer 2 咖啡工坊（规划）：`SP_Coffee_*`
   - Layer 2 战斗与大世界（规划）：`SP_Combat_*`、`SP_World_*`
4. **零体力默认契约**：凡涉及体力（`Free Time` / `空闲行程`）或付费货币的动作，在 Layer 3（`assets/interface.json` 选项默认关闭）与 Layer 2（执行分支默认关闭）双层设防。
5. **文档反渗透规则**：
   - `docs/platform/` 只记录跨全平台通用的 MaaFramework 6.0、Win32/Unreal、OCR、Schema/CI、AgentServer、HSM 工程方法与通用性能/容错模式，**严禁出现任何单一玩法的专属界面、道具、规则或基准数据**。
   - 任何玩法的专属配方、避坑点与基准画像，必须留在其自身域目录 `docs/domains/<category>/<domain>/` 内。

---

## 4. 文档目录拓扑

```text
docs/
├── INDEX.md                              # 全仓库统一文档入口（按架构层与任务索引）
├── architecture/                         # 顶层架构、生态定位与工具链规格
│   ├── TOPOLOGY.md                       # 本文件：四层架构、HSM 目录树标准与代码演进蓝图
│   ├── ecosystem.md                      # 《白银之城》自动化生态与 MaaFW 6.x PI v2 路线
│   ├── tooling.md                        # Schema / check.py / MaaDebugger / MaaSupport 工具链
│   └── upstream-assets.md                # MIT 开源许可合规矩阵与上游资产盘点
├── platform/                             # Layer 0：纯平台工程文档（零单玩法渗透）
│   ├── PLAYBOOK.md                       # 新增任意域模块的端到端工程流程（含 HSM 建模规范）
│   ├── COOKBOOK.md                       # 平台级实战配方（双语叠加 / AgentServer / Pipeline v2 / 离线调试）
│   ├── GOTCHAS.md                        # Windows / UnrealWindow / MaaFW 6.0 / OCR 平台级坑点
│   └── performance.md                    # 平台 OCR 后端基准、瓶颈分类与通用容错框架
├── game/                                 # Layer 1：《白银之城》游戏外壳与全局导航
│   ├── navigation-topology.md            # 全游戏目录树式 HSM、复位锚点、后置跃迁表与 720p 坐标
│   └── 3c-and-camera.md                  # SettingsGuard、小地图视锥闭环标定与 Controls3C 简化战斗原语
├── domains/                              # Layer 2：按玩法范式隔离的域模块文档
│   ├── dailies/                          # 声明式 JSON 优先日常模块
│   │   ├── README.md                     # 日常流清单、SP_* Pipeline 实机审计矩阵与待办
│   │   └── stamina-and-freetime.md       # 24 座历练精力副本、咖啡工坊与城市活动实机目录
│   ├── combat/                           # 有界竞技场 3D 战斗与历练精力域
│   │   └── README.md                     # SettingsGuard + Controls3C 集成、24 副本目录与希尔伯特旅馆挂钩
│   ├── minigames/                        # 有状态算法小游戏模块
│   │   ├── scarlet-gambit/               # 红藤秘弈（独立完备子集）
│   │   │   ├── rules.md                  # 规则、计分、难度、角色、18 状态机与 720p ROI
│   │   │   ├── usage.md                  # CLI 子命令、参数与 GUI 选项/预设
│   │   │   ├── cookbook.md               # 商店词条零代码增补、analyze 排查与目录扩展配方
│   │   │   ├── gotchas.md                # 红藤秘弈专属 UI 动画、重叠手牌与 6 槽容器坑点
│   │   │   └── performance.md            # 红藤秘弈求解器与 58 帧离线基准及专属护栏矩阵
│   │   └── coffeehouse/                  # 咖啡工坊（零 OCR 高速配料匹配）
│   │       └── rules.md                  # 规则、720p 实机校准布局与 <5ms OpenCV 匹配流水线
│   └── world/                            # (规划) 大世界探索与跑图采集域
└── captures/                             # 离线回放测试 1280×720 参考截图基线（路径保持稳定）
    ├── *.png                             # 红藤秘弈 en_us 基线截图
    ├── zh_cn/*.png                       # 红藤秘弈 zh_cn 基线截图
    ├── world/*.png                       # 全游戏大世界与日常界面实机探索截图
    ├── coffeehouse/*.png                 # 咖啡工坊大厅、实机局内与结算校准截图
    └── stamina/*.png                     # 历练 24 副本、设置 9 页签与小地图镜头标定截图
```

---

## 5. 代码与资源的分层映射及演进路径

仓库已完成按四层架构向 `src/maasp/` 的正式分包重构（零遗留兼容垫片，并通过 `tests/` AST 层级边界测试锁定严格单向向下依赖），同步落地了 `gh` 风格分层 CLI（`maasp daily`、`maasp game`、`maasp task/probe/capture/bench/agent`）与 5 项零体力简中日常实机验收闭环。

### 当前仓库映射与后续演进目标

| 架构层 | 当前已落地路径 | 后续演进目标 | 对应文档层 |
| :--- | :--- | :--- | :--- |
| **Layer 0 平台运行时** | `src/maasp/platform/{config,controller,runtime,telemetry}.py`、`schemas/maa_pipeline_v2.schema.json`、`schemas/ui_layout.schema.json`、`scripts/check.py`、`assets/resource/base/model/ocr/` | 按需拆分 `schemas/platform/*.schema.json`、补充 `Win32-ChildSession` 与移动端适配 | [docs/platform/](../platform/PLAYBOOK.md) |
| **Layer 1 游戏外壳与 3C 导航** | `src/maasp/game/{navigation,actions,settings_guard,camera,controls_3c}.py`、`assets/resource/zh_cn/pipeline/common.json`（含启动、月卡中断、主页复位、红藤/咖啡工坊往返与关游） | 补齐 `assets/resource/{base,en_us}/pipeline/common.json` | [navigation-topology.md](../game/navigation-topology.md) / [3c-and-camera.md](../game/3c-and-camera.md) |
| **Layer 2 日常域** | `src/maasp/domains/dailies/{registry,profile}.py`、`schemas/daily_profile.schema.json`、`assets/resource/zh_cn/pipeline/{mail,events,estate,todo,pass}.json` | 补齐 `en_us` 叠加层日常 Pipeline 与地产协助完成态回归 | [docs/domains/dailies/README.md](../domains/dailies/README.md) |
| **Layer 2 战斗域（历练精力）** | `src/maasp/domains/combat/{models,catalog,arena,actions}.py`、`schemas/stamina_stages.schema.json`、`resource/data/stamina_stages.json`、`assets/resource/zh_cn/pipeline/stamina.json` | 接入实机战斗结算校准与 `希尔伯特旅馆` / `假想实验` 波次挂钩 | [docs/domains/combat/README.md](../domains/combat/README.md) |
| **Layer 2 小游戏域（红藤秘弈 & 咖啡工坊）** | `src/maasp/domains/minigames/scarlet_gambit/`（`resource/{data,image,pipeline}/`）与 `src/maasp/domains/minigames/coffeehouse/`（`assets/resource/zh_cn/pipeline/coffeehouse.json`） | 将 `resource/` 统一合入 `assets/resource/{base,zh_cn,en_us}/` 并扩展其余休闲小游戏 | [scarlet-gambit/](../domains/minigames/scarlet-gambit/rules.md) / [coffeehouse/](../domains/minigames/coffeehouse/rules.md) |
| **Layer 3 界面与分发** | `assets/interface.json`、`agent/main.py`、`src/maasp/composition.py`、`src/maasp/cli/{main,common,daily,game,dev}.py` | 按需拆出 `assets/tasks/*.json` 片段与 `assets/locales/interface/{zh_cn,en_us}.json` 国际化文案表 | [docs/architecture/ecosystem.md](ecosystem.md) |

### 演进阶段路线

1. **已完成（四层 `src/maasp/` 分包、`maasp` CLI 与零体力日常实机验收）**：完成 `src/maasp/{platform,game,domains,cli}` 与 `composition.py`（双端共享 `register_components` 注册）重组，5 项零体力简中日常、可重排 `DailyProfile` 与红藤秘弈 HSM 挂载/卸载均已实机通过并锁定离线回归。
2. **已完成（Layer 1 3C/镜头校准、`咖啡工坊` 实机闭环与 `domains/combat/` 历练精力域）**：落地 `SettingsGuard`、小地图闭环标定与 `Controls3C`；完成 `咖啡工坊` 零 OCR 高速配料匹配实机闭环（0 空闲行程）；完成 24 座外置 `历练` 目录、`BoundedArenaController`、`SP_StaminaCombatRun` 与 `interface.json`/CLI 双层零体力护栏接线。
3. **下一阶段（资源叠层合拢、`en_us` 叠加层与周期战斗扩展）**：将 `resource/` 统一合入 `assets/resource/{base,zh_cn,en_us}/`，补齐 `en_us` 国际服日常叠加层，并基于 `ArenaExtensionHook` 接入 `希尔伯特旅馆` 与 `假想实验`；当任务数继续增长时按 `assets/tasks/*.json` 拆出 `import[]` 片段与 `assets/locales/interface/{zh_cn,en_us}.json`。
