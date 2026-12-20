# AGENTS.md — MaaSilverPalace (MaaSP) Engineering Guide

Platform-level rules, architectural boundaries, verification commands, and safety invariants for coding agents and open-source contributors working across MaaSilverPalace modules.

## 1. Strict Layered Architecture & HSM Boundaries

Follow [docs/architecture/TOPOLOGY.md](docs/architecture/TOPOLOGY.md) strictly:

1. **Four-layer separation with AST-verified downward-only dependencies (`Layer 3 -> Layer 2 -> Layer 1 -> Layer 0`)**:
   - **Layer 0 (`src/maasp/platform/`)**: Win32/`UnrealWindow` controller (`controller.py`), runtime config (`config.py`), MaaFramework 6.0 `MaaSPRuntime` (`runtime.py`), bilingual OCR (`ppocr_v6/small`), Schema/CI toolchain, `RunTelemetry`, `StuckStateTracker` (`telemetry.py`).
   - **Layer 1 (`src/maasp/game/`)**: Boot/login (`/boot/*`), Main World (`/world/{idle,camera_calibrated,moving}`), ESC Menu hub (`/menu/root`), global `[JumpBack]` interrupts (including `/boot/monthly_card`), `CloseGamePCAction` (`actions.py`), and domain entry/exit contracts (`navigation.py`).
   - **Layer 2 (`src/maasp/domains/`)**: Horizontally isolated gameplay subtrees (`dailies/`, `minigames/scarlet_gambit/`, planned `minigames/coffeehouse/`, `combat/`, `world/`). Sibling domains must NEVER depend on each other.
   - **Layer 3 (`assets/`, `agent/`, `src/maasp/composition.py`, `src/maasp/cli/`)**: PI v2 `assets/interface.json`, `agent/main.py`, `maasp` layered CLI (`maasp daily`, `maasp game`, `maasp task/probe/capture/bench/agent`), modular task fragments, and `assets/resource/{base,zh_cn,en_us}` overlays.
