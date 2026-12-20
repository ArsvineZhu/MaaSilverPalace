from __future__ import annotations

import argparse
import json
import sys
import time
from collections.abc import Sequence
from pathlib import Path
from typing import Any

import numpy as np
from maa.define import LoggingLevelEnum

from maasp.composition import create_runtime
from maasp.platform.config import (
    DEFAULT_RESOURCE_DIR,
    DEFAULT_USER_DIR,
    RuntimeConfig,
    Win32ControllerConfig,
    daily_resource_overlays,
    parse_input_method,
    parse_screencap_method,
)
from maasp.platform.controller import (
    StaticImageController,
    WindowNotFoundError,
    create_win32_controller,
    find_game_window,
)
from maasp.platform.runtime import install_signal_cancel_handlers, restore_signal_handlers

CommandGroup = tuple[str, Sequence[tuple[str, str]]]


class GroupedHelpParser(argparse.ArgumentParser):
    """ArgumentParser rendering GitHub CLI (`gh`)-style grouped command sections."""

    def __init__(
        self,
        *args: Any,
        usage_line: str | None = None,
        command_groups: Sequence[CommandGroup] = (),
        examples: Sequence[str] = (),
        learn_more: str | None = None,
        include_flags_in_grouped_help: bool = True,
        **kwargs: Any,
    ) -> None:
        self._usage_line = usage_line
        self._command_groups = tuple((title, tuple(items)) for title, items in command_groups)
        self._examples = tuple(examples)
        self._learn_more = learn_more
        self._include_flags_in_grouped_help = include_flags_in_grouped_help
        super().__init__(*args, **kwargs)

    def format_help(self) -> str:
        if not self._command_groups:
            return super().format_help()

        lines: list[str] = []
        if self.description:
            lines.append(self.description.strip())
            lines.append("")

        usage_str = self._usage_line or f"{self.prog} <command> [flags]"
        lines.append("USAGE")
        lines.append(f"  {usage_str}")
        lines.append("")

        all_cmds = [cmd for _, items in self._command_groups for cmd, _ in items]
        col_width = max((len(cmd) + 1 for cmd in all_cmds), default=12)
        col_width = max(col_width, 12)

        for section_title, items in self._command_groups:
            lines.append(section_title)
            for cmd, desc in items:
                label = f"{cmd}:"
                lines.append(f"  {label:<{col_width}} {desc}")
            lines.append("")

        if self._include_flags_in_grouped_help:
            flag_rows: list[tuple[str, str]] = []
            for action in self._actions:
                if isinstance(action, argparse._SubParsersAction):
                    continue
                if action.help == argparse.SUPPRESS:
                    continue
                if action.option_strings:
                    opt = ", ".join(action.option_strings)
                    if action.metavar:
                        opt = f"{opt} {action.metavar}"
                    elif action.nargs != 0 and not isinstance(
                        action,
                        (argparse._HelpAction, argparse._StoreTrueAction, argparse._StoreFalseAction),
                    ):
                        meta = action.dest.upper()
                        opt = f"{opt} {meta}"
                else:
                    opt = str(action.metavar or action.dest)
                flag_rows.append((opt, action.help or ""))

            if flag_rows:
                flag_width = min(32, max(len(opt) for opt, _ in flag_rows))
                lines.append("FLAGS")
                for opt, desc in flag_rows:
                    if len(opt) <= flag_width:
                        lines.append(f"  {opt:<{flag_width}}  {desc}")
                    else:
                        lines.append(f"  {opt}")
                        lines.append(f"  {'':<{flag_width}}  {desc}")
                lines.append("")

        if self._examples:
            lines.append("EXAMPLES")
            for ex in self._examples:
                lines.append(f"  $ {ex}")
            lines.append("")

        if self._learn_more:
            lines.append("LEARN MORE")
            lines.append(f"  {self._learn_more}")
            lines.append("")

        return "\n".join(lines).rstrip() + "\n"


def add_window_args(parser: argparse.ArgumentParser) -> None:
    parser.add_argument(
        "--class-name",
        default=Win32ControllerConfig.class_name,
        help="Win32 window class name (default: UnrealWindow).",
    )
    parser.add_argument(
        "--title-prefix",
        default=Win32ControllerConfig.window_name_prefix,
        help="Window title prefix to match (default: SilverPalace).",
    )


def add_controller_args(parser: argparse.ArgumentParser) -> None:
    add_window_args(parser)
    parser.add_argument(
        "--screencap",
        default=Win32ControllerConfig.screencap_method.name,
        help="Win32 screencap method (default: FramePool).",
    )
    parser.add_argument(
        "--input-method",
        default=None,
        help="Set both mouse and keyboard Win32 input method (e.g. SendMessageWithCursorPos or Seize).",
    )
    parser.add_argument(
        "--mouse",
        default=Win32ControllerConfig.mouse_method.name,
        help="Win32 mouse input method (default: SendMessageWithCursorPos).",
    )
    parser.add_argument(
        "--keyboard",
        default=Win32ControllerConfig.keyboard_method.name,
        help="Win32 keyboard input method (default: SendMessageWithCursorPos).",
    )
    parser.add_argument(
        "--short-side",
        type=int,
        default=Win32ControllerConfig.screenshot_target_short_side,
        help="Screenshot target short side in pixels (default: 720 -> 1280x720).",
    )


