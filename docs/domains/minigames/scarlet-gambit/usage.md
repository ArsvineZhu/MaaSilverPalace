# Scarlet Gambit (红藤秘弈) 使用指南

本指南说明如何通过分层命令行工具 `maasp` 或通用 MaaFramework 6.0 客户端（MXU / MFAAvalonia / MaaPiCli）运行与调试红藤秘弈自动化模块（HSM 挂载路径：`/minigames/scarlet-gambit/*`）。

相关文档：

- 规则、18 状态机与 720p ROI 规格：[rules.md](rules.md)
- 商店词条零代码增补与离线排查配方：[cookbook.md](cookbook.md)
- 红藤秘弈专属避坑指南：[gotchas.md](gotchas.md)
- 求解器与 58 帧离线性能基准及护栏：[performance.md](performance.md)

---

## 1. 前置条件

- **操作系统**：Windows 10/11（推荐以管理员权限运行 GUI 或命令行），亦支持 Linux / macOS 跨平台部署。
- **游戏窗口**：《白银之城》桌面客户端（窗口类 `UnrealWindow`，标题以 `SilverPalace` 开头），保持窗口未最小化（任意 16:9 分辨率自动归一化至 `1280×720`）。
- **界面语言**：已支持 `en_us` 与 `zh_cn` 双语锚点与目录；默认双语 OCR 模型位于 `assets/resource/base/model/ocr/`（`ppocr_v6/small`）。

---

## 2. 命令行子命令速查

使用统一 Go 二进制 `maasp`（构建或热开发工作区后执行）：

```powershell
# 从大世界导航至红藤秘弈大厅（dry-run 校验路径，实机去掉 --dry-run）
go run ./cmd/maasp game goto scarlet-gambit --dry-run --json

# 校验红藤秘弈目录数据与默认零空闲行程护栏（默认 0 Free Time）
go run ./cmd/maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run --json

# 显式授权消耗空闲行程领奖需附加 --allow-free-time
go run ./cmd/maasp minigame scarlet-gambit --difficulty 4 --runs 1 --claim-rewards --allow-free-time --json

# 查看最近诊断流日志
go run ./cmd/maasp dev diag --limit 25 --json
```

---

## 3. `maasp minigame scarlet-gambit` 常用参数说明

| 参数                 | 默认值   | 说明                                                                                                              |
| :------------------- | :------- | :---------------------------------------------------------------------------------------------------------------- |
| `--difficulty 1..8`  | `1`      | 选择起始或目标难度 `I` 至 `VIII`（角色 `01 红蔷薇` 含 `I`–`VIII`，`02`–`06` 角色含 `I`–`III`）                    |
| `--runs N`           | `1`      | 单关重复模式下连续完成局数，达成后在大厅自动停止                                                                  |
| `--progression-mode` | `single` | `single`（单关重复）/ `climb_difficulties`（单角色连续推难度）/ `climb_all_characters`（全角色连续推难度）        |
| `--skip-cleared`     | 开启     | 连续推图模式下是否通过实机绿勾识别自动跳过已通关难度与已全通角色（`--skip-cleared=false` 从所选起始难度逐级重打） |
| `--max-retries N`    | `0`      | 失败后原地重试同一难度的最大连续次数（不计入完成局数）                                                            |
| `--claim-rewards`    | 关闭     | 开启后在奖励结算页点击 `领取奖励` 消耗空闲行程；默认关闭并跳过领奖                                                |
| `--allow-free-time`  | 关闭     | 实机消耗空闲行程领奖的显式安全授权开关                                                                            |
| `--dry-run`          | 关闭     | 离线校验配置与目录数据，不触碰实机游戏窗口                                                                        |
| `--json`             | 关闭     | 输出统一 `contract.Envelope` JSON 响应                                                                            |

---

## 4. 通过 `assets/interface.json` 接入通用 GUI 客户端

仓库提供符合 MaaFramework Project Interface v2 标准的 [assets/interface.json](../../../../assets/interface.json) 与统一 Agent 入口 [cmd/maasp/main.go](../../../../cmd/maasp/main.go)，可直接被 **MXU**、**MFAAvalonia** 或 **MaaPiCli** 加载。

### 控制器配置

| 控制器配置         | 截屏        | 鼠键输入                   | 适用场景                   |
| :----------------- | :---------- | :------------------------- | :------------------------- |
| `Win32-Background` | `FramePool` | `SendMessageWithCursorPos` | 默认推荐，后台运行不抢焦点 |
| `Win32-Front`      | `FramePool` | `Seize`                    | 需要前台焦点直接交互时使用 |

两套控制器均默认配置 `display_short_side: 720`、`permission_required: true`、`class_regex: "^UnrealWindow$"`、`window_regex: "^SilverPalace\\s*$"`（另有 Linux、macOS、ADB 与 PlayCover 配置）。

### 暴露的任务选项与预设

任务 `ScarletGambit`（分组 `minigames`，入口 `ScarletGambit_Start`）通过 `pipeline_override` 暴露以下配置项：

| Option 名称          | 可选值                                                 | 默认值            | 说明                                             |
| :------------------- | :----------------------------------------------------- | :---------------- | :----------------------------------------------- |
| `SG_AutoNavigate`    | `auto_enter_exit`, `auto_enter_stay`, `lobby_only`     | `auto_enter_exit` | 自动进出红藤秘弈并返回大世界                     |
| `SG_ProgressionMode` | `single`, `climb_difficulties`, `climb_all_characters` | `single`          | 单关重复 / 单角色连续推难度 / 全角色连续推难度   |
| `SG_SkipCleared`     | `skip`, `replay`                                       | `skip`            | 连续推图时跳过已通关绿勾难度或从所选难度逐级重打 |
| `SG_RetryOnDefeat`   | `0`, `1`, `2`, `3`                                     | `0`               | 失败后原地连续重试上限（不计入局数）             |
| `SG_Difficulty`      | `1`..`8`                                               | `1`               | 目标难度或连续推图起始难度                       |
| `SG_Character`       | `auto`, `01_red_rose`..`06_gratia`                     | `auto`            | 目标角色卡组或全角色推图起始角色                 |
| `SG_Runs`            | `1`, `2`, `3`, `5`, `10`                               | `1`               | 单关重复模式下的连续完成局数                     |
| `SG_FinaleMode`      | `auto`, `tally`, `finale`                              | `auto`            | 红藤终局策略                                     |
| `SG_ClaimRewards`    | `claim`, `skip`                                        | `claim`           | 结算领奖开关                                     |
| `SG_FreeTimeRefill`  | `none`, `schedule_item`                                | `none`            | 空闲行程不足弹窗处理策略                         |

内置一键预设 `Minigames`（「小游戏专刷」）可单独运行红藤秘弈全角色跳已通推图，并可按需勾选咖啡工坊。
