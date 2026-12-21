# MaaSP Ecosystem Research and Architecture Guide

Research snapshot as of **2026-12-20** covering existing open-source automation tools for **《白银之城》 (Silver Palace)**, MaaFramework 6.x Project Interface V2 ecosystem conventions, and the **MaaSP** layered modular architecture and roadmap.

---

## 1. Existing Silver Palace Automation Landscape

Silver Palace launched in mid-December 2026. Within its first week, an active community of Windows visual automation scripts emerged, dominated by `ok-script` and standalone Python/OpenCV tools. **No mature, widely adopted, bilingual MaaFramework assistant exists yet.**

### 1.1 MaaFramework-Based Projects

| Project | Stars / Activity (as of 2026-12-20) | License | Scope & Architecture | Verdict |
| :--- | :--- | :--- | :--- | :--- |
| [YXHXianYu/MaaSP](https://github.com/YXHXianYu/MaaSP) | ★1, 0 forks; created 2026-12-17, pushed 2026-12-18 (70 files) | MIT | Built on `MaaPracticeBoilerplate` (PI v2 `assets/interface.json`, Python `AgentServer`, `pretask`, MXU UI). Covers PC CN dailies: `LaunchGamePC`, `ClaimStamina` (5 domains), `ClaimMail`, `ClaimEvents`, `ClaimEstate`, `ClaimTodo`, `ClaimPass`, `ReturnMainWorld`, `CloseGame`. | **Only working MaaFramework repo**, very early solo project. Proves `UnrealWindow` + `FramePool` + MXU works well on Silver Palace. **No Scarlet Gambit**, no other minigames, CN-only, hardcodes `../.venv/Scripts/python.exe` in `interface.json`, relies on foreground `Seize` for combat/stamina. |
| [MaaSilverPalace/MaaSilverPalace](https://github.com/MaaSilverPalace/MaaSilverPalace) | ★0; created 2026-12-18 | None | Description promises ADB + PC CN dailies on MaaFramework. | **Empty repository** (0 commits, 0 files — placeholder only). |

### 1.2 Non-MaaFramework Visual Automation Projects

| Project | Stars / Activity | License | Tech Stack | Feature Coverage | Limitations |
| :--- | :--- | :--- | :--- | :--- | :--- |
| [Gloaming02/silverpalace-auto](https://github.com/Gloaming02/silverpalace-auto) | ★61, 6 forks; pushed 2026-12-18 | MIT | Standalone Python 3.11 + OpenCV + `onnxocr-ppocrv6` + `mss` + local HTTP admin clicker | **Scarlet Gambit (红藤秘弈)** with offline MC/scenario evaluators + **Coffeehouse (咖啡工坊)**. Upstream source for `Xicheng-Z/ok-sp`'s Scarlet Gambit module. | CN 1920×1080 only, flat script layout, custom `app.pyw` UI, no general dailies. |
| [Els00Qan/ok-sp](https://github.com/Els00Qan/ok-sp) | ★51, 2 forks; pushed 2026-12-20; MirrorChyan listed | Undeclared | Python + `ok-script` capture/CN OCR + PySide6 GUI + `.npz` templates | Broadest all-in-one bundle: dailies, stamina, pass, combat assist, story skip, Scarlet Gambit, Coffeehouse, Hilbert's Hotel, diagnostic export. | CN Windows only, flat monolithic root (141 files), coupled to custom GUI, no explicit OSS license metadata. |
| [Xicheng-Z/ok-sp](https://github.com/Xicheng-Z/ok-sp) | ★49, 4 forks, 28 issues; pushed 2026-12-20; MirrorChyan listed | AGPL-3.0 | `ok-script 3.0.26` (Python 3.12, Windows x64) | One-click daily (estate, events, mail, roaming, optional pass/stamina), auto combat, Coffeehouse, Scarlet Gambit (ported from `silverpalace-auto`), Royal Riding, experimental Hilbert's Hotel, optional Windows ChildSession mode. | CN PC 16:9 (1920×1080) only, tied to `ok-script` runtime rather than MaaFramework ecosystem. |
| [yiboTvT/ok-spa](https://github.com/yiboTvT/ok-spa) | ★29, 5 forks; pushed 2026-12-20; MirrorChyan listed | AGPL-3.0 | `ok-script 3.x` (Windows x64) | Dailies, Coffeehouse, Scarlet Gambit, redeem-code automation, persistent combat assist (parry/dodge), auto story/clues, ChildSession background mode. | CN PC 16:9 only; stamina & OCR sign-in still marked experimental/uncalibrated. |
| [MurasakiYou/silver-palace-bureau](https://github.com/MurasakiYou/silver-palace-bureau) | ★22, 2 forks; pushed 2026-12-20 | Custom / `NOASSERTION` | Electron / Node.js (pairs with Aurora Launcher) | Exploration markers, Combat Assist (auto parry/dodge), Hilbert's Hotel bot, Coffeehouse bot, gift guide & checklist. | Hybrid QoL/mod-adjacent desktop app; no Scarlet Gambit or structured daily pipeline. |
| [1606835963aa/SilverCityGambler](https://github.com/1606835963aa/SilverCityGambler) | ★10, 0 forks; pushed 2026-12-20 | AGPL-3.0 | Standalone Windows Python app + RapidOCR hybrid reader + icon templates + `SendInput` | Dedicated **Scarlet Gambit** strategy engine & auto-progression (verified Red Rose I–VIII), **bilingual CN/EN** 80-card catalog, stamina-claim guardrails. | Single minigame only; standalone custom desktop UI. |

**Adjacent projects (out of scope for pure-vision automation):**
- Minigame/dataset repos: [Mangom72/SilverBarista](https://github.com/Mangom72/SilverBarista) (★0, KR coffee macro), [bpl920118/silverpalace-scarlet-gambit](https://github.com/bpl920118/silverpalace-scarlet-gambit) (★0, Scarlet Gambit strategy notes & dataset).
- Memory/injection projects: [CarolBcsi/Backlane](https://github.com/CarolBcsi/Backlane) (★22, C++ plugin framework), [Taiga74164/Akebi-Silver](https://github.com/Taiga74164/Akebi-Silver) (★33), [imtokky/SilverPalace-cheat](https://github.com/imtokky/SilverPalace-cheat) (★63). These carry substantially higher anti-cheat/ToS risk and are unrelated to MaaFramework black-box automation.

### 1.3 Landscape Verdict

1. **Clear gap in the MaaFramework ecosystem:** While `ok-sp`/`ok-spa` cover CN dailies on `ok-script`, there is no full-featured, bilingual MaaFramework platform for Silver Palace.
2. **Immediate differentiation:** Our repository already has a MaaFramework 6.0 runtime, verified background Win32 capture/input (`FramePool` + `SendMessageWithCursorPos` on `UnrealWindow`), offline replay tests, and a data-driven bilingual Scarlet Gambit solver — capabilities `YXHXianYu/MaaSP` does not have.
3. **Naming consideration:** `YXHXianYu/MaaSP` (★1, MIT) already occupies the `MaaSP` repository name on GitHub. For internal/personal work `MaaSP` is fine; if publishing under a community organization, verify branding (e.g., an org repo or distinct display name) or evaluate collaborating on shared MIT daily pipelines.

---

## 2. MaaFramework 6.x Ecosystem Best Practices

Based on [MaaXYZ/MaaFramework](https://github.com/MaaXYZ/MaaFramework) (`v6.0.0` stable / `v6.1.0-rc.1`), [3.3-ProjectInterfaceV2.md](https://github.com/MaaXYZ/MaaFramework/blob/main/docs/en_us/3.3-ProjectInterfaceV2.md) (spec **v2.13.0** as of 2026-12-15), [MaaPracticeBoilerplate](https://github.com/MaaXYZ/MaaPracticeBoilerplate), [MaaEnd/MaaEnd](https://github.com/MaaEnd/MaaEnd) (★4,769), [MAA1999/M9A](https://github.com/MAA1999/M9A) (★2,161), and [DarkLingYun/MaaGF2Exilium](https://github.com/DarkLingYun/MaaGF2Exilium) (★298).

### 2.1 Project Interface Protocol (`interface.json`)

The active standard is **`"interface_version": 2`** with independently versioned additions up to **v2.13.0** (validated against `tools/interface.schema.json`). Key features used by top MaaFramework projects:

- **Modular `import` (v2.2.0–v2.8.0):** Keep `assets/interface.json` compact (metadata, `languages`, `controller`, `resource`, `agent`, `group`, `import`). Split per-feature `task`, `option`, `preset`, `pretask`, `global_option`, and `setting` definitions into `assets/tasks/*.json`. Both `MaaEnd` and `M9A` use this to avoid monolithic configs.
- **Task `group` (v2.4.0) and `preset` (v2.3.0 / v2.10.3):** Group tasks into collapsible UI sections (`minigames`, `daily`, `combat`, `maintenance`) and expose one-click presets (e.g., *Full Daily*, *Scarlet Gambit Only*, *Zero-Stamina Daily*).
- **`pretask` (v2.7.0 / v2.8.1):** Run pre-connection scripts (such as launching the game client) before creating the Controller, filtered by `controller` and `resource`.
- **Multi-profile `controller` (v2.13.0):** Declare distinct Win32 profiles and filter tasks per controller:
  - `Win32-Background`: `FramePool` + `SendMessageWithCursorPos` (non-intrusive; already verified for Scarlet Gambit).
  - `Win32-Front`: `FramePool` + `Seize` (required when 3D camera/movement or drag-reordering needs foreground focus).
  - `Win32-ChildSession` (new in PI v2.13.0): native isolated Windows child desktop for unattended background play without hijacking user mouse/keyboard.
  - Future mobile/emulator (`Adb`, `PlayCover`) via `attach_resource_path` (the `MaaEnd` pattern).
- **UI localization (`languages`):** Map `en_us` / `zh_cn` to `assets/locales/interface/*.json` and reference strings via `"$key"` in `interface.json` and imported task JSONs.

### 2.2 Multi-Language & Multi-Platform Resource Overlays

MaaFramework loads each directory in `resource[].path` sequentially. Later bundles override earlier ones:
- **Images & models:** Relative path replacement (e.g., `en_us/image/...` overrides `base/image/...`).
- **Pipeline JSON nodes:** Top-level keys of a matching node name replace the earlier node's keys (inner arrays such as `next` are replaced outright, not merged).

Top projects (`M9A`, `MaaEnd`) structure this as a **base + overlay** stack:

```json
"resource": [
  {
    "name": "Global-EN",
    "label": "$resource.global_en",
    "path": ["./resource/base", "./resource/en_us"]
  },
  {
    "name": "CN",
    "label": "$resource.cn",
    "path": ["./resource/base", "./resource/zh_cn"]
  }
]
```

Platform-specific overrides (e.g., Android/emulator layout deltas) layer on top via `controller[].attach_resource_path: ["./resource/adb"]` without multiplying the resource matrix.

### 2.3 Python `AgentServer` Integration (`maa.agent`)

Generic UIs (**MXU**, **MFAAvalonia**, **MWU**, **MaaPiCli**) own the MaaFramework `Tasker` and `Controller` in the client process and launch custom Python code as an IPC subprocess via `interface.json`:

```json
"agent": {
  "child_exec": "python",
  "child_args": ["agent/main.py"]
}
```

Best practices from `M9A` and `MaaPracticeBoilerplate`:
1. **Thin IPC entrypoint (`agent/main.py`):** Accepts `socket_id = sys.argv[-1]`, registers custom recognizers and actions on `AgentServer`, and runs `AgentServer.start_up(socket_id)` -> `AgentServer.join()` -> `AgentServer.shut_down()`.
2. **Consume `PI_*` environment variables (PI v2.5.0 & v2.11.0):**
   - `PI_USER_DATA_DIR`: Write logs, caches, and user state here (never assume the install directory is writable).
   - `PI_RESOURCE`, `PI_CONTROLLER`, `PI_CLIENT_LANGUAGE`: Read the active server/language (`Global-EN` vs `CN`) and controller profile dynamically at startup.
3. **Pass user options via `pipeline_override` -> `custom_action_param` / `custom_recognition_param`:** Avoid requiring CLI constructor arguments to configure task behavior. Every GUI toggle in `interface.json` (`difficulty`, `character`, `runs`, `finale_mode`, `claim_rewards`, `dry_run`, `reorder_informants`) should override node params so generic UIs control the solver natively.
4. **Reset per-task state cleanly:** An `AgentServer` process stays alive across multiple task runs in a GUI session. Initialize or reset session state at task entry (e.g., via an `SG_Init` custom action or `AgentServer.add_tasker_sink` on task start).
5. **Dual-mode shared registry:** Keep core logic in `src/` and expose a single `register_components(target)` helper that works with both `maa.resource.Resource` (for headless CLI and `StaticImageController` offline pytest suites) and `maa.agent.agent_server.AgentServer` (for MXU / MFAAvalonia / MaaPiCli).
6. **Avoid hardcoded `.venv` paths in committed `interface.json`:** Use a portable `"python"` default in source and let the release packager/installer rewrite or bundle an embedded Python runtime for end users.

### 2.4 Generic UI Clients and Dev Tooling

- **[MXU](https://github.com/MistEO/MXU)** (Tauri 2 + React): Primary modern desktop UI in the MaaFramework 6.x ecosystem (used by `MaaEnd` and `YXHXianYu/MaaSP`); tracks latest PI v2.x features (`group`, `preset`, `pretask`, `Win32ChildSession`) fastest.
- **[MFAAvalonia](https://github.com/SweetSmellFox/MFAAvalonia)** (C# / Avalonia): Mature cross-platform GUI widely used by `MaaGF2Exilium` and earlier PI v2 projects.
- **MaaPiCli**: Official headless PI runner for scripted/CI execution against `interface.json`.
- **Authoring & CI validation**: `@nekosu/maa-tools` (`maatools.config.mts`) + `tools/interface.schema.json` / `pipeline.schema.json` for schema checks; `maa-support-extension` (VS Code) and `MaaPipelineEditor` / `MaaDebugger` for visual pipeline editing; `MaaCommonAssets` submodule for standard PaddleOCR models. See [tooling.md](tooling.md) for local toolchain details.

---

## 3. Recommended MaaSP Modular Architecture

```text
MaaSP/
├── assets/
│   ├── interface.json                    # PI v2 manifest (controllers, resources, agent, groups, import[])
│   ├── locales/
│   │   └── interface/
│   │       ├── en_us.json                # UI display strings (EN)
│   │       └── zh_cn.json                # UI display strings (CN)
│   ├── tasks/                            # Modular PI fragments loaded via "import"
│   │   ├── scarlet_gambit.json           # Scarlet Gambit task, options, controller filter
│   │   ├── daily_claim.json              # Future: mail, events, estate, roaming, pass
│   │   ├── daily_stamina.json            # Future: stamina/training domains
│   │   ├── coffeehouse.json              # Future: Coffeehouse minigame
│   │   └── presets.json                  # One-click presets (Full Daily, Scarlet Gambit Only)
│   └── resource/
│       ├── base/                         # Language-agnostic pipelines, icons, data, structural templates
│       │   ├── data/                     # Declarative bilingual JSON catalogs & ui_layout.json
│       │   ├── image/
│       │   │   ├── common/
│       │   │   └── scarlet_gambit/
│       │   ├── model/ocr/                # Base OCR models (or MaaCommonAssets submodule)
│       │   └── pipeline/
│       │       ├── common.json           # Shared navigation (EnsureMainWorld, DismissOverlay)
│       │       └── scarlet_gambit.json   # Core Scarlet Gambit state machine
│       ├── en_us/                        # EN text OCR rules & EN-only image templates
│       │   ├── image/
│       │   └── pipeline/
│       │       └── scarlet_gambit.json   # Sets locale/expected EN text overrides
│       └── zh_cn/                        # CN text OCR rules & CN-only image templates
│           ├── image/
│           └── pipeline/
│               └── scarlet_gambit.json   # Sets locale/expected CN text overrides
├── agent/
│   └── main.py                           # Thin AgentServer IPC entrypoint (reads PI_* env)
├── src/
│   └── maasp/                            # Unified 4-layer Python package (AST-verified downward-only imports; see TOPOLOGY.md)
│       ├── composition.py                # Layer 3: Shared Resource & AgentServer registration + runtime factory
│       ├── cli/                          # Layer 3: maasp layered CLI (daily, game, task, probe, capture, bench, agent)
│       ├── platform/                     # Layer 0: Win32/Static controllers, config, MaaSPRuntime, telemetry
│       ├── game/                         # Layer 1: HSM navigation constants, CloseGamePCAction, planned camera/3C
│       └── domains/                      # Layer 2: Strictly isolated gameplay domains
│           ├── dailies/                  # Daily task registry & safety metadata
│           └── minigames/
│               ├── scarlet_gambit/       # Recognizers, actions, solver, catalog, models, session, analysis
│               └── coffeehouse/          # Planned minigame solver/recognizers
├── tests/                                # Offline unit + StaticImageController replay tests + schema tests
└── tools/                                # Schema validator, MXU dev sync, portable release packager
```

### Design Rules for Future Modules

1. **JSON Pipeline First, Python Agent Second:** Implement linear UI menus (mail, events, estate, roaming, pass, lobby navigation) as declarative JSON pipelines under `assets/resource/base/pipeline/` with thin `en_us` / `zh_cn` text overlays. Reserve Python `CustomRecognition` / `CustomAction` for stateful or algorithmic features (Scarlet Gambit solver, Coffeehouse order matching, combat/stamina loops).
2. **Namespace All Nodes and Custom Symbols:** Prefix every node and custom component by module (`SG_*` for Scarlet Gambit, `SP_Common_*` for shared navigation, `SP_Daily_*` for dailies, `SP_Coffee_*` for Coffeehouse) to prevent collisions when all `pipeline/*.json` files are loaded into a single MaaFramework `Resource`.
3. **Hard Safety Guardrails by Default:** Keep stamina-spending reward claims, currency purchases, and paid pass interactions **off by default** and guarded both in JSON options and Python action logic.

---

## 4. Concrete Refactor Roadmap

### Phase 1: Foundation & PI v2 Integration *(Completed)*

1. **Target-agnostic registration (`src/maasp/composition.py`):** `register_components(target, session=...)` serves both local `Resource` and IPC `AgentServer`.
2. **`custom_action_param`-driven & session-safe Scarlet Gambit:** `SG_Init` resets `RunSession` per task entry and reads options via `pipeline_override` so CLI and `interface.json` share one configuration path.
3. **`agent/main.py` & `assets/interface.json`:** `AgentServer` IPC entrypoint reading `PI_USER_DATA_DIR`, `PI_RESOURCE`, and `sys.argv[-1]`, with `Win32-Background` (`FramePool` + `SendMessageWithCursorPos`) and `Win32-Front` (`FramePool` + `Seize`).
4. **JSON Schema CI:** Continuous validation of `assets/interface.json`, `data/**/*.json`, and `assets/resource/**/pipeline/**/*.json` via `uv run python scripts/verify_repo.py schemas pipelines resgate`.

### Phase 2: Layered `maasp` Package, Dailies, 3C Camera, and Additional Domains *(In Progress)*

1. **Completed:** Four-layer `src/maasp/` package restructure with AST-verified downward-only imports, `maasp` layered CLI (`daily`, `game`, `task`, `probe`, `capture`, `bench`, `agent`), shared `common.json` navigation + HSM mount/unmount (`SP_Goto_ScarletGambit` <-> `SP_Exit_ScarletGambit`), `SP_CloseGamePC`, and live-verified CN zero-stamina dailies (`mail`, `events`, `estate`, `todo`, `pass`).
2. **Next up:** Layer 1 `/world/camera_calibrated` + 3C combat controls -> Opt-in `SP_StaminaDailyPrep` (`stamina.json`), `Coffeehouse` (`SP_Coffee_*`) minigame domain, `pretask` (`LaunchGamePC`), and `Win32-ChildSession` controller profile.
3. **Resource & i18n consolidation:** Relocate remaining `resource/` files into `assets/resource/{base,en_us,zh_cn}/` and complete `en_us` daily overlays (see [upstream-assets.md](upstream-assets.md) for MIT alignment with `YXHXianYu/MaaSP`).

### Phase 3: Packaging and Ecosystem Distribution

1. **Decouple OCR model binaries:** Replace committed `.onnx` files under `model/ocr/` with `MaaCommonAssets` (`OCR/ppocr_v6/small` via git submodule or `tools/configure.py`) to keep git history lightweight.
2. **Portable Windows release workflow:** Package `assets/`, `agent/`, `src/`, and an embedded Python environment (`maafw` + `opencv-python-headless` + `numpy` + `pillow`) compatible with MXU, MFAAvalonia, and optional MirrorChyan distribution.
3. **Optional mobile/emulator overlay:** Add `Adb` / `PlayCover` controllers with `attach_resource_path: ["./resource/adb"]` if Android/iOS client support is added later.
