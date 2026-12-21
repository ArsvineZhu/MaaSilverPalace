# MaaSP Engineering Toolchain and Data-Driven Standards

Practical developer guide covering MaaFramework 6.x ecosystem tools, conventions adopted from top community projects (`MaaEnd`, `M9A`, `MaaGF2Exilium`, `MaaZZZ`, `MaaPracticeBoilerplate`), and the local verification toolchain in this repository.

---

## 1. Local Engineering Toolchain

All checks are unified behind `scripts/verify_repo.py` (with `archgate.py`, `resgate.py`, `loc.py`, and `gen_architecture_map.py`) and configured in `pyproject.toml`.

### Core Commands

| Command | Scope | When to Run |
| :--- | :--- | :--- |
| `uv run python scripts/verify_repo.py contracts archgate resgate` | `interface.json` / `ARCHITECTURE_MAP.md` drift + `AG-01..05` + `RG-01..04` | After module, pipeline, or catalog edits |
| `uv run python scripts/verify_repo.py schemas pipelines` | 12 Draft 2020-12 schemas (incl. `data/` shard reassembly) + recursive DAG | After any `schemas/`, `data/`, or `pipeline/` edit |
| `uv run python scripts/verify_repo.py lint typecheck` | `ruff check` + `ruff format --check` + `basedpyright` | Style and static type safety |
| `uv run python scripts/loc.py --budget` | Production LOC budget and layer breakdown | Before committing |
| `uv run python scripts/verify_repo.py --final` | All 11 gates including offline `pytest` | Before pushing or cutting a release |
| `uv run python scripts/launch_gui.py` | Stage & launch local MXU desktop GUI (`dist/gui/`) | Interactive testing |
| `uv run python scripts/launch_gui.py --release --version <stamp>` | Build portable Windows x64 zip + `SHA256SUMS.txt` (`dist/release/`) | Official Windows release |
| `uv run python scripts/catalog_diff.py logs/unknown_items.jsonl` | Diff runtime-discovered unknown shop items against `data/scarlet_gambit/` | After live runs encountering new items |

Output stays quiet on passing checks (a single compact summary table) and prints detailed diagnostics only for failures. Pass `--verbose` to disable failure-line truncation.

### Auto-Fix Commands

```bash
uv run ruff check --fix src agent scripts tests
uv run ruff format src agent scripts tests
```

### Pytest Marker Discipline

`pyproject.toml` enforces `--strict-markers` with five markers:

- `unit`: Pure Python logic (<1s, zero OCR or MaaFramework runtime initialization).
- `schema`: JSON Schema and pipeline graph validation tests.
- `ocr`: Tests invoking MaaFramework PaddleOCR / ONNX runtime.
- `slow`: Multi-screenshot replay suites (skipped by `--fast`).
- `live`: Tests touching a live `SilverPalace` window (excluded by default).

---

## 2. Data-Driven Architecture and Bilingual Catalogs

Game catalogs, declarative effect specs, UI pixel ROIs, click coordinates, and localized OCR anchors live in versioned JSON files validated by Draft 2020-12 schemas under `schemas/`:

| Schema File | Layer / Domain | Target Data File | Scope |
| :--- | :--- | :--- | :--- |
| `schemas/maa_pipeline_v2.schema.json` | Layer 0 Platform | `pipeline/*.json` | Strict MaaFramework 6.0 Pipeline v2 node schema (all 10 recognition types and 22 action types from `maafw==6.0.0`) |
| `schemas/ui_layout.schema.json` | Layer 0 Platform | `ui_layout.json` | 1280×720 `[x, y, w, h]` ROIs, `[x, y]` buttons, geometry, color prototypes, and locale-keyed `ocr_anchors` (`en_us` / `zh_cn`) |
| `schemas/hand_types.schema.json` | Domain: Scarlet Gambit | `hand_types.json` | 9 poker hand types, Lv.1 Chips/Integrity, per-level scaling, drink links |
| `schemas/informants.schema.json` | Domain: Scarlet Gambit | `informants.json` | Informant catalog with declarative `effects[]` (`trigger`, `chips`, `integrity`, `x_integrity`, `scaling`, `suit_filter`, `rank_filter`, `hand_condition`) |
| `schemas/drinks.schema.json` | Domain: Scarlet Gambit | `drinks.json` | Table Service Drinks, target hand types, upgrade deltas, costs |
| `schemas/wax_seals.schema.json` | Domain: Scarlet Gambit | `wax_seals.json` | Consumable Wax Seals, target card counts, `effect_kind`, insignia/edition/suit targets |
| `schemas/insignias.schema.json` | Domain: Scarlet Gambit | `insignias.json` | Card Insignias (`seize`, `bellow`, `chaos`, `opportune_chance`, `morph`, `sacrifice`, `lurk`, `bind`) and Editions (`fear`, `cunning`, `delight`) |
| `schemas/characters.schema.json` | Domain: Scarlet Gambit | `characters.json` | Playable decks/characters and starting resource modifiers |
| `schemas/chamber_effects.schema.json` | Domain: Scarlet Gambit | `chamber_effects.json` | Difficulties I–VIII, round counts, Scarlet Finale flags, Chamber Effects |

### Bilingual (`en_us` + `zh_cn`) Conventions

