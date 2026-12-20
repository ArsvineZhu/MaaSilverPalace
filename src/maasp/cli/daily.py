from __future__ import annotations

import argparse
import json
import sys
import time
from pathlib import Path
from typing import Any

import cv2
import numpy as np
from maa.define import LoggingLevelEnum

from maasp.composition import create_runtime
from maasp.domains.combat import (
    CombatCategoryId,
    CombatConfig,
    StaminaCombatAction,
    load_stamina_catalog,
)
from maasp.domains.dailies import (
    DEFAULT_DAILY_TASKS,
    ResolvedDailyPlan,
    build_daily_entries,
    format_daily_tasks_table,
    list_daily_tasks,
    load_daily_profile,
    write_starter_profile,
)
from maasp.domains.minigames.coffeehouse import (
    CoffeehouseMatchAction,
    CoffeehouseMode,
    CoffeehouseSession,
    FastIngredientMatcher,
    load_coffeehouse_layout,
)
from maasp.domains.minigames.scarlet_gambit.analysis import analyze_image_offline
from maasp.domains.minigames.scarlet_gambit.recognizers.layout import (
    load_character_specs,
    resolve_character_spec,
)
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.platform.config import (
    DEFAULT_RESOURCE_DIR,
    DEFAULT_UNKNOWN_ITEMS_LOG,
    DEFAULT_USER_DIR,
    RuntimeConfig,
    daily_resource_overlays,
)
from maasp.platform.controller import (
    StaticImageController,
    WindowNotFoundError,
    create_win32_controller,
    find_game_window,
)
from maasp.platform.runtime import install_signal_cancel_handlers, restore_signal_handlers

from .common import (
    GroupedHelpParser,
    add_controller_args,
    add_pipeline_exec_args,
    controller_config_from_args,
    execute_pipeline_entries,
)


