# Scarlet Gambit (红藤秘弈) — Game Rules & Automation Specification

Complete verified technical and gameplay specification for the **Scarlet Gambit (红藤秘弈)** minigame subtree (`/minigames/scarlet-gambit/*`, namespace `SG_*`) inside 《白银之城》 (`SilverPalace`), derived from live playthroughs on `maafw==6.0.0`.

All coordinates and ROIs below are in the **1280×720** (`[x1, y1, x2, y2]` bounds or MaaFramework `[x, y, w, h]` ROI) coordinate space produced by `Win32Controller` with `display_short_side: 720`. Machine-readable catalogs and ROIs live in `data/scarlet_gambit/*.json` (validated by `schemas/*.schema.json`).

- Platform Win32 / `UnrealWindow` / MaaFramework 6.0 invariants: [docs/development/playbook.md](../../../development/playbook.md)
- Global navigation & entry path from `/world/idle` into `/minigames/scarlet-gambit/lobby`: [docs/domains/navigation-topology.md](../../navigation-topology.md)
- Scarlet Gambit-specific pitfalls, recipes, and performance profile: [gotchas.md](gotchas.md), [cookbook.md](cookbook.md), [performance.md](performance.md)

---

## 1. Action & Animation Timing Guidelines

Platform capture/input defaults (`FramePool` + `SendMessageWithCursorPos`, temporary `Seize` only for Informant drag-reorder) are defined in [docs/development/playbook.md](../../../development/playbook.md). Prefer polling expected post-state UI anchors over fixed sleeps; minimum settlement delays observed inside Scarlet Gambit at `2.0x` game speed:

- **Modal open / close** (Rules, Hand Types, Deck View, Informant/Wax Seal tooltip, Tutorial): `0.4–0.8s`.
- **Level Selection entry**: `>= 450ms` `pre_delay` before clicking difficulty; always verify right-panel `Difficulty <Roman>` via OCR before clicking `Begin`.
- **Card select / deselect click**: `0.15–0.25s` between clicks.
- **Discard & draw**: `1.2–1.5s`.
- **Play hand & scoring animation**: `~4–5s` (0 Informants) up to `~7–10s` (3–6 Informants with scaling + `Delight ×1.5`).
- **Table Service Drink purchase**: Plays a `~2.5–3.0s` full-screen hand-upgrade animation hiding the shop UI; wait until `Table Service` / `桌边服务` header reappears before clicking other slots or `Next Round`.
- **Round Start / Round Success transition**: `~2.5–3.5s`.
- **Match loading (`Begin` -> Round 1 Start)**: `~5–8s`.

---

## 2. Subtree State Machine (`/minigames/scarlet-gambit/*`) & 1280×720 ROIs

Subtree Root Reset Anchor: **`/minigames/scarlet-gambit/lobby`** (`LOBBY`). Exiting via `(1230, 42)` unwinds back to Layer 1 global navigation (see [navigation-topology.md](../../navigation-topology.md)).

### State Flow Overview

```text
LOBBY (01_lobby, 40..45)  [Subtree Root Anchor]
  ├─ click (i) ───────────────► RULES_MODAL (02_rules_01..03) ──► X / ESC ──► LOBBY
  ├─ click < Q / > E ─────────► Cycle Character 01..06 on LOBBY
  └─ click Challenge ─────────► LEVEL_SELECT (03, 32, 46)
                                  ├─ click Back ──► LOBBY
                                  └─ click Begin ─► LOADING (04)
                                                      ├─ first Diff V entry ─► TUTORIAL_MODAL (33) ─► Confirm ─► ROUND_START
                                                      └─ auto ──────────────► ROUND_START (05, 15, 22, 23, 28, 36, 47)
                                                                                └─ click anywhere ─► MATCH_BOARD (06, 09, 16, 24, 29, 37, 48, 50, 52)
                                                                                                       ├─ Hand Types ──► HAND_TYPES_OVERLAY (07)
                                                                                                       ├─ Deck ────────► DECK_VIEW_POPUP (08, 49, 51)
                                                                                                       ├─ Pause/Exit ──► PAUSED_MODAL (25) ─► End & Tally ─► CONFIRM_DIALOG
                                                                                                       ├─ Wax Seal ────► WAX_SEAL_POPUP (17) ─► Use ─► WAX_SEAL_TARGET (18)
                                                                                                       ├─ Discard ─────► (draw anim) ─► MATCH_BOARD
                                                                                                       └─ Play ────────► SCORING_ANIM (10)
                                                                                                                           ├─ score < target & plays > 0 ──────► MATCH_BOARD
                                                                                                                           ├─ score < target & plays == 0 ─────► DEFEAT_SUMMARY (30) ─► DEFEAT_ACTIONS (31) ─► Exit ─► LOBBY
                                                                                                                           ├─ score >= target & regular < N ───► ROUND_SUCCESS (12) ─► TABLE_SERVICE_SHOP (13, 35) ─► Next Round ─► ROUND_START
                                                                                                                           ├─ score >= target & regular == N (Diff IV+) ─► SCARLET_FINALE_PROMPT (34)
                                                                                                                           │                                                 ├─ Tally ──────────► VICTORY_SUMMARY (26, 38) ─► REWARD_CLAIM (27, 39) ─► LOBBY
                                                                                                                           │                                                 └─ Scarlet Finale ─► TABLE_SERVICE_SHOP (35) ─► Finale Rounds 13..20 ─► VICTORY_SUMMARY (38)
                                                                                                                           └─ score >= target & final round ───► VICTORY_SUMMARY (26, 38) ─► REWARD_CLAIM (27, 39) ─► Skip and Exit / Exit ─► LOBBY
```

### Detailed Screen States & ROIs (`[x1, y1, x2, y2]` and click center `(cx, cy)`)

All canonical `[x, y, w, h]` ROIs, button coordinates, and bilingual `en_us` / `zh_cn` OCR anchors are stored in [ui_layout.json](../../../../data/scarlet_gambit/ui_layout).

