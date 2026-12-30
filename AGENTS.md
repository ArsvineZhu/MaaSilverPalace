# MaaSilverPalace (MaaSP) Agent 协作契约

**MaaSilverPalace** 基于 MaaFramework 6.0 与 Go + C++20 原生 Agent 构建《白银之城》自动化工具，核心链路为：`assets/interface.json` + `assets/tasks/**/*.json` -> `assets/resource/**/pipeline/**/*.json` -> Go Agent (`internal/`) + C++20 `native/sp_native/`。**Pipeline 管流程，原生算法核管难点**；代码库只反映当前真实架构与未来演进，历史由 `git` 记录。

## 1. 强制技能路由门禁（动手前必读）

修改任何文件前，先按任务类型读取对应上位通用协议层与下位项目增量层 Skill（总表见 [.agents/skills/README.md](.agents/skills/README.md)）：

| 任务类型                                                               | 必读上位通用协议层                                         | 叠加必读项目增量层                                       |
| :--------------------------------------------------------------------- | :--------------------------------------------------------- | :------------------------------------------------------- |
| 核查任何 MaaFW / PI V2 / Binding 字段名、默认值与版本支持              | [maallmwiki](.agents/skills/maallmwiki/SKILL.md)           | 本地缓存 `.cache/maallmwiki/` 与 `.cache/maafw-docs/`    |
| Pipeline JSON（识别、动作、`next`、`wait_freezes`、覆盖层）            | [maafw-pipeline](.agents/skills/maafw-pipeline/SKILL.md)   | [pipeline-guide](.agents/skills/pipeline-guide/SKILL.md) |
| `assets/interface.json`、`assets/tasks/**/*.json`、`assets/locales/**` | [maafw-interface](.agents/skills/maafw-interface/SKILL.md) | —                                                        |
| Go Custom / 视觉 / 3C / `host` 注册 / C++20 `native/sp_native`         | [maafw-custom](.agents/skills/maafw-custom/SKILL.md)       | [go-agent-guide](.agents/skills/go-agent-guide/SKILL.md) |
| 在线调试、识别未命中、点击偏移、卡死定位、PR 前验收                    | [maafw-debug](.agents/skills/maafw-debug/SKILL.md)         | 按定位层交接 `pipeline-guide` 或 `go-agent-guide`        |

## 2. 仓库拓扑与单一真相源边界

- `assets/`：对外接口（`interface.json`、`tasks/`）、多语系文案（`locales/`）、基准管线与模板（`resource/base/`）及薄覆盖层（`resource/en_us/`、`resource_adb/`）。
- `data/`：业务域结构化静态数据与规则表。
- `internal/`：五层单向 DAG：`L0 contract/config/platform <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli <- L5 cmd/* + tools/*`。
- `native/sp_native/`：C++20 原生动态库（`SilverCue` 音画融合、`LocateMinimapLCN` 缓存式 LCN 金字塔），经 `purego` FFI 调用。
- `tools/`：Schema 与结构门禁（`tools/validate_schema.py`、`tools/archgate`、`tools/schema/custom.{action,recognition}.schema.json`）。
- `scripts/`：原生库构建（`build_sp_native.py`）、本地装配与分层验收（`verify_repo.py`）。
- `docs/`：Diátaxis 分类文档，总索引见 [docs/README.md](docs/README.md)。
- **读写分离**：安装目录只读；运行日志、`diag.jsonl`、调试抓帧与 `LocalStateStore`（`state/local_state.json`）一律写入 `PI_USER_DATA_DIR`。

## 3. 构建、格式化与分层验收命令

```bash
uv sync                                    # 安装开发期 Python 校验与构建依赖
pnpm install                               # 安装 Prettier 与 maa-tools（要求 Node.js >= 22）
uv run python scripts/build_sp_native.py   # 编译 C++20 sp_native 动态库
uv run setup-workspace                     # 装配 install/ 本地热重载工作区

pnpm format                                # 格式化 assets/**/*.{json,jsonc}
pnpm format:docs                           # 格式化 **/*.md
pnpm check                                 # 运行 maa-tools check 静态检查

uv run python scripts/verify_repo.py --fast   # 极速校验：contracts + schemas + pipelines
uv run python scripts/verify_repo.py --dev    # 开发期校验：静态门禁 + archgate + lint + tests-fast
uv run python scripts/verify_repo.py --final  # 发版/合入前全仓终态验收（含三平台构建与 C++ 集成测试）
```

## 4. 不可妥协的工程与游戏安全不变量

- **Pipeline 优先与证据优先**：2D 界面跳转、菜单选关、弹窗与领奖优先用纯 Pipeline 表达。所有坐标、`roi`、OCR `expected` 与阈值必须基于 `1280×720`（关闭 HDR 与滤镜）真实 MaaFramework / MSE / MaaDebugger 抓帧或 `PI_USER_DATA_DIR/debug/`，禁止凭空猜词猜数。
- **管线写法硬约束**：注释统一用 JSONC `//` 或 `"desc"` / `"_desc"`，禁止使用 `"doc"`。失败路径统一走 `Action_ReturnFalse`（返回 false 的动作）；禁止堆砌盲目 `post_delay`、`max_hit` 或 `on_error` 掩盖识别根因。
- **语义游戏安全红线：不付费、不抽卡**：`Scene_RedlineGuard` 语义拦截充值、付费直购与抽卡/唤灵/招募界面；消耗体力、空闲行程、银币或礼物的选项默认必须为 `false` / `"none"`。
- **Go / C++ 句柄与并发安全**：
  - `GetController()` / `GetResource()` 全仓仅限 `internal/platform/session.go` 创建 `platform.Session` 时各调用一次（`AG-03`）。
  - 跨帧留存或比对图像必须先调用 `vision.CloneRGBA` / `platform.CloneROI`。
  - `vision`/`c3`/`ariadne`/`domain/*` 严禁裸起 `go func()`（`AG-04`）。
  - 所有 3D / 战斗按键必须经 `c3.ResolveLayout(sess)` 解析（`Session.NodeActionVK` + `config.Input.Keymap`），并由 `InputBus.ReleaseOwned()` 仅释放本进程持有按键。
  - `sp_native` FFI 句柄访问必须以 `sync.RWMutex` 保护。
- **人类负责制**：设计决策、代码审查与 PR 质量由人类开发者负责；未通过实机或对应校验命令的改动不得声称已通过。

## 5. 分支工作流与提交规范

- **所有日常开发、修复与 PR 必须从 `dev` 切出并合入 `dev`**：
  ```bash
  git fetch origin dev && git checkout -b <type>/<slug> origin/dev
  ```
- `main` 仅接收版本发布（`dev -> main`）或紧急热修（`hotfix/* -> main`），由 CI `branch-gate` 强制校验。
- 提交信息统一使用中文 Conventional Commits：`<type>(<scope>): <中文摘要>`（`feat`/`fix`/`refactor`/`perf`/`docs`/`test`/`chore`）。
- 关联文档：[docs/README.md](docs/README.md) · [docs/development/coding-standards.md](docs/development/coding-standards.md) · [docs/development/tooling.md](docs/development/tooling.md) · [docs/development/playbook.md](docs/development/playbook.md) · [docs/architecture/principles.md](docs/architecture/principles.md)。
