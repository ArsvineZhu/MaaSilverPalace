<!-- markdownlint-disable MD033 MD041 -->
<p align="center">
  <img alt="MaaSilverPalace Logo" src="./assets/branding/logo-512.png" width="220" height="220" />
</p>

<div align="center">

# MaaSilverPalace

《白银之城》免费开源自动化助手，支持日常一条龙、小游戏推图、历练清体力、悬赏缉录、旅馆周常与开荒辅助。下载解压即可使用。

[![MirrorChyan](https://img.shields.io/badge/Mirror酱-高速下载与更新-5B6CF9)](https://mirrorchyan.com/zh/projects?rid=MaaSilverPalace)
[![Release](https://img.shields.io/github/v/release/ArsvineZhu/MaaSilverPalace?label=release)](https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/ArsvineZhu/MaaSilverPalace/total?label=downloads)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![QQ Group](https://img.shields.io/badge/QQ群-1125166753-12B7F5)](https://github.com/ArsvineZhu/MaaSilverPalace/issues)
[![Platform](https://img.shields.io/badge/platform-Win%20%7C%20Linux%20%7C%20macOS%20%7C%20ADB-blueviolet)](https://github.com/ArsvineZhu/MaaSilverPalace/releases)
[![Website](https://img.shields.io/badge/website-maasp.arsvine.com-E85D2A)](https://maasp.arsvine.com)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue)](./LICENSE)
[![Stars](https://img.shields.io/github/stars/ArsvineZhu/MaaSilverPalace?style=flat)](https://github.com/ArsvineZhu/MaaSilverPalace/stargazers)

**[Mirror 酱高速下载](https://mirrorchyan.com/zh/projects?rid=MaaSilverPalace)** · **[GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases)** · **[项目官网](https://maasp.arsvine.com)**

简体中文 | [English](./README.en.md)

</div>

> **官服 / B 服 / 国际服通用**，下载解压直接双击运行，支持定时启动与后台挂机。日常收取、红藤秘弈自动打牌推图、咖啡工坊自动出餐、历练清体力、悬赏缉录、希尔伯特旅馆与主线开荒全部内置，按需勾选；全程仅识图模拟操作，不改游戏内存，不碰充值与抽卡。

> [!IMPORTANT]
> 使用前请阅读[用户协议](./TERMS_OF_SERVICE.md)，了解账户风险、社区传播规范及第三方服务责任。

---

## 立即下载

任选下方渠道下载，解压到不含中文的路径（如 `D:\MaaSilverPalace`）即可直接使用：

| 下载渠道                                                                            | 推荐版本                   | 说明                                                                                      |
| :---------------------------------------------------------------------------------- | :------------------------- | :---------------------------------------------------------------------------------------- |
| **[GitHub Releases](https://github.com/ArsvineZhu/MaaSilverPalace/releases)**       | 在线安装包 / 离线完整包    | 免费直下，无需 CDK。在线包运行 `MaaSilverPalace-Setup.exe` 下载同版完整包，安装后自动启动 |
| **[Mirror 酱 · 高速下载](https://mirrorchyan.com/zh/projects?rid=MaaSilverPalace)** | Win / Linux / macOS 完整版 | **需要 Mirror酱 CDK**；国内高速节点，支持软件内一键自动增量更新                           |

> [!TIP]
> **玩家交流与反馈 QQ 群：`1125166753`** — 挂机遇到卡顿、识别偏差或需要适配新玩法，直接进群发截图或 `debug/` 日志响应最快。

---

## 界面预览

<table>
  <tr>
    <td align="center" width="33%">
      <img src="./docs/images/showcase-sg.png" alt="红藤秘弈自动求解实机画面" /><br />
      <sub><strong>红藤秘弈</strong> 自动牌局求解与构筑</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/images/showcase-coffee.png" alt="咖啡工坊自动配料出餐实机画面" /><br />
      <sub><strong>咖啡工坊</strong> 自动配料、控火候与打奶泡</sub>
    </td>
    <td align="center" width="33%">
      <img src="./docs/images/showcase-combat.png" alt="历练 3D 简化战斗实机画面" /><br />
      <sub><strong>历练清体力</strong> 3D 简化战斗与自动结算</sub>
    </td>
  </tr>
</table>

![MaaSilverPalace 图形界面预览](./docs/images/gui-preview.png)

## 功能一览与实测状态

内置三套开箱预设（**日常一条龙** / **小游戏专刷** / **开荒辅助**），所有花体力、花空闲行程或花银币的项目都可独立开关并设保留下限：

| 模块                    | 能帮你做什么                                                                                                                                              | 当前状态 |
| :---------------------- | :-------------------------------------------------------------------------------------------------------------------------------------------------------- | :------: |
| **🚀 进游与日常一条龙** | 自动接管或拉起官服、B 服与国际服，等待 B 服扫码登录，领取首登月卡、活动签到、邮件、产业收益、城中漫游、侦探行令免费档位、探索与成就奖励，跑完可自动关游戏 |    ✅    |
| **🎁 发报、赠礼与商港** | 自动填写每日发报，按角色喜好和礼物品质赠送 1–3 份，支持恢复事务所邀请位置。商港按白名单购买，可设置银币保留额与购买上限                                   |    ✅    |
| **🃏 红藤秘弈**         | 自动选牌与商店构筑，支持难度 I–VIII、6 名角色与红藤之末。可自动选择最高难度、连续推进全部角色，设置失败重试或跳过奖励刷活跃                               |    ✅    |
| **☕ 咖啡工坊**         | 支持日常营业与峰值营业，自动选择已解锁关卡、配料、控火候和打奶泡。可跳过奖励，补体仅使用背包计划表                                                        |    ✅    |
| **⚔️ 历练清体力**       | 覆盖全部 24 座副本与培养目标，支持简化战斗、体力保留、双倍降单倍与战后自动寻路领奖，结束后还原游戏设置                                                    |    ✅    |
| **📜 悬赏缉录**         | 自动接取悬赏、完成前置战斗与线索观察，寻路至大悬赏并领取奖励后返回                                                                                        |    ✅    |
| **🧭 一键开荒辅助**     | 中英文自动跳过剧情与翻页教程，支持电脑与手机端。Windows 额外支持自动钩索、F 键交互与战斗辅助                                                              |    ✅    |
| **🏨 希尔伯特旅馆**     | 自动入馆清房、选择催化剂与礼宾卡。支持连续刷等级、设置次数与运行时间，达到目标后结算并离店                                                                |    ✅    |

## 三步开始挂机

如需从第三方调度器启动，OKM 使用完整包根目录的 `MaaSilverPalace.exe --autostart --quit-after-run`；AUTO-MAS 可新建 MFW 托管并导入解压后的完整包目录。在托管中选择 Windows 前台控制器、游戏资源语言和任务预设，按实际服务器渠道设置启动游戏前置任务。

1. **把游戏设为窗口模式**：启动《白银之城》，画面设为 **`16:9` 窗口化**（推荐 `1280×720` 或 `1920×1080`），挂机期间不要最小化或切全屏，建议关闭 Windows Auto-HDR。
2. **管理员身份打开软件**：右键解压目录里的 `MaaSilverPalace.exe` 选择「以管理员身份运行」；选中 `SilverPalace` 窗口。普通日常可使用后台窗口，历练、悬赏、旅馆、开荒辅助与小游戏请选择前台窗口。
3. **选一套预设直接开跑**：
   - 顶部选预设（`日常一条龙` / `小游戏专刷` / `开荒辅助`），左侧勾任务，点任务名可在右侧改详细设置；
   - 服务器渠道（官服 / B 服 / 国际服）、首登月卡与通用战斗设置统一在左侧 **「设置 → 任务设置」** 里调整；
   - 点 **开始任务** 即可挂机，遇到需要扫码登录、异常拦截或全部跑完时会自动弹窗或发桌面通知提醒。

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

---

## 常见问题与说明

- **会不会乱花钱、抽卡或吃药？** —— 不会。充值、哲人石、礼包与破幕抽卡界面均由全局安全红线（`Scene_RedlineGuard`）实时语义拦截并自动撤离；补体力与补空闲行程默认关闭，手动开启后也只使用背包里的稳定剂和行程计划表。
- **为什么 Windows 要管理员权限？** —— 游戏本体以较高权限运行，软件需要同等权限才能后台发送键鼠操作。
- **挂机时还能用电脑吗？** —— 菜单日常、红藤与咖啡工坊全程后台运行不抢鼠标；进入 3D 战斗或跑图时会短暂切到前台，结束后立刻归还焦点。
- **杀毒软件提示拦截？** —— 开源免费工具无数字签名偶尔会被误报，将解压文件夹加入信任区即可。
- **免责声明**：—— 本工具仅通过画面识别模拟操作，不读写游戏内存、不修改客户端，与《白银之城》官方无任何关联。自动化工具可能违反游戏官方规则，先阅读并理解官方要求。

## 反馈与参与贡献

- **玩家反馈**：遇到卡住、没点上、B 服/国际服界面差异或想要新功能，欢迎进 QQ 群 **`1125166753`** 或提 [GitHub Issues](https://github.com/ArsvineZhu/MaaSilverPalace/issues/new/choose)，随手附张截图和 `debug/` 日志就能帮上大忙。
- **开发者贡献**：日常开发默认在 **`dev`** 分支进行，欢迎提交 PR 到 `base: dev`（含 AI 辅助开发 / Vibe Coding，只需在 PR 末尾注明所用模型与推理强度，如 `Assisted by: Gemini 4 Neon (high)`。

<details>
<summary>开发者与工程文档</summary>

- **更新日志与贡献指南**：[CHANGELOG.md](./CHANGELOG.md)、[CONTRIBUTING.md](./CONTRIBUTING.md)
- **模块化游戏交互层级**：[docs/domains/topology/README.md](./docs/domains/topology/README.md)
- **工具链与 MSE 手册**：[docs/development/tooling.md](./docs/development/tooling.md)、[docs/development/cli-and-agent.md](./docs/development/cli-and-agent.md)
- **架构决策与工程手册**：[docs/architecture/design-decisions.md](./docs/architecture/design-decisions.md)、[docs/development/playbook.md](./docs/development/playbook.md)
- **文档索引与协作规范**：[docs/README.md](./docs/README.md)、[AGENTS.md](./AGENTS.md)、[THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

</details>

## 声明与致谢

- 本软件代码基于 [AGPL-3.0](./LICENSE) 开源；上游组件遵循各自许可协议，详见 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)。
- 本软件 logo（由 [SodaCodeSave](https://github.com/SodaCodeSave) 授权提供）及版本徽章（`assets/branding/`、`assets/locales/logo.png`）并未使用 AGPL-3.0 协议开源，原作者及软件全体开发者保留所有权利。不得以 AGPL-3.0 协议已授权为由在未经授权的情况下使用本软件 logo 及徽章，不得在未经授权的情况下将其用于任何商业用途。
- 基于 [MaaFramework](https://github.com/MaaXYZ/MaaFramework)、[maa-framework-go](https://github.com/MaaXYZ/maa-framework-go) 与 [MXU](https://github.com/MaaXYZ/MXU) 构建，感谢 MAA 开源社区生态。

---

[![Contributors](https://contrib.rocks/image?repo=ArsvineZhu/MaaSilverPalace&max=100&v=2)](https://github.com/ArsvineZhu/MaaSilverPalace/graphs/contributors)
