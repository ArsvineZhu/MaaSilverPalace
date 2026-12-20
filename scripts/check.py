"""Agent-optimized, low-noise engineering check runner for Scarlet Gambit / MaaSP.

Usage:
    uv run python scripts/check.py --fast        # schemas + lint + typecheck + <1s unit tests
    uv run python scripts/check.py --all         # schemas + lint + typecheck + full OCR pytest suite
    uv run python scripts/check.py --schemas     # validate JSON schemas, catalogs, & pipeline graph
    uv run python scripts/check.py --lint        # ruff check + ruff format --check
    uv run python scripts/check.py --typecheck   # basedpyright type check
    uv run python scripts/check.py --bench       # solver latency micro-benchmark
"""

from __future__ import annotations

import argparse
import json
import subprocess
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from jsonschema import Draft202012Validator, SchemaError

REPO_ROOT = Path(__file__).resolve().parents[1]
SCHEMAS_DIR = REPO_ROOT / "schemas"

# Slow/OCR test files skipped by --fast even if tests lack explicit @pytest.mark.ocr/@pytest.mark.slow.
_SLOW_OR_OCR_TEST_FILES: tuple[str, ...] = (
    "tests/test_vision_offline.py",
    "tests/test_ocr.py",
    "tests/test_runtime.py",
    "tests/test_resource_and_custom.py",
)

# Catalog filename stem -> schema filename under schemas/
_CATALOG_SCHEMA_MAP: dict[str, str] = {
    "hand_types": "hand_types.schema.json",
    "informants": "informants.schema.json",
    "drinks": "drinks.schema.json",
    "wax_seals": "wax_seals.schema.json",
    "insignias": "insignias.schema.json",
    "characters": "characters.schema.json",
    "chamber_effects": "chamber_effects.schema.json",
    "ui_layout": "ui_layout.schema.json",
    "stamina_stages": "stamina_stages.schema.json",
}


@dataclass
class CheckResult:
    name: str
    passed: bool
    elapsed_s: float
    summary: str
    details: list[str] = field(default_factory=list)


def _rel(path: Path) -> str:
    try:
        return path.relative_to(REPO_ROOT).as_posix()
    except ValueError:
        return path.as_posix()


def _load_json(path: Path) -> tuple[Any | None, str | None]:
    try:
        return json.loads(path.read_text(encoding="utf-8")), None
    except (OSError, json.JSONDecodeError) as exc:
        return None, f"{_rel(path)}: JSON parse error: {exc}"


def _iter_resource_roots() -> list[Path]:
    """Return active MaaFramework resource roots (supports resource/, resource/{base,en_us,zh_cn}, and assets/resource/*)."""
    roots: list[Path] = []
    direct = REPO_ROOT / "resource"
    if direct.is_dir():
        layered = [direct / name for name in ("base", "en_us", "zh_cn") if (direct / name).is_dir()]
        if layered:
            roots.extend(layered)
        else:
            roots.append(direct)
    assets_res = REPO_ROOT / "assets" / "resource"
    if assets_res.is_dir():
        for child in sorted(assets_res.iterdir()):
            if child.is_dir():
                roots.append(child)
    return roots


def _extract_node_refs(raw: Any) -> list[tuple[str, bool]]:
    """Return list of (target_name, is_anchor) from MaaFramework v2 next/on_error/interrupt fields."""
    if raw is None:
        return []
    items = raw if isinstance(raw, list) else [raw]
    refs: list[tuple[str, bool]] = []
    for item in items:
        if isinstance(item, str):
            name = item
            is_anchor = False
            while name.startswith("["):
                if name.startswith("[JumpBack]"):
                    name = name[len("[JumpBack]") :]
                elif name.startswith("[Anchor]"):
                    is_anchor = True
                    name = name[len("[Anchor]") :]
                else:
                    break
            refs.append((name, is_anchor))
        elif isinstance(item, dict):
            target = item.get("name")
            if isinstance(target, str):
                refs.append((target, bool(item.get("anchor", False))))
    return refs


def _extract_declared_anchors(node: dict[str, Any]) -> set[str]:
    anchors: set[str] = set()
    raw = node.get("anchor")
    if isinstance(raw, str):
        anchors.add(raw)
    elif isinstance(raw, list):
        for item in raw:
            if isinstance(item, str):
                anchors.add(item)
    elif isinstance(raw, dict):
        for key in raw:
            if isinstance(key, str):
                anchors.add(key)
    return anchors


