# MaaSilverPalace 3C, Combat Kernel, World Map, Ariadne Topology & Player Features Design

**Date**: 2026-12-23
**Branch**: `feat/2026-12-23-3c-combat-map-ariadne-features` (local-only; do not push)
**Status**: Approved by 3-Agent Cross-Discussion & Grounded in Live v1.0.0.36 Sub-Flow Capture

---

## 1. Intent & Why

Real-world gameplay and user feedback on 《白银之城》 (Silver Palace, live v1.0.0.36) exposed four systemic weaknesses plus several high-value daily/weekly loops not yet automated:

1. **Open-world 3C lacks calibration, optical flow, and mount/walk awareness**: `CameraServo` uses an uncalibrated yaw rate (`0.085 deg/px`, 1.9× too high vs live `0.0445 deg/px`) and non-uniform step quanta (~10° hysteresis drift). `CompassSensor` uses a single minimap center (`128, 95`) that fails on overworld (`133.6, 102.8`). Movement holds are hardcoded without character speed calibration ("先定角色测速"), `UnstuckSkill` uses 2D marker displacement (causing false vaults when walking straight), and behind-enemy engagement fails when enemies do not auto-aggro without a left-click opening strike ("宣战").
2. **Combat Kernel fights Simplified Mode and misses parries**: Blocking `CombatBurst` (500–1250ms) misses 300–500ms yellow-parry / red-dodge windows. Blind modulo `E`/`Q`/`1` spam interrupts `简化模式`'s auto-combo chains (verified live: 12 plain LMB taps on Lv.60 厄什栗 deal 50,939 AoE dmg and clear 4/10 enemies in 4s).
3. **World Map (`M`) control is indirect and fragile**: `VKM` is unused, no `sp://map/world` node exists, zoom persistence and overlapping pin disambiguation lists (`传声管咖啡厅` vs `咖啡工坊`) break clicks, and misclicks have no clean recovery.
4. **Ariadne URI Router gets lost on mid-task/intermediate screens**: `observeDetail` collapses every unrecognized screen to `URIBlank`, stalling 30s in `handleBlankLoading` before nuking all the way back to `sp://world/idle`. Live recon identified **4 distinct UI Chrome Classes** (`ESC`-ignoring `悬赏缉录`, No-Home screens like `发报`/`城区探索`/`雀鸟邮件`/`地图抽屉`, heavy 3D transition splashes up to 6.5s like `城市地产` & `同谋`, and a broken `sp://combat/arena` anchor/exit chain).
5. **Missing daily/weekly player features**: Live exploration verified 4 high-value, zero-paywall loops not yet covered (`发报` Daily Newspaper for 20,000 free Silver/day, `同谋 -> 赠礼` for +20 Roam activity + affinity, `城区探索 + 阶段计划 + 成就` milestone claims, and opt-in `银河商港 / 内幕交换` Silver Coin exchange), plus `历练 -> 培养目标` farming, exposing `Coffeehouse` Peak Mode, and fixing the tray-minimized `SilverPalaceLauncherCN` launch timeout.

---

## 2. Goals, Non-Goals & Anti-Goals

