from __future__ import annotations

import argparse
import sys
from typing import Any

from maasp.game import (
    GAME_TARGETS,
    SP_CLOSE_GAME,
    SP_CLOSE_GAME_CFG,
    SP_ENSURE_MAIN_WORLD,
    SP_START_GAME,
    resolve_navigation_target,
)

from .common import GroupedHelpParser, add_pipeline_exec_args, execute_pipeline_entries


def register_game_command(subparsers: argparse._SubParsersAction[Any]) -> None:
    target_names = ", ".join(sorted(GAME_TARGETS))
    game_parser = subparsers.add_parser(
        "game",
        help="Navigate SilverPalace lifecycle & global HSM anchors",
        description="Manage SilverPalace game boot, global /world/idle reset, subtree navigation, and shutdown.",
        usage_line="maasp game <command> [flags]",
        command_groups=[
            (
                "COMMANDS",
                [
                    ("start", "Boot/login into SilverPalace main world (SP_StartGame)"),
                    ("home", "Return deterministically to /world/idle (SP_EnsureMainWorld)"),
                    ("goto", f"Navigate into a gameplay subtree ({target_names})"),
                    ("exit", f"Exit a gameplay subtree back to /world/idle ({target_names})"),
                    ("close", "Gracefully close the SilverPalace client (explicit opt-in)"),
                ],
            )
        ],
        examples=[
            "maasp game start --dry-run",
            "maasp game home",
            "maasp game goto scarlet-gambit",
            "maasp game exit scarlet-gambit",
            "maasp game close --close-launcher --dry-run",
        ],
    )
    game_parser.set_defaults(_handler=lambda _args, p=game_parser: _print_help(p))
    game_sub = game_parser.add_subparsers(dest="game_command", required=False, metavar="<command>")

    start_parser = game_sub.add_parser(
        "start",
        help="Boot/login into SilverPalace main world (SP_StartGame)",
        description="Advance through launcher/login/monthly-card interrupts into /world/idle.",
    )
    add_pipeline_exec_args(start_parser)
    start_parser.set_defaults(_handler=_handle_game_start)

    home_parser = game_sub.add_parser(
        "home",
        help="Return deterministically to /world/idle (SP_EnsureMainWorld)",
        description="Unwind active menus back to the canonical /world/idle anchor.",
    )
    add_pipeline_exec_args(home_parser)
    home_parser.set_defaults(_handler=_handle_game_home)

    goto_parser = game_sub.add_parser(
        "goto",
        help="Navigate into a gameplay subtree (e.g. scarlet-gambit)",
        description=f"Mount a gameplay subtree from /world/idle. Available targets: {target_names}.",
    )
    goto_parser.add_argument(
        "target",
        help=f"Navigation target ({target_names}).",
    )
    add_pipeline_exec_args(goto_parser)
    goto_parser.set_defaults(_handler=_handle_game_goto)

    exit_parser = game_sub.add_parser(
        "exit",
        help="Exit a gameplay subtree back to /world/idle",
        description=f"Unmount a gameplay subtree cleanly to /world/idle. Available targets: {target_names}.",
    )
    exit_parser.add_argument(
        "target",
        help=f"Navigation target ({target_names}).",
    )
    add_pipeline_exec_args(exit_parser)
    exit_parser.set_defaults(_handler=_handle_game_exit)

    close_parser = game_sub.add_parser(
        "close",
        help="Gracefully close the SilverPalace client (SP_CloseGame)",
        description="Send WM_CLOSE to the SilverPalace client process (explicit opt-in).",
    )
    close_parser.add_argument(
        "--close-launcher",
        action="store_true",
        help="Also close the SilverPalace launcher window after closing the game client.",
    )
    add_pipeline_exec_args(close_parser)
    close_parser.set_defaults(_handler=_handle_game_close)


def _print_help(parser: GroupedHelpParser | argparse.ArgumentParser) -> int:
    parser.print_help()
    return 0


def _handle_game_start(args: argparse.Namespace) -> int:
    return execute_pipeline_entries([SP_START_GAME], args=args)


def _handle_game_home(args: argparse.Namespace) -> int:
    return execute_pipeline_entries([SP_ENSURE_MAIN_WORLD], args=args)


def _handle_game_goto(args: argparse.Namespace) -> int:
    try:
        target = resolve_navigation_target(args.target)
    except ValueError as exc:
        print(str(exc), file=sys.stderr)
        return 2
    return execute_pipeline_entries([target.goto_entry], args=args)


def _handle_game_exit(args: argparse.Namespace) -> int:
    try:
        target = resolve_navigation_target(args.target)
    except ValueError as exc:
        print(str(exc), file=sys.stderr)
        return 2
    return execute_pipeline_entries([target.exit_entry], args=args)


def _handle_game_close(args: argparse.Namespace) -> int:
    override: dict[str, Any] | None = None
    if args.close_launcher:
        override = {SP_CLOSE_GAME_CFG: {"attach": {"close_launcher": True}}}
    return execute_pipeline_entries([SP_CLOSE_GAME], args=args, pipeline_override=override)
