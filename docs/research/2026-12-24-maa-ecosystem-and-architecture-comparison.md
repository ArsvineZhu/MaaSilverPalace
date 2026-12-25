# MAA / MaaEnd 生态对比与 MaaSilverPalace 架构边界指南

**基准日期**：2026-12-24  
**关联基线**：[3C 与 3D 空间导航深度研究资料包](2026-12-23-3c-and-3d-navigation-research-dossier.md)、[虚拟手柄可行性研究报告（非战斗 3D 研究）](2026-12-24-gamepad-control-feasibility.md)

---

## 一、核心结论摘要

面向《白银之城》（UE5 第三人称 3D 动作与箱庭/大世界游戏）的纯黑盒视觉自动化，生态级工程经验与本仓实机诊断共同指向一条第一性边界原则：

> **Pipeline 管流程，原生算法核管难点；2D UI 全透明暴露，3D/实时/算法收敛为高内聚内核。**

在 Go 业务域中塞入长篇 2D 界面轮询与菜单点击状态机，会导致：
1. **可观测性塌缩**：多页菜单跳转在 `maafw.log`、MSE 与 MaaDebugger 节点图中退化为单个黑盒 `Custom` 节点，难以定位卡死或识别框偏移；
2. **硬延时与竞态频发**：手写 `Sleep` 替代 Pipeline `next` 轮询与 `wait_freezes`，极易诱发动画淡入误判或加载超时竞态；
3. **热重载失效**：调整按钮坐标、OCR 关键词或翻页跳转必须重编 Go 二进制，无法利用 MaaFramework Pipeline JSON 热重载能力。

---

## 二、MAA 开源生态工程模式横向对比

| 生态项目 / 基础设施 | 核心工程范式 | 对 MaaSilverPalace 的可复用落地模式 |
| :--- | :--- | :--- |
| **`MaaEnd/MaaEnd`**（终末地） | **「Pipeline 管流程，Go 管难点」**；双层 `SceneManager`（`Scene.json` 公共场景入口 + 私有恢复子树 + `[JumpBack]`/`[Anchor]`）；`focus` 克制（仅在用户可感知里程碑挂通知）；`interface.json` 选项 + `pipeline_override` 控制体力/商店策略；3D 侧采用极坐标方向预测 + 多尺度 NCC / Canny-Chamfer（`< 4.5 px`）+ 在途转向扣除与 `150°/120°` 迟滞转向 | ① 在 `navigation/scene/scene.json` 建立 `SP_Scene_*` 公共门面与 `__ScenePrivate*` 私有恢复/翻页子树；② 将 `newspaper`/`milestones`/`gifting`/`tradeport` 与 `bounties`/`hilbert`/`scarletgambit` 的 2D UI 全面迁回纯 Pipeline；③ `c3`/`ariadne` 落地在途转向扣除、直走安全门控与 Chamfer 里程计 |
| **`MaaFramework 6.0` + `maa-framework-go/v4`** | 结构化 v2 `recognition`/`action`、`And`/`Or`（`sub_name` 与节点复用）、`[JumpBack]`、`[Anchor]`、`pre/post_wait_freezes`；C++ 原生内置 `onnxruntime` DirectML `NeuralNetworkDetect`/`Classify`（含图像哈希缓存）与 OpenCV `FeatureMatch`；`purego` FFI 严格回调期借用 `*maa.Context` | ① 用 `And`/`Or` 组合识别替代多层 `DirectHit + DoNothing` 空壳；② 仅在回调内消费借用句柄，`GetController()`/`GetResource()` 收口于 `internal/platform/session.go`；③ `ipcMu` 严守单协程 IPC 序列化，按需调用原生 `FeatureMatch`/`NeuralNetworkDetect`，零 Go CGO ML 运行时 |
| **`MSE` / `MaaDebugger` / `MaaLogAnalyzer`** | 每个 Pipeline 节点对应透明的跳转有向图、OCR/模板命中框、`debug/vision/` 叠加图与节点耗时时间线；单体 `CustomAction` 会阻断图级可视化剖析 | 本机未安装 MSE/MaaDebugger 时，以 **Schema 强制 `"doc"` 描述 + `maafw.log` 节点轨迹 + `debug/vision/` 识别框 + `diag.jsonl`（`diag.Emit` + `PerfSpan` `layer="perf"`）** 形成等价闭环可观测性 |
| **`Maa_bbb`（崩坏3乐土）& `M9A`** | 局内无小地图场景采用「锚点设施 + 检测框几何」分段对齐，大循环套小循环状态机配合异常回退重定位防死锁 | `hilbert` 保持 `SP_Hilbert_RoomNav`（双分块切图 OCR + 钩索锚点 + 前景自遮罩暗核门洞检测 + 过肩偏心对齐）与 `SP_Hilbert_SelectCard`，外围待办/选层/结算/退出确认全部透明化到 `hilbert_flow.json` |
| **输入边界与 `Open3C` 实证** | 实机取证四模态小地图（统一圆心 `(127,95)` @ 720p）、Shifted-Hinge 单目深度与 `M_fg` 自遮罩、SVD 6 维满秩信念滤波；2D 界面采用 Win32 后台键鼠，3D 实时战斗采用前台键鼠（`ViGEmBus` 虚拟手柄仅作非战斗 3D 移动研究参考） | **2D/3D 严格输入边界**：2D UI 全部由 Pipeline + Win32 后台键鼠驱动；3D 战斗与寻路由 Go Agent + 前台键鼠（非阻塞扫描码）驱动，退出 3D 租约切回 2D 时统一确保焦点与输入状态 cleanly 复位 |

