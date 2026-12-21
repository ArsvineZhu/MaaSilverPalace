"""`maasp game goto|observe|launch|close` CLI handlers."""

from __future__ import annotations

import argparse
from typing import Any

from maasp.ariadne import (
    SP_ARIADNE_GOTO,
    SP_ENSURE_MAIN_WORLD,
    SP_GOTO_COFFEEHOUSE,
    SP_GOTO_SCARLET_GAMBIT,
    URI_MINIGAME_COFFEEHOUSE,
    URI_MINIGAME_SCARLET_GAMBIT,
    URI_WORLD_IDLE,
    resolve_navigation_target,
)
from maasp.host import run_pretask_launch
from maasp.platform.controller import WindowNotFoundError, find_game_windows

from .common import (
    EXIT_OK,
    EXIT_RUNTIME,
    EXIT_USAGE,
    GroupedHelpParser,
    add_exec_args,
    emit_error,
    emit_json,
    execute_entries,
)


def register_game_command(subparsers: argparse._SubParsersAction[Any]) -> None:
    parser = subparsers.add_parser(
        "game",
        help="Navigate game lifecycle, Ariadne sp:// targets, and window observation",
        usage_line="maasp game <goto|observe|launch|close> [flags]",
        command_groups=[
            (
                "VERBS",
                [
                    ("goto", "Navigate via AriadneRouter to an sp:// URI"),
                    ("observe", "Discover SilverPalace Win32 window without input"),
                    ("launch", "Run PI v2.7+ pretask launch check or detached launch"),
                    ("close", "Gracefully close SilverPalace client via WM_CLOSE"),
                ],
            )
        ],
    )
    parser.set_defaults(_handler=lambda _a, p=parser: _show_help(p))
    verbs = parser.add_subparsers(dest="game_verb", metavar="<verb>")

    goto_p = verbs.add_parser("goto", help="Navigate via AriadneRouter to sp:// URI")
    goto_p.add_argument("uri", help="Target StateURI (e.g. sp://world/idle, sp://minigame/scarlet-gambit).")
    add_exec_args(goto_p)
    goto_p.set_defaults(_handler=_handle_game_goto)

    obs_p = verbs.add_parser("observe", help="Inspect running SilverPalace windows without sending input")
    obs_p.add_argument("--class-name", default="UnrealWindow")
    obs_p.add_argument("--title-prefix", default="SilverPalace")
    obs_p.add_argument("--json", action="store_true", dest="as_json")
    obs_p.set_defaults(_handler=_handle_game_observe)

    launch_p = verbs.add_parser("launch", help="Run PI v2.7+ pretask launch check or detached spawn")
    launch_p.add_argument("--mode", choices=("check", "client", "launcher"), default="check")
    launch_p.add_argument("--dry-run", action="store_true")
    launch_p.add_argument("--json", action="store_true", dest="as_json")
    launch_p.set_defaults(_handler=_handle_game_launch)

    close_p = verbs.add_parser("close", help="Gracefully close SilverPalace client via WM_CLOSE")
    close_p.add_argument("--close-launcher", action="store_true", dest="close_launcher")
    add_exec_args(close_p)
    close_p.set_defaults(_handler=_handle_game_close)


def _show_help(parser: GroupedHelpParser | argparse.ArgumentParser) -> int:
    parser.print_help()
    return EXIT_OK


def _handle_game_goto(args: argparse.Namespace) -> int:
    try:
        target_uri = resolve_navigation_target(args.uri)
    except ValueError as exc:
        return emit_error("game goto", str(exc), as_json=bool(args.as_json), exit_code=EXIT_USAGE)
    if target_uri == URI_WORLD_IDLE:
        return execute_entries("game goto", [SP_ENSURE_MAIN_WORLD], args)
    if target_uri == URI_MINIGAME_COFFEEHOUSE:
        return execute_entries("game goto", [SP_GOTO_COFFEEHOUSE], args)
    if target_uri == URI_MINIGAME_SCARLET_GAMBIT:
        return execute_entries("game goto", [SP_GOTO_SCARLET_GAMBIT], args)
    return execute_entries(
        "game goto",
        [SP_ARIADNE_GOTO],
        args,
        pipeline_override={
            SP_ARIADNE_GOTO: {
                "action": {
                    "type": "Custom",
                    "param": {
                        "custom_action": SP_ARIADNE_GOTO,
                        "custom_action_param": {"target": target_uri.raw, "fallback_on_failure": False},
                    },
                }
            }
        },
    )


def _handle_game_observe(args: argparse.Namespace) -> int:
    try:
        windows = find_game_windows(class_name=args.class_name, window_name_prefix=args.title_prefix)
    except WindowNotFoundError as exc:
        return emit_error("game observe", str(exc), as_json=bool(args.as_json), exit_code=EXIT_RUNTIME)
    rows = [
        {
            "hwnd": f"0x{int((w.hwnd.value if hasattr(w.hwnd, 'value') else w.hwnd) or 0):X}",
            "class_name": w.class_name,
            "window_name": w.window_name,
        }
        for w in windows
    ]
    if args.as_json:
        return emit_json(
            bool(rows), "game observe", {"windows": rows}, exit_code=EXIT_OK if rows else EXIT_RUNTIME
        )
    if not rows:
        return emit_error("game observe", "No matching SilverPalace windows found.", exit_code=EXIT_RUNTIME)
    for row in rows:
        print(f"hwnd={row['hwnd']} class={row['class_name']!r} title={row['window_name']!r}")
    return EXIT_OK


def _handle_game_launch(args: argparse.Namespace) -> int:
    res = run_pretask_launch(mode=args.mode, dry_run=bool(args.dry_run))
    code = EXIT_OK if res.get("ok") else EXIT_RUNTIME
    if args.as_json:
        return emit_json(bool(res.get("ok")), "game launch", res, error=res.get("error"), exit_code=code)
    if res.get("ok"):
        print(f"[maasp] game launch[{res['mode']}]: elevated={res['elevated']} launched={res['launched']}")
    else:
        return emit_error("game launch", str(res.get("error")), exit_code=EXIT_RUNTIME)
    return EXIT_OK


def _handle_game_close(args: argparse.Namespace) -> int:
    override: dict[str, Any] | None = None
    if args.close_launcher:
        override = {"SP_CloseGame_Config": {"attach": {"close_launcher": True}}}
    return execute_entries("game close", ["SP_CloseGame"], args, pipeline_override=override)
