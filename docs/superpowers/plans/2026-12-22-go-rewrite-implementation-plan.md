# MaaSilverPalace Go 重写分阶段实施计划（Superpowers Implementation Plan）

> **关联主规格**：[2026-12-22-go-rewrite-master-spec.md](../specs/2026-12-22-go-rewrite-master-spec.md)
> **执行原则**：按自底向上拓扑顺序一次性完成单态迁移，每阶段产出真实可编译、可验证的深模块，严禁遗留新旧双轨桥接层或过程脚手架。

---

## 阶段一：知识沉淀、Playbook 编纂与文档体系重构

- **Produces**:
  - `docs/superpowers/specs/2026-12-22-go-rewrite-master-spec.md`
  - `docs/superpowers/plans/2026-12-22-go-rewrite-implementation-plan.md`
  - `docs/playbook/PLAYBOOK.md`（系统固化 MaaEnd 4,400+ 提交考古提炼的 18 项生产级防坑铁律与 MaaSP 实机标定经验）
  - 重构 `docs/INDEX.md`（废除根级重复 `INDEX.md`）、`docs/architecture/`、`AGENTS.md`、`README.md`、`README.en.md`、`CONTRIBUTING.md`
- **Review Focus**:
  - 文档层级编号必须严格对齐五层 Go 架构（`L0 contract/config/platform` ← `L1 vision/c3` ← `L2 ariadne` ← `L3 domain/*` ← `L4 catalog/host/cli`），彻底清除已废弃的四层架构、`src/maasp/` 与内嵌 Python 打包描述。

---

## 阶段二：Go 模块初始化、单一配置注册表与编译级门禁工具链

- **Consumes**: `config/registry.toml`, `assets/branding/logo.ico`
- **Produces**:
  - `go.mod`, `go.sum`, `.golangci.yml`
  - `config/registry.toml`（扩充多服渠道与预检配置项）
  - `tools/configgen/main.go` → 生成 `internal/config/generated.go` 与 `internal/config/loader.go`
  - `tools/archgate/{main.go,rules.go,syntax.go,allow.toml}`（实现 `AG-01..AG-08` 编译级 AST/Types 检查）
- **Review Focus**:
  - `maa-framework-go/v4` 严格锁定 `v4.0.0`（`purego v0.11.1`，`CGO_ENABLED=0`），确保对 `MaaFramework v6.0.0+` 动态库零 `SymbolLookupError`。
  - `archgate` 必须使用 `golang.org/x/tools/go/packages` 类型信息精确拦截生产代码中 `internal/platform/session.go` 以外的任何 `.GetController()` / `.GetResource()` 调用。

---

## 阶段三：`L0` 契约与跨平台基座（`internal/contract`, `internal/config`, `internal/platform`）

- **Consumes**: `internal/config`
- **Produces**:
  - `internal/contract/{errors.go,geometry.go,channels.go,envelope.go}`
  - `internal/platform/{pienv.go,paths.go,viewport.go,diag.go,session.go,inputbus.go}`
  - `internal/platform/{parentwatch_windows.go,parentwatch_other.go,stderr_windows.go,stderr_other.go}`
  - `internal/platform/{win32_windows.go,win32_other.go,client_windows.go,client_other.go,preflight_windows.go,preflight_other.go}`
- **Review Focus**:
  - `GOOS=linux`、`GOOS=darwin`、`GOOS=windows` 在 `CGO_ENABLED=0` 下均须零警告编译通过。
  - `Session` 严格单次获取 `Controller`、`sync.Mutex` 串行化全部 Maa IPC 调用、`CacheImageInto` 复用 RGBA 帧并在点击入口强制校验右上角体力 `+` 红线。
  - `client_windows.go` 完整覆盖 `official_cn`、`bilibili_cn`（含 `PCGameSDK.dll` 检测与 B服启动器识别）、`global`（含 `explorer.exe` 中等完整性降权协议启动）与双阶段启动器唤醒。

---

## 阶段四：`L1` 纯 Go 视觉/3C 引擎与 `L2` Ariadne 场景路由

- **Consumes**: `internal/contract`, `internal/config`, `internal/platform`, `c3_layout.json`, `topology.json`, `settings_layout.json`, `approach_terms.json`
- **Produces**:
  - `internal/vision/{pixels.go,ncc.go,hsv.go,cc8.go,engine.go,locale.go}`
  - `internal/c3/{layout.go,c3_layout.json,actuators.go,minimap.go,compass.go,qte.go,servo.go,homing.go,skills.go,combat_kernel.go}`
  - `internal/ariadne/{uri.go,topology.go,topology.json,approach_terms.json,router.go,settings_guard.go,settings_layout.json,action.go}`
