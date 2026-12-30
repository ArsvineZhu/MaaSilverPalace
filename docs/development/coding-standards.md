# MaaSilverPalace 编码规范

本规范涵盖 **Pipeline JSONC**、**ProjectInterface V2（`assets/interface.json` + `assets/tasks/`）** 与 **Go / C++20 `sp_native` Agent** 三层权威编码约定。

> 核心原则：**Pipeline 管流程，Go/C++ 管难点。** 2D 界面跳转与结算流程完整暴露在 Pipeline 节点图中，Go/C++ 仅承担 3C 空间导航、高频实时战斗、音画预警与算法求解。

---

## 1. Pipeline JSONC 规范

### 1.1 基准分辨率与识别-操作-再识别

- **基准分辨率 `1280×720`**：所有 `roi`、`target`、`box` 与模板图均基于 `1280×720` 采集与测量；采集模板前须关闭 Windows Auto-HDR 与显卡滤镜。
- **识别 → 操作 → 再识别**：每步操作必须依赖真实识别结果，并在操作后由下一个识别节点确认画面变化；严禁识别首页一次后连续硬延迟盲点。
- **实证测量**：所有 `expected`、坐标、`roi` 与阈值必须来自真实截图或运行时调试流（`PI_USER_DATA_DIR/debug/` 或 PR 附件），严禁凭空猜测。

### 1.2 JSONC 注释与描述字段

- Pipeline 文件采用 **JSONC**（支持 `//` 行注释与行内说明），便于在编辑器中就地解释设计意图。
- 节点说明字段使用 **`"desc"`** 或 **`"_desc"`**；**禁止**使用非协议字段 `"doc"`。
- 关键里程碑节点可挂载简洁中文 `"focus"`；普通辅助/跳转节点无需冗余 `focus`。

### 1.3 `next` 轮询、`wait_freezes` 与消除默认慢轮询

- **用 `next` 轮询替代大额 `post_delay`**：禁止用 `1500~4500ms` 盲等换稳定性；应通过下一识别节点或 `[JumpBack]` 加载等待节点自然承接切换。
- **禁止用 `DirectHit` 破坏轮询**：不要在动作后的 `next` 末尾塞入 `DirectHit` 抢跑；优先用 `And` / `Or` 组合识别替代无意义的 `DirectHit + DoNothing` 套壳。
- **禁止用 `max_hit` / `on_error` 掩盖识别失败**：先修根因（ROI 偏移、弹窗未覆盖、阈值过严），仅在确需防重入（如 `__ScenePrivateClaimMonthlyCard` 的 `max_hit: 1, pre_delay: 1200`）时使用 `max_hit`。
- **`wait_freezes` 显式指定 `target`**：`pre_wait_freezes` 必须显式写明稳定 `target` 区域（默认退回 `reco.box` 会退化为纯延迟，`DirectHit`/`inverse: true` 会被静默跳过）；禁止在 `DoNothing` 节点上挂 `post_wait_freezes`。
- **显式清零协议默认延迟**：纯识别或高频过渡节点建议显式写 `rate_limit: 0`、`pre_delay: 0`、`post_delay: 0`，避免 MaaFramework 默认的 `1000ms + 200ms + 200ms` 慢轮询。

### 1.4 复用公共场景与中断节点

新增或修改流程时优先复用以下公共门面，避免各业务重复实现回城、关弹窗与安全拦截：

| 文件                             | 公共节点                                                                                                                                                                           | 用途                                                                 |
| :------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------- |
| `Interface/Scene.json`           | `Interface_Scene_MainWorld`、`Interface_Scene_EscMenuPage1`、`Interface_Scene_EscMenuPage2`、`Interface_Scene_Todo`                                                                | 公共场景入口与检测                                                   |
| `Interface/InScene.json`         | `Interface_InScene_Interrupts`                                                                                                                                                     | 场景内通用中断（弹窗、加载等）挂载点                                 |
| `SceneManager/SceneCommon.json`  | `Action_ReturnFalse`、`Scene_RedlineGuard`、`__ScenePrivateClaimMonthlyCard`、`__ScenePrivateConfirmScarletGambitIntro`、`__ScenePrivateDismissPopup`、`__ScenePrivateWaitLoading` | 失败汇聚（自定义动作返回 false）、语义付费/抽卡红线与私有恢复动作 |
| `navigation/scene/scene.json` 等 | `Scene_MainWorld`、`Scene_MenuPage1`、`Scene_MenuPage2`、`Scene_TodoMenu`、`Scene_AnyEnterWorld`、`Popup_Dismiss`、`Scene_PressEsc`、`Scene_Page1Ready` | 核心声明式场景流转与全局基础锚点（0 引用节点由 `pipelines/dag` 机械拦截） |