def register_daily_command(subparsers: argparse._SubParsersAction[Any]) -> None:
    daily_parser = subparsers.add_parser(
        "daily",
        help="Run zero-stamina daily claims and minigame routines",
        description=(
            "Run declarative zero-stamina daily claims "
            "(default: mail, estate, todo, pass; opt-in: events) "
            "or invoke a daily minigame subcommand."
        ),
        usage_line="maasp daily [flags]\n  maasp daily <subcommand> [flags]",
        command_groups=[
            (
                "SUBCOMMANDS",
                [
                    ("minigame", "Run or analyze daily minigames (sg, coffeehouse)"),
                    ("stamina", "List or run opt-in combat stamina trials (历练 / 精力)"),
                ],
            )
        ],
        examples=[
            "maasp daily --list",
            "maasp daily --init-profile config/daily_profile.json",
            "maasp daily --profile config/daily_profile.json --dry-run",
            "maasp daily --return-world --dry-run",
            "maasp daily stamina list",
            "maasp daily stamina run --category daily_prep --stage fund_raising --dry-run",
            "maasp daily minigame sg run --difficulty 1 --runs 1",
            "maasp daily minigame coffeehouse run --stage 1 --runs 1 --dry-run",
        ],
        learn_more="Use `maasp daily <minigame|stamina> --help` to inspect subcommands.",
    )
    daily_parser.add_argument(
        "--tasks",
        default=",".join(DEFAULT_DAILY_TASKS),
        help=(
            "Comma-separated daily tasks: mail,estate,todo,pass (opt-in: events) "
            "or explicit SP_* node names (default: mail,estate,todo,pass)."
        ),
    )
    daily_parser.add_argument(
        "--profile",
        type=Path,
        default=None,
        help="Path to a reorderable daily profile JSON file (overrides --tasks with exact task order & sub-options).",
    )
    daily_parser.add_argument(
        "--init-profile",
        type=Path,
        default=None,
        dest="init_profile",
        help="Generate a starter reorderable daily profile JSON file at the given path and exit.",
    )
    daily_parser.add_argument(
        "--preset",
        default="ZeroStaminaDaily",
        help="Preset name from assets/interface.json used with --init-profile (default: ZeroStaminaDaily).",
    )
    daily_parser.add_argument(
        "--force",
        action="store_true",
        help="Overwrite an existing profile file when using --init-profile.",
    )
    daily_parser.add_argument(
        "--return-world",
        action="store_true",
        help="Return to /world/idle (SP_EnsureMainWorld) after finishing daily tasks.",
    )
    daily_parser.add_argument(
        "--list",
        action="store_true",
        dest="list_tasks",
        help="List available zero-stamina daily tasks and safety metadata.",
    )
    daily_parser.add_argument(
        "--json",
        action="store_true",
        dest="as_json",
        help="Emit machine-readable JSON output for --list or run results.",
    )
    add_pipeline_exec_args(daily_parser)
    daily_parser.set_defaults(_handler=handle_daily)

    daily_sub = daily_parser.add_subparsers(dest="daily_subcommand", required=False, metavar="<subcommand>")

    minigame_parser = daily_sub.add_parser(
        "minigame",
        help="Run or analyze daily minigames",
        description="Daily minigame automation subtrees mounted under SilverPalace.",
        usage_line="maasp daily minigame <minigame> <command> [flags]",
        command_groups=[
            (
                "MINIGAMES",
                [
                    ("sg", "Scarlet Gambit (红藤秘弈) card roguelite automation"),
                    ("coffeehouse", "Coffeehouse (咖啡工坊) zero-OCR fast-loop automation"),
                ],
            )
        ],
        examples=[
            "maasp daily minigame sg run --difficulty 1 --runs 1 --dry-run",
            "maasp daily minigame sg analyze docs/captures/06_match_board.png --json",
            "maasp daily minigame coffeehouse run --stage 1 --runs 1 --dry-run",
            "maasp daily minigame coffeehouse analyze docs/captures/coffeehouse/12_coffeehouse_lobby.png --json",
        ],
        learn_more="Use `maasp daily minigame <sg|coffeehouse> --help` for commands.",
    )
    minigame_parser.set_defaults(_handler=lambda _args, p=minigame_parser: _print_help(p))
    minigame_sub = minigame_parser.add_subparsers(dest="minigame", required=False, metavar="<minigame>")

    sg_parser = minigame_sub.add_parser(
        "sg",
        help="Scarlet Gambit (红藤秘弈) automation & offline analysis",
        description="Automate or analyze the Scarlet Gambit minigame (0 Free Time by default).",
        usage_line="maasp daily minigame sg <command> [flags]",
        command_groups=[
            (
                "COMMANDS",
                [
                    ("run", "Run Scarlet Gambit automation against SilverPalace"),
                    ("analyze", "Run offline recognition & solver on a 1280x720 screenshot"),
                ],
            )
        ],
        examples=[
            "maasp daily minigame sg run --difficulty 1 --runs 1 --dry-run",
            "maasp daily minigame sg run --character 05_argos --difficulty 5 --finale-mode finale",
            "maasp daily minigame sg analyze docs/captures/06_match_board.png --json",
        ],
    )
    sg_parser.set_defaults(_handler=lambda _args, p=sg_parser: _print_help(p))
    sg_sub = sg_parser.add_subparsers(dest="sg_command", required=False, metavar="<command>")

    sg_run = sg_sub.add_parser(
        "run",
        help="Run Scarlet Gambit automation against SilverPalace",
        description="Run the Scarlet Gambit MaaFramework Tasker pipeline (0 Free Time by default).",
    )
    add_controller_args(sg_run)
    sg_run.add_argument(
        "--entry",
        default="SG_Entry",
        help="Pipeline entry node name (default: SG_Entry).",
    )
    sg_run.add_argument(
        "--character",
        default=None,
        help="Target character 1..6, canonical id (e.g. 05_argos), or name (default: active lobby character).",
    )
    sg_run.add_argument(
        "--difficulty",
        type=int,
        choices=range(1, 9),
        default=1,
        help="Scarlet Gambit difficulty I..VIII as 1..8 (default: 1).",
    )
    sg_run.add_argument(
        "--runs",
        type=int,
        default=1,
        help="Number of complete runs to execute before stopping at Lobby (default: 1).",
    )
    sg_run.add_argument(
        "--finale-mode",
        choices=("tally", "finale", "auto"),
        default="auto",
        help="Scarlet Finale policy: tally, finale, or auto (finale when --claim-rewards is set, else tally).",
    )
    sg_run.add_argument(
        "--claim-rewards",
        action="store_true",
        help="Spend Free Time to claim Contention rewards (default: Skip and Exit for 0 Free Time).",
    )
    sg_run.add_argument(
        "--dry-run",
        action="store_true",
        help="Validate configuration, resource bundle, and entry node offline without touching the game.",
    )
    sg_run.add_argument(
        "--reorder-informants",
        action="store_true",
        help="Enable Seize drag-reordering of Informants when suboptimal order is detected.",
    )
    sg_run.add_argument(
        "--locale",
        choices=("en_us", "zh_cn"),
        default=None,
        help="Preferred OCR locale priority (both en_us and zh_cn are always matched).",
    )
    sg_run.add_argument(
        "--unknown-log",
        type=Path,
        default=DEFAULT_UNKNOWN_ITEMS_LOG,
        help="JSONL path for auto-discovering uncataloged shop items (default: logs/unknown_items.jsonl).",
    )
    sg_run.add_argument(
        "--ep",
        choices=("auto", "cpu", "directml", "webgpu"),
        default="auto",
        help="Inference execution provider for OCR/NN models (default: auto).",
    )
    sg_run.add_argument(
        "--telemetry-out",
        type=Path,
        default=None,
        help="Optional JSON file path to save per-step run telemetry summary.",
    )
    sg_run.add_argument(
        "--resource",
        type=Path,
        default=DEFAULT_RESOURCE_DIR,
        help="Path to MaaFramework resource bundle directory.",
    )
    sg_run.add_argument(
        "--user-dir",
        type=Path,
        default=DEFAULT_USER_DIR,
        help="Path for MaaFramework config/ and debug/ output.",
    )
    sg_run.add_argument(
        "--debug",
        action="store_true",
        help="Enable MaaFramework debug mode and draw saving.",
    )
    sg_run.set_defaults(_handler=handle_sg_run)

    sg_analyze = sg_sub.add_parser(
        "analyze",
        help="Run offline recognition & solver on a 1280x720 screenshot",
        description="Run SGStateClassifier, board/shop reader, and solver offline on a 1280x720 PNG screenshot.",
    )
    sg_analyze.add_argument(
        "image_path",
        type=Path,
        metavar="image",
        help="Path to a 1280x720 PNG screenshot.",
    )
    sg_analyze.add_argument(
        "--json",
        action="store_true",
        dest="as_json",
        help="Emit machine-readable JSON report.",
    )
    sg_analyze.add_argument(
        "--locale",
        choices=("en_us", "zh_cn"),
        default=None,
        help="Preferred OCR locale priority (en_us or zh_cn).",
    )
    sg_analyze.add_argument(
        "--ep",
        choices=("auto", "cpu", "directml", "webgpu"),
        default="cpu",
        help="Inference execution provider (default: cpu).",
    )
    sg_analyze.add_argument(
        "--resource",
        type=Path,
        default=DEFAULT_RESOURCE_DIR,
        help="Path to MaaFramework resource bundle directory.",
    )
    sg_analyze.add_argument(
        "--user-dir",
        type=Path,
        default=DEFAULT_USER_DIR,
        help="Path for MaaFramework config/ and debug/ output.",
    )
    sg_analyze.set_defaults(_handler=handle_sg_analyze)

    cf_parser = minigame_sub.add_parser(
        "coffeehouse",
        aliases=["cf"],
        help="Coffeehouse (咖啡工坊) zero-OCR automation & offline analysis",
        description="Automate or analyze the Coffeehouse minigame (0 Free Time by default).",
        usage_line="maasp daily minigame coffeehouse <command> [flags]",
        command_groups=[
            (
                "COMMANDS",
                [
                    ("run", "Run Coffeehouse automation against SilverPalace"),
                    ("analyze", "Run zero-OCR offline analysis on a 1280x720 screenshot"),
                ],
            )
        ],
        examples=[
            "maasp daily minigame coffeehouse run --stage 1 --runs 1 --dry-run",
            "maasp daily minigame coffeehouse run --stage 1 --runs 1",
            "maasp daily minigame coffeehouse analyze docs/captures/coffeehouse/12_coffeehouse_lobby.png --json",
        ],
    )
    cf_parser.set_defaults(_handler=lambda _args, p=cf_parser: _print_help(p))
    cf_sub = cf_parser.add_subparsers(dest="cf_command", required=False, metavar="<command>")

    cf_run = cf_sub.add_parser(
        "run",
        help="Run Coffeehouse automation against SilverPalace",
        description="Run the Coffeehouse SP_Run_Coffeehouse pipeline (0 Free Time by default).",
    )
    add_controller_args(cf_run)
    cf_run.add_argument(
        "--entry",
        default="SP_Run_Coffeehouse",
        help="Pipeline entry node name (default: SP_Run_Coffeehouse).",
    )
    cf_run.add_argument(
        "--stage",
        type=int,
        choices=range(1, 8),
        default=1,
        help="Daily Business stage 1..7 (default: 1).",
    )
    cf_run.add_argument(
        "--runs",
        type=int,
        default=1,
        help="Number of Coffeehouse runs to execute (default: 1).",
    )
    cf_run.add_argument(
        "--mode",
        choices=("daily", "peak", "fast_farm"),
        default="daily",
        help="Coffeehouse mode (default: daily).",
    )
    cf_run.add_argument(
        "--claim-rewards",
        action="store_true",
        help="Spend Free Time to claim rewards on settlement (default: Skip & Exit for 0 Free Time).",
    )
    cf_run.add_argument(
        "--no-auto-navigate",
        action="store_true",
        help="Skip auto-entering from Main World and auto-exiting back to /world/idle.",
    )
    cf_run.add_argument(
        "--dry-run",
        action="store_true",
        help="Validate configuration, resource bundle, and entry node offline without touching the game.",
    )
    cf_run.add_argument(
        "--ep",
        choices=("auto", "cpu", "directml", "webgpu"),
        default="auto",
        help="Inference execution provider for entry OCR navigation (default: auto).",
    )
    cf_run.add_argument(
        "--telemetry-out",
        type=Path,
        default=None,
        help="Optional JSON file path to save run telemetry summary.",
    )
    cf_run.add_argument(
        "--resource",
        type=Path,
        default=DEFAULT_RESOURCE_DIR,
        help="Path to MaaFramework resource bundle directory.",
    )
    cf_run.add_argument(
        "--user-dir",
        type=Path,
        default=DEFAULT_USER_DIR,
        help="Path for MaaFramework config/ and debug/ output.",
    )
    cf_run.add_argument(
        "--debug",
        action="store_true",
        help="Enable MaaFramework debug mode and draw saving.",
    )
    cf_run.set_defaults(_handler=handle_coffeehouse_run)

    cf_analyze = cf_sub.add_parser(
        "analyze",
        help="Run zero-OCR offline analysis on a 1280x720 Coffeehouse screenshot",
        description="Analyze a 1280x720 Coffeehouse lobby, in-match, or settlement screenshot offline (<5ms).",
    )
    cf_analyze.add_argument(
        "image_path",
        type=Path,
        metavar="image",
        help="Path to a 1280x720 PNG screenshot.",
    )
    cf_analyze.add_argument(
        "--json",
        action="store_true",
        dest="as_json",
        help="Emit machine-readable JSON report.",
    )
    cf_analyze.set_defaults(_handler=handle_coffeehouse_analyze)

    stamina_parser = daily_sub.add_parser(
        "stamina",
        help="List or run opt-in combat stamina trials (历练 / 精力)",
        description=(
            "Inspect the 24-stage 历练 combat stamina catalog or run bounded-arena 3D combat "
            "with SettingsGuard + Simplified Mode (0-stamina safe by default; live runs require --allow-spend-stamina)."
        ),
        usage_line="maasp daily stamina <command> [flags]",
        command_groups=[
            (
                "COMMANDS",
                [
                    ("list", "List all 24 stamina stages from resource/data/stamina_stages.json"),
                    ("run", "Validate or run opt-in combat stamina trials against SilverPalace"),
                ],
            )
        ],
        examples=[
            "maasp daily stamina list",
            "maasp daily stamina list --category equipment_prep",
            "maasp daily stamina run --category daily_prep --stage fund_raising --max-runs 2 --min-reserve 30 --dry-run",
            "maasp daily stamina run --category daily_prep --stage fund_raising --allow-spend-stamina",
        ],
    )
    stamina_parser.set_defaults(_handler=lambda _args, p=stamina_parser: _print_help(p))
    stamina_sub = stamina_parser.add_subparsers(dest="stamina_command", required=False, metavar="<command>")

    stamina_list = stamina_sub.add_parser(
        "list",
        help="List all 24 stamina stages from resource/data/stamina_stages.json",
        description="Display all 历练 combat stamina stages, categories, costs, weekly limits, and drop tags.",
    )
    stamina_list.add_argument(
        "--category",
        default=None,
        help="Optional category filter (daily_prep, potential_explore, equipment_prep, skill_accum, major_case_review).",
    )
    stamina_list.add_argument(
        "--json",
        action="store_true",
        dest="as_json",
        help="Emit machine-readable JSON output.",
    )
    stamina_list.set_defaults(_handler=handle_stamina_list)

    stamina_run = stamina_sub.add_parser(
        "run",
        help="Validate or run opt-in combat stamina trials against SilverPalace",
        description=(
            "Run bounded-arena 3D combat stamina trials (SP_ClaimStamina -> SP_StaminaCombatRun). "
            "Live execution strictly requires --allow-spend-stamina."
        ),
    )
    add_controller_args(stamina_run)
    stamina_run.add_argument(
        "--entry",
        default="SP_ClaimStamina",
        help="Pipeline entry node name (default: SP_ClaimStamina).",
    )
    stamina_run.add_argument(
        "--category",
        default=CombatCategoryId.DAILY_PREP.value,
        help="Stamina trial category ID or name (default: daily_prep).",
    )
    stamina_run.add_argument(
        "--stage",
        default="auto",
        help="Target stage canonical ID, localized name, or 'auto' for category default (default: auto).",
    )
    stamina_run.add_argument(
        "--max-runs",
        type=int,
        default=1,
        help="Maximum number of stage clears per invocation (default: 1).",
    )
    stamina_run.add_argument(
        "--min-reserve",
        type=int,
        default=0,
        help="Minimum natural stamina to keep unspent after each clear (default: 0).",
    )
    stamina_run.add_argument(
        "--settings-guard",
        choices=("auto_restore", "apply_only", "off"),
        default="auto_restore",
        help="SettingsGuard policy: auto_restore (default), apply_only, or off.",
    )
    stamina_run.add_argument(
        "--allow-spend-stamina",
        action="store_true",
        help="Explicitly authorize spending natural combat stamina (精力) during live execution.",
    )
    stamina_run.add_argument(
        "--dry-run",
        action="store_true",
        help="Validate stage catalog, pipeline nodes, and overrides offline without touching the game.",
    )
    stamina_run.add_argument(
        "--json",
        action="store_true",
        dest="as_json",
        help="Emit machine-readable JSON output.",
    )
    stamina_run.add_argument(
        "--ep",
        choices=("auto", "cpu", "directml", "webgpu"),
        default="auto",
        help="Inference execution provider for OCR models (default: auto).",
    )
    stamina_run.add_argument(
        "--telemetry-out",
        type=Path,
        default=None,
        help="Optional JSON file path to save run telemetry summary.",
    )
    stamina_run.add_argument(
        "--resource",
        type=Path,
        default=DEFAULT_RESOURCE_DIR,
        help="Path to MaaFramework resource bundle directory.",
    )
    stamina_run.add_argument(
        "--user-dir",
        type=Path,
        default=DEFAULT_USER_DIR,
        help="Path for MaaFramework config/ and debug/ output.",
    )
    stamina_run.add_argument(
        "--debug",
        action="store_true",
        help="Enable MaaFramework debug mode and draw saving.",
    )
    stamina_run.set_defaults(_handler=handle_stamina_run)