### Goals
- **G1 (Full 3C Overhaul)**: Persistent runtime yaw/pitch + locomotion speed calibration (`UserDataDir/config/c3_calibration.json`) seeded from live measurements (`1.67 / 4.67 / 7.00 / 10.00 / 11.60 m/s`, `0.0445 deg/px`, dual minimap centers `(133.6, 102.8)` overworld vs `(126.6, 95.3)` arena), fixed-quantum mouse movement, 2D optical flow stuck detection (`vision.EstimateShift2D`), 4-signal distance/movement estimator, auto-mount (`V`) for >40m travel, and reliable `EngageCombatSkill` (lock-on + LMB "宣战" + aggro verification).
- **G2 (Simplified-First Character-Aware Combat Kernel)**: Non-blocking 25 Hz atomic-action Combat Kernel cooperating with `简化模式` (+ `SettingsGuard` Tab 7 enforcing all 4 built-in combat assists ON), reactive parry/dodge/Execution `[F]`, low-HP swap, behind-enemy engage, and optional data-driven character/archetype rotation profiles (`data/combat/profiles/{archetypes,characters}.json`) for `classic_rotation` mode.
- **G3 (Robust World Map Controller)**: Direct `M` World Map control (`ariadne/worldmap.go` + `worldmap_layout.json`) with `<District> 探索度` anchor, deterministic zoom reset, floor switcher (`地面`), optical-flow-verified `PanBy`, safe-zone pin recentering (redline-safe from `(1120, 40)`), overlapping pin disambiguation (`sp://menu/map_disambig`), right-drawer `快速移动` vs `前往/追踪`, and empty-spot dismissal recovery.
- **G4 (Comprehensive Ariadne State & Operation Topology / URI Router)**: Hierarchical URI graph with 4 explicit Chrome Classes (`class_a_full`, `class_b_esc_trap`, `class_c_no_home`, `class_d_back_arrow`), per-edge `splash_ttl_ms`, real `sp://combat/arena` anchors & 2-step pause exit, `URIUnknown` immediate unwind separated from `URIBlank` loading, 3-bucket batched `classifier.go` (6–10× faster), sibling-first routing (`cost_home_shortcut = 2.5`), persistent `Router` in `GotoAction`, active `edge_retry_limit`/`stuck_frame_limit` with edge-ban replanning, and refactoring `bounties`/`hilbert` to route through Ariadne.
- **G5 (4 New Verified Player Features + 2 Upgrades + Launcher Tray Fix)**:
  1. `PublishNewspaper` (`internal/domain/newspaper`, `发报`)
  2. `GiftAccomplices` (`internal/domain/gifting`, `同谋 -> 赠礼`)
  3. `ClaimMilestones` (`internal/domain/milestones`, `城区探索` + `阶段计划` + `成就`)
  4. `TradePortBuy` (`internal/domain/tradeport`, `银河商港 / 内幕交换`, opt-in Silver-only)
  5. `BuildTarget` category in `CombatStamina` (`历练 -> 培养目标`) + expose `Coffeehouse` `peak` mode + fix `ScarletGambit` missing `"resource": ["CN", "Global-EN"]`.
  6. Tray-minimized `SilverPalaceLauncherCN` restore in `internal/platform/client_windows.go`.

### Non-Goals
- No remote `git push`, no GitHub Release creation, no website deployment (local branch only).
- No `商城 / 礼包中心` automation (live recon confirmed zero free daily packs).
- No `侦探联盟` reward claim (live recon confirmed it is Friends + Profile Card only).
- No memory reading, DLL injection, or CGO (`CGO_ENABLED=0` mandatory).

### Anti-Goals (Unacceptable Failure Modes)
- **AG-Redline**: Any click inside `1280×720` top-right `280×65` recharge zone, or any spend of paid gems/tickets/real money (`商城`/`¥`/`购买` paid modals).
- **AG-LOC**: Breaching ANY `scripts/loc.py --budget` cap (`l0_foundation <= 3500`, `l1_primitives <= 3400`, `l2_ariadne <= 1600`, `l3_domains <= 12000`, total prod `<= 28500`, test ratio strictly `15.0%–20.0%`) or `AG-08` (`<= 700` LOC per `.go` file, zero magic literals in non-allowlisted packages).
- **AG-Arch**: Violating `AG-01..08` or `RG-01..04` (e.g., cross-domain imports in L3, goroutines in L1–L3, hardcoded `sp://...` strings in business logic, flat pipelines, >20 nodes or >350 LOC per pipeline JSON).
- **AG-Regression**: Breaking existing `dailies`, `combat`, `bounties`, `hilbert`, `coffeehouse`, `scarletgambit`, or `verify_repo.py --final`.

