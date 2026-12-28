# MaaSilverPalace 工程实战手册与配方

本手册汇总 **FFI / 句柄安全**、**Windows OS 陷阱**、**核心算子性能画像** 与 **新增 L3 业务域端到端配方**。

---

## 1. FFI 与句柄生命周期安全

1. **单次借用 `GetController()` / `GetResource()` 防 UAF（`AG-03`）**：
   - 在 `maa-framework-go/v4` 的 `AgentServer` 回调中，重复调用 `tasker.GetController()` 或 `tasker.GetResource()` 会跨 IPC 销毁前序封装指针，引发随机 Use-After-Free 崩溃。
   - 统一在每个回调入口调用 `platform.NewSession(...)`，由 `Session` 单次获取并向下传递。借用视图严禁缓存到全局变量或后台 goroutine。
2. **`ipcMu` 严格串行化与禁止裸 `go func()`（`AG-04`）**：
   - MaaFramework `Transceiver::send_and_recv_impl` 非并发安全。经 `Session` 发出的 `Stopping()`、`Capture()`、`RunRecognitionDirect()` 与输入动作均由 `ipcMu` 串行保护，且回调内严禁对 `PostStop()` 调用 `.Wait()`（会造成单线程队列自死锁）。
3. **跨帧图像拷贝（`CloneRGBA` / `CloneROI`）**：
   - `Session.Capture()` 使用 `CacheImageInto` 原地复用 `1280×720×4`（`3.69 MB`）帧缓冲以消除 25 Hz 下 ~90 MB/s 的 GC 抖动。凡需跨下一次抓帧留存对比的图像（如卡牌高亮对比、位移差分），必须显式调用 `CloneRGBA` 或 `CloneROI`。
4. **C++20 `sp_native` FFI 生命周期**：
   - Go 侧 `platform.SilverCueHandle` 以 `sync.RWMutex` 保护原生句柄，确保 `Close()` 与 `PushPCM`/`PushRGBA`/`PopEvents` 不会发生竞态释放。
   - 原生侧 `sp_native` 通过 `capture_mu_` 保护采集状态，WASAPI Process Loopback COM 激活采用引用计数管理，且音频线程在停止或析构时确定性 join。

---

## 2. Windows OS 常见陷阱与防坑

1. **`GetForegroundWindow` 零回调检测**：
   - 前台状态与窗口枚举优先直接调用 `GetForegroundWindow` 等无回调 API，规避 Go `syscall.NewCallback` 全局 `2000` 槽位上限耗尽导致的运行期 panic。
2. **`SendMessageWithWindowPos` vs `Seize`**：
   - 实证表明《白银之城》`UnrealWindow` 下纯 2D 点击可使用后台 `SendMessageWithWindowPos`（不抢焦点）；涉及 3D 视角伺服与扫描码闪避/移动的 6 个任务必须使用前台控制器（`Seize` / `InputBus` 前台租约）。
   - 失焦、停止或异常退出时，`InputBus.ReleaseOwned()` 仅释放本动作自己按下的键位，禁止盲发全键抬起广播。
3. **Auto-HDR 位掩码精准识别**：
   - 预检优先查询 Win11 24H2+ `GET_ADVANCED_COLOR_INFO_2`；解析注册表 `AutoHDREnable` 时按位掩码判定（`val & 0x1 == 0` 为显式关闭，`(val & 0x1 != 0) && (val & 0x1000 != 0)` 为显式开启），避免 SDR + ACM 误报。
4. **`64×36` `WindowFromPoint` 遮挡预检**：
   - 采用 `64×36` 采样网格执行 `WindowFromPoint` 命中测试（自动跳过 `WS_EX_TRANSPARENT` 鼠标穿透桌宠/桌面歌词），只对真实非穿透遮挡告警。
5. **`parentwatch` 孤儿自毁**：
   - Agent 启动后挂载 `parentwatch`（Windows 使用 `OpenProcess(SYNCHRONIZE)` + `WaitForSingleObject(0)` 而非纯 PID 轮询），宿主崩溃或更新退出后 1 秒内自毁，避免锁死动态库文件。