def _print_help(parser: GroupedHelpParser | argparse.ArgumentParser) -> int:
    parser.print_help()
    return 0


def _execute_daily_plan(
    plan: ResolvedDailyPlan,
    *,
    args: argparse.Namespace,
    as_json: bool = False,
) -> int:
    """Execute a compiled reorderable Daily Profile with per-step pipeline overrides."""
    overlays = daily_resource_overlays()
    runtime_cfg = RuntimeConfig(
        resource_dir=args.resource,
        resource_overlays=overlays,
        user_dir=args.user_dir,
        inference_provider=args.ep,
        debug_mode=args.debug,
        save_draw=args.debug,
        stdout_level=LoggingLevelEnum.Info if args.debug else LoggingLevelEnum.Error,
    )
    session = RunSession(
        dry_run=args.dry_run,
        resource_dir=args.resource,
    )

    if args.dry_run:
        dummy_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
        ctrl = StaticImageController(dummy_frame)
        with create_runtime(ctrl, runtime_cfg, session=session) as runtime:
            assert runtime.resource is not None
            loaded_nodes = set(runtime.resource.node_list)
            missing_entries: list[str] = []
            missing_overrides: list[str] = []
            for step in plan.steps:
                if step.entry not in loaded_nodes:
                    missing_entries.append(step.entry)
                for node_name in step.pipeline_override:
                    if node_name not in loaded_nodes:
                        missing_overrides.append(f"{step.task_name}:{node_name}")

            ok = not missing_entries and not missing_overrides
            if as_json:
                print(
                    json.dumps(
                        {
                            "dry_run": True,
                            "ok": ok,
                            "profile": plan.name,
                            "entries": [s.entry for s in plan.steps],
                            "steps": [s.to_dict() for s in plan.steps],
                            "loaded_nodes": len(loaded_nodes),
                            "missing": missing_entries,
                            "missing_overrides": missing_overrides,
                        },
                        indent=2,
                        ensure_ascii=False,
                    )
                )
            elif not ok:
                if missing_entries:
                    print(f"Missing pipeline entry node(s): {missing_entries}", file=sys.stderr)
                if missing_overrides:
                    print(f"Missing pipeline override node(s): {missing_overrides}", file=sys.stderr)
            else:
                order_str = " -> ".join(f"{s.task_name}({s.entry})" for s in plan.steps)
                print(
                    f"Dry-run validated profile {plan.name!r} ({len(plan.steps)} step(s), "
                    f"{len(loaded_nodes)} loaded nodes): {order_str}"
                )
        return 0 if ok else 1

    ctrl_cfg = controller_config_from_args(args)
    try:
        win = find_game_window(ctrl_cfg)
        controller = create_win32_controller(win, config=ctrl_cfg, connect=True)
    except WindowNotFoundError as exc:
        print(str(exc), file=sys.stderr)
        return 1

    session.win32_hwnd = win.hwnd
    all_ok = True
    results: list[dict[str, Any]] = []
    with create_runtime(controller, runtime_cfg, session=session) as runtime:
        assert runtime.resource is not None
        loaded_nodes = set(runtime.resource.node_list)
        missing = [s.entry for s in plan.steps if s.entry not in loaded_nodes]
        if missing:
            print(f"Missing pipeline entry node(s): {missing}", file=sys.stderr)
            return 1

        prev_signals = install_signal_cancel_handlers(runtime)
        try:
            for step in plan.steps:
                t0 = time.perf_counter()
                override = step.pipeline_override or None
                detail = runtime.run_task(step.entry, pipeline_override=override)
                elapsed_ms = (time.perf_counter() - t0) * 1000.0
                succeeded = bool(detail and detail.status.succeeded)
                node_count = len(detail.node_id_list) if detail else 0
                session.telemetry.record_action(elapsed_ms, nodes=node_count)
                session.log(
                    f"Profile step {step.task_name} ({step.entry}) finished: "
                    f"succeeded={succeeded}, nodes={node_count}"
                )
                results.append(
                    {
                        "task_name": step.task_name,
                        "entry": step.entry,
                        "options": step.options,
                        "succeeded": succeeded,
                        "nodes": node_count,
                        "elapsed_s": round(elapsed_ms / 1000.0, 3),
                    }
                )
                if not as_json:
                    print(
                        f"[maasp] {step.task_name} ({step.entry}): succeeded={succeeded}, "
                        f"nodes={node_count}, elapsed={elapsed_ms / 1000.0:.2f}s"
                    )
                if not succeeded:
                    all_ok = False
                    break
        finally:
            restore_signal_handlers(prev_signals)

    session.telemetry.mark_finished()
    if args.telemetry_out is not None:
        out_path = session.telemetry.save_json(args.telemetry_out)
        if not as_json:
            print(f"Saved telemetry JSON to {out_path}")

    if as_json:
        print(
            json.dumps(
                {
                    "dry_run": False,
                    "ok": all_ok,
                    "profile": plan.name,
                    "results": results,
                    "telemetry": session.telemetry.to_dict(),
                },
                indent=2,
                ensure_ascii=False,
            )
        )
    else:
        print(session.telemetry.format_console_summary())
    return 0 if all_ok else 1


