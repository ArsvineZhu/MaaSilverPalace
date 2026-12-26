<!-- markdownlint-disable MD033 MD041 -->
<p align="center">
  <img alt="MaaSilverPalace Logo" src="./assets/branding/logo-512.png" width="256" height="256" />
</p>

<div align="center">

# MaaSilverPalace

《白银之城》开源自动化小助手，Go 原生驱动与非侵入式视觉交互，一键托管官服 / B 服 / 国际服日常与小游戏

[![Website](https://img.shields.io/badge/website-maasp.arsvine.com-E85D2A)](https://maasp.arsvine.com)
[![Release](https://img.shields.io/github/v/release/ArsvineZhu/MaaSilverPalace?label=release)](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/ArsvineZhu/MaaSilverPalace/total?label=downloads)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-blueviolet)](https://maasp.arsvine.com)
[![Runtime](https://img.shields.io/badge/runtime-Go-00ADD8)](./ARCHITECTURE_MAP.md)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](./LICENSE)
[![Stars](https://img.shields.io/github/stars/ArsvineZhu/MaaSilverPalace?style=flat)](https://github.com/ArsvineZhu/MaaSilverPalace/stargazers)

官网直下：[maasp.arsvine.com](https://maasp.arsvine.com) · Powered by [MaaFramework](https://github.com/MaaXYZ/MaaFramework) & [MXU](https://github.com/MaaXYZ/MXU)

简体中文 | [English](./README.en.md)

</div>

> [!CAUTION]
> **版本与免责说明**：正式版遵循标准语义化版本号（`N.N.N`，如 `0.1.1`），每日开发版采用 `N.N.N-nightly.<YYYYMMDD>.<4位尾号>`（如 `0.1.0-nightly.20261225.6774`），支持经 GitHub Releases 与 **MirrorChyan（Mirror 酱）** 分发更新。客户端为 **Go 原生运行时（零 Python 环境依赖）**，支持**国服官服、B 服与国际服**。纯视觉图像识别，绝不读取或修改游戏内存、不注入、不破解。本开源工具与《白银之城》官方无任何隶属关系，按原样免费提供。

> [!IMPORTANT]
> 用户、玩家交流群（QQ）：`1125166753`。

## 快速上手（桌面图形界面）

普通玩家**无需安装 Python 或任何运行库**，三步即可开箱运行：

1. 前往官网 [maasp.arsvine.com](https://maasp.arsvine.com)（国内加速直连）或 [GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases) 下载便携包（离线完整包解压即用；在线轻量包首次双击由原生启动器并发竞速国内镜像秒级拉取运行组件），解压到英文路径（例如 `D:\MaaSilverPalace`）。

> 个人站点带宽有限，若遇高峰期限流可改走 GitHub Releases 或 MirrorChyan 镜像更新。

2. 启动《白银之城》客户端并**务必设为 `16:9` 窗口化模式**（推荐 `1280×720` 或 `1920×1080`，运行期间切勿全屏或最小化，建议关闭 Windows Auto-HDR）。
3. **以管理员身份运行**解压目录中的 `MaaSilverPalace.exe`：
   - 右侧连接设置保持**后台窗口**，在下拉框选择 `SilverPalace` 窗口；跨平台环境可选 Linux PipeWire/Gamescope、macOS ScreenCaptureKit、ADB 或 PlayCover 控制器。
   - 资源按服务器选择**国服（简体中文，兼容官服与 B 服）**或**国际服（English）**；「自动启动客户端」任务支持自动识别官服与 B 服（`PCGameSDK.dll`）客户端。
   - 在顶部下拉框选择预设，在左侧勾选需要的任务；**点击左侧任意任务名称，右侧就会展开该任务的详细选项**（如切换官服 / B 服 / 国际服、选历练副本、改红藤难度或是否领奖），确认后点击**开始任务**即可。

## 适配版本

每期游戏版本对应一枚相框徽章，记录本工具持续适配的《白银之城》版本历程。

<div align="center">
<table>
  <tr>
    <td align="center" width="160">
      <img src="./assets/branding/badges/ashley.png" alt="1.0 蝼蚁的复仇 灰姑娘（厄什栗）" width="88" height="88" /><br />
      <strong>1.0 蝼蚁的复仇</strong><br />
      <sub>灰姑娘（厄什栗）</sub>
    </td>
  </tr>
</table>
</div>

## 功能一览

<p align="center">
  <img alt="MaaSilverPalace 自动化指南" src="./docs/images/feature-card.png" width="720" />
</p>

- **日常一条龙与新增日常（官服 / B 服 / 国际服）**：自动拉起客户端并进入大世界（含 B 服 SDK 登录态衔接与首登月卡弹窗）、领取活动签到、邮件、产业收益、城中漫游活跃与 20–100 档位奖励、侦探行令免费档位奖励及里程碑探索领奖；内置**每日发报**、**同谋赠礼**与默认关闭的**银河商港兑换**（带银币保底储备与付费红线熔断），提供三套开箱预设（`日常一条龙` / `小游戏专刷` / `开荒辅助`）。
- **一键开荒辅助**：支持中英文剧情跳过与教程翻页（桌面与移动端通用），Windows 端额外支持钩索/升跃装置、图标交互与复用 C3 的实时战斗辅助；`开荒辅助` 预设默认启用自动交互、自动战斗与教程翻页。
- **悬赏缉录**：经万事公契栏自动接取并清理前置子节点（含 3D 战斗与嫌疑人线索观察小游戏）、解锁并击败大悬赏后领奖返回大世界。
- **希尔伯特旅馆**：覆盖入住、3C 原地 `100°` 扫房与 `[F] 钩索` 借力、主 C 属性与升级链驱动的催化剂评分选卡与 `[R] 刷新`、催化剂重塑、纪念品选择、补给商店恢复/购买、随机事件与第 8 间 Boss 战后「退房离店」全结算闭环。
- **红藤秘弈**：完整策略求解器（含 `E_s` 期望模拟推演与价值驱动商店策略），覆盖难度 I–VIII、6 名角色卡组、68 位情报商声明式词条与「红藤之末」，默认自动结算领奖（可切换为跳过领奖仅刷漫游活跃）。
- **咖啡工坊**：支持日常 / 高峰营业模式切换，`<5ms` 纯 Go 积分图模板匹配 + HSV 直方图配料识别与加热/打奶泡 QTE 闭环，自动营业目标局数并结算返回。
- **历练清体力**：覆盖 5 大分类 24 座精力副本与「培养目标」分类；采用轮盘头像自动判主 C 与 `~15–20 Hz` 简化优先 / 经典轮换战斗内核（分离小地图红色攻击预警与黄色位置方位），进战前自动托管「简化模式」等战斗辅助并在退出时还原，内置体力安全保底、「空闲行程补充」弹窗取消与右上角 `+` 禁点红线。
- **环境自检护航**：任务启动前自动检测 Windows Auto-HDR 色偏、窗口遮挡（自动忽略鼠标穿透透明桌宠）与防休眠锁，保障挂机稳定。

## 界面预览

![MaaSilverPalace 图形界面预览](./docs/images/gui-preview.png)

## 使用须知与常见问题

- **为什么 Windows 下需要管理员权限**：《白银之城》客户端以较高权限运行，Windows UIPI 机制要求自动化工具同样具备管理员权限才能投递后台键鼠消息。
- **Auto-HDR 与窗口遮挡**：开启 Windows Auto-HDR 会改变画面色域导致识别失准，启动任务时若收到提示建议为游戏关闭 Auto-HDR；游戏窗口请勿最小化。
- **后台模式与 3D 战斗**：2D 菜单与小游戏全程走后台窗口消息；进入 3D 战斗、悬赏寻路与镜头校准时会短暂借用前台焦点，结束后立即释放置顶并归还焦点。
- **杀毒软件误报**：压缩包仅含纯 Go 编译的 `MaaSilverPalace.exe`、`agent/maasp.exe`、上游 `MaaFramework` 动态库与 `MXU` 界面程序（无内嵌脚本解释器），若遇误拦请将解压目录加入白名单。

## 欢迎反馈、PR 与 Vibe Coding

- **非常欢迎玩家提 Issue**：遇到卡顿、某一步没点上、B 服/国际服界面差异或想适配新活动，直接点此提交 [Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues/new/choose)，不需要懂代码，随手贴张截图或附上 `debug/` 日志就能帮上大忙。
- **非常欢迎开发者提 PR（支持 Vibe Coding）**：无论是修一个坐标、补一条多语言词条还是写新模块都非常欢迎。**本项目完全允许并欢迎使用 AI 辅助开发（Vibe Coding）**——如果你使用了 AI 辅助编写代码，只需在每个 PR 描述末尾注明所使用的模型与推理强度（例如 `Assisted by: Gemini 4 Neon (high)` 或 `Assisted by: GPT-6.3 Astra (medium)`）。这绝不是对使用 AI 有任何偏见，只是为了让协作过程更透明、方便 Review 时聚焦边界条件与实机体验。详见 [CONTRIBUTING.md](./CONTRIBUTING.md)（注：本项目基于 `AGPL-3.0`，不接受来自 Anthropic 或 Claude 参与生成的提交）。

## 命令行与工程文档

- **更新日志**：[CHANGELOG.md](./CHANGELOG.md)
- **参与贡献与门禁说明**：[CONTRIBUTING.md](./CONTRIBUTING.md)
- **架构与工程决策解析（Why）**：[docs/architecture/design-decisions.md](./docs/architecture/design-decisions.md)
- **开发者工具链与联调手册**：[docs/architecture/tooling.md](./docs/architecture/tooling.md)
- **`maasp` CLI 与无头调试指南**：[docs/cli-and-agent.md](./docs/cli-and-agent.md)
- **工程实战与避坑手册（Playbook）**：[docs/playbook/PLAYBOOK.md](./docs/playbook/PLAYBOOK.md)
- **文档总索引与架构图谱**：[docs/INDEX.md](./docs/INDEX.md) / [ARCHITECTURE_MAP.md](./ARCHITECTURE_MAP.md)
- **协作者与 Agent 规范**：[AGENTS.md](./AGENTS.md)
- **第三方许可声明**：[THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

## 声明与致谢

- 本软件代码基于 [AGPL-3.0](./LICENSE) 开源（不接受 Anthropic 与 Claude 相关方参与贡献）；上游组件遵循各自许可协议，详见 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)。
- 本软件 logo（由 [SodaCodeSave](https://github.com/SodaCodeSave) 授权提供）及版本徽章（`assets/branding/`、`assets/locales/logo.png`）并未使用 AGPL-3.0 协议开源，原作者及软件全体开发者保留所有权利。不得以 AGPL-3.0 协议已授权为由在未经授权的情况下使用本软件 logo 及徽章，不得在未经授权的情况下将其用于任何商业用途。
- 感谢 [MaaFramework](https://github.com/MaaXYZ/MaaFramework)、[maa-framework-go](https://github.com/MaaXYZ/maa-framework-go)、[MXU](https://github.com/MaaXYZ/MXU) 及 MAA 社区生态项目的开源沉淀。

---

[![Contributors](https://contrib.rocks/image?repo=ArsvineZhu/MaaSilverPalace&max=100)](https://github.com/ArsvineZhu/MaaSilverPalace/graphs/contributors)
