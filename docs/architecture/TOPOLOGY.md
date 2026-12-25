# MaaSilverPalace 分层架构与文档拓扑

本文定义 **MaaSilverPalace (MaaSP)** 面向《白银之城》（`SilverPalace`）的五层单向 DAG 架构、目录树式分层状态机（HSM）建模标准、模块依赖规则与文档目录拓扑。

核心原则：**按职责严格分层、按玩法域彻底隔离、以目录树方式挂载子状态机、禁止跨层渗透**。全仓遵循 `L0 contract/config/platform <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli <- L5 cmd/* + tools/*` 单向依赖（门禁见 [AGENTS.md](../../AGENTS.md) 与 [ARCHITECTURE_MAP.md](../../ARCHITECTURE_MAP.md)）。

---

## 1. 五层单向 DAG 与职责边界

```mermaid
flowchart TB
    subgraph L45["L4–L5 入口、目录编译与工具链"]
        UI_GUI["通用 MaaFW GUI 宿主\n(MXU / MFAAvalonia / MaaPiCli)"]
        UI_PI["assets/interface.json & assets/locales/"]
        UI_CLI["maasp CLI & Launcher\n(cmd/maasp, cmd/launcher, internal/{catalog,host,cli})"]
        UI_RES["Pipeline & 资产\nassets/resource/{base,zh_cn,en_us}"]
    end

    subgraph L3["L3 隔离业务域 (internal/domain/*)"]
        D_DAILY["dailies / gifting / tradeport\nPipeline 主导 + 极薄识别原语"]
        D_MINI["scarletgambit / coffeehouse\n求解器与高速视觉算法核"]
        D_COMBAT["combat / bounties / hilbert\n有界竞技场 3D 战斗与室内导航"]
    end

    subgraph L2["L2 全局路由与设置保护 (internal/ariadne)"]
        A_NAV["Ariadne Router / WorldMap\n2D/3D 状态图路由与大地图传送"]
        A_GUARD["SettingsGuard\n设置快照、接管与退出还原"]
    end

    subgraph L1["L1 视觉与 3C 运动内核 (internal/vision, internal/c3)"]
        V_CORE["Vision Engine\n积分图 NCC / HSV / 连通域 / 光流 / 多时装头像"]
        C3_CORE["3C & CombatKernel\n小地图视锥伺服 / QTE / 雷达 / 前台键鼠输入"]
    end

    subgraph L0["L0 契约、配置与平台会话 (internal/{contract,config,platform})"]
        P_SESS["Session / InputBus\n单次借用句柄、ipcMu 串行、红线禁点拦截"]
        P_ENV["Paths / DiagStream / Launcher\nPI_USER_DATA_DIR 读写分离与结构化遥测"]
    end

    L45 --> L3
    L45 --> L2
    L3 --> L2
    L3 --> L1
    L3 --> L0
    L2 --> L1
    L2 --> L0
    L1 --> L0
```

### 各层职责边界

| 层级 | 包 / 目录 | 核心职责 | 禁止包含的内容 |
| :--- | :--- | :--- | :--- |
| **L0 契约与平台** | `internal/{contract,config,platform}` | 错误码与 720p 几何契约、`config/registry.toml` 生成配置、Win32/跨平台截屏与 `InputBus`、`Session` 单次句柄与 `ipcMu`、预检与 `DiagStream` 遥测、零消耗安全红线 | 任何特定游戏页面坐标、日常步骤或单一玩法规则 |
| **L1 视觉与 3C** | `internal/{vision,c3}` | 积分图模板匹配、HSV 直方图、光流、双语 OCR 归一化；小地图罗盘与雷达、镜头伺服、3C 寻路与战斗内核 | 跨业务域编排或特定界面菜单跳转 |
| **L2 全局路由** | `internal/ariadne` | `sp://` 全局拓扑图（`/boot/*`、`/world/*`、`/menu/root`）、`SettingsGuard`、`M` 键世界大地图控制 | 单一日常领奖逻辑或小游戏求解器 |
| **L3 业务域** | `internal/domain/*` | 严格零横向导入的玩法内核：`bounties`、`coffeehouse`、`combat`、`dailies`、`gifting`、`hilbert`、`scarletgambit`、`tradeport` | 导入兄弟域代码或 L4/L5 包；复写纯 Pipeline 可表达的 2D 菜单点击 |
| **L4–L5 表面层与资产** | `internal/{catalog,host,cli}`、`cmd/*`、`tools/*`、`assets/` | `interface.json` 编译、双端组件注册、`maasp` CLI、`MaaSilverPalace` 启动器、Pipeline JSON 与多语系覆盖层 | 绕过 `Session` 直接操作控制器句柄 |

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