---

## 3. Global Technical Constraints

1. **5-Layer Strict DAG (`AG-01..08`)**: `L0 contract/config/platform <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli <- L5 cmd/* + tools/*`.
2. **Zero L3 Cross-Imports (`AG-02`)**: Every domain under `internal/domain/<name>` is strictly isolated.
3. **Zero Goroutines in L1–L3 (`AG-04`)** & **Zero CGO (`AG-05`)**.
4. **Single Source of Truth (`AG-06`) & No Magic Numbers (`AG-08`)**: All thresholds, coordinates, ROIs, timings, chrome classes, map pin layouts, and character combat profiles live in `config/registry.toml` (regenerated via `configgen`) or embedded/schema-validated JSON under `data/` and `assets/resource/base/`.
5. **File & Area LOC Caps (`AG-08` & `scripts/loc.py --budget`)**:
   - Every `.go` file (including `_test.go`) `<= 700` LOC. Never append to `internal/cli/root.go` (653) or `tests/integration/pipeline_test.go` (593); create `internal/cli/features.go` and `tests/integration/features_test.go`.
   - `l0_foundation <= 3,500` (budget delta `<= +200`)
   - `l1_primitives <= 3,400` (budget delta `<= +850`)
   - `l2_ariadne <= 1,600` (budget delta `<= +330` by slimming `router.go` 608 -> `<= 390` and driving chrome/map rules from JSON)
   - `l3_domains <= 12,000` (headroom `+4,996`)
   - Test LOC ratio strictly inside `15.0%–20.0%` (target `16.8%–17.8%`).
6. **Resource & Schema Gates (`RG-01..04`)**: Pipeline JSON `<= 350` LOC and `<= 20` nodes; every new `data/<domain>/*.json` has a Draft 2020-12 JSON Schema registered in `scripts/verify_repo.py` (`_check_schemas`); every new pipeline prefix registered in `scripts/resgate.py` (`ALLOWED_PIPE_PREFIXES`, `NODE_PREFIX_RULES`); `scripts/gen_architecture_map.py` updated (`LAYERS` + fix hardcoded `20` count -> dynamic `len(LAYERS)`).

---

## 4. Approaches Considered & Selected Architecture

### Approach A (Rejected): Heavy Go-Code Heuristics + Full Manual 4-Slot Rotation
- Putting full 4-character manual combat rotation + right-side party rail sensing + hardcoded map/chrome logic in Go.
- **Why rejected**: Live recon proved (a) squad UI is a bottom-left radial wheel + single bottom-center HP bar, (b) `简化模式` + 4 assists already auto-chains character combos cleanly, and (c) Go-heavy Ariadne/C3 code breaches `l1_primitives` (3,400) and `l2_ariadne` (1,600) LOC caps.

### Approach B (Selected): Data-Driven Hybrid — Lean Go Engines + Live-Calibrated JSON Contracts + Simplified-First Combat
- **L0 (`platform` + `config`)**:
  - Add `InputBus.MouseWheel(sess, delta)`, `InputBus.DragRef(sess, x1, y1, x2, y2, anchor, dur, settleMs, allowRedline)`, `InputBus.HoldChord(sess, primaryVK, modVK, hold)`.
  - Enforce fixed-quantum mouse steps (`60 px/step`) in `sendOSRelativeMouseMove` to eliminate camera velocity hysteresis drift.
  - Fix tray-minimized `SilverPalaceLauncherCN` restore in `internal/platform/client_windows.go` (~25 LOC): if process exists with zero visible windows, re-invoke `Launcher.exe` to surface the Qt window before scanning.
  - Add calibrated `[c3.calibration]`, `[c3.combat]`, `[ariadne.worldmap]`, and `[ariadne.routing]` sections to `config/registry.toml` and regenerate `internal/config/generated.go`.
