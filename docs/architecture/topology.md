# MaaSilverPalace 分层架构与目录树状态机拓扑

本文定义 **MaaSilverPalace (MaaSP)** 的五层单向 DAG、目录树式分层状态机（HSM）建模标准与文档目录拓扑。全仓遵循 `L0 contract/config/platform <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli <- L5 cmd/* + tools/*` 单向依赖（详见 [principles.md](principles.md)）。

---

## 1. 五层单向 DAG 与职责边界

```mermaid
flowchart TB
    subgraph L45["L4–L5 入口、宿主与工具链"]
        UI_GUI["通用 MaaFW GUI 宿主\n(MXU / MFAAvalonia / MaaPiCli)"]
        UI_PI["assets/interface.json & assets/tasks/"]
        UI_CLI["maasp CLI & Launcher\n(cmd/maasp, cmd/launcher, internal/{catalog,host,cli})"]
        UI_RES["Pipeline & 资产\nassets/resource/{base,zh_cn,en_us,resource_adb}"]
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
        V_CORE["Vision Engine\n积分图 NCC / HSV / 连通域 / 光流 / CloneROI"]
        C3_CORE["3C & PreemptiveExecutor\nResolveLayout / ExitGuard / FindNavigator"]
    end

    subgraph L0["L0 契约、配置、平台会话与原生核 (internal/{contract,config,platform})"]
        P_SESS["Session / InputBus / LocalStateStore\n单次借用句柄、ipcMu 串行、ReleaseOwned"]
        P_NAT["native/sp_native\nSilverCue (WASAPI+视觉) / LocateMinimapLCN"]
    end

    L45 --> L3
    L45 --> L2
    L3 --> L2
    L3 --> L1
    L3 --> L0
    L2 --> L1
    L2 --> L0
    L1 --> L0
    P_SESS --> P_NAT
```

---

## 2. 目录树式分层状态机（HSM）建模标准

全游戏操作状态机按文件系统目录树组织，避免平铺成无边界扁平状态机：

```mermaid
flowchart TB
    ROOT["/ (SilverPalace Root)"]

    ROOT --> BOOT["/boot"]
    BOOT --> B_LAUNCH["/boot/launcher"]
    BOOT --> B_LOGIN["/boot/login"]
    BOOT --> B_MC["/boot/monthly_card\n[JumpBack]__ScenePrivateClaimMonthlyCard"]

    ROOT --> WORLD["/world"]
    WORLD --> W_IDLE["/world/idle\n[标准复位锚点: Interface_Scene_MainWorld / Scene_MainWorld]"]
    WORLD --> W_CAM["/world/camera_calibrated\n[3D 移动前镜头基准态]"]
    WORLD --> W_MOVE["/world/moving\n[WASD / 冲刺 / 交互]"]

    ROOT --> MENU["/menu"]
    MENU --> M_ROOT["/menu/root\n[标准复位锚点: Interface_Scene_EscMenuPage1/2]"]
    MENU --> M_MAIL["/menu/mail"]
    MENU --> M_EVENTS["/menu/events"]
    MENU --> M_ESTATE["/menu/estate"]
    MENU --> M_TODO["/menu/todo (Interface_Scene_Todo)"]
    MENU --> M_PASS["/menu/pass"]
    MENU --> M_STAMINA["/menu/stamina"]

    ROOT --> MINI["/minigames"]
    MINI --> MG_SG["/minigames/scarlet-gambit/*\n[挂载子树 · 锚点 /lobby]"]
    MINI --> MG_CF["/minigames/coffeehouse/*\n[挂载子树]"]
```

### 2.1 标准复位锚点（`origin/dev @ cfafc4d`）

| 锚点路径           | 对应公共节点                                                                                         | 适用场景                                                         |
| :----------------- | :--------------------------------------------------------------------------------------------------- | :--------------------------------------------------------------- |
| **`/world/idle`**  | `Interface_Scene_MainWorld`、`Scene_MainWorld`、`Scene_EnsureMainWorld`                              | 全局根锚点；所有跨模块编排、任务起止与最高级兜底复位的统一归宿   |
| **`/menu/root`**   | `Interface_Scene_EscMenuPage1`、`Interface_Scene_EscMenuPage2`、`Scene_MenuPage1`、`Scene_MenuPage2` | 菜单枢纽锚点；连续执行多个菜单日常时直接在此中转                 |
| **`/menu/todo`**   | `Interface_Scene_Todo`、`Scene_TodoMenu`                                                             | 漫游待办与相关日常中转锚点                                       |
| **通用中断与守卫** | `Interface_InScene_Interrupts`、`Scene_RedlineGuard`、`Action_ReturnFalse`、`__ScenePrivate*`        | 场景内弹窗/加载等待、语义付费/抽卡红线、诚实失败汇聚与私有恢复边 |

### 2.2 预期后置状态跃迁契约

每条边遵循三元组契约，禁止无确认盲点：

```text
(from_state, action) -> expected_states[] | [JumpBack] interrupts[] | fallback_anchor (或 Action_ReturnFalse)
```

实机验证过的完整 `sp://...` 拓扑路径与 `1280×720` 锚点见 [domains/navigation-topology.md](../domains/navigation-topology.md) 与 [domains/topology/README.md](../domains/topology/README.md)。

---

## 3. 反渗透与命名空间规则

1. **严格单向向下依赖**：`L5 -> L4 -> L3 -> L2 -> L1 -> L0`；兄弟域零交叉导入。
2. **文档反渗透**：通用框架、FFI、Win32 与性能经验放 [docs/development/playbook.md](../development/playbook.md)；具体玩法规则留在各自 `docs/domains/` 子目录。
3. **语义红线与默认零消耗**：付费/抽卡由 `Scene_RedlineGuard` 语义拦截；消耗类任务与补充开关默认关闭。

---

## 4. 文档目录拓扑

```text
docs/
├── README.md                             # 人类文档总入口（Diátaxis 角色导航）
├── QUICKSTART.txt                        # 玩家便携版快速上手
├── templates/                            # Release / Beta / Changelog 正文模板
├── development/                          # 开发手册与工程配方
│   ├── coding-standards.md               # Pipeline JSONC、PIv2、Go/C++20 编码规范
│   ├── tooling.md                        # 环境搭建、MSE、verify_repo 三档校验与打包
│   ├── cli-and-agent.md                  # maasp CLI、启动器与无头调试指南
│   └── playbook.md                       # FFI/OS 陷阱、性能画像与新增业务域配方
├── architecture/                         # 架构规范与设计说明
│   ├── principles.md                     # 5 层 DAG、archgate、Schema 契约与符号速查表
│   ├── design-decisions.md               # 核心架构与工程决策解析（Why）
│   ├── topology.md                       # 本文件：分层架构与 HSM 目录树拓扑
│   └── upstream-assets.md                # 上游 MIT 开源对照与 OCR 模型选型
└── domains/                              # 3C、全局导航拓扑与 6 大业务域参考
    ├── 3c-and-camera.md
    ├── navigation-topology.md
    ├── topology/
    ├── dailies/
    ├── combat/
    ├── bounties/
    ├── hilbert/
    └── minigames/
```