def _extract_sub_reco_refs(reco: Any) -> list[str]:
    """Extract string node references inside And.all_of / Or.any_of."""
    if not isinstance(reco, dict):
        return []
    param = reco.get("param")
    if not isinstance(param, dict):
        return []
    refs: list[str] = []
    for key in ("all_of", "any_of"):
        items = param.get(key)
        if not isinstance(items, list):
            continue
        for item in items:
            if isinstance(item, str):
                refs.append(item)
            elif isinstance(item, dict):
                sub = item.get("recognition", item)
                refs.extend(_extract_sub_reco_refs(sub))
    return refs


def _validate_catalog_cross_refs(data_dir: Path, loaded: dict[str, dict[str, Any]]) -> list[str]:
    """Validate duplicate IDs and cross-file references inside a data/ directory."""
    errors: list[str] = []

    def check_unique_ids(stem: str, list_key: str, id_key: str = "id") -> set[str]:
        doc = loaded.get(stem)
        if not doc:
            return set()
        seen: set[str] = set()
        entries = doc.get(list_key, [])
        if not isinstance(entries, list):
            return seen
        for idx, entry in enumerate(entries):
            if not isinstance(entry, dict):
                continue
            val = entry.get(id_key)
            if isinstance(val, str):
                if val in seen:
                    errors.append(
                        f"{_rel(data_dir / f'{stem}.json')}: duplicate {list_key}[{idx}].{id_key}={val!r}"
                    )
                seen.add(val)
        return seen

    check_unique_ids("hand_types", "hand_types")
    check_unique_ids("informants", "informants")
    drink_ids = check_unique_ids("drinks", "drinks")
    check_unique_ids("wax_seals", "wax_seals")
    check_unique_ids("insignias", "insignias")
    check_unique_ids("insignias", "editions")
    check_unique_ids("characters", "characters")
    chamber_ids = check_unique_ids("chamber_effects", "chamber_effects")

    if "hand_types" in loaded and drink_ids:
        for entry in loaded["hand_types"].get("hand_types", []):
            did = entry.get("drink_id")
            if isinstance(did, str) and did not in drink_ids:
                errors.append(
                    f"{_rel(data_dir / 'hand_types.json')}: hand_type {entry.get('id')!r} "
                    f"references unknown drink_id {did!r}"
                )

    if "chamber_effects" in loaded:
        for diff in loaded["chamber_effects"].get("difficulties", []):
            for cid in diff.get("chamber_effect_ids", []):
                if cid not in chamber_ids:
                    errors.append(
                        f"{_rel(data_dir / 'chamber_effects.json')}: difficulty {diff.get('roman')!r} "
                        f"references unknown chamber_effect_id {cid!r}"
                    )

    if "ui_layout" in loaded:
        ui = loaded["ui_layout"]
        space = ui.get("coordinate_space", {})
        max_w = int(space.get("width", 1280))
        max_h = int(space.get("height", 720))

        def check_rect(label: str, rect: Any) -> None:
            if not isinstance(rect, list) or len(rect) != 4:
                return
            x, y, w, h = rect
            if x + w > max_w or y + h > max_h:
                errors.append(f"{_rel(data_dir / 'ui_layout.json')}: {label}={rect} exceeds {max_w}x{max_h}")

        for name, rect in ui.get("rois", {}).items():
            check_rect(f"rois.{name}", rect)
        for state_name, st in ui.get("states", {}).items():
            check_rect(f"states.{state_name}.hit_box", st.get("hit_box"))
            for r_name, rect in st.get("rois", {}).items():
                check_rect(f"states.{state_name}.rois.{r_name}", rect)

        # Verify locale anchor roi_ref keys exist in top-level rois (when not an overlay)
        if not ui.get("overlay", False):
            roi_keys = set(ui.get("rois", {}).keys())
            for loc_code, loc_tbl in ui.get("ocr_anchors", {}).items():
                for state_name, anchors in loc_tbl.get("states", {}).items():
                    for idx, anchor in enumerate(anchors):
                        roi_ref = anchor.get("roi_ref")
                        if isinstance(roi_ref, str) and roi_ref not in roi_keys:
                            errors.append(
                                f"{_rel(data_dir / 'ui_layout.json')}: "
                                f"ocr_anchors.{loc_code}.states.{state_name}[{idx}].roi_ref={roi_ref!r} "
                                "not found in rois"
                            )
                        if "roi" in anchor:
                            check_rect(
                                f"ocr_anchors.{loc_code}.states.{state_name}[{idx}].roi",
                                anchor["roi"],
                            )

    return errors