def handle_daily(args: argparse.Namespace) -> int:
    if args.init_profile is not None:
        try:
            written = write_starter_profile(
                args.init_profile,
                preset_name=args.preset,
                force=bool(args.force),
            )
        except (FileExistsError, FileNotFoundError, ValueError) as exc:
            print(str(exc), file=sys.stderr)
            return 2
        if args.as_json:
            print(
                json.dumps(
                    {
                        "ok": True,
                        "path": str(written),
                        "preset": args.preset,
                    },
                    indent=2,
                    ensure_ascii=False,
                )
            )
        else:
            print(f"Initialized daily profile ({args.preset}) at {written}")
        return 0

    if args.list_tasks:
        if args.as_json:
            print(json.dumps(list_daily_tasks(), indent=2, ensure_ascii=False))
        else:
            print(format_daily_tasks_table())
        return 0

    if args.profile is not None:
        try:
            plan = load_daily_profile(
                args.profile,
                return_world_override=True if args.return_world else None,
            )
        except (FileNotFoundError, ValueError) as exc:
            print(str(exc), file=sys.stderr)
            return 2
        return _execute_daily_plan(plan, args=args, as_json=bool(args.as_json))

    try:
        entries = build_daily_entries(args.tasks, return_world=args.return_world)
    except ValueError as exc:
        print(str(exc), file=sys.stderr)
        return 2
    return execute_pipeline_entries(entries, args=args, as_json=bool(args.as_json))