#### 1. `LOBBY` (`01_lobby.png`, `40_lobby_after_diff5_unlocked.png` – `45_char06_lobby.png`)

- **Anchors**: OCR `"Scarlet Gambit"` / `"红藤秘弈"` `[65, 25, 220, 58]`; `"Challenge"` / `"挑战"` `[1025, 610, 1225, 650]`; `"Cleared:"` / `"已通关"` `[1050, 650, 1190, 675]`.
- **Controls & ROIs**:
  - Rules `(i)`: `(1032, 42)` | Free Time counter: `[1075, 28, 1155, 56]` | Exit (`X`): `(1230, 42)`
  - Character switch `< Q` / `> E`: `(47, 355)` / `(1232, 355)` (cyclic across `01`..`06`)
  - Active Deck Title & Passive: `[85, 200, 400, 385]` — combine stylized serif character name patterns with the crisp passive body text directly below it (see [gotchas.md](gotchas.md)).
  - `Scarlet Sojourn` (Intrigue pass): `(85, 578)` | `Secret Trade` (Antique Coin store): `(85, 650)`
  - **`Challenge` button**: `[990, 608, 1245, 665]`, click `(1110, 635)` (replaced by lock condition text on locked characters such as `06 Gratia` in `45_char06_lobby.png`).

#### 2. `RULES_MODAL` (`02_rules_01.png` – `02_rules_03.png`)

- **Anchors**: OCR `"Scarlet Gambit Rules"` `[350, 200, 620, 255]`.
- **Controls**: Close `X` `(902, 224)` or `ESC` (`0x1B`); scrollbar track `x = 891`, `y = 260..480`.

#### 3. `LEVEL_SELECT` (`03_difficulty_select.png`, `32_diff5_level_select.png`, `46_char02_alf_level_select.png`)

- **Anchors**: OCR `"Level Selection"` `[65, 42, 210, 68]`; `"Begin"` `[1065, 645, 1165, 678]`.
- **Controls & ROIs**:
  - Left difficulty column (`x = 105`, `stride_y = 74`): `y = [118, 192, 266, 340, 414, 488, 562, 636]` for `I`..`VIII` (`01 Red Rose` exposes `I`–`VIII`; characters `02`–`05` expose `I`–`III` at the top 3 positions).
  - Right info panel: `[960, 70, 1260, 630]` (`difficulty_header` OCR ROI `[955, 85, 1175, 135]` verifies `Difficulty <Roman>`).
  - Back arrow: `(1230, 42)` | **`Begin`**: `[973, 640, 1250, 682]`, click `(1111, 661)`.

#### 4. `LOADING` (`04_loading.png`)

- **Anchors**: Bottom-right progress badge `[1200, 625, 1265, 685]`, bottom-left lore area `[15, 560, 935, 690]`. Wait until transitioned.

#### 5. `TUTORIAL_MODAL` (`33_tutorial_curio_exchange.png`) & `CONFIRM_DIALOG`

- **`TUTORIAL_MODAL`** (one-time popup on first Difficulty V entry: `"Scarlet Gambit - Curio Exchange"`):
  - **Anchors**: Header `[350, 98, 690, 140]` (`"Curio Exchange"` / `"Scarlet Gambit - Curio Exchange"`), body `[345, 495, 925, 565]`, single bottom-center golden **`Confirm`** button `[534, 655, 746, 692]` (no `Cancel` button, distinguishing it from `WAX_SEAL_TARGET`).
  - **Action**: Click `Confirm` `(640, 673)`.
- **`CONFIRM_DIALOG`** (e.g. `Hint` after clicking `End and Tally` in `PAUSED_MODAL`):
  - **Anchors**: `"Hint"` `[590, 260, 690, 300]`, `"Cancel"` `[418, 408, 632, 446]`, `"Confirm"` `[648, 408, 862, 446]`. Click `(754, 427)` or `(525, 427)`.

#### 6. `ROUND_START` (`05`, `15`, `22`, `23`, `28`, `36`, `47`)

- **Anchors**: `"Round Start"` / `"Round X/Y"` in `[215, 315, 425, 410]`; `"Press anywhere to continue"` `[540, 635, 740, 665]`.
- **Scarlet Finale Badge** (`36_scarlet_finale_round1_start.png`): Purple `"Scarlet Finale"` badge directly below `Round 13/20` at `[245, 398, 350, 424]`.
- **Info ROIs**: Opponent name `[825, 275, 1020, 310]`, Target Score `[1030, 335, 1135, 368]`, Victory Rewards `[1050, 385, 1135, 418]`.
- **Action**: Click neutral `(640, 360)`.

#### 7. `MATCH_BOARD` (`06`, `09`, `16`, `24`, `29`, `37`, `48`, `50`, `52`)

- **Anchors**: `"Discard"` `[390, 442, 535, 478]` and `"Play"` `[755, 442, 890, 478]`; `"Informants:"` `[162, 78, 282, 108]`; `"Wax Seals:"` `[1015, 215, 1130, 243]`.
- **Top-Left Toolbar**: Pause `(46, 36)`, Hand Types `(95, 36)`, Speed `2.0x` `(138, 36)`, Insider Info `[245, 22, 315, 56]`.
- **Top-Center Live Hand Preview**: Hand label `[520, 56, 760, 88]`, Chips `[505, 82, 625, 114]`, Integrity `[655, 82, 775, 114]`.
- **Top-Right Round & Score HUD**:
  - Purple `"Scarlet Finale"` badge (during Finale rounds, `37_scarlet_finale_round1_board.png`): `[1080, 32, 1170, 52]`.
  - `Round X/Y`: `[1080, 44, 1175, 72]` | Base reward: `[1105, 70, 1155, 90]`
  - `You:`: `[1000, 95, 1092, 117]` | `Opponent:`: `[1140, 92, 1270, 118]`.
