# Upstream Open-Source Asset & Catalog Audit

Audit snapshot as of **2026-12-20** covering existing Silver Palace (`《白银之城》`) automation repositories and `MaaXYZ/MaaCommonAssets` OCR models, focused on **license-safe reuse**, **Scarlet Gambit bilingual catalog population**, and **future collaboration/merger with `YXHXianYu/MaaSP`**.

---

## 1. License Compliance Matrix

| Repository | License (Verified) | Reuse Policy | Notes |
| :--- | :--- | :--- | :--- |
| [YXHXianYu/MaaSP](https://github.com/YXHXianYu/MaaSP) | **MIT** (`Copyright (c) 2024 MaaXYZ` in `LICENSE`; authored by `YXHXianYu`) | **Safe to absorb/adapt** with MIT attribution | Active MaaFramework PI v2 PC CN daily assistant; prime collaboration/merger partner. |
| [Gloaming02/silverpalace-auto](https://github.com/Gloaming02/silverpalace-auto) | **MIT** (`Copyright (c) 2026 Gloaming02`) | **Safe to absorb/adapt** with MIT attribution | Rich structured CN Scarlet Gambit catalogs (`cards.json`, `ref_desc.json`, `market.py`, `advise.py`, `name_check.py`). |
| [MaaXYZ/MaaCommonAssets](https://github.com/MaaXYZ/MaaCommonAssets) | **MIT** (`Copyright (c) 2023 MAA`) | **Safe to absorb/submodule** with MIT attribution | Official PaddleOCR ONNX bundles (`ppocr_v4`, `ppocr_v5`, `ppocr_v6`). |
| [MaaSilverPalace/MaaSilverPalace](https://github.com/MaaSilverPalace/MaaSilverPalace) | None (empty repo) | **Empty placeholder** (0 commits, 0 branches, 0 files) | Org `MaaSilverPalace` has 1 empty repo; nothing to inspect or reuse. |
| [Xicheng-Z/ok-sp](https://github.com/Xicheng-Z/ok-sp) | **AGPL-3.0** | **DO NOT copy code or data** | `ok-script` CN dailies + Scarlet Gambit port; factual reference only. |
| [yiboTvT/ok-spa](https://github.com/yiboTvT/ok-spa) | **AGPL-3.0** | **DO NOT copy code or data** | `ok-script` CN dailies + combat assist; factual reference only. |
| [1606835963aa/SilverCityGambler](https://github.com/1606835963aa/SilverCityGambler) | **AGPL-3.0** | **DO NOT copy code or data** | Standalone bilingual Scarlet Gambit bot; factual reference only. |
| [Els00Qan/ok-sp](https://github.com/Els00Qan/ok-sp) | Undeclared (All Rights Reserved) | **DO NOT copy code or data** | Monolithic `ok-script` bundle without an OSS license. |
| [bpl920118/silverpalace-scarlet-gambit](https://github.com/bpl920118/silverpalace-scarlet-gambit) | Undeclared (no `LICENSE` file) | **DO NOT copy code or data** | Unlicensed dataset/notes repo; requires explicit author permission/license first. |
| [MurasakiYou/silver-palace-bureau](https://github.com/MurasakiYou/silver-palace-bureau) | Custom / `NOASSERTION` | **DO NOT copy code or data** | Electron QoL tool; out of scope. |

---

## 2. MaaFramework Ecosystem Repos (`YXHXianYu/MaaSP` & `MaaSilverPalace`)

### 2.1 `MaaSilverPalace/MaaSilverPalace`
- **Status**: Empty placeholder (`size: 0`, `branches: []`, no `LICENSE`, no files). Org `MaaSilverPalace` contains only this empty repository.

### 2.2 `YXHXianYu/MaaSP` (MIT, v0.3.1, pushed 2026-12-18)

#### Repository Tree & Architecture
Built on `MaaPracticeBoilerplate` with `@nekosu/maa-tools` (`1.0.23`), MXU sync tooling, and official MaaFramework JSON schemas under `deps/tools/`:

```text
YXHXianYu/MaaSP/
├── .gitmodules                      # Submodule: assets/MaaCommonAssets -> MaaXYZ/MaaCommonAssets
├── agent/
│   ├── main.py                      # Thin AgentServer entrypoint (imports sp_close, sp_stamina)
│   ├── pretask_launch.py            # PI v2 pretask: WMI launcher/client boot, update restart, monthly card
│   ├── sp_close.py                  # Custom action: SP_CloseGamePC (ESC -> power button)
│   └── sp_stamina.py                # Custom action: SP_StaminaDailyPrep (combat + reward beacon nav)
├── assets/
│   ├── interface.json               # 1,046-line JSONC PI v2 manifest (single file; no import/locales/group yet)
│   └── resource/
│       ├── image/stamina/           # 2 templates: difficulty_lock.png, reward_book_marker.png
│       ├── model/                   # Gitignored; populated via tools/configure.py (ppocr_v6/small)
│       └── pipeline/                # 7 JSON files, 101 nodes total (all prefixed SP_*)
│           ├── common.json          # 32 nodes (launch fallback, main world recovery, close game)
│           ├── estate.json          # 14 nodes (urban estate normal income + experimental dispatch)
│           ├── events.json          # 10 nodes (14-day & opening check-in)
│           ├── mail.json            #  7 nodes (claim all mail)
│           ├── pass.json            # 16 nodes (detective pass chronicles + free track)
│           ├── stamina.json         #  8 nodes (config option relay -> SP_StaminaDailyPrep)
│           └── todo.json            # 14 nodes (F2 roaming tasks + 20/40/60/80/100 milestones)
├── deps/tools/                      # Synced MaaFramework schemas (interface, interface_import, pipeline)
└── tools/                           # configure.py, validate_schema.py, check_resource.py, build_release.py, sync_mxu.ps1
```

#### `assets/interface.json` Configuration Snapshot
- **Protocol**: `"interface_version": 2`, `"version": "0.3.1"`, `"license": "MIT"`.
- **Controllers** (`display_short_side: 720`, `permission_required: true`, `class_regex: "^UnrealWindow$"`, `window_regex: "^SilverPalace\\s*$"`):
  - `Win32-Front`: `FramePool` + `Seize` (mouse & keyboard) — recommended for combat/stamina.
  - `Win32-Background`: `FramePool` + `PostMessageWithCursorPos` (mouse & keyboard).
    - **Important Discrepancy**: Live verification on `SilverPalace` ([Scarlet Gambit rules](../domains/minigames/scarlet-gambit/rules.md) and [platform GOTCHAS.md](../playbook/PLAYBOOK.md)) proved `PostMessageWithCursorPos` clicks do **not** reliably register in `UnrealWindow`, whereas **`SendMessageWithCursorPos`** works reliably without stealing focus. When collaborating with `YXHXianYu/MaaSP`, flag this upstream fix for `Win32-Background`.
- **Resource**: Single `"CN"` profile pointing to `["./resource"]` (no `base` / `zh_cn` / `en_us` split yet).
- **OCR Model**: `tools/configure.py` copies `assets/MaaCommonAssets/OCR/ppocr_v6/small` into `assets/resource/model/ocr/`.
- **Agent & Pretask**:
  - `agent`: `"child_exec": "../.venv/Scripts/python.exe"`, `"child_args": ["agent/main.py"]` (rewritten to `./python/python.exe` by `tools/build_release.py` during portable ZIP packaging).
  - `pretask`: `LaunchGamePC` -> `agent/pretask_launch.py` with options `LaunchMode` (`ViaLauncher` / direct) and `AutoMonthlyCard`.
- **Tasks (8) & Presets (3)**:
  - Tasks: `ClaimStamina` (`SP_ClaimStamina`), `ClaimMail` (`SP_ClaimMail`), `ClaimEvents` (`SP_ClaimEvents`), `ClaimEstate` (`SP_ClaimEstate`), `ClaimTodo` (`SP_ClaimTodo`), `ClaimPass` (`SP_ClaimPass`), `ReturnMainWorld` (`SP_EnsureMainWorld`), `CloseGame` (`SP_CloseGame`).
  - Presets: `DailyFull`, `QuickDaily`, `UnattendedDaily`.
  - No Scarlet Gambit, Coffeehouse, or EN localization exists yet.
- **Pipeline Conventions**:
  - Every pipeline node and custom action uses the `SP_*` prefix (`SP_ClaimMail`, `SP_Mail_EnterFromMenu`, `SP_StaminaDailyPrep`, `SP_CloseGamePC`).
  - Linear UI tasks (`mail`, `events`, `estate`, `pass`, `todo`) are 100% declarative `OCR` + `DirectHit` JSON pipelines with zero Python code; only complex loops (`SP_StaminaDailyPrep`, `SP_CloseGamePC`) use Python `AgentServer`.

#### Alignment Checklist for Future Merger / Collaboration
1. **Keep Top-Level Layout Identical**: Use `assets/interface.json`, `assets/resource/`, `agent/main.py`, `deps/tools/`, `tools/configure.py`, and `assets/MaaCommonAssets` submodule so modules drop directly into a unified `MaaSP` repo.
2. **Adopt Non-Colliding Namespaces**: Keep all Scarlet Gambit pipeline nodes and custom symbols strictly prefixed with `SG_*` (e.g., `SG_Entry`, `SG_Init`, `SG_Read_Board`, `SG_Read_Shop`) so they coexist cleanly alongside `YXHXianYu/MaaSP`'s `SP_*` daily nodes inside one shared MaaFramework `Resource`.
3. **Use Layered Resource Overlays (`base` + `zh_cn` + `en_us`)**: Structure `assets/resource/` as `base/` + `zh_cn/` + `en_us/` (`CN` -> `["./resource/base", "./resource/zh_cn"]`, `Global-EN` -> `["./resource/base", "./resource/en_us"]`).
4. **Match Controller Profile Names & 720p Coordinate Scale**: Keep `Win32-Front` and `Win32-Background` with `display_short_side: 720`, `permission_required: true`, `class_regex: "^UnrealWindow$"`, and `window_regex: "^SilverPalace\\s*$"` (using `SendMessageWithCursorPos` for `Win32-Background`).
5. **Standardize on `ppocr_v6/small` + Portable `agent` Entrypoint**: Align on `MaaCommonAssets/OCR/ppocr_v6/small` in `resource/base/model/ocr/`, avoid committing hardcoded `.venv` paths in `interface.json`, and split tasks via PI v2 `import` (`assets/tasks/scarlet_gambit.json`) + `languages` (`assets/locales/interface/{zh_cn,en_us}.json`).

---

## 3. `Gloaming02/silverpalace-auto` (MIT) — Scarlet Gambit Asset Audit

- **License**: MIT License (`Copyright (c) 2026 Gloaming02`), [LICENSE](https://github.com/Gloaming02/silverpalace-auto/blob/main/LICENSE).
- **Tech Stack**: Standalone Python 3.11 + WinRT OCR (`ocr_server.ps1`) + OpenCV + `app.pyw` GUI, CN `1920×1080` only.
- **Value to Our Project**: Contains MIT-licensed CN Scarlet Gambit game data & mathematical scoring references, already adapted (with MIT attribution in [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md)) into our bilingual JSON catalogs under `data/scarlet_gambit/`.

### 3.1 Usable MIT Catalog Files & Exact Coverage

| Upstream File (GitHub URL) | Content & Schema | Verified Coverage | Usability for Our Bilingual Catalogs |
| :--- | :--- | :--- | :--- |
| [ref_desc.json](https://github.com/Gloaming02/silverpalace-auto/blob/main/ref_desc.json) | `dict[cn_name, clean_cn_desc]` (80 entries) | **63 Informants** + **17 Wax Seals** with clean, OCR-verified CN descriptions (editions stripped) | **High** — Authoritative CN names & exact numerical effect text for Informants, Wax Seals, and all 8 Insignias. |
| [cards.json](https://github.com/Gloaming02/silverpalace-auto/blob/main/cards.json) | `dict[cn_name, {price, knower, desc, seen, pri, arch}]` (87 entries) | Adds **3 more Informants** (`偏爱之冠`, `投机者`, `蛰伏者`) + **9 Drinks** + observed shop prices (`price`) & archetype tags (`arch`). *(Contains 2 OCR-typo duplicates: `强盗`/`强盜`, `结晶`/`结品`.)* | **High** — Net combined catalog across `ref_desc.json` + `cards.json` = **66 unique Informants**, **9 Drinks**, **17 Wax Seals** (92 unique shop items total, CN). Prefer `ref_desc.json` for clean text. |
| [score.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/score.py) | `BASE` dict of Lv.1 `(chips, integrity)` | **All 9 Hand Types** (`族中秘闻` → `散证`) | **High** — Exact CN hand names; Lv.1 values match our EN verification 100%. |
| [market.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/market.py) | `LAGER` dict: `cn_drink -> (cn_hand, chips_delta, integrity_delta)` | **All 9 Drinks (Lagers)** with exact per-level upgrade deltas | **High** — Completes all 9 Drink upgrade deltas (`完美拉格` Straight Flush `+40/+5`, `四彩拉格` Four of a Kind `+40/+4`, `琥珀拉格` One Pair `+15/+2`). |
| [advise.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/advise.py) & [es_value.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/es_value.py) | Exact scoring evaluator (`evaluate()`) + `MODELED` (37 Informants) + `GROWTH` rates | **37 Informants** mathematically modeled (per-card slot order, `同盟` suit-merge, `跳跃` gapped straight, `辐射` score-all, scaling `双射之冠 +8`, `饱和集 +4`, `苦修 +0.3x`, editions `恐惧 +50`, `狡猾 +10`, `愉悦 ×1.5`, `宿命` unsellable) | **High** — Directly translated into declarative JSON effect specs (`trigger`, `chips`, `integrity`, `x_integrity`, `scaling`) in `data/scarlet_gambit/informants/`. |
| [name_check.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/name_check.py) | Description-disambiguated OCR matching (`shop_name()`, `by_description()`, `ALIAS`, `EDITION` regex) | Tested on 710 live shop reads; resolves near-homograph OCR collisions (`双射之冠` vs `双子之冠`, `孪生之冠` vs `李生之冠`, `烟熏拉格` vs `烟中拉格`) | **High** — Adaptable pattern for bilingual OCR disambiguation. |
| [simulate.py](https://github.com/Gloaming02/silverpalace-auto/blob/main/simulate.py) & [afu_shop_screens.json](https://github.com/Gloaming02/silverpalace-auto/blob/main/afu_shop_screens.json) | Offline Monte Carlo run simulator + 30+ captured 4-slot shop screens | Sample 14-round target curve (`TARGETS`), edition odds, sell-price rules (`floor(price/2)`), interest cap | **Medium** — Useful benchmark/test fixtures for solver tuning. |
| [templates/*.png](https://github.com/Gloaming02/silverpalace-auto/tree/main/templates) | 20 binary/crop rank glyphs (`A`..`K`, `40×36px`) | Captured at `1920×1080` client resolution | **Low** — Resolution mismatch with MaaFramework `1280×720`; use native 720p rank templates. |

### 3.2 Explicit Data Gaps in `Gloaming02/silverpalace-auto`
1. **CN-Only (Zero EN Strings)**: Contains no English names or descriptions. EN names come from our live EN captures and `logs/unknown_items.jsonl` auto-discovery.
2. **No Boss / Chamber Effects Catalog**: Does not catalog Difficulty I–VIII stage names or Chamber Effects.
3. **Minimal Character Catalog**: Only notes `02 Alf` (`阿芙`, 6 Informant slots) and a `no_face` flag for `03 Lorin`; our live captures (`40..52`) provide the full 6-character table (`01`..`06`).
4. **29 Remaining Informants Unmodeled in `advise.py`**: Documented in `ref_desc.json`/`cards.json` and now captured as declarative JSON entries in `data/scarlet_gambit/informants/`.

### 3.3 Verified CN ↔ EN Seed Mapping

#### Hand Types (9/9) & Drinks / Lagers (9/9)
| Canonical ID | EN Hand Type | CN Hand Type | Lv.1 (Chips × Integrity) | EN Drink (Observed) | CN Drink (MIT) | Upgrade / Level |
| :--- | :--- | :--- | :---: | :--- | :--- | :---: |
| `straight_flush` | Straight Flush | 族中秘闻 | `100 × 10` | Ambrosia Lager | 完美拉格 | `+40 Chips, +5 Integrity` |
| `four_of_a_kind` | Four of a Kind | 四家族 | `80 × 8` | *(TBD EN capture)* | 四彩拉格 | `+40 Chips, +4 Integrity` |
| `full_house` | Full House | 三二互证 | `60 × 6` | Smokey Lager | 烟熏拉格 | `+25 Chips, +3 Integrity` |
| `flush` | Flush | 同族 | `50 × 6` | Unity Lager | 同心拉格 | `+15 Chips, +3 Integrity` |
| `straight` | Straight | 连环 | `40 × 4` | Five Moons Lager | 五月拉格 | `+30 Chips, +3 Integrity` |
| `three_of_a_kind` | Three of a Kind | 三方 | `40 × 3` | Triple Brew Lager | 三花拉格 | `+20 Chips, +2 Integrity` |
| `two_pair` | Two Pair | 双发 | `40 × 2` | Double Strength Lager | 双料拉格 | `+20 Chips, +2 Integrity` |
| `one_pair` | One Pair | 成对 | `30 × 2` | *(TBD EN capture)* | 琥珀拉格 | `+15 Chips, +2 Integrity` |
| `high_card` | High Card | 散证 | `10 × 1` | Solo Lager | 孤独拉格 | `+10 Chips, +2 Integrity` |

#### Insignias (8/8), Editions (3/3), & Wax Seals (17/17)
| Category | Canonical ID | EN Name (Observed) | CN Name (MIT) | Effect (Verified) |
| :--- | :--- | :--- | :--- | :--- |
| **Insignia + Seal** | `seize` / `ascension` | Seize / Ascension | 劫夺印记 / 升格 | `+30 Chips` (applied to 2 cards) |
| **Insignia + Seal** | `bellow` / `empowerment` | Bellow / Empowerment | 重啸印记 / 赋权 | `+4 Integrity` (applied to 2 cards) |
| **Insignia + Seal** | `chaos` / `transformation` | Chaos / Transformation | 混沌印记 / 嬗变 | `+50 Chips`, no rank, no suit (1 card) |
| **Insignia + Seal** | `opportune_chance` / `opportunity` | Opportune Chance / Opportunity | 契机印记 / 机遇 | `20%` `+20 Integrity`; `7%` `+20` Insider Info (1 card) |
| **Insignia + Seal** | `morph` / `alchemy` | Morph / *(TBD EN)* | 形变印记 / 炼金 | Treated as any suit (1 card) |
| **Insignia + Seal** | `sacrifice` / `offering` | Sacrifice / *(TBD EN)* | 献身印记 / 献礼 | `×2 Integrity`; `25%` chance destroyed on play (1 card) |
| **Insignia + Seal** | `lurk` / `disappearance` | Lurk / Disappearance | 蛰伏印记 / 熄迹 | `×1.5 Integrity` while held in hand (1 card) |
| **Insignia + Seal** | `bind` / `chains` | Bind / Chains | 挟持印记 / 枷锁 | `+3` Insider Info if held at round end (1 card) |
| **Edition + Seal** | `fear` / `deterrence` | Fear / Deterrence | 恐惧 / 威慑 | `+50 Chips` |
| **Edition + Seal** | `cunning` / `artifice` | *(TBD EN)* | 狡猾 / 矫饰 | `+10 Integrity` |
| **Edition + Seal** | `delight` / `pleasure` | Delight / *(TBD EN)* | 愉悦 / 取悦 | `×1.5 Integrity` |
| **Suit Seals (4)** | `moonlight_fervour` / `verdant_growth` / `crystallize` / `wingbeat` | Moonlight Fervour / Verdant Growth / *(2 TBD EN)* | 趋光 / 生息 / 结晶 / 振翅 | Convert up to 3 cards to Moon / Rose / Snowflake / Feather |
| **Utility Seals (2)** | `decay`, `overflow` | *(TBD EN)* | 衰变, 溢流 | Destroy up to 2 cards; Double Insider Info (max `+20`) |

#### Sample Confirmed Informants (EN ↔ CN)
`Trio Crown` ↔ `众者之冠` | `Pair Crown` ↔ `双子之冠` | `Twin Crown` ↔ `双射之冠` | `Family Crown` ↔ `同族之冠` | `Flow Crown` ↔ `流淌之冠` | `Consecutive Crown` ↔ `承继之冠` | `Grand Debut` ↔ `首秀` | `Frost Crown` ↔ `霜雪之冠` | `Bloodrose Crown` ↔ `血蔷之冠` | `Diversity Set` ↔ `互斥集` | `Sacrificial Crown` ↔ `弃子之冠` | `Horned Crown` ↔ `独角之冠` | `Miser` ↔ `守财奴` *(plus 54 additional MIT CN Informants populated in `data/scarlet_gambit/informants/`)*.

---

## 4. `MaaCommonAssets` Bilingual OCR Model Audit

Direct check of [MaaXYZ/MaaCommonAssets/OCR](https://github.com/MaaXYZ/MaaCommonAssets/tree/main/OCR) (`MIT License`, `Copyright (c) 2023 MAA`) and our current local `resource/model/ocr/` (`ppocr_v4/zh_cn/det.onnx` + `ppocr_v4/en_us/rec.onnx` + `ppocr_v4/en_us/keys.txt`).

### 4.1 Model Comparison (`keys.txt` & File Sizes Verified Directly)

| `MaaCommonAssets` Path | `det.onnx` | `rec.onnx` | `keys.txt` Lines | EN Letters & Digits | ASCII Space `' '` in `keys.txt` | Language Support & Notes |
| :--- | ---: | ---: | ---: | :---: | :---: | :--- |
| `OCR/ppocr_v4/en_us` *(current local rec)* | *(uses `v4/zh_cn`)* | 7.66 MB | 95 | 26U / 26L / 10D / 20P | **Yes** (line 95) | EN + digits only. Cannot read Simplified Chinese. |
| `OCR/ppocr_v4/zh_cn` | 4.73 MB | 10.82 MB | 6,623 | 26U / 26L / 10D / 20P | **No** | Supports CN + EN + digits, **but omits word spaces in EN** (e.g. `TwoPair`, `SkipandExit`) and has lower EN font accuracy than v5/v6. |
| `OCR/ppocr_v5/zh_cn` | 4.75 MB | 16.52 MB | 18,383 | 26U / 26L / 10D / 20P | **No** | Multilingual mobile model (Simplified CN, Traditional CN, EN, JP, Pinyin). |
| **`OCR/ppocr_v6/small`** *(Ecosystem Standard)* | **9.89 MB** | **21.15 MB** | **18,708** | **26U / 26L / 10D / 20P** | **No** | **Official 50-language model** (CN/TW/EN/JP + 46 Latin languages); PaddleOCR benchmark: **90.5% Printed CN / 93.3% Printed EN**. Default in `MaaPracticeBoilerplate`, `MAA1999/M9A`, and `YXHXianYu/MaaSP`. |
| `OCR/ppocr_v6/tiny` | 1.79 MB | 4.45 MB | 27,156 | — | — | Ultra-lightweight fallback (86.7% Printed CN / 88.4% Printed EN; 49 languages, no JP). |

### 4.2 Recommendation for Bilingual CN + EN Automation
1. **Avoid `ppocr_v4/zh_cn` for new work**: Although it includes ASCII letters/digits, it lacks an ASCII space token and trails `ppocr_v6/small` in both CN and EN accuracy.
2. **Primary Recommendation — Unified `ppocr_v6/small` in `assets/resource/base/model/ocr/`**:
   - Adopt `MaaCommonAssets/OCR/ppocr_v6/small` via `git submodule` + `tools/configure.py` to keep `.onnx` binaries out of git history.
   - Normalize whitespace (`re.sub(r"\s+", "", text).lower()` / NFKC) in all OCR anchor & catalog matchers so missing ASCII spaces never break matching.
   - Gate the switch on the full offline screenshot replay suite (`uv run python scripts/verify_repo.py --final`).
3. **Zero-Cost Fallback Overlay**: If any EN screen requires strict space-separated tokens, keep `ppocr_v6/small` in `assets/resource/base/model/ocr/` and override only `rec.onnx` + `keys.txt` with `ppocr_v4/en_us` inside `assets/resource/en_us/model/ocr/`.

---

## 5. Attribution Notices

MIT copyright and permission notices for `Gloaming02/silverpalace-auto`, `MaaXYZ/MaaCommonAssets`, and `YXHXianYu/MaaSP` are maintained in [THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md).
