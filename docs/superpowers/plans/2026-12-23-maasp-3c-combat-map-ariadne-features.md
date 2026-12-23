# MaaSilverPalace 3C, Combat Kernel, World Map, Ariadne & Player Features Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Overhaul MaaSilverPalace's open-world 3C (speed/yaw calibration, optical-flow stuck gate, mount/walk control, behind-enemy engage), Simplified-first character-aware Combat Kernel, World Map (`M`) manipulation & teleportation, comprehensive 4-Chrome-Class Ariadne URI Router, and ship 4 live-verified player features (`PublishNewspaper`, `GiftAccomplices`, `ClaimMilestones`, `TradePortBuy`) + `BuildTarget` trials + `Coffeehouse` Peak Mode + Launcher tray restore, all kept locally on `feat/2026-12-23-3c-combat-map-ariadne-features`.

**Architecture:** Data-driven 5-layer Go DAG (`L0 platform/config <- L1 vision/c3 <- L2 ariadne <- L3 domain/* <- L4 catalog/host/cli <- L5 cmd/tools`). Heavy state metadata (4 Chrome Classes, per-edge splash TTLs, map layouts, combat profiles, feature ROIs) lives in embedded or schema-validated JSON so Go layers stay lean and strictly under every `scripts/loc.py --budget` area cap while eliminating hardcoded magic literals (`AG-08`).

**Tech Stack:** Go (`CGO_ENABLED=0`), MaaFramework 6.0 (`maa-framework-go/v4`), Pure-Go Vision (NCC/HSV/Optical Flow/OCR), Draft 2020-12 JSON Schema, Python `uv` repo verification gates (`archgate`, `resgate`, `verify_repo.py`).

**Spec:** [2026-12-23-maasp-3c-combat-map-ariadne-features-design.md](../specs/2026-12-23-maasp-3c-combat-map-ariadne-features-design.md)
**Live Reference Coords:** `scratch/mission/phase1-live-game-recon.md` and `scratch/mission/phase2-live-subflows.md`

## Global Constraints

- **Local-Only Branch**: Commit only on `feat/2026-12-23-3c-combat-map-ariadne-features`. NEVER run `git push` or create GitHub Releases.
- **Zero CGO (`AG-05`)** & **Zero Goroutines in L1–L3 (`AG-04`)** & **Zero L3 Cross-Imports (`AG-02`)** & **Strict 5-Layer DAG (`AG-01`)**.
- **Single Source of Truth (`AG-06`) & No Magic Numbers (`AG-08`)**: No hardcoded `sp://` URIs in business code; no unallowlisted numeric literals outside `{-1,0,1,2,100}` in Go files; every `.go` file (including `*_test.go`) `<= 700` LOC.
- **Exact Area LOC Budgets (`scripts/loc.py --budget`)**: `l0_foundation <= 3,500`, `l1_primitives <= 3,400`, `l2_ariadne <= 1,600`, `l3_domains <= 12,000`, `l4_surface <= 2,800`, `l5_cmd_tools <= 2,500`, total prod `<= 28,500`, and test LOC ratio strictly **`15.0%–20.0%`** (target `16.8%–17.8%`).
- **Resource & Schema Gates (`RG-01..04`)**: Every pipeline JSON `<= 350` LOC and `<= 20` nodes; every `data/<domain>/*.json` has a Draft 2020-12 schema registered in `scripts/verify_repo.py`; no pipeline JSON references uncommitted image templates.
- **Safety Redlines**: Never click inside `1280×720` top-right `280×65` recharge zone unless explicitly `allowRedline=true` for verified non-paid chrome (`Close ✦ (1230,42)` / `Home (1179,42)`); never spend paid gems/tickets or touch `商城`/`¥` modals.

## Review Focus

