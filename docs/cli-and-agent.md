# `maasp` CLI、原生启动器与无头调试指南

桌面玩家请直接使用 [README.md](../README.md) 中的 `MaaSilverPalace(.exe)` 图形界面启动器。本仓库所有运行时逻辑均打包为两个纯 Go 原生二进制（`CGO_ENABLED=0` 零 Python 依赖）：
- **`maasp`（`cmd/maasp` + `internal/cli`）**：统一后端二进制，同时承担 MXU `AgentServer` IPC 守护、PI v2.7+ 多服启动 `Pretask` 与 `gh` 风格开发者命令行调试。
- **`MaaSilverPalace`（`cmd/launcher`）**：桌面便携版与在线引导包的原生启动器，负责运行环境完整性自检、并发测速拉取依赖并拉起 MXU 图形界面。

---

## 1. 编译、退出码与环境变量

### 1.1 本地编译与直接运行

```bash
# 编译本地二进制（Windows 下建议后缀加 .exe）
CGO_ENABLED=0 go build -o dist/bin/maasp ./cmd/maasp
CGO_ENABLED=0 go build -o dist/bin/MaaSilverPalace ./cmd/launcher

# 开发期也可直接用 go run 执行
go run ./cmd/maasp --help
go run ./cmd/maasp --version
```

### 1.2 统一 JSON 输出信封与退出码契约

所有 `maasp` CLI 子命令均支持 `--json`，输出统一的 `contract.Envelope` 结构化信封：

```json
{
  "ok": true,
  "command": "combat.list",
  "build": "dev-local",
  "exit_code": 0,
  "data": { ... }
}
```

失败时额外返回 `"error_code"`（如 `SAFETY_REDLINE_BLOCKED`、`UIPI_PERMISSION_DENIED`、`WINDOW_NOT_FOUND`、`CONFIG_INVALID`）与 `"error"` 详情。

| 退出码 | 常量 | 触发场景与处理 |
| :---: | :--- | :--- |
| **`0`** | `ExitOK` | 执行成功；或在 `MaaSilverPalace --check` 中表示运行库完备 |
| **`1`** | `ExitRuntime` | 运行时失败（窗口未找到、识别/导航超时、引导下载/解压错误等） |
| **`2`** | `ExitUsage` | CLI 参数错误、配置解析失败或任务被用户取消 |
| **`3`** | `ExitMissingRuntime` | 仅 `MaaSilverPalace --check` 使用，表示缺少 `interface.json`/`maasp`/`maafw`/OCR 模型 |
| **`4`** | `ExitRedline` | **安全红线或 UIPI 提权拦截**：未传入 `--allow-*` 消耗授权、触碰右上角付费/补体禁区，或 Windows 未以管理员身份运行（`UIPI_PERMISSION_DENIED`） |

### 1.3 核心环境变量

| 环境变量 | 作用与说明 |
| :--- | :--- |
| **`PI_USER_DATA_DIR`** | **可写用户数据根目录**（必须是绝对路径）。未设置时回落至安装目录。所有日志（`debug/diag.jsonl`、`debug/maafw.log`、`debug/maasp.stderr.log`）、镜头标定缓存（`config/c3_calibration.json`）与本地覆写配置均读写此目录，实现与只读安装目录的物理隔离。 |
| **`MAAFW_BINARY_PATH`** | `MaaFramework` 动态库（`MaaFramework.dll` / `libMaaFramework.so` / `libMaaFramework.dylib`）所在目录的绝对路径；未设置时默认 `<InstallDir>/maafw`。 |
| **`MAASP_DISABLE_OS_INPUT`** | 设为 `1` 时禁用所有真实 Win32 前台键鼠/扫描码/焦点抢占注入（单测与无头 CI 默认启用）。 |
| **`MAASP_DISABLE_GAMEPAD`** | 设为 `1` 时强制禁用 `ViGEmBus` 虚拟手柄探测。 |
| **`PI_CLIENT_LANGUAGE`** / **`PI_RESOURCE`** / **`PI_CONTROLLER`** | 由 MXU（Project Interface v2.11+）在拉起 Agent 时自动注入，分别传递当前客户端语系、激活的资源包路径及控制器类型元数据。 |

---

## 2. `maasp` 的三种运行形态

### 2.1 MXU / PI v2.13 `AgentServer` IPC 守护模式

```bash
maasp <socket_id>
# 或显式指定子命令：
maasp agent <socket_id>
```