2. **Zero cross-layer leakage**: Never put single-minigame or single-daily items, UI quirks, or benchmarks into `docs/platform/` or Layer 0 runtime modules. Keep domain-specific recipes, gotchas, and benchmarks strictly inside `docs/domains/<category>/<module>/`.
3. **Directory-tree HSM discipline**:
   - Mount every module as a scoped subtree under `/world/idle` or `/menu/root`; never build one giant flat FSM.
   - Define explicit canonical reset anchors (`/world/idle`, `/menu/root`, and each subtree's root anchor) and unwind deterministically on error.
   - Never issue blind fire-and-forget clicks: every edge must specify `(from_state, action) -> expected_states[] | [JumpBack] interrupts[] | fallback_anchor`.
   - Gate future 3D world movement behind `/world/camera_calibrated`.

## 2. Strict Data-Driven & Day-1 Bilingual Rules

1. **Zero hardcoded game catalogs in Python.** All item/entity catalogs, declarative effect specs, character/difficulty tables, and progression rules live in versioned JSON files under `resource/data/` (migrating to `assets/resource/base/data/`), validated by Draft 2020-12 schemas in `schemas/*.schema.json`.
2. **Zero hardcoded UI pixel ROIs, click points, or locale strings in Python.** All `1280×720` `[x, y, w, h]` ROIs, `[x, y]` click centers, card/grid geometry, color prototypes, and OCR keyword tables belong in `ui_layout.json` or MaaFramework `pipeline/*.json`.
3. **Catalog additions are JSON-only.** Extend game catalogs declaratively via schema-validated JSON (and domain catalog tooling such as `scripts/catalog_diff.py` for Scarlet Gambit runtime discoveries). Only edit Python when introducing a genuinely new mechanic not expressible by existing declarative triggers.
4. **First-class Bilingual (`en_us` + `zh_cn`) i18n.**
   - Key all Python logic on language-independent `snake_case` `id`s, never on display strings.
   - Provide localized `names: {"en_us": "...", "zh_cn": "..."}`, optional `descriptions`, and OCR-resilient `aliases` / `patterns`. Never invent unverified translations; keep unverified entries marked `"verified": false`.
   - Keep locale-specific OCR anchors in `ui_layout.json` (`ocr_anchors.{en_us,zh_cn}`) or layered MaaFramework `assets/resource/{base,en_us,zh_cn}` overlays; normalize whitespace and diacritics (NFKD) when matching OCR text from multilingual models (`ppocr_v6/small`).

## 3. Low-Noise Verification Commands

Target runtime: **Python 3.14+** managed by `uv`. Use `scripts/check.py` instead of verbose raw commands:

```bash
# Fast inner loop (<2s): schemas + ruff + basedpyright + pure-unit pytest
uv run python scripts/check.py --fast

# Full pre-commit / PR gate: schemas + ruff + basedpyright + full OCR & replay suite
uv run python scripts/check.py --all

# Targeted checks
uv run python scripts/check.py --schemas      # JSON Schemas, catalogs, cross-refs, pipeline dangling nodes, interface.json
uv run python scripts/check.py --lint         # ruff check + ruff format --check
uv run python scripts/check.py --typecheck    # basedpyright (standard mode, Python 3.14)
uv run python scripts/check.py --bench        # Scarlet Gambit solver latency micro-benchmark

# Auto-format & auto-fix lint
uv run ruff check --fix src agent scripts tests && uv run ruff format src agent scripts tests
```

Pass `--verbose` to `scripts/check.py` only when uncapped failure output is required.

## 4. MaaFramework 6.0 & Live-Window Safety Invariants

- **Admin Shell Required for Live Input**: `SilverPalace` runs elevated (`UnrealWindow`). Non-elevated shells cannot inject Win32 input due to UIPI. Declare `"permission_required": true` in `assets/interface.json`.
- **Window Discovery**: Match `class_name == "UnrealWindow"` and `window_name.startswith("SilverPalace")` (live title has trailing spaces; PI v2 regex `^SilverPalace\s*$`).
- **Coordinate Space**: `Win32Controller` with `set_screenshot_target_short_side(720)` (`display_short_side: 720`) yields `(720, 1280, 3)` BGR frames regardless of Windows DPI scaling; all ROIs use MaaFramework `[x, y, w, h]` in `1280×720`.
- **Verified Screencap & Input**:
  - Screencap: `FramePool` (works in background).
  - Mouse & Keyboard (default): `SendMessageWithCursorPos` (non-intrusive; does not steal foreground focus).
  - Fallback / scroll / drag / 3D camera only: `Seize` (steals foreground focus; call `post_inactive()` immediately after).
  - Never use `PostMessage`, `SendMessage`, `PostMessageWithCursorPos`, `PostMessageWithWindowPos`, or `SendMessageWithWindowPos`.
- **0-Stamina Default Guardrail**: Never spend stamina (`Free Time` / `空闲行程`) or paid currencies by default. Stamina-consuming claims must be opt-in at both `interface.json` and execution layers.
- **Pipeline & AgentServer Hygiene**:
  - Prefer declarative JSON pipelines for linear menus; reserve Python `CustomRecognition` / `CustomAction` for stateful or algorithmic logic.
  - Namespace all pipeline nodes and custom symbols by layer/domain (`SP_Common_*`, `SP_Daily_*`, `SG_*`, `SP_Coffee_*`, `SP_Combat_*`, `SP_World_*`).
  - Follow MaaFramework 6.0 Pipeline v2 (`recognition.type` + `param`, `action.type` + `param`), prefer `[JumpBack]` over legacy `interrupt`, never rely on `[JumpBack]` in `on_error`, and ensure zero dangling refs via `--schemas`.
  - Share one `register_components(target, session=...)` path (`src/maasp/composition.py`) across both `Resource` (CLI/tests) and `AgentServer` (`agent/main.py`), and reset session state on every task entry.

## 5. Contributor & Agent Workflow

1. **Schema-first data changes**: Edit `resource/data/*.json` (or domain JSON files) and verify with `uv run python scripts/check.py --schemas`.
2. **Offline-first TDD**: Keep pure logic isolated from MaaFramework runtime so `--fast` stays `<2s`. Tag tests strictly with `@pytest.mark.{unit,schema,ocr,slow,live}` and use `StaticImageController` (`CustomController`) for offline image replay.
3. **PR gate**: `uv run python scripts/check.py --all` must exit `0` before opening or merging a PR.
4. **License compliance**: Only absorb or adapt assets/data from permissively licensed upstream repositories (MIT / Apache-2.0 / BSD) with attribution in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). Never copy code or data from AGPL, GPL, or unlicensed repositories.

## 6. Documentation Map

Central navigation hub: **[docs/INDEX.md](docs/INDEX.md)**

- **Architecture & Topology**: [docs/architecture/TOPOLOGY.md](docs/architecture/TOPOLOGY.md), [docs/architecture/ecosystem.md](docs/architecture/ecosystem.md), [docs/architecture/tooling.md](docs/architecture/tooling.md), [docs/architecture/upstream-assets.md](docs/architecture/upstream-assets.md)
- **Layer 0 — Platform Engineering** *(zero domain leakage)*: [docs/platform/PLAYBOOK.md](docs/platform/PLAYBOOK.md), [docs/platform/COOKBOOK.md](docs/platform/COOKBOOK.md), [docs/platform/GOTCHAS.md](docs/platform/GOTCHAS.md), [docs/platform/performance.md](docs/platform/performance.md)
- **Layer 1 — Game Shell & Global Navigation**: [docs/game/navigation-topology.md](docs/game/navigation-topology.md)
- **Layer 2 — Daily Flows Domain**: [docs/domains/dailies/README.md](docs/domains/dailies/README.md)
- **Layer 2 — Scarlet Gambit Minigame Domain**: [usage.md](docs/domains/minigames/scarlet-gambit/usage.md), [rules.md](docs/domains/minigames/scarlet-gambit/rules.md), [cookbook.md](docs/domains/minigames/scarlet-gambit/cookbook.md), [gotchas.md](docs/domains/minigames/scarlet-gambit/gotchas.md), [performance.md](docs/domains/minigames/scarlet-gambit/performance.md)
