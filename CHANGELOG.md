# 更新日志

自本次纯 Go 原生重构首版起开始持续记录变更，更早阶段已丢失的历史更新不再补写。

## 2026-12-23 — 纯 Go 原生运行时首版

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
- 发布打包流程过滤 `.pdb` 调试符号，避免 MXU 压缩包覆盖项目 `LICENSE` / `README.md`，并随包附带 `CHANGELOG.md`。

### 修复 | Fixed
- 修复历练清体（`SP_ClaimStamina`）追踪白银图标失败、ESC 淡入期误判齿轮以及结算页「退出历练」点击被吞问题。
- 修复悬赏缉录（`SP_RunBounties`）在 `scope=all` 下遇到已完成（`Complete`）大悬赏卡片循环卡死与误点道具预览问题。
- 修复希尔伯特旅馆（`SP_RunHilbert`）在「续订客房」残局误触「终止并结算」、过门撞墙与 ESC 残态恢复问题。
- 修复红藤秘弈难度切换与领奖 / 跳过结算分支、咖啡工坊匹配与退出弹窗衔接，以及 `LaunchGamePC` / `SP_StartGame` 多服启动与主世界判定问题。
