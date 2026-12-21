from __future__ import annotations

import copy
import json
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from jsonschema import Draft202012Validator

from maasp.ariadne import SP_ENSURE_MAIN_WORLD
from maasp.platform.config import PROJECT_ROOT

DEFAULT_INTERFACE_PATH: Path = PROJECT_ROOT / "assets" / "interface.json"
DEFAULT_PROFILE_SCHEMA_PATH: Path = PROJECT_ROOT / "schemas" / "daily_profile.schema.json"

# Optional lowercase shorthand aliases mapped to canonical assets/interface.json task names.
_TASK_ALIASES: dict[str, str] = {
    "start": "StartGame",
    "startgame": "StartGame",
    "mail": "ClaimMail",
    "claimmail": "ClaimMail",
    "estate": "ClaimEstate",
    "claimestate": "ClaimEstate",
    "sg": "ScarletGambit",
    "scarlet-gambit": "ScarletGambit",
    "scarlet_gambit": "ScarletGambit",
    "scarletgambit": "ScarletGambit",
    "cf": "Coffeehouse",
    "coffee": "Coffeehouse",
    "coffeehouse": "Coffeehouse",
    "stamina": "CombatStamina",
    "trials": "CombatStamina",
    "combat": "CombatStamina",
    "combat-stamina": "CombatStamina",
    "combat_stamina": "CombatStamina",
    "combatstamina": "CombatStamina",
    "bounty": "RunBounties",
    "bounties": "RunBounties",
    "runbounties": "RunBounties",
    "hilbert": "RunHilbert",
    "runhilbert": "RunHilbert",
    "hilbert-hotel": "RunHilbert",
    "hilbert_hotel": "RunHilbert",
    "todo": "ClaimTodo",
    "claimtodo": "ClaimTodo",
    "pass": "ClaimPass",
    "claimpass": "ClaimPass",
    "events": "ClaimEvents",
    "claimevents": "ClaimEvents",
    "close": "CloseGame",
    "closegame": "CloseGame",
    "home": "ReturnMainWorld",
    "returnmainworld": "ReturnMainWorld",
}


@dataclass(frozen=True)
class ResolvedProfileStep:
    """One resolved, executable task step derived from a Daily Profile."""

    task_name: str
    entry: str
    options: dict[str, Any] = field(default_factory=dict)
    pipeline_override: dict[str, Any] = field(default_factory=dict)

    def to_dict(self) -> dict[str, Any]:
        return {
            "task_name": self.task_name,
            "entry": self.entry,
            "options": copy.deepcopy(self.options),
            "pipeline_override": copy.deepcopy(self.pipeline_override),
        }


@dataclass(frozen=True)
class ResolvedDailyPlan:
    """Ordered execution plan compiled from a Daily Profile."""

    name: str
    steps: tuple[ResolvedProfileStep, ...]
    return_world: bool = False
    source_path: Path | None = None

    def to_dict(self) -> dict[str, Any]:
        return {
            "name": self.name,
            "return_world": self.return_world,
            "source_path": str(self.source_path) if self.source_path is not None else None,
            "steps": [step.to_dict() for step in self.steps],
        }


def deep_merge_override(base: dict[str, Any], patch: dict[str, Any]) -> dict[str, Any]:
    """Recursively merge two MaaFramework pipeline_override dictionaries without mutating inputs."""
    merged = copy.deepcopy(base)
    for key, value in patch.items():
        existing = merged.get(key)
        if isinstance(existing, dict) and isinstance(value, dict):
            merged[key] = deep_merge_override(existing, value)
        else:
            merged[key] = copy.deepcopy(value)
    return merged


def _load_interface_doc(interface_path: Path = DEFAULT_INTERFACE_PATH) -> dict[str, Any]:
    if not interface_path.is_file():
        raise FileNotFoundError(f"Interface manifest not found: {interface_path}")
    doc = json.loads(interface_path.read_text(encoding="utf-8"))
    if not isinstance(doc, dict):
        raise ValueError(f"Invalid interface manifest root in {interface_path}")
    return doc


def _load_profile_validator(schema_path: Path = DEFAULT_PROFILE_SCHEMA_PATH) -> Draft202012Validator:
    if not schema_path.is_file():
        raise FileNotFoundError(f"Daily profile schema not found: {schema_path}")
    schema_doc = json.loads(schema_path.read_text(encoding="utf-8"))
    return Draft202012Validator(schema_doc)


def _index_interface(
    interface_doc: dict[str, Any],
) -> tuple[dict[str, dict[str, Any]], dict[str, dict[str, Any]], dict[str, dict[str, Any]]]:
    tasks: dict[str, dict[str, Any]] = {
        str(t["name"]): t for t in interface_doc.get("task", []) if isinstance(t, dict) and t.get("name")
    }
    raw_options = interface_doc.get("option", {})
    options: dict[str, dict[str, Any]] = (
        {str(k): v for k, v in raw_options.items() if isinstance(v, dict)}
        if isinstance(raw_options, dict)
        else {}
    )
    presets: dict[str, dict[str, Any]] = {
        str(p["name"]): p for p in interface_doc.get("preset", []) if isinstance(p, dict) and p.get("name")
    }
    return tasks, options, presets