- **`Action_ReturnFalse` 失败诚实性**：`on_error` 绝不得把任务失败吞回主循环假报成功；致命兜底路径必须走 `Action_ReturnFalse` 保留任务失败状态。
- **`Scene_RedlineGuard` 语义红线**：安全边界为**不付费、不抽卡**（匹配 `哲人石`、`哲石炼取`、`礼包中心`、`破幕1次/10次`、`¥/￥` 等语义关键词），不设右上角像素坐标封禁，保证剧情「跳过」、主页、关闭按钮正常可用。

### 1.5 多语系 OCR 与叠加层

- **英文宽松正则**：英文标题常为全大写且 OCR 词间空格不稳定（`ppocr_v6/small` 的 `keys.txt` 不含 ASCII 空格），统一使用 `(?i)` 开头，词间写 `\\s*`（如 `"(?i)Bounty\\s*Records"`），标点用 `.?` 容错。
- **可选覆盖层**：通用几何与流程放 `assets/resource/base/pipeline/`；`en_us`、`resource_adb` 等叠加层仅按需覆写存在差异的节点，并保持与 `base` 一致的 `roi`（多语系文本变长优先使用 `roi_offset: [dx, dy, dw, dh]`，其中 `dw` 为宽度增量）。
- **格式化**：提交前运行 `pnpm format`（Prettier + `@nekosu/prettier-plugin-maafw-sort`），保持字段与键序规范。

---

## 2. ProjectInterface V2 规范（`assets/interface.json` + `assets/tasks/**/*.json`）

- **纯手写唯一真源**：`assets/interface.json` 与 `assets/tasks/**/*.json` 由人工直接维护，通过 `pnpm check`（`maa-tools check`）与 `pnpm check:schema`（`uv run python tools/validate_schema.py`）校验，禁止引入自研代码生成器。
- **任务文件纯 ASCII**：`assets/tasks/**/*.json` 的文件名与结构键保持纯 ASCII；显示文本统一走 `$` 前缀国际化键，并在 `assets/locales/interface/zh_cn.json` 与 `assets/locales/interface/en_us.json` 保持键集对等。
- **顶层选项 `<= 5`（级联展开）**：每个任务最多暴露 5 个顶层选项，低频参数通过 `cases[].option` 级联展开或折叠到「高级设置」开关下。
- **诚实控制器声明**：
  - 所有 6 个涉及 3D 视角/移动的任务（如 `CombatStamina`、`RunBounties`、`RunHilbert`、`PrologueAssist` 及 3D 场馆导航）**仅声明前台控制器**（`Win32-Front` 等）。
  - 后台 `SendMessageWithWindowPos`（`Win32-Background`）**仅**挂载在经实证为纯 2D 的任务上。
- **原生键位绑定（`setting/Keymap.json`）**：使用 PI v2 原生 `"type": "hotkey"` 声明键位，覆盖 `assets/resource/base/pipeline/Interface/AutoFight.json` 中 17 个 Pipeline v2 `ClickKey` 目标节点（`__AutoFightActionSkill`、`__AutoFightActionUlt`、`__AutoFightActionDodge`、`__AutoFightActionInteract`、`__AutoFightActionSwitch1..4`、`__NavActionMoveForward`、`__NavActionMoveBackward`、`__NavActionMoveLeft`、`__NavActionMoveRight`、`__NavActionInteract`、`__NavActionSprint`、`__NavActionMount`、`__NavActionMap`、`__NavActionJump`）。
- **零默认消耗**：涉及体力、空闲行程、礼物或银币消耗的任务与补充开关必须默认关闭（`default_check: false` / `"none"`）。
- **JSON 安全整数**：传递给前端或 CLI 的整数不得超过 `Number.MAX_SAFE_INTEGER`（`2^53 - 1 = 9007199254740991`）。

---

## 3. Go Agent 与 C++20 `sp_native` 规范

### 3.1 接口断言与双端注册

