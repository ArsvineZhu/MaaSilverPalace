# MaaSilverPalace 工程实战手册 (Engineering Playbook)

本手册汇总 **MaaEnd（终末地 MAA 4,400+ 提交生产运营经验）**、**`maa-framework-go` (`purego` FFI) 底层机制** 与 **MaaSilverPalace（《白银之城》Unreal Engine 实机标定）** 的核心工程法则与踩坑教训。所有新增自定义识别器、动作、管线与平台适配代码均须遵循本手册。

---

## 一、Go ↔ MaaFramework (`purego` FFI) 生死红线

### 1.1 借用句柄单次获取铁律（根绝随机 UAF 崩溃）
- **根因**：在 `maa-framework-go/v4` 的 `AgentServer` 回调中，`Tasker` 处于 `external == true` 模式。每次调用 `tasker.GetController()` 或 `tasker.GetResource()`，底层都会重新跨 IPC 请求并**在 Agent 侧销毁上一次返回的对象封装**；任何继续持有旧 `*maa.Controller` 指针的调用都会触发释放后使用（Use-After-Free）随机崩溃。
- **强制规范**：
  1. 生产代码中**严禁**在 `internal/platform/session.go` 之外调用 `.GetController()` 或 `.GetResource()`（由 `tools/archgate` `AG-03` 编译期强制阻断）。
  2. 每个 `CustomRecognition.Run` / `CustomAction.Run` 必须在入口第一行构造 `sess, err := platform.NewSession(...)`，由 `Session` 单次获取并校验非空，向下游函数显式传递 `*platform.Session`。
  3. 回调传入的 `*maa.Context` 及一切借用视图**仅在当前回调返回前有效**（返回后立即 `invalidate()`），严禁存入包级全局变量或交给后台 goroutine，也严禁对其调用 `.Destroy()`（会返回 `maa.ErrBorrowed` 或破坏宿主生命周期）。

### 1.2 Agent IPC 单通道并发竞态（禁止回调内裸起协程调 Maa API）
- **根因**（源自 MaaEnd `#7947` / `6216c12f`）：MaaFramework `Transceiver::send_and_recv_impl` 在检查暂存缓冲（stash）与读取 Socket 时未加同一把互斥锁。若多个工作线程/协程在同一 Agent 连接上并发调用 `tasker.Stopping()` 或 `Post*()`，协程 B 会偷走协程 A 的响应包，导致协程 A 在无限超时下永久挂死。
- **强制规范**：
  1. `vision`、`c3`、`ariadne`、`domain/*` 严禁使用 `go func()`（由 `AG-04` 强制阻断）。
  2. 一切经由 `Session` 发出的 `Stopping()`、`Capture()`、`RunRecognitionDirect()`、`OverridePipeline()` 与输入动作均由 `Session.ipcMu` 互斥锁严格串行化，且所有 `PostXxx()` 必须在锁内立即 `.Wait()` 完毕后再发起下一次调用。

### 1.3 `purego` 全量符号校验与运行库版本对齐
- **根因**：`maa-framework-go/v4` 在 `maa.Init()` 阶段以全有或全无（all-or-nothing）方式解析 `MaaFramework`、`MaaToolkit`、`MaaAgentServer`、`MaaAgentClient` 四个动态库的**全部**导出符号（包括当前平台不使用的 iOS / HarmonyOS / Browser 控制器符号）。例如 `v4.1.0` 强依赖 `v6.1.0-beta.2` 新增的 `MaaHarmonyOSControllerCreate`，`v4.2.0` 强依赖 `v6.1.0-rc.1` 新增的 `MaaBrowserControllerCreate`。
- **强制规范**：
  1. `go.mod` 锁定的 `maa-framework-go/v4` 版本必须与分发包 `maafw/` 目录捆绑的 C++ 运行库最低版本严格对齐（当前锁定 `v4.0.0` + `purego v0.11.1`，同时兼容 `MaaFramework v6.0.0` 与 `v6.1+`，且已包含 `purego` 回调 ID `uintptr` 栈收缩 GC 崩溃修复 `#7655` / `6f81be7f`）。
  2. 调用 `maa.WithLibDir(libDir)` 时必须传入**非空绝对路径**（优先环境变量 `MAAFW_BINARY_PATH`，否则 `<InstallDir>/maafw`）。在 Windows 上 `maa.Init` 会永久修改进程级 `SetDllDirectoryW`，切勿传入残缺相对路径。

