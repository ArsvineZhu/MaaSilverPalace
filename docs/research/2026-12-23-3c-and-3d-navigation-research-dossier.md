# 《白银之城》3C 与 3D 空间导航深度研究资料包（MaaSilverPalace）

> **文档定位**：本文件是一份面向外部深度研究 Agent / 视觉算法 Agent / 架构设计 Agent 的**完整、自包含、刻意保留充分冗余细节**的技术交接资料包。接收本文件的 Agent 无需依赖任何历史对话，即可完整掌握《白银之城》（Silver Palace）的 3C 实机特性、MaaSilverPalace 现有代码实现与全部参数、硬性工程约束、实机踩坑根因、社区同类项目线索以及待攻克的核心研究议题。
>
> **基线版本**：`0.1.0-dev.261223.02`（`main` 分支提交 `c7e0a31`，日期 `2026-12-23`）

---

## 一、业界标准术语表与概念澄清（方便精准检索与跨领域沟通）

### 1.1 「环绕准心、随视角移动的镜头指示器」业界叫什么？

这不是静态 HUD UI，而是 3D 游戏中标准的**屏幕空间投影与离屏钳位方位指示器**，在游戏开发（UE / Unity）、3C 设计与游戏 UX 领域有以下对应标准术语：

| 英文标准术语 | 中文对应 | 准确含义与几何特征 |
| :--- | :--- | :--- |
| **Off-Screen Waypoint / Objective Indicator** | 离屏目标指示器 / 离屏路径点指示器 | 目标落出相机视锥（含位于角色背后）时，从 3D 投影坐标切换为固定在屏幕边缘或中心椭圆环上的箭头/图标 |
| **Elliptical / Radial Screen-Clamped Indicator** | 椭圆/圆形钳位方位指示器 | 在屏幕中心周围定义一个不可见椭圆或圆环（常见于第三人称动作/开放世界游戏），图标沿该椭圆轨道滑动以指示 3D 目标的相对方位 |
| **World-to-Screen (W2S) Projected Marker** | 世界到屏幕投影标点 | 目标在相机视锥内时直接投影到 3D 世界坐标的屏幕位置（常附带 `XXm` 距离文字），近距或背对时行为切换 |
| **Reticle-Orbiting / Center-Clamped Directional Indicator** | 准心环绕方位指示器 | 专门指轨道半径较小、围绕画面中心准心区域公转的离屏指示器（而非贴在显示器最外四边） |
| **Diegetic / Spatial Waypoint** | 空间内嵌/半叙事路径点 | 与 3D 场景融合但仍随相机投影移动的提示（如门上悬浮房型文字、`[F] 钩索` 锚点） |

#### 关键几何规律（为什么俯仰角 Pitch 会让背面指示器上下乱跑）

设相机视图矩阵为 $V$、透视投影矩阵为 $P$，目标世界坐标为 $p_w$，齐次裁剪坐标为 $p_c = P V p_w = (x_c, y_c, z_c, w_c)$：
- **目标在前方视锥内（$w_c > 0$ 且 $|x_c/w_c| \le 1, |y_c/w_c| \le 1$）**：图标画在 NDC 坐标 $(x_c/w_c, y_c/w_c)$；此时 $x_{ndc}$ 近似正比于水平偏航误差 $\Delta\text{yaw}$。
- **目标在相机背后（$w_c < 0$）**：直接除以 $w_c$ 会发生**左右上下同时反号**；游戏引擎的 Off-Screen Waypoint 算法通常对 $(x_c, y_c)$ 取反并归一化投影到屏幕中心椭圆轨道上。
- **Pitch 耦合效应（实机已复现）**：当目标位于角色**背后**时，若相机**俯仰角偏高（抬头看天）**，背后地面目标在相机坐标系中的 $y_{cam}$ 相对关系变化，反投影钳位后指示器会落在**屏幕上方边缘**；若相机**俯仰角偏低（低头看地）**，指示器会落在**屏幕下方边缘**。因此只看 2D 屏幕坐标 $(x, y)$ 而不区分「前方投影 vs 背后钳位」和「当前 Pitch 状态」，必然把背后目标误判成“正上方/正下方”，导致疯狂抬头低头或错误转向。

### 1.2 推荐外部检索关键词清单

- **视觉伺服与机器人控制**：`Image-Based Visual Servoing (IBVS)`, `Position-Based Visual Servoing (PBVS)`, `monocular visual odometry 3D game`, `optical flow collision detection / stuck detection`, `cylindrical panorama stitching indoor navigation`
- **3D 游戏自动化与检测**：`MaaFramework NeuralNetworkDetect ONNX YOLO`, `3D action game bot camera calibration`, `UE5 third-person over-the-shoulder offset doorway navigation`, `Honkai Impact 3rd Elysian Realm door detection YOLO`, `Genshin / Wuthering Waves / Endfield 3D minimap visual navigation`
- **输入与窗口隔离**：`Windows RawInput SendInput UE5 mouse acceleration`, `ViGEmBus virtual gamepad camera control`, `Win32 ChildSession background input`

---

## 二、项目硬性约束与可用基础设施（外部方案必须遵守）

外部研究 Agent 提出的方案最终要落地到 `MaaSilverPalace`，**以下约束为硬红线，违反即不可采纳**：

### 2.1 反作弊与合规红线
1. **严格纯黑盒视觉 + 标准输入**：仅允许屏幕截图分析与系统级/窗口级键鼠/手柄输入。**绝对禁止**读内存、DLL 注入、Hook 游戏进程、篡改客户端资源或解析网络协议。
2. **经济/付费安全红线**：`1280×720` 右上角 `280×65` 为 `Session` 级硬性禁点区；严禁触发任何充值、抽卡、消耗付费货币或确认「空闲行程补充」弹窗。