def _resolve_task_name(raw_name: str, tasks: dict[str, dict[str, Any]]) -> str:
    cleaned = raw_name.strip()
    if cleaned in tasks:
        return cleaned
    aliased = _TASK_ALIASES.get(cleaned.lower())
    if aliased and aliased in tasks:
        return aliased
    valid = ", ".join(tasks.keys())
    raise ValueError(f"Unknown daily profile task {raw_name!r}. Valid tasks: {valid}")


def build_starter_profile(
    *,
    preset_name: str = "ZeroStaminaDaily",
    interface_path: Path = DEFAULT_INTERFACE_PATH,
    schema_ref: str = "../schemas/daily_profile.schema.json",
) -> dict[str, Any]:
    """Generate a self-documenting starter daily profile from assets/interface.json."""
    interface_doc = _load_interface_doc(interface_path)
    tasks_map, options_map, presets_map = _index_interface(interface_doc)

    preset = presets_map.get(preset_name)
    if preset is None:
        valid_presets = ", ".join(presets_map.keys())
        raise ValueError(f"Unknown preset {preset_name!r}. Valid presets: {valid_presets}")

    preset_entries: list[dict[str, Any]] = [
        pt for pt in preset.get("task", []) if isinstance(pt, dict) and isinstance(pt.get("name"), str)
    ]

    profile_tasks: list[dict[str, Any]] = []
    for pt in preset_entries:
        t_name = str(pt["name"])
        task_spec = tasks_map.get(t_name)
        if task_spec is None:
            continue
        preset_opts = pt.get("option", {}) if isinstance(pt.get("option"), dict) else {}
        task_options: dict[str, Any] = {}
        for opt_name in task_spec.get("option", []):
            opt_spec = options_map.get(str(opt_name))
            if opt_spec is None:
                continue
            if opt_name in preset_opts:
                task_options[str(opt_name)] = copy.deepcopy(preset_opts[opt_name])
            else:
                default_val = opt_spec.get("default_case")
                if opt_spec.get("type") == "checkbox":
                    task_options[str(opt_name)] = list(default_val) if isinstance(default_val, list) else []
                elif isinstance(default_val, str):
                    task_options[str(opt_name)] = default_val

        task_entry: dict[str, Any] = {
            "name": t_name,
            "enabled": bool(pt.get("enabled", task_spec.get("default_check", False))),
        }
        if task_options:
            task_entry["options"] = task_options
        profile_tasks.append(task_entry)

    return {
        "$schema": schema_ref,
        "schema_version": 1,
        "name": preset_name,
        "description": str(
            preset.get(
                "description",
                "Reorder tasks freely, toggle enabled true/false, and customize per-task options.",
            )
        ),
        "return_world": True,
        "tasks": profile_tasks,
    }