1. **Bright 3D Transition Splash vs `URIUnknown` False Abort**: Entering `城市地产` (6.5–8s), `同谋` (5.5s), `角色` (3.5s) displays bright luma > 40 frames with zero HUD text — `Router.Goto` must honor per-edge `splash_ttl_ms` before triggering `URIUnknown` unwind (pinned in Task 4 tests).
2. **ESC-Ignoring & No-Home Screen Trap**: `悬赏缉录` ignores `ESC`, and Class C screens (`发报`, `城区探索`, `地图抽屉`, `战斗暂停中`) have NO `Home (1179,42)` button — `Router` must never emit forbidden `esc_pop` or missing `home_shortcut` actions (pinned in Task 4 tests).
3. **Walking Straight Toward Centered Marker vs True Wall Stall**: 2D marker shift stays `< 22px` when walking cleanly straight toward a centered target — `MovementEstimator` / `UnstuckSkill` must gate stuck detection on optical flow `EstimateShift2D` + distance delta so clean forward runs never trigger false vaults (pinned in Task 2 tests).
4. **Disliked Gift Red-Badge & Zero-Buy Guard in `GiftAccomplices`**: Owned gift cards with red prohibited badge (`R>150, G<70, B<70`) must be skipped; empty inventory or buy-more prompt must abort cleanly without purchasing (pinned in Task 5 tests).
5. **Silver Reserve & Paid-Currency Redline in `TradePortBuy`**: Clicking `银河商港` items must abort if Silver Coin balance minus item cost `< MinSilverReserve` or if any `商城`/`¥`/gem prompt appears (pinned in Task 6 tests).

---

### Task 1: L0 Platform Input/Tray Fix, Registry/Configgen, Vision Optical Flow & Shared Ariadne URIs

**Owner:** Agent 2 (Prerequisite foundation — unlocks parallel Tasks 2–4 & Tasks 5–6)
**Files:**
- Modify: `internal/platform/inputbus.go`, `internal/platform/win32_windows.go`, `internal/platform/win32_other.go`, `internal/platform/client_windows.go`, `internal/platform/platform_test.go`
- Modify: `config/registry.toml`, `tools/configgen/main.go`, `internal/config/generated.go`
- Create: `internal/vision/flow.go`, `internal/vision/flow_test.go`
- Modify: `internal/vision/ncc.go`, `internal/vision/engine.go`, `internal/vision/vision_test.go`
- Modify: `internal/ariadne/uri.go` (add the 14 pinned `StateURI` constants early so Agent 3 can compile against them immediately!)

**Interfaces:**
- Produces:
  - `(*platform.InputBus).MouseWheel(sess *platform.Session, delta int) error`
  - `(*platform.InputBus).DragRef(sess *platform.Session, x1, y1, x2, y2 int, anchor contract.AnchorMode, dur time.Duration, settleMs int, allowRedline bool) error`
  - `(*platform.InputBus).HoldChord(sess *platform.Session, primaryVK, modVK int, hold time.Duration) error`
  - `vision.EstimateShift2D(prev, curr *image.RGBA, roi contract.Rect, maxShiftPx int) (dx, dy, conf float64)`
  - `vision.MatchTemplateNCCMasked(img *image.RGBA, tmpl *GrayTemplate, mask []bool, roi contract.Rect, threshold float64, stride int, exclude []contract.Rect) MatchResult`
  - `config.C3CalibrationConfig` (via `[c3.calibration]` in `config/registry.toml`) & extended `config.NavigationConfig` fields (`CostHomeShortcut`, `SplashDefaultTTLMs`, `EscUnwindMaxSteps`, `MapZoomResetTicks`, `MapPanStepPx`, `MapPanMinFlowConf`)
  - All 14 new `ariadne.StateURI` constants (`URIUnknown`, `URIMapWorld`, `URIMapPinDrawer`, `URIMapDisambig`, `URICombatPause`, `URICombatExitConfirm`, `URITrialsTierSelect`, `URIMenuNewspaper`, `URIMenuAccomplices`, `URIMenuAccompliceGift`, `URIMenuExploration`, `URIMenuStagePlan`, `URIMenuAchievements`, `URIMenuTradePort`).