def handle_sg_run(args: argparse.Namespace) -> int:
    if args.character and args.character.strip().lower() != "auto":
        spec = resolve_character_spec(args.character, load_character_specs(args.resource))
        if spec is None:
            print(f"Unknown Scarlet Gambit character {args.character!r}.", file=sys.stderr)
            return 2

    runtime_cfg = RuntimeConfig(
        resource_dir=args.resource,
        user_dir=args.user_dir,
        inference_provider=args.ep,
        debug_mode=args.debug,
        save_draw=args.debug,
        stdout_level=LoggingLevelEnum.Info if args.debug else LoggingLevelEnum.Error,
    )
    session = RunSession(
        difficulty=args.difficulty,
        character=args.character,
        target_runs=max(1, args.runs),
        finale_mode=args.finale_mode,
        claim_rewards=args.claim_rewards,
        dry_run=args.dry_run,
        enable_informant_reorder=args.reorder_informants,
        locale=args.locale,
        resource_dir=args.resource,
        unknown_items_log_path=args.unknown_log,
    )

    if args.dry_run:
        dummy_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
        ctrl = StaticImageController(dummy_frame)
        with create_runtime(ctrl, runtime_cfg, session=session) as runtime:
            assert runtime.resource is not None
            loaded_nodes = set(runtime.resource.node_list)
            if args.entry not in loaded_nodes:
                print(f"Missing pipeline entry node: {args.entry!r}", file=sys.stderr)
                return 1
            print(
                f"Dry-run validated Scarlet Gambit entry {args.entry!r} "
                f"(difficulty={session.difficulty}, character={session.character_id or 'auto'}, "
                f"runs={session.target_runs}, finale_mode={session.finale_mode}, "
                f"claim_rewards={session.claim_rewards}, nodes={len(loaded_nodes)})"
            )
        return 0

    ctrl_cfg = controller_config_from_args(args)
    try:
        win = find_game_window(ctrl_cfg)
        controller = create_win32_controller(win, config=ctrl_cfg, connect=True)
    except WindowNotFoundError as exc:
        print(str(exc), file=sys.stderr)
        return 1

    session.win32_hwnd = win.hwnd
    with create_runtime(controller, runtime_cfg, session=session) as runtime:
        prev_signals = install_signal_cancel_handlers(runtime)
        try:
            detail = runtime.run_task(args.entry)
        finally:
            restore_signal_handlers(prev_signals)

    for line in session.event_log:
        print(f"[maasp:sg] {line}")

    print(session.telemetry.format_console_summary())
    if args.telemetry_out is not None:
        out_path = session.telemetry.save_json(args.telemetry_out)
        print(f"Saved telemetry JSON to {out_path}")

    if detail is None:
        print(f"Task {args.entry!r} returned no detail.", file=sys.stderr)
        return 1

    print(
        f"Task {detail.entry!r} finished: succeeded={detail.status.succeeded}, "
        f"cancelled={detail.status.cancelled}, runs={session.completed_runs}/{session.target_runs}, "
        f"nodes={len(detail.node_id_list)}"
    )
    return 0 if detail.status.succeeded else 1


