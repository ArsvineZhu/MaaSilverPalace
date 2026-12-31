《白银之城》跨平台开源自动化助手，版本 `{{VERSION}}`。

### 下载

| 适用平台           | 下载链接                                  |                体积 | 说明                                             |
| ------------------ | ----------------------------------------- | ------------------: | ------------------------------------------------ |
| **Windows 在线包** | [下载 Windows 在线包]({{WIN_ONLINE_URL}}) | {{WIN_ONLINE_SIZE}} | 解压后运行 `MaaSilverPalace-Setup.exe` 安装同版完整包 |
| **Windows 完整版** | [下载 Windows 完整版]({{WIN_FULL_URL}})   |   {{WIN_FULL_SIZE}} | 离线即用，解压后无需联网下载组件                 |
| **Linux x86_64**   | [下载 Linux 完整版]({{LINUX_FULL_URL}})   | {{LINUX_FULL_SIZE}} | 解压后运行 `./MaaSilverPalace`                   |
{{MACOS_ROW}}

校验文件：[SHA256SUMS.txt]({{SUMS_URL}}) · [Mirror酱高速下载](https://mirrorchyan.com/zh/projects?rid=MaaSilverPalace)

### 上手前准备

- **窗口设置**：游戏设为 `16:9` 窗口模式，推荐 `1280×720` 或 `1920×1080`。运行期间请保持窗口可见、不要全屏或最小化，建议关闭 Windows Auto-HDR。
- **目录与权限**：Windows 请解压至纯英文短路径（如 `D:\MaaSilverPalace`），在线包先运行 `MaaSilverPalace-Setup.exe`，再右键 `MaaSilverPalace.exe` 选择「以管理员身份运行」。
- **入口切换**：从 1.1.2 或更早版本升级时，备份原目录的 `config/` 和自定义 `PI_USER_DATA_DIR`，将新版解压至新目录。旧版更新后若仍打开 MXU，请关闭并运行新版 `MaaSilverPalace.exe`。
- **预设与选项**：顶部切换预设（`日常一条龙` / `小游戏专刷` / `开荒辅助`），左侧勾选任务并点击任务名在右侧展开详细选项；快捷键绑定与通用战斗设置统一在左侧或顶部「设置 → 任务设置」中调整。
- **已知边界**：3D 空间导航与复杂地形寻路仍在持续打磨，希尔伯特旅馆换房及部分战后领奖偶发偏差，欢迎附日志反馈。

> 纯视觉图像识别，不读取或修改游戏内存、不注入、不破解；遵循 `AGPL-3.0` 开源协议。
> 遇到问题请附截图与 `debug/` 日志反馈至 QQ 群 `1125166753` 或 [GitHub Issues]({{REPO_URL}}/issues)。

### 更新日志

{{CHANGELOG_BODY}}

{{COMPARE_LINE}}
