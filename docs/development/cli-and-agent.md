# `maasp` CLI、原生启动器与无头调试指南

桌面玩家请直接使用 [README.md](../../README.md) 中的 `MaaSilverPalace(.exe)` 图形界面启动器。开发与脚本调用使用两个原生二进制：

- **`maasp`（`cmd/maasp` + `internal/cli`）**：统一后端，承担 `AgentServer` IPC 守护、PI v2 `Pretask` 启动与命令行无头调试。
- **`MaaSilverPalace`（`cmd/launcher`）**：桌面便携版与在线引导包的启动器，负责运行库完整性自检与拉起图形界面。

---

## 1. 编译、退出码与 `PI_USER_DATA_DIR`

### 1.1 本地编译

```bash
go build -o install/agent/maasp ./cmd/maasp
go build -o install/MaaSilverPalace ./cmd/launcher
go run ./cmd/maasp --help
```

### 1.2 退出码契约与 JSON 信封

所有 `maasp` 子命令支持 `--json`，返回统一 JSON 信封（`ok`、`command`、`build`、`exit_code`、`data`，失败时附加错误码字段 `code` 与 `error`）：

| 退出码  | 常量                 | 说明                                                                                              |
| :-----: | :------------------- | :------------------------------------------------------------------------------------------------ |
| **`0`** | `ExitOK`             | 执行成功；`MaaSilverPalace --check` 中表示运行库完备                                              |
| **`1`** | `ExitRuntime`        | 运行时失败（窗口未找到、识别/导航超时、解压错误等）                                               |
| **`2`** | `ExitUsage`          | CLI 参数错误、配置解析失败或任务被用户取消                                                        |
| **`3`** | `ExitMissingRuntime` | 仅 `MaaSilverPalace --check` 使用，表示缺少运行时或模型文件                                       |
| **`4`** | `ExitRedline`        | **安全红线或 UIPI 提权拦截**：未传 `--allow-*` 授权、命中付费/抽卡红线，或 Windows 未以管理员运行 |

### 1.3 核心环境变量与 `PI_USER_DATA_DIR` 目录布局

- **`PI_USER_DATA_DIR`**：可写用户数据根目录（绝对路径）。未设置时回落至安装目录，实现只读安装目录与可写数据物理隔离：

  ```text
  <PI_USER_DATA_DIR>/
  ├── logs/                      # 运行日志
  ├── debug/
  │   ├── diag.jsonl             # Go Agent DiagStream 结构化遥测流（轮转备份）
  │   ├── maafw.log              # MaaFramework C++ 引擎原始日志
  │   ├── maasp.stderr.log       # Windows stderr 与 panic 协程栈转储
  │   └── on_error/              # 超时/异常现场截图
  └── state/
      └── local_state.json       # 单账号技术标定/已确认队伍/设置快照（带文件锁原子更新）
  ```

- **`MAAFW_BINARY_PATH`**：`MaaFramework` 动态库目录绝对路径（未设置时默认 `<InstallDir>/maafw`）。
- **`MAASP_DISABLE_OS_INPUT`**：设为 `1` 时禁用真实键鼠/焦点注入（单测与无头 CI 默认启用）。
- **`SP_NATIVE_LIB_PATH`**：显式指定 C++20 `sp_native` 动态库（`sp_native.dll` / `libsp_native.so` / `libsp_native.dylib`）绝对路径。
- **`PI_CLIENT_NAME`** / **`PI_CLIENT_VERSION`** / **`PI_CLIENT_LANGUAGE`** / **`PI_RESOURCE`** / **`PI_CONTROLLER`**：由 ProjectInterface V2 GUI 宿主在拉起 Agent 时自动注入。

---

## 2. `maasp` 三种运行形态

### 2.1 `AgentServer` IPC 守护模式

```bash
maasp <socket_id>
# 或
maasp agent <socket_id>
```

启动后自动挂载 `parentwatch`（父进程退出后 1 秒内自毁清理）、在 Windows 下重定向 `stderr` 至 `debug/maasp.stderr.log`，并向 `AgentServer` 注册全部自定义识别器/动作及 `PreflightTaskerSink` 预检守卫。