当 MXU 启动任务时会自动以 `<socket_id>` 单参数拉起 `agent/maasp`。启动后立即：
1. 挂载 `parentwatch`（父进程异常退出后 1 秒内自毁清理，防止锁死 `maafw` 文件）；
2. 在 Windows 下将标准错误重定向至 `<UserDataDir>/debug/maasp.stderr.log`，并捕获顶层 panic 写入全协程栈；
3. 向 `AgentServer` 注册全部 `CustomRecognition`（7 个）与 `CustomAction`（17 个）及 `PreflightTaskerSink` 预检守卫（Auto-HDR 与窗口遮挡检测）。

### 2.2 PI v2.7+ 多服启动 `Pretask` 模式

由 `assets/interface.json` 中的 `LaunchGamePC` Pretask 调用，也可手动调试：

```bash
maasp --pretask LaunchGamePC '{"StartGame_Channel":"auto","Pretask_Mode":"launch_launcher","dry_run":true}'
```

- **渠道参数**（`StartGame_Channel` 或 `channel`）：`official_cn`（官服）、`bilibili_cn`（B 服，自动识别 `PCGameSDK.dll` 与 `Silver Palace BiliBili` 目录）、`global`（国际服，兼容 `白银之城Global` 与版本号子目录）或 `auto`。
- **启动模式**（`Pretask_Mode` / `StartGame_LaunchMode` / `mode`）：`launch_launcher`（`via_launcher`）、`launch_client`（`launch_if_needed`）、`attach_existing`、`check_only`。
- **Windows 行为**：检测未提权时立即返回退出码 `4`；遇到系统托盘最小化的 Qt 启动器会通过 `ShellExecuteW` 唤醒并移回主显示器消除异构 DPI 缩放偏移后点击「开始游戏」；外部协议 URL 则通过 `explorer.exe` 中等完整性令牌降权拉起。

### 2.3 独立命令行调试模式（`gh` 风格）

> **安全红线默认保护**：所有涉及体力、空闲行程、背包礼物或银币消耗的命令，未加 `--dry-run` 且未显式传递对应 `--allow-*` 授权标志时，会直接以**退出码 `4`** 阻断。

#### 日常例程（`daily`）

```bash
maasp daily inspect --json                                             # 查看内置任务列表与红线默认值
maasp daily init-profile config/daily_profile.json --overwrite --json  # 生成默认日常编排档案
maasp daily plan --tasks mail,estate,todo,pass --return-world --json   # 仅编排不注入输入（默认 dry-run）
maasp daily run --profile config/daily_profile.json --dry-run --json   # 验证日常档案执行计划
# 如需在日常编排中包含体力任务，须额外传入 --allow-stamina
```

#### 游戏发现与拓扑路由（`game`）

```bash
maasp game observe --channel auto --json                               # 探测运行中窗口、提权态与安装目录（official_cn / bilibili_cn / global）
maasp game launch --channel bilibili_cn --mode check_only --json       # 支持 attach_existing | launch_if_needed | via_launcher | check_only
maasp game goto sp://world/idle --dry-run --json                       # Ariadne 拓扑最短路规划（支持简写：world/scarlet-gambit/coffeehouse/mail/estate/todo/pass/events/trials）
maasp game close --channel official_cn --close-launcher --dry-run --json
```

#### 小游戏（`minigame`，默认零空闲行程保护）

```bash
maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run --json # 别名 sg
maasp minigame coffeehouse --stage 1 --runs 1 --dry-run --json         # 别名 coffee

# 若需领奖（消耗空闲行程），必须显式附加 --allow-free-time（否则退出码 4）
maasp minigame scarlet-gambit --difficulty 4 --runs 1 --claim-rewards --allow-free-time --json
maasp minigame coffeehouse --stage 7 --runs 1 --claim-rewards --allow-free-time --json
```

#### 战斗、悬赏与希尔伯特旅馆（`combat`）

```bash
maasp combat list --json                                               # 列出全部 5 大分类 24 座精力副本
maasp combat run --category daily_prep --stage fund_raising --dry-run --json
maasp combat run --category equipment_prep --stage wolf_king_hunt --max-runs 3 --reward-multiplier 1 --main-dps-slot 1 --min-reserve 0 --allow-stamina --json
maasp combat bounties --small-only --max-bounties 1 --dry-run --json   # 校验悬赏资源与参数
maasp combat hilbert --tier 1 --difficulty 1 --max-rooms 8 --dry-run --json
```

#### 每日发报、同谋赠礼、里程碑与银河商港

```bash
maasp newspaper --strategy auto_synergy --dry-run --json               # strategy: auto_synergy | quick_fill
maasp gifting --count 1 --tier prefer_liked --target any_liked --dry-run --json
maasp gifting --count 1 --tier prefer_liked --target ashley --allow-gifts --json
maasp milestones --exploration --stage-plan --achievements --dry-run --json
maasp tradeport --items reactor_crystals,keys --min-reserve 100000 --dry-run --json
maasp tradeport --items reactor_crystals,keys --min-reserve 100000 --allow-silver --json
```

