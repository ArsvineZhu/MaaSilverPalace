# 红藤秘弈 (Scarlet Gambit) 开发与维护配方

本文收录红藤秘弈（`SG_*`）模块的专属维护配方：零 Go 代码改动增补桌边服务商店词条、离线回归排查与扩展本模块的 JSON 数据目录。

平台级通用配方（可选语系叠加层、`Resource` + `AgentServer` 双端注册、Pipeline v2 规范、`MaaDebugger` / `MaaSupport`）见 [docs/development/playbook.md](../../../development/playbook.md)。

---

## 配方 1：零代码改动新增商店词条

实机运行在酒桌商店（`Table Service` / `桌边服务`）遇到尚未收录的 Informant（知情者）、Drink（拉格酒水）或 Wax Seal（火漆）时，可通过 `diag.jsonl` 查看未收录词条文本与效果，并按对应 JSON Schema 合入 `data/scarlet_gambit/`：

### 步骤 1：审核并合入对应 JSON 目录

以在 `data/scarlet_gambit/informants/` 分片新增一条双语知情者为例：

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
  "aliases": [
    "Family Crown",
    "同族之冠"
  ],
  "patterns": [
    "family\\s*crown",
    "同族之冠"
  ],
  "rarity": "common",
  "base_cost": 4,
  "shop_base_power": 52.0,
  "tags": [
    "integrity",
    "flush"
  ],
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

### 步骤 2：校验与回归

```powershell
uv run python scripts/verify_repo.py schemas
go test -count=1 ./internal/domain/scarletgambit/...
```

仅当出现现有 `trigger` 与条件字段无法表达的全新卡牌机制时，才需要修改 `internal/domain/scarletgambit/`。

---

## 配方 2：离线排查与回归验证

### 1. 检查 `diag.jsonl` 与配置

```powershell
# 查看最近诊断记录
go run ./cmd/maasp dev diag --limit 25 --json

# 离线校验目录数据与资源包（不触碰游戏窗口）
go run ./cmd/maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run --json
```

日志与调试截图默认输出至 `<PI_USER_DATA_DIR>/debug/`（本地工作区为 `dist/gui/debug/`）。

### 2. 用 `maa.NewCustomController` 编写离线 C++ 引擎回归单测

通过实机 `1280×720` 框架抓帧（`PI_USER_DATA_DIR/debug/` 或 MSE 实时取帧）采集故障帧后，在 `tests/` 或 `internal/domain/scarletgambit/scarletgambit_test.go` 中通过 `host.NewRuntime` 与 `maa.NewCustomController` 驱动真实 `MaaFramework` 引擎执行离线帧回放测试。

---

## 配方 3：扩展角色、议室难度与布局配置

全部红藤秘弈规则数据与 UI 几何均外置在 `data/scarlet_gambit/` 并由 `schemas/*.schema.json` 校验：

| 目标改动                              | 修改文件                                                                    | 关联 Schema                                    |
| :------------------------------------ | :-------------------------------------------------------------------------- | :--------------------------------------------- |
| 新增/调整牌型倍率或拉格升级量         | `data/scarlet_gambit/hand_types.json`、`drinks.json`                        | `hand_types.schema.json`、`drinks.schema.json` |
| 新增知情者、火漆或印记效果            | `data/scarlet_gambit/informants/*.json`、`wax_seals.json`、`insignias.json` | 对应同名 `.schema.json`                        |
| 新增角色卡组被动与 OCR 容错正则       | `data/scarlet_gambit/characters.json`                                       | `characters.schema.json`                       |
| 新增难度等级或议室效果                | `data/scarlet_gambit/chamber_effects.json`                                  | `chamber_effects.schema.json`                  |
| 调整 1280×720 ROI、按钮坐标或双语锚点 | `data/scarlet_gambit/ui_layout/*.json`                                      | `ui_layout.schema.json`                        |

修改后统一运行 `uv run python scripts/verify_repo.py schemas tests`（确认 Schema 与全量离线回归通过）。
