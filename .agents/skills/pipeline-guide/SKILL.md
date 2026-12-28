---
name: pipeline-guide
description: MaaSilverPalace Pipeline JSON 项目增量规范。建立在上位通用协议层 maafw-pipeline 之上，补充《白银之城》720p 基准、复用场景节点、17 个按键热键表、英文正则与薄覆盖层、语义安全红线及校验命令。编写或修改 assets/resource/**/pipeline/**/*.json 时与 maafw-pipeline 叠加读取。
---

# MaaSilverPalace Pipeline 项目增量规范

> **双层关系**：本文件是《白银之城》**项目增量层**，通用执行模型、节点字段语义、`next` 轮询与 `wait_freezes` 规则以 [maafw-pipeline](../maafw-pipeline/SKILL.md) 为准，本文不重复通用协议。

## 注释与字段对齐（严格对齐 `maafw-pipeline`）

- 管线注释统一使用 **JSONC `//` 行注释**或 `"desc"` / `"_desc"` 字段。
- 禁止使用 `"doc"` 字段；字段顺序与格式由 Prettier 插件统一维护。
- 完整规范见 [docs/development/coding-standards.md](../../../docs/development/coding-standards.md)。

## 720p 基准与真实抓帧来源

- 所有坐标、`roi`、模板图统一以 **`1280×720`** 为基准；截帧前必须关闭 HDR 与游戏滤镜。
- 测量坐标、OCR 文本与模板图必须来自 **MaaFramework / MSE / MaaDebugger** 抓帧链路或 `PI_USER_DATA_DIR/debug/` 现场留存帧，严禁凭记忆猜词猜数或依赖外部截图工具。

## 公共场景与中断节点复用（`cfafc4d`）

优先复用以下已注册公共节点，避免各域重复造轮子：

- **场景锚点与中断（`Interface/Scene.json`、`Interface/InScene.json`）**：
  - `Interface_Scene_MainWorld`、`Interface_Scene_EscMenuPage1`、`Interface_Scene_EscMenuPage2`、`Interface_Scene_Todo`
  - `Interface_InScene_Interrupts`
- **跨场景导航与门面（`navigation/world.json`、`navigation/scene/scene.json`）**：
  - `navigation/world.json`：`Scene_EnsureMainWorld`、`Scene_AnyEnterWorld`、`Scene_NavigateToTarget`
  - `navigation/scene/scene.json`：`Scene_MainWorld`、`Scene_MenuPage1`、`Scene_MenuPage2`、`Scene_TodoMenu`
- **全局中断、红线与失败汇点（`SceneManager/SceneCommon.json`）**：
  - `Action_ReturnFalse`（`StopTask` 统一失败汇点，同时在 Go 侧注册同名 `FalseAction` 诊断落点）
  - `Scene_RedlineGuard`（语义化付费/抽卡红线拦截）
  - `__ScenePrivateClaimMonthlyCard`（首登月卡，已设 `max_hit: 1, pre_delay: 1200`）

## 按键热键槽位（17 个扁平 `ClickKey` 目标）

`Interface/AutoFight.json` 统一声明 17 个扁平 `ClickKey` 热键目标供 Go 侧运行时动态解析（禁止在业务逻辑里硬编码虚拟键码）：

- 战斗：`__AutoFightActionSkill`、`__AutoFightActionUlt`、`__AutoFightActionDodge`、`__AutoFightActionInteract`、`__AutoFightActionSwitch1`..`4`
- 移动与交互：`__NavActionMoveForward`、`__NavActionMoveBackward`、`__NavActionMoveLeft`、`__NavActionMoveRight`、`__NavActionInteract`、`__NavActionSprint`、`__NavActionMount`、`__NavActionMap`、`__NavActionJump`

## 英文正则与薄覆盖层

- 英文 OCR `expected` 统一写成忽略大小写的宽松正则：以 `(?i)` 开头、空格替换为 `\\s*`（必要时标点用 `.?`），例如 `"(?i)Bounty\\s*Records"`。
- `assets/resource/en_us/` 与 `assets/resource_adb/` 仅作**薄覆盖层**按需覆盖差异节点，保持与 `base` 一致的 `roi` 坐标系，不维护无意义的镜像空壳。
- 资源子目录禁止以 `_` 开头；`next` 与 `on_error` 禁止出现重复路由。

## 格式化与校验命令

修改 Pipeline JSON 后，依次运行：

```bash
npm run format
npm run check
uv run python scripts/verify_repo.py --fast
```