- **Left Informants Panel (`Informants: N/M`, where `M = 5` standard, `6` on `02 Alf`, `4` on `05 Argos`)**:
  - **Fixed `220px` vertical container** (`x ∈ [190, 263]`, `click_x = 226`, `y ∈ [106, 325]` on Board):
    - Standard `N <= 5` slots (`stride = 44px`): `y = [126, 170, 214, 258, 302]`.
    - **Compressed `N = 6` slots (`02 Alf / 阿芙`, 实机 `1280×720` 框架抓帧（`PI_USER_DATA_DIR/debug/` 或 MSE 实时取帧）)**: Stride compresses from `44px` to **`36.1px`** inside the same container — never extrapolate to `y = 346`. Exact 6-slot Board centers: `[[226, 125], [226, 161], [226, 197], [226, 234], [226, 270], [226, 306]]`.
  - Clicking opens tooltip + `Sell` / `出售` (`+floor(cost/2)`). Vertical drag-reorder requires temporary `Seize` `post_swipe(226, src_y, 226, dst_y, 600)`.
- **Right Wax Seals Panel (`Wax Seals: N/2`)**:
  - Slot 1 center `(1071, 178)` (with 2 seals: `(1038, 178)` and `(1104, 178)`). Popup `Sell` `(1071, 232)`, `Use` `(1071, 267)`.
- **Action & Hand Controls**:
  - `Discard (N)` `(460, 460)` | `Play (N)` `(820, 460)` | `Reset` `(220, 540)` | `Rank`/`Suit` sort `(220, 598)` | Deck pile `(1055, 595)` with count `[1020, 658, 1095, 686]`.
- **Hand Card Geometry (1 to 10+ Cards)**:
  - Hand count badge (`N/M`, e.g. `8/8` or `10/10`): `[610, 652, 675, 680]`.
  - **Standard `<= 8` cards** (`06_match_board.png`): Unselected `card_w = 73.75`, `height = 113`, `y ∈ [537, 649]`, centered around `x = 646.5` (`x ∈ [352, 941]` for 8 cards). Selected cards lift up by `~43px` (`y1 ≈ 492..494`); clicking `(cx, 565)` hits both states.
  - **Overlapping `> 8` cards (`05 Argos` `10/10` hand, `52_char05_argos_r1_board_10cards.png`)**: All 10 cards compress inside the same horizontal container `x ∈ [345, 947]` (`total_w = 603px`, `card_w ≈ 73.75px`), reducing horizontal stride to `stride = (total_w - card_w) / (N - 1)` (`~58.8px` for `N = 10`). Always parse `N` from the `N/M` badge rather than dividing `total_w / 73.75`. Every card's top-left rank glyph (`[x1, y1+1, 29, 27]`) and mini suit icon (`[x1+4, y1+35, 18, 18]`) remain 100% unobstructed even at `N = 10`.

#### 8. `HAND_TYPES_OVERLAY` (`07`), `DECK_VIEW_POPUP` (`08`, `49`, `51`), `WAX_SEAL_TARGET` (`18`)

- **`HAND_TYPES_OVERLAY`**: Anchored strictly by `"Chips X Integrity"` / multi-row table header in `[360, 185, 720, 300]` (excludes Drink upgrade animations displaying `"Level"`). Dismiss at `(640, 660)`.
- **`DECK_VIEW_POPUP`**: Anchored by `"Insignia"` / `"Seize"` / `"Bellow"` in `[700, 445, 920, 510]`. Shows remaining suit counts, rank counts (`A..K`), and all 8 Insignia totals. Close by clicking deck pile `(1055, 595)`.
- **`WAX_SEAL_TARGET`**: Anchored by both `"Cancel"` `[430, 645, 515, 675]` and `"Confirm"` `[765, 645, 850, 675]`. Cards shift slightly upward to `y ∈ [506, 620]`; click target card(s) then `Confirm` `(806, 661)` or `Cancel` `(473, 661)`.

#### 9. `ROUND_SUCCESS` (`12`) & `SCARLET_FINALE_PROMPT` (`34`)

- **`ROUND_SUCCESS`**: Golden `Success` banner (`[215, 315, 425, 410]`), `Obtained Insider Info` (`[850, 295, 1060, 325]`), `"Press anywhere to continue"`. Click `(640, 360)`.
- **`SCARLET_FINALE_PROMPT`** (final regular round `12/12` on Diff IV+): Same golden `Success` banner, but bottom bar `[295, 605, 1255, 687]` replaces tap-to-continue with two buttons:
  - **`Tally`**: `[360, 628, 572, 666]`, click `(466, 647)` -> immediate settlement (`VICTORY_SUMMARY`).
  - **`Scarlet Finale`**: `[707, 628, 919, 666]`, click `(814, 647)` -> Table Service Shop (`35`) followed by bonus rounds `13/20`..`20/20`.

#### 10. `TABLE_SERVICE_SHOP` (`13_*`, `35_scarlet_finale_shop.png`)

- **Anchors**: `"Table Service"` `[285, 155, 425, 190]`; `"Reroll"` + `"Next Round"` in bottom bar `[295, 605, 1255, 687]`.
- **2×2 Dynamic Item Grid** (all 4 slots can spawn Informants, Drinks, or Wax Seals — always classify dynamically by catalog lookup, rarity presence, and description keywords):
  - Slot 0 (Top-Left): box `[295, 190, 630, 335]`, purchase click `(573, 319)`.
  - Slot 1 (Top-Right): box `[655, 190, 990, 335]`, purchase click `(934, 319)`.
  - Slot 2 (Bottom-Left): box `[295, 338, 630, 483]`, purchase click `(573, 466)`.
  - Slot 3 (Bottom-Right): box `[655, 338, 990, 483]`, purchase click `(934, 466)`.
  - Sold slots display `"No items yet"` / `"暂无道具"`.
