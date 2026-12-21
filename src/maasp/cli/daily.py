"""`maasp daily`, `maasp minigame`, and `maasp combat` CLI handlers (thin projections over catalog & L3)."""

from __future__ import annotations

import argparse
from pathlib import Path
from typing import Any

from maasp.catalog import BUILTIN_GROUPS, BUILTIN_TASKS, REDLINE_OPTION_DEFAULTS
from maasp.domains.combat import build_combat_pipeline_override, load_stamina_catalog
from maasp.domains.dailies import (
    DEFAULT_DAILY_TASKS,
    build_daily_entries,
    load_daily_profile,
    write_starter_profile,
)

from .common import (
    EXIT_OK,
    EXIT_REDLINE,
    EXIT_USAGE,
    GroupedHelpParser,
    add_exec_args,
    emit_error,
    emit_json,
    execute_entries,
)


def register_daily_command(subparsers: argparse._SubParsersAction[Any]) -> None:
    parser = subparsers.add_parser(
        "daily",
        help="Run, plan, or inspect zero-stamina daily routines",
        usage_line="maasp daily <run|plan|inspect> [flags]",
        command_groups=[
            (
                "VERBS",
                [
                    ("run", "Execute zero-stamina daily claim tasks"),
                    ("plan", "Resolve and print task entries without executing"),
                    ("inspect", "List catalog tasks, groups, and redline defaults"),
                    ("init-profile", "Write a starter daily profile JSON"),
                ],
            )
        ],
    )
    parser.set_defaults(_handler=lambda _a, p=parser: _show_help(p))
    verbs = parser.add_subparsers(dest="daily_verb", metavar="<verb>")

    run_p = verbs.add_parser("run", help="Execute zero-stamina daily claim tasks")
    run_p.add_argument("--tasks", default=",".join(DEFAULT_DAILY_TASKS))
    run_p.add_argument("--profile", type=Path, default=None)
    run_p.add_argument("--return-world", action="store_true", dest="return_world")
    add_exec_args(run_p)
    run_p.set_defaults(_handler=_handle_daily_run)

    plan_p = verbs.add_parser("plan", help="Resolve daily entries without executing")
    plan_p.add_argument("--tasks", default=",".join(DEFAULT_DAILY_TASKS))
    plan_p.add_argument("--return-world", action="store_true", dest="return_world")
    plan_p.add_argument("--json", action="store_true", dest="as_json")
    plan_p.set_defaults(_handler=_handle_daily_plan)

    insp_p = verbs.add_parser("inspect", help="List catalog tasks and redline defaults")
    insp_p.add_argument("--json", action="store_true", dest="as_json")
    insp_p.set_defaults(_handler=_handle_daily_inspect)

    init_p = verbs.add_parser("init-profile", help="Write a starter daily profile JSON")
    init_p.add_argument("path", type=Path)
    init_p.add_argument("--overwrite", action="store_true")
    init_p.add_argument("--json", action="store_true", dest="as_json")
    init_p.set_defaults(_handler=_handle_daily_init_profile)


def register_minigame_command(subparsers: argparse._SubParsersAction[Any]) -> None:
    parser = subparsers.add_parser(
        "minigame",
        help="Run minigames with 0-Free-Time safe defaults",
        usage_line="maasp minigame <scarlet-gambit|coffeehouse> [flags]",
        command_groups=[
            (
                "MINIGAMES",
                [
                    ("scarlet-gambit", "Run Scarlet Gambit (skip rewards by default)"),
                    ("coffeehouse", "Run zero-OCR Coffeehouse (skip rewards by default)"),
                ],
            )
        ],
    )
    parser.set_defaults(_handler=lambda _a, p=parser: _show_help(p))
    verbs = parser.add_subparsers(dest="minigame_name", metavar="<minigame>")

    sg_p = verbs.add_parser("scarlet-gambit", help="Run Scarlet Gambit")
    sg_p.add_argument("--difficulty", type=int, choices=range(1, 9), default=1)
    sg_p.add_argument("--runs", type=int, default=1)
    sg_p.add_argument("--claim-rewards", action="store_true", dest="claim_rewards")
    sg_p.add_argument("--allow-free-time", action="store_true", dest="allow_free_time")
    add_exec_args(sg_p)
    sg_p.set_defaults(_handler=_handle_scarlet_gambit)

    cf_p = verbs.add_parser("coffeehouse", help="Run zero-OCR Coffeehouse")
    cf_p.add_argument("--stage", type=int, default=1)
    cf_p.add_argument("--runs", type=int, default=1)
    cf_p.add_argument("--claim-rewards", action="store_true", dest="claim_rewards")
    cf_p.add_argument("--allow-free-time", action="store_true", dest="allow_free_time")
    add_exec_args(cf_p)
    cf_p.set_defaults(_handler=_handle_coffeehouse)


