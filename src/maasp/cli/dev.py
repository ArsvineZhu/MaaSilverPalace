from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path
from typing import Any

from maa.toolkit import Toolkit

from maasp.composition import run_agent_server
from maasp.domains.minigames.scarlet_gambit.analysis import bench_captures_offline
from maasp.platform.config import DEFAULT_RESOURCE_DIR, DEFAULT_USER_DIR, PROJECT_ROOT
from maasp.platform.controller import (
    WindowNotFoundError,
    capture_frame,
    create_win32_controller,
    find_game_windows,
    save_screenshot,
)

from .common import (
    add_controller_args,
    add_pipeline_exec_args,
    add_window_args,
    controller_config_from_args,
    execute_pipeline_entries,
)


def register_dev_commands(subparsers: argparse._SubParsersAction[Any]) -> None:
    task_parser = subparsers.add_parser(
        "task",
        help="Run any MaaFramework pipeline entry node (SP_* or SG_*)",
        description="Run any single MaaFramework pipeline entry node with full bilingual + zh_cn overlays.",
    )
    task_parser.add_argument(
        "entry",
        metavar="node",
        help="Pipeline entry node name (e.g. SP_EnsureMainWorld, SP_ClaimMail, SG_Init).",
    )
    task_parser.add_argument(
        "--override",
        default=None,
        help="Optional JSON string for MaaFramework pipeline_override.",
    )
    add_pipeline_exec_args(task_parser)
    task_parser.set_defaults(_handler=handle_task)

    probe_parser = subparsers.add_parser(
        "probe",
        help="Discover SilverPalace Win32 windows without sending input",
        description="Discover matching SilverPalace desktop windows via MaaToolkit without sending input.",
    )
    add_window_args(probe_parser)
    probe_parser.add_argument(
        "--all",
        action="store_true",
        dest="show_all",
        help="List all desktop windows instead of filtering for SilverPalace.",
    )
    probe_parser.add_argument(
        "--json",
        action="store_true",
        dest="as_json",
        help="Emit discovered windows as JSON.",
    )
    probe_parser.set_defaults(_handler=handle_probe)

    capture_parser = subparsers.add_parser(
        "capture",
        help="Capture a 1280x720 PNG screenshot from the game window",
        description="Capture a 1280x720 PNG screenshot from the SilverPalace Win32 window.",
    )
    add_controller_args(capture_parser)
    capture_parser.add_argument(
        "-o",
        "--output",
        type=Path,
        default=Path("captures") / "capture.png",
        help="Output PNG path (default: captures/capture.png).",
    )
    capture_parser.set_defaults(_handler=handle_capture)

    bench_parser = subparsers.add_parser(
        "bench",
        help="Benchmark offline vision & solver latency across captures",
        description="Benchmark offline state classification, board/shop reading, and solver latency across PNG captures.",
    )
    bench_parser.add_argument(
        "--captures-dir",
        type=Path,
        default=PROJECT_ROOT / "docs" / "captures",
        help="Directory containing 1280x720 PNG screenshots (default: docs/captures).",
    )
    bench_parser.add_argument(
        "--resource",
        type=Path,
        default=DEFAULT_RESOURCE_DIR,
        help="Path to MaaFramework resource bundle directory.",
    )
    bench_parser.add_argument(
        "--user-dir",
        type=Path,
        default=DEFAULT_USER_DIR,
        help="Path for MaaFramework config/ and debug/ output.",
    )
    bench_parser.add_argument(
        "--ep",
        choices=("auto", "cpu", "directml", "webgpu"),
        default="cpu",
        help="Inference execution provider (default: cpu).",
    )
    bench_parser.add_argument(
        "--json",
        action="store_true",
        dest="as_json",
        help="Emit machine-readable JSON benchmark report.",
    )
    bench_parser.add_argument(
        "-o",
        "--output",
        type=Path,
        default=None,
        help="Optional JSON file path to save the offline benchmark and telemetry report.",
    )
    bench_parser.set_defaults(_handler=handle_bench)

    agent_parser = subparsers.add_parser(
        "agent",
        help="Start the MaaFramework PI v2 AgentServer IPC daemon",
        description="Start the MaaFramework 6.0 AgentServer IPC process for MXU / MFAAvalonia / MaaPiCli.",
    )
    agent_parser.add_argument(
        "socket_id",
        help="MaaFramework AgentServer IPC socket identifier.",
    )
    agent_parser.add_argument(
        "--locale",
        choices=("en_us", "zh_cn"),
        default=None,
        help="Optional preferred OCR locale override (defaults to PI_RESOURCE / PI_CLIENT_LANGUAGE).",
    )
    agent_parser.add_argument(
        "--user-dir",
        type=Path,
        default=None,
        help="Optional user data directory override (defaults to PI_USER_DATA_DIR or repo root).",
    )
    agent_parser.set_defaults(_handler=handle_agent)


