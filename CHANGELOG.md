# 更新日志

自纯 Go 原生重构首版起按 MAA 分类规范持续维护更新日志，编写规范见 [CHANGELOG_ENTRY.md](./docs/templates/CHANGELOG_ENTRY.md)。

## [Unreleased]

### 新增 | New

### 改进 | Improved

### 修复 | Fixed

### 代码重构 | Refactor

## 0.1.0-dev.261223.01 (2026-12-23)

### 新增 | New
- 在线轻量版首次启动终端新增纯 ASCII 字符画抬头、大白话中文进度条、下载速率、`[S1/6 .. S6/6]` 阶段标记与 `setup/bootstrap.log` 技术日志，避免黑框无反馈。
- 新增 MXU 首次打开欢迎弹窗（`welcome` / `contact`）与随包 `使用必看.txt`，直接提示「16:9 窗口化运行」和「点左侧任务名在右侧修改配置与服务器」。 
- 启动前检查新增游戏窗口最小化与非 16:9 比例检测提示，帮助快速定位分辨率不匹配问题。
- 新增 `.github/release.yml`、`docs/templates/{CHANGELOG_ENTRY,RELEASE_NOTES}.md` 与 `scripts/render_release_notes.py`，将 Changelog 校验和 Release 直链下载表固化进发布流程。

### 改进 | Improved
- 版本号统一切换为简洁短格式 `0.1.0-dev.<YYMMDD>.<NN>`（北京时间日期 + 当日递增序号），取代原先冗长的分钟与哈希拼接。
- 在线引导下载遇单线路超时（12 秒无进展）或中断时自动切换备用源并显示中文提示；安装路径含中文/空格时提前提醒；失败时保留窗口不闪退。
- 重构红藤秘弈识别与决策引擎：缓存目录数据与状态机分类结果（修复 800ms 缓存倒挂导致每回合动画空转 22–30 秒的问题），手牌点数改为单条批量 OCR，商店改为单次入店连买连刷并在满槽时支持自动出售弱普通知情者换高阶倍率知情者；引入全链路 `RuntimeTracker` 持续追踪已购知情者、词条、牌型等级、火漆印、难度回合数与剩余牌堆，补全主动使用火漆印及 9+ 手牌葫芦/顺子搜索。
- 重构历练战后领奖追踪（`WorldMarkerHomingSkill`）：替换为居中 `26×18` 书本标记模板并启用 `stride=1` 消除奇偶像素漏检，屏蔽四角 HUD 防误锁右上角 `新` 徽标与支线任务距离；俯仰角或近距离无 `XXm` 显示时自动轻抬俯仰角、按距离自适应短步逼近并禁用跳跃，消除领奖点旁绕圈蹦跳。

### 修复 | Fixed
- 修复启动器在 macOS 下无法识别 `mxu.app/Contents/MacOS/mxu` 以及在线引导解压时释放 `.pdb` 或覆盖项目 `LICENSE` / `README.md` 的问题。
- 修复红藤秘弈宽框按钮误读 `"5RR"`、对手衣袖高光误触发抬牌判定、弃牌后未等手牌落稳即提前读牌，以及 `同盟` 花色分组、`重啸` 印记、`最后一战` / `穷途之冠` / `稳定结构` / `同谋` 等多处计分规则偏差。
- 修复 `RadarSensor` 把小地图内部敌人红点与暖色建筑误判为闪避信号导致战斗中持续闪避的问题，将弹反/闪避雷达检测限定在最外圈威胁环并增加 `650ms` 冷却。

## dev-20261223.1252-75b4783 (2026-12-23)

### 代码重构 | Refactor
- 全仓核心运行时重写为纯 Go（`CGO_ENABLED=0`）+ MaaFramework 6.0（`maa-framework-go/v4` `purego` FFI），玩家分发包零 Python 运行时依赖。
- 确立 5 层严格单向 DAG（`L0..L5`）与编译器级静态门禁（`AG-01..08`、`RG-01..04` 及测试篇幅预算）。
- 提供跨平台原生启动器 `MaaSilverPalace(.exe)` 与统一 Agent / CLI 二进制 `agent/maasp(.exe)`，覆盖 Windows x64、Linux x64 与 macOS Apple Silicon。

### 新增 | New
- 原生支持国服官服、B 服（自动检测 `PCGameSDK.dll` 与登录分支 `sp://boot/bilibili_login`）与国际服。
- 补齐多平台控制器配置：`Win32`、`Linux`、`MacOS`、`Adb` 与 `PlayCover`。
- 点击操作加入小半径圆内随机抖动（`click_jitter_radius_px = 4`），继续保留右上角 `+` 付费与补体入口硬性红线拦截。
- 新增开发期实机调试命令 `maasp dev snap` 与 `maasp dev run-task`。
- 新增启动前 Auto-HDR 提示、窗口遮挡检测、防休眠锁以及 `PI_USER_DATA_DIR` 只读安装区与可写数据区分离。

### 改进 | Improved
- `SettingsGuard` 全部 ROI 与时序配置收敛至 `internal/ariadne/settings_layout.json`，增加 ESC 菜单淡入轮询、齿轮点击重试与失败后关闭菜单。
- 3D 战斗与寻路追踪外层统一持有前台租约；获取前台时居中光标并将大步长相对鼠标移动拆分为多段子步，适配 UE5 视角偏航。
- `WorldMarkerHomingSkill` 支持全屏扣除小地图遮罩搜索、目标丢失时偏航扫视，以及非金色追踪图标识别。
- 发布包根目录探测优先沿可执行文件路径识别发布包（同时包含 `interface.json` 与 `resource/`），支持从任意工作目录直接调用 `agent/maasp`。
- 发布打包支持 Linux / macOS 的 MXU `.tar.gz` 资产并保留 Unix 可执行权限，过滤 `.pdb` 调试符号，避免 MXU 覆盖项目 `LICENSE` / `README.md`，并随包附带 `CHANGELOG.md`。

### 修复 | Fixed
- 修复历练清体（`SP_ClaimStamina`）追踪白银图标失败、ESC 淡入期误判齿轮以及结算页「退出历练」点击被吞问题。
- 修复悬赏缉录（`SP_RunBounties`）在 `scope=all` 下遇到已完成（`Complete`）大悬赏卡片循环卡死与误点道具预览问题。
- 修复希尔伯特旅馆（`SP_RunHilbert`）在「续订客房」残局误触「终止并结算」、过门撞墙与 ESC 残态恢复问题。
- 修复红藤秘弈难度切换与领奖 / 跳过结算分支、咖啡工坊匹配与退出弹窗衔接，以及 `LaunchGamePC` / `SP_StartGame` 多服启动与主世界判定问题。