def run_schemas_check() -> CheckResult:
    t0 = time.perf_counter()
    errors: list[str] = []

    schema_files = sorted(SCHEMAS_DIR.glob("*.schema.json")) if SCHEMAS_DIR.is_dir() else []
    validators: dict[str, Draft202012Validator] = {}

    if not schema_files:
        errors.append("No *.schema.json files found in schemas/")

    # 1. Meta-validate every schema file
    for schema_path in schema_files:
        doc, err = _load_json(schema_path)
        if err or not isinstance(doc, dict):
            errors.append(err or f"{_rel(schema_path)}: schema root must be an object")
            continue
        try:
            Draft202012Validator.check_schema(doc)
        except SchemaError as exc:
            errors.append(f"{_rel(schema_path)}: invalid JSON Schema: {exc.message}")
            continue
        validators[schema_path.name] = Draft202012Validator(doc)

    # 2. Validate data catalogs under resource/data/ and assets/resource/*/data/
    data_files_checked = 0
    for root in _iter_resource_roots():
        data_dir = root / "data"
        if not data_dir.is_dir():
            continue
        loaded_catalogs: dict[str, dict[str, Any]] = {}
        for data_path in sorted(data_dir.glob("*.json")):
            data_files_checked += 1
            schema_name = _CATALOG_SCHEMA_MAP.get(data_path.stem)
            if schema_name is None:
                errors.append(f"{_rel(data_path)}: no registered schema for catalog stem {data_path.stem!r}")
                continue
            validator = validators.get(schema_name)
            if validator is None:
                errors.append(f"{_rel(data_path)}: missing schema {schema_name}")
                continue
            doc, err = _load_json(data_path)
            if err or not isinstance(doc, dict):
                errors.append(err or f"{_rel(data_path)}: root must be a JSON object")
                continue
            for v_err in sorted(validator.iter_errors(doc), key=lambda e: list(e.path)):
                loc = ".".join(str(p) for p in v_err.path) or "<root>"
                errors.append(f"{_rel(data_path)} [{loc}]: {v_err.message}")
            loaded_catalogs[data_path.stem] = doc
        errors.extend(_validate_catalog_cross_refs(data_dir, loaded_catalogs))

    # 3. Validate MaaFramework v2 pipelines + dangling node/anchor/template references
    # Base roots (resource/, assets/resource/base/) must resolve strictly within base;
    # locale overlays (assets/resource/zh_cn/, en_us/) resolve against base + overlay.
    pipeline_validator = validators.get("maa_pipeline_v2.schema.json")
    pipeline_files_checked = 0
    total_nodes = 0
    dangling_refs = 0

    nodes_by_root: dict[Path, dict[str, tuple[Path, dict[str, Any]]]] = {}
    anchors_by_root: dict[Path, set[str]] = {}
    base_root_set: set[Path] = set()

    for root in _iter_resource_roots():
        resolved_root = root.resolve()
        if root == REPO_ROOT / "resource" or root.name == "base":
            base_root_set.add(resolved_root)
        pipe_dir = root / "pipeline"
        if not pipe_dir.is_dir():
            nodes_by_root[resolved_root] = {}
            anchors_by_root[resolved_root] = set()
            continue
        root_nodes: dict[str, tuple[Path, dict[str, Any]]] = {}
        root_anchors: set[str] = set()

        for pipe_path in sorted(pipe_dir.rglob("*.json")):
            pipeline_files_checked += 1
            doc, err = _load_json(pipe_path)
            if err or not isinstance(doc, dict):
                errors.append(err or f"{_rel(pipe_path)}: pipeline root must be a JSON object")
                continue
            if pipeline_validator is not None:
                for v_err in sorted(pipeline_validator.iter_errors(doc), key=lambda e: list(e.path)):
                    loc = ".".join(str(p) for p in v_err.path) or "<root>"
                    errors.append(f"{_rel(pipe_path)} [{loc}]: {v_err.message}")
            for node_name, node_body in doc.items():
                if not isinstance(node_body, dict):
                    continue
                if node_name in root_nodes:
                    prev_path = root_nodes[node_name][0]
                    errors.append(
                        f"{_rel(pipe_path)}: duplicate node {node_name!r} (already in {_rel(prev_path)})"
                    )
                root_nodes[node_name] = (pipe_path, node_body)
                root_anchors.update(_extract_declared_anchors(node_body))

        nodes_by_root[resolved_root] = root_nodes
        anchors_by_root[resolved_root] = root_anchors
        total_nodes += len(root_nodes)

    base_nodes: set[str] = set()
    base_anchors: set[str] = set()
    for base_root in base_root_set:
        base_nodes.update(nodes_by_root.get(base_root, {}).keys())
        base_anchors.update(anchors_by_root.get(base_root, set()))

    for root in _iter_resource_roots():
        resolved_root = root.resolve()
        root_nodes = nodes_by_root.get(resolved_root, {})
        if not root_nodes:
            continue
        is_base = resolved_root in base_root_set
        visible_nodes = base_nodes if is_base else (base_nodes | set(root_nodes.keys()))
        visible_anchors = (
            base_anchors if is_base else (base_anchors | anchors_by_root.get(resolved_root, set()))
        )
        image_dirs = (
            [root / "image"]
            if is_base
            else [root / "image", *(base_root / "image" for base_root in base_root_set)]
        )

        # Cross-node reference integrity within resource root (plus base for locale overlays)
        for node_name, (pipe_path, node_body) in root_nodes.items():
            for field_name in ("next", "interrupt", "on_error"):
                for target, is_anchor in _extract_node_refs(node_body.get(field_name)):
                    if is_anchor:
                        if target not in visible_anchors:
                            dangling_refs += 1
                            errors.append(
                                f"{_rel(pipe_path)} [{node_name}.{field_name}]: "
                                f"dangling anchor [Anchor]{target!r}"
                            )
                    elif target not in visible_nodes:
                        dangling_refs += 1
                        errors.append(
                            f"{_rel(pipe_path)} [{node_name}.{field_name}]: dangling node {target!r}"
                        )

            reco = node_body.get("recognition")
            for sub_target in _extract_sub_reco_refs(reco):
                if sub_target not in visible_nodes:
                    dangling_refs += 1
                    errors.append(
                        f"{_rel(pipe_path)} [{node_name}.recognition]: dangling sub-node {sub_target!r}"
                    )

            # Verify TemplateMatch / FeatureMatch template images exist
            if isinstance(reco, dict) and reco.get("type") in ("TemplateMatch", "FeatureMatch"):
                param = reco.get("param", {})
                raw_tmpls = param.get("template") if isinstance(param, dict) else None
                tmpls = [raw_tmpls] if isinstance(raw_tmpls, str) else raw_tmpls or []
                for tmpl in tmpls:
                    if isinstance(tmpl, str) and not any(
                        (img_dir / tmpl).is_file() for img_dir in image_dirs
                    ):
                        errors.append(
                            f"{_rel(pipe_path)} [{node_name}.template]: missing image {_rel(root / 'image' / tmpl)}"
                        )

    # 4. Validate assets/interface.json (PI v2 structure + cross-references)
    interface_path = REPO_ROOT / "assets" / "interface.json"
    if interface_path.is_file():
        doc, err = _load_json(interface_path)
        if err or not isinstance(doc, dict):
            errors.append(err or "assets/interface.json: root must be an object")
        else:
            if doc.get("interface_version") != 2:
                errors.append(
                    f"assets/interface.json: expected interface_version=2, got {doc.get('interface_version')!r}"
                )
            for imp in doc.get("import", []):
                if isinstance(imp, str):
                    imp_path = interface_path.parent / imp
                    if not imp_path.exists():
                        errors.append(f"assets/interface.json: missing import target {imp!r}")

            controller_names = {
                c["name"]
                for c in doc.get("controller", [])
                if isinstance(c, dict) and isinstance(c.get("name"), str)
            }
            group_names = {
                g["name"]
                for g in doc.get("group", [])
                if isinstance(g, dict) and isinstance(g.get("name"), str)
            }
            resource_nodes: dict[str, set[str]] = {}
            for res_spec in doc.get("resource", []):
                if not isinstance(res_spec, dict) or not isinstance(res_spec.get("name"), str):
                    continue
                res_name = res_spec["name"]
                merged_nodes: set[str] = set()
                for raw_path in res_spec.get("path", []):
                    if not isinstance(raw_path, str):
                        continue
                    resolved = Path(raw_path.replace("{PROJECT_DIR}", str(interface_path.parent))).resolve()
                    merged_nodes.update(nodes_by_root.get(resolved, {}).keys())
                resource_nodes[res_name] = merged_nodes

            options_map = doc.get("option", {}) if isinstance(doc.get("option"), dict) else {}
            option_cases: dict[str, set[str]] = {}
            for opt_name, opt_spec in options_map.items():
                if not isinstance(opt_spec, dict):
                    continue
                cases = {
                    c["name"]
                    for c in opt_spec.get("cases", [])
                    if isinstance(c, dict) and isinstance(c.get("name"), str)
                }
                option_cases[opt_name] = cases
                default_case = opt_spec.get("default_case")
                opt_type = opt_spec.get("type", "select")
                if opt_type == "checkbox":
                    if isinstance(default_case, list):
                        for dc in default_case:
                            if dc not in cases:
                                errors.append(
                                    f"assets/interface.json [option.{opt_name}]: unknown default_case {dc!r}"
                                )
                elif isinstance(default_case, str) and cases and default_case not in cases:
                    errors.append(
                        f"assets/interface.json [option.{opt_name}]: unknown default_case {default_case!r}"
                    )

            task_names: set[str] = set()
            for task_spec in doc.get("task", []):
                if not isinstance(task_spec, dict) or not isinstance(task_spec.get("name"), str):
                    continue
                t_name = task_spec["name"]
                task_names.add(t_name)
                for grp in task_spec.get("group", []):
                    if grp not in group_names:
                        errors.append(f"assets/interface.json [task.{t_name}]: unknown group {grp!r}")
                for ctrl_name in task_spec.get("controller", []):
                    if ctrl_name not in controller_names:
                        errors.append(
                            f"assets/interface.json [task.{t_name}]: unknown controller {ctrl_name!r}"
                        )
                for opt_name in task_spec.get("option", []):
                    if opt_name not in options_map:
                        errors.append(f"assets/interface.json [task.{t_name}]: unknown option {opt_name!r}")

                entry = task_spec.get("entry")
                declared_res = task_spec.get("resource")
                target_resources = (
                    list(declared_res) if isinstance(declared_res, list) else list(resource_nodes.keys())
                )
                for r_name in target_resources:
                    if r_name not in resource_nodes:
                        errors.append(f"assets/interface.json [task.{t_name}]: unknown resource {r_name!r}")
                    elif isinstance(entry, str) and entry not in resource_nodes[r_name]:
                        dangling_refs += 1
                        errors.append(
                            f"assets/interface.json [task.{t_name}]: entry {entry!r} not found in resource {r_name!r}"
                        )

            for preset_spec in doc.get("preset", []):
                if not isinstance(preset_spec, dict) or not isinstance(preset_spec.get("name"), str):
                    continue
                p_name = preset_spec["name"]
                for pt in preset_spec.get("task", []):
                    if not isinstance(pt, dict) or not isinstance(pt.get("name"), str):
                        continue
                    pt_name = pt["name"]
                    if pt_name not in task_names:
                        errors.append(f"assets/interface.json [preset.{p_name}]: unknown task {pt_name!r}")
                    pt_opts = pt.get("option", {})
                    if isinstance(pt_opts, dict):
                        for opt_key, opt_val in pt_opts.items():
                            if opt_key not in options_map:
                                errors.append(
                                    f"assets/interface.json [preset.{p_name}.{pt_name}]: unknown option {opt_key!r}"
                                )
                                continue
                            valid_cases = option_cases.get(opt_key, set())
                            vals = opt_val if isinstance(opt_val, list) else [opt_val]
                            for v in vals:
                                if isinstance(v, str) and valid_cases and v not in valid_cases:
                                    errors.append(
                                        f"assets/interface.json [preset.{p_name}.{pt_name}.{opt_key}]: "
                                        f"unknown case {v!r}"
                                    )

    elapsed = time.perf_counter() - t0
    passed = not errors
    summary = (
        f"{len(schema_files)} schemas, {data_files_checked} data files, "
        f"{pipeline_files_checked} pipelines ({total_nodes} nodes, {dangling_refs} dangling)"
        if passed
        else f"{len(errors)} schema/pipeline error(s)"
    )
    return CheckResult("schemas", passed, elapsed, summary, errors)