6. **`LocalStateStore` 陈旧锁恢复**：
   - `<PI_USER_DATA_DIR>/state/local_state.json` 使用原子写入 + 文件锁保护；加锁时依据锁文件内记录的 PID 存活性与 TTL 判断是否为崩溃残留的陈旧锁并安全接管。

---

## 3. 性能画像（`1280×720` 基准）

| 组件 / 算子                          | 后端 / 机制                    | 典型延迟 / 指标         | 说明与工程约束                                                           |
| :----------------------------------- | :----------------------------- | :---------------------- | :----------------------------------------------------------------------- |
| `Session.Capture` (`CacheImageInto`) | `purego` 原地缓冲复用          | `< 0.4 ms`              | 避免高频循环下 ~90 MB/s 堆分配                                           |
| `ppocr_v6/small`（单局部小 ROI）     | MaaFW ONNX (CPU)               | `p50 ~70 ms`            | 小 ROI 串行识别优于 GPU 派发开销                                         |
| `ppocr_v6/small`（全帧 / 多行合批）  | MaaFW ONNX (DirectML)          | `p50 ~400 ms`           | 适用于商店词条、大面板多行文本合批后按坐标反拆                           |
| `LocateMinimapLCN`                   | C++20 `sp_native` LCN 金字塔   | `~5.9 ms`               | 4 槽 LRU 底图 LCN 缓存 + 粗到精搜索与亚像素峰值细化                      |
| `SilverCue` 音画融合预警             | C++20 `sp_native` + WASAPI     | `5 ms` 帧跳（240 样本） | 与 `SilverCueKit` 数学对齐，实测音画融合 `AV=62/62`                      |
| `ExitGuard` 战斗退出检查             | Go `internal/c3/exit_guard.go` | `5 s` HUD 活跃期节流    | 活跃战斗期每 `5 s` 触发一次退战 OCR；HUD 隐藏时立即检 `pause_exit_nodes` |

优化铁律：**高频循环零 OCR**（战斗/咖啡/小地图均由 Go/C++ 像素或音频算子驱动）；Ariadne 先扫已知局部小锚点，未命中且非黑屏才回退全屏扫描。

---

## 4. 配方：端到端新增一个 L3 业务域 / 任务

1. **定义任务与选项（`assets/tasks/<Name>.json`）**：
   - 使用纯 ASCII 文件名与键名，顶层选项不超过 `5` 个（低频选项通过 `cases[].option` 级联）。
   - 仅纯 2D 任务挂载 `Win32-Background`，3D 视角/移动任务仅声明前台控制器。
2. **注册到 `assets/interface.json` `import[]`**：
   - 在 `assets/interface.json` 的 `import` 数组中引入 `tasks/<Name>.json`，无需任何代码生成器。
3. **补齐双语 i18n 文案**：
   - 在 `assets/locales/interface/zh_cn.json` 与 `assets/locales/interface/en_us.json` 同步添加 `$` 前缀显示键。
4. **编写声明式管线（`assets/resource/base/pipeline/domains/<domain>/`）**：
   - 复用 `Interface_Scene_*`、`Interface_InScene_Interrupts`、`Scene_EnsureMainWorld` 与 `Action_ReturnFalse`。
   - 节点说明写 `"desc"`（禁止 `"doc"`），英文 OCR 使用 `(?i)...\\s*`。
5. **（可选）添加 Go Custom 组件（`internal/domain/<domain>/`）**：
   - 遵守 `AG-01`（零兄弟域导入）与 `AG-02..04, AG-06`；添加编译期接口断言与 `platform.NewSession(...)`。
   - **双处同步注册**：`internal/host/runtime.go` + `tools/schema/custom.{action,recognition}.schema.json`。
6. **无窗口 `CustomController` 回归测试与校验**：
   - 编写内存帧 `maa.NewCustomController` 测试驱动真实 C++ 管线引擎与回退链路（无需真实游戏窗口）。
   - 执行 `npm run format && npm run check && npm run check:schema && uv run python scripts/verify_repo.py --dev`。
