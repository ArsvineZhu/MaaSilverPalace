from __future__ import annotations

import ctypes
import sys
import time
from collections.abc import Callable
from typing import Any, Protocol

from maa.context import Context
from maa.custom_action import CustomAction

from maasp.platform.controller import find_game_windows
from maasp.platform.runtime import PlatformCustomAction
from maasp.platform.telemetry import RunTelemetry

from .navigation import SP_CLOSE_GAME_CFG

WM_CLOSE = 0x0010


class _SessionLike(Protocol):
    dry_run: bool
    telemetry: RunTelemetry

    def log(self, message: str) -> None: ...


class CloseGamePCAction(PlatformCustomAction):
    """Gracefully close the SilverPalace Win32 client via WM_CLOSE (explicit opt-in only).

    Registered under `SP_CloseGamePC` for both local `Resource` and IPC `AgentServer`.
    """

    NAME = "SP_CloseGamePC"

    def __init__(
        self,
        *,
        session: _SessionLike | Any | None = None,
        dry_run: bool = False,
        telemetry: RunTelemetry | None = None,
        log_fn: Callable[[str], None] | None = None,
    ) -> None:
        super().__init__()
        self._session = session
        self._dry_run = dry_run
        self._telemetry = telemetry
        self._log_fn = log_fn

    def _log(self, message: str) -> None:
        if self._log_fn is not None:
            self._log_fn(message)
        elif self._session is not None and hasattr(self._session, "log"):
            self._session.log(message)

    def _active_telemetry(self) -> RunTelemetry | None:
        if self._telemetry is not None:
            return self._telemetry
        if self._session is not None and hasattr(self._session, "telemetry"):
            tel = self._session.telemetry
            if isinstance(tel, RunTelemetry):
                return tel
        return None

    def run(
        self,
        context: Context,
        argv: CustomAction.RunArg,
    ) -> CustomAction.RunResult:
        t0 = time.perf_counter()
        result = self._run_impl(context, argv)
        tel = self._active_telemetry()
        if tel is not None:
            tel.record_action((time.perf_counter() - t0) * 1000.0)
        return result

    def _run_impl(
        self,
        context: Context,
        argv: CustomAction.RunArg,
    ) -> CustomAction.RunResult:
        params = self.merged_params(context, argv)
        session_dry = bool(getattr(self._session, "dry_run", False)) if self._session is not None else False
        dry_run = bool(params.get("dry_run", False)) or self._dry_run or session_dry

        close_launcher = bool(params.get("close_launcher", False))
        try:
            cfg_node = context.get_node_data(SP_CLOSE_GAME_CFG)
            if isinstance(cfg_node, dict):
                attach = cfg_node.get("attach")
                if isinstance(attach, dict) and "close_launcher" in attach:
                    close_launcher = bool(attach["close_launcher"])
        except Exception:
            pass

        if dry_run:
            self._log(f"SP_CloseGamePC dry-run (close_launcher={close_launcher})")
            return CustomAction.RunResult(success=True)

        if sys.platform != "win32":
            return CustomAction.RunResult(success=False)

        user32 = ctypes.windll.user32
        windows = find_game_windows(class_name="UnrealWindow", window_name_prefix="SilverPalace")
        for win in windows:
            hwnd_val = win.hwnd.value if hasattr(win.hwnd, "value") else win.hwnd
            if hwnd_val:
                user32.PostMessageW(int(hwnd_val), WM_CLOSE, 0, 0)

        if close_launcher:
            for win in find_game_windows(class_name="", window_name_prefix="白银之城"):
                if "Qt" in win.class_name:
                    hwnd_val = win.hwnd.value if hasattr(win.hwnd, "value") else win.hwnd
                    if hwnd_val:
                        user32.PostMessageW(int(hwnd_val), WM_CLOSE, 0, 0)

        timeout_s = self.param_float(params, "exit_timeout_s", 10.0)
        closed = self.poll_until(
            context,
            lambda: not find_game_windows(class_name="UnrealWindow", window_name_prefix="SilverPalace"),
            timeout_s=timeout_s,
            interval_s=0.5,
        )
        self._log(f"SP_CloseGamePC finished (closed={closed}, close_launcher={close_launcher})")
        return CustomAction.RunResult(success=closed)


def create_game_actions(
    *,
    session: Any | None = None,
    dry_run: bool = False,
    telemetry: RunTelemetry | None = None,
) -> dict[str, CustomAction]:
    """Instantiate Layer 1 SilverPalace game-shell custom actions."""
    return {
        CloseGamePCAction.NAME: CloseGamePCAction(
            session=session,
            dry_run=dry_run,
            telemetry=telemetry,
        ),
    }
