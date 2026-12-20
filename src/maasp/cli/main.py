from __future__ import annotations

import argparse
from collections.abc import Sequence

from .common import GroupedHelpParser
from .daily import register_daily_command
from .dev import register_dev_commands
from .game import register_game_command


def build_parser() -> argparse.ArgumentParser:
    parser = GroupedHelpParser(
        prog="maasp",
        description="MaaSilverPalace (MaaSP) — MaaFramework 6.0 automation CLI for SilverPalace.",
        usage_line="maasp <command> <subcommand> [flags]",
        command_groups=[
            (
                "CORE COMMANDS",
                [
                    ("daily", "Run zero-stamina daily claims and minigame routines"),
                    ("game", "Navigate SilverPalace lifecycle & global HSM anchors"),
                ],
            ),
            (
                "PIPELINE & DEV COMMANDS",
                [
                    ("task", "Run any MaaFramework pipeline entry node (SP_* or SG_*)"),
                    ("probe", "Discover SilverPalace Win32 windows without sending input"),
                    ("capture", "Capture a 1280x720 PNG screenshot from the game window"),
                    ("bench", "Benchmark offline vision & solver latency across captures"),
                    ("agent", "Start the MaaFramework PI v2 AgentServer IPC daemon"),
                ],
            ),
        ],
        examples=[
            "maasp daily --list",
            "maasp daily --tasks mail,todo --return-world --dry-run",
            "maasp daily minigame sg run --difficulty 1 --runs 1 --dry-run",
            "maasp daily minigame sg analyze docs/captures/06_match_board.png --json",
            "maasp game goto scarlet-gambit --dry-run",
            "maasp task SP_EnsureMainWorld --dry-run",
        ],
        learn_more="Use `maasp <command> --help` for more information about a command.",
    )

    subparsers = parser.add_subparsers(
        dest="command",
        required=False,
        metavar="<command>",
        parser_class=GroupedHelpParser,
    )
    register_daily_command(subparsers)
    register_game_command(subparsers)
    register_dev_commands(subparsers)
    return parser


def main(argv: Sequence[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    handler = getattr(args, "_handler", None)
    if handler is None:
        parser.print_help()
        return 0
    return int(handler(args))


if __name__ == "__main__":
    raise SystemExit(main())