- **L1 (`vision` + `c3`)**:
  - `internal/vision/flow.go`: Pure-Go `EstimateShift2D(prev, curr, roi, maxShiftPx) (dx, dy float64, conf float64)` downsampled phase/SAD block-shift estimator for 3C stuck detection and World Map pan verification.
  - `internal/vision/ncc.go` & `engine.go`: Add `MatchTemplateNCCMasked` + ROI-keyed OCR cache (preventing idle background animations from invalidating HUD OCR caches).
  - `internal/c3/calibration.go`: `MotionProfile` persisted to `<UserDataDir>/config/c3_calibration.json` storing calibrated `YawDegPerPx` (default `0.0445`), `PitchDegPerPx`, and per-mode speeds (`Walk: 1.67`, `Run: 4.67`, `Sprint: 7.00`, `MountTrot: 10.00`, `MountGallop: 11.60 m/s`), plus online EWMA updates from live `XXm` legs and HUD walk/mount state detection (`奔跑 Ctrl` vs `缓行 Ctrl`, `下马 V` vs `召唤马匹 V`).
  - `internal/c3/estimator.go`: 4-signal `MovementEstimator` fusing `XXm` OCR distance, speed-integrated dead reckoning, compass yaw delta, and `vision.EstimateShift2D` optical-flow progress (replacing 2D marker displacement for stuck detection — stops false vaults when walking straight!).
  - `internal/c3/servo.go` & `sensors.go`: Dual minimap centers from `c3_layout.json` (`overworld: [134, 103]`, `arena: [127, 95]`), recalibrated white-frustum compass threshold, FOV-normalized `StepScreenTracking2D` (yaw + clamped pitch `+1500/-2000`), and `AutoMount` (`V`) for >40m open-world travel (dismount `<= 12m`).
  - `internal/c3/engage.go`: `EngageCombatSkill` handling approach + middle-click/target lock-on + opening LMB strike ("宣战") + aggro verification (combat HUD / enemy HP / distance drop) for passive/back-facing enemies.
  - `internal/c3/combat.go` + `internal/c3/hud_sensor.go`: Non-blocking 25 Hz atomic-action `CombatKernel` supporting two modes:
    - `simplified_assist` (default): Cooperates with `简化模式` + 4 assists; priority loop (0) zero-OCR combat HUD gate (bottom-center HP bar `[515,665,250,13]` + mid-right assist strip), (1) reactive `QTEParry`/`QTEDodge` + arena-centered `(127,95)` radar defense + immediate counter LMB, (2) `[F]` Execution QTE, (3) `<30%` HP survival swap via bottom-left radial wheel awareness, (4) gap-close & behind-enemy `EngageCombatSkill`, (5) optional configurable buff swap (`~30s`), (6) atomic LMB tap (zero blocking bursts!).
    - `classic_rotation` (opt-in): Data-driven character/archetype rotations from `data/combat/profiles/{archetypes,characters}.json`.
