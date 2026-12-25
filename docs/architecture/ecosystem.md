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

### 2.3 Go `AgentServer` Integration (`cmd/maasp` + `internal/host`)

Generic UIs (**MXU**, **MFAAvalonia**, **MWU**, **MaaPiCli**) own the MaaFramework `Tasker` and `Controller` in the client process and launch the Go Agent binary as an IPC subprocess via `interface.json`:

```json
"agent": {
  "child_exec": "{PROJECT_DIR}/../agent/maasp"
}
```

Key runtime invariants enforced in `internal/host/` and `internal/platform/`:
1. **Unified IPC entrypoint (`cmd/maasp`)**: Accepts `<socket_id>`, registers all custom recognizers and actions on `AgentServer`, and manages `StartUp` / `Join` / `ShutDown` plus `parentwatch` orphan exit.
2. **Consume `PI_*` environment variables (PI v2.5.0 & v2.11.0)**:
   - `PI_USER_DATA_DIR`: Write logs, caches, and user state here (never assume the install directory is writable).
   - `PI_RESOURCE`, `PI_CONTROLLER`, `PI_CLIENT_LANGUAGE`: Read the active server/language (`Global-EN` vs `CN`) and controller profile dynamically at startup.
3. **Pass user options via `pipeline_override` -> `attach` / `custom_action_param`**: Every GUI toggle in `interface.json` (`difficulty`, `character`, `runs`, `finale_mode`, `claim_rewards`, etc.) overrides node params so generic UIs control the runtime natively.
4. **Reset per-task state cleanly**: An `AgentServer` process stays alive across multiple task runs in a GUI session; state is bound per task/callback via `platform.NewSession` and `TaskerSink` hooks.
5. **Dual-mode shared registry (`internal/host/runtime.go`)**: `Runtime.buildComponentRegistry()` exposes the same recognitions and actions to both local `Resource` (headless CLI and `CustomController` C++ engine tests) and `AgentServer` (MXU / MFAAvalonia / MaaPiCli).

### 2.4 Generic UI Clients and Dev Tooling

- **[MXU](https://github.com/MistEO/MXU)** (Tauri 2 + React): Primary modern desktop UI in the MaaFramework 6.x ecosystem; tracks PI v2.x features (`group`, `preset`, `pretask`, multi-controller) fastest.
- **[MFAAvalonia](https://github.com/SweetSmellFox/MFAAvalonia)** (C# / Avalonia): Mature cross-platform GUI.
- **MaaPiCli**: Official headless PI runner for scripted/CI execution against `interface.json`.
- **Authoring & CI validation**: `schemas/*.schema.json` + `scripts/verify_repo.py`, `maa-support-extension` (VS Code), `MaaPipelineEditor` / `MaaDebugger`, and `ppocr_v6/small` OCR models under `assets/resource/base/model/ocr/`. See [tooling.md](tooling.md) for details.

---

## 3. MaaSP Modular Architecture

```text
MaaSP/
├── assets/
│   ├── interface.json                    # PI v2 manifest (controllers, resources, agent, groups, tasks, options)
│   ├── locales/interface/                # UI display strings (zh_cn, en_us)
│   └── resource/
│       ├── base/                         # Language-agnostic pipelines, images, OCR models
│       │   ├── model/ocr/                # ppocr_v6/small
│       │   └── pipeline/                 # lifecycle/, navigation/, domains/
│       ├── en_us/                        # Optional EN OCR rules & templates
│       └── zh_cn/                        # Optional CN OCR rules & templates
├── data/                                 # Externalized layout & rule catalogs (validated by schemas/)
├── cmd/
│   ├── maasp/                            # Go AgentServer + CLI entrypoint
│   └── launcher/                         # Portable MXU GUI launcher
├── internal/                             # Unified 5-layer Go runtime (AG-01..04, AG-06)
│   ├── contract/                         # L0: Errors, exit codes, geometry, channels
│   ├── config/                           # L0: Generated strongly-typed config snapshot
│   ├── platform/                         # L0: Win32/InputBus, Session, DiagStream, Launcher
│   ├── vision/                           # L1: VisionEngine, NCC/HSV, OCR normalization
│   ├── c3/                               # L1: Radar, QTE, CombatKernel, CameraServo
│   ├── ariadne/                          # L2: AriadneRouter, StateURI, SettingsGuard, WorldMap
│   ├── domain/                           # L3: Strictly isolated gameplay domain kernels
│   ├── catalog/                          # L4: Builtin tasks/options & interface.json compiler
│   ├── host/                             # L4: Shared Resource & AgentServer registration
│   └── cli/                              # L4: maasp layered CLI
├── tests/                                # Go integration & MaaFramework 6.0 C++ pipeline tests
└── tools/                                # configgen, ifgen, archgate
```

### Design Rules for Modules

1. **Pipeline First, Native Kernel Second:** Implement 2D UI menus, popups, and loading flows as declarative JSON pipelines under `assets/resource/base/pipeline/` with optional `en_us` / `zh_cn` overlays. Reserve Go / native kernels (`internal/`) for 3C spatial navigation, real-time combat, Coffeehouse ingredient/QTE matching, and Scarlet Gambit solving.
2. **Namespace All Nodes and Custom Symbols:** Prefix every node and custom component by module (`RG-02` in `scripts/resgate.py`) to prevent collisions when `pipeline/**/*.json` files are loaded into a single MaaFramework `Resource`.
3. **Hard Safety Guardrails by Default:** Keep stamina-spending claims, Free Time claims, currency purchases, and paid/gacha interactions **off by default** and guarded in `interface.json`, pipelines, and `Session` redlines.
