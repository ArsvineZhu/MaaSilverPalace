# MaaSP 启动入口、在线安装及 OK 脚本管家接入实施计划

**目标**：采用 MaaEnd 已经使用的 MXU 直接发行方式，统一玩家启动和外部调度入口；保留轻量在线安装，完成 OK Manager（OKM）的正式收录。最终只维护一套实际运行的任务系统、一种完整发行包布局、一套用户任务配置。

**现状基线**：MaaSilverPalace 本地 dev（ba79e45，1.1.2）；OKM 本地 feat/maasp-catalog（基于 main 98ed917，0.1.68）。MaaSP 工作区已有用户正在开发的未提交改动，实施时另建工作树或基于明确的干净提交处理发行代码。不要覆盖、暂存或混入用户现有业务改动。本计划写入文档而非执行变更。

## 1. 采用的架构

MaaEnd 在打包时直接复制 MXU 的可执行文件为 MaaEnd.exe（Unix 为 MaaEnd），Windows 通过 rcedit 替换图标；它不使用常驻自制启动器。OKM 同时用该 exe 打开界面和执行定时队列。

MaaSP 应采用同样的入口。现有 cmd/launcher 的运行期间实质行为是检查依赖、调用 cmd.Start 拉起 MXU 后释放子进程。在线安装的下载功能仍有价值，独立成为首次安装器。CLI 保持自己的用途，不另外实现一套 OKM 专用运行器。

| 入口 | 职责 |
| --- | --- |
| MaaSilverPalace.exe（MXU） | 正常打开界面、读取 PI、用户配置、执行任务、更新 |
| MaaSilverPalace-Setup.exe（Go，仅 Windows 在线包） | 下载并解压同版完整发行包，首次安装完成后启动主程序 |
| agent/maasp.exe（Go） | MaaFramework Agent、现有独立 CLI；保持现有入口和语义 |
| OKM | 安装/更新、打开软件、定时调度、等待真实执行结果 |

完整包包含根目录 MaaSilverPalace.exe、interface.json、BUILD_INFO.json、agent/maasp.exe、agent/sp_native.dll、maafw/、resource/、resource_adb/、tasks/、locales/、data/ 及许可、使用文档。没有第二个 mxu.exe，也没有 Setup、安装清单、下载缓存等安装阶段组件。Linux 和 macOS 采用同样的根目录布局及无扩展名入口，保留现有跨平台 Agent、动态库和 MXU 必需文件。

在线包改为仅包含安装器、对应发行包清单及简要使用说明/许可。安装器下载已经发布的同版完整 ZIP；不再分别下载 MXU、MaaFramework、OCR 模型再拼出另一套目录。这是方案中的一个重要简化：完整包成为唯一运行环境来源，在线安装器与 OKM 安装之后得到相同内容。保留现有下载镜像、进度展示和错误提示中有价值的部分。

不改变业务 Pipeline、战斗逻辑、任务预设、消耗确认、MaaFramework 协议版本、用户键位或配置结构。不增加新框架、自制 GUI、重复任务调度器、运行时代理层。MaaSP 当前客户端仍以 Windows 本地桌面为实际支持的 OKM 场景。

### 当前实际问题

- 1.1.2 完整包根目录同时有 MaaSilverPalace.exe（自制 Go 启动器）和 mxu.exe（真正 GUI）。OKM 若直接调用前者，stdout/stderr 和真实退出状态不能经该启动器回传。
- MXU 当前最新稳定版 v2.13.1 的 App.tsx 自动执行逻辑：未配置实例时可能一直打开界面；启动失败未必经过 running → idle；任务结束后 --quit-after-run 固定 exit(0)。必须解决外部调度结果的真实语义。
- 现有 CLI daily run 能汇总 Completed/Failed/Stopped，但使用独立 DailyProfile、存在启动游戏和控制器分工差异。把它直接当 OKM 入口会与 MXU 内保存的玩家任务实例形成两套配置。因此本轮使用 MXU，而不是修改 CLI 以承接 GUI 调度。
- 旧版 MXU 更新器默认覆盖新版包中同名目录和文件；Tauri relaunch 会重启当前可执行文件。旧版正在运行的文件是 mxu.exe，新主程序是 MaaSilverPalace.exe；自动重启后有可能仍执行旧文件。换入口须安排一次清晰的用户更新指引，之后恢复正常原生更新流程。

## 2. 实施顺序与依赖