### 2.2 技术栈、分发与架构门禁
1. **跨平台原生运行时（默认 Go `CGO_ENABLED=0`，按需兼容 C++/ONNX）**：
   - 主程序与 Agent 默认以 Go 编译，经 `maa-framework-go/v4` (`purego` FFI) 调用 C++ `MaaFramework 6.0`，玩家分发包零 Python 依赖；按问题本质需要时可兼容 C++/ONNX 原生能力。
   - 玩家在线轻量包（`*-online.zip`）当前仅约 **6 MB**，离线完整包 Windows 版约 **83 MB**。若引入神经网络模型（如 YOLO ONNX），需评估模型体积（理想 `<= 15 MB`，如 YOLOv8n / YOLO11n INT8/FP16 ONNX）与按需镜像下载策略（支持国内 CDN / gh-proxy）。
2. **MaaFramework 6.0 已内置但本项目尚未启用的重磅原生能力**（全部已随 `maafw/` 动态库分发，**零额外 Python/CGO 依赖**）：
   - **`onnxruntime_maa.dll` (25 MB) + `DirectML.dll` (18.5 MB) + `dxcompiler.dll` + `dxil.dll` + `webgpu_dawn_maa.dll`**：MaaFramework 6.0 原生内置 **`NeuralNetworkDetect`**（支持标准 YOLOv8 / YOLO11 等 ONNX 目标检测，输出带类别与置信度的检测框列表）与 **`NeuralNetworkClassify`**，支持 Windows DirectML GPU 加速与 CPU 回退，可直接通过 Pipeline JSON 或 Go `ctx.RunRecognition` 调用！
   - **`opencv_world4_maa.dll` (9.2 MB)**：MaaFramework 原生 C++ 侧提供 `TemplateMatch`、`FeatureMatch`（SIFT/ORB/AKAZE/BRISK 特征点匹配与单应性矩阵！）、`ColorMatch`、`OCR`。
   - **`MaaGamepadControlUnit.dll` + `ViGEmClient.dll`**：MaaFramework 6.0 原生内置虚拟 Xbox/DualShock 手柄控制单元（需用户装 ViGEmBus 驱动，属可选进阶方向）。
   - **`Win32-ChildSession`**（PI v2.13 原生支持）：Windows 隔离后台桌面会话，避免前台抢鼠标。
3. **5 层严格单向 DAG 与静态门禁（`tools/archgate` + `scripts/resgate.py`）**：
   - 分层：`L0 (contract/config/platform)` <- `L1 (vision/c3)` <- `L2 (ariadne)` <- `L3 (domain/*)` <- `L4 (catalog/host/cli)` <- `L5 (cmd/* + tools/*)`。
   - **`AG-01`**：严格单向依赖且 L3 业务域间零横向导入（`hilbert` / `combat` / `bounties` 必须共享 L1 `c3`/`vision` 能力）。
   - **`AG-02` / `AG-03`**：系统调用（`syscall`/`unsafe`/`os/exec`/`golang.org/x/sys`）与 `GetController()`/`GetResource()`、`AgentServer*` 收口管理。
   - **`AG-04`**：`vision` / `c3` / `ariadne` / `domain/*` 严禁裸起 `go func()`（防止跨协程并发触发 MaaFramework IPC `Transceiver` 响应包错位死锁；所有截图/识别/输入必须经 `Session` 的 `ipcMu` 串行化）。
   - **`AG-06`**：所有非 CLI 遥测通过 `platform.DiagStream` 输出，配置/坐标外置到 `config/registry.toml` 或 `data/*.json`。

---

## 三、《白银之城》实机 3C 物理、相机与视觉信号全档案

以下所有数据均为在《白银之城》国服客户端（`official_cn v1.0.0.36`，Unreal Engine 5 `UnrealWindow`，基准归一化坐标系 **`1280×720`**）中实机采集验证的一手事实。

### 3.1 游戏引擎与输入通道实测矩阵

| 输入通道 | 2D 菜单/UI | 3D 镜头旋转 | 3D 移动/按键 | 抢占前台 | 实机结论 |
| :--- | :---: | :---: | :---: | :---: | :--- |
| `SendMessageWithCursorPos`（默认后台） | 稳定生效 | **完全无效**（小地图像素差 `1.06`，零旋转） | 部分生效 | 否 | 仅适用于 2D UI 与 `SettingsGuard` |
| `SendMessageWithWindowPos`（移窗相对论） | 生效 | **完全无效**（零旋转） | 不适用 | 否 | 会把游戏窗口推离屏幕底边且不复原，已否决 |
| `Seize` + Win32 `SendInput` (`MOUSEEVENTF_MOVE` + 扫描码) | 生效 | **当前唯一有效方案**（UE5 3D RawInput 严格依赖前台相对增量） | 稳定生效 | 是（借用 `ForegroundLease` 后还原） | 当前全部 3C 移动、镜头、攻击均走此通道 |

#### 已知输入层实机细节与坑点
1. **UE5 鼠标移动非线性与子步量子化**：单次注入超大 `dx` 会触发 UE5 鼠标速度平滑/迟滞漂移（曾出现 ~10° 误差）。目前 `internal/platform/win32_windows.go` 中的 `sendOSRelativeMouseMove` 按 `mouse_step_quantum_px = 60` 拆分多步发送，每步间短停顿，以降低非线性漂移。
2. **前台抢鼠标冲突**：只要进入 3D 控制就需要 `ForegroundLease` 置顶/聚焦并居中光标，用户在电脑上并行操作或测试时极易「抢鼠标」。 
3. **默认键位映射（`internal/c3/c3_layout.json`）**：
   - 移动：`W (87)` / `S (83)` / `A (65)` / `D (68)`；走跑切换：`Ctrl (17)`；**冲刺与闪避同键：`Shift (16)`**（战斗中按 Shift 冲刺拉近会意外触发闪避！）；跳跃：`Space (32)`；
   - 技能：`E (69)`；绝技：`Q (81)`；**交互/钩索/处决同键：`F (70)`**；任务追踪：`G (71)`；召唤/下马：`V (86)`；释放光标：`Alt (18)`；切人：`1–4 (49–52)`；
   - 普攻：`LMB`；化解：`RMB`；锁定敌人：`MMB`。