### 1.4 帧缓冲零拷贝复用（`CacheImageInto`）
- **根因**：`ctrl.CacheImage()` 每次都会从 C++ 侧 `CV_8UC3` BGR 缓冲新分配一块 `1280×720×4`（`3.69 MB`）的 `*image.RGBA` 切片。在 25 Hz `CombatKernel` 或咖啡工坊高频循环中会导致每秒 ~90 MB 的堆分配与 GC 抖动。
- **强制规范**：统一通过 `Session.Capture()` 调用 `ctrl.CacheImageInto(s.frame)` 原地复用帧缓冲；仅当某帧图像需要跨下一次 `Capture()` 保存对比时才显式调用 `vision.CloneRGBA(img)`。在 `CustomController` 测试替身中也务必返回不透明 `*image.RGBA`（`A == 0xff`），避免触发逐像素反预乘慢路径。

### 1.5 停止态优先判定（杜绝手动停止时的假报错与误恢复）
- **根因**（源自 MaaEnd `#7896` / `841a44ee`）：玩家在 MXU 点击「停止任务」时，正在执行的子任务会被中断并返回失败状态。若批处理或故障收集器仅检查 `!detail.Status.Succeeded()`，会在停止瞬间狂刷错误日志甚至拉起错误恢复管线。
- **强制规范**：在任何循环体、子任务返回处及 `TaskerSink` 回调中，**第一优先级**检查 `sess.Stopping()` 或 `detail.Status.Cancelled()` / `detail.Entry == "MaaTaskerPostStop"`；一旦处于停止态，立即静默清理租约并退出。

---

## 二、MXU / Project Interface v2 宿主集成防坑指南

### 2.1 只读安装目录与可写数据目录物理分离（`PI_USER_DATA_DIR`）
- **根因**（源自 MaaEnd `86f8374e`）：macOS 下 `MXU.app` 要求与 `interface.json`、`maafw/`、`resource/` 并列，但用户配置与日志被 MXU 重定向至 `~/Library/Application Support/MXU/`；Windows 安装在受保护目录或覆盖升级时同理。
- **强制规范**：
  - 只读资产（`resource/`、`data/`、`locales/`、`maafw/`）一律经 `platform.InstallPath(...)` 读取。
  - 可写文件（`debug/diag.jsonl`、`debug/maasp.stderr.log`、镜头标定缓存、用户日常配置）一律经 `platform.UserDataPath(...)`（优先读取绝对路径环境变量 `PI_USER_DATA_DIR`）写入。

### 2.2 父进程孤儿自毁监控（`parentwatch`）与崩溃栈落盘
- **根因**（源自 MaaEnd `#3218` / `776fc7de`、`#2741`、`59ff6d90`）：当 MXU 前端异常崩溃或触发自动更新重启时，`MaaAgentServer` 可能一直阻塞在 IPC 等待上成为僵尸进程，锁死 `maafw/*.dll` 与日志文件导致更新失败。
- **强制规范**：
  - Agent 模式启动时必须挂载 `parentwatch`：Windows 使用 `OpenProcess(SYNCHRONIZE)` + `WaitForSingleObject(0)`（绝不单纯轮询 PID 数字以防 Windows PID 快速复用误判），Linux/macOS 检测 `os.Getppid() == 1` 或 `kill(ppid, 0) == ESRCH`，父进程消失后 1 秒内执行清理并 `os.Exit(0)`。
  - Windows 下启动即重定向 `STD_ERROR_HANDLE` 到 `<UserDataDir>/debug/maasp.stderr.log`，配合顶层 `recover()` 全协程栈转储，确保即便发生底层 panic 也有完整现场可查。