def handle_sg_analyze(args: argparse.Namespace) -> int:
    try:
        report = analyze_image_offline(
            args.image_path,
            resource_dir=args.resource,
            user_dir=args.user_dir,
            inference_provider=args.ep,
            locale=args.locale,
        )
    except FileNotFoundError as exc:
        print(str(exc), file=sys.stderr)
        return 1

    if args.as_json:
        print(json.dumps(report, indent=2, ensure_ascii=False))
        return 0

    st = report["state"]
    print(f"Image: {report['image']} ({report['shape'][0]}x{report['shape'][1]})")
    print(
        f"State: {st.get('state')} (animating={st.get('animating', False)}, "
        f"anchors={st.get('matched_anchors', [])})"
    )

    if "lobby_character" in report:
        lc = report["lobby_character"]
        print(f"Lobby Character: {lc['id']} (#{lc.get('deck_number')})")

    if "board" in report:
        b = report["board"]
        hand_str = ", ".join(
            f"[{c['slot_index']}]{c['rank'] or '?'}-{c['suit'] or '?'}"
            + ("*" if c["selected"] else "")
            + (f"({c['insignia']})" if c["insignia"] != "none" else "")
            for c in b.get("hand", [])
        )
        print(
            f"HUD: Round {b.get('round_num')}/{b.get('total_rounds')} "
            f"{'(Scarlet Finale) ' if b.get('is_scarlet_finale') else ''}| "
            f"Score {b.get('current_score')}/{b.get('target_score')} | "
            f"Play({b.get('plays_left')}) Discard({b.get('discards_left')}) | "
            f"Info={b.get('insider_info')} | "
            f"Informants={b.get('informants_count')}/{b.get('informants_max')}"
        )
        print(f"Hand ({b.get('hand_count')}/{b.get('hand_capacity')}): {hand_str}")

    if "shop" in report:
        s = report["shop"]
        print(
            f"Shop: Info={s.get('insider_info')} | Reroll={s.get('reroll_cost')} | "
            f"Informants={s.get('informants_count')}/{s.get('informants_max')} | "
            f"WaxSeals={s.get('wax_seals_count')}/{s.get('wax_seals_max')}"
        )
        for it in s.get("items", []):
            if it["sold"]:
                print(f"  [{it['slot_index']}] ({it['kind']}) SOLD")
            else:
                ed = f" [{it['edition']}]" if it["edition"] != "none" else ""
                cid = f" <{it['catalog_id']}>" if it.get("catalog_id") else ""
                print(
                    f"  [{it['slot_index']}] ({it['kind']}) {it['name']}{cid}{ed} "
                    f"price={it['price']} | {it['description']}"
                )

    if "decision" in report:
        d = report["decision"]
        print(f"Solver Decision: {json.dumps(d, ensure_ascii=False)}")
    return 0


def handle_coffeehouse_run(args: argparse.Namespace) -> int:
    overlays = daily_resource_overlays()
    runtime_cfg = RuntimeConfig(
        resource_dir=args.resource,
        resource_overlays=overlays,
        user_dir=args.user_dir,
        inference_provider=args.ep,
        debug_mode=args.debug,
        save_draw=args.debug,
        stdout_level=LoggingLevelEnum.Info if args.debug else LoggingLevelEnum.Error,
    )
    cf_session = CoffeehouseSession(
        mode=CoffeehouseMode(args.mode),
        stage_index=max(0, min(6, int(args.stage) - 1)),
        target_runs=max(0, int(args.runs)),
        claim_rewards=bool(args.claim_rewards),
        dry_run=bool(args.dry_run),
    )
    pipeline_override: dict[str, Any] = {
        "SP_Coffee_PlayMatch": {
            "attach": {
                "mode": cf_session.mode.value,
                "stage_index": cf_session.stage_index,
                "runs": cf_session.target_runs,
                "claim_rewards": cf_session.claim_rewards,
                "dry_run": cf_session.dry_run,
            }
        }
    }
    if args.no_auto_navigate:
        pipeline_override["SP_RunCoffee_AutoEnter"] = {"enabled": False}
        pipeline_override["SP_RunCoffee_PostExit"] = {"enabled": False}

    if args.dry_run:
        dummy_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
        ctrl = StaticImageController(dummy_frame)
        with create_runtime(
            ctrl,
            runtime_cfg,
            actions={CoffeehouseMatchAction.NAME: CoffeehouseMatchAction(session=cf_session)},
        ) as runtime:
            assert runtime.resource is not None
            loaded_nodes = set(runtime.resource.node_list)
            if args.entry not in loaded_nodes:
                print(f"Missing pipeline entry node: {args.entry!r}", file=sys.stderr)
                return 1
            print(
                f"Dry-run validated Coffeehouse entry {args.entry!r} "
                f"(mode={cf_session.mode.value}, stage={cf_session.stage_index + 1}, "
                f"runs={cf_session.target_runs}, claim_rewards={cf_session.claim_rewards}, "
                f"auto_navigate={not args.no_auto_navigate}, nodes={len(loaded_nodes)})"
            )
        return 0

    ctrl_cfg = controller_config_from_args(args)
    try:
        win = find_game_window(ctrl_cfg)
        controller = create_win32_controller(win, config=ctrl_cfg, connect=True)
    except WindowNotFoundError as exc:
        print(str(exc), file=sys.stderr)
        return 1

    action = CoffeehouseMatchAction(session=cf_session)
    with create_runtime(
        controller,
        runtime_cfg,
        actions={CoffeehouseMatchAction.NAME: action},
    ) as runtime:
        prev_signals = install_signal_cancel_handlers(runtime)
        try:
            detail = runtime.run_task(args.entry, pipeline_override=pipeline_override)
        finally:
            restore_signal_handlers(prev_signals)

    for line in cf_session.logs:
        print(f"[maasp:coffeehouse] {line}")

    print(cf_session.telemetry.format_console_summary())
    if args.telemetry_out is not None:
        out_path = cf_session.telemetry.save_json(args.telemetry_out)
        print(f"Saved telemetry JSON to {out_path}")

    if detail is None:
        print(f"Task {args.entry!r} returned no detail.", file=sys.stderr)
        return 1

    print(
        f"Task {detail.entry!r} finished: succeeded={detail.status.succeeded}, "
        f"runs={cf_session.completed_runs}/{cf_session.target_runs}, "
        f"rewards_claimed={cf_session.rewards_claimed}, nodes={len(detail.node_id_list)}"
    )
    return 0 if detail.status.succeeded else 1