- **Left Informants Panel (shifted down `+60px` vs Board, fixed `220px` container `y ∈ [166, 385]`)**: Header `[160, 140, 280, 172]`; standard `N <= 5` centers `x = 226`, `y = [185, 228, 272, 315, 358]`; compressed `N = 6` centers (实机 `1280×720` 框架抓帧（`PI_USER_DATA_DIR/debug/` 或 MSE 实时取帧）, `stride = 36.1px`): `[[226, 185], [226, 221], [226, 257], [226, 294], [226, 330], [226, 366]]`.
- **Bottom Controls**: `Reroll` / `更换` `(477, 647)` (cost ROI `[408, 634, 432, 660]`), `Next Round` / `下一回合` `(801, 647)`.

#### 11. `PAUSED_MODAL` (`25`), `VICTORY_SUMMARY` (`26`, `38`), `REWARD_CLAIM` (`27`, `39`), `DEFEAT_*` (`30`, `31`)

- **`PAUSED_MODAL`**: `"Paused"` `[40, 40, 195, 95]`. Does **not** close on `ESC` — click `Continue` `(120, 540)` or `X` `(1225, 44)`. `Leave for Now` `(120, 600)` saves mid-run; `End and Tally` `(120, 660)` opens `CONFIRM_DIALOG`.
- **`VICTORY_SUMMARY`**: Golden crest + `"Success"`, `"Highest Chip Value"`, `"Most Played Hand"`, `"Informant Combination"` (plus `"Scarlet Finale"` badge and `20/20` on Finale completion in `38_scarlet_finale_victory.png`). Click `(640, 360)`.
- **`REWARD_CLAIM`**:
  - Unclaimed state (`27_reward_claim.png`): `"Items obtained"` + `"Expend Free Time to claim Contention rewards"` + claim count `(-)` `(529, 349)` / `(+)` `(751, 349)`. Buttons: **`Skip and Exit`** `(414, 659)` (**0 Free Time**), `Try Again` `(640, 659)`, `Claim Rewards` `(866, 659)` (`5 Free Time` per claim for `5,000` Antique Coins).
  - Post-claim / zero-claim state (`39_scarlet_finale_rewards.png`): Only two buttons remain: **`Exit`** `(471, 659)` and `Try Again` `(808, 659)`.
- **`DEFEAT_SUMMARY` & `DEFEAT_ACTIONS`** (`30`, `31`, `zh_cn/22_defeat_summary.png`, `zh_cn/23_defeat_actions.png`): Silver crest + `"Out of Plays"` / `"竞秘失败"`. Click `(640, 360)` on summary, then **`Exit`** / **`退出`** `(471, 659)` or `Try Again` / `重新挑战` `(808, 659)`.

### Live-Verified Bilingual (`en_us` ↔ `zh_cn`) UI Anchors

Verified directly across all 26 live `zh_cn` `1280×720` framework captures (`PI_USER_DATA_DIR/debug/` or MSE live frames) and synced in [ui_layout.json](../../../../data/scarlet_gambit/ui_layout):

| UI Element / State | `en_us` (Verified)                                                                                                                            | `zh_cn` (Live-Verified)                                                                                                                                              |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Mode / Lobby       | `Scarlet Gambit`, `Challenge`, `Cleared:`                                                                                                     | `红藤秘弈`, `挑战`, `已通关`                                                                                                                                         |
| Level Select       | `Level Selection`, `Begin`, `Scarlet Finale`                                                                                                  | `关卡选择`, `开始竞秘`, `完成前置难度后解锁`, `红藤尽头`                                                                                                             |
| Board & Popups     | `Informants:`, `Wax Seals:`, `Play`, `Discard`, `Insignia Cards`                                                                              | `知情者`, `火漆`, `出牌`, `弃牌`, `印记牌`                                                                                                                           |
| Wax Seal Actions   | `Sell`, `Use`, `Cancel`, `Confirm`                                                                                                            | `出售`, `使用`, `取消`, `确认`                                                                                                                                       |
| Table Service Shop | `Table Service`, `Purchase`, `No items yet`, `Reroll`, `Next Round`                                                                           | `桌边服务`, `购买`, `暂无道具`, `更换`, `下一回合`                                                                                                                   |
| Shop Rarities      | `Common`, `Rare`, `Epic`, `Legendary`                                                                                                         | `普通`, `罕见`, `稀有`, `至高`                                                                                                                                       |
| Pause & Confirm    | `Paused`, `Continue`, `Leave for Now`, `End and Tally`, `Hint`                                                                                | `暂停中`, `继续`, `暂时离开`, `终止并结算`, `提示`                                                                                                                   |
| Victory & Rewards  | `Success`, `Highest Chip Value`, `Most Played Hand`, `Informant Combination`, `Items obtained`, `Skip and Exit`, `Claim Rewards`, `Try Again` | `竞秘成功`, `最高传闻价值`, `常用牌型`, `知情者组合`, `获得道具`, `有竞秘奖励需要耗费空闲行程领取`, `跳过并退出`（胜利）/ `退出`（失败有奖）, `领取奖励`, `重新挑战` |
| Defeat             | `Out of Plays`, `No rewards available`, `Exit`                                                                                                | `竞秘失败`, `无可领取的竞秘奖励`, `退出`                                                                                                                             |

---

## 3. Complete Scarlet Gambit Rules

### Deck, Suits, and Base Resources

- Standard **52-card** Scarlet Vine deck (reshuffled every round; modified by specific Characters below).
- **4 Suits** (`Suit`-sort order and RGB prototypes in `ui_layout.json`):
  1. **Moon (月牙)** — Gold crescent: RGB `~(207, 183, 121)`
  2. **Rose (蔷薇)** — Crimson rose: RGB `~(155, 95, 98)`
  3. **Snowflake (雪花)** — Indigo 8-point star: RGB `~(72, 86, 115)`
  4. **Feather (羽毛)** — Teal peacock plume: RGB `~(106, 140, 130)`
- **Ranks & Base Chips**: `A = 11` (high in `A-K-Q-J-10` and low in `5-4-3-2-A`), Face cards (`K, Q, J`) `= 10`, Number cards (`2–10`) `= face value`.
- **Base Starting Resources**: Hand size `8`, Plays `4`, Discards `4`, Insider Info `5`, Informant slots `5`, Wax Seal slots `2`.