---

## 三、当前架构边界与模块职责清单

### 3.1 总体分层与控制流归属

```
L5 cmd/* + tools/*                (CLI 入口、ifgen/configgen/archgate 工具)
L4 internal/catalog, host, cli    (组件注册、Runtime 生命周期、命令行分发)
L3 internal/domain/*              (仅保留高内聚 3C/战斗/微循环核心与极薄识别原语)
L2 internal/ariadne               (2D/3D 状态图路由、SettingsGuard、大地图传送)
L1 internal/vision, c3            (四模态小地图、QTE/雷达、8弦/迟滞伺服、门洞几何)
L0 internal/contract, config, platform (配置、Session、InputBus、Diag/PerfSpan、红线守卫)
---------------------------------------------------------------------------------------
assets/resource/**/pipeline/**    (全部 2D UI 跳转、菜单、弹窗、加载等待、领奖结算与配置分发)
```

### 3.2 各业务域职责边界

| 业务域 | Pipeline 层职责 (`assets/resource/base/pipeline/`) | Go / 原生算法核职责 (`internal/domain/`) |
| :--- | :--- | :--- |
| **公共场景导航** | `navigation/scene/scene.json`：`SP_Scene_*` 公共门面 + `__ScenePrivate*` 内部恢复/翻页子树（`[JumpBack]` + `[Anchor]`） | 统一由 Pipeline 承担基础路由，复杂跨区仅在需要时经 `SP_AriadneGoto` 辅助 |
| **每日发报 (`newspaper`)** | **100% 纯 Pipeline**（`newspaper_flow.json`）：`[JumpBack]` 进第 2 页、等待状态、`4× Swipe` 与 `交付印版`/`完成工作` 全暴露于节点图 | 无 Go 状态机 |
| **里程碑巡检 (`milestones`)** | **100% 纯 Pipeline**（`milestones_flow.json`）：`ColorMatch` 宝箱高亮 + `OCR` 精确 `^(一键)?领取$` + `ClickKey 69` 巡检 5 柱 | 无 Go 状态机 |
| **同谋赠礼 (`gifting`)** | `gifting_flow.json` 承载全部 2D 选人/传送/赠礼弹窗/退栈 | 极薄 `CustomRecognition`（`SP_Gifting_InspectSlot`、`SP_Gifting_MatchChar`），选定角色后锁定 `targetCommitted` |
| **银河商港 (`tradeport`)** | `tradeport_flow.json` 承载切页、物品点击、弹窗与付费词红线节点 | 极薄 `CustomRecognition`（`SP_TradePort_CheckBudget` 校验白名单、库存 `rem > 0` 与银币保底） |
| **悬赏缉录 (`bounties`)** | `bounty_flow.json` 承载公契记录、告示板、详情、快速移动、对话与结算 | 高内聚 3D 原子动作：`SP_Bounty_WalkToBoard`、`SP_Bounty_WorldHomingAndEngage`、`SP_Bounty_ClueObserve` |
| **希尔伯特旅馆 (`hilbert`)** | `hilbert_flow.json` 承载待办切页、登记入住、行程补充护栏、重塑、事件对话、暂停与结算 | 高内聚 3D 与策略核：`SP_Hilbert_RoomNav`、`SP_Hilbert_SelectCard`、`SP_Hilbert_CombatKernel` |
| **红藤秘弈 (`scarletgambit`)** | `runner.json`/`states_core.json`/`states_aux.json` 承载加载、结算、弹窗与常规确认 | 读牌/读店 `CustomRecognition` 与牌局/商店求解动作 |
| **实时战斗与咖啡 (`combat` / `coffeehouse`)** | 大厅选关、补体红线与弹窗由 `arena_entry.json`/`runner.json`/`stage_select.json` 承担 | `SP_Arena_CombatKernel`、`SP_Arena_RewardHoming`、`SP_Coffee_MatchLoop`（`< 3ms` 自模板 + 高频 QTE） |

---

## 四、实机与诊断规范落地检查表

1. **纯识别/分发节点零空等**：所有 `DirectHit` / `DoNothing` 路由与条件判断节点显式设置 `"rate_limit": 0, "pre_delay": 0, "post_delay": 0`。
2. **禁止在 `DoNothing` 上挂 `post_wait_freezes`**：`pre_wait_freezes` 必须显式指定 `target`。
3. **Node `"doc"` 与 `focus` 分工**：全量节点用 `"doc"` 注明状态前置条件与跳转意图（严格满足 `schemas/maa_pipeline_v2.schema.json` `additionalProperties: false`）；`focus` 仅保留于任务起止、关键界面到达、失败中止等用户可感知里程碑。
4. **单向依赖与借用句柄安全**：`tools/archgate` 持续强制 `AG-01`（L0–L5 DAG）、`AG-03`（单次 `GetController`/`GetResource`）与 `AG-04`（核心层零裸 `go func()`）。