- [ ] **Step 1: Write failing tests for `EstimateShift2D`, `MatchTemplateNCCMasked`, ROI-keyed OCR cache, and `InputBus` redline-checked `DragRef`**
  - `internal/vision/flow_test.go`: `TestEstimateShift2D_KnownTranslation` (synthetic textured `*image.RGBA` shifted by `(+14, -8)` returns `|dx-14|<=1.5, |dy+8|<=1.5, conf>=0.6`), `TestEstimateShift2D_StaticFrame` (`|dx|<=1, |dy|<=1`).
  - `internal/vision/vision_test.go`: `TestMatchTemplateNCCMasked_IgnoresMaskedCorners`, `TestOCRCache_KeyedByROI` (mutating pixels outside ROI preserves cache hit!).
  - `internal/platform/platform_test.go`: `TestDragRef_BlocksTopRightRedline` (`(1120, 40)` with `allowRedline=false` returns `ErrSafetyRedline`).
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test ./internal/vision/... ./internal/platform/...`
- [ ] **Step 3: Implement L0 platform additions + tray restore + `registry.toml`/`configgen` + L1 `vision` + `ariadne/uri.go` constants**
  - `win32_windows.go`: Enforce constant mouse quantum (`60 px/step`) in `sendOSRelativeMouseMove`; implement `SendMouseWheel` (`MOUSEEVENTF_WHEEL`) and stub in `win32_other.go`. Stay `<= 665` LOC.
  - `inputbus.go`: Implement `MouseWheel`, `DragRef` (checking redline on both start & end points unless `allowRedline`), and `HoldChord` (e.g., `VKW` + `VKShift`).
  - `client_windows.go`: When `SilverPalaceLauncherCN.exe` exists with zero visible top-level windows (`tray-minimized`), re-exec `Launcher.exe` before waiting for the Qt window (~25 LOC).
  - `config/registry.toml` + `tools/configgen/main.go`: Add `[c3.calibration]` (`default_yaw_deg_per_px = 0.0445`, `walk_mps = 1.67`, `run_mps = 4.67`, `sprint_mps = 7.0`, `mount_trot_mps = 10.0`, `mount_gallop_mps = 11.6`, `mount_threshold_m = 40.0`, `dismount_threshold_m = 12.0`, `ewma_alpha = 0.25`, `pitch_clamp_down_px = 1500`, `pitch_clamp_up_px = -2000`, `mouse_step_quantum_px = 60`) and extend `[navigation]` (`cost_home_shortcut = 2.5`, `splash_default_ttl_ms = 2000`, `esc_unwind_max_steps = 4`, `map_zoom_reset_ticks = 6`, `map_pan_step_px = 260`, `map_pan_min_flow_conf = 0.35`). Run `go run ./tools/configgen`.
  - `internal/vision/{flow.go,ncc.go,engine.go}`: Implement `EstimateShift2D`, `MatchTemplateNCCMasked`, and ROI-fingerprint OCR caching.
  - `internal/ariadne/uri.go`: Add the 14 pinned `StateURI` constants.
- [ ] **Step 4: Run tests & `archgate` to verify GREEN**
  - Run: `go test ./internal/platform/... ./internal/config/... ./internal/vision/... ./internal/ariadne/... && go run ./tools/archgate`
- [ ] **Step 5: Commit locally**
  - `git commit -m "feat(platform,vision,config): add 3C/map input primitives, optical flow, calibration config, tray restore, and Ariadne URIs"`

---

### Task 2: Full 3C Overhaul — Calibration, 4-Signal Movement Estimator, Dual-Minimap Servo & Behind-Enemy Engage

**Owner:** Agent 2
**Files:**
- Create: `internal/c3/calibration.go`, `internal/c3/estimator.go`, `internal/c3/engage.go`, `internal/c3/calibration_test.go`
- Modify: `internal/c3/c3_layout.json`, `internal/c3/sensors.go`, `internal/c3/servo.go`, `internal/c3/actuators.go`, `internal/c3/skills.go`, `internal/c3/c3_test.go`

**Interfaces:**
- Consumes: Task 1 (`InputBus.HoldChord`, `vision.EstimateShift2D`, `config.C3CalibrationConfig`)
- Produces:
  - `c3.NewMotionCalibrator(userDataDir string, cfg config.C3CalibrationConfig) *MotionCalibrator`
  - `(*MotionCalibrator).EnsureYawCalibrated(eng *vision.Engine, bus *platform.InputBus, servo *CameraServo) (float64, error)`
  - `(*MotionCalibrator).RecordLeg(mode MoveMode, meters float64, dur time.Duration)` / `SpeedFor(mode MoveMode) float64` / `Save() error`
  - `(*MovementEstimator).Observe(prev, curr *image.RGBA, distMeters float64, hasDist bool, yawDeg float64, mode MoveMode, dt time.Duration) MotionEstimate`
  - `(*EngageCombatSkill).Engage(eng *vision.Engine, bus *platform.InputBus, opts EngageOptions) EngageResult`

- [ ] **Step 1: Write failing tests in `internal/c3/calibration_test.go` & `internal/c3/c3_test.go`**
  - `TestMotionCalibrator_PersistenceAndEWMA` (temp `UserDataDir`, verifies defaults `0.0445` / `1.67..11.6 m/s`, EWMA leg update, JSON round-trip).
  - `TestMovementEstimator_StraightRunNotStuck` (**Review Focus #3**: optical flow > threshold + decreasing distance -> `Stuck=false` even when 2D marker stays centered; zero flow + flat distance -> `Stuck=true`).
  - `TestCompassSensor_DualMinimapCenter` (verifies `overworld` `(134,103)` vs `arena` `(127,95)` lookup from `c3_layout.json`).
  - `TestCameraServo_FOVNormalizedAndPitchClamp` (verifies `degPerPx=0.0445` scaling and asymmetric pitch clamp `+1500/-2000`).
  - `TestEngageCombatSkill_BehindEnemyOpeningStrike` (verifies lock-on + LMB strike + aggro verification transition).
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test ./internal/c3/...`
- [ ] **Step 3: Implement 3C overhaul**
  - `c3_layout.json`: Add dual minimap centers (`overworld: [134, 103]`, `arena: [127, 95]`), recalibrated white-cone frustum threshold, bottom-right walk/mount HUD ROIs (`奔跑`/`缓行`, `下马`/`召唤马匹`), and bottom-center HP / mid-right assist strip ROIs.
  - `calibration.go`: Persisted `<UserDataDir>/config/c3_calibration.json`, online EWMA velocity & yaw calibration, HUD walk-toggle (`Ctrl`) and mount (`V`) state detection.
  - `estimator.go`: 4-signal fusion (OCR `XXm`, speed dead-reckoning, compass yaw delta, `vision.EstimateShift2D` flow) driving optical-flow stuck gate.
  - `servo.go` & `sensors.go` & `actuators.go`: Dual-center `CompassSensor`, FOV-normalized `StepScreenTracking2D` (yaw + clamped pitch), `ToggleMount(V)`, `ToggleWalk(Ctrl)`, `SprintForward(HoldChord)`.
  - `engage.go` & `skills.go`: Slim `skills.go` (`<= 360` LOC); upgrade `WorldMarkerHomingSkill` to use `MotionCalibrator` + `MovementEstimator` + auto-mount (`>40m`, dismount `<=12m`); implement `EngageCombatSkill` (approach + target lock-on + LMB "宣战" + aggro check).
