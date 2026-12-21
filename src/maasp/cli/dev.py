"""`maasp dev agent-server|compile-interface|diag|verify` CLI handlers."""

from __future__ import annotations

import argparse
import json
import runpy
import sys
from pathlib import Path
from typing import Any

from maasp.catalog import (
    DEFAULT_INTERFACE_PATH,
    InterfaceDriftError,
    SafetyRedlineError,
    compile_interface_json,
)
from maasp.host import run_agent_server
from maasp.platform.config import DEFAULT_USER_DIR, PROJECT_ROOT

from .common import EXIT_OK, EXIT_RUNTIME, GroupedHelpParser, emit_error, emit_json


def register_dev_command(subparsers: argparse._SubParsersAction[Any]) -> None:
    parser = subparsers.add_parser(
        "dev",
        help="Developer & governance commands (AgentServer, interface compiler, diag, verify)",
        usage_line="maasp dev <agent-server|compile-interface|diag|verify> [flags]",
        command_groups=[
            (
                "VERBS",
                [
                    ("agent-server", "Start MaaFramework 6.0 AgentServer IPC daemon"),
                    ("compile-interface", "Compile or verify assets/interface.json"),
                    ("diag", "Inspect recent JSONL diagnostic telemetry"),
                    ("verify", "Run scripts/verify_repo.py repository verification gate"),
                ],
            )
        ],
    )
    parser.set_defaults(_handler=lambda _a, p=parser: _show_help(p))
    verbs = parser.add_subparsers(dest="dev_verb", metavar="<verb>")

    as_p = verbs.add_parser("agent-server", help="Start AgentServer IPC daemon")
    as_p.add_argument("socket_id")
    as_p.add_argument(
        "--locale", default=None, help="Active locale tag (open N-locale chain, e.g. zh_cn, en_us, ja_jp)"
    )
    as_p.add_argument("--user-dir", type=Path, default=None)
    as_p.set_defaults(_handler=_handle_agent_server)

    ci_p = verbs.add_parser("compile-interface", help="Compile or check assets/interface.json")
    ci_p.add_argument("--path", type=Path, default=DEFAULT_INTERFACE_PATH)
    ci_p.add_argument("--output", type=Path, default=None)
    ci_p.add_argument("--check", action="store_true")
    ci_p.add_argument("--inject-pretask", action="store_true", dest="inject_pretask")
    ci_p.add_argument("--json", action="store_true", dest="as_json")
    ci_p.set_defaults(_handler=_handle_compile_interface)

    diag_p = verbs.add_parser("diag", help="Inspect recent JSONL diagnostic events")
    diag_p.add_argument("--path", type=Path, default=DEFAULT_USER_DIR / "logs" / "telemetry.jsonl")
    diag_p.add_argument("--limit", type=int, default=20)
    diag_p.add_argument("--json", action="store_true", dest="as_json")
    diag_p.set_defaults(_handler=_handle_diag)

    ver_p = verbs.add_parser("verify", help="Run scripts/verify_repo.py")
    ver_p.add_argument("scopes", nargs="*")
    ver_p.add_argument("--final", action="store_true")
    ver_p.add_argument("--json", action="store_true", dest="as_json")
    ver_p.set_defaults(_handler=_handle_verify)


def _show_help(parser: GroupedHelpParser | argparse.ArgumentParser) -> int:
    parser.print_help()
    return EXIT_OK


def _handle_agent_server(args: argparse.Namespace) -> int:
    return run_agent_server(args.socket_id, user_data_dir=args.user_dir, locale=args.locale)


def _handle_compile_interface(args: argparse.Namespace) -> int:
    try:
        compile_interface_json(
            args.path,
            output_path=args.output,
            check=bool(args.check),
            inject_pretask=bool(args.inject_pretask),
        )
    except (SafetyRedlineError, InterfaceDriftError, OSError, ValueError) as exc:
        return emit_error(
            "dev compile-interface", str(exc), as_json=bool(args.as_json), exit_code=EXIT_RUNTIME
        )
    target = str(args.output or args.path)
    if args.as_json:
        return emit_json(True, "dev compile-interface", {"path": target, "checked": bool(args.check)})
    print(f"[maasp] interface.json {'verified' if args.check else 'compiled'}: {target}")
    return EXIT_OK


def _handle_diag(args: argparse.Namespace) -> int:
    path: Path = args.path
    if not path.is_file():
        return emit_error(
            "dev diag",
            f"Diagnostic log not found: {path}",
            as_json=bool(args.as_json),
            exit_code=EXIT_RUNTIME,
        )
    lines = [ln for ln in path.read_text(encoding="utf-8", errors="replace").splitlines() if ln.strip()]
    tail = lines[-max(1, args.limit) :]
    events: list[Any] = []
    for ln in tail:
        try:
            events.append(json.loads(ln))
        except json.JSONDecodeError:
            events.append({"raw": ln})
    if args.as_json:
        return emit_json(True, "dev diag", {"path": str(path), "count": len(events), "events": events})
    for ev in events:
        print(json.dumps(ev, ensure_ascii=False))
    return EXIT_OK


def _handle_verify(args: argparse.Namespace) -> int:
    script = PROJECT_ROOT / "scripts" / "verify_repo.py"
    if not script.is_file():
        return emit_error(
            "dev verify", f"Verification script not found: {script}", as_json=bool(args.as_json)
        )
    argv = [str(script), *args.scopes]
    if args.final:
        argv.append("--final")
    if args.as_json:
        argv.append("--json")
    prev_argv = sys.argv
    sys.argv = argv
    try:
        runpy.run_path(str(script), run_name="__main__")
        return EXIT_OK
    except SystemExit as exc:
        code = exc.code if isinstance(exc.code, int) else EXIT_RUNTIME
        return EXIT_OK if code == 0 else EXIT_RUNTIME
    finally:
        sys.argv = prev_argv