def handle_coffeehouse_analyze(args: argparse.Namespace) -> int:
    img_path: Path = args.image_path
    if not img_path.is_file():
        print(f"Image not found: {img_path}", file=sys.stderr)
        return 1
    img = cv2.imread(str(img_path))
    if img is None:
        print(f"Failed to decode image: {img_path}", file=sys.stderr)
        return 1

    layout = load_coffeehouse_layout()
    matcher = FastIngredientMatcher(layout)
    step = matcher.detect_match_step(img)
    is_settlement = matcher.is_settlement_screen(img)
    report: dict[str, Any] = {
        "image": str(img_path),
        "shape": [int(img.shape[1]), int(img.shape[0])],
        "is_settlement": is_settlement,
        "match_step": step.value if step is not None else None,
    }
    if step is not None:
        res = matcher.match_order_self_template(img, step)
        selected = matcher.detect_selected_tiles(img, step)
        report["order_match"] = {
            "required_tiles": list(res.required_tiles),
            "matched_slots": res.matched_slots,
            "slot_scores": res.slot_scores,
            "selected_tiles": selected,
            "next_active": matcher.is_next_button_active(img),
            "elapsed_ms": round(res.elapsed_ms, 3),
            "method": res.method,
        }
    elif is_settlement:
        report["cost_insufficient_red"] = matcher.is_reward_cost_insufficient(img)
    else:
        stages = matcher.read_lobby_stages(img)
        report["lobby_stages"] = [
            {
                "index": s.index,
                "stage_id": s.stage_id,
                "name_zh": s.name_zh,
                "unlocked": s.unlocked,
                "stars": s.stars,
                "selected": s.selected,
            }
            for s in stages
        ]

    if args.as_json:
        print(json.dumps(report, indent=2, ensure_ascii=False))
    else:
        print(json.dumps(report, ensure_ascii=False))
    return 0


_STAMINA_CATEGORY_NODES: dict[str, str] = {
    CombatCategoryId.DAILY_PREP.value: "SP_Stamina_Cat_DailyPrep",
    CombatCategoryId.POTENTIAL_EXPLORE.value: "SP_Stamina_Cat_PotentialExplore",
    CombatCategoryId.EQUIPMENT_PREP.value: "SP_Stamina_Cat_EquipmentPrep",
    CombatCategoryId.SKILL_ACCUM.value: "SP_Stamina_Cat_SkillAccum",
    CombatCategoryId.MAJOR_CASE_REVIEW.value: "SP_Stamina_Cat_MajorCaseReview",
}


def handle_stamina_list(args: argparse.Namespace) -> int:
    catalog = load_stamina_catalog()
    try:
        stages = catalog.list_stages(args.category)
    except KeyError as exc:
        print(str(exc), file=sys.stderr)
        return 2

    if args.as_json:
        payload = {
            "count": len(stages),
            "category_filter": args.category,
            "stages": [
                {
                    "id": st.id,
                    "category_id": st.category_id,
                    "name_zh": st.display_name("zh_cn"),
                    "stamina_cost": st.stamina_cost,
                    "weekly_reward_limit": st.weekly_reward_limit,
                    "entry_route": st.entry_route.value,
                    "drop_tags": list(st.drop_tags),
                }
                for st in stages
            ],
        }
        print(json.dumps(payload, indent=2, ensure_ascii=False))
        return 0

    lines = [
        f"SilverPalace Combat Stamina Stages ({len(stages)} stage(s) from resource/data/stamina_stages.json):",
        "",
        f"  {'CATEGORY':<18} {'STAGE ID':<24} {'NAME':<10} {'COST':>4} {'WEEKLY':<6} DROPS",
        f"  {'-' * 18} {'-' * 24} {'-' * 10} {'-' * 4} {'-' * 6} {'-' * 30}",
    ]
    for st in stages:
        weekly_str = f"{st.weekly_reward_limit}/wk" if st.weekly_reward_limit is not None else "-"
        drops_str = ", ".join(st.drop_tags)
        lines.append(
            f"  {st.category_id:<18} {st.id:<24} {st.display_name('zh_cn'):<10} "
            f"{st.stamina_cost:>4} {weekly_str:<6} {drops_str}"
        )
    print("\n".join(lines))
    return 0