### Hand Types & Drinks (All 9 Complete)

Canonical data in [hand_types.json](../../../../data/scarlet_gambit/hand_types.json) and [drinks.json](../../../../data/scarlet_gambit/drinks.json):

| Hand Type (EN / ZH)           | Lv.1 Chips | Lv.1 Integrity | Lv.1 Score | Drink (EN / ZH, Cost 3)          | Per-Level Upgrade         |
| ----------------------------- | ---------: | -------------: | ---------: | -------------------------------- | ------------------------- |
| **Straight Flush** / 族中秘闻 |        100 |             10 |       1000 | Ambrosia Lager / 完美拉格        | `+40 Chips, +5 Integrity` |
| **Four of a Kind** / 四家族   |         80 |              8 |        640 | _(EN TBD)_ / 四彩拉格            | `+40 Chips, +4 Integrity` |
| **Full House** / 三二互证     |         60 |              6 |        360 | Smokey Lager / 烟熏拉格          | `+25 Chips, +3 Integrity` |
| **Flush** / 同族              |         50 |              6 |        300 | Unity Lager / 同心拉格           | `+15 Chips, +3 Integrity` |
| **Straight** / 连环           |         40 |              4 |        160 | Five Moons Lager / 五月拉格      | `+30 Chips, +3 Integrity` |
| **Three of a Kind** / 三方    |         40 |              3 |        120 | Triple Brew Lager / 三花拉格     | `+20 Chips, +2 Integrity` |
| **Two Pair** / 双发           |         40 |              2 |         80 | Double Strength Lager / 双料拉格 | `+20 Chips, +2 Integrity` |
| **One Pair** / 成对           |         30 |              2 |         60 | _(EN TBD)_ / 琥珀拉格            | `+15 Chips, +2 Integrity` |
| **High Card** / 散证          |         10 |              1 |         10 | Solo Lager / 孤独拉格            | `+10 Chips, +2 Integrity` |

Only cards forming the hand type count as **scoring cards** (except `Chaos` Insignia cards, which always score). Extra unscoring cards played alongside `<5`-card hands are discarded for free and trigger effects like _Sacrificial Crown_.

### Exact Scoring Order

Verified mathematically across Round 1 (`128`), Round 2 (`330`), Round 4 (`2,250`), Round 6 (`11,760`), and Difficulty V Finale (`90,750`):

1. **Base Hand Value**: Load `Chips` and `Integrity` from the hand type's current level.
2. **Played Scoring Cards (left to right)**: Add base rank Chips -> apply card Insignia & Edition (`Fear +50 Chips`, `Cunning +10 Integrity`, `Delight ×1.5 Integrity`) -> trigger on-card Informants (_Grand Debut_, _Frost Crown_, _Bloodrose Crown_, etc.).
3. **Held-in-Hand Effects**: Resolve held-card Insignias (`Lurk ×1.5 Integrity`) and held-card Informants.
4. **Informant Panel (top to bottom, Slots 1 → M)**: Resolve each Informant's main effect followed by its Edition. Fractional `Integrity` (e.g. from `×1.5`) is preserved until final multiplication. Always order additive `+Integrity` Informants **above** multiplicative `×Integrity` / `Delight` Informants.
5. **Final Score**: `This Play = Chips × Integrity`, added to `You:`. Round ends immediately once `You >= Opponent`.

### Economy, Insignias, Editions, & Catalogs

- **End-of-Round Income** (standard characters): `Victory Rewards` (base `4`, modified by Chamber Effects) + `Remaining Plays` (`+1` each) + `Bonus Info` (`+1` per `5` Insider Info held, capped at `+5` at `25+` Insider Info).
- **Shop Reroll & Selling**: Reroll starts at `4` per shop visit (`+1` per reroll, resets next round). Informants and Wax Seals sell for `floor(price / 2)` unless marked **Fated** (`宿命`, cannot be sold or destroyed).
- **All 8 Insignias** ([insignias.json](../../../../data/scarlet_gambit/insignias.json)): `Seize` (`+30 Chips`), `Bellow` (`+4 Integrity`), `Chaos` (`+50 Chips`, no rank/suit, always scores), `Opportune Chance` (`20%` `+20 Integrity`, `7%` `+20` Insider Info), `Morph` (wild suit), `Sacrifice` (`×2 Integrity`, `25%` destroy on play), `Lurk` (`×1.5 Integrity` while held in hand), `Bind` (`+3` Insider Info if held at round end).
- **All 3 Editions**: `Fear / 恐惧` (`+50 Chips`), `Cunning / 狡猾` (`+10 Integrity`), `Delight / 愉悦` (`×1.5 Integrity`).
- **Full Catalogs**: 68 Informants ([informants.json](../../../../data/scarlet_gambit/informants)) and 17 Wax Seals ([wax_seals.json](../../../../data/scarlet_gambit/wax_seals.json)) are maintained declaratively in JSON.

### Difficulty Progression & Chamber Effects

Canonical data in [chamber_effects.json](../../../../data/scarlet_gambit/chamber_effects.json).

#### `01 Red Rose` / 红蔷薇 (8 Difficulties: `I`–`VIII`)