def _run_cmd(args: list[str]) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        args,
        cwd=REPO_ROOT,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        check=False,
    )


def run_lint_check() -> CheckResult:
    t0 = time.perf_counter()
    targets = [p for p in ("src", "agent", "scripts", "tests") if (REPO_ROOT / p).exists()]
    details: list[str] = []

    lint_proc = _run_cmd(["uv", "run", "ruff", "check", "--output-format=concise", *targets])
    lint_lines = [
        ln
        for ln in lint_proc.stdout.splitlines()
        if ln.strip() and not ln.startswith("Found ") and not ln.startswith("[*]")
    ]
    if lint_proc.returncode != 0:
        details.append("-- ruff check --")
        details.extend(lint_lines or lint_proc.stderr.splitlines())

    fmt_proc = _run_cmd(["uv", "run", "ruff", "format", "--check", "--output-format=concise", *targets])
    fmt_files: list[str] = []
    for ln in fmt_proc.stdout.splitlines():
        if ln.startswith("Would reformat:"):
            fmt_files.append(ln.removeprefix("Would reformat: ").strip())
        elif ": unformatted:" in ln:
            fmt_files.append(ln.split(":", 1)[0].strip())
    if fmt_proc.returncode != 0:
        details.append("-- ruff format --check --")
        if fmt_files:
            details.append(f"Would reformat ({len(fmt_files)} files): {', '.join(fmt_files)}")
        else:
            details.extend(fmt_proc.stderr.splitlines())

    elapsed = time.perf_counter() - t0
    passed = lint_proc.returncode == 0 and fmt_proc.returncode == 0
    if passed:
        summary = f"clean ({', '.join(targets)})"
    else:
        parts: list[str] = []
        if lint_proc.returncode != 0:
            parts.append(f"{len(lint_lines)} lint issue(s)")
        if fmt_proc.returncode != 0:
            parts.append(f"{len(fmt_files)} unformatted file(s)")
        summary = ", ".join(parts) or "ruff failed"
    return CheckResult("lint", passed, elapsed, summary, details)