MaaSP 发行入口与在线安装改造 → MXU 自动执行退出契约 → Beta 在真实 Windows 环境确认 → 正式发行并发布完整包 / Mirror酱 → OKM 清单指向新入口并完成真实运行 → 向 OKM 提交收录 PR。

前两项可在各自仓库独立准备，优先在同一正式版交付；若 MXU 上游修复尚未发布，MaaSP 可以先发行新的入口和安装器，OKM 自动执行收录留待契约落实。不要先把旧版 1.1.2 当作新入口提交 OKM；现有本地清单只适用于旧布局，需在新版发布后更新。计划不指定下一版版本号，沿当前 release 工作流选定。


## 3. MaaSP 发行与启动入口

### 阶段 A：完整包只提供一个 GUI 主程序

涉及文件：scripts/bundle_release.py、scripts/setup_workspace.py、tools/verify/build_test.py、tests/unit/release/test_bundle_release.py、assets/branding/README.md。

- [ ] 将 _compile_go_binaries 拆清职责：只编译现有 cmd/maasp 到 agent/maasp(.exe)，继续生成 interface.json 的版本、复制 sp_native。不要再在完整发行包或本地开发工作区编译 cmd/launcher。安装器仅在在线包的单独构建步骤编译。
- [ ] 统一组装 MXU 的入口：复用现有归档提取函数，新增一个小型共用函数（例如 install_mxu(archive_path: Path, stage_root: Path, target: TargetSpec) -> Path），由 _populate_full_runtime 和 _ensure_mxu 共同调用。使用当前固定的 MXU_TAG 及实际归档布局：
  - Windows: mxu.exe → MaaSilverPalace.exe；
  - Linux: mxu → MaaSilverPalace；
  - macOS: mxu.app/Contents/MacOS/mxu → 根目录 MaaSilverPalace，采用 MaaEnd 的现行 portable 方式。检查该版本归档的 sidecar 与资源目录，保留其真正需要的内容及可执行权限；不要把整份已无用的上游应用包再复制成第二个入口。
  选择已知的该版本平台入口，入口缺失直接报构建错误。现有 MAAFW、OCR、Agent、native library 和用户资源装配维持不变。不拆分出额外服务。
- [ ] 保留产品品牌。界面依旧由 interface.json 的 name/icon（locales/logo.png）定义。Windows 主程序用仓库已有 assets/branding/logo.ico，参考 MaaEnd 的 rcedit v2.0.0 构建步骤替换 exe 图标；工具只在开发/打包时使用，固定版本且缓存，不把工具分发给玩家。不要重复生成 Logo 或用自制 Go 包装器获得图标。保持本项目现有提权/Win32 controller 指引，不擅自修改 MXU 权限策略。
- [ ] 本地 setup-workspace 使用同一个 MXU 组装入口，_mxu_present 检查 MaaSilverPalace(.exe)；刷新上游版本时替换该文件。_build_go_runtime 只编译 Agent/native；--launch 直接启动主程序，工作目录保持 install。旧 install 是生成目录，需要更新时由用户关闭旧进程后重新装配，避免误删 config/。
- [ ] 修改现有 release 单元测试：构造上游归档 fixture，调用新函数确认根目录规范名称、无原 mxu.exe、实际内容/Unix 权限正确；macOS fixture 使用真实 .app 路径。沿用现有根目录 ZIP 测试。Windows beta 包以真实上游 MXU 验证 Logo、主程序和实际界面加载，不能把改名后的伪造测试 exe 当成最终启动测试。

### 阶段 B：在线包独立安装器

涉及文件：cmd/launcher/main.go、cmd/launcher/rsrc_windows_amd64.syso、internal/launcher/{launch,bootstrap,manifest,readiness,ui,console_windows,console_other}.go、scripts/bundle_release.py、tests/unit/launcher/launcher_test.go、tools/archgate/{rules,syntax}.go。