- **Review Focus**:
  - 零第三方 CGO 图像库依赖；NCC 遮罩排除、圆环 HSV 8 连通域、360° 视锥余弦点积与亚度抛物线插值须由同包表驱动单元测试覆盖边界精度与亚毫秒耗时。
  - `Ariadne` 支持 `sp://boot/bilibili_login` 恢复分支，所有右上角合法按钮（Home `(1179,42)`、小游戏关闭 `(1230,40)`）显式走 `allowRedline=true`，其余越界点击一律触发 `SAFETY_REDLINE_BLOCKED` 并调用 `PostStop()`。

---

## 阶段五：`L3` 六大零互导业务域迁移

- **Consumes**: `L0..L2`, `data/{combat,bounties,hilbert,coffeehouse,scarlet_gambit}/**`
- **Produces**:
  - `internal/domain/dailies/{tasks.go,profile.go,runner.go}`
  - `internal/domain/combat/{catalog.go,arena.go,action.go}`
  - `internal/domain/bounties/{layout.go,runner.go,action.go}`
  - `internal/domain/hilbert/{layout.go,runner.go,action.go}`
  - `internal/domain/coffeehouse/{models.go,vision.go,qte.go,planner.go,action.go}` + `data/coffeehouse/ui_layout.json`（及 `schemas/coffeehouse_layout.schema.json`）
  - `internal/domain/scarletgambit/{models.go,catalog.go,hands.go,compiler.go,scoring.go,search.go,consumables.go,shop.go,recognizers.go,actions.go}`
- **Review Focus**:
  - `archgate` `AG-01` 强制校验 6 个领域包之间 **0 横向导入**。
  - 红藤秘弈 68 知情者、6 角色特殊规则、4 步计分与 CRN 蒙特卡洛弃牌决策须与既有数值语义严格一致；全部 12 项既有 `CustomRecognition` / `CustomAction` 注册名与管线 JSON 参数字段保持 100% 兼容。

---

## 阶段六：`L4/L5` 统一目录、宿主、CLI、纯 Go 引导器与清理旧 Python 运行时

- **Consumes**: `L0..L3`, `assets/locales/interface/{zh_cn,en_us}.json`, `assets/branding/logo.ico`
- **Produces**:
  - `internal/catalog/{descriptors.go,builtin.go,compiler.go}` + `tools/ifgen/main.go`（更新 `assets/interface.json` 与双语词条）
  - `internal/host/{helpers.go,sinks.go,pretask.go,runtime.go}`（注册全部 16 项自定义识别/动作与 `TaskerSink` 预检）
  - `internal/cli/{root.go,daily.go,game.go,dev.go}`
  - `cmd/maasp/main.go` 与 `cmd/launcher/{main.go,bootstrap.go,icon_gen_test.go,rsrc_windows_amd64.syso}`
  - 物理删除旧 `src/maasp/`、`agent/*.py`、`assets/setup/`、`scripts/archgate.py`、`scripts/catalog_diff.py`、`scripts/launch_gui.py`
  - 更新 `scripts/{verify_repo.py,resgate.py,loc.py,gen_architecture_map.py,bundle_release.py}`、`tools/loc-budget.toml` 与 `.github/workflows/{ci.yml,cd.yml,mirrorchyan.yml}`
- **Review Focus**:
  - `assets/interface.json` 的 `agent.child_exec` 与 `pretask.exec` 彻底切换至纯 Go `maasp` 二进制；数值上限不使用超过 `9007199254740991` 的整数。
  - `cmd/launcher` 在 `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` 下内嵌 `logo.ico` 的 `.syso` 资源并编译为独立 GUI/CLI 自适应引导器。

---

## 阶段七：全平台编译、MaaFramework 6.0 C++ 引擎实测、门禁收敛与原子提交打包

- **Verification Gates (`scripts/verify_repo.py --final`)**:
  1. `contracts/configgen`、`contracts/ifgen`、`contracts/archmap`（字节级零漂移）
  2. `archgate/ag-01-08`（Go `packages` + `types` + `ast` 零违规）
  3. `resgate/rg-01-04` 与 `schemas/validate`（54 份管线、21 份数据分片、14 份 Schema 全绿）
  4. `lint/golangci-lint` & `lint/ruff`
  5. `build/cross-platform`（`GOOS=linux|windows|darwin` `CGO_ENABLED=0` 全平台交叉编译通过）
  6. `loc/budget`（生产代码 `<= 28,500` LOC，测试占比严格位于 `15.0%–20.0%`）
  7. `tests/go-test`（`go test -race ./...` 含真实 `libMaaFramework.so` 6.0 C++ 管线与 `ppocr_v6` ONNX 端到端回归全绿）
- **Delivery**:
  - 按职责拆分为清晰的原子化 Git 提交（基于 `origin/main` `e752432`），生成经克隆回放验证的增量 `.bundle` 交付压缩包。
