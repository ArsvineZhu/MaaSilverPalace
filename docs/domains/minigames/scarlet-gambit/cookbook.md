# 红藤秘弈 (Scarlet Gambit) 开发与维护配方

本文收录红藤秘弈（`SG_*`）模块的专属维护配方：零 Python 代码增补桌边服务商店词条、离线诊断单张红藤秘弈截图与复现状态机故障帧，以及扩展本模块的 JSON 数据目录。

平台级通用配方（双语叠加层、`Resource` + `AgentServer` 双端注册、Pipeline v2 规范、`MaaDebugger` / `MaaSupport`）见 [docs/platform/COOKBOOK.md](../../../platform/COOKBOOK.md)。

---

## 配方 1：零 Python 改动新增商店词条

实机运行在酒桌商店（`Table Service` / `桌边服务`）遇到尚未收录的 Informant（知情者）、Drink（拉格酒水）或 Wax Seal（火漆）时，`UnknownItemLogger` 会自动向 `logs/unknown_items.jsonl` 追加去重观测记录（包含 `kind`、`name`、`description`、`rarity`、`price`、`locale`）。

### 步骤 1：生成 Schema 校验通过的 JSON 草案

```powershell
uv run python scripts/catalog_diff.py logs/unknown_items.jsonl
```

脚本会自动对比 `resource/data/{informants,drinks,wax_seals}.json` 去重，识别中英文语种，推导声明式 `effects[]`，并执行 JSON Schema 预校验。如需机器可读输出，附加 `--format json`。

### 步骤 2：审核并合入对应 JSON 目录

以在 `resource/data/informants.json` 新增一条双语知情者为例：

```json
{
  "id": "family_crown",
  "names": {
    "en_us": "Family Crown",
    "zh_cn": "同族之冠"
  },
  "descriptions": {
    "en_us": "Gain +10 Integrity if the cards played include a Flush.",
    "zh_cn": "打出的传闻包含同族类型+10可信度"
  },
  "aliases": ["Family Crown", "同族之冠"],
  "patterns": ["family\\s*crown", "同族之冠"],
  "rarity": "common",
  "base_cost": 4,
  "shop_base_power": 52.0,
  "tags": ["integrity", "flush"],
  "verified": true,
  "effects": [
    {
      "trigger": "on_hand_played",
      "hand_condition": {
        "mode": "includes",
        "hand_types": ["flush"]
      },
      "integrity": 10
    }
  ]
}
```

常用声明式 `effects[]` 写法速查：
- **计分牌触发（人物牌 / 指定花色）**：`"trigger": "on_scored_card"` + `"rank_filter": ["face"]` 或 `"suit_filter": ["rose"]`。
- **永久成长词条**：在 `effect` 中配置 `"scaling": {"stat": "integrity", "delta": 8, "initial": 0, "scope": "run", "reset_on": "never"}`。
- **非计分弃牌加成**：`"trigger": "per_non_scoring_card"`, `"chips": 20`。
- **被动规则改写**：`"trigger": "passive"` + `"max_hand_size_delta"` / `"extra_discards"` / `"max_informants_delta"`。

### 步骤 3：校验与回归

```powershell
uv run python scripts/check.py --schemas
uv run python scripts/check.py --fast
```

仅当出现现有 `trigger` 与条件字段无法表达的全新卡牌机制时，才需要修改 `src/maasp/domains/minigames/scarlet_gambit/solver/`。

---

## 配方 2：离线与在线排查红藤秘弈识别失败帧

### 1. 用 `maasp daily minigame sg analyze` 检查单张 1280×720 截图

遇到状态误分类、手牌读取偏差或商店槽位误判时，先抓取或从 `debug/on_error/` 提取 `1280×720` PNG，再离线运行完整识别与求解链：

```powershell
# 人类可读摘要（界面状态、手牌/商店读取结果、求解器推荐动作）
uv run maasp daily minigame sg analyze docs/captures/06_match_board.png

# 结构化 JSON（含 matched_anchors、各槽位原始 OCR 文本与价格）
uv run maasp daily minigame sg analyze docs/captures/13_shop.png --json
```

### 2. 离线校验配置或开启 `--debug` 保留实机标注图与日志

```powershell
# 离线校验配置、资源包与入口节点（不触碰游戏窗口）
uv run maasp daily minigame sg run --difficulty 1 --runs 1 --dry-run

# 实机运行并输出调试日志与识别标注图（默认 0 Free Time）
uv run maasp daily minigame sg run --difficulty 1 --runs 1 --debug
```

日志与失败截图会输出至 `debug/maafw.log`、`debug/vision/` 与 `debug/on_error/`。

### 3. 用 `StaticImageController` 编写最小复现单测

将故障帧固化进 `docs/captures/` 后，通过 `maasp.composition.create_runtime` 构造离线单帧或序列回放用例：

```python
import cv2
from maasp.composition import create_runtime
from maasp.platform.controller import StaticImageController

frame = cv2.imread("docs/captures/33_tutorial_curio_exchange.png")
ctrl = StaticImageController(frame)
with create_runtime(ctrl) as runtime:
    detail = runtime.run_task("SG_State_Classifier")
```

---

## 配方 3：扩展角色、议室难度与布局配置

全部红藤秘弈规则数据与 UI 几何均外置在 `resource/data/` 并由 `schemas/*.schema.json` 校验：

| 目标改动 | 修改文件 | 关联 Schema |
| :--- | :--- | :--- |
| 新增/调整牌型倍率或拉格升级量 | `resource/data/hand_types.json`、`drinks.json` | `hand_types.schema.json`、`drinks.schema.json` |
| 新增知情者、火漆或印记效果 | `resource/data/informants.json`、`wax_seals.json`、`insignias.json` | 对应同名 `.schema.json` |
| 新增角色卡组被动与 OCR 容错正则 | `resource/data/characters.json` | `characters.schema.json` |
| 新增难度等级或议室效果 | `resource/data/chamber_effects.json` | `chamber_effects.schema.json` |
| 调整 1280×720 ROI、按钮坐标或双语锚点 | `resource/data/ui_layout.json` | `ui_layout.schema.json` |

修改后统一运行 `uv run python scripts/check.py --schemas`（确认跨文件 ID 引用与 ROI 边界合法）及 `uv run python scripts/check.py --all`（确认全量离线回放通过）。