def run_typecheck() -> CheckResult:
    t0 = time.perf_counter()
    proc = _run_cmd(["uv", "run", "basedpyright", "--outputjson"])
    elapsed = time.perf_counter() - t0

    details: list[str] = []
    err_count = 0
    warn_count = 0

    try:
        payload = json.loads(proc.stdout)
        summary_obj = payload.get("summary", {})
        err_count = int(summary_obj.get("errorCount", 0))
        warn_count = int(summary_obj.get("warningCount", 0))
        for diag in payload.get("generalDiagnostics", []):
            sev = diag.get("severity", "error")
            if sev == "information":
                continue
            file_str = _rel(Path(diag.get("file", "")))
            rng = diag.get("range", {}).get("start", {})
            line = int(rng.get("line", 0)) + 1
            col = int(rng.get("character", 0)) + 1
            rule = diag.get("rule", "")
            msg = str(diag.get("message", "")).splitlines()[0]
            rule_tag = f" [{rule}]" if rule else ""
            details.append(f"{file_str}:{line}:{col} {sev}{rule_tag}: {msg}")
    except json.JSONDecodeError:
        details = proc.stdout.splitlines() + proc.stderr.splitlines()
        err_count = 1 if proc.returncode != 0 else 0

    passed = proc.returncode == 0 and err_count == 0
    summary = (
        f"0 errors, {warn_count} warnings" if passed else f"{err_count} error(s), {warn_count} warning(s)"
    )
    return CheckResult("typecheck", passed, elapsed, summary, details if not passed else [])