1. **严格单向向下依赖**：高层调用低层能力（`L5 -> L4 -> L3 -> L2 -> L1 -> L0`），低层禁止引用、感知或特化任何高层域模块。
2. **兄弟域零耦合**：L3 各业务域（`dailies`、`combat`、`bounties`、`hilbert`、`gifting`、`tradeport`、`coffeehouse`、`scarletgambit`）之间不得互相导入代码或共用私有状态。跨模块流转统一通过公共场景入口（`/menu/root` 或 `/world/idle`）中转。
3. **命名空间硬隔离**：MaaFramework 将多个 `pipeline/*.json` 合并加载进同一 `Resource`，所有节点名与自定义识别/动作名必须携带域前缀（归属由 `scripts/resgate.py` `RG-02` 校验）：
   - 生命周期与全局导航：`SP_Launch*`、`SP_StartGame*`、`SP_EnsureMainWorld`、`SP_Scene_*`、`SP_Ariadne*`
   - 日常例程：`SP_ClaimMail` / `SP_Mail_*`、`SP_ClaimEstate` / `SP_Estate_*`、`SP_ClaimTodo` / `SP_Todo_*`、`SP_ClaimPass` / `SP_Pass_*`、`SP_ClaimEvents` / `SP_Events_*`
   - 专项域：`SP_ClaimStamina` / `SP_Arena_*`、`SP_RunBounties` / `SP_Bounty_*`、`SP_RunHilbert` / `SP_Hilbert_*`、`SP_PublishNewspaper` / `SP_Newspaper_*`、`SP_GiftAccomplices` / `SP_Gifting_*`、`SP_ClaimMilestones` / `SP_Milestones_*`、`SP_TradePortBuy` / `SP_TradePort_*`
   - 小游戏：`SG_*`、`SP_Coffee_*`
4. **零体力默认契约**：凡涉及精力（`Stamina`）、空闲行程（`Free Time`）或货币/礼物的动作，在 `assets/interface.json`（`default_check: false` / `"none"`）与执行层双层设防。
5. **文档反渗透规则**：
   - `docs/playbook/` 只记录跨全平台通用的 MaaFramework 6.0、Win32/Unreal、OCR、Schema/CI、AgentServer 与通用性能/容错模式，**不掺杂单一玩法专属数值或规则**。
   - 任何玩法的专属配方、避坑点与基准画像，留在各自 `docs/domains/` 子目录内。

---

## 4. 文档目录拓扑

```text
docs/
├── INDEX.md                              # 全仓库统一文档入口（按架构层与任务索引）
├── coding-standards.md                   # Pipeline 编写规范与 Agent 句柄生命周期规范
├── cli-and-agent.md                      # maasp CLI、AgentServer 与发布打包指南
├── architecture/                         # 顶层架构、生态定位与工具链规格
│   ├── TOPOLOGY.md                       # 本文件：五层单向 DAG、HSM 目录树标准与文档拓扑
│   ├── principles.md                     # 五层架构不变量、特权收口与门禁规范
│   ├── ecosystem.md                      # 《白银之城》自动化生态与 MaaFW 6.x PI v2 对标
│   ├── tooling.md                        # Schema / verify_repo.py / resgate / archgate 工具链
│   └── upstream-assets.md                # MIT 开源许可对照与 OCR 模型选型参考
├── playbook/                             # L0 通用工程实战手册与性能容错沉淀
│   ├── PLAYBOOK.md                       # 核心必读手册（FFI 生命周期、IPC、Win32/UE5 陷阱）
│   ├── cookbook.md                       # 新增域、语系覆盖层与 C++ 引擎集成测试配方
│   └── performance.md                    # OCR 后端基准、零拷贝帧复用与 DiagStream 遥测
├── game/                                 # 《白银之城》游戏外壳与全局导航
│   ├── navigation-topology.md            # 全游戏目录树式 HSM、复位锚点、后置跃迁表与 720p 坐标
│   └── 3c-and-camera.md                  # SettingsGuard、小地图视锥闭环标定与 3C 简化战斗原语
├── domains/                              # L3 按玩法域隔离的模块文档
│   ├── dailies/                          # 声明式日常、双体力体系与活动目录
│   ├── combat/                           # 有界竞技场 3D 战斗与历练精力域
│   ├── bounties/                         # 悬赏缉录域
│   ├── hilbert/                          # 希尔伯特旅馆域
│   └── minigames/                        # 小游戏域（scarlet-gambit/、coffeehouse/）
├── research/                             # 3C/3D 空间导航与输入可行性研究档案
└── captures/                             # 离线回归与实机参考 1280×720 截图基线
```

---

## 5. 代码与资源的分层映射

| 架构层 | 仓库路径 | 对应文档层 |
| :--- | :--- | :--- |
| **L0 契约、配置与平台** | `internal/{contract,config,platform}/`、`scripts/verify_repo.py`、`assets/resource/base/model/ocr/` | [docs/playbook/](../playbook/PLAYBOOK.md) |
| **L1 视觉与 3C 原语** | `internal/{vision,c3}/`（雷达、QTE、寻路与 `CombatKernel`） | [3c-and-camera.md](../game/3c-and-camera.md) |
| **L2 路由与导航** | `internal/ariadne/`（`Router`、`StateURI`、`SettingsGuard`、`WorldMap`） | [navigation-topology.md](../game/navigation-topology.md) |
| **L3 隔离领域插件** | `internal/domain/{bounties,coffeehouse,combat,dailies,gifting,hilbert,scarletgambit,tradeport}/`、`data/*/` | [docs/domains/](../domains/dailies/README.md) |
| **L4–L5 表面层与分发** | `internal/{catalog,host,cli}/`、`cmd/{maasp,launcher}/`、`tools/{archgate,configgen,ifgen}/`、`assets/interface.json`、`assets/locales/` | [docs/cli-and-agent.md](../cli-and-agent.md) |