### 2.3 Web 前端 JSON 安全整数上限（`2^53 - 1`）
- **根因**（源自 MaaEnd `#7830` / `fea2086b`）：MXU 基于 Tauri + React/TypeScript（以及内置 Web UI），前端 `JSON.parse` / `JSON.stringify` 会将超过 `Number.MAX_SAFE_INTEGER`（`9007199254740991`）的 64 位整数（如 `math.MaxInt64 = 9223372036854775807`）舍入为 `9223372036854776000`（`2^63`），直接导致 Go `int64` 反序列化溢出报错。
- **强制规范**：`interface.json`、管线 `attach` / `custom_action_param` 与 CLI `--json` 信封中的任何“无限上限”哨兵值不得超过 `9007199254740991`（业务层优先使用 `0` 或显式枚举 `"all"` 表示不限次数）。

### 2.4 发布包扁平化根目录契约与 MirrorChyan 多平台规范
- **根因**：MXU 与 MirrorChyan 增量更新器默认在应用根目录查找 `interface.json`、`maafw/`、`resource/` 与 `agent/`。开发仓库将其收纳于 `assets/` 下便于源码管理，但打包发布时若不扁平化会出现 `{PROJECT_DIR}/..` 越界路径在不同宿主工作目录下解析不一致的问题。
- **强制规范**：
  - 源码仓保留 `assets/interface.json` 供本地开发调试；`scripts/bundle_release.py` 与 `tools/ifgen --release-dir` 在构建发布包时将 `assets/*` 扁平化铺入发布根目录，生成纯相对路径（`"child_exec": "agent/maasp"`、`"path": ["{PROJECT_DIR}/resource/base", ...]`），并剥离 `maafw/MaaNode*` 等无关绑定文件。

---

## 三、Windows / Unreal Engine 窗口、显示与多服（官服 / B服 / 国际服）陷阱

### 3.1 `AgentServer` 内严禁动态创建 Win32Controller 与前台租约纪律
- **根因**（源自 MaaSP `d338ba2`）：`MaaAgentServer` 动态库并未导出/实现 `MaaWin32ControllerCreate`；在 Agent 进程内尝试新建第二个 `Seize` 控制器会直接失败。
- **强制规范**：2D 常规点击全程复用宿主传入控制器的 `Win32-Background`（`FramePool` + `SendMessageWithCursorPos`），不抢占玩家鼠标焦点；3D 视角旋转、长按闪避（需 `_KEYEVENTF_SCANCODE` 扫描码注入 `VK_LSHIFT`）与拖拽滚动通过 `InputBus.WithForegroundLease` 获取重入式前台租约（`AttachThreadInput` + `SetForegroundWindow` + 进出双向 `HWND_NOTOPMOST` 清理 + 退出时 `PostInactive()` 并恢复原前台窗口句柄）。

### 3.2 Windows Auto-HDR 伪阳性识别与色调漂移
- **根因**（源自 MaaEnd `#7700` / `10ea5350`、`#7521` / `6362f7ab`）：开启 HDR 或 Windows Auto-HDR 会严重冲淡截图饱和度与亮度，导致咖啡工坊 HSV 配料匹配与小地图橙/红闪避光圈失效。但旧版 `DISPLAYCONFIG_GET_ADVANCED_COLOR_INFO.advancedColorEnabled` 在开启 Windows 自动色彩管理（ACM）的 SDR 显示器上也会返回 `1`；且注册表 `DirectXUserGlobalSettings` 中单应用 `AutoHDREnable=2096` 实为“显式关闭”（位掩码 `0x1 == 0`），误判会天天弹窗骚扰正常玩家。
- **强制规范**：`TaskerSink` 预检优先查询 Win11 24H2+ `GET_ADVANCED_COLOR_INFO_2`（`activeColorMode == HDR`），回退时要求 `advancedColorEnabled && !wideColorEnforced`；解析注册表 `AutoHDREnable` 时严格按位判断（`val & 0x1 == 0` 为显式关闭，`(val & 0x1 != 0) && (val & 0x1000 != 0)` 为显式开启），每会话最多告警一次。