- [ ] 重命名为 cmd/setup 和 internal/setup，保持原有下载与终端界面代码中可复用的部分。将旧 Package/Layer 路径及架构文档同步改为 setup，一次性删除旧入口；不用别名、兼容命令层或重复包。安装器文件名 MaaSilverPalace-Setup.exe，在线 ZIP 改名 MaaSilverPalace-Setup-win-x86_64-<version>.zip，与完整包采用不同前缀；保留 Windows 轻量分发入口，不新增 Linux/macOS 安装器。这样 OKM 只用一个普通通配符确定完整包，不会误下载在线安装包，也不限制版本号长度。
- [ ] 完整 ZIP 必须先生成。online 构建直接读取同一 version/channel/platform 的完整 ZIP；用其实际 SHA-256 生成 setup/bootstrap_manifest.json，结构收敛为 version、name、sha256、urls（一份完整归档，固定发布版本，不使用 latest）。URL 为 https://github.com/ArsvineZhu/MaaSilverPalace/releases/download/<version>/MaaSilverPalace-win-x86_64-<version>.zip 及已有镜像地址。--bundle both 先 full 后 online；单独 --bundle online 必须消费同版本已经存在的完整 ZIP，否则明确报错。清单由打包器生成，不在运行时从不可信镜像获取预期哈希。
- [ ] 安装器只负责首次安装：以自身所在目录为默认目标，可继续使用 --app-dir、--no-mirror、--no-launch。利用已有 DownloadWithFallback、verifyFileSHA256、解压工具及显示进度的实用代码。下载到临时目录，校验完整 ZIP 后按应用根目录解压，不另外复制资源，不保留原本单独下载的 MXU/MAAFW/OCR 文件。复用或简化现有 ZIP 路径校验，不能把内容解压到目标目录之外。完整包的 LICENSE 等文件应正常解压，不沿用跳过上游归档 LICENSE 的过滤规则。安装成功清除安装过程中产生的临时文件/下载缓存；已有软件目录或用户配置时不静默覆盖用户数据。
- [ ] 运行时不再有“六阶段组件就绪”的逻辑：仅保留下载、校验、解压、启动所需的错误处理和简洁进度。去掉 artifact 分组、按组件安装、ready stamp、中间 MXU 查找和 --repair 等已经被淘汰的入口；安装器完成后不参与正常启动，也不制作完整包中的安装器副本。保留 --no-launch 便于从 CD 与用户脚本启动纯安装。
- [ ] 用户双击 Setup 后下载并安装，成功启动 MaaSilverPalace.exe 后退出。下载中断可以重试；错误需给出实际失败步骤，退出非零，未完成包不得被判断为已经安装。不要让安装器冒充队列执行器，也无须自我删除正在运行的 exe。
- [ ] 以现有 launcher 下载测试改成 setup 的单包测试：本地 HTTP fixture 提供完整 ZIP，成功安装后核对同版主程序、Agent、native、OCR；错误哈希或截断不得创建有效入口；已有安装目录/配置不被清空，失败/成功后清除属于本次安装的临时文件。直接用现有测试 HTTP server 方案，避免在产品代码中新增测试专用分支。

### 阶段 C：更新、构建发布与文档

涉及文件：.github/workflows/{cd,ci,publish-release,mirrorchyan_release,mirrorchyan_release_note}.yml、scripts/render_release_notes.py、docs/templates/RELEASE_NOTES.md、README.md、docs/QUICKSTART.txt、docs/development/{cli-and-agent,tooling}.md、docs/architecture/{principles,topology}.md、CHANGELOG.md、AGENTS.md。

- [ ] CD Windows 完整包 smoke test 继续使用真实 ZIP、干净 PATH：检查实际根目录/Agent/native/OCR，执行 agent/maasp.exe daily plan --json，并使用新 MXU 已支持的不启动游戏的命令行检查（例如 --help，确认参数解析和正常退出）。废止完整包运行旧 launcher --check 的判断。
- [ ] 在线包测试在正式发布前用同次构建的完整 ZIP（临时本地 HTTP 服务、测试清单指定 URL 并保持实际 SHA-256），运行 MaaSilverPalace-Setup.exe --no-launch，检查安装后的入口和实际完整内容。不要让发布前 CI 下载还未发布的标签，也不要为 CI 修改产品分支。完整包文件名和 Mirror酱 RID 不变；更新 cd、publish-release、render_release_notes、下载链接（含官网若硬编码）中的在线包文件名，SHA256SUMS 覆盖本次上传的所有归档。
- [ ] 版本发布继续沿 dev → Beta → main → 正式版与 Mirror酱原有流程。macOS 仍由现有 job 后补，不为了 OKM 等待 macOS runner；Linux/macOS 结构检查按能力完成，不把 Windows OKM 标记为支持这两平台。
- [ ] 新版第一次从旧版迁移：旧 updater 按“新包同名项”覆盖，旧 mxu.exe 可能留存并被自身 relaunch。请在 Changelog 及下载指南明确该次入口切换建议使用新完整包/在线安装包在干净目录安装，保留已有玩家配置（先查实际 MXU config/PI_USER_DATA_DIR 位置），不增加常驻迁移器、不清理未知用户文件。实测旧版更新若会重新运行旧 mxu.exe，更新说明明确关闭后双击新的 MaaSilverPalace.exe，后续版本继续原生更新。检查新 → 新的 GitHub/Mirror酱自动更新能够替换并重启规范入口；若增量更新能删旧文件，需要使用 MXU 已有机制，不能自行造一套。
- [ ] README、快速上手和发行说明中区分两种正确用法：完整包解压 → MaaSilverPalace.exe，在线包解压 → MaaSilverPalace-Setup.exe → 自动启动主程序。保留管理员启动、玩家配置、现有官网/反馈信息；不让用户理解 MXU 内部实现。开发文档记录真实入口、CLI 参数、构建命令。同步架构图、archgate、跨平台 build 检查和原 launcher 路径引用。