def register_combat_command(subparsers: argparse._SubParsersAction[Any]) -> None:
    parser = subparsers.add_parser(
        "combat",
        help="Run bounded-arena Trials combat, zero-stamina Bounties, or Hilbert Hotel",
        usage_line="maasp combat <list|run|bounties|hilbert> [flags]",
        command_groups=[
            (
                "VERBS",
                [
                    ("list", "List 24 Trials stamina stages"),
                    ("run", "Run Trials combat (dry-run guarded unless --allow-stamina)"),
                    ("bounties", "Run zero-stamina Bounties (sub-nodes -> Big Bounty)"),
                    ("hilbert", "Run zero-stamina Hilbert Hotel enclosed roguelike"),
                ],
            )
        ],
    )
    parser.set_defaults(_handler=lambda _a, p=parser: _show_help(p))
    verbs = parser.add_subparsers(dest="combat_verb", metavar="<verb>")

    list_p = verbs.add_parser("list", help="List Trials stamina stages")
    list_p.add_argument("--category", default=None)
    list_p.add_argument("--json", action="store_true", dest="as_json")
    list_p.set_defaults(_handler=_handle_combat_list)

    run_p = verbs.add_parser("run", help="Run bounded-arena Trials combat")
    run_p.add_argument("--category", default="daily_prep")
    run_p.add_argument("--stage", default="fund_raising")
    run_p.add_argument("--max-runs", type=int, default=1, dest="max_runs")
    run_p.add_argument("--min-reserve", type=int, default=0, dest="min_reserve")
    run_p.add_argument("--reward-multiplier", type=int, choices=(1, 2), default=1, dest="reward_multiplier")
    run_p.add_argument("--main-dps-slot", type=int, choices=(0, 1, 2, 3, 4), default=0, dest="main_dps_slot")
    run_p.add_argument("--no-claim", action="store_true", dest="no_claim")
    run_p.add_argument("--allow-stamina", action="store_true", dest="allow_stamina")
    add_exec_args(run_p)
    run_p.set_defaults(_handler=_handle_combat_run)

    bnty_p = verbs.add_parser("bounties", help="Run zero-stamina daily Bounties")
    bnty_p.add_argument("--max-bounties", type=int, default=1, dest="max_bounties")
    bnty_p.add_argument("--max-small", type=int, default=2, dest="max_small")
    bnty_p.add_argument("--small-only", action="store_true", dest="small_only")
    bnty_p.add_argument("--main-dps-slot", type=int, choices=(0, 1, 2, 3, 4), default=0, dest="main_dps_slot")
    add_exec_args(bnty_p)
    bnty_p.set_defaults(_handler=_handle_combat_bounties)

    hlb_p = verbs.add_parser("hilbert", help="Run zero-stamina Hilbert Hotel enclosed roguelike")
    hlb_p.add_argument("--tier", type=int, choices=(1, 2, 3), default=1)
    hlb_p.add_argument("--difficulty", type=int, choices=(1, 2, 3, 4), default=1)
    hlb_p.add_argument("--max-rooms", type=int, default=1, dest="max_rooms")
    hlb_p.add_argument("--main-dps-slot", type=int, choices=(0, 1, 2, 3, 4), default=0, dest="main_dps_slot")
    add_exec_args(hlb_p)
    hlb_p.set_defaults(_handler=_handle_combat_hilbert)


def _show_help(parser: GroupedHelpParser | argparse.ArgumentParser) -> int:
    parser.print_help()
    return EXIT_OK


def _parse_task_list(raw: str) -> list[str]:
    return [item.strip() for item in raw.split(",") if item.strip()]


def _handle_daily_run(args: argparse.Namespace) -> int:
    if args.profile is not None:
        plan = load_daily_profile(args.profile, return_world_override=bool(args.return_world))
        merged_override: dict[str, Any] = {}
        entries: list[str] = []
        for step in plan.steps:
            entries.append(step.entry)
            merged_override.update(step.pipeline_override)
        return execute_entries("daily run", entries, args, pipeline_override=merged_override or None)
    entries = build_daily_entries(args.tasks, return_world=bool(args.return_world))
    return execute_entries("daily run", entries, args)


def _handle_daily_init_profile(args: argparse.Namespace) -> int:
    out = write_starter_profile(args.path, force=bool(args.overwrite))
    if args.as_json:
        return emit_json(True, "daily init-profile", {"path": str(out)})
    print(f"[maasp] wrote starter daily profile: {out}")
    return EXIT_OK


def _handle_daily_plan(args: argparse.Namespace) -> int:
    tasks = _parse_task_list(args.tasks)
    entries = build_daily_entries(args.tasks, return_world=bool(args.return_world))
    if args.as_json:
        return emit_json(True, "daily plan", {"tasks": tasks, "entries": entries})
    print(f"Daily plan ({len(entries)} entries): {' -> '.join(entries)}")
    return EXIT_OK


def _handle_daily_inspect(args: argparse.Namespace) -> int:
    data = {
        "groups": [
            {"name": g.name, "label": g.label, "default_expand": g.default_expand} for g in BUILTIN_GROUPS
        ],
        "tasks": [
            {
                "name": t.name,
                "group": t.group,
                "entry": t.entry,
                "default_check": t.default_check,
                "risk": t.risk,
            }
            for t in BUILTIN_TASKS
        ],
        "redline_defaults": REDLINE_OPTION_DEFAULTS,
    }
    if args.as_json:
        return emit_json(True, "daily inspect", data)
    print(f"{'Task':<18} {'Group':<8} {'Default':<8} {'Risk':<18} Entry")
    for t in BUILTIN_TASKS:
        print(f"{t.name:<18} {t.group:<8} {t.default_check!s:<8} {t.risk:<18} {t.entry}")
    return EXIT_OK