1. **Canonical IDs**: Every catalog entry uses a language-independent `snake_case` `id` (for example `twin_crown`, `smokey_lager`, `outsiders_hall`). Python logic matches on `id`, never on raw display strings.
2. **Localized Display Maps**: Every entry provides `names: {"en_us": "...", "zh_cn": "..."}` (and optional `descriptions: {"en_us": "...", "zh_cn": "..."}`).
3. **OCR Matching**: Optional `aliases` and regex `patterns` arrays allow bilingual OCR matching (including common OCR confusions) without modifying Python code.
4. **Layered Overlays**: `ui_layout.schema.json` supports both full base layouts (`"overlay": false`, default) and partial locale overlays (`"overlay": true`) under `resource/{base,en_us,zh_cn}/data/ui_layout.json`, matching MaaFramework's native resource stack (`["./resource/base", "./resource/en_us"]` or `["./resource/base", "./resource/zh_cn"]`).

### Auto-Discovery Workflow for New Shop Items

When the runtime encounters an uncataloged Informant, Drink, or Wax Seal in the Table Service shop, it appends a JSONL sighting record to `logs/unknown_items.jsonl` with `kind`, `name`, `description`, `rarity`, `price`, and optional `locale`.

Running `catalog_diff.py` deduplicates against existing catalogs, synthesizes schema-validated draft JSON entries with `"verified": false`, and prints ready-to-paste snippets:

```bash
uv run python scripts/catalog_diff.py logs/unknown_items.jsonl
```

Paste the reviewed entries into `data/scarlet_gambit/*.json`, flip `"verified": true`, and validate with `uv run python scripts/verify_repo.py schemas`. For the full Scarlet Gambit catalog expansion recipe, see [docs/domains/minigames/scarlet-gambit/cookbook.md](../domains/minigames/scarlet-gambit/cookbook.md).

---

## 3. MaaFramework Ecosystem Tools

### 3.1 MaaDebugger (Live Visual Pipeline Debugger)

[MaaXYZ/MaaDebugger](https://github.com/MaaXYZ/MaaDebugger) provides a live web UI (default port `8011`) for stepping through MaaFramework recognition hits, inspecting OCR/TemplateMatch bounding boxes, and testing `next` transitions against a live Win32 window.

```bash
# Run on demand without polluting project dependencies
uvx MaaDebugger

# Or install globally via uv
uv tool install MaaDebugger
MaaDebugger --port 8011
```

### 3.2 MaaSupport VS Code Extension (`nekosu.maa-support`)

[neko-para/maa-support-extension](https://github.com/neko-para/maa-support-extension) brings IDE support for MaaFramework pipelines and `interface.json`:

- Real-time JSON Schema autocomplete and validation against official `pipeline.schema.json` and `interface.schema.json`.
- Go-to-definition (`Ctrl+T`), find references, and safe rename across `pipeline/*.json` node names.
- Built-in screenshot cropper (outputs exact `1280×720` `[x, y, w, h]` ROIs), `MaaPiCli` runner, and embedded visual graph editing.

### 3.3 MaaPipelineEditor

[kqcoxn/MaaPipelineEditor](https://github.com/kqcoxn/MaaPipelineEditor) offers a visual node-graph editor for reviewing and refactoring multi-file MaaFramework v2 state machines (`next`, `[JumpBack]`, `[Anchor]`, `on_error`).

### 3.4 Official Schemas, `maatools`, and Generic UIs

Patterns shared across `MaaPracticeBoilerplate`, `MaaEnd`, `M9A`, `MaaGF2Exilium`, and `MaaZZZ`:

- **Official Schemas**: `MaaXYZ/MaaFramework` maintains `tools/pipeline.schema.json` and `tools/interface.schema.json`. Our local `schemas/maa_pipeline_v2.schema.json` mirrors `maafw==6.0.0`'s `maa.pipeline` dataclasses directly and adds cross-file dangling-node, `[Anchor]`, and `TemplateMatch` image existence checks in `scripts/verify_repo.py` and `scripts/resgate.py`.
- **`@nekosu/maa-tools` (`maatools.config.mts`)**: Used by `MaaPracticeBoilerplate` and `MaaEnd` when packaging multi-platform releases and syncing `MaaCommonAssets` OCR models.
- **Headless & GUI Runners**:
  - `MaaPiCli`: Headless Project Interface v2 runner for scripted execution and CI smoke tests against `assets/interface.json`.
  - **MXU** (`MistEO/MXU`) and **MFAAvalonia** (`SweetSmellFox/MFAAvalonia`): Standard generic desktop UIs that host `assets/interface.json` and spawn our Python `agent/main.py` via `AgentServer`.
- **Pipeline Hygiene Conventions**:
  - Namespace every node and custom component by module (`SG_*`, `SP_Common_*`, `SP_Daily_*`) to prevent collisions across merged `pipeline/*.json` files.
  - Prefer `[JumpBack]` in `next` for transient popup dismissal rather than legacy `interrupt`, and never rely on `[JumpBack]` inside `on_error`.
  - Keep `assets/interface.json` modular via `import[]` fragments (`assets/tasks/*.json`) and localized `"$key"` strings (`assets/locales/interface/{en_us,zh_cn}.json`).
  - Normalize repository line endings to LF (`* text=auto eol=lf` in `.gitattributes`) for clean cross-platform CI diffs.