def handle_task(args: argparse.Namespace) -> int:
    override: dict[str, Any] | None = None
    if args.override:
        try:
            parsed = json.loads(args.override)
        except json.JSONDecodeError as exc:
            print(f"Invalid --override JSON: {exc}", file=sys.stderr)
            return 2
        if not isinstance(parsed, dict):
            print("--override must be a JSON object.", file=sys.stderr)
            return 2
        override = parsed
    return execute_pipeline_entries([args.entry], args=args, pipeline_override=override)


def handle_probe(args: argparse.Namespace) -> int:
    if args.show_all:
        windows = Toolkit.find_desktop_windows()
    else:
        windows = find_game_windows(
            class_name=args.class_name,
            window_name_prefix=args.title_prefix,
        )

    payload = [
        {
            "index": idx,
            "hwnd": f"0x{int((win.hwnd.value if hasattr(win.hwnd, 'value') else win.hwnd) or 0):X}",
            "class_name": win.class_name,
            "window_name": win.window_name,
        }
        for idx, win in enumerate(windows)
    ]

    if args.as_json:
        print(json.dumps(payload, indent=2, ensure_ascii=False))
        return 0 if windows else 1

    if not windows:
        print(
            f"No matching windows found (class={args.class_name!r}, title_prefix={args.title_prefix!r}).",
            file=sys.stderr,
        )
        return 1

    for row in payload:
        print(f"[{row['index']}] hwnd={row['hwnd']} class={row['class_name']!r} title={row['window_name']!r}")
    return 0


def handle_capture(args: argparse.Namespace) -> int:
    ctrl_cfg = controller_config_from_args(args)
    try:
        controller = create_win32_controller(config=ctrl_cfg, connect=True)
    except WindowNotFoundError as exc:
        print(str(exc), file=sys.stderr)
        return 1

    try:
        frame = capture_frame(controller)
        out_path = save_screenshot(frame, args.output)
        raw_w, raw_h = controller.resolution
        print(
            f"Saved screenshot to {out_path} (scaled={frame.shape[1]}x{frame.shape[0]}, raw={raw_w}x{raw_h})"
        )
    finally:
        controller.post_inactive().wait()
    return 0


def handle_bench(args: argparse.Namespace) -> int:
    try:
        report = bench_captures_offline(
            args.captures_dir,
            resource_dir=args.resource,
            user_dir=args.user_dir,
            inference_provider=args.ep,
        )
    except FileNotFoundError as exc:
        print(str(exc), file=sys.stderr)
        return 1

    if args.output is not None:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(report, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")

    if args.as_json:
        print(json.dumps(report, indent=2, ensure_ascii=False))
        return 0

    tel = report["telemetry"]
    timings = tel["timings"]
    print(
        f"Offline Benchmark: {report['total_captures']} captures "
        f"(unknown={len(report['unknown_files'])}, boards={report['boards_benchmarked']}, "
        f"shops={report['shops_benchmarked']}, lobbies={len(report['lobby_characters'])})"
    )
    print(f"{'Stage':<18} {'Count':>5} {'p50(ms)':>8} {'p95(ms)':>8} {'max(ms)':>8} {'total(ms)':>10}")
    print(f"{'-' * 18} {'-' * 5} {'-' * 8} {'-' * 8} {'-' * 8} {'-' * 10}")
    for key in ("state_classify_ms", "board_read_ms", "solver_ms", "shop_read_ms"):
        st = timings[key]
        print(
            f"{key:<18} {st['count']:>5} {st['p50_ms']:>8.2f} "
            f"{st['p95_ms']:>8.2f} {st['max_ms']:>8.2f} {st['total_ms']:>10.2f}"
        )
    if report["unknown_files"]:
        print(f"Unknown captures: {report['unknown_files']}")
    return 0 if not report["unknown_files"] else 1


def handle_agent(args: argparse.Namespace) -> int:
    return run_agent_server(
        args.socket_id,
        user_data_dir=args.user_dir,
        locale=args.locale,
    )
