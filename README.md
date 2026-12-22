<!-- markdownlint-disable MD033 MD041 -->
<p align="center">
  <img alt="MaaSilverPalace Logo" src="./assets/branding/logo-512.png" width="256" height="256" />
</p>

<div align="center">

# MaaSilverPalace

《白银之城》开源自动化小助手，基于图像识别与非侵入式后台交互，一键托管日常与小游戏

[![Website](https://img.shields.io/badge/website-maasp.arsvine.com-E85D2A)](https://maasp.arsvine.com)
[![Release](https://img.shields.io/github/v/release/ArsvineZhu/MaaSilverPalace?label=release)](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/ArsvineZhu/MaaSilverPalace/total?label=downloads)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![Platform](https://img.shields.io/badge/platform-Windows%20x64-blueviolet)](https://maasp.arsvine.com)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](./LICENSE)
[![Stars](https://img.shields.io/github/stars/ArsvineZhu/MaaSilverPalace?style=flat)](https://github.com/ArsvineZhu/MaaSilverPalace/stargazers)

官网直下：[maasp.arsvine.com](https://maasp.arsvine.com) · Powered by [MaaFramework](https://github.com/MaaXYZ/MaaFramework) & [MXU](https://github.com/MaaXYZ/MXU)

简体中文 | [English](./README.en.md)

</div>

> [!CAUTION]
> **实验版说明**：当前版本采用构建戳命名（`YYYYMMDD.HHMM-<sha7>`，如 `20261222.2355-a43c906`，包含北京时间日期、分钟与提交短哈希），处于快速迭代期，已可开箱运行日常与主要玩法，仅提供 Windows x64 便携版图形界面。遇到问题欢迎提交 [Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues)。纯视觉识别，绝不读取、修改游戏数据、不注入、不破解。注意：本开源工具与《白银之城》游戏官方无任何隶属关系；项目按原样免费提供，若有仿冒、恶意修改或收费均与本项目及开发者无关。

> [!IMPORTANT]
> 用户、玩家群（QQ）：`1125166753`。

## 快速上手（Windows 图形界面）

普通用户无需安装 Python 或任何运行环境，三步即可启动：

1. 前往官网 [maasp.arsvine.com](https://maasp.arsvine.com)（国内加速直连）或 [GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest) 下载便携包（完整版解压即用，在线瘦身版首次启动自动补全运行环境），解压到简短英文路径（例如 `D:\MaaSilverPalace`）。

> 站点系统属于个人，流量有限，不保证能够支持过大下载流量。

2. 启动《白银之城》PC 客户端并保持 16:9 窗口化运行（推荐 `1280×720` 或 `1920×1080`，切勿最小化）。
3. **以管理员身份运行**解压目录中的 `MaaSilverPalace.exe`：
   - 右侧连接设置保持**后台窗口（推荐）**，点击下拉框选择 `SilverPalace` 窗口（若未出现请点右侧刷新按钮）。
   - 资源选择**国服（简体中文）**或**国际服（English）**，界面语言可在左侧 `设置` 中切换为纯简体中文或纯英文。
   - 勾选需要的任务，点击**开始任务**即可。

## 功能一览

<p align="center">
  <img alt="MaaSilverPalace 自动化指南" src="./docs/images/feature-card.png" width="720" />
</p>

- **日常一条龙**：启动进游（含首登月卡弹窗）、领取邮件、产业收益、城中漫游活跃与 20 至 100 档位奖励、侦探行令免费档位奖励；支持拖拽排序、独立开关与四套玩家预设（`日常一条龙` / `快速收菜` / `清体与战斗` / `红藤秘弈专刷`）。
- **悬赏缉录**：自动经万事公契栏接取并完成前置子节点（含战斗与嫌疑人线索观察小游戏）、解锁大悬赏、战斗领奖后返回大世界。
- **希尔伯特旅馆**：自动传送并登记入住，使用高速简化战斗清理房间、选择催化剂与礼宾卡、通过门扉推进并安全保存进度退出。
- **红藤秘弈**：完整对局求解器，支持难度 I 至 VIII、多角色卡组与「红藤之末」，默认自动结算领奖（也可切换为跳过领奖，仅刷漫游活跃）。
- **咖啡工坊**：高速模板识别配料，自动营业目标局数并结算领奖后返回大世界（同样支持切换为跳过领奖）。
- **历练清体力**：覆盖 5 大分类 24 座精力副本，勾选即直接实机开打清体；进战前自动切换「简化模式」与「小地图锁定方向」，退出时自动还原。
- **版本活动签到**：按需勾选「城中大事」中的十四日推演与开幕签到。

## 界面预览

![MaaSilverPalace 图形界面预览](./docs/images/gui-preview.png)

## 使用须知与常见问题

- **为什么需要管理员权限**：《白银之城》客户端运行在较高权限级别，Windows UIPI 机制要求自动化程序同样以管理员身份运行才能正常发送后台输入。
- **窗口与分辨率**：支持 `1280×720`、`1920×1080` 等 16:9 窗口化分辨率，程序会自动归一化坐标；运行期间请勿最小化游戏窗口。
- **后台模式与 3D 战斗**：日常与小游戏走 Win32 后台窗口消息交互（仍会向游戏窗口发送光标消息，建议挂机空闲时运行）；进入 3D 战斗、悬赏与镜头对齐时会短暂切换至前台，并在结束后自动解除置顶。
- **任务与预设**：顶部预设页签提供 `日常一条龙`、`快速收菜`、`清体与战斗` 与 `红藤秘弈专刷`，全部预设均包含完整 12 项任务，可自由勾选启停；红藤秘弈与咖啡工坊默认结算领奖，如需仅刷漫游活跃可切换为「跳过领奖」。
- **杀毒软件误报**：压缩包内置便携 Python 运行时、MaaFramework 与 MXU 可执行文件，如被拦截请将解压目录加入白名单。

## 参与反馈与贡献

- **玩家反馈**：遇到卡顿、识别失败或想适配新活动，直接提 [Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues/new/choose)，随手附上截图或 `debug/maafw.log` 即可。
- **参与贡献**：欢迎修坐标、补英文适配与开发新模块；欢迎 Vibe Coding（请在 PR 描述注明所用模型与强度），详见 [CONTRIBUTING.md](./CONTRIBUTING.md)。本项目遵循 `AGPL-3.0`，且不接受来自 Anthropic 或 Claude 参与生成的提交。

## 命令行与开发者文档

日常玩家只需使用图形界面；`maasp` 命令行面向 Agent 集成、离线排查与进阶用户：

- **参与贡献指南**：[CONTRIBUTING.md](./CONTRIBUTING.md)

- **CLI 与 Agent 接入指南**：[docs/cli-and-agent.md](./docs/cli-and-agent.md)
- **文档总索引**：[docs/INDEX.md](./docs/INDEX.md)
- **仓库与分层拓扑**：[INDEX.md](./INDEX.md) / [ARCHITECTURE_MAP.md](./ARCHITECTURE_MAP.md)
- **协作者与 Agent 规范**：[AGENTS.md](./AGENTS.md)
- **第三方许可声明**：[THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

## 开源协议

本项目基于 [AGPL-3.0](./LICENSE) 开源；另声明：不接受 Anthropic 与 Claude 相关方的参与贡献；引入的上游第三方组件仍遵循各自原许可协议，详见 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)。

## 致谢

- [MaaFramework](https://github.com/MaaXYZ/MaaFramework)：基于图像识别的新一代自动化框架
- [MXU](https://github.com/MaaXYZ/MXU)：基于 MaaFramework PI v2 协议的通用桌面 GUI 客户端
- 社区开源资产与致谢清单见 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

[![Contributors](https://contrib.rocks/image?repo=ArsvineZhu/MaaSilverPalace&max=100)](https://github.com/ArsvineZhu/MaaSilverPalace/graphs/contributors)
