"""Shared CLI helpers: exit codes, JSON envelope, runtime execution, and grouped help."""

from __future__ import annotations

import argparse
import json
import sys
import time
from collections.abc import Sequence
from pathlib import Path
from typing import Any

from maa.define import LoggingLevelEnum

from maasp.host import create_runtime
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
    WindowNotFoundError,
    create_win32_controller,
    find_game_window,
)
from maasp.platform.runtime import install_signal_cancel_handlers, restore_signal_handlers

EXIT_OK = 0
EXIT_RUNTIME = 1
EXIT_USAGE = 2
EXIT_REDLINE = 4

CommandGroup = tuple[str, Sequence[tuple[str, str]]]


class GroupedHelpParser(argparse.ArgumentParser):
    """ArgumentParser rendering gh-style grouped command sections."""

    def __init__(
        self,
        *args: Any,
        usage_line: str | None = None,
        command_groups: Sequence[CommandGroup] = (),
        examples: Sequence[str] = (),
        **kwargs: Any,
    ) -> None:
        self._usage_line = usage_line
        self._command_groups = tuple((title, tuple(items)) for title, items in command_groups)
        self._examples = tuple(examples)
        super().__init__(*args, **kwargs)

    def format_help(self) -> str:
        if not self._command_groups:
            return super().format_help()
        lines: list[str] = []
        if self.description:
            lines.extend([self.description.strip(), ""])
        lines.extend(["USAGE", f"  {self._usage_line or f'{self.prog} <noun> <verb> [flags]'}", ""])
        col_w = max((len(cmd) + 1 for _, items in self._command_groups for cmd, _ in items), default=12)
        for title, items in self._command_groups:
            lines.append(title)
            for cmd, desc in items:
                lines.append(f"  {cmd + ':':<{col_w}} {desc}")
            lines.append("")
        if self._examples:
            lines.append("EXAMPLES")
            lines.extend(f"  $ {ex}" for ex in self._examples)
            lines.append("")
        return "\n".join(lines).rstrip() + "\n"


def emit_json(
    ok: bool,
    command: str,
    data: dict[str, Any] | None = None,
    *,
    error: str | None = None,
    exit_code: int = EXIT_OK,
) -> int:
    """Emit a deterministic structured JSON envelope and return the exit code."""
    payload: dict[str, Any] = {"ok": ok, "command": command, "exit_code": exit_code}
    if data is not None:
        payload["data"] = data
    if error is not None:
        payload["error"] = error
    print(json.dumps(payload, indent=2, ensure_ascii=False))
    return exit_code


def emit_error(command: str, message: str, *, as_json: bool = False, exit_code: int = EXIT_RUNTIME) -> int:
    """Emit an error in JSON envelope mode or to stderr."""
    if as_json:
        return emit_json(False, command, error=message, exit_code=exit_code)
    print(f"[maasp] {command}: {message}", file=sys.stderr)
    return exit_code


def add_exec_args(parser: argparse.ArgumentParser) -> None:
    """Attach standard runtime execution flags to a leaf subcommand."""
    parser.add_argument(
        "--dry-run", action="store_true", help="Validate offline without touching the game window."
    )
    parser.add_argument("--json", action="store_true", dest="as_json", help="Emit structured JSON envelope.")
    parser.add_argument("--ep", choices=("auto", "cpu", "directml", "webgpu"), default="auto")
    parser.add_argument("--resource", type=Path, default=DEFAULT_RESOURCE_DIR)
    parser.add_argument("--user-dir", type=Path, default=DEFAULT_USER_DIR)
    parser.add_argument("--debug", action="store_true")
    parser.add_argument("--class-name", default=Win32ControllerConfig.class_name)
    parser.add_argument("--title-prefix", default=Win32ControllerConfig.window_name_prefix)
    parser.add_argument("--screencap", default=Win32ControllerConfig.screencap_method.name)
    parser.add_argument("--mouse", default=Win32ControllerConfig.mouse_method.name)
    parser.add_argument("--keyboard", default=Win32ControllerConfig.keyboard_method.name)
    parser.add_argument("--short-side", type=int, default=Win32ControllerConfig.screenshot_target_short_side)


def build_controller_config(args: argparse.Namespace) -> Win32ControllerConfig:
    return Win32ControllerConfig(
        class_name=args.class_name,
        window_name_prefix=args.title_prefix,
        screencap_method=parse_screencap_method(args.screencap),
        mouse_method=parse_input_method(args.mouse),
        keyboard_method=parse_input_method(args.keyboard),
        screenshot_target_short_side=args.short_side,
    )


def execute_entries(
    command: str,
    entries: Sequence[str],
    args: argparse.Namespace,
    *,
    pipeline_override: dict[str, Any] | None = None,
) -> int:
    """Run one or more MaaFramework pipeline entry nodes through L4 maasp.host.create_runtime."""
    as_json = bool(getattr(args, "as_json", False))
    runtime_cfg = RuntimeConfig(
        resource_dir=args.resource,
        resource_overlays=daily_resource_overlays(),
        user_dir=args.user_dir,
        inference_provider=args.ep,
        debug_mode=args.debug,
        save_draw=args.debug,
        stdout_level=LoggingLevelEnum.Info if args.debug else LoggingLevelEnum.Error,
    )

    if args.dry_run:
        with create_runtime(runtime_cfg, dry_run=True) as runtime:
            assert runtime.resource is not None
            loaded = set(runtime.resource.node_list)
            missing = [e for e in entries if e not in loaded]
            if missing:
                return emit_error(
                    command, f"Missing pipeline nodes: {missing}", as_json=as_json, exit_code=EXIT_RUNTIME
                )
            data = {
                "dry_run": True,
                "entries": list(entries),
                "loaded_nodes": len(loaded),
                "override": pipeline_override,
            }
            if as_json:
                return emit_json(True, command, data)
            print(f"[maasp] {command}: dry-run OK ({len(entries)} entries, {len(loaded)} nodes)")
            return EXIT_OK

    ctrl_cfg = build_controller_config(args)
    try:
        win = find_game_window(ctrl_cfg)
        controller = create_win32_controller(win, config=ctrl_cfg, connect=True)
    except WindowNotFoundError as exc:
        return emit_error(command, str(exc), as_json=as_json, exit_code=EXIT_RUNTIME)

    results: list[dict[str, Any]] = []
    all_ok = True
    with create_runtime(runtime_cfg, controller=controller) as runtime:
        assert runtime.resource is not None
        loaded = set(runtime.resource.node_list)
        missing = [e for e in entries if e not in loaded]
        if missing:
            return emit_error(
                command, f"Missing pipeline nodes: {missing}", as_json=as_json, exit_code=EXIT_RUNTIME
            )
        prev = install_signal_cancel_handlers(runtime)
        try:
            for entry in entries:
                t0 = time.perf_counter()
                detail = runtime.run_task(entry, pipeline_override=pipeline_override)
                elapsed_s = round(time.perf_counter() - t0, 3)
                succeeded = bool(detail and detail.status.succeeded)
                results.append({"entry": entry, "succeeded": succeeded, "elapsed_s": elapsed_s})
                if not as_json:
                    print(f"[maasp] {entry}: succeeded={succeeded}, elapsed={elapsed_s:.2f}s")
                if not succeeded:
                    all_ok = False
                    break
        finally:
            restore_signal_handlers(prev)

    code = EXIT_OK if all_ok else EXIT_RUNTIME
    if as_json:
        return emit_json(all_ok, command, {"dry_run": False, "results": results}, exit_code=code)
    return code