def handle_stamina_run(args: argparse.Namespace) -> int:
    if not args.dry_run and not args.allow_spend_stamina:
        print(
            "Refusing to run live combat stamina without --allow-spend-stamina "
            "(0-stamina default guardrail; pass --dry-run to validate offline).",
            file=sys.stderr,
        )
        return 2

    catalog = load_stamina_catalog()
    try:
        stage = catalog.resolve_stage(args.category, args.stage)
    except (KeyError, ValueError) as exc:
        print(str(exc), file=sys.stderr)
        return 2

    use_guard = args.settings_guard in ("auto_restore", "apply_only")
    restore_guard = args.settings_guard == "auto_restore"
    combat_cfg = CombatConfig(
        enabled=bool(args.allow_spend_stamina or args.dry_run),
        category=stage.category_id,
        stage_id=stage.id,
        max_runs=max(0, int(args.max_runs)),
        min_stamina_reserve=max(0, int(args.min_reserve)),
        use_settings_guard=use_guard,
        restore_settings_on_exit=restore_guard,
        dry_run=bool(args.dry_run),
    )

    gx, gy = stage.goto_click_xy
    pipeline_override: dict[str, Any] = {
        node_name: {"enabled": cat_id == stage.category_id}
        for cat_id, node_name in _STAMINA_CATEGORY_NODES.items()
    }
    pipeline_override["SP_Stamina_EnterTargetStage"] = {
        "action": {
            "type": "Click",
            "param": {"target": [max(0, gx - 16), max(0, gy - 10), 32, 20]},
        }
    }
    pipeline_override["SP_Stamina_CombatRun"] = {
        "attach": {
            "enabled": combat_cfg.enabled,
            "category": combat_cfg.category,
            "stage_id": combat_cfg.stage_id,
            "max_runs": combat_cfg.max_runs,
            "min_stamina_reserve": combat_cfg.min_stamina_reserve,
            "use_settings_guard": combat_cfg.use_settings_guard,
            "restore_settings_on_exit": combat_cfg.restore_settings_on_exit,
            "simplified_combat": combat_cfg.simplified_combat,
            "dry_run": combat_cfg.dry_run,
        }
    }

    overlays = daily_resource_overlays()
    runtime_cfg = RuntimeConfig(
        resource_dir=args.resource,
        resource_overlays=overlays,
        user_dir=args.user_dir,
        inference_provider=args.ep,
        debug_mode=args.debug,
        save_draw=args.debug,
        stdout_level=LoggingLevelEnum.Info if args.debug else LoggingLevelEnum.Error,
    )

    if args.dry_run:
        dummy_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
        ctrl = StaticImageController(dummy_frame)
        with create_runtime(ctrl, runtime_cfg) as runtime:
            assert runtime.resource is not None
            loaded_nodes = set(runtime.resource.node_list)
            missing = [n for n in (args.entry, *pipeline_override.keys()) if n not in loaded_nodes]
            ok = not missing
            if args.as_json:
                print(
                    json.dumps(
                        {
                            "dry_run": True,
                            "ok": ok,
                            "entry": args.entry,
                            "category": stage.category_id,
                            "stage_id": stage.id,
                            "stage_name_zh": stage.display_name("zh_cn"),
                            "stamina_cost": stage.stamina_cost,
                            "max_runs": combat_cfg.max_runs,
                            "min_stamina_reserve": combat_cfg.min_stamina_reserve,
                            "settings_guard": args.settings_guard,
                            "allow_spend_stamina": bool(args.allow_spend_stamina),
                            "loaded_nodes": len(loaded_nodes),
                            "missing": missing,
                        },
                        indent=2,
                        ensure_ascii=False,
                    )
                )
            elif not ok:
                print(f"Missing pipeline node(s): {missing}", file=sys.stderr)
            else:
                print(
                    f"Dry-run validated Combat Stamina entry {args.entry!r} "
                    f"(category={stage.category_id}, stage={stage.id}/{stage.display_name('zh_cn')}, "
                    f"cost={stage.stamina_cost}, max_runs={combat_cfg.max_runs}, "
                    f"min_reserve={combat_cfg.min_stamina_reserve}, guard={args.settings_guard}, "
                    f"nodes={len(loaded_nodes)})"
                )
        return 0 if ok else 1

    ctrl_cfg = controller_config_from_args(args)
    try:
        win = find_game_window(ctrl_cfg)
        controller = create_win32_controller(win, config=ctrl_cfg, connect=True)
    except WindowNotFoundError as exc:
        print(str(exc), file=sys.stderr)
        return 1

    action = StaminaCombatAction(catalog=catalog, default_config=combat_cfg)
    with create_runtime(
        controller,
        runtime_cfg,
        actions={StaminaCombatAction.NAME: action},
    ) as runtime:
        prev_signals = install_signal_cancel_handlers(runtime)
        try:
            detail = runtime.run_task(args.entry, pipeline_override=pipeline_override)
        finally:
            restore_signal_handlers(prev_signals)

    res = action.last_result
    if args.telemetry_out is not None and res is not None:
        Path(args.telemetry_out).parent.mkdir(parents=True, exist_ok=True)
        Path(args.telemetry_out).write_text(
            json.dumps(res.to_dict(), indent=2, ensure_ascii=False) + "\n",
            encoding="utf-8",
        )

    if detail is None:
        print(f"Task {args.entry!r} returned no detail.", file=sys.stderr)
        return 1

    if args.as_json:
        print(
            json.dumps(
                {
                    "dry_run": False,
                    "succeeded": bool(detail.status.succeeded),
                    "entry": detail.entry,
                    "nodes": len(detail.node_id_list),
                    "combat_result": res.to_dict() if res is not None else None,
                },
                indent=2,
                ensure_ascii=False,
            )
        )
    else:
        summary = res.to_dict() if res is not None else {}
        print(
            f"Task {detail.entry!r} finished: succeeded={detail.status.succeeded}, "
            f"nodes={len(detail.node_id_list)}, combat={summary}"
        )
    return 0 if detail.status.succeeded else 1