## 4. MXU 的外部自动执行契约

这部分应提交给 MXU 上游（当前 MaaXYZ/MXU v2.13.1；MaaEnd 的源码仍使用 MistEO/MXU 地址）。问题在 MXU，不需要用 MaaSP launcher、OKM 日志解析或独立 CLI 进行补偿。先检查实施时最新稳定 MXU 是否已解决；若已经修复，直接升级并使用上游能力。

- [ ] 从 src/App.tsx 自动执行分支、dispatchAutoStartTasks、实际任务聚合状态、useMaaCallbackLogger.ts 与 src-tauri 进程退出命令梳理一次完整生命周期。使用 MXU 已存在的任务结果和实例状态，增加自动执行结束时的真实退出逻辑，而不是新增一套 task runner。
- [ ] 自动运行的明确契约：

| 调用/结果 | 最终行为 |
| --- | --- |
| MaaSilverPalace.exe（无参数） | 按当前 MXU 普通 GUI 使用方式启动，人工操作不受影响 |
| --autostart --quit-after-run | 运行用户在 MXU 中选定的自动执行实例；结束后退出 |
| --autostart -i "实例名称" --quit-after-run | 运行明确指定的已保存实例，优先于默认实例 |
| 任务全部成功 | 退出码 0 |
| 找不到实例、未配置自动执行、无可执行任务、无法启动游戏/预任务 | 明确说明原因并退出非零，不能停留在空界面 |
| 任务失败/被取消/用户中止 | 按 MXU 自身错误或取消终态退出非零，保留正常清理阶段 |
| 手动启动、未传 quit-after-run | 保留当前 GUI 持续打开行为 |

  建议统一 0 表示成功，1 表示任务或启动失败，取消可用 2（以上游既有退出码约定优先）。退出必须等任务结束、连接/Agent 资源释放与本来就会执行的设置还原后进行。若用户设置中允许失败后继续执行其他任务，保持这一行为，最后汇总失败结果。不要仅监视 isRunning 从 true 变 false 即直接 exit(0)；任务未真正启动也要形成明确终态。不要扩改正常的 GUI 手动执行。
- [ ] 使用 MXU 自己的现有测试工具，测试一次无实例、空任务、启动失败、全成功、任务失败、取消的实际状态转换和退出契约。重点是复用当前状态，而非增加测试专门通道、随机等待或模拟一个假的 MaaSP。
- [ ] 向 MXU 提交小而完整的上游 PR，附源码位置、使用场景（OKM/MaaEnd/MaaSP）、预期退出语义、已有测试。取得含修复的上游版本，再在 MaaSP 中调整唯一的 MXU_TAG。暂时不维护私有长期 fork；若上游合并需要时间，MaaSP 的发行入口和在线安装改造仍可先发行，OKM 的自动队列收录等待可靠退出契约。该依赖与外部 PR 状态要真实标注。
- [ ] 二次检查 MaaSP 任务失败能否正确传递到 MXU（例如 Action_ReturnFalse 真实失败，不映射成 StopTask 成功），复用现有 Pipeline 和 Agent 报告机制。仅处理实际阻塞外部执行的错误，不开启全业务代码重构。

## 5. OK Manager 收录

### 阶段 D：使用新发行包更新本地清单

仓库：https://github.com/ok-oldking/ok-manager，本地 C:\Users\Arsvine\.t3\projects\ok-manager，已有 feat/maasp-catalog 草稿。以实际最新 upstream main 为基础保留该草稿中的有效工作，检查当前版本的 manifest schema；不要同时改变 OKM 通用调度器。

