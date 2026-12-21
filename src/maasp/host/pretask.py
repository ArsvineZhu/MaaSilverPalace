"""PI v2.7+ pretask launch orchestration backed by L0 maasp.platform.lifecycle."""

from __future__ import annotations

from pathlib import Path
from typing import Any

from maasp.platform.lifecycle import (
    check_uipi_elevation,
    discover_install_paths,
    spawn_detached_process,
)


def run_pretask_launch(
    *,
    mode: str = "check",
    explicit_path: Path | None = None,
    dry_run: bool = False,
) -> dict[str, Any]:
    """Run UIPI elevation check, discover SilverPalace paths, and optionally launch detached."""
    if mode not in {"check", "client", "launcher"}:
        raise ValueError(f"Unsupported pretask launch mode: {mode!r}")

    elevated = bool(check_uipi_elevation())
    discovered = discover_install_paths()
    client_path = explicit_path or discovered.get("client")
    launcher_path = discovered.get("launcher")

    result: dict[str, Any] = {
        "mode": mode,
        "dry_run": dry_run,
        "elevated": elevated,
        "client_path": str(client_path) if client_path else None,
        "launcher_path": str(launcher_path) if launcher_path else None,
        "launched": False,
        "pid": None,
    }

    if mode == "check" or dry_run:
        result["ok"] = True
        return result

    target = client_path if mode == "client" else launcher_path
    if target is None:
        result["ok"] = False
        result["error"] = f"SilverPalace {mode} executable not found."
        return result

    if not elevated:
        result["ok"] = False
        result["error"] = "UIPI elevation required to control elevated SilverPalace client."
        return result

    pid = spawn_detached_process(target)
    result["ok"] = True
    result["launched"] = True
    result["pid"] = pid
    return result