- [ ] **Step 4: Run tests & `archgate` to verify GREEN**
  - Run: `go test -v ./internal/c3/... && go run ./tools/archgate`
- [ ] **Step 5: Commit locally**
  - `git commit -m "feat(c3): add speed/yaw calibration, optical-flow stuck estimator, dual minimap servo, mount traversal, and engage skill"`

---

### Task 3: Simplified-First Combat Kernel, Character Profiles, SettingsGuard Tab 7 & BuildTarget Trials

**Owner:** Agent 2
**Files:**
- Create: `internal/c3/combat.go`, `internal/c3/hud_sensor.go`, `internal/c3/combat_test.go`
- Create: `data/combat/profiles/archetypes.json`, `data/combat/profiles/characters.json`, `schemas/combat_profiles.schema.json`
- Create: `internal/domain/combat/profiles.go`, `assets/resource/base/pipeline/domains/combat/trials_build_target.json`
- Modify: `internal/ariadne/settings_guard.go`, `internal/ariadne/settings_layout.json`
- Modify: `internal/domain/combat/{arena.go,catalog.go,combat_test.go}`, `assets/resource/base/pipeline/domains/combat/trials_select.json`

**Interfaces:**
- Consumes: Task 1, Task 2 (`EngageCombatSkill`, dual-center `RadarSensor`/`CompassSensor`)
- Produces:
  - `c3.CombatHUDSensor` (`ReadHPPercent`, `InCombatHUD`, `UltReady`, `ExecutionQTEVisible`, `ActiveSlot` using live bottom-center HP `[524,668,232,6]` + bottom-left radial wheel `(135,522)` + Ult `Q` `(1127,637)`)
  - `c3.NewCombatKernel(eng, bus, cfg CombatKernelConfig)` (non-blocking 25 Hz atomic-action loop: `simplified_assist` default + `classic_rotation` opt-in)
  - `combat.LoadProfiles(dataDir string) (*ProfileRegistry, error)`
  - `SP_Stamina_BuildTarget_Entry` pipeline node (`domains/combat/trials_build_target.json`, keeping `trials_select.json` `<= 19` nodes & `<= 350` LOC)