def run_pytest_check(*, fast: bool) -> CheckResult:
    name = "pytest-fast" if fast else "pytest-all"
    t0 = time.perf_counter()
    cmd = [
        "uv",
        "run",
        "pytest",
        "-q",
        "--no-header",
        "--tb=short",
        "-m",
        "not slow and not ocr and not live" if fast else "not live",
    ]
    if fast:
        for test_file in _SLOW_OR_OCR_TEST_FILES:
            if (REPO_ROOT / test_file).exists():
                cmd.append(f"--ignore={test_file}")

    proc = _run_cmd(cmd)
    elapsed = time.perf_counter() - t0
    passed = proc.returncode == 0

    lines = [ln.strip() for ln in proc.stdout.splitlines() if ln.strip()]
    summary_line = lines[-1] if lines else ("passed" if passed else "failed")
    details = [] if passed else (proc.stdout.splitlines() + proc.stderr.splitlines())
    return CheckResult(name, passed, elapsed, summary_line, details)


def run_bench() -> CheckResult:
    t0 = time.perf_counter()
    code = r"""
import statistics, time
from maasp.domains.minigames.scarlet_gambit.solver import (
    Card, Edition, Informant, RunContext, choose_board_action, evaluate_hand
)

hand = [
    Card.from_raw("K", "rose"),
    Card.from_raw("K", "moon"),
    Card.from_raw("Q", "snowflake"),
    Card.from_raw("Q", "feather"),
    Card.from_raw("J", "rose"),
    Card.from_raw("9", "snowflake"),
    Card.from_raw("7", "moon"),
    Card.from_raw("4", "feather"),
]
ctx = RunContext(
    round_num=4,
    total_rounds=6,
    target_score=2500,
    current_score=0,
    plays_left=4,
    discards_left=3,
    insider_info=25,
    informants=[
        Informant(name="Twin Crown", accumulated_integrity=16.0),
        Informant(name="Pair Crown"),
        Informant(name="Grand Debut", edition=Edition.DELIGHT),
        Informant(name="Sacrificial Crown"),
    ],
)

samples_ms = []
for _ in range(100):
    s = time.perf_counter()
    choose_board_action(hand, ctx)
    samples_ms.append((time.perf_counter() - s) * 1000.0)

p50 = statistics.median(samples_ms)
p95 = sorted(samples_ms)[94]
mx = max(samples_ms)
print(f"choose_board_action x100: p50={p50:.2f}ms p95={p95:.2f}ms max={mx:.2f}ms")
"""
    proc = _run_cmd(["uv", "run", "python", "-c", code])
    elapsed = time.perf_counter() - t0
    passed = proc.returncode == 0
    summary = proc.stdout.strip() if passed else "benchmark failed"
    details = [] if passed else (proc.stdout.splitlines() + proc.stderr.splitlines())
    return CheckResult("bench", passed, elapsed, summary, details)