def add_pipeline_exec_args(parser: argparse.ArgumentParser, *, default_ep: str = "auto") -> None:
    """Attach standard MaaFramework pipeline execution flags to a subcommand parser."""
    add_controller_args(parser)
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="Validate resource bundles and entry nodes offline without touching the game window.",
    )
    parser.add_argument(
        "--ep",
        choices=("auto", "cpu", "directml", "webgpu"),
        default=default_ep,
        help=f"Inference execution provider for OCR/NN models (default: {default_ep}).",
    )
    parser.add_argument(
        "--telemetry-out",
        type=Path,
        default=None,
        help="Optional JSON file path to save run telemetry summary.",
    )
    parser.add_argument(
        "--resource",
        type=Path,
        default=DEFAULT_RESOURCE_DIR,
        help="Path to base MaaFramework resource bundle directory.",
    )
    parser.add_argument(
        "--user-dir",
        type=Path,
        default=DEFAULT_USER_DIR,
        help="Path for MaaFramework config/ and debug/ output.",
    )
    parser.add_argument(
        "--debug",
        action="store_true",
        help="Enable MaaFramework debug mode and draw saving.",
    )


def controller_config_from_args(args: argparse.Namespace) -> Win32ControllerConfig:
    mouse_raw = args.input_method or args.mouse
    keyboard_raw = args.input_method or args.keyboard
    return Win32ControllerConfig(
        class_name=args.class_name,
        window_name_prefix=args.title_prefix,
        screencap_method=parse_screencap_method(args.screencap),
        mouse_method=parse_input_method(mouse_raw),
        keyboard_method=parse_input_method(keyboard_raw),
        screenshot_target_short_side=args.short_side,
    )


def execute_pipeline_entries(
    entries: Sequence[str],
    *,
    args: argparse.Namespace,
    pipeline_override: dict[str, Any] | None = None,
    as_json: bool = False,
) -> int:
    """Execute one or more declarative SP_*/SG_* entry nodes with full bilingual + zh_cn overlays."""
    from maasp.domains.minigames.scarlet_gambit.session import RunSession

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
            missing = [entry for entry in entries if entry not in loaded_nodes]
            if missing:
                if as_json:
                    print(
                        json.dumps(
                            {
                                "dry_run": True,
                                "ok": False,
                                "entries": list(entries),
                                "missing": missing,
                            },
                            indent=2,
                            ensure_ascii=False,
                        )
                    )
                else:
                    print(f"Missing pipeline entry node(s): {missing}", file=sys.stderr)
                return 1
            if as_json:
                print(
                    json.dumps(
                        {
                            "dry_run": True,
                            "ok": True,
                            "entries": list(entries),
                            "loaded_nodes": len(loaded_nodes),
                            "pipeline_override": pipeline_override,
                        },
                        indent=2,
                        ensure_ascii=False,
                    )
                )
            else:
                print(
                    f"Dry-run validated {len(entries)} entry node(s) across "
                    f"{len(loaded_nodes)} loaded nodes: {', '.join(entries)}"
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
    all_ok = True
    results: list[dict[str, Any]] = []
    with create_runtime(controller, runtime_cfg, session=session) as runtime:
        assert runtime.resource is not None
        loaded_nodes = set(runtime.resource.node_list)
        missing = [entry for entry in entries if entry not in loaded_nodes]
        if missing:
            print(f"Missing pipeline entry node(s): {missing}", file=sys.stderr)
            return 1

        prev_signals = install_signal_cancel_handlers(runtime)
        try:
            for entry in entries:
                t0 = time.perf_counter()
                detail = runtime.run_task(entry, pipeline_override=pipeline_override)
                elapsed_ms = (time.perf_counter() - t0) * 1000.0
                succeeded = bool(detail and detail.status.succeeded)
                node_count = len(detail.node_id_list) if detail else 0
                session.telemetry.record_action(elapsed_ms, nodes=node_count)
                session.log(f"Task {entry} finished: succeeded={succeeded}, nodes={node_count}")
                results.append(
                    {
                        "entry": entry,
                        "succeeded": succeeded,
                        "nodes": node_count,
                        "elapsed_s": round(elapsed_ms / 1000.0, 3),
                    }
                )
                if not as_json:
                    print(
                        f"[maasp] {entry}: succeeded={succeeded}, nodes={node_count}, "
                        f"elapsed={elapsed_ms / 1000.0:.2f}s"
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
