"""Root `maasp` CLI entrypoint (`gh`-style noun/verb surface)."""

from __future__ import annotations

import argparse
from collections.abc import Sequence

from .common import EXIT_OK, GroupedHelpParser
from .daily import register_combat_command, register_daily_command, register_minigame_command
from .dev import register_dev_command
from .game import register_game_command


def build_parser() -> argparse.ArgumentParser:
    parser = GroupedHelpParser(
        prog="maasp",
        description="MaaSilverPalace (MaaSP) — MaaFramework 6.0 automation CLI (0-stamina default).",
        usage_line="maasp <noun> <verb> [flags]",
        command_groups=[
            (
                "CORE COMMANDS",
                [
                    ("daily", "Run, plan, or inspect zero-stamina daily routines"),
                    ("game", "Navigate game lifecycle, Ariadne sp:// URIs, and windows"),
                    ("minigame", "Run Scarlet Gambit or Coffeehouse (0 Free Time default)"),
                    ("combat", "Run bounded-arena Trials combat (dry-run guarded)"),
                ],
            ),
            (
                "GOVERNANCE & DEV",
                [
                    ("dev", "AgentServer IPC, interface compiler, diag, and verify"),
                ],
            ),
        ],
        examples=[
            "maasp daily inspect --json",
            "maasp daily plan --return-world",
            "maasp game goto sp://world/idle --dry-run",
            "maasp minigame scarlet-gambit --difficulty 1 --runs 1 --dry-run",
            "maasp dev compile-interface --check",
            "maasp dev verify --final",
        ],
    )
    subparsers = parser.add_subparsers(
        dest="noun", required=False, metavar="<noun>", parser_class=GroupedHelpParser
    )
    register_daily_command(subparsers)
    register_game_command(subparsers)
    register_minigame_command(subparsers)
    register_combat_command(subparsers)
    register_dev_command(subparsers)
    return parser


def main(argv: Sequence[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    handler = getattr(args, "_handler", None)
    if handler is None:
        parser.print_help()
        return EXIT_OK
    return int(handler(args))


if __name__ == "__main__":
    raise SystemExit(main())