### 3.2 相机与第三人称几何特征

1. **水平偏航灵敏度（`YawDegPerPx`）**：
   - 在实机（游戏内「键鼠水平视角灵敏度 = 10」，Windows 指针速度默认）实测波动区间 **`0.0405 ~ 0.0554 deg/px`**（约 `18–25 px/deg`），代码默认种子 `0.0445 deg/px`。
   - 不同玩家电脑的鼠标 DPI、Windows 缩放、游戏灵敏度档位（可由 `SettingsGuard` 读取 Tab 2 控制页水平/垂直灵敏度数值）及帧率波动都会改变实际 `deg/px`。
2. **垂直俯仰（Pitch）**：
   - 存在明显非对称俯仰限幅（代码当前暂设 `pitch_clamp_down_px = 1500`, `pitch_clamp_up_px = -2000`）。
   - 游戏内 Tab 2「键鼠角色移动镜头修正」默认开启，角色左右/斜向跑动或战斗锁敌时，游戏本身会自动缓慢扭转相机 Yaw 与 Pitch！
   - **目前完全缺乏绝对 Pitch 角度传感器**：无法直接从画面读出当前镜头是水平、抬头 30° 还是低头 30°。
3. **第三人称过肩偏心（Over-the-Shoulder Offset）**：
   - 正常站立与跑动时，角色身体模型中心不在屏幕水平中线 `x = 640`，而是偏左位于 **`x ≈ 440 ~ 500`**（`1280` 宽基准）。
   - 工程后果：若直接把门中心或窄通道中心对准 `x = 640` 并按 `W` 直走，角色身体实际轨迹会偏左撞到左侧门框/内开门扇；当前代码中经验性地把 `aimX` 设为 `590`（希尔伯特）或 `610`（大世界）做粗略补偿，但该偏移量随距离近大远小而变化（非恒定像素值！）。
4. **角色移动速度实测基准（Lv.60 厄什栗，已落盘至 `config/registry.toml`）**：
   - 缓行（Walk）：`1.67 m/s`
   - 奔跑（Run）：`4.67 m/s`（实机在线 EWMA 标定落盘值 `4.6563 m/s`）
   - 冲刺（Sprint）：`7.00 m/s`
   - 骑马小跑（Mount Trot）：`10.00 m/s`
   - 骑马冲刺（Mount Gallop）：`11.60 m/s`
   - 存在按角色 ID 分开的持久化速度表（`<UserDataDir>/config/c3_calibration.json`），当前已接通左下角轮盘 17 角色多时装圆形头像识别（`internal/vision/avatar.go`）。

### 3.3 小地图（Minimap）视觉特征与严格语义

1. **前置条件**：游戏默认「小地图锁定 = 锁定玩家视角」（地图随镜头转），`SettingsGuard` 会在任务前将其切换为 **`锁定方向`（正北固定）**，退出时还原。
2. **双圆心实测（`1280×720`）**：
   - **大世界小地图圆心**：**`(134, 103)`**
   - **战斗副本 / 希尔伯特战斗小地图圆心**：**`(127, 95)`**
   - 小地图裁剪半径：`crop_radius = 28`（视锥区）；雷达外圈环带：`rim_inner = 57 px`, `rim_outer = 65 px`；中心玩家箭头屏蔽半径：`11–13.5 px`；近战判定半径：`22 px`。
3. **白色半透明 90° 相机视锥（`CompassSensor`）**：
   - 半角 `45°`，内径 `6 px`，前向投影深度 `20 px`；
   - 有静态差分底图（静止原地转视角取像素最小值去视锥）时 NCC `0.77–0.84`；单帧亮白低饱和掩码匹配（`luma >= 155, chroma <= 55`）大世界实测 `+0.4124`，但在高亮街道/雪白广场背景易被拉偏。
4. **敌人指示的统一色彩语义（实机反复确认）**：
   - **红色（小地图内部红点/红光环 + 最外圈红弧）**：**即将/正在攻击的敌人** → 攻击预警，可触发防御/优先面向（`H <= 7 || H >= 170, S >= 165, V >= 170`）。
   - **黄色/金色（小地图内部黄点 + 最外圈黄弧）**：**单纯的敌人位置 / 超出小地图范围的远处敌人方位** → **绝非攻击预警**，仅用于计算方位角转向并拉近距离（此前误把外圈黄弧当攻击预警，导致敌人越远角色闪避跑得越远）。
5. **关键缺失**：**希尔伯特旅馆非战斗探索阶段左上角根本没有小地图！**只有进入战斗后才会弹出竞技场小地图，清完怪后小地图立刻消失。

### 3.4 战斗与 QTE 视觉信号实测

- **中心 QTE 提示（`[540, 425, 200, 95]`）**：
  - `[RMB] 化解`（`qte_parry_rmb.png`, `16×22`）：实机 NCC **`0.9289`**，中心 `(632, 458)`；
  - `[Shift] 闪避`（`qte_dodge_shift.png`, `48×20`）：实机 NCC **`0.9117`**，中心 `(616, 459)`；
  - `[F] 处决`（`qte_execute_f.png`）；
  - 响应窗口仅约 **`400–600 ms`**，受采样帧率与阻塞动作影响极大。