修改 scripts/maasp.json、scripts/icons/maasp.png、README.md、docs/index.md、docs/en/index.md，以及既有 tests/ScriptManager.Tests/{ManifestAndInstallerTests,OkScriptCatalogTests}.cs。最终清单业务值如下（依据当前 OKM 字段命名，可直接实现）：

| 字段 | 值 |
| --- | --- |
| id | maasp |
| name | MaaSP（白银之城） |
| nameI18n.en | MaaSP (Silver Palace) |
| nameI18n.zh-Hant | MaaSP（白銀之城） |
| description | 《白银之城》自动化助手，支持日常、红藤秘弈、咖啡工坊、历练清体力和悬赏缉录。请先在 MaaSP 中配置任务与自动执行实例。 |
| descriptionI18n.en | Automation assistant for Silver Palace. Supports daily tasks, Scarlet Gambit, Coffeehouse, stamina farming and bounties. Configure tasks and the autostart instance in MaaSP first. |
| descriptionI18n.zh-Hant | 《白銀之城》自動化助手，支援日常、紅藤秘弈、咖啡工坊、歷練清體力和懸賞緝錄。請先在 MaaSP 中設定任務與啟動時自動執行的實例。 |
| category | 游戏自动化 |
| icon | icons/maasp.png |
| homepageUrl | https://github.com/ArsvineZhu/MaaSilverPalace |
| officialWebsiteUrl | https://maasp.arsvine.com/ |
| installDirectory | installed/maasp |
| executable | MaaSilverPalace.exe |
| arguments | 空字符串，点击打开使用正常 GUI |
| queueExecutable | 删除此字段，直接使用 executable |
| queueArguments | --autostart --quit-after-run |
| workingDirectory | 空字符串（OKM 默认安装目录） |
| outputEncoding | utf-8 |
| gameWindow.process | SilverPalaceClient-Win64-Shipping.exe |
| requiresAdmin | true |
| supportsChildSession | false |
| defaultSessionMode | MainDesktop |

sources 保留两项、此顺序：
1. MirrorChyan：resourceId=MaaSilverPalace，channel=stable，os=win，arch=x86_64，packageExtension=.zip，installerType=Archive，stripTopLevelDirectory=true。
2. GitHubRelease：repo=ArsvineZhu/MaaSilverPalace，assetPattern=MaaSilverPalace-win-x86_64-*.zip，includePrereleases=false，installerType=Archive，stripTopLevelDirectory=true。新版在线包不同前缀，不再需要按版本号字符数量写特殊匹配；核对新版正式发布资产已可下载后才能使用这个模式。旧发行版仍有同前缀 -online.zip，因此不可在仍以旧版为 latest 时提交该最终清单。默认正式版，不安装 Beta。

- [ ] 以 MXU 自身退出码作为队列成功/失败依据。删除草稿里的 queueFailurePattern（尤其是从其他项目借来的“本轮队列”表达式）；OKM 目前匹配失败日志后可能立即终止进程树，导致清理/还原中断。若最新 OKM 强制要求某启动失败模式，仅允许经 MXU 真实输出确认并能正常退出的启动阶段，遵循其等待退出机制；不以 OCR 文本/玩家日志判断成功。
- [ ] 相比 MaaEnd 清单，MaaSP 先支持 MainDesktop；目前没有独立子会话实机验证，禁止因为 MaaEnd 支持就直接将 supportsChildSession 设 true。两个软件在同一前台桌面上不要同时执行冲突任务，使用 OKM 原有队列，不新增特别的会话逻辑。
- [ ] 图标使用 SodaCodeSave 制作的项目 Logo，README 有独立版权说明，向作者确认 OKM 分发许可后提交该 PNG；若作者未许可，先取得其认可的可用图标，不侵犯 Logo 权利。
- [ ] 按 OKM 已有脚本清单规范更新 README / 简体与英文文档，以及三语言描述。遵循原有 LF 换行和约定，保留现有测试：扩展实际清单加载测试，断言 GUI 和队列同一 exe、实际参数、MainDesktop；资产测试包含新版完整包、Setup 在线包、Beta包（不选）、确认完整包命中。运行 dotnet test ScriptManager.sln。之前草稿的 50 项相关测试、全量 1071 项测试通过，仅代表旧草稿与旧包布局，最终须重新运行。

### 阶段 E：实际使用与提交 PR