### 2.2 `LaunchGamePC` Pretask 模式

```bash
maasp --pretask LaunchGamePC '{"StartGame_Channel":"official_cn","Pretask_Mode":"launch_launcher","dry_run":true}'
```

- 渠道（`StartGame_Channel` / `channel`）：`official_cn`、`bilibili_cn`、`global`（未传或其它未知值在 `contract.ParseChannelID` 中默认回落至 `official_cn`）。
- 启动模式（`Pretask_Mode` / `StartGame_LaunchMode` / `mode`）：`launch_launcher`、`launch_client`、`attach_existing`、`check_only`。

### 2.3 无头命令行调试

涉及体力、空闲行程、礼物或银币消耗的命令，未加 `--dry-run` 且未显式传递对应 `--allow-*` 标志时直接以退出码 `4` 阻断：

```bash
# 日常例程与游戏发现/导航
maasp daily inspect --json
maasp daily plan --tasks mail,estate,todo,pass --return-world --json
maasp game observe --channel official_cn --json
maasp game goto sp://world/idle --dry-run --json

# 战斗 / 悬赏 / 希尔伯特 / 小游戏
maasp combat list --json
maasp combat run --category daily_prep --stage fund_raising --dry-run --json
maasp combat bounties --small-only --max-bounties 1 --dry-run --json
maasp combat hilbert --tier 1 --difficulty 1 --max-rooms 8 --dry-run --json
maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run --json
maasp minigame coffeehouse --stage 1 --runs 1 --dry-run --json
# 刷满剩余空闲行程示例
maasp minigame coffeehouse --mode peak --spend-remaining --allow-free-time --json

# 开发者抓图、直连单节点回放与遥测检索
maasp dev snap --channel official_cn --out debug/snap.png --json
maasp dev capture-av --out-dir debug/combat_av --duration 20s --fps 20 --channel official_cn --json
maasp dev run-task --entry ClaimMail_Start --locale zh_cn --channel official_cn --timeout 180s --snap debug/after.png --json
maasp dev run-task --entry RunHilbert_Start --front --override-file debug/override.json --user-dir install --json
maasp dev diag --user-dir install --limit 30 --json
```

---

## 3. 原生图形启动器（`MaaSilverPalace`）

| 参数              | 默认值             | 说明                                                               |
| :---------------- | :----------------- | :----------------------------------------------------------------- |
| `--app-dir <dir>` | 可执行文件所在目录 | 覆盖应用根目录                                                     |
| `--check`         | `false`            | 仅检查运行库完备性：齐全返回 `0`，缺失返回 `3`                     |
| `--repair`        | `false`            | 强制按 `setup/bootstrap_manifest.json` 校验并修复运行时与 OCR 模型 |
| `--no-mirror`     | `false`            | 跳过镜像加速，直连 GitHub 官方源                                   |
| `--no-launch`     | `false`            | 仅准备运行库，不拉起图形界面                                       |

已保存的任务队列可直接通过 `MaaSilverPalace.exe -- --autostart -i "日常一条龙" -q` 自动执行并在完成后退出。

---

## 4. MSE 与 `MaaDebugger` 实机联调

1. 运行 `uv run setup-workspace` 装配 `install/`（Windows 需管理员权限运行）。
2. 使用 `maasp dev snap --out debug/snap.png`（关闭 Auto-HDR 与滤镜）采集 `1280×720` 截图，在 VS Code **Maa Support Extension (MSE)** 中打开 `assets/resource/base/pipeline/**/*.json` 框选 `roi`、`target` 或裁剪模板图。
3. 纯 Pipeline 流程优先用 `MaaDebugger` 或 MSE 挂载 `assets/resource/base` 逐节点验收；涉及 Go / C++ 自定义组件的任务使用 `maasp dev run-task --entry <节点名> --user-dir install --json`。
4. 排障联合查看 `<PI_USER_DATA_DIR>/debug/` 下的 `maafw.log`（节点轨迹与 OCR 原文）、`diag.jsonl`（结构化事件与耗时）与 `maasp.stderr.log`（异常栈）。