| Difficulty | Stage Name (EN / ZH)                   |    Regular Rounds | Intrigue (Perfect Clear) | Chamber Effects                                                                                                          | Scarlet Finale |
| ---------- | -------------------------------------- | ----------------: | -----------------------: | ------------------------------------------------------------------------------------------------------------------------ | -------------- |
| **I**      | Outsiders' Hall / 门外人大厅           |                 6 |                      100 | None                                                                                                                     | No             |
| **II**     | Public Parlour / 公共休息室            |                 8 |                      100 | None                                                                                                                     | No             |
| **III**    | Silent Corridor / 静默廊道             |                10 |                      100 | None                                                                                                                     | No             |
| **IV**     | Contender Lounge / 竞秘者沙龙          |                12 |                      160 | `Victory Rewards -1` (`胜利奖励-1`)                                                                                      | Yes            |
| **V**      | Round Table Hall / 圆桌小厅 (`32`)     |                12 |                      160 | `Contender Intel Increase` + `Victory Rewards -1`                                                                        | Yes            |
| **VI**     | Velvet Chamber / 丝绒耳室 (`zh_cn/07`) | 12 (22 w/ Finale) |                      170 | Adds `Fated Informants` (`宿命知情者`: cannot sell or destroy) + Intel Increase + `Victory Rewards -1`                   | Yes            |
| **VII**    | _(EN TBD)_ / 烛照之台 (`zh_cn/07b`)    |                14 |                      190 | Adds **`Discards -1`** (`弃牌次数-1`, `discards_delta: -1`) + higher `宿命` rate + Intel Increase + `Victory Rewards -1` | Yes            |
| **VIII**   | _(EN TBD)_ / 红藤深处 (`zh_cn/07c`)    |                14 |                      190 | Adds further Intel Increase (`情报价值进一步提高`) + further `宿命` rate up + `弃牌次数-1` + `Victory Rewards -1`        | Yes            |

- **Difficulty I Observed Targets**: `120 -> 225 -> 300 -> 1000 -> 1500 -> 2000`.
- **Difficulty IV / V Round 1 Target**: `150` (Victory Reward `3`).
- **Difficulty VI (`丝绒耳室`) Observed Targets (R1–R11)**: `150 -> 225 -> 300 -> 1000 -> 1500 -> 2200 -> 3500 -> 5250 -> 7000 -> 8000 -> 12000` (Victory Reward `3`).
- **Curio Exchange Tutorial (`33_tutorial_curio_exchange.png`)**: Entering Difficulty V for the first time displays a one-time modal explaining that Antique Coins can unlock stronger Informants in Curio Exchange to expand the Table Service pool.

#### Characters `02`–`05` (`06` similar): 3 High-Tier Difficulties (`Cleared: 0/3`)

- Verified on `02 Alf / 阿芙` (`46_char02_alf_level_select.png`, `zh_cn/07`): Non-starter characters have **3 difficulties (`I`–`III`)** instead of 8, beginning directly at the Difficulty VI tier (`Velvet Chamber` / `丝绒耳室`):
  - **Difficulty I (`Velvet Chamber` / `丝绒耳室`)**: `12` Regular Rounds, `Intrigue 170`, `Scarlet Finale` (`红藤尽头`) enabled, Round 1 target `150` (Victory Reward `3`), with **3 stacked Chamber Effects**:
    1. _Table Service may provide Informants with a Fated effect (cannot be sold or destroyed)._ (`桌边服务中会提供带有宿命效果(无法卖出或摧毁)的知情者`)
    2. _The Intel required to defeat Contenders will increase._ (`战胜竞秘者所需的情报价值将提高`)
    3. _Insider Info gained from defeating Contenders: -1._ (`战胜竞秘者后获得的秘密线索-1`)

### Scarlet Finale (红藤终局 / 红藤尽头)

Verified end-to-end on Difficulty V (`34_scarlet_finale_prompt.png` through `39_scarlet_finale_rewards.png`):

- **Trigger**: Upon clearing the final regular round (`Round 12/12`) on Difficulty IV+ (or any Character `02`–`05` difficulty), the game presents `SCARLET_FINALE_PROMPT` (`Tally` vs `Scarlet Finale`).
- **Structure**: Choosing `Scarlet Finale` enters a normal Table Service Shop (`35_scarlet_finale_shop.png`) and extends the run by **8 bonus rounds** (`Round 13/20` through `Round 20/20`), marked by purple `Scarlet Finale` badges on `ROUND_START` and `MATCH_BOARD`, with shops between every round.
- **Target Scaling**: Escalates sharply — Round `13/20` on Difficulty V starts at **`20,000`** (`36_scarlet_finale_round1_start.png`, Victory Reward `3`), requiring strong multiplicative / scaling Informant builds (full `20/20` clear verified with `90,750` top hand in `38_scarlet_finale_victory.png`).
- **Rewards & Automation Policy**:
  - Clearing regular rounds (`12/12`) already grants full `Intrigue` (`+160` on Diff V; `38_scarlet_finale_victory.png` confirms `20/20` still grants `Intrigue +160`), `1st Clear Rewards`, and next-difficulty / character unlocks.
  - Scarlet Finale rewards extra Contention Reward claims (spending `Free Time` for Antique Coins) and high-score records; losing during Finale preserves all regular completion rewards.
  - Therefore, default `--finale-mode auto` clicks **`Tally`** for fast 0-Free-Time Intrigue / progression runs and enters **`Scarlet Finale`** when `--claim-rewards` is enabled (or explicitly forced via `--finale-mode finale`).

### Playable Characters / Decks (`01`–`06`)

Verified from `40_lobby_after_diff5_unlocked.png` – `52_char05_argos_r1_board_10cards.png` and [characters.json](../../../../data/scarlet_gambit/characters.json):