- **底部血条**：`[524, 668, 232, 6]`（跳过中间数字 `[615..665]`，低饱和高亮度 `S <= 24, V >= 185`）。
- **大招 `[Q]` 与技能 `[E]`**：`ult_roi = [1100, 610, 56, 56]`（全属性通用高饱和光圈 `S >= 110, V >= 175`，因厄什栗为紫色光圈而非橙色）；`skill_roi = [1182, 564, 36, 36]`。
- **左下 4 槽角色轮盘**：圆心与半径 `[[130,533,25], [81,608,21], [151,657,21], [198,592,21]]`，`AvatarMatcher` 4/4 100% 识别命中。
- **游戏内置 `简化模式`（Tab 7）**：伤害为经典模式 `92%`，短按/长按普攻自动连招，配合 Tab 7 4 项辅助开关（`辅助化解`、`进攻辅助`、`自动释放处决`、`自动释放大招`）及 `索敌偏好=智能推荐`、`受击转向`、`无敌自动转向屏外敌人`。

---

## 四、全场景 3C 与 3D 空间导航痛点全景拆解

这是外部研究 Agent 需要直面的**全部真实难题**，按难度由高到低排列。

### 难题 1（最难）：希尔伯特旅馆肉鸽的「无小地图封闭 3D 室内导航」

希尔伯特旅馆每层共 `8` 间房（`进度 1/8` ~ `8/8`），清完房间或完成事件后需自行在 3D 室内走入下一扇门或与房间内机关交互。完整场景特征与致命失败模式如下：

1. **战斗结束“不知天地为何物”且无小地图**：
   - 战斗中锁敌、闪避、切人会把角色带到房间任意角落，且相机 Yaw 与 Pitch 完全随机。
   - 战斗结束小地图立刻消失，角色无任何全局罗盘或绝对坐标参考。
2. **门墙的几何与拓扑规律**：
   - 房间内出口门数量不定（**`1 ~ 3` 扇**），**位置不固定，但全部排在同一面墙边**。
   - 门上方有悬浮房型标签：`战斗`、`战斗·困难`、`补给商店`、`随机事件`、`首领`（第 8 间 Boss 战后则会在场中刷出一扇独立蓝白光门，顶部浮字 `退房离店`）。
   - 开启状态的门内部有**旋转的金色光幕/光雾**；未解锁状态的门（例如随机事件未完成前）被**红色交叉光幕封锁**。
3. **致命物理陷阱 #1：往室内开的木门扇卡脚（门在玩家这侧打开！）**：
   - 旅馆的门是**朝室内（朝玩家方向）打开**的实体木门扇（单扇向左室内打开，双扇向两侧室内打开），带有刚体碰撞体积！
   - **一旦角色不是大致垂直正对门洞中心，或者贴近门墙时靠偏了**：
     - 远距离还能看到门上文字和光幕，但**走近后顶部门牌移出画面顶部消失**；
     - 角色脚部直接卡在突出到室内的木门扇侧面/背面；
     - 更坑的是，**门洞里的金色光雾会从门扇底部和边缘漏到地板上**，基于像素颜色的 `FindGoldenPortals` 会把门扇背面地板漏光误认为门中心，导致角色死顶着门扇背面摩擦！
     - 当前临时补丁把光幕扫描限幅在 `y ∈ [22%, 64%]` 并用 2D 光流停滞触发「`S` 后退 950ms + 侧移 650ms + 转 35°」，能勉强脱困，但本质仍是盲人摸象，遇到门扇角度刁钻或双门夹角时仍会反复撞墙、显得极蠢。
4. **关键可用锚点：门墙正上方的牵引索（`[F] 钩索`）**：
   - 门所在的那面墙上方通常挂有**钩索锚点**，当视角大致朝向该墙且距离合适时屏幕中上部出现 `[F] 钩索`。
   - 实测结论：**按 `F` 可以瞬间将角色飞拉到门墙正前方并快速过厅，但钩索本身不能解决进门**（落地后仍需对准目标门并绕开门扇走进去；而且太远时 `[F] 钩索` 不出现/不可交互）。
   - 核心未解问题：**如何先可靠定位“钩索/门墙”所在方位，再控制视角和走位在距离门墙适中处（还没被门扇卡住前）识别所有门并垂直正对目标门洞直入？**
5. **致命物理陷阱 #2：随机事件房、补给商店房与室内障碍物**：
   - **随机事件房**：入房目标变为「与目标交互后进行随机事件」，此时出口门带红叉封锁；房间内有家具/柱子/展示台等**障碍物**，互动台（如座机电话台）只有较远时模糊的蓝白「随机事件」浮标，靠近或被遮挡后标识极弱甚至消失，无任何指南针或小地图！
   - **补给商店房**：室内有免费回血蛋糕桌（`[F] 恢复生命值`）和售货 NPC（`[F] 购买`），同样存在桌椅柱子阻挡与多交互目标叠加。
   - **普通房间也有立柱/地毯边缘/家具障碍物**，纯靠「找字→转头→按 W」撞到柱子后，简单的 `S + A/D` 缺乏空间记忆，容易在障碍物和门之间来回震荡。

### 难题 2：大世界 / 副本 / 悬赏的 3D 寻路、离屏指示器与镜头伺服

1. **离屏指示器（Off-Screen Waypoint）与 Pitch 耦合失效**：
   - 目标在背后或侧后方时，指示器贴在中心椭圆轨道或屏幕上下边缘；且受当前相机俯仰角影响（抬头标在上边、低头标在下边）。
   - 模板匹配（`reward_book_marker.png`）在目标被拉伸、半透明、叠在复杂背景或变成离屏小箭头时容易失配；靠 OCR 扫 `XXm` 在目标距离 `< 5m`（数字消失）或背对时不可用。