- [ ] **Step 1: Write failing tests**
  - `internal/c3/combat_test.go`: `TestCombatHUDSensor_HPBarAndUltGlow`, `TestCombatKernel_SimplifiedAssistNonBlockingPriority` (verifies Parry/Dodge/Execute `[F]` preempts LMB with zero multi-second burst blocking; verifies low-HP `<30%` survival swap; verifies `simplified_assist` does not spam `E`/`Q`).
  - `internal/domain/combat/combat_test.go`: `TestLoadProfiles_ValidatesArchetypesAndCharacters`, `TestBuildTargetPlanSelection`.
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test ./internal/c3/... ./internal/domain/combat/...`
- [ ] **Step 3: Implement Combat Kernel, Profiles, SettingsGuard Tab 7 & BuildTarget**
  - `internal/c3/{hud_sensor.go,combat.go}`: Move CombatKernel out of `skills.go` into `combat.go` (`<= 260` LOC) + `hud_sensor.go` (`<= 160` LOC). Enforce arena minimap center `(127,95)` in combat; integrate `EngageCombatSkill` when passive/behind enemies; zero blocking `CombatBurst`.
  - `data/combat/profiles/{archetypes,characters}.json` + `schemas/combat_profiles.schema.json`: Encode researched Silver Palace character profiles (`ashley` / 厄什栗 Fire Skill Carry, `gratia` / 库拉蒂, `cynthia_ii` / 馨西亚二世, `tinsley` / 汀思黎, plus archetypes `carry`, `breaker`, `support`, `sustain`).
  - `internal/ariadne/settings_guard.go`: Extend Tab 7 `战斗` to OCR-locate and enable `简化模式` + all 4 built-in combat assists (`辅助化解`, `进攻辅助`, `自动释放处决`, `自动释放大招`) and restore on exit.
  - `internal/domain/combat/{profiles.go,arena.go,catalog.go}` + `trials_build_target.json`: Wire `CombatMode` (`simplified_assist`|`classic_rotation`), `build_target` (`培养目标` tab `(245,224)` -> `前往 (1015,296)/(1015,406)`), and fix `AnchorCenter` ROI bug on left/right HUD checks in `arena.go`.
- [ ] **Step 4: Run tests & `archgate` to verify GREEN**
  - Run: `go test -v ./internal/c3/... ./internal/domain/combat/... ./internal/ariadne/... && go run ./tools/archgate`
- [ ] **Step 5: Commit locally**
  - `git commit -m "feat(combat,c3): non-blocking simplified-first combat kernel, character profiles, Tab 7 assists, and build-target trials"`

---

### Task 4: Ariadne 4-Chrome-Class Topology Overhaul, Fast Classifier, World Map Controller & Bounties/Hilbert Router Wiring

**Owner:** Agent 2
**Files:**
- Create: `internal/ariadne/classifier.go`, `internal/ariadne/worldmap.go`, `internal/ariadne/worldmap_layout.json`, `internal/ariadne/worldmap_test.go`
- Modify: `internal/ariadne/{topology.json,topology.go,router.go,action.go,ariadne_test.go}`
- Modify: `internal/domain/bounties/runner.go`, `internal/domain/hilbert/runner.go` (route entry/exit via `ariadne.Router` + fix `AnchorCenter` ROI bug)

**Interfaces:**
- Consumes: Task 1 (`InputBus.MouseWheel/DragRef`, `vision.EstimateShift2D`, `ariadne.StateURI` constants, `config.NavigationConfig`)
- Produces:
  - `(*Router).ObserveScored(eng *vision.Engine, img *image.RGBA, expected []StateURI) (ObserveResult, error)`
  - `(*Router).Goto(eng *vision.Engine, bus *platform.InputBus, target StateURI) error` (persistent inside `GotoAction`)
  - `NewWorldMap(eng *vision.Engine, bus *platform.InputBus, cfg config.NavigationConfig) *WorldMap`
  - `(*WorldMap).TeleportTo(sess *platform.Session, target MapTarget) error`

- [ ] **Step 1: Write failing tests in `internal/ariadne/ariadne_test.go` & `internal/ariadne/worldmap_test.go`**
  - `TestClassifier_DistinguishesUnknownFromBlank` (bright unknown screen -> `URIUnknown` immediate unwind; dark frame -> `URIBlank`).
  - `TestRouter_RespectsSplashTTLBeforeUnwind` (**Review Focus #1**: `sp://menu/estate` 9s splash / `accomplices` 6s splash does not abort on `URIUnknown` within `splash_ttl_ms`).
  - `TestRouter_ChromeClassesForbidEscOnBountiesAndHomeOnClassC` (**Review Focus #2**: `sp://menu/bounties` exits via `Close ✦ (1230,42)` / `Home`, never `ESC`; Class C `sp://menu/newspaper` / `sp://menu/exploration` never clicks `Home (1179,42)`).
  - `TestRouter_CombatArenaTwoStepPauseExit` (`sp://combat/arena -> ESC -> sp://combat/pause -> (115,655) -> sp://combat/exit_confirm -> (750,435) -> sp://world/idle`).
  - `TestRouter_SiblingRouteBeatsHomeShortcut` (`cost_home_shortcut = 2.5` prefers `esc_pop -> parent -> sibling` cost `2.0`).
  - `TestRouter_EdgeBanAndRetryLimit` (active `edge_retry_limit` + `stuck_frame_limit` triggers edge ban & Dijkstra replan).
  - `TestWorldMap_DisambigListAndWrongPinRecovery` (handles `sp://map/disambig` list, `快速移动` vs `前往/追踪`, empty-spot dismiss, and optical-flow pan boundary).
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test ./internal/ariadne/...`
- [ ] **Step 3: Implement Ariadne overhaul & World Map controller (strictly keeping `l2_ariadne <= 1,550 / 1,600` LOC & every file `<= 390` LOC!)**
  - `topology.json` & `topology.go`: Encode all 4 Chrome Classes (`has_home`, `esc_pops`, `close_btn`), per-edge `splash_ttl_ms` (`estate: 9000`, `accomplices: 6000`, `character: 4000`, `city_events: 2800`, `esc_menu: 1800`), real `sp://combat/arena` anchors (`击败` + `简化模式|化解|闪避`) & 2-step pause exit, and all 14 new URIs + sibling/parent edges.
  - `classifier.go` (`<= 180` LOC): 3-stage pixel pre-check + 3 batched OCR buckets (top-bar, center-modal, HUD), separating `URIUnknown` from `URIBlank`.
  - `router.go` (`<= 380` LOC) & `action.go`: Slim `router.go` by replacing old O(N) `observeDetail` with `classifier.go`; add `URIUnknown` redline-safe 4-step unwind; enforce `edge_retry_limit` / `stuck_frame_limit` with temporary edge ban; persist `*Router` inside `GotoAction`.
  - `worldmap.go` (`<= 235` LOC) & `worldmap_layout.json`: `<District> 探索度` header check `[45,18,210,56]`, zoom reset, floor switcher `地面 (100,600)`, optical-flow `PanBy`, safe-zone pin recenter (redline-safe from `1120,40`), `sp://map/disambig` `[848,362,217,83]` selection, `快速移动 (1084,658)` vs `前往/追踪`, and empty-spot dismissal.
  - `bounties/runner.go` & `hilbert/runner.go`: Use `ariadne.Router.Goto` for entry/recovery and fix `AnchorCenter` ROI calls.
- [ ] **Step 4: Run tests, `archgate`, and `loc.py --budget` check to verify GREEN**
  - Run: `go test -v ./internal/ariadne/... ./internal/domain/bounties/... ./internal/domain/hilbert/... && go run ./tools/archgate && uv run python scripts/loc.py --budget`
- [ ] **Step 5: Commit locally**
  - `git commit -m "feat(ariadne,map): 4-chrome-class topology, fast classifier, redline-safe unwind, world map controller, and router wiring"`

---

### Task 5: New Player Features 1 & 2 — `PublishNewspaper` (`发报`) & `GiftAccomplices` (`同谋 -> 赠礼`)

**Owner:** Agent 3 (Can run in parallel with Tasks 2–4 once Task 1 lands!)
**Files:**
- Create: `internal/domain/newspaper/{layout.go,runner.go,action.go,newspaper_test.go}`
- Create: `data/newspaper/layout.json`, `schemas/newspaper.schema.json`
- Create: `assets/resource/{base,zh_cn,en_us}/pipeline/domains/newspaper/newspaper_flow.json`
- Create: `internal/domain/gifting/{layout.go,runner.go,action.go,gifting_test.go}`
- Create: `data/gifting/layout.json`, `schemas/gifting.schema.json`
- Create: `assets/resource/{base,zh_cn,en_us}/pipeline/domains/gifting/gifting_flow.json`

**Interfaces:**
- Consumes: Task 1 (`InputBus.DragRef/MouseWheel`, `ariadne.URIMenuNewspaper`, `URIMenuAccomplices`, `URIMenuAccompliceGift`)
- Produces:
  - `newspaper.NewPublishAction(dataDir string) *PublishAction` (`SP_NewspaperPublish`)
  - `gifting.NewGiftingAction(dataDir string) *GiftingAction` (`SP_GiftingRun`)

- [ ] **Step 1: Write failing tests**
  - `internal/domain/newspaper/newspaper_test.go`: `TestLoadLayout`, `TestPublishNewspaper_DragsFourSlotsAndPublishes` (verifies `DragRef` from `(1090,145)` into 4 `+` slots, waits CTA transition from `"未完成版面选稿"`, clicks `(1080,668)`, handles `离开印版` on abort, exits via Class C `Close ✦`).
  - `internal/domain/gifting/gifting_test.go`: `TestGifting_SkipsRedBadgedDislikedGiftsAndAbortsOnBuyPrompt` (**Review Focus #4**: verifies `R>150, G<70, B<70` badge skip, quota `0/3` clean exit, paid/buy-more modal immediate abort, `MouseWheel(-120)` -> `F 对话` -> `赠送礼物` sequence).
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test ./internal/domain/newspaper/... ./internal/domain/gifting/...`
- [ ] **Step 3: Implement `newspaper` & `gifting` domains, data layouts, schemas & pipelines**
  - All coords, ROIs, and color thresholds stored in `data/{newspaper,gifting}/layout.json` (zero magic literals in Go, validated by Draft 2020-12 schemas!).
  - Pipelines (`base`, `zh_cn`, `en_us` thin overlays preserving `roi`) strictly `<= 20` nodes & `<= 350` LOC using prefixes `SP_Newspaper_` and `SP_Gifting_`.
- [ ] **Step 4: Run tests & `archgate` to verify GREEN**
  - Run: `go test -v ./internal/domain/newspaper/... ./internal/domain/gifting/... && go run ./tools/archgate`
- [ ] **Step 5: Commit locally**
  - `git commit -m "feat(newspaper,gifting): add Daily Newspaper drag-to-publish and Accomplices gifting domains"`

---

### Task 6: New Player Features 3 & 4 — `ClaimMilestones` (`城区探索/阶段计划/成就`) & `TradePortBuy` (`银河商港/内幕交换`)

**Owner:** Agent 3
**Files:**
- Create: `internal/domain/milestones/{layout.go,runner.go,action.go,milestones_test.go}`
- Create: `data/milestones/layout.json`, `schemas/milestones.schema.json`
- Create: `assets/resource/{base,zh_cn,en_us}/pipeline/domains/milestones/milestones_flow.json`
- Create: `internal/domain/tradeport/{layout.go,runner.go,action.go,tradeport_test.go}`
- Create: `data/tradeport/layout.json`, `schemas/tradeport.schema.json`
- Create: `assets/resource/{base,zh_cn,en_us}/pipeline/domains/tradeport/tradeport_flow.json`

**Interfaces:**
- Consumes: Task 1 (`ariadne.URIMenuExploration`, `URIMenuStagePlan`, `URIMenuAchievements`, `URIMenuTradePort`)
- Produces:
  - `milestones.NewSweepAction(dataDir string) *SweepAction` (`SP_MilestonesSweep`)
  - `tradeport.NewBuyAction(dataDir string) *BuyAction` (`SP_TradePortBuy`)

- [ ] **Step 1: Write failing tests**
  - `internal/domain/milestones/milestones_test.go`: `TestExplorationBoxGlowGate` (`mean_v >= 145` detects glowing box `197.5` and skips `76–86` locked/claimed boxes), `TestMilestonesSweep_AllThreeScopes`.
  - `internal/domain/tradeport/tradeport_test.go`: `TestTradePort_EnforcesSilverReserveAndAbortsOnPaidModal` (**Review Focus #5**: verifies `balance - cost < MinSilverReserve` skips purchase, `商城`/`¥`/gem prompt immediately aborts, whitelist matching + `道具详情` qty/confirm).
- [ ] **Step 2: Run tests to verify RED**
  - Run: `go test ./internal/domain/milestones/... ./internal/domain/tradeport/...`
- [ ] **Step 3: Implement `milestones` & `tradeport` domains, data layouts, schemas & pipelines**
  - `milestones`: Scans `城区探索` 4 gift boxes across districts (`mean_v >= 145`, Class C exit), `成就` 5 pillars cycled via `E` (claim column `[1110,140,145,540]`, Class A exit), and `阶段计划` (`ESC -> (519,384)`, claim-only).
  - `tradeport`: Reads Silver Coin balance `[1045,22,100,36]`, checks `MinSilverReserve`, scans whitelisted items across 4 tabs `y=98` & 9×3 grid, enforces hard redline/paid-currency guard on every modal.
- [ ] **Step 4: Run tests & `archgate` to verify GREEN**
  - Run: `go test -v ./internal/domain/milestones/... ./internal/domain/tradeport/... && go run ./tools/archgate`
- [ ] **Step 5: Commit locally**
  - `git commit -m "feat(milestones,tradeport): add Milestones/Exploration claimer and Silver-only TradePort buyer"`

---

### Task 7: Catalog, Interface, CLI, Host Wiring, Governance Gates & Full Repo Verification

**Owner:** Agent 3 (Runs after Tasks 4, 5, and 6 are complete!)
**Files:**
- Create: `internal/cli/features.go`, `tests/integration/features_test.go`
- Modify: `internal/domain/dailies/tasks.go`
- Modify: `internal/catalog/{builtin.go,catalog_test.go}`, `assets/interface.json`, `assets/locales/interface/{zh_cn,en_us}.json`
- Modify: `internal/host/runtime.go`
- Modify: `internal/cli/{root.go,cli_test.go}` (`root.go` dispatch hook `<= +15` LOC!)
- Modify: `scripts/{resgate.py,verify_repo.py,gen_architecture_map.py}`, `ARCHITECTURE_MAP.md`

**Interfaces:**
- Consumes: Tasks 1–6 (all 4 new domain CustomActions, `SP_Stamina_BuildTarget_Entry`, `Coffee_Mode`, `Stamina_CombatMode`, `schemas/combat_profiles.schema.json` + 4 feature schemas)
- Produces: Complete regenerated `assets/interface.json`, `ARCHITECTURE_MAP.md`, and 100% green `verify_repo.py --final`

- [ ] **Step 1: Wire `host/runtime.go`, `catalog/builtin.go`, `locales/{zh_cn,en_us}.json`, `cli/features.go`, and governance scripts**
  - Register `SP_NewspaperPublish`, `SP_GiftingRun`, `SP_MilestonesSweep`, `SP_TradePortBuy` in `internal/host/runtime.go`.
  - Add the 4 new tasks + `SpendsResources` safe-default validation in `catalog/builtin.go`; add `Coffee_Mode` (`daily`|`peak`), `Stamina_Category.build_target`, `Stamina_CombatMode` (`simplified_assist`|`classic_rotation`), and `"resource": ["CN", "Global-EN"]` on `ScarletGambit`; update `DailyRoutine` & `QuickCollect` presets.
  - Add CLI subcommands (`newspaper`, `gifting`, `milestones`, `tradeport --allow-silver`) in `internal/cli/features.go` with minimal dispatch hook in `root.go` (`<= 670` LOC).
  - Register prefixes (`SP_Newspaper_`, `SP_Gifting_`, `SP_Milestones_`, `SP_TradePort_`) in `scripts/resgate.py`, all 5 new schemas in `scripts/verify_repo.py`, and all 4 new L3 domain packages in `scripts/gen_architecture_map.py` (fixing hardcoded `20` -> `len(LAYERS)`).
  - Run `go run ./tools/ifgen` and `uv run python scripts/gen_architecture_map.py`.
- [ ] **Step 2: Write integration & catalog contract tests in `tests/integration/features_test.go` & `internal/catalog/catalog_test.go`**
  - Verify all 4 new pipelines load & validate in MaaFramework 6.0 C++ runtime (`tests/integration/features_test.go`), verify `SpendsResources` forces `DefaultCheck: false`, verify `Coffee_Mode` / `build_target` / `ScarletGambit` resources.
- [ ] **Step 3: Run full `verify_repo.py --final` & balance LOC budget**
  - Run: `MAAFW_BINARY_PATH=C:\Users\Arsvine\.t3\projects\MaaSilverPalace\dist\gui\maafw uv run python scripts/verify_repo.py --final`
  - Verify 100% PASS across `contracts`, `archgate`, `resgate`, `schemas`, `pipelines`, `lint`, `build`, `tests`, and `loc` (`15.0%–20.0%` test ratio & every area cap green!).
- [ ] **Step 4: Commit locally**
  - `git commit -m "feat(catalog,host,cli): wire new domains, combat/coffeehouse options, schemas, and pass full repo gates"`