| #    | Canonical ID  | Name (EN / ZH)        | Unlock Condition                                                        | Passive & Mechanical Modifiers                                                                                                                                                    | Solver Implications                                                                                         |
| ---- | ------------- | --------------------- | ----------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| `01` | `01_red_rose` | **Red Rose** / 红蔷薇 | Starter                                                                 | `+10` Insider Info at game start (`15` total). Standard 52-card deck, 8 hand, 4 plays, 4 discards, 5 Informants. 8 difficulties (`I`–`VIII`).                                     | Early shop snowball; easily reaches 25-money interest cap by Round 2–3.                                     |
| `02` | `02_alf`      | **Alf** / 阿芙        | Clear Red Rose Diff V                                                   | Max Informants `+1` (**6 slots**, compressed `36.1px` stride), Plays per round `-1` (**3 plays**). Standard 52-card deck (`44/52` after 8-card draw). 3 difficulties (`I`–`III`). | Higher ceiling from 6 Informants; stricter 1–2 play clearing pressure due to 3 plays.                       |
| `03` | `03_lorin`    | **Lorin** / 劳伦      | Clear Red Rose Diff V                                                   | Starts with **no face cards** — **40-card deck** (`A` + `2–10` × 4 suits; `32/40` after draw, 0 `J/Q/K` confirmed in `51_char03_lorin_deck_view.png`).                            | Never buy Face-card Informants (_Grand Debut_, etc.); higher pair/straight density in 40-card deck.         |
| `04` | `04_bentham`  | **Bentham** / 边沁    | Clear Red Rose Diff V                                                   | Both remaining plays AND remaining discards grant `+1` Insider Info at round end; **no Bonus Info (interest) income**.                                                            | Disable 25-money interest hoarding in shop; every Discard effectively costs 1 Insider Info.                 |
| `05` | `05_argos`    | **Argos** / 尔阁      | Clear Red Rose Diff V                                                   | Max hand size `+2` (**10-card overlapping hand**, `42/52` deck in `52`), Max Informants `-1` (**4 slots**).                                                                       | Huge hand consistency (`C(10, 1..5) = 637` subsets); prioritize high-impact Informants due to 4-slot cap.   |
| `06` | `06_gratia`   | **Gratia** / 库拉蒂   | Popularity Lv. 8 + Clear Red Rose Diff V (`知名度8级且通关红蔷薇难度V`) | Starts with **26 Moon and 26 Feather** cards (0 Rose, 0 Snowflake; 52-card dual-suit deck).                                                                                       | Flush / Straight Flush become near-guaranteed; prioritize Unity/Ambrosia Lager and Moon/Feather Informants. |

---

## 4. Solver Strategy Principles

1. **One-Shot Rounds for Economy**: Unused Plays grant `+1` Insider Info each (and on `04 Bentham`, unused Discards do too). Aim to clear early rounds in 1 play.
2. **Respect Interest vs Bentham Exception**: Standard characters cap Bonus Info at `+5` (`25` Insider Info); avoid wasteful rerolls below `25` unless buying a build-defining Informant. On `04 Bentham`, spend freely since interest is disabled.
3. **Balance `+Chips`, `+Integrity`, and `×Integrity`**: Pair scaling `+Integrity` (_Twin Crown_) with multiplicative `×Integrity` (`Delight ×1.5` or `xMult` Informants), placing additive `+Integrity` slots **above** multiplicative slots.
4. **Exploit "Includes" Wording**: _"includes a One Pair"_ triggers on One Pair, Two Pair, Three of a Kind, Full House, and Four of a Kind.
5. **Active Wax Seal Deployment**: Apply held buff Wax Seals (_Empowerment_, _Ascension_, _Deterrence_, _Disappearance_, Suit changers) onto optimal cards before playing lethal or scaling hands.
6. **Exact Subset Search**: Exhaustively evaluate all `C(n, k)` (`1 <= k <= 5`) subsets (`218` for 8-card hands, `637` for 10-card Argos hands) — play immediate lethal hands first, otherwise compare EV discards against deck composition (52-card standard vs 40-card Lorin vs dual-suit Gratia).

---

## 5. Captured Reference Frames (`1280×720` framework captures)