2. **「近距失标 + 远距不准 + 过肩偏移」三重夹击**：
   - 远距时 1° 偏航误差就是数米偏移；
   - 接近到 `2–4m` 时，3D 浮标和 `XXm` 经常消失或飞出屏幕顶边，若此时还没触发 `[F]` 交互，算法立刻进入丢标盲转；
   - 过肩视角导致角色与准心不共线，近距瞄准偏差放大。
3. **镜头灵敏度标定与退步悖论**：
   - **主动标定（进门/开跑前先左右晃 `+1800px / -1800px`）**：用户体验极差（“上来就左右快速摇头”，且在门口晃头易把目标晃丢或触发环境交互变化）。
   - **纯被动在线标定（仅在自然转向时读取小地图视锥差更新 `deg/px`）**：在希尔伯特（无小地图）或从未走过大世界的新机器上无法触发，导致首次转向灵敏度错配（要么像灵敏度超低一点点蹭，要么一次转过头来回震荡）。
4. **控制循环延迟与“转一下看一眼”**：
   - 每次「截图 → 识别 → 发鼠标增量 → settle 休眠 → 再截图」单周期 `150–300ms`，离散开环步进与连续 3D 运动天生割裂；稍有增益误差就会陷入“小转→停→看→再小转”的笨拙节奏。

### 难题 3：3D 动作战斗内核的感知与时序耦合

1. **高帧率 QTE vs 动作/OCR 阻塞**：虽然已把单次普攻压到 `32–45ms`、轮询 `15ms`，但每次同步 OCR（检查战斗是否结束）仍阻塞 `80–150ms`，拉近距离 `StepMove(160ms)` 期间也无法同时检测 QTE（受 `AG-04` 单线程串行约束，不能起后台协程异步截图，但可研究在 `HoldKey` 内部边按住 `W` 边高频截帧检测 QTE！）。
2. **敌方多目标与视角丢失**：锁定（`MMB`）在击杀一个敌人或闪避后可能脱锁；远程敌人分布在背后时，如何结合小地图黄/红方位与 `简化模式` 做到零卡顿连续清场。

---

## 五、现有代码库 3C & 导航实现全映射（精确文件路径与现状）

外部 Agent 若在本仓库继续调研或做原型验证，可直接查阅以下文件（全部位于 `C:\Users\Arsvine\.t3\projects\MaaSilverPalace`）：

| 层级 | 文件路径 | 核心职责与当前实现 | 已知局限 / 痛点 |
| :--- | :--- | :--- | :--- |
| **L0** | `config/registry.toml` | 全局标定参数与超时单一真相源（`[c3.camera]`, `[c3.locomotion]`, `[c3.combat]`, `[c3.calibration]`） | 静态标定参数无法自适应帧率/FOV 变化 |
| **L0** | `internal/platform/inputbus.go`<br>`internal/platform/win32_windows.go`<br>`internal/platform/drag_windows.go` | `WithForegroundLease`（抢前台+居中光标+恢复焦点）、`sendOSRelativeMouseMove`（60px 量子分步）、`sendOSScancodeHold`、`HoldChord`、`MouseWheel`、`DragRef` | 强依赖前台焦点（抢鼠标）；`HoldKey` 期间阻塞无法同步截帧检测 QTE/碰撞 |
| **L1** | `internal/vision/flow.go` | `EstimateShift2D`：2 倍下采样粗搜 + 全分辨率亚像素 ZNCC 平移光流估计；`FingerprintROI` 16×8 亮度哈希 | 仅估计全局刚体平移 $(dx, dy)$，3D 向前走时呈现放射状光流（FOE 发散）而非纯平移，卡墙/空旷地面上 ZNCC 置信度不稳定 |
| **L1** | `internal/vision/ncc.go`<br>`internal/vision/avatar.go` | 积分图 `MatchTemplateNCC` / `MatchTemplateNCCMasked`；圆形内切掩码 + NCC/HSV 融合的 17 角色多时装 `AvatarMatcher` | 模板匹配不具备尺度不变性与视角不变性（近大远小、斜视门框失效） |
| **L1** | `internal/c3/c3_layout.json` | 键位、大小地图双圆心、视锥参数、雷达红/黄 HSV 区间、QTE ROI/阈值、战斗 HUD ROI | 纯颜色/固定模板，未接入 ONNX/YOLO 或特征点匹配 |
| **L1** | `internal/c3/sensors.go` | `CompassSensor`（360° 预计算白色视锥模板匹配）；`RadarSensor`（内/外圈红攻击 vs 黄位置 8-连通域）；`QTESensor`（中心化解/闪避/处决 NCC） | `CompassSensor` 依赖正北小地图（希尔伯特探索态完全不可用）且单帧易受亮底图干扰 |
| **L1** | `internal/c3/calibration.go` | `MotionCalibrator`：持久化 `yaw_deg_per_px` 与全局/分角色 5 档移速（EWMA 更新）；`DetectWalkAndMount` | 缺少 Pitch 标定与帧率无关标定；无小地图场景无法在线校准 `yaw_deg_per_px` |
| **L1** | `internal/c3/servo.go` | `CameraServo`：`Calibrate` 对称探针、`TurnByDeg`、`RotateToYaw`、`StepScreenTracking2D`（`|errX| <= 95px` 原地对准，`dy=0` 禁俯仰）、`LevelPitch` | 仍为离散开环「转→停→拍」；无离屏指示器模型；无 Pitch 归零基准 |
| **L1** | `internal/c3/estimator.go` | `MovementEstimator`：融合 `XXm` OCR、移速推算、罗盘偏航、2D 光流做卡死判定 | 希尔伯特无 `XXm` 也无罗盘，退化为纯 2D 平移光流 |
| **L1** | `internal/c3/skills.go` | `WorldMarkerHomingSkill`（大世界/副本/悬赏通用追踪）与 `UnstuckSkill`（3 阶段翻越/侧移逃生）；被动 `rotateAndObserveYaw` 在线校准 | 遇近距丢标、背后离屏指示器受 Pitch 影响、复杂障碍物绕行能力弱 |
| **L1** | `internal/c3/combat.go`<br>`internal/c3/hud_sensor.go`<br>`internal/c3/engage.go` | `CombatKernel`（~15–20 Hz 单击普攻 + QTE 优先 + 红弧防御 + 黄方位 `W` 拉近）；零 OCR `CombatHUDSensor`；`EngageCombatSkill` | `StepMove(160ms)` 与定时 OCR 仍制造短盲区；战斗结束未做视角/位置收尾 |
| **L2** | `internal/ariadne/settings_guard.go`<br>`internal/ariadne/worldmap.go` | Tab 7/8 设置快照接管与还原；`M` 键世界大地图缩放/光流拖拽/重叠图钉消歧/传送 | 正常稳定，已可用于大世界长距传送替代长距跑图 |
| **L3** | `internal/domain/hilbert/navigation.go`<br>`internal/domain/hilbert/runner.go`<br>`internal/domain/hilbert/strategy.go`<br>`data/hilbert/layout.json` | 希尔伯特肉鸽：100° 原地扫房 + `[F] 钩索` + OCR 门牌 + `FindGoldenPortals` 金色光雾重心追踪 + 光流卡门扇倒退侧移 + 主 C 选卡与 `[R]` 刷新 | **当前最大短板**：无空间建图、靠颜色团猜门洞、近距被内开门扇卡脚、无标识随机事件房/障碍物极易迷失或反复踱步 |
| **L3** | `internal/domain/combat/arena.go`<br>`internal/domain/bounties/runner.go` | 历练副本与悬赏大世界对 `WorldMarkerHomingSkill`、`EngageCombatSkill`、`CombatKernel` 的调用方 | 依赖上述 L1 3C 能力 |

