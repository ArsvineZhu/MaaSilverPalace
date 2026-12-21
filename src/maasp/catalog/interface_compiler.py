"""Deterministic PI v2 / v2.7+ interface.json compiler and redline drift verifier."""

from __future__ import annotations

import json
import sys
from pathlib import Path
from typing import Any

from .builtin import (
    BUILTIN_GROUPS,
    BUILTIN_PRETASKS,
    BUILTIN_TASKS,
    REDLINE_OPTION_DEFAULTS,
)

REPO_ROOT = Path(__file__).resolve().parents[3]
DEFAULT_INTERFACE_PATH = REPO_ROOT / "assets" / "interface.json"


class SafetyRedlineError(ValueError):
    """Raised when interface.json violates 0-stamina or 0-Free-Time default invariants."""


class InterfaceDriftError(RuntimeError):
    """Raised when compiled interface.json diverges from the on-disk file."""


def load_interface_json(path: Path = DEFAULT_INTERFACE_PATH) -> dict[str, Any]:
    """Load and parse a PI v2 interface.json document."""
    raw = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(raw, dict):
        raise TypeError(f"{path}: interface.json root must be a JSON object.")
    return raw


def _ensure_pretasks(doc: dict[str, Any]) -> dict[str, Any]:
    """Ensure PI v2.7+ pretask entries exist without clobbering existing interface definitions."""
    updated = dict(doc)
    existing = doc.get("pretask")
    if existing is None:
        return updated
    if not isinstance(existing, list):
        raise TypeError("interface.json 'pretask' must be a list when present.")
    known_names = {item.get("name") for item in existing if isinstance(item, dict)}
    merged = list(existing)
    for spec in BUILTIN_PRETASKS:
        if spec.name not in known_names:
            merged.append(
                {
                    "name": spec.name,
                    "label": spec.label,
                    "description": spec.description,
                    "child_exec": "python",
                    "child_args": ["-m", spec.module, *spec.args],
                    "default_check": spec.default_enabled,
                }
            )
    updated["pretask"] = merged
    return updated


def validate_safe_defaults(doc: dict[str, Any]) -> list[str]:
    """Verify catalog alignment, 0-stamina/0-Free-Time defaults, and PI v2 invariants."""
    errors: list[str] = []

    groups = doc.get("group", [])
    group_names = {g.get("name") for g in groups if isinstance(g, dict)}
    for spec in BUILTIN_GROUPS:
        if spec.name not in group_names:
            errors.append(f"Missing catalog group {spec.name!r} in interface.json.")

    tasks = doc.get("task", [])
    task_map = {t.get("name"): t for t in tasks if isinstance(t, dict) and isinstance(t.get("name"), str)}
    for spec in BUILTIN_TASKS:
        task = task_map.get(spec.name)
        if task is None:
            errors.append(f"Missing catalog task {spec.name!r} in interface.json.")
            continue
        if task.get("entry") != spec.entry:
            errors.append(
                f"Task {spec.name!r} entry drift: expected {spec.entry!r}, got {task.get('entry')!r}."
            )
        if (spec.spends_stamina or spec.spends_free_time) and task.get("default_check") is True:
            errors.append(
                f"Safety redline violation: task {spec.name!r} spends stamina/Free Time "
                "but has default_check=true."
            )

    options = doc.get("option", {})
    for opt_name, safe_default in REDLINE_OPTION_DEFAULTS.items():
        opt = options.get(opt_name)
        if not isinstance(opt, dict):
            errors.append(f"Missing redline-guarded option {opt_name!r} in interface.json.")
            continue
        actual_default = opt.get("default_case")
        if actual_default != safe_default:
            errors.append(
                f"Safety redline violation: option {opt_name!r} default_case must be "
                f"{safe_default!r}, got {actual_default!r}."
            )

    for ctrl in doc.get("controller", []):
        if (
            isinstance(ctrl, dict)
            and ctrl.get("type") == "Win32"
            and ctrl.get("permission_required") is not True
        ):
            errors.append(f"Controller {ctrl.get('name')!r} must declare permission_required=true (UIPI).")

    return errors


def render_interface_json(base_doc: dict[str, Any], *, inject_pretask: bool = False) -> str:
    """Validate and deterministically serialize interface.json (byte-for-byte compatible)."""
    candidate = dict(base_doc)
    if inject_pretask:
        existing = list(candidate.get("pretask") or [])
        known = {item.get("name") for item in existing if isinstance(item, dict)}
        for spec in BUILTIN_PRETASKS:
            if spec.name not in known:
                existing.append(
                    {
                        "name": spec.name,
                        "label": spec.label,
                        "description": spec.description,
                        "child_exec": "python",
                        "child_args": ["-m", spec.module, *spec.args],
                        "default_check": spec.default_enabled,
                    }
                )
        candidate["pretask"] = existing
    else:
        candidate = _ensure_pretasks(candidate)

    errors = validate_safe_defaults(candidate)
    if errors:
        raise SafetyRedlineError("\n".join(errors))

    return json.dumps(candidate, indent=2, ensure_ascii=False) + "\n"


def compile_interface_json(
    interface_path: Path = DEFAULT_INTERFACE_PATH,
    *,
    output_path: Path | None = None,
    check: bool = False,
    inject_pretask: bool = False,
) -> str:
    """Compile or check deterministic byte-for-byte parity of assets/interface.json."""
    source_text = interface_path.read_text(encoding="utf-8")
    base_doc = json.loads(source_text)
    rendered = render_interface_json(base_doc, inject_pretask=inject_pretask)

    target = output_path or interface_path
    if check:
        current = target.read_text(encoding="utf-8") if target.is_file() else ""
        if current != rendered:
            raise InterfaceDriftError(
                f"interface.json drift detected at {target}. Run `maasp dev compile-interface` to regenerate."
            )
        return rendered

    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(rendered, encoding="utf-8", newline="\n")
    return rendered


def main(argv: list[str] | None = None) -> int:
    import argparse

    parser = argparse.ArgumentParser(description="Compile or verify assets/interface.json.")
    parser.add_argument("--path", type=Path, default=DEFAULT_INTERFACE_PATH)
    parser.add_argument("--output", type=Path, default=None)
    parser.add_argument("--check", action="store_true", help="Verify zero byte-for-byte drift.")
    parser.add_argument(
        "--inject-pretask",
        action="store_true",
        help="Inject PI v2.7+ LaunchGamePC pretask entry into output.",
    )
    args = parser.parse_args(argv)
    try:
        compile_interface_json(
            args.path,
            output_path=args.output,
            check=bool(args.check),
            inject_pretask=bool(args.inject_pretask),
        )
    except (SafetyRedlineError, InterfaceDriftError, OSError, ValueError) as exc:
        print(str(exc), file=sys.stderr)
        return 1
    mode = "verified" if args.check else "compiled"
    print(f"interface.json {mode}: {args.output or args.path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