### 3.3 隐藏启动器假帧、副屏异构 DPI 与透明桌宠遮挡
- **隐藏窗口定格帧**（源自 MaaEnd `#7994` / `4a6d2581`）：点击启动器「开始游戏」后启动器常最小化隐藏至托盘，此时 `PrintWindow` 仍返回点击前的最后一帧静态画面，纯视觉识别会误以为没点上而死循环超时。必须结合 `SP_WindowVisible`（`IsWindow` + `IsWindowVisible`）确认启动器已隐藏并切入等待游戏主窗口阶段。
- **副屏异构 DPI 与最小化 0×0 客户区**：唤醒启动器前若检测到 `IsIconic` 必须先 `ShowWindow(SW_RESTORE)`，并将其移动至主显示器工作区再截图点击，避免 Qt 启动器在副屏不同缩放倍率下出现 `PrintWindow` 坐标偏移；无活动显示器检测需枚举 `EnumDisplayDevicesW`（DP 显示器息屏时 `SM_CMONITORS` 不会归零）。
- **透明桌宠与锁定桌面歌词遮挡**（源自 MaaEnd `#7869` / `fa2cd51c`）：单纯检测顶层窗口矩形重叠会把全屏鼠标穿透桌宠误判为遮挡。预检采用 64×36 采样点 `WindowFromPoint` 命中测试（自动跳过 `WS_EX_TRANSPARENT` 穿透区域）配合 Z 序非穿透窗口检查。
- **高完整性提权启动 URL 污染**（源自 MaaEnd `#7891` / `cf45de2f`）：MXU 以管理员权限运行时，若直接调用 `Steam` / `Epic` URL 协议拉起外部平台启动器，高完整性令牌会传入其子进程导致 WebView2 组件报 `0x8007139F` 崩溃。外部协议 URL 一律复制 `explorer.exe` 中等完整性令牌降权拉起，或对本地路径使用 `ShellExecuteW`。
- **关闭启动器子进程残留**（源自 MaaEnd `#7565` / `653abb6f`）：关闭 Qt 启动器后，按父 PID + 进程创建时间校验并清理同目录下的 `QtWebEngineProcess.exe` 直系残留子进程；等待游戏启动阶段**绝不**主动 `OpenProcess` 读写游戏主进程内存/句柄，避免触碰反作弊敏感红线。

### 3.4 官服 / B服 / 国际服多渠道适配准则
- **渠道正交建模**：渠道差异收敛于 `L0` 客户端发现器（注册表卸载键、游戏目录旁 `PCGameSDK.dll` 等 SDK 特征文件、进程路径）与 `L2` 登录期弹窗分支（`sp://boot/bilibili_login`），**严禁**在 `L3` 日常、战斗、小游戏业务代码中散落 `if channel == "bilibili"`。
- **跨端与云游色彩宽容度**（源自 MaaEnd `#8040` / `261af40c`、`#7665` / `5884ee0f`）：
  - 云游戏或串流控制器因视频流压缩会产生轻微色偏与亮度衰减，相关阈值通过控制器附加资源覆盖层单独放宽，不污染本地原生 Win32 严谨阈值。
  - Android 环境下 Go 标准库默认 `time.Local == UTC`，跨端时间/每日 04:00 刷新计算必须做时区兜底修正。

---

## 四、业务安全红线与管线编写准则