### 现有相关规格与实机文档
- [docs/game/3c-and-camera.md](file:///C:/Users/Arsvine/.t3/projects/MaaSilverPalace/docs/game/3c-and-camera.md)：3C、设置保护、小地图差分底图算法与 Win32 输入矩阵实测。
- [docs/architecture/principles.md](file:///C:/Users/Arsvine/.t3/projects/MaaSilverPalace/docs/architecture/principles.md)：五层单向架构原则与门禁说明。

---

## 六、社区开源参考项目与一线开发讨论摘录（完整保留）

2026-12-23 开发者群内围绕「MAA 3D 空间导航 / 希尔伯特肉鸽」的讨论中，提出了以下值得外部研究 Agent 重点源码调研的参考项目与工程思路：

### 6.1 重点待调研开源项目清单

| 项目 | 链接 / 标识 | 社区推荐理由 | 建议外部 Agent 调研的具体模块 |
| :--- | :--- | :--- | :--- |
| **Maa_bbb (MAB)** | https://github.com/miaojiuqing/Maa_bbb | **崩坏 3 往世乐土**（同样**局内无小地图**、战斗后方向全乱、需要找门/找装置/处理商店房） | 1) 自训练 YOLO 模型识别「门」和「装置/商店」的类别设计、分辨率与模型大小；2) 如何利用识别框的中心与宽高（近大远小！）估算距离与角度并做加减法视角对齐；3) 商店房「先靠近商店定位再往前走找门」的分段锚点流；4) `Alt` + 滑动视角 / 连续移动视角使门居中直走的输入与状态机设计 |
| **MaaEnd** | https://github.com/MaaEnd/MaaEnd | MaaFramework 生态中体量最大的 3D 游戏（明日方舟：终末地）助手 | 1) 地面 3D 导航如何拆分“可控小循环套大循环”；2) 镜头控制、视角归位与输入封装；3) 是否使用 `FeatureMatch` / `NeuralNetworkDetect` / 路径录制回放 |
| **M9A / MaaGB** | `MAA1999/M9A`、`MaaGB` | 长时（1 小时级）肉鸽稳定刷取与随机事件策略 | 1) 肉鸽状态机如何设计“大循环套小循环”避免死锁；2) 随机事件与异常态兜底策略 |
| **白银之城同类脚本** | `Els00Qan/ok-sp`、`Xicheng-Z/ok-sp`、`yiboTvT/ok-spa`、`MurasakiYou/silver-palace-bureau` | 同款游戏《白银之城》的希尔伯特旅馆与 3D 战斗实现（其中部分已实现实验性希尔伯特/自动弹反） | 1) 它们如何解决希尔伯特找门、过门卡脚与事件房；2) 它们对离屏目标指示器、镜头俯仰、战斗 QTE 与 `ChildSession` 的具体处理 |
| **其他 3D 动作游戏开源导航** | 如 `BetterGI`（原神）、`ok-ww`（鸣潮）、`ZenlessZoneZero-OneDragon`（绝区零） | 业界公认最成熟的开源 3D 动作游戏纯视觉导航方案 | 1) 绝区零空洞/室内无小地图找门与找交互点（OneDragon 如何做 YOLO/模板 + 视觉伺服）；2) 原神/鸣潮的小地图特征点定位、相机 Pitch/Yaw 闭环、卡墙绕障与轻量化 ONNX 分发 |

### 6.2 一手实机讨论摘录（保留原始痛点与社区洞见）