- **L2 (`ariadne`)**:
  - `internal/ariadne/uri.go` & embedded `internal/ariadne/topology.json` (`//go:embed topology.json`): Expand topology with **4 Chrome Classes** (`class_a_full`, `class_b_esc_trap`, `class_c_no_home`, `class_d_back_arrow`), per-edge `splash_ttl_ms` (`estate: 7000`, `accomplices: 5000`, `character: 4000`, `city_events: 2800`, `esc_menu: 1800`), `has_home` / `esc_pops` node flags, fixed `sp://combat/arena` anchors (`击败` + `简化模式|化解|闪避`) & real 2-step pause exit (`ESC -> sp://combat/pause -> (115,655) -> sp://combat/exit_confirm -> (750,435) -> sp://world/idle`), `cost_home_shortcut = 2.5` (sibling 2D routes win over 3D overworld exit), and exact pinned URIs:
    - `URIUnknown = "sp://unknown"`
    - `URIMapWorld = "sp://map/world"`, `URIMapPinDrawer = "sp://map/pin_drawer"`, `URIMapDisambig = "sp://map/disambig"`
    - `URICombatPause = "sp://combat/pause"`, `URICombatExitConfirm = "sp://combat/exit_confirm"`, `URITrialsTierSelect = "sp://menu/trials_tier"`
    - `URIMenuNewspaper = "sp://menu/newspaper"`, `URIMenuAccomplices = "sp://menu/accomplices"`, `URIMenuAccompliceGift = "sp://menu/accomplice_gift"`
    - `URIMenuExploration = "sp://menu/exploration"`, `URIMenuStagePlan = "sp://menu/stage_plan"`, `URIMenuAchievements = "sp://menu/achievements"`, `URIMenuTradePort = "sp://menu/tradeport"`
  - `internal/ariadne/classifier.go`: Separate `URIUnknown` from `URIBlank` (dark loading screen). Exact `URIUnknown` smart-unwind order: (1) trap/redline OCR check -> (2) safe neutral dismiss `(640, 660)` once -> (3) top-right `Close ✦ / Back ↩ (1230, 42)` (`allowRedline=true`) only when top-right chrome is visually present -> (4) `ESC` capped at `esc_unwind_max_steps` (never blindly clicking inside unknown/paid center modals). 3-stage classifier (pixel pre-checks + 3 batched OCR buckets: top-bar, center-modal, HUD) cutting classification latency 6–10× and returning `ObserveResult{URI, Confidence, MatchedAnchor}`.
  - `internal/ariadne/router.go` (slimmed to `<= 390` LOC) & `action.go`: `GotoAction` owns its persistent `*Router` internally (zero changes needed in `host/runtime.go`), active `edge_retry_limit` and `stuck_frame_limit` enforcement with temporary edge banning + Dijkstra replanning, and respect for `splash_ttl_ms` so heavy 3D transitions are never falsely aborted.
  - `internal/ariadne/settings_guard.go`: Extend Tab 7 `战斗` by OCR-locating the 4 sub-toggle labels (`辅助化解`, `进攻辅助`, `自动释放处决`, `自动释放大招`, seeded by live ROIs) to ensure all 4 assists + `简化模式` are ON during combat snapshot & restored on exit.
  - `internal/ariadne/worldmap.go` + embedded `internal/ariadne/worldmap_layout.json` (`//go:embed worldmap_layout.json`): Open map (`M`), verify `<District> 探索度` anchor, deterministic zoom reset (`MouseWheel(-480)` + target ticks), floor switcher (`地面`), optical-flow-verified `PanBy` + edge stall detection, redline-safe pin recentering, overlapping-pin `sp://map/disambig` list selection, right-drawer `快速移动` vs `前往/追踪` handling, and empty-spot dismissal on wrong pin clicks. Optional visual templates degrade gracefully if absent (`RG-04`).
