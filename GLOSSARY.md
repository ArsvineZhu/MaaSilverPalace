# MaaSilverPalace 术语表

| 术语 | Go 包 / 代码符号 | 定义 |
| --- | --- | --- |
| 统一契约与错误码 | `internal/contract` (`Fault`, `ErrorCode`, `Rect`) | L0 零依赖基础契约，定义 `1280×720` 基准几何、`Anchor` 多宽比投影枚举、安全整数上限 `MaxSafeJSONInt`（`2^53 - 1`）与退出码映射（`0`/`1`/`2`/`4`）。 |
| 配置单一真相源 | `config/registry.toml` → `internal/config` | 全部视口红线、3C 伺服、Ariadne 代价、预检网格与多渠道（`official_cn`/`bilibili_cn`/`global`）参数的唯一真源，经 `tools/configgen` 生成强类型快照。 |
| 借用句柄会话 | `platform.Session` (`internal/platform/session.go`) | L0 对 MaaFramework 回调 `*maa.Context` 的唯一安全封装：单次获取 `GetController()`（杜绝 UAF）、`ipcMu` 严格串行化 IPC 调用、`CacheImageInto` 零拷贝帧复用及右上角 `+` 红线硬拦截。 |
| 读写目录物理分离 | `platform.Paths` (`InstallDir` / `PI_USER_DATA_DIR`) | 只读资产从安装目录读取，一切日志、JSONL 诊断流、镜头标定缓存与用户档案写入 `PI_USER_DATA_DIR`（`UserDataDir`）。 |
| 输入总线与前台租约 | `platform.InputBus` / `WithForegroundLease` | L0 唯一输入协调器；常规 2D 交互走后台 `SendMessageWithCursorPos`，仅在 3D 视角伺服/扫描码闪避/拖拽期间借用前台焦点并在退出时清除置顶、调用 `PostInactive()`。 |
| Go 视觉原语引擎 | `vision.Engine` (`internal/vision`) | L1 视觉门面：内置积分图 `TM_CCOEFF_NORMED` 掩码模板匹配、`18×8` HSV 直方图相关性、8-连通域 BFS、`32×18` 帧指纹与 NFKD 双语 OCR 归一化（`LocaleChain`）。 |
| 3C 运动与战斗内核 | `internal/c3` (`CameraServo`, `CombatKernel`) | L1 三维移动、小地图北向视锥伺服、世界菱形信标追踪（`WorldMarkerHomingSkill`）与 25 Hz 有界竞技场简化战斗循环（含橙/红光圈闪避与抓钩 QTE）。 |
| Ariadne 跨场景路由 | `ariadne.Router` (`internal/ariadne`) | L2 状态与空间统一导航器，基于 `sp://<area>/<node>[@spot]` URI 与加权 Dijkstra 规划 2D 优先路径（含 `sp://boot/bilibili_login` 登录分支），向管线暴露 `SP_AriadneGoto`。 |
| 9 页签设置守卫 | `ariadne.SettingsGuard` | 进战前自动快照并将战斗模式切为「简化模式」、小地图切为「锁定北向」，任务结束或中断时无条件还原玩家原始设置。 |
| L3 隔离业务域 | `internal/domain/{bounties,coffeehouse,combat,dailies,gifting,hilbert,scarletgambit,tradeport}` | 彼此零交叉导入（`AG-01`）的业务包，分别承载日常编排、历练战斗、悬赏缉录、希尔伯特旅馆、同谋赠礼、银河商港、咖啡工坊与红藤秘弈策略求解器。 |
| PI v2.13 确定性编译器 | `internal/catalog` + `tools/ifgen` | 将单一能力目录编译为仓库开发态 `assets/interface.json`（`{PROJECT_DIR}/../agent/maasp`）与发布包扁平态 `interface.json`（`agent/maasp`）。 |
| 预检监听器 | `host.PreflightTaskerSink` (`internal/host/sinks.go`) | L4 `TaskerSink` 钩子：在任务启动时执行防休眠锁、Windows Auto-HDR 位掩码检测与 64×36 `WindowFromPoint` 非穿透窗口遮挡率告警。 |
| 编译器级架构门禁 | `tools/archgate` (`AG-01`..`AG-04`, `AG-06`) | 基于 `go/packages` + `go/types` + `go/ast` 的静态检查器，在编译期阻断跨层逆向导入、兄弟域耦合、裸 `GetController()`、回调内 `go func()` 与非结构化标准输出日志。 |
| 资源治理门禁 | `scripts/resgate.py` (`RG-01`..`RG-04`) | 校验单一资源根、管线分组目录与节点前缀、`assets/interface.json` 完整性及同层去重与模板/节点引用完整性。 |