1. **核心技术矛盾**（来自 Arsvine 实机测试反馈）：
   - 肉鸽（希尔伯特旅馆）局内**没有小地图**，战斗结束后视角与位置完全被打乱，且没有稳定全局标记物。
   - **目标靠太近时标识消失，靠远时又对不准**；门是**往室内开的**，靠近后会卡住角色脚部路径，不能等靠近了才识别，必须提前从合适距离识别并对直门洞、必要时绕开门扇。
   - **随机事件房间更棘手**：里面没有清晰标识，还有障碍物。
   - 群友（淼九清 / `Maa_bbb` 作者）提出的关键洞见：
     - **用轻量 YOLO 检测门与装置**：「不怕近大远小的问题，还能加以利用」（通过检测框宽高 `w, h` 与底部 `y` 坐标直接反推距离和相对偏角，而不是只靠文字和颜色块！）。
     - **把钩索当作视角/墙面定位锚点**：「战斗结束后去找钩索」——先确定门墙方位，再配合分段任务流对直要进的门。
     - **以房间内固定设施作为中继锚点**（借鉴崩坏 3 乐土商店房做法）：「先识别商店/关键装置位置，靠近后再按确定相对方向往前找门」。
   - 其他群友洞见：
     - 导航期间**镜头俯仰（Pitch）尽量保持固定或主动复位**，防止上下视角失控；
     - 3D 空间不要指望单步纯随机试探，需要**手搭积木式的确定性“大循环套小循环”**（如：扫视定位 → 中继对齐 → 垂直入洞 → 异常回退重定位）；
     - 针对「模型体积与 GitHub 下载慢」的担忧：需同时评估**极轻量 ONNX 模型（如 3–8 MB 的 YOLOv8n/YOLO11n/NanoDet）+ 现有国内镜像/MirrorChyan/官网分流**，以及**无模型纯经典 CV 方案**的精度上限对比。

---

## 七、给外部 Agent 的 7 大核心研究议题与预期产出

建议将外部研究拆分为以下 7 个具体子课题（可全部交给一个 Deep Research Agent 做系统性技术路线报告，或拆分给多个专题 Agent 并行深挖）：

### 议题 1：无小地图 3D 室内导航（希尔伯特旅馆）的感知方案选型
- **核心问题**：仅靠颜色阈值 + OCR 在希尔伯特的门扇遮挡、随机事件房、室内障碍物面前已逼近上限。对比以下三条路线的真实可行性、精度、耗时与维护成本：
  1. **路线 A：MaaFramework 原生 `NeuralNetworkDetect`（自训练轻量 ONNX，如 YOLO11n / YOLOv8n / RT-DETR）**
     - 需要检测哪些类别？（例如：`door_open`、`door_locked`、`door_leaf_obstacle`、`grapple_anchor`、`event_terminal`、`shop_npc`、`shop_cake`、`hourglass`、`checkout_portal`、`pillar_obstacle`）
     - 实机需要采集多少张标注图就能在希尔伯特 3 个主题层级泛化？能否结合自动半标注/合成增强？
     - 如何利用 BBox 的 `(cx, cy, w, h)` 直接做距离估计（近大远小）和门洞法线/偏心估计？
     - 模型大小、DirectML/CPU 推理耗时（目标 `< 20ms`）、以及如何在 6 MB 在线包中按需拉取与版本管理？
  2. **路线 B：纯经典 CV（无深度学习模型）天花板探索**
     - 利用 MaaFramework 内置 OpenCV `FeatureMatch`（ORB/SIFT/AKAZE）、霍夫直线/透视消失点（Vanishing Point）找墙面法线与门框矩形、多帧柱面全景拼接（360° 扫一圈拼出方位图再做全局决策）、稠密光流 / FOE（Focus of Expansion）碰撞与自由空间（Free-Space / Floor Segmentation）检测。
  3. **路线 C：混合架构（轻量检测器 + 几何/光流视觉伺服）**
     - 如何在 `L1 vision/c3` 中抽象出统一的 `SpatialTarget` / `DoorGeometry` 接口，使经典 CV 与 ONNX 检测可平滑切换/融合？

### 议题 2：「往室内开的门扇卡脚」与「过肩偏心」的严格几何建模与轨迹规划
- **核心问题**：
  - 给定相机内参近似（HFOV `~75°–90°`）、角色过肩屏幕偏移随距离的透视关系、以及单开/双开门扇向室内伸出的碰撞几何：
  - 如何设计**「先退到安全预备点 → 识别目标门与门扇朝向 → 侧移对齐门洞中轴线（而非直线斜切）→ 垂直穿洞」**的几何控制律？
  - 在没有深度相机的前提下，如何通过 BBox 宽高比（正面门洞宽而正，斜看门洞窄且一侧被门扇遮挡）或地面边缘判断当前是“正对门洞”还是“斜对门扇”？
  - 如何将 `[F] 钩索` 纳入这套轨迹规划（作为一键到达门墙中垂线的强制锚点）？

### 议题 3：离屏目标指示器（Off-Screen Waypoint Indicator）的数学模型与 Pitch 解耦
- **核心问题**：
  - 针对大世界 / 历练 / 悬赏中环绕准心或贴屏幕边缘的 3D 投影指示器：
  - 如何精准区分「前方投影标点」与「背后钳位离屏指示器」？
  - 如何利用指示器绕中心椭圆的极角 $\theta = \text{atan2}(y - c_y, x - c_x)$（结合实机 Pitch 耦合规律）直接反推出目标在角色水平面内的真实方向，而不再因为抬头/低头误转？
  - 如何处理 `distance < 5m` 时标记与 `XXm` 消失的“最后 3 米盲区”（如速度积分盲走 + 交互 prompt 抢占 + 视野地面/物体兜底）？