- **L3 Domains & L4 Surface**:
  - **Combat (`internal/domain/combat`)**: Wire new `CombatKernel`, `SettingsGuard` Tab 7 assists, `BuildTarget` (`培养目标`) category + split `trials_select.json` (currently 19/20 nodes), and fix `AnchorCenter` ROI bug across `combat/arena.go`, `bounties/runner.go`, `hilbert/runner.go` + route `bounties`/`hilbert` through `ariadne.Router`.
  - **New Domain 1 — `internal/domain/newspaper` (`PublishNewspaper` / `发报`)**: Navigate via Ariadne (`sp://menu/newspaper`), **drag-and-drop** (`DragRef`) top `待选讯息` `(1090, 145)` into the 4 `+` slots `(580,222)`, `(459,501)`, `(709,413)`, `(709,597)` (cards shift upward automatically; clicking does not place), verify publish CTA `[945,642,315,50]` transitions from `"未完成版面选稿"` to active and click `(1080, 668)`, claim 20,000+ free Silver Coins, handle `离开印版` confirm modal `(524,428)/(754,428)` on abort, exit cleanly via Class C `Close ✦ (1230,42)`. `DefaultCheck: true`; in `DailyRoutine` & `QuickCollect`.
  - **New Domain 2 — `internal/domain/gifting` (`GiftAccomplices` / `同谋 -> 赠礼`)**: Navigate via Ariadne (`sp://menu/accomplices` with 6s splash settle) -> click `赠礼 (544, 195)` -> confirm `"是否返回事务所，向<角色>赠送礼物？"` `(754, 428)` -> wait Detective Agency teleport facing character -> `MouseWheel(-120)` to switch default `[F] 互动` to `[F] 对话` -> press `F` -> click `[F] 赠送礼物 (1015, 375)` -> enter Class A `sp://menu/accomplice_gift` drawer. Check daily quota `[1115,470,160,90]`, iterate owned gift cards (`y=594, x=72+63k`), **skip red-badged disliked gifts** (`R>150, G<70, B<70`), enforce `Gifting_Tier` + zero-buy guard, click `赠送 (1170, 665)` up to `Gifting_Count` (default `1`), exit cleanly. `DefaultCheck: false` globally (`SpendsResources: true`), ON in `DailyRoutine` at `count=1, tier=common_only`.
  - **New Domain 3 — `internal/domain/milestones` (`ClaimMilestones` / `城区探索 + 阶段计划 + 成就`)**: Multi-scope claim-only sweeper (`district_exploration`, `stage_plan`, `achievements`): (a) `城区探索` (Class C): scan 4 gift boxes (`y=618, x=138/236/336/436`) across districts (`< (48,558)` / `> (270,558)`) using deterministic glow gate `mean_v >= 145` (live glowing `197.5` vs `76–86`); (b) `成就` (Class A): enter pillar and cycle all 5 pillars via `E`, clicking claim CTAs in `[1110,140,145,540]`; (c) `阶段计划` (`ESC -> 阶段计划 (519,384)`, Class A, 2s load; also bump `estate` `splash_ttl_ms` to `9000ms`): click claim buttons only. `DefaultCheck: true`; in `DailyRoutine` & `QuickCollect`.
  - **New Domain 4 — `internal/domain/tradeport` (`TradePortBuy` / `银河商港 / 内幕交换`)**: Opt-in Silver-Coin-only buyer (`DefaultCheck: false`, `SpendsResources: true`, OFF in presets). Reads Silver Coin balance `[1045,22,100,36]`, enforces `TradePort_MinSilverReserve` (default `100000`), scans 4 tabs (`y=98`) & 9×3 grid (`x=95+135k, y=218/418/618`), buys only whitelisted Silver items via `道具详情` modal (`取消 (524,508)`, `确认 (754,508)`, `+/- (580/860,428)`, `MAX (915,428)`, `限购 [535,455,225,28]`), hard-aborts on any `商城`/`¥`/gem icon or top-right redline, CLI requires `--allow-silver`.
  - **Surface Upgrades**: Expose `Coffeehouse` `peak` mode in `catalog`/`interface.json`; fix `ScarletGambit` missing `"resource": ["CN", "Global-EN"]`; add `internal/cli/features.go` for new domain CLI commands; update `internal/host/runtime.go`, `assets/locales/interface/{zh_cn,en_us}.json`, `schemas/`, `scripts/{resgate,verify_repo,gen_architecture_map}.py`, `ARCHITECTURE_MAP.md`.

---

## 5. Shared Interfaces, Contracts & File Ownership Matrix

### Pinned Cross-Layer Go Signatures (Verified Against Existing Codebase)
- `platform.InputBus`:
  - `MouseWheel(sess *Session, delta int) error`
  - `DragRef(sess *Session, x1, y1, x2, y2 int, anchor contract.AnchorMode, dur time.Duration, settleMs int, allowRedline bool) error`
  - `HoldChord(sess *Session, primaryVK, modVK int, hold time.Duration) error`