def _print_report(results: list[CheckResult], *, max_lines: int) -> None:
    print(f"{'Check':<12} {'Status':<6} {'Time':>6}  Summary")
    print(f"{'-' * 12} {'-' * 6} {'-' * 6}  {'-' * 48}")
    for res in results:
        status = "PASS" if res.passed else "FAIL"
        print(f"{res.name:<12} {status:<6} {res.elapsed_s:>5.2f}s  {res.summary}")

    failures = [r for r in results if not r.passed and r.details]
    for res in failures:
        print(f"\n=== FAIL: {res.name} ===")
        shown = res.details[:max_lines]
        for line in shown:
            print(line)
        omitted = len(res.details) - len(shown)
        if omitted > 0:
            print(f"... ({omitted} more lines omitted; rerun with --verbose to see all)")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        description="Low-noise engineering check runner for Scarlet Gambit / MaaSP."
    )
    parser.add_argument(
        "--fast", action="store_true", help="Run schemas, lint, typecheck, and fast unit tests."
    )
    parser.add_argument(
        "--all", action="store_true", help="Run schemas, lint, typecheck, and full pytest suite."
    )
    parser.add_argument(
        "--schemas", action="store_true", help="Validate JSON Schemas, catalogs, and pipelines."
    )
    parser.add_argument("--lint", action="store_true", help="Run ruff check and ruff format --check.")
    parser.add_argument("--typecheck", action="store_true", help="Run basedpyright.")
    parser.add_argument("--bench", action="store_true", help="Run solver latency micro-benchmark.")
    parser.add_argument(
        "--verbose",
        action="store_true",
        help="Do not truncate failing check output.",
    )
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    explicit = any([args.fast, args.all, args.schemas, args.lint, args.typecheck, args.bench])
    if not explicit:
        args.fast = True

    results: list[CheckResult] = []
    if args.fast or args.all or args.schemas:
        results.append(run_schemas_check())
    if args.fast or args.all or args.lint:
        results.append(run_lint_check())
    if args.fast or args.all or args.typecheck:
        results.append(run_typecheck())
    if args.all:
        results.append(run_pytest_check(fast=False))
    elif args.fast:
        results.append(run_pytest_check(fast=True))
    if args.bench:
        results.append(run_bench())

    max_lines = 10_000 if args.verbose else 60
    _print_report(results, max_lines=max_lines)
    return 0 if all(r.passed for r in results) else 1


if __name__ == "__main__":
    raise SystemExit(main())