def write_starter_profile(
    out_path: Path,
    *,
    preset_name: str = "ZeroStaminaDaily",
    force: bool = False,
    interface_path: Path = DEFAULT_INTERFACE_PATH,
) -> Path:
    """Write a starter daily profile JSON file to disk."""
    resolved = out_path.expanduser()
    if resolved.exists() and not force:
        raise FileExistsError(f"Profile already exists: {resolved} (pass --force to overwrite).")
    resolved.parent.mkdir(parents=True, exist_ok=True)
    doc = build_starter_profile(preset_name=preset_name, interface_path=interface_path)
    resolved.write_text(json.dumps(doc, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    return resolved


def validate_profile_document(
    doc: Any,
    *,
    schema_path: Path = DEFAULT_PROFILE_SCHEMA_PATH,
) -> dict[str, Any]:
    """Validate a raw daily profile JSON object against daily_profile.schema.json."""
    validator = _load_profile_validator(schema_path)
    errors = sorted(validator.iter_errors(doc), key=lambda e: list(e.path))
    if errors:
        formatted = "; ".join(
            f"[{'/'.join(str(p) for p in err.path) or '<root>'}] {err.message}" for err in errors
        )
        raise ValueError(f"Invalid daily profile schema: {formatted}")
    assert isinstance(doc, dict)
    return doc


def compile_daily_profile(
    profile_doc: dict[str, Any],
    *,
    return_world_override: bool | None = None,
    interface_path: Path = DEFAULT_INTERFACE_PATH,
    schema_path: Path = DEFAULT_PROFILE_SCHEMA_PATH,
    source_path: Path | None = None,
) -> ResolvedDailyPlan:
    """Compile a validated daily profile into an ordered sequence of ResolvedProfileSteps."""
    validated = validate_profile_document(profile_doc, schema_path=schema_path)
    interface_doc = _load_interface_doc(interface_path)
    tasks_map, options_map, _ = _index_interface(interface_doc)

    steps: list[ResolvedProfileStep] = []
    for idx, raw_task in enumerate(validated["tasks"]):
        t_name = _resolve_task_name(str(raw_task["name"]), tasks_map)
        if not bool(raw_task.get("enabled", True)):
            continue

        task_spec = tasks_map[t_name]
        entry = str(task_spec["entry"])
        declared_opts = [str(o) for o in task_spec.get("option", [])]
        user_opts = raw_task.get("options", {})
        if not isinstance(user_opts, dict):
            raise ValueError(f"tasks[{idx}] ({t_name}): options must be an object.")

        unknown_opts = [k for k in user_opts if k not in declared_opts]
        if unknown_opts:
            raise ValueError(
                f"tasks[{idx}] ({t_name}): unknown option(s) {unknown_opts}. Allowed options: {declared_opts}"
            )

        merged_override: dict[str, Any] = copy.deepcopy(task_spec.get("pipeline_override", {}))
        effective_options: dict[str, Any] = {}

        for opt_name in declared_opts:
            opt_spec = options_map.get(opt_name)
            if opt_spec is None:
                continue
            opt_type = str(opt_spec.get("type", "select"))
            cases_by_name: dict[str, dict[str, Any]] = {
                str(c["name"]): c
                for c in opt_spec.get("cases", [])
                if isinstance(c, dict) and isinstance(c.get("name"), str)
            }

            selected = user_opts[opt_name] if opt_name in user_opts else opt_spec.get("default_case")

            if opt_type == "checkbox":
                if not isinstance(selected, list):
                    raise ValueError(
                        f"tasks[{idx}] ({t_name}).options.{opt_name}: checkbox option requires a list of case names."
                    )
                chosen_list: list[str] = []
                for case_name in selected:
                    if not isinstance(case_name, str) or case_name not in cases_by_name:
                        raise ValueError(
                            f"tasks[{idx}] ({t_name}).options.{opt_name}: unknown case {case_name!r}. "
                            f"Valid cases: {list(cases_by_name.keys())}"
                        )
                    chosen_list.append(case_name)
                    case_override = cases_by_name[case_name].get("pipeline_override")
                    if isinstance(case_override, dict):
                        merged_override = deep_merge_override(merged_override, case_override)
                effective_options[opt_name] = chosen_list
            else:
                if not isinstance(selected, str) or selected not in cases_by_name:
                    raise ValueError(
                        f"tasks[{idx}] ({t_name}).options.{opt_name}: unknown select case {selected!r}. "
                        f"Valid cases: {list(cases_by_name.keys())}"
                    )
                effective_options[opt_name] = selected
                case_override = cases_by_name[selected].get("pipeline_override")
                if isinstance(case_override, dict):
                    merged_override = deep_merge_override(merged_override, case_override)

        extra_override = raw_task.get("pipeline_override")
        if isinstance(extra_override, dict):
            merged_override = deep_merge_override(merged_override, extra_override)

        steps.append(
            ResolvedProfileStep(
                task_name=t_name,
                entry=entry,
                options=effective_options,
                pipeline_override=merged_override,
            )
        )

    if not steps:
        raise ValueError("Daily profile has no enabled tasks to execute.")

    want_return_world = (
        bool(return_world_override)
        if return_world_override is not None
        else bool(validated.get("return_world", False))
    )
    if want_return_world and steps[-1].entry not in (SP_ENSURE_MAIN_WORLD, "SP_CloseGame"):
        steps.append(
            ResolvedProfileStep(
                task_name="ReturnMainWorld",
                entry=SP_ENSURE_MAIN_WORLD,
                options={},
                pipeline_override={},
            )
        )

    return ResolvedDailyPlan(
        name=str(validated.get("name", "CustomDailyProfile")),
        steps=tuple(steps),
        return_world=want_return_world,
        source_path=source_path,
    )


def load_daily_profile(
    profile_path: Path,
    *,
    return_world_override: bool | None = None,
    interface_path: Path = DEFAULT_INTERFACE_PATH,
    schema_path: Path = DEFAULT_PROFILE_SCHEMA_PATH,
) -> ResolvedDailyPlan:
    """Load, validate, and compile a JSON daily profile file from disk."""
    resolved = profile_path.expanduser()
    if not resolved.is_file():
        raise FileNotFoundError(f"Daily profile file not found: {resolved}")
    try:
        doc = json.loads(resolved.read_text(encoding="utf-8"))
    except json.JSONDecodeError as exc:
        raise ValueError(f"Invalid JSON in daily profile {resolved}: {exc}") from exc
    return compile_daily_profile(
        doc,
        return_world_override=return_world_override,
        interface_path=interface_path,
        schema_path=schema_path,
        source_path=resolved,
    )