- `vision`:
  - `EstimateShift2D(prev, curr *image.RGBA, roi contract.Rect, maxShiftPx int) (dx, dy, conf float64)`
  - `MatchTemplateNCCMasked(img *image.RGBA, tmpl *GrayTemplate, mask []bool, roi contract.Rect, threshold float64, stride int, exclude []contract.Rect) MatchResult`
- `c3`:
  - `(*MotionCalibrator).EnsureYawCalibrated(sess *platform.Session) (float64, error)`
  - `(*MotionCalibrator).RecordLeg(mode MoveMode, meters float64, dur time.Duration)`
  - `(*MotionCalibrator).SpeedFor(mode MoveMode) float64`
  - `(*EngageCombatSkill).Engage(sess *platform.Session, opts EngageOptions) EngageResult`
  - `CombatKernelConfig{Mode string, SquadProfile string, ArenaMinimap bool, AllowBuffSwap bool, ...}`
- `ariadne`:
  - `(*Router).Goto(eng *vision.Engine, bus *platform.InputBus, target StateURI) error` (unchanged signature; `GotoAction` owns a persistent `*Router`)
  - `(*Router).ObserveScored(eng *vision.Engine, img *image.RGBA, expected []StateURI) (ObserveResult, error)`
  - `NewWorldMap(eng *vision.Engine, bus *platform.InputBus, cfg config.NavigationConfig) *WorldMap`
  - `(*WorldMap).TeleportTo(sess *platform.Session, target MapTarget) error`

### Pinned Pipeline, CustomAction, Schema & Catalog Contracts
| Feature / Task | Domain Pkg | Pipeline File & Entry | `resgate.py` Prefix | CustomAction | Data & Schema | Options (`interface.json`) & Safe Default |
| --- | --- | --- | --- | --- | --- | --- |
| `PublishNewspaper` | `domain/newspaper` | `domains/newspaper/newspaper_flow.json` (`SP_PublishNewspaper`) | `SP_Newspaper_` | `SP_NewspaperPublish` | `data/newspaper/layout.json` / `schemas/newspaper.schema.json` | `Newspaper_Strategy` (`auto_synergy`\|`quick_fill`); `DefaultCheck: true` (`DailyRoutine`, `QuickCollect`) |
| `GiftAccomplices` | `domain/gifting` | `domains/gifting/gifting_flow.json` (`SP_GiftAccomplices`) | `SP_Gifting_` | `SP_GiftingRun` | `data/gifting/layout.json` / `schemas/gifting.schema.json` | `Gifting_Count` (`1`\|`2`\|`3`), `Gifting_Tier` (`common_only`\|`up_to_rare`), `Gifting_Target` (`auto_first`); `DefaultCheck: false` (`SpendsResources: true`); ON in `DailyRoutine` (`1`, `common_only`) |
| `ClaimMilestones` | `domain/milestones` | `domains/milestones/milestones_flow.json` (`SP_ClaimMilestones`) | `SP_Milestones_` | `SP_MilestonesSweep` | `data/milestones/layout.json` / `schemas/milestones.schema.json` | `Milestones_Scopes` checkbox (`district_exploration`, `stage_plan`, `achievements`); `DefaultCheck: true` (`DailyRoutine`, `QuickCollect`); `Estate_Actions.stage_plan` left untouched for backward tests |
| `TradePortBuy` | `domain/tradeport` | `domains/tradeport/tradeport_flow.json` (`SP_TradePortBuy`) | `SP_TradePort_` | `SP_TradePortBuy` | `data/tradeport/layout.json` / `schemas/tradeport.schema.json` | `TradePort_Items` checkbox, `TradePort_MinSilverReserve` (`50000`\|`100000`\|`200000`); `DefaultCheck: false` (`SpendsResources: true`); OFF in presets |
| `CombatStamina` upgrades | `domain/combat` | Split `domains/combat/trials_build_target.json` (`SP_Stamina_BuildTarget_Entry`) | `SP_Stamina_` (existing) | existing `SP_CombatRun` | `data/combat/profiles/{archetypes,characters}.json` / `schemas/combat_profiles.schema.json` | Add `build_target` case to `Stamina_Category`; add `Stamina_CombatMode` (`simplified_assist`\|`classic_rotation`) |
| `Coffeehouse` & `ScarletGambit` | existing | existing | existing | existing | existing | Add `Coffee_Mode` (`daily`\|`peak`); add `"resource": ["CN", "Global-EN"]` to `ScarletGambit` |

