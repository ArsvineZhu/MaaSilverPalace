# Scarlet Gambit (红藤秘弈) 使用指南

本指南说明如何通过分层命令行工具 `maasp` 或通用 MaaFramework 6.0 客户端（MXU / MFAAvalonia / MaaPiCli）运行与调试红藤秘弈自动化模块（HSM 挂载路径：`/minigames/scarlet-gambit/*`）。

相关文档：
- 规则、18 状态机与 720p ROI 规格：[rules.md](rules.md)
- 商店词条零代码增补与离线排查配方：[cookbook.md](cookbook.md)
- 红藤秘弈专属避坑指南：[gotchas.md](gotchas.md)
- 求解器与 58 帧离线性能基准及护栏：[performance.md](performance.md)

---

## 1. 前置条件

- **操作系统**：Windows 10/11，向实机窗口发送输入时必须以**管理员权限**启动终端。
- **Python 环境**：Python 3.14+ 与 [`uv`](https://docs.astral.sh/uv/)，在仓库根目录执行 `uv sync`。
- **游戏窗口**：《白银之城》桌面客户端（窗口类 `UnrealWindow`，标题以 `SilverPalace` 开头），保持窗口未最小化（任意 16:9 分辨率自动归一化至 `1280×720`）。
- **界面语言**：已支持 `en_us` 与 `zh_cn` 双语锚点与目录；默认双语 OCR 模型位于 `assets/resource/base/model/ocr/`（`ppocr_v6/small`）。

---

## 2. 命令行子命令速查

### 2.1 探测游戏窗口（只读，不发输入）

```powershell
uv run maasp probe
# 列出桌面全部窗口或输出 JSON 排查窗口类/标题
uv run maasp probe --all
uv run maasp probe --json
```

### 2.2 截取 1280×720 画面

```powershell
uv run maasp capture -o captures/board.png
```

### 2.3 离线分析单张截图

对任意 `1280×720` PNG 离线执行状态分类、手牌/商店识别与求解器决策，不依赖实机游戏窗口：

```powershell
uv run maasp daily minigame sg analyze docs/captures/06_match_board.png
# 输出结构化 JSON 报告
uv run maasp daily minigame sg analyze docs/captures/13_shop.png --json
```

常用参数：`--resource PATH`、`--user-dir PATH`、`--locale {en_us,zh_cn}`、`--ep {auto,cpu,directml,webgpu}`（默认 `cpu`）、`--json`。

### 2.4 离线全截图基准与遥测

批量在 `docs/captures/` 上评测状态分类、牌桌/商店识别与求解耗时：

```powershell
uv run maasp bench
# 导出 JSON 报告
uv run maasp bench --json -o logs/bench_offline.json
```

### 2.5 HSM 子树往返与实机运行

```powershell
# 从大世界任意位置自动前往红藤秘弈大厅（HSM 挂载，实机 28.48s）
uv run maasp game goto scarlet-gambit

# 默认：难度 I、完成 1 局、结算选择 Skip and Exit（0 Free Time 消耗）
uv run maasp daily minigame sg run --difficulty 1 --runs 1

# 指定角色与高难度（例如 05 Argos 挑战难度 I，遇到终局默认选择 Tally 结算）
uv run maasp daily minigame sg run --character 05_argos --difficulty 1 --finale-mode tally --runs 1

# 离线校验配置、资源包与入口节点（不触碰游戏窗口）
uv run maasp daily minigame sg run --dry-run

# 退出红藤秘弈大厅返回大世界（HSM 卸载，实机 7.24s）
uv run maasp game exit scarlet-gambit
```

按 `Ctrl+C` 可安全中断任务并释放控制器。若启动时游戏已处于对局或酒桌商店，状态机将自动接管当前进度；完成后返回子树根锚点 `/minigames/scarlet-gambit/lobby`。

---

## 3. `maasp daily minigame sg run` 全部参数说明

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `--difficulty 1..8` | `1` | 选择难度 `I` 至 `VIII`（角色 `02`–`06` 仅含 `I`–`III`） |
| `--character VALUE` | 当前大厅角色 | 指定目标角色：序号 `1..6`、规范 ID（如 `01_red_rose`、`05_argos`）或角色名；运行时通过大厅 `Q`/`E` 切换并校验 |
| `--runs N` | `1` | 连续完成局数，达成后在大厅自动停止 |
| `--finale-mode {tally,finale,auto}` | `auto` | 难度 IV+ 常规末回合后的终局策略：`tally` 立即结算、`finale` 进入红藤终局奖励回合、`auto` 在开启 `--claim-rewards` 时进终局否则直接结算 |
| `--claim-rewards` | 关闭 | 开启后在奖励结算页点击 `Claim Rewards` 消耗 `Free Time` 领取争锋奖励；默认关闭并点击 `Skip and Exit`（**零体力消耗**） |
| `--dry-run` | 关闭 | 离线校验配置、资源包与入口节点，不连接或触碰实机游戏窗口 |
| `--reorder-informants` | 关闭 | 当知情者槽位顺序次优时，临时以 `Seize` 垂直拖拽重排（会短暂切至前台） |
| `--locale {en_us,zh_cn}` | 自动 | 指定优先 OCR 语种权重（`en_us` 与 `zh_cn` 锚点始终双语并行匹配） |
| `--unknown-log PATH` | `logs/unknown_items.jsonl` | 记录商店中新发现的未收录商品，供 `scripts/catalog_diff.py` 生成 JSON 草案 |
| `--telemetry-out PATH` | 不导出 | 将单次运行的各阶段耗时与卡死恢复遥测写入指定 JSON 文件 |
| `--input-method NAME` | `SendMessageWithCursorPos` | 统一覆写鼠标与键盘 Win32 输入模式（可选 `Seize` 等） |
| `--mouse NAME` / `--keyboard NAME` | `SendMessageWithCursorPos` | 分别指定鼠标与键盘 Win32 输入模式 |
| `--screencap NAME` | `FramePool` | 指定 Win32 截屏方式 |
| `--short-side PX` | `720` | 归一化短边像素（`720` 对应 `1280×720`） |
| `--class-name` / `--title-prefix` | `UnrealWindow` / `SilverPalace` | 覆盖目标 Win32 窗口类与标题前缀 |
| `--entry NODE` | `SG_Entry` | Pipeline 入口节点名 |
| `--resource PATH` / `--user-dir PATH` | `resource` / `.` | 指定 MaaFramework 资源目录与日志/配置输出目录 |
| `--ep {auto,cpu,directml,webgpu}` | `auto` | 指定本地 ONNX OCR 推理后端 |
| `--debug` | 关闭 | 开启 MaaFramework 调试日志（`debug/maafw.log`）与识别标注图输出 |

---

## 4. 通过 `assets/interface.json` 接入通用 GUI 客户端

仓库提供符合 MaaFramework Project Interface v2 标准的 [assets/interface.json](../../../../assets/interface.json) 与薄 IPC 入口 [agent/main.py](../../../../cmd/maasp/main.go)，可直接被 **MXU**、**MFAAvalonia** 或 **MaaPiCli** 加载。

### 控制器配置

| 控制器配置 | 截屏 | 鼠键输入 | 适用场景 |
| :--- | :--- | :--- | :--- |
| `Win32-Background` | `FramePool` | `SendMessageWithCursorPos` | 默认推荐，后台运行不抢焦点 |
| `Win32-Front` | `FramePool` | `Seize` | 需要前台焦点或拖拽重排知情者时使用 |

两套控制器均默认配置 `display_short_side: 720`、`permission_required: true`、`class_regex: "^UnrealWindow$"`、`window_regex: "^SilverPalace\\s*$"`。

### 暴露的任务选项与预设

任务 `ScarletGambit`（分组 `minigames`，入口 `SG_Init`）通过 `pipeline_override` 暴露以下配置项：

| Option 名称 | 可选值 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `SG_Difficulty` | `1`..`8` | `1` | 挑战难度 |
| `SG_Character` | `auto`, `01_red_rose`..`06_gratia` | `auto` | 目标角色卡组 |
| `SG_Runs` | `1`, `2`, `3`, `5`, `10` | `1` | 连续完成局数 |
| `SG_FinaleMode` | `auto`, `tally`, `finale` | `auto` | 红藤终局策略 |
| `SG_ClaimRewards` | `skip`, `claim` | `skip` | 默认 `skip`（0 Free Time） |
| `SG_ReorderInformants` | `off`, `on` | `off` | 自动拖拽重排知情者 |

内置一键预设 `ScarletGambitZeroStamina` 对应：`Difficulty I`、`auto` 角色、`1 Run`、`tally` 结算、`skip` 零体力、`off` 不抢焦点。
