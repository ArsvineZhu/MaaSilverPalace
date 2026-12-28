# 上游开源资产、许可合规与双语目录审计

本文汇总《白银之城》（`SilverPalace`）相关上游开源仓库与 `MaaXYZ/MaaCommonAssets` OCR 模型的合规审计结论，聚焦**许可证安全复用边界**、**红藤秘弈中英双语数据映射**以及 **OCR 模型选型依据**。

## 1. 开源许可证合规矩阵

| 上游仓库                                                                                          | 核实许可证                                                              | 复用策略                                 | 备注                                                                                                       |
| :------------------------------------------------------------------------------------------------ | :---------------------------------------------------------------------- | :--------------------------------------- | :--------------------------------------------------------------------------------------------------------- |
| [YXHXianYu/MaaSP](https://github.com/YXHXianYu/MaaSP)                                             | **MIT**（`LICENSE` 标注 `Copyright (c) 2024 MaaXYZ`，作者 `YXHXianYu`） | **可安全吸收/改编**（保留 MIT 署名）     | 基于 MaaFramework PI v2 的国服 PC 日常助手，核心社区协作上游                                               |
| [Gloaming02/silverpalace-auto](https://github.com/Gloaming02/silverpalace-auto)                   | **MIT**（`Copyright (c) 2026 Gloaming02`）                              | **可安全吸收/改编**（保留 MIT 署名）     | 含完整的国服红藤秘弈结构化目录（`cards.json`、`ref_desc.json`、`market.py`、`advise.py`、`name_check.py`） |
| [MaaXYZ/MaaCommonAssets](https://github.com/MaaXYZ/MaaCommonAssets)                               | **MIT**（`Copyright (c) 2023 MAA`）                                     | **可安全吸收/分发**（保留 MIT 署名）     | MaaFramework 官方 PaddleOCR ONNX 模型仓库（`ppocr_v4`、`ppocr_v5`、`ppocr_v6`）                            |
| [MaaSilverPalace/MaaSilverPalace](https://github.com/MaaSilverPalace/MaaSilverPalace)             | 无（空仓库）                                                            | **空占位仓库**（0 提交、0 分支、0 文件） | 组织下仅此空仓库，无可复用资产                                                                             |
| [Xicheng-Z/ok-sp](https://github.com/Xicheng-Z/ok-sp)                                             | **AGPL-3.0**                                                            | **严禁复制代码或数据**                   | 基于 `ok-script` 的日常与红藤实现，仅作公开玩法事实核对                                                    |
| [yiboTvT/ok-spa](https://github.com/yiboTvT/ok-spa)                                               | **AGPL-3.0**                                                            | **严禁复制代码或数据**                   | 基于 `ok-script` 的日常与战斗辅助，仅作公开玩法事实核对                                                    |
| [1606835963aa/SilverCityGambler](https://github.com/1606835963aa/SilverCityGambler)               | **AGPL-3.0**                                                            | **严禁复制代码或数据**                   | 独立双语红藤脚本，仅作公开玩法事实核对                                                                     |
| [Els00Qan/ok-sp](https://github.com/Els00Qan/ok-sp)                                               | 未声明（保留所有权利）                                                  | **严禁复制代码或数据**                   | 无开源许可证的单体脚本包                                                                                   |
| [bpl920118/silverpalace-scarlet-gambit](https://github.com/bpl920118/silverpalace-scarlet-gambit) | 未声明（无 `LICENSE`）                                                  | **严禁复制代码或数据**                   | 无许可证的数据笔记仓库，未经作者书面授权不可使用                                                           |
| [MurasakiYou/silver-palace-bureau](https://github.com/MurasakiYou/silver-palace-bureau)           | 自定义 / `NOASSERTION`                                                  | **严禁复制代码或数据**                   | Electron 辅助工具，不在复用范围内                                                                          |

## 2. MaaFramework 生态上游快照（`YXHXianYu/MaaSP`）

> **注意**：本节记录的是外部 MIT 上游仓库 `YXHXianYu/MaaSP`（`v0.3.1`，2026-12-18）的原始目录与 `SP_*` 命名快照，**并非本仓库 `MaaSilverPalace` 当前的目录或节点结构**。本仓库的现行规范请以 [coding-standards.md](../development/coding-standards.md) 与 [principles.md](principles.md) 为准。

### 2.1 `YXHXianYu/MaaSP` 原始目录快照

上游基于 `MaaPracticeBoilerplate` 与 `@nekosu/maa-tools` 构建，采用 Python `AgentServer` 与扁平 `SP_*` 管线节点：

```text
YXHXianYu/MaaSP/
├── .gitmodules                      # 子模块: assets/MaaCommonAssets -> MaaXYZ/MaaCommonAssets
├── agent/
│   ├── main.py                      # Python AgentServer 入口
│   ├── pretask_launch.py            # PI v2 pretask: 启动器/客户端拉起与月卡点击
│   ├── sp_close.py                  # Custom 动作: SP_CloseGamePC
│   └── sp_stamina.py                # Custom 动作: SP_StaminaDailyPrep
├── assets/
│   ├── interface.json               # 单文件 PI v2 清单
│   └── resource/
│       ├── image/stamina/           # difficulty_lock.png, reward_book_marker.png
│       ├── model/                   # 由 tools/configure.py 拷贝 ppocr_v6/small
│       └── pipeline/                # 7 份扁平管线（common/estate/events/mail/pass/stamina/todo）
└── tools/                           # configure.py, validate_schema.py, check_resource.py, build_release.py
```

### 2.2 控制器与资源层关键差异结论

- **后台 Win32 输入方式实机验证**：上游 `Win32-Background` 早期使用 `PostMessageWithCursorPos`；实机验证（见 [红藤秘弈规则](../domains/minigames/scarlet-gambit/rules.md) 与 [工程避坑手册](../development/playbook.md)）表明 `PostMessageWithCursorPos` 在《白银之城》`UnrealWindow` 中存在漏点，本仓库 `Win32-Background` 已统一采用零抢焦点的 **`SendMessageWithWindowPos`**，3D 视角与实时战斗任务则严格限定前台 `Seize` 控制器。
- **OCR 模型与多语言分层**：统一选用 `ppocr_v6/small` 置于 `assets/resource/base/model/ocr/`，并以 `assets/resource/en_us/` 及 `assets/resource_adb/` 作为按需薄覆盖层。

## 3. `Gloaming02/silverpalace-auto`（MIT）红藤秘弈资产审计

- **许可证**：MIT License（`Copyright (c) 2026 Gloaming02`），见 [上游 LICENSE](https://github.com/Gloaming02/silverpalace-auto/blob/main/LICENSE)，已在 [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md) 完整保留署名。
- **工程价值**：提供经过大量实机牌局验证的中文红藤秘弈卡牌数值、倍率与重名消歧表，已转化为本仓库 `data/scarlet_gambit/` 下的声明式双语 JSON 分片目录。

### 3.1 可复用 MIT 文件与覆盖度

| 上游文件                                                                                                                                                                                        | 内容结构                                                            | 已核实覆盖范围                                                                                                                                                          | 在本仓库中的转化用途                                                           |
| :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :------------------------------------------------------------------ | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :----------------------------------------------------------------------------- |
| [ref_desc.json](https://github.com/Gloaming02/silverpalace-auto/blob/main/ref_desc.json)                                                                                                        | `dict[cn_name, clean_cn_desc]`（80 条）                             | **63 张线人卡** + **17 枚火漆**的清洗后中文效果文本                                                                                                                     | **高** — 中文标准名称与数值效果基准                                            |
| [cards.json](https://github.com/Gloaming02/silverpalace-auto/blob/main/cards.json)                                                                                                              | `dict[cn_name, {price, knower, desc, seen, pri, arch}]`（87 条）    | 补充 **3 张线人卡**（`偏爱之冠`、`投机者`、`蛰伏者`）+ **9 种饮品** + 商店价格与流派标签（剔除 `强盗`/`强盜`、`结晶`/`结品` 两处 OCR 错字重复后共 **66 张独立线人卡**） | **高** — 补齐完整 92 项商店物品集合与售价                                      |
| [score.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/score.py)                                                                                                                  | `BASE` 字典（Lv.1 筹码与完整度）                                    | **全部 9 种牌型**（`族中秘闻` 至 `散证`）                                                                                                                               | **高** — Lv.1 基础分值与国际服实测完全一致                                     |
| [market.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/market.py)                                                                                                                | `LAGER` 字典：`cn_drink -> (cn_hand, chips_delta, integrity_delta)` | **全部 9 种拉格饮品**单级升级增量                                                                                                                                       | **高** — 补全 `完美拉格`（`+40/+5`）、`四彩拉格`（`+40/+4`）等精确成长值       |
| [advise.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/advise.py) & [es_value.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/es_value.py)                         | `evaluate()` 计分器 + `MODELED`（37 张线人）                        | **37 张线人卡**精确数学建模（槽位顺序、`同盟` 花色合并、`跳跃` 跳顺、`辐射` 全计分、成长卡与版本词条 `恐惧 +50` / `狡猾 +10` / `愉悦 ×1.5` / `宿命`）                   | **高** — 已转化为 `data/scarlet_gambit/informants/` 声明式效果字段             |
| [name_check.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/name_check.py)                                                                                                        | 描述辅助 OCR 消歧（`shop_name()`、`by_description()`、`ALIAS`）     | 经 710 次实机商店读取验证，消解 `双射之冠`/`双子之冠`、`孪生之冠`/`李生之冠`、`烟熏拉格`/`烟中拉格` 等形近字碰撞                                                        | **高** — 双语 OCR 容错消歧模式参考                                             |
| [simulate.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/simulate.py) & [afu_shop_screens.json](https://github.com/Gloaming02/silverpalace-auto/blob/main/afu_shop_screens.json) | 离线蒙特卡洛模拟与 30+ 帧商店样本                                   | 14 回合目标曲线、出售折算（`floor(price/2)`）与利息上限                                                                                                                 | **中** — 供策略求解器离线基准回归参考                                          |
| [templates/\*.png](https://github.com/Gloaming02/silverpalace-auto/tree/main/templates)                                                                                                         | 20 张 `1920×1080` 二值点数切图（`40×36px`）                         | 采集自 `1920×1080` 分辨率                                                                                                                                               | **低** — 与 MaaFramework `1280×720` 基准分辨率不一致，本仓库使用原生 720p 模板 |

### 3.2 上游空白与本仓库补齐项

1. **纯中文无英文词条**：上游不含英文名称，国际服词条由本仓库实机 `1280×720` 框架抓帧与 `LocaleChain` 补齐。
2. **无难度 I–VIII 场馆词条表**：由本仓库 `data/scarlet_gambit/chamber_effects.json` 独立建模。
3. **角色目录不全**：上游仅记录 `阿芙`（6 槽位）与 `洛琳` 标记，本仓库已补全 6 名角色完整档案。
4. **其余 29 张线人卡**：已由本仓库统一补齐至 `data/scarlet_gambit/informants/`。

### 3.3 已核实中英双语核心词条映射

#### 牌型（9/9）与拉格饮品（9/9）

| 标准 ID           | 英文牌型        | 中文牌型 | Lv.1（筹码 × 完整度） | 英文饮品（实测）      | 中文饮品（MIT） |         每级提升          |
| :---------------- | :-------------- | :------- | :-------------------: | :-------------------- | :-------------- | :-----------------------: |
| `straight_flush`  | Straight Flush  | 族中秘闻 |      `100 × 10`       | Ambrosia Lager        | 完美拉格        | `+40 Chips, +5 Integrity` |
| `four_of_a_kind`  | Four of a Kind  | 四家族   |       `80 × 8`        | _(待补国际服抓帧)_    | 四彩拉格        | `+40 Chips, +4 Integrity` |
| `full_house`      | Full House      | 三二互证 |       `60 × 6`        | Smokey Lager          | 烟熏拉格        | `+25 Chips, +3 Integrity` |
| `flush`           | Flush           | 同族     |       `50 × 6`        | Unity Lager           | 同心拉格        | `+15 Chips, +3 Integrity` |
| `straight`        | Straight        | 连环     |       `40 × 4`        | Five Moons Lager      | 五月拉格        | `+30 Chips, +3 Integrity` |
| `three_of_a_kind` | Three of a Kind | 三方     |       `40 × 3`        | Triple Brew Lager     | 三花拉格        | `+20 Chips, +2 Integrity` |
| `two_pair`        | Two Pair        | 双发     |       `40 × 2`        | Double Strength Lager | 双料拉格        | `+20 Chips, +2 Integrity` |
| `one_pair`        | One Pair        | 成对     |       `30 × 2`        | _(待补国际服抓帧)_    | 琥珀拉格        | `+15 Chips, +2 Integrity` |
| `high_card`       | High Card       | 散证     |       `10 × 1`        | Solo Lager            | 孤独拉格        | `+10 Chips, +2 Integrity` |

#### 印记（8/8）、版本词条（3/3）与火漆（17/17）

| 类别              | 标准 ID                                                             | 英文名称（实测）                                  | 中文名称（MIT）           | 已核实效果                                                  |
| :---------------- | :------------------------------------------------------------------ | :------------------------------------------------ | :------------------------ | :---------------------------------------------------------- |
| **印记 + 火漆**   | `seize` / `ascension`                                               | Seize / Ascension                                 | 劫夺印记 / 升格           | `+30` 筹码（作用于 2 张牌）                                 |
| **印记 + 火漆**   | `bellow` / `empowerment`                                            | Bellow / Empowerment                              | 重啸印记 / 赋权           | `+4` 完整度（作用于 2 张牌）                                |
| **印记 + 火漆**   | `chaos` / `transformation`                                          | Chaos / Transformation                            | 混沌印记 / 嬗变           | `+50` 筹码，无点数无花色（1 张牌）                          |
| **印记 + 火漆**   | `opportune_chance` / `opportunity`                                  | Opportune Chance / Opportunity                    | 契机印记 / 机遇           | `20%` 概率 `+20` 完整度；`7%` 概率 `+20` 内幕消息（1 张牌） |
| **印记 + 火漆**   | `morph` / `alchemy`                                                 | Morph / _(待补)_                                  | 形变印记 / 炼金           | 视为任意花色（1 张牌）                                      |
| **印记 + 火漆**   | `sacrifice` / `offering`                                            | Sacrifice / _(待补)_                              | 献身印记 / 献礼           | `×2` 完整度；打出时 `25%` 概率销毁（1 张牌）                |
| **印记 + 火漆**   | `lurk` / `disappearance`                                            | Lurk / Disappearance                              | 蛰伏印记 / 熄迹           | 留在手牌中时 `×1.5` 完整度（1 张牌）                        |
| **印记 + 火漆**   | `bind` / `chains`                                                   | Bind / Chains                                     | 挟持印记 / 枷锁           | 回合结束留在手牌中时 `+3` 内幕消息（1 张牌）                |
| **版本 + 火漆**   | `fear` / `deterrence`                                               | Fear / Deterrence                                 | 恐惧 / 威慑               | `+50` 筹码                                                  |
| **版本 + 火漆**   | `cunning` / `artifice`                                              | _(待补)_                                          | 狡猾 / 矫饰               | `+10` 完整度                                                |
| **版本 + 火漆**   | `delight` / `pleasure`                                              | Delight / _(待补)_                                | 愉悦 / 取悦               | `×1.5` 完整度                                               |
| **花色火漆（4）** | `moonlight_fervour` / `verdant_growth` / `crystallize` / `wingbeat` | Moonlight Fervour / Verdant Growth / _(2 项待补)_ | 趋光 / 生息 / 结晶 / 振翅 | 将最多 3 张牌转为月 / 蔷薇 / 雪花 / 羽花色                  |
| **功能火漆（2）** | `decay`, `overflow`                                                 | _(待补)_                                          | 衰变, 溢流                | 销毁最多 2 张牌；内幕消息翻倍（上限 `+20`）                 |

#### 代表性双语线人卡对照样本

`Trio Crown` ↔ `众者之冠`、`Pair Crown` ↔ `双子之冠`、`Twin Crown` ↔ `双射之冠`、`Family Crown` ↔ `同族之冠`、`Flow Crown` ↔ `流淌之冠`、`Consecutive Crown` ↔ `承继之冠`、`Grand Debut` ↔ `首秀`、`Frost Crown` ↔ `霜雪之冠`、`Bloodrose Crown` ↔ `血蔷之冠`、`Diversity Set` ↔ `互斥集`、`Sacrificial Crown` ↔ `弃子之冠`、`Horned Crown` ↔ `独角之冠`、`Miser` ↔ `守财奴`（其余 54 张完整定义位于 `data/scarlet_gambit/informants/`）。

## 4. `MaaCommonAssets` 双语 OCR 模型对比选型

以下数据直接核验自 [MaaXYZ/MaaCommonAssets/OCR](https://github.com/MaaXYZ/MaaCommonAssets/tree/main/OCR)（`MIT License`）：

| `MaaCommonAssets` 路径               |          `det.onnx` |   `rec.onnx` | `keys.txt` 行数 |      英文字母与数字       | `keys.txt` 是否含空格 `' '` | 语种覆盖与选型结论                                                                                    |
| :----------------------------------- | ------------------: | -----------: | --------------: | :-----------------------: | :-------------------------: | :---------------------------------------------------------------------------------------------------- |
| `OCR/ppocr_v4/en_us`                 | _(共用 `v4/zh_cn`)_ |      7.66 MB |              95 |   26U / 26L / 10D / 20P   |     **是**（第 95 行）      | 仅支持英文与数字，无法识别简体中文                                                                    |
| `OCR/ppocr_v4/zh_cn`                 |             4.73 MB |     10.82 MB |           6,623 |   26U / 26L / 10D / 20P   |           **否**            | 支持中英文，但英文单词间无空格（如 `TwoPair`）且西文字体准确率低于 v6                                 |
| `OCR/ppocr_v5/zh_cn`                 |             4.75 MB |     16.52 MB |          18,383 |   26U / 26L / 10D / 20P   |           **否**            | 移动端多语种模型（简繁中、英、日、拼音）                                                              |
| **`OCR/ppocr_v6/small`**（生态标准） |         **9.89 MB** | **21.15 MB** |      **18,708** | **26U / 26L / 10D / 20P** |           **否**            | **官方 50 语种主力模型**（简繁中/英/日 + 46 种拉丁语；印刷体中文 90.5% / 英文 93.3%），本仓库默认模型 |
| `OCR/ppocr_v6/tiny`                  |             1.79 MB |      4.45 MB |          27,156 |             —             |              —              | 超轻量备选（中文 86.7% / 英文 88.4%，不含日语）                                                       |

由于 `ppocr_v6/small` 的 `keys.txt` 不含 ASCII 空格，Go 侧统一通过 `vision.NormalizeText` 归一化空白符，英文 Pipeline OCR 正则统一使用 `\s*` 容忍空格省略。

## 5. 第三方署名归档

`Gloaming02/silverpalace-auto`、`MaaXYZ/MaaCommonAssets` 与 `YXHXianYu/MaaSP` 的完整 MIT 版权声明均维护于根目录 [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md)。