### Disjoint Phase 3 Ownership
- **Agent 2 (Systems)**: `internal/platform/*` (incl. `client_windows.go` tray fix), `config/registry.toml` (adding `[c3.calibration]` + extending `[navigation]`), `tools/configgen/main.go`, `internal/config/generated.go`, `internal/vision/*`, `internal/c3/*`, `internal/ariadne/*` (incl. embedded `topology.json` & `worldmap_layout.json`), `data/combat/*`, `schemas/combat_profiles.schema.json`, `internal/domain/{combat,bounties,hilbert}/*`, `assets/resource/base/pipeline/domains/combat/*` (incl. `trials_build_target.json`), plus `*_test.go` for all touched packages.
- **Agent 3 (Features & Platform)**: `internal/domain/{newspaper,gifting,milestones,tradeport}/*`, `internal/domain/dailies/tasks.go`, `data/{newspaper,gifting,milestones,tradeport}/*`, `schemas/{newspaper,gifting,milestones,tradeport}.schema.json`, `assets/resource/base/pipeline/domains/{newspaper,gifting,milestones,tradeport}/*`, `internal/catalog/*` (incl. `SpendsResources` guard + `Coffee_Mode` + `Stamina_Category.build_target` + `Stamina_CombatMode`), `assets/interface.json`, `assets/locales/interface/{zh_cn,en_us}.json`, `internal/cli/root.go` (dispatch hook `<= +15` LOC) + `internal/cli/features.go` + `internal/cli/cli_test.go`, `internal/host/runtime.go`, `scripts/{resgate,verify_repo,gen_architecture_map}.py`, `ARCHITECTURE_MAP.md`, `tests/integration/features_test.go`.
- **Agent 1 (Live Templates & QA)**: Live sub-flow screenshot/template capture (`assets/resource/base/image/...` as needed), live empirical verification of every subsystem in 《白银之城》, bug reproduction & regression checks.

---

## 6. Verification Strategy

1. **Unit & Contract TDD**: Every new package & algorithm ships with unit tests (red -> green) maintaining total test LOC ratio cleanly inside `16.8%–17.8%` (within `15.0%–20.0%` hard gate).
2. **Full Repository Gate**: `MAAFW_BINARY_PATH=C:\Users\Arsvine\.t3\projects\MaaSilverPalace\dist\gui\maafw uv run python scripts/verify_repo.py --final` passes 100% green (`contracts`, `archgate`, `resgate`, `schemas`, `pipelines`, `lint`, `build`, `tests`, `loc`).
3. **Live In-Game E2E QA (Agent 1)**:
   - 3C yaw/pitch calibration, overworld compass read, optical-flow stuck recovery, speed calibration persistence, behind-enemy engage.
   - Simplified-mode combat run with new non-blocking CombatKernel + SettingsGuard Tab 7.
   - World Map (`M`) zoom, pan, overlapping-pin disambiguation, click-to-teleport, wrong-pin recovery.
   - Ariadne recovery from deep mid-task screens (`悬赏缉录`, `发报`, `城区探索`, `同谋`, `战斗暂停中`) without bouncing blindly to overworld.
   - Live runs of `PublishNewspaper`, `GiftAccomplices`, `ClaimMilestones`, and `TradePortBuy` (dry/verified guard + safe claim), plus `SilverPalaceLauncherCN` tray-restore check.