- 每个 Custom 组件必须在其定义文件中添加编译期断言：

  ```go
  var _ maa.CustomActionRunner      = (*MyAction)(nil)
  var _ maa.CustomRecognitionRunner = (*MyRecog)(nil)
  ```

- 新增或重命名 Custom 组件时必须**双处同步注册**：
  1. `internal/host/runtime.go`（同时服务 `Resource` 与 `AgentServer`）；
  2. `tools/schema/custom.action.schema.json` 或 `tools/schema/custom.recognition.schema.json`。
- 参数解析统一使用 `sess.DecodeActionParams(arg, &params)`，按 `DefaultParams() -> node.attach -> arg.CustomActionParam` 三层优先级合并。

### 3.2 借用句柄、帧缓冲与并发铁律

- **单次借用 `platform.Session`**：每个回调入口构造 `platform.NewSession(...)`；全仓仅允许 `internal/platform/session.go` 调用 `GetController()` / `GetResource()`（`AG-03`）。严禁将 `*maa.Context` 或借用句柄保存到结构体或全局变量。
- **跨帧对比必须拷贝**：`Session.Capture()` 复用底层 `*image.RGBA` 缓冲；需要跨下一次抓帧保留的画面或区域必须调用 `CloneRGBA` / `CloneROI`。
- **禁止回调内裸起 `go func()`**：`vision`、`c3`、`ariadne`、`domain/*` 严禁裸起 goroutine 并发访问 Agent IPC（`AG-04`），防止 `Transceiver` 响应包错位死锁。
- **停止态优先**：循环与回调内优先检查 `sess.Stopping()`；回调内触发熔断时调用非阻塞 `sess.PostStop()` 后直接返回 `false`，严禁在回调内 `.Wait()`。

### 3.3 键位、输入、遥测与 C++20 RAII

- **键位解析**：所有 Go 3C/战斗逻辑统一通过 `c3.ResolveLayout(sess)` 读取 PI v2 `Keymap.json` 覆盖后的 VK 键位，禁止硬编码按键。
- **输入归属清理**：通过 `InputBus` 跟踪当前动作持有的键鼠；失焦或退出时仅调用 `ReleaseOwned()` 释放自身按下的键，严禁盲广播抬起键位。
- **结构化日志与用户提示**：生产代码（非 CLI）禁止 `fmt.Print*` / `log.*`（`AG-06`），统一使用 `diag.Emit(domain, event, fields)` 写入 `diag.jsonl`。
- **C++20 `sp_native` 生命周期**：所有原生资源使用 RAII 封装，跨 FFI 句柄在 Go 侧由 `sync.RWMutex` 保护生命周期（如 `SilverCueHandle`），音频/抓帧线程在停止或析构时必须确定性 join，严禁泄露或跨生命周期悬垂引用。

### 3.4 目录组织、文件体量与测试归口硬约束（`AG-07` / `AG-08`）

- **入口/组合根只做装配，不做业务**：`cmd/**/*.go` 单文件硬上限 `<= 200` 行；`scripts/*.py` 作为 CLI 入口保持薄封装，校验/打包核心按职责拆分至 `tools/` 子包目录。
- **生产文件单职责与行数上限（`AG-08`）**：`internal/**/*.go` 生产源码单文件硬上限 **`<= 500` 行**（推荐 `150~350` 行）；同一包职责分化时必须按职责拆分文件或建立子目录，严禁继续往单文件追加补丁膨胀体量。
- **测试目录隔离（`AG-07`）**：严禁在 `internal/` 与 `cmd/` 下存放 `*_test.go`；所有单元测试按包对应放入 `tests/unit/`，跨模块与 C++ 引擎回放放入 `tests/integration/`，文件名必须反映业务语义（严禁 `fixwave`、`track_b`、`trackc_*` 等历史批次命名）。
- **死代码与资源闭环**：Go 侧由 `deadcode -test ./...` + `golangci-lint`（含 `unused`/`nolintlint`/`gosec`/`modernize`/`bodyclose`）+ `go mod tidy -diff` 机械把关；Pipeline 侧由 `maa-tools check` + `pipelines/dag`（全图可达、0 引用死节点、模板图 0 引用、v1 禁令、`post_delay >= 1500ms` 禁令）机械把关。

---

## 4. 提交信息规范

统一使用中文摘要：`<type>(<scope>): <中文摘要>`（`type` 取 `feat`、`fix`、`refactor`、`perf`、`docs`、`test`、`chore`）。