1. **物理隔离付费与右上角 `+` 补体禁区**：
   - `1280×720` 基准空间下右上角 `280×65` 矩形为硬性安全红线，除经实机逐像素验证的右上 Home `(1179, 42)` 与小游戏退出 `X` `(1230, 40)` 显式声明 `allowRedline=true` 外，任何落入该区域的点击立即触发 `SAFETY_REDLINE_BLOCKED`（退出码 `4`）并终止任务。
   - 侦探通行证、商城与活动页签的识别 ROI 必须与「购买等级」「付费解锁」按钮保持物理间距，严禁无锚点盲点确认框中央。
2. **Ariadne 跨场景路由 + 管线领域内状态机分工**：
   - 跨场景进退（大世界 ↔ 邮件/产业/待办/通行证/活动/历练/悬赏/希尔伯特/咖啡工坊/红藤秘弈）一律以 `SP_AriadneGoto`（`max_hit: 1`, `fallback_on_failure: true`）为首选快速路由，同时在 `assets/resource/base/pipeline/` 中保留声明式节点链作为兜底。
   - `pre_wait_freezes` / `post_wait_freezes` 必须显式指定稳定 `target` ROI，禁止依赖上一跳易变的 `reco.box`；禁止在管线中使用无状态锚点的固定长 `sleep` 替代画面确认。
3. **语系覆盖层纯度（`RG-03`）**：
   - `assets/resource/{zh_cn,en_us}/pipeline/` 仅允许覆写 `recognition`、`focus`、`$comment`，严禁复制或分叉 `next`、`on_error`、`action`、`attach`；若 `base` 节点含 `roi`，语系覆盖层必须原样保留 `roi`。

### 1.6 回调内 `Tasker.PostStop()` 非阻塞铁律与外部停止屏障排空
- **根因**（实机 C++ `AsyncRunner` 验证）：`MaaTaskerPostStop` 除了原子置位 `need_to_stop_ = true` 外，还会向**同一个单线程 `Tasker` 队列**投递一条停止清理任务。若在 `CustomAction.Run` / `CustomRecognition.Run` 回调内部对 `tasker.PostStop()` 返回的 `*TaskJob` 同步调用 `.Wait()`，工作线程会等待自己先退出当前回调才能执行停止任务，引发 **100% 必现的自死锁**。同时，在停止清理任务于队列上真正执行完之前，紧接着从外部投递的下一个 `PostTask` 可能撞上尚未复位的停止标志。
- **强制规范**：
  1. 在回调上下文（`Session.ctx != nil`）触发安全红线紧急熔断时，`Session.PostStop()` 只调用 `s.tasker.PostStop()` 置位停止标志并立即从回调返回 `false`，**严禁**在回调内调用 `job.Wait()`。
  2. 外部宿主在复用同一个 `*maa.Tasker` 连续发起下一轮任务前，若上一轮曾触发红线熔断，须在回调外调用 `tasker.PostStop().Wait()` 排空停止屏障。

### 1.7 PI v2 `node.attach` 与 `CustomActionParam` 优先级合并规范
- **根因**：MXU / Project Interface v2 的用户选项（`option[*].cases[*].pipeline_override`）大量通过覆写管线节点的 `"attach": {...}` 传递运行时参数（如副本 ID、难度、最大轮次、`dry_run`），而非全部塞入 `"custom_action_param"`。若 `CustomAction` 仅解析 `arg.CustomActionParam`，会导致玩家在 GUI 中调整的选项被静默忽略。
- **强制规范**：所有接收可配参数的 `CustomAction` 统一调用 `sess.DecodeActionParams(arg, &params)`，严格按 **`DefaultParams() -> ctx.GetNodeJSON(arg.CurrentTaskName).attach -> arg.CustomActionParam`** 三层优先级递增合并，既保留未覆写字段的默认值，又保证 MXU GUI 选项与显式动作参数 100% 生效。