def _handle_scarlet_gambit(args: argparse.Namespace) -> int:
    if args.claim_rewards and not args.allow_free_time:
        return emit_error(
            "minigame scarlet-gambit",
            "Refusing to spend Free Time (空闲行程) without --allow-free-time.",
            as_json=bool(args.as_json),
            exit_code=EXIT_REDLINE,
        )
    override: dict[str, Any] = {
        "SG_Init": {
            "attach": {
                "difficulty": args.difficulty,
                "runs": args.runs,
                "claim_rewards": bool(args.claim_rewards),
            }
        }
    }
    return execute_entries(
        "minigame scarlet-gambit", ["SP_Run_ScarletGambit"], args, pipeline_override=override
    )


def _handle_coffeehouse(args: argparse.Namespace) -> int:
    if args.claim_rewards and not args.allow_free_time:
        return emit_error(
            "minigame coffeehouse",
            "Refusing to spend Free Time (空闲行程) without --allow-free-time.",
            as_json=bool(args.as_json),
            exit_code=EXIT_REDLINE,
        )
    override: dict[str, Any] = {
        "SP_Coffee_PlayMatch": {
            "attach": {
                "stage_index": max(0, int(args.stage) - 1),
                "runs": max(1, int(args.runs)),
                "claim_rewards": bool(args.claim_rewards),
            }
        }
    }
    return execute_entries("minigame coffeehouse", ["SP_Run_Coffeehouse"], args, pipeline_override=override)


def _handle_combat_list(args: argparse.Namespace) -> int:
    cat = load_stamina_catalog()
    stages = [
        {
            "id": s.id,
            "category": s.category_id,
            "name_zh": s.names.get("zh_cn", ""),
            "name_en": s.names.get("en_us", ""),
            "stamina_cost": s.stamina_cost,
        }
        for s in cat.stages
        if args.category is None or s.category_id == args.category
    ]
    if args.as_json:
        return emit_json(True, "combat list", {"count": len(stages), "stages": stages})
    for row in stages:
        print(f"{row['category']:<20} {row['id']:<26} cost={row['stamina_cost']} {row['name_zh']}")
    return EXIT_OK


def _handle_combat_run(args: argparse.Namespace) -> int:
    cat = load_stamina_catalog()
    try:
        stage_spec = cat.get_stage(args.stage)
    except KeyError as exc:
        return emit_error("combat run", str(exc), as_json=bool(args.as_json), exit_code=EXIT_USAGE)
    if stage_spec.category_id != args.category:
        return emit_error(
            "combat run",
            f"Stage {args.stage!r} belongs to category {stage_spec.category_id!r}, not {args.category!r}.",
            as_json=bool(args.as_json),
            exit_code=EXIT_USAGE,
        )
    if not args.dry_run and not args.allow_stamina and not args.no_claim:
        return emit_error(
            "combat run",
            "Refusing to spend stamina (精力) without --allow-stamina (or pass --dry-run / --no-claim).",
            as_json=bool(args.as_json),
            exit_code=EXIT_REDLINE,
        )
    claim_rewards = not bool(args.no_claim)
    enabled = bool((args.allow_stamina or args.no_claim) and not args.dry_run)
    override = build_combat_pipeline_override(
        cat,
        stage_spec,
        enabled=enabled,
        dry_run=bool(args.dry_run or not enabled),
        max_runs=args.max_runs,
        min_stamina_reserve=args.min_reserve,
        reward_multiplier=args.reward_multiplier,
        claim_rewards=claim_rewards,
        main_dps_slot=args.main_dps_slot,
    )
    return execute_entries("combat run", ["SP_ClaimStamina"], args, pipeline_override=override)


def _handle_combat_bounties(args: argparse.Namespace) -> int:
    scope = "small_only" if bool(args.small_only) else "all"
    override: dict[str, Any] = {
        "SP_Bounty_Run": {
            "attach": {
                "scope": scope,
                "max_bounties": max(1, int(args.max_bounties)),
                "max_small": max(1, int(args.max_small)),
                "main_dps_slot": int(args.main_dps_slot),
                "dry_run": bool(args.dry_run),
            }
        }
    }
    return execute_entries("combat bounties", ["SP_RunBounties"], args, pipeline_override=override)


def _handle_combat_hilbert(args: argparse.Namespace) -> int:
    override: dict[str, Any] = {
        "SP_Hilbert_Run": {
            "attach": {
                "tier": int(args.tier),
                "difficulty": int(args.difficulty),
                "max_rooms": max(1, min(12, int(args.max_rooms))),
                "main_dps_slot": int(args.main_dps_slot),
                "dry_run": bool(args.dry_run),
            }
        }
    }
    return execute_entries("combat hilbert", ["SP_RunHilbert"], args, pipeline_override=override)