#### 开发者实机直连与诊断工具（`dev`）

```bash
# 1. 对运行中的游戏窗口抓取一张 1280×720 归一化无损 PNG（用于测量 ROI 与截取模板）
maasp dev snap --channel official_cn --out debug/snap.png --json

# 1b. 同步录制游戏画面帧序列（20fps JPEG）与 WASAPI Process Loopback 48kHz 进程单声道音频（用于战斗音画预警标定）
maasp dev capture-av --out-dir debug/combat_av --duration 20s --fps 20 --channel official_cn --json

# 2. 不经过 MXU，直接在本地加载 base + locale 资源与全部 Custom 组件执行任意 Pipeline 节点
maasp dev run-task --entry SP_ClaimMail --locale zh_cn --channel official_cn --timeout 180s --snap debug/after.png --json
maasp dev run-task --entry SP_Run_Coffeehouse --override '{"SP_Coffee_PlayMatch":{"attach":{"runs":1,"claim_rewards":false}}}' --json
maasp dev run-task --entry SP_RunHilbert --override-file debug/override.json --user-dir dist/gui --json

# 3. 查看 <UserDataDir>/debug/diag.jsonl 最近遥测记录（支持 --user-dir 与 --limit）
maasp dev diag --user-dir dist/gui --limit 30 --json

# 4. 校验或编译 interface.json / 手动启动 AgentServer
maasp dev compile-interface --path assets/interface.json --check
maasp dev agent-server <socket_id>
```

---

## 3. 原生图形启动器（`cmd/launcher` / `MaaSilverPalace`）

`MaaSilverPalace(.exe)` 负责在线引导包的依赖拉取与本地运行环境自检，支持以下命令行参数（主要面向脚本与排障）：

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--app-dir <dir>` | 可执行文件所在目录（自动识别 `app/interface.json`） | 覆盖应用根目录 |
| `--check` | `false` | 仅检查运行库是否齐全：齐全返回退出码 `0`（`runtime ready`），缺失返回退出码 `3` |
| `--repair` | `false` | 强制重新按 `setup/bootstrap_manifest.json` 校验并修复 MXU / MaaFW / OCR 模型 |
| `--no-mirror` | `false` | 跳过加速镜像，直连 GitHub 官方源地址 |
| `--no-launch` | `false` | 仅完成运行库准备，不拉起 MXU GUI |

启动器首先检查安装目录写权限、提示非纯英文路径风险，随后对 `bootstrap_manifest.json` 内的各镜像执行 4 秒并发 `HEAD` 测速并带 12 秒断流重试下载至 `setup/cache/`，全部解压核验通过后写入 `setup/.runtime_ready` 并启动 `MXU`。

---

## 4. 实机与可视化联调工作流（`dist/gui/debug/` + MSE / `MaaDebugger`）

1. **热开发部署**：运行 `uv run setup-workspace` 装配 `dist/gui/`（Windows 下右键以管理员身份运行 `dist/gui/MaaSilverPalace.exe`）。
2. **抓图与框选（VS Code MSE）**：
   - 使用 `maasp dev snap --out docs/captures/temp.png`（务必先关闭 Windows Auto-HDR 与显卡滤镜）获取原生 `1280×720` 截图。
   - 在 VS Code 安装 **Maa Pipeline Support (MSE)** 打开对应 Pipeline JSON，对照截图测量精确 `roi`、`target` 或裁剪 PNG 模板至 `assets/resource/base/image/`。
3. **单步与节点图回放（`MaaDebugger` / `maasp dev run-task`）**：
   - 纯 Pipeline 改动优先用 `MaaDebugger` 挂载 `assets/resource/base` 逐节点检查 OCR 原文与模板命中率；
   - 涉及 `SP_*` Custom 组件（如 3C 战斗、咖啡、红藤）时，使用 `maasp dev run-task --entry <节点名> --user-dir dist/gui --json` 直连实机运行并保留最终截图 `--snap`。
4. **日志联合复盘（`dist/gui/debug/`）**：
   - `dist/gui/debug/maafw.log`：定位卡在哪个 Pipeline 节点、当时 `next` 候选识别了什么、OCR 读出了什么字符串。
   - `dist/gui/debug/diag.jsonl`：用 `maasp dev diag --user-dir dist/gui --limit 50` 或文本编辑器检索 `layer="perf"` 与业务事件，排查 QTE 耗时、咖啡匹配分值、雷达方位或安全红线拦截原因。
   - `dist/gui/debug/on_error/` 与 `maasp.stderr.log`：核查超时现场截图与 Windows 异常堆栈。