- [ ] 下载新版正式完整包至独立测试安装目录，使用 OKM 自身安装渠道验证项目能够出现、下载、解压、识别安装版本、打开 GUI；Mirror酱以实际有 CDK 的合法账号验证，没 CDK 时采用 GitHub 渠道，不虚报 Mirror酱下载实测。确认实际根目录只有规范 GUI 文件。
- [ ] 在 GUI 配好真实玩家实例，并在 MXU 设置中将其选为自动执行实例；按照游戏实际使用场景选择账号、服务器、控制器、快捷键、任务选项。不硬编码消耗体力或资源的开关。
- [ ] 使用 OKM 启动一次经玩家同意的低风险真实任务队列。观察实际游戏连接、任务完成、设置还原（涉及该任务时）、MXU 退出、OKM 正确标记完成。另确认未配置自动执行实例的错误提示/非零退出和手动取消；不要用加速假任务或伪造截图替代这次真实运行。执行游戏任务前获得用户授权，当前没有授权自动操作游戏。
- [ ] 确认 OKM 的再次打开及更新不会生成第二份 GUI、不会调用旧 mxu.exe。用户已有独立安装时，优先遵循 OKM 已有目录发现和安装管理行为。不新增读取其他项目配置、替换旧用户数据的特殊代码。
- [ ] 根据 upstream .github/pull_request_template.md 提交正式收录 PR：说明新脚本清单、发行来源、GUI/队列同一入口、主桌面模式、测试结果、实际执行情况；使用官方流程，之后等待维护者评审。发送、提交和发行均按用户批准的范围操作。未实际发布新包、完成一轮队列或取得 Logo 分发许可时，草稿可保留但不能伪造已完成收录条件。

## 6. 完成标准

- 玩家双击 MaaSilverPalace.exe 就进入正式 GUI，安装依赖完整，界面保留正式品牌；在线安装完成后得到同版完整包布局。
- Windows 包内仅一个 GUI 主入口；Agent/CLI、原生库、任务资源仍存在且原有功能可用。完整包不附带自制启动器，开发与正式包同样使用 MXU 主程序。
- 官方 GitHub / Mirror酱的发布资产、下载说明、更新与本地开发路径对齐；旧入口切换说明明确，新版正常自更新；旧启动器及多组件 online bootstrap 的无用代码、引用和测试清理掉。
- OKM 可下载、识别、打开、更新 MaaSP，并执行用户真实保存的自动任务实例。成功、失败、取消、未配置实例均有真实结果。实际队列完成、应用退出及游戏设置还原不受额外启动器影响。
- 各仓库变更边界明确：MaaSP 发行、MXU 自动执行契约、OKM 声明式收录。无额外 Proxy、兼容 shim、第二配置体系、重复调度逻辑、临时调试代码或新增长期维护负担。

验证命令按项目现有入口执行：MaaSP 使用 uv run python scripts/verify_repo.py --dev、现有 release/setup 对应测试与实际构建；涉及跨平台编译时继续使用 --final 中对应范围。OKM 用 dotnet test ScriptManager.sln；MXU 以其上游项目现有测试命令为准。提交按各仓库原有规范分开，不混入任务资源或其他开发工作。

## 7. 参考来源

- MaaEnd 打包及改名：[install.yml](https://github.com/MaaEnd/MaaEnd/blob/v2/.github/workflows/install.yml#L348-L369)，Windows 图标处理 [同一工作流](https://github.com/MaaEnd/MaaEnd/blob/v2/.github/workflows/install.yml#L619-L625)。
- [MaaEnd OKM 清单](https://github.com/ok-oldking/ok-manager/blob/main/scripts/maaend.json)、[开发指引](https://github.com/ok-oldking/ok-manager/blob/main/docs/DEVELOPMENT.md)、[收录 PR 模板](https://github.com/ok-oldking/ok-manager/blob/main/.github/pull_request_template.md)。
- [MXU 最新稳定标签 v2.13.1](https://github.com/MaaXYZ/MXU/releases/tag/v2.13.1)、[自动执行入口](https://github.com/MaaXYZ/MXU/blob/v2.13.1/src/App.tsx#L1030-L1105)、[更新实现](https://github.com/MaaXYZ/MXU/blob/v2.13.1/src-tauri/src/commands/update.rs)、[更新后重启](https://github.com/MaaXYZ/MXU/blob/v2.13.1/src/services/updateService.ts#L1498-L1512)。
- MaaSP 本地代码基线 ba79e45；[公开仓库](https://github.com/ArsvineZhu/MaaSilverPalace)，[已发布 1.1.2](https://github.com/ArsvineZhu/MaaSilverPalace/releases/tag/1.1.2)。实际 1.1.2 完整包及旧清单已有下载和启动检查记录。