### 议题 4：相机标定、Pitch 复位与无感控制架构
- **核心问题**：
  - **如何彻底消除“开局摇头标定”又保证跨电脑精准转向？**
    - 方案对比：(a) 读取游戏设置页 Tab 2 灵敏度数值 + 查表先验；(b) 运动中纯视觉里程计（利用水平转头前后背景纹理的纯平移像素位移 $\Delta u$ 与相机 HFOV 直接计算 $\Delta\text{yaw} = 2\arctan(\Delta u / (2f))$，**完全不需要小地图**！）；(c) 小地图视锥融合校准。
  - **如何解决 Pitch 漂移（无绝对俯仰传感器）？**
    - 游戏内是否存在「重置镜头视角」快捷键、锁敌复位、或利用画面地平线/垂直墙线消失点估计 Pitch 角？
  - **能否摆脱「离散转一下停一下拍一帧」的蠢感？**
    - 设计连续/准连续视觉伺服控制循环（如基于 `FramePool` 30–60 FPS 流式取帧 + 比例-微分 PD 控制 + 边移动边微调 Yaw，但仅在 `|errYaw| < θ_walk` 时保持 `W` 按下，避免画圆）。

### 议题 5：无前台抢鼠标的 3D 输入演进评估（仅限非战斗 3D 导航研究；战斗已切回键鼠）
- **核心问题**：对比以下方案在 UE5《白银之城》上的可行性与玩家部署门槛：
  1. `Win32-ChildSession`（MaaFramework 6.0 / PI v2.13 原生支持，隔离虚拟桌面后台运行，完全不抢用户物理鼠标与焦点）；
  2. `MaaGamepadControlUnit` + `ViGEmBus`（虚拟手柄右摇杆控镜头、左摇杆 360° 精准模拟走位——手柄模式下甚至可能不需要鼠标移动、且左摇杆能直接斜走绕门扇！）；
  3. 现有 `ForegroundLease + SendInput` 的最小化抢占优化（例如把 `HoldKey` 改成可中断的帧驱动状态机，按键持续期间不阻塞截帧）。

### 议题 6：单目障碍物检测与脱困（超越盲目 `S + A/D`）
- **核心问题**：
  - 在纯前进运动中，为什么当前全局平移光流 `EstimateShift2D` 容易误判（向前走产生的是中心发散的径向光流而非平移）？
  - 如何改为**左右分块水平光流散度（Left/Right Flow Divergence）**或**特征点尺度扩张率**来精准检测「角色是否真的在前进」以及「障碍物在左侧还是右侧」（左侧光流停滞/扩张异常 → 障碍在左 → 向右绕行）？
  - 结合局部短期记忆（记住刚撞过的方向角），防止左右反复撞同一根柱子或同一扇门。

### 议题 7：战斗内核与 3C 寻路的无缝衔接（兼顾 20–30 Hz QTE）
- **核心问题**：
  - 在遵守 `AG-04`（无跨协程并发调用 MaaFramework IPC）的前提下，如何改造 `HoldKey` / `StepMove` 为**非阻塞的 tick 驱动按键状态机**（`KeyDown(W)` 后在主循环里每 `15–20ms` 截一帧同时查 QTE / 查碰撞 / 微调视角，到位再 `KeyUp(W)`），从而彻底消除 `160ms–720ms` 移动盲区？
  - 如何把「战斗结算瞬间」与「战后寻路（找领奖书 / 找希尔伯特门墙）」无缝衔接？

---

## 八、可直接复制投喂给其他 Agent 的 Prompt 模板

### 模板 A：投喂给 Deep Research / 算法调研 Agent

```text
请先完整阅读仓库中的 `docs/research/2026-12-23-3c-and-3d-navigation-research-dossier.md`。
我们正在开发《白银之城》（UE5 第三人称 3D 动作游戏）的开源纯视觉自动化工具 MaaSilverPalace（纯 Go CGO_ENABLED=0 + MaaFramework 6.0，严禁读内存/注入，已内置 onnxruntime DirectML 与 OpenCV）。

当前最核心的瓶颈是 3C 运动与 3D 空间导航（尤其是无小地图的「希尔伯特旅馆」肉鸽：战后方向全乱、1-3 扇门位于同一面墙且门扇往室内开容易卡脚、有钩索但不能直接进门、还有无标识随机事件房和室内障碍物；以及大世界/副本中的离屏目标指示器受俯仰角影响、无感镜头校准与连续视觉伺服）。

请你深入调研社区同类开源项目（重点包括 `miaojiuqing/Maa_bbb` 崩坏3乐土找门、`MaaEnd/MaaEnd`、`ZenlessZoneZero-OneDragon`、`BetterGI`、`ok-ww`、`ok-sp`/`ok-spa` 等）以及机器人/计算机视觉中的实用工程方法，针对资料包第七章的 7 大议题给出一份**可落地、带数学公式与状态机设计、明确对比各方案优劣与工程代价**的系统性技术方案报告。不要泛泛而谈，必须紧扣 MaaFramework 6.0 原生能力与本项目的硬约束。
```

### 模板 B：投喂给架构与实现 Agent（拿到调研结论后）

```text
请先阅读 `docs/research/2026-12-23-3c-and-3d-navigation-research-dossier.md` 以及 `AGENTS.md` 中的 5 层 DAG 门禁（`AG-01..04, AG-06`、`RG-01..04`），并结合以下调研结论，设计 `internal/vision`、`internal/c3`、`internal/domain/hilbert` 的新一代 3C 与 3D 导航架构方案（先出规格书与关键接口定义，不直接大改代码）：
[在此粘贴调研结论或选定的技术路线]
```