| File(s)                                                                                   | Screen State / Content                                                                                                                       |
| ----------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| `01_lobby.png`                                                                            | Scarlet Gambit lobby (`01 Red Rose`, `Cleared: 3/8`, Free Time `260/300`)                                                                    |
| `02_rules_01.png` – `02_rules_03.png`                                                     | Full scrolled text of `Scarlet Gambit Rules` modal                                                                                           |
| `03_difficulty_select.png`                                                                | `Level Selection` (`I`–`VIII`, Difficulty IV `Contender Lounge` details)                                                                     |
| `04_loading.png`                                                                          | Match loading screen (`11%`)                                                                                                                 |
| `05_round_start.png`                                                                      | Round 1/6 Start splash (`Red Rose`, target `120`, reward `4`)                                                                                |
| `06_match_board.png`                                                                      | Active match board (unselected 8-card hand, all 4 suits visible)                                                                             |
| `07_hand_types_01.png`, `07_hand_types_detail.png`                                        | Complete Hand Types table & `Straight Flush` detail popup                                                                                    |
| `08_deck_view.png`                                                                        | Deck remaining popup (Suits, Ranks, 8 Insignia types)                                                                                        |
| `09_cards_selected.png`                                                                   | 4 cards selected (`Two Pair Level 1`, `40 × 2` preview, 43px card lift)                                                                      |
| `10_scoring_anim.png`, `11_round_clear_anim.png`                                          | Mid-scoring animation & round clear transition (`You: 128` vs `120`)                                                                         |
| `12_round_success.png`                                                                    | Round 1/6 Success banner (`Victory 4 + Plays 3 + Bonus 3 = 10`)                                                                              |
| `13_shop.png`, `13_shop_after_{buy,reroll,seal}.png`                                      | Table Service shop, sold state, reroll cost escalation (`4 -> 5`), `Delight 1.5x`, Wax Seal purchase                                         |
| `14_informant_tooltip.png`                                                                | Owned Informant detail + `Sell` button popup                                                                                                 |
| `15_round2_start.png`, `16_round2_board.png`                                              | Round 2/6 start (`225`) and active board with Wax Seal held                                                                                  |
| `17_wax_seal_use.png`, `18_wax_seal_target.png`, `19_insignia_applied.png`                | Wax Seal popup (`Sell`/`Use`), target selection (`Cancel`/`Confirm`), Bellow Insignia visual emblem                                          |
| `20_suit_sort.png`, `21_after_discard.png`                                                | Hand sorted by `Suit` (`Moon -> Rose -> Snowflake -> Feather`); board after Discard                                                          |
| `22_round3_start.png`, `23_round6_boss_start.png`, `24_round6_board_5informants.png`      | Round 3/6 (`300`), Round 6/6 (`2000`), and full `Informants: 5/5` board                                                                      |
| `25_pause_exit_modal.png`                                                                 | `Paused` menu (`Continue`, `Leave for Now`, `End and Tally`, `(i) Rules`)                                                                    |
| `26_run_settlement.png`, `27_reward_claim.png`                                            | Difficulty I Victory summary (`6/6`, `11,760`) & Contention Reward claim (`Skip and Exit`)                                                   |
| `28_diff4_round1_start.png`, `29_diff4_round1_board.png`                                  | Difficulty IV (`Contender Lounge`) Round 1/12 (`150`, reward `3`)                                                                            |
| `30_defeat_settlement.png`, `31_defeat_actions.png`                                       | Defeat settlement (`Out of Plays`, `Exit` / `Try Again`)                                                                                     |
| `32_diff5_level_select.png`                                                               | Difficulty V (`Round Table Hall`, 12 rounds, Intrigue `160`, 2 Chamber Effects, `Scarlet Finale`)                                            |
| `33_tutorial_curio_exchange.png`                                                          | One-time `Scarlet Gambit - Curio Exchange` tutorial modal (single centered `Confirm`)                                                        |
| `34_scarlet_finale_prompt.png`                                                            | Difficulty V `Round 12/12` `Success` prompt with `Tally` and `Scarlet Finale` buttons                                                        |
| `35_scarlet_finale_shop.png`                                                              | Table Service shop entered between `Round 12/12` and Scarlet Finale (`Family Crown`, `Disappearance`)                                        |
| `36_scarlet_finale_round1_start.png`, `37_scarlet_finale_round1_board.png`                | Scarlet Finale `Round 13/20` start & board (purple `Scarlet Finale` badge, target `20,000`, reward `3`)                                      |
| `38_scarlet_finale_victory.png`, `39_scarlet_finale_rewards.png`                          | Scarlet Finale full clear (`Round Table Hall 20/20`, `Intrigue +160`, top hand `90,750`) & post-claim `Exit`/`Try Again` screen              |
| `40_lobby_after_diff5_unlocked.png`                                                       | Lobby after Red Rose Diff V clear (`Cleared: 5/8`, Characters `02`–`05` unlocked at `0/3`)                                                   |
| `41_char02_lobby.png` – `45_char06_lobby.png`                                             | All remaining Character lobby screens: `02 Alf`, `03 Lorin`, `04 Bentham`, `05 Argos`, `06 Gratia` (locked preview)                          |
| `46_char02_alf_level_select.png`                                                          | `02 Alf` Level Selection (`I`–`III` only; Difficulty I `Velvet Chamber`, 12 rounds, Intrigue `170`, 3 stacked Chamber Effects incl. `Fated`) |
| `47_char02_alf_r1_start.png`, `48_char02_alf_r1_board.png`, `49_char02_alf_deck_view.png` | `02 Alf` Round 1/12 (`Informants: 0/6`, `Play (3)`, standard 52-card deck `44/52`)                                                           |
| `50_char03_lorin_r1_board.png`, `51_char03_lorin_deck_view.png`                           | `03 Lorin` Round 1/12 & Deck View proving 40-card no-face deck (`32/40`, `J=0, Q=0, K=0`)                                                    |
| `52_char05_argos_r1_board_10cards.png`                                                    | `05 Argos` Round 1/12 (`Informants: 0/4`, `10/10` overlapping hand in `x ∈ [345, 947]`, deck `42/52`)                                        |

Additional live Simplified Chinese (`zh_cn`) verification frames (26 samples, captured via `PI_USER_DATA_DIR/debug/` or MSE live frames):

| Reference Frame ID (`zh_cn`)                                                            | Screen State / Content                                                                                                       |
| --------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `01_lobby_char01.png` – `06_lobby_char06.png`                                           | All 6 `zh_cn` Character Lobby screens (`01 红蔷薇`, `02 阿芙`, `03 劳伦`, `04 边沁`, `05 尔阁`, `06 库拉蒂`)                 |
| `07_level_select_diff6.png`, `07b_level_select_diff7.png`, `07c_level_select_diff8.png` | `zh_cn` Level Selection for Difficulties VI (`丝绒耳室`), VII (`烛照之台`, `弃牌次数-1`), VIII (`红藤深处`)                  |
| `08_round_start.png`, `09_match_board.png`, `10_hand_types.png`, `11_deck_view.png`     | `02 阿芙` Round Start, Match Board, Hand Types (`族中秘闻`..`散证`), and Deck View (`印记牌`)                                |
| `12_round_success.png`, `13_shop.png`                                                   | `zh_cn` Round Success (`竞秘成功`) and Table Service Shop (`桌边服务`, `更换`, `暂无道具`, `普通`/`罕见`/`稀有`/`至高`)      |
| `14_alf_6_informants_board.png`, `15_alf_6_informants_shop.png`                         | `02 阿芙` full 6/6 Informants on Board (`y=125..306`) and Shop (`y=185..366`), proving `36.1px` compressed vertical stride   |
| `16_wax_seal_target.png`                                                                | `zh_cn` Wax Seal target selection (`取消` / `确认`)                                                                          |
| `17_victory_summary.png`, `18_reward_claim.png`                                         | `zh_cn` Victory summary (`最高传闻价值`, `常用牌型`, `知情者组合`) and Reward Claim (`跳过并退出` / `领取奖励` / `重新挑战`) |
| `19_diff6_r1_start.png`, `20_diff6_r1_board.png`                                        | Difficulty VI (`丝绒耳室`) Round 1/12 start & board (`150`, reward `3`)                                                      |
| `21_paused_modal.png`, `21b_confirm_dialog.png`                                         | `zh_cn` Pause menu (`暂停中`, `终止并结算`) and confirm dialog (`提示`, `取消`/`确认`)                                       |
| `22_defeat_summary.png`, `23_defeat_actions.png`                                        | `zh_cn` Defeat settlement (`竞秘失败`, `无可领取的竞秘奖励`, `退出` / `重新挑战`)                                            |
