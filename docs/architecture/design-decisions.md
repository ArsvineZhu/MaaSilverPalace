# MaaSilverPalace 架构与工程决策解析（Why）

本文记录 **MaaSilverPalace (MaaSP)** 当前核心架构背后的工程权衡与实机依据，说明关键设计「为什么这样做」。

---

## 1. 纯手写 JSONC PIv2 + `@nekosu/maa-tools`（无自研代码生成）

- **现状选择**：`assets/interface.json` 与纯 ASCII `assets/tasks/**/*.json` 直接作为人工维护的唯一声明式真源，配合官方 JSON Schema（`tools/validate_schema.py` + `tools/schema/`）、`npm run check`（`maa-tools check`）与 Prettier（`@nekosu/prettier-plugin-maafw-sort`）完成校验和排序。
- **权衡理由**：
  1. **降低协作门槛**：社区开发者与 MSE（VS Code Maa Support Extension）可直接编辑、跳转并校验原生 PIv2 JSONC，无需先学习项目私有的中间层 DSL 或代码生成命令；
  2. **消除双份真源漂移**：取消「先改中间配置再生成 `interface.json`」的间接层，避免构建产物与源码不一致；
  3. **复用官方生态**：原生支持 `cases[].option` 级联选项、`global_option` + `setting`、`type: "hotkey"` 等最新 PIv2 特性。

---

## 2. `SceneManager` 双层门面与 `Ariadne` 2D Dijkstra 路由

- **Pipeline 与 Go/C++ 的分工**：2D 界面跳转、弹窗处理、加载等待与结算流程完整暴露在 Pipeline JSONC 节点图中（`Interface/Scene.json`、`Interface/InScene.json`、`SceneManager/SceneCommon.json`），保持在 MSE / `MaaDebugger` 中可单步回放、可热重载。
- **双层门面**：公共入口（`Interface_Scene_*`、`Scene_MainWorld`、`Scene_EnsureMainWorld`、`Scene_AnyEnterWorld`）对外提供稳定语义；私有恢复节点（`__ScenePrivateClaimMonthlyCard`、`__ScenePrivateConfirmScarletGambitIntro`、`__ScenePrivateDismissPopup`、`__ScenePrivateWaitLoading`）收敛具体中断处理。
- **诚实失败语义**：`on_error` 严禁吞掉失败假报成功，致命兜底路径统一执行 `Action_ReturnFalse`（`StopTask` 保持失败状态）。
- **结合 `Ariadne` 2D 最短路**：在复杂多级跨场景切换（如 `ESC` 多页签、大地图快速传送与异常复位）中，由 `ariadne.Router` 基于加权 Dijkstra 规划 2D 优先路径（暴露 `Scene_NavigateToTarget`），兼具声明式可观测性与最短路自愈能力。

---

## 3. 前台 `InputBus` + 17 目标 `Keymap.json` -> `c3.ResolveLayout`

- **为何不做「伪后台 3D 控制」或虚拟手柄依赖**：
  1. 《白银之城》UE5 窗口在后台非聚焦状态下无法稳定响应 3D 相对视角旋转与高频战斗闪避；
  2. 虚拟手柄会立即切换游戏 HUD 布局并隐藏键鼠快捷键角标，破坏 2D 界面固定坐标体系，且给玩家增加额外的内核驱动安装成本。
- **当前方案**：
  - **诚实控制器声明**：仅纯 2D 任务挂载后台 `SendMessageWithWindowPos`（`Win32-Background`）；全部 6 个 3D 视角/移动任务仅声明前台控制器，通过 `platform.InputBus` 严格校验前台 HWND/PID 并通过 `ReleaseOwned()` 精确释放自身按下的键位。
  - **原生键位映射**：`assets/tasks/setting/Keymap.json` 使用 PI v2 原生 `"type": "hotkey"` 覆盖 `Interface/AutoFight.json` 中 17 个扁平 `ClickKey` 目标节点；Go 侧统一经 `c3.ResolveLayout(sess)` 解析运行期 VK 键位，零硬编码。

---

## 4. C++20 `sp_native` 实时核 + Go 协调层

将「高实时算力与系统音频」与「并发状态编排」清晰解耦：

- **C++20 `native/sp_native`（仅在 `internal/platform/native_bridge.go` 绑定）**：
  - **`SilverCue` 音画融合预警**：保持与 `SilverCueKit` 数学定义完全一致，通过 WASAPI Process Loopback 按 `5 ms`（240 样本）帧跳采样游戏进程音频并与 60 Hz 视觉光束融合（实测 `AV=62/62`），由引擎堆上状态与确定性线程 join 管理生命周期。
  - **`LocateMinimapLCN`**：基于 4 槽 LRU 底图 LCN 特征缓存与粗到精金字塔匹配，将小地图定位压至 `~5.9 ms`，满足 3D 闭环伺服节拍。
- **Go 协调层（`internal/c3`）**：
  - **`SingleConsumerArbiter`**：保证同一预警事件只有一个消费者，杜绝多处重复触发闪避/化解；
  - **`PreemptiveExecutor`**：按优先级抢占普攻连招并在取消/切换时精确释放已按下按键；
  - **`ExitGuard`**：活跃战斗 HUD 期间将退战 OCR 节流至 `5 s`，HUD 隐藏时立即检 `pause_exit_nodes`，准确区分周本生存、转阶段、结算横幅与领奖信标；
  - **`FindNavigator`**：以 `FIND + TRIGGER` 驱动常驻副本、周本与希尔伯特旅馆的 3D 接近与交互。

---

## 5. 单账号 `LocalStateStore` 与语义化 `Scene_RedlineGuard`

- **固定单账号 `LocalStateStore`（无日常跳过账本）**：
  - 持久化于 `<PI_USER_DATA_DIR>/state/local_state.json`（带原子写入与 PID/TTL 陈旧锁恢复），仅存储技术标定参数、经验证的游戏设置快照（退出还原时同步清理）、已确认的 4 人队伍与已解锁难度提示（仅作为初始搜索提示，不作为永久上限）。
  - 不做多账号切换、不做每日自动跳过账本、不做体力时间外推，避免本地状态与游戏真实状态漂移。
- **语义化 `Scene_RedlineGuard`（不设右上角像素封禁）**：
  - 唯一硬性安全红线是**不付费、不抽卡**。通过识别 `哲人石`、`哲石炼取`、`礼包中心`、`破幕1次/10次`、`¥/￥` 等支付/抽卡语义词进行拦截，不再使用粗暴的右上角像素区域封禁，使剧情「跳过」、主页与设置返回按钮均能自然工作。
  - 涉及体力、空闲行程、礼物或银币消耗的能力均采用**默认关闭（Opt-in）**策略，CLI 须显式传入 `--allow-*` 标志，否则返回退出码 `4`。
