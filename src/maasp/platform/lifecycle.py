"""PC launcher and game client process lifecycle adapter & CloseGamePC action (Layer 0)."""

from __future__ import annotations

import ctypes
import json
import subprocess
import sys
import time
from collections.abc import Callable, Sequence
from pathlib import Path

from maa.context import Context
from maa.custom_action import CustomAction

from maasp.platform.controller import find_game_windows
from maasp.platform.diag import ErrorCode, MaaSPError
from maasp.platform.runtime import PlatformCustomAction
from maasp.platform.telemetry import RunTelemetry

WM_CLOSE = 0x0010
SP_CLOSE_GAME_CFG = "SP_CloseGame_Cfg"

_CREATE_BREAKAWAY_FROM_JOB = 0x01000000
_CREATE_NEW_PROCESS_GROUP = 0x00000200
_DETACHED_PROCESS = 0x00000008

_COMMON_CLIENT_CANDIDATES: tuple[Path, ...] = (
    Path(r"D:\Games\SilverPalaceLauncherCN\Silver Palace\SilverPalaceClient.exe"),
    Path(r"C:\Program Files\SilverPalaceLauncherCN\Silver Palace\SilverPalaceClient.exe"),
    Path(r"E:\Games\SilverPalaceLauncherCN\Silver Palace\SilverPalaceClient.exe"),
)
_COMMON_LAUNCHER_CANDIDATES: tuple[Path, ...] = (
    Path(r"D:\Games\SilverPalaceLauncherCN\SilverPalaceLauncherCN.exe"),
    Path(r"C:\Program Files\SilverPalaceLauncherCN\SilverPalaceLauncherCN.exe"),
    Path(r"E:\Games\SilverPalaceLauncherCN\SilverPalaceLauncherCN.exe"),
)
_UNINSTALL_SUBKEYS: tuple[str, ...] = (
    r"SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall",
    r"SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall",
)
_TARGET_TOKENS: tuple[str, ...] = ("silverpalace", "silver palace", "白银之城")


def check_uipi_elevation() -> bool:
    """Return True when running elevated on Windows (or True on non-Windows hosts)."""
    if sys.platform != "win32":
        return True
    try:
        return bool(ctypes.windll.shell32.IsUserAnAdmin())
    except Exception:
        return False


def _read_mxu_paths(config_paths: Sequence[Path]) -> tuple[Path | None, Path | None]:
    client_path: Path | None = None
    launcher_path: Path | None = None
    for cfg in config_paths:
        if not cfg.is_file():
            continue
        try:
            payload = json.loads(cfg.read_text(encoding="utf-8"))
        except OSError, json.JSONDecodeError:
            continue
        if not isinstance(payload, dict):
            continue
        for inst in payload.get("instances", []):
            if not isinstance(inst, dict):
                continue
            saved = inst.get("savedDevice")
            prog = saved.get("connectedProgramPath", "") if isinstance(saved, dict) else ""
            if isinstance(prog, str) and prog:
                p = Path(prog)
                for parent in (p.parent, *p.parents):
                    cand = parent / "SilverPalaceClient.exe"
                    if client_path is None and cand.is_file():
                        client_path = cand
                    if launcher_path is None and parent.name.lower().startswith("silverpalace"):
                        found_l = sorted(parent.rglob("SilverPalaceLauncher*.exe"), reverse=True)
                        if found_l:
                            launcher_path = found_l[0]
                            break
    return client_path, launcher_path


def _scan_uninstall_registry() -> tuple[Path | None, Path | None]:
    if sys.platform != "win32":
        return None, None
    import winreg

    client_path: Path | None = None
    launcher_path: Path | None = None
    for root in (winreg.HKEY_LOCAL_MACHINE, winreg.HKEY_CURRENT_USER):
        for subkey in _UNINSTALL_SUBKEYS:
            try:
                with winreg.OpenKey(root, subkey) as key:
                    count, _, _ = winreg.QueryInfoKey(key)
                    for idx in range(count):
                        try:
                            name = winreg.EnumKey(key, idx)
                            with winreg.OpenKey(key, name) as entry:
                                display_name = str(winreg.QueryValueEx(entry, "DisplayName")[0])
                                if not any(tok in display_name.lower() for tok in _TARGET_TOKENS):
                                    continue
                                loc = str(winreg.QueryValueEx(entry, "InstallLocation")[0]).strip().strip('"')
                                base = Path(loc)
                                if not base.is_dir():
                                    continue
                                if client_path is None:
                                    c_hits = sorted(base.rglob("SilverPalaceClient.exe"), reverse=True)
                                    if c_hits:
                                        client_path = c_hits[0]
                                if launcher_path is None:
                                    l_hits = sorted(base.rglob("SilverPalaceLauncher*.exe"), reverse=True)
                                    if l_hits:
                                        launcher_path = l_hits[0]
                        except OSError:
                            continue
            except OSError:
                continue
    return client_path, launcher_path


def discover_install_paths(mxu_config_paths: Sequence[Path] | None = None) -> dict[str, Path | None]:
    """Locate ``client`` and ``launcher`` executables via MXU config, registry, and common paths."""
    mxu_client, mxu_launcher = _read_mxu_paths(mxu_config_paths or ())
    reg_client, reg_launcher = _scan_uninstall_registry()
    client = mxu_client or reg_client or next((p for p in _COMMON_CLIENT_CANDIDATES if p.is_file()), None)
    launcher = (
        mxu_launcher or reg_launcher or next((p for p in _COMMON_LAUNCHER_CANDIDATES if p.is_file()), None)
    )
    return {"client": client, "launcher": launcher}


def _spawn_via_wmi(exe: Path) -> bool:
    ps_exe = str(exe).replace("'", "''")
    ps_cwd = str(exe.parent).replace("'", "''")
    ps_cmd = (
        f"$r = Invoke-CimMethod -ClassName Win32_Process -MethodName Create "
        f"-Arguments @{{ CommandLine = '\"{ps_exe}\"'; CurrentDirectory = '{ps_cwd}' }}; "
        f"if ($r.ReturnValue -ne 0) {{ exit $r.ReturnValue }}"
    )
    proc = subprocess.run(
        ["powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps_cmd],
        capture_output=True,
        text=True,
        timeout=15,
        check=False,
    )
    return proc.returncode == 0


def spawn_detached_process(exe: Path, *, dry_run: bool = False) -> str:
    """Spawn a Job-Object-detached game/launcher process (WMI -> Breakaway Popen -> ShellExecuteW)."""
    resolved = Path(exe)
    if dry_run:
        return "dry_run"
    if not resolved.is_file():
        raise MaaSPError(
            ErrorCode.RESOURCE_LOAD_FAILED,
            f"Executable not found: {resolved}",
            recoverable=False,
        )
    if sys.platform != "win32":
        subprocess.Popen(
            [str(resolved)],
            cwd=str(resolved.parent),
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
        return "posix_popen"

    try:
        if _spawn_via_wmi(resolved):
            return "wmi"
    except OSError, subprocess.SubprocessError:
        pass
    try:
        flags = _CREATE_BREAKAWAY_FROM_JOB | _CREATE_NEW_PROCESS_GROUP | _DETACHED_PROCESS
        subprocess.Popen(
            [str(resolved)],
            cwd=str(resolved.parent),
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            creationflags=flags,
            close_fds=True,
        )
        return "popen_breakaway"
    except OSError:
        pass
    ret = int(ctypes.windll.shell32.ShellExecuteW(None, "open", str(resolved), None, str(resolved.parent), 1))
    if ret > 32:
        return "shellexecute"
    raise MaaSPError(
        ErrorCode.RESOURCE_LOAD_FAILED,
        f"All detached spawn strategies failed (code={ret}) for: {resolved}",
        recoverable=False,
    )


def send_wm_close_to_windows(*, close_launcher: bool = False) -> int:
    """Post Win32 ``WM_CLOSE`` to visible SilverPalace client (and optionally Qt launcher) windows."""
    if sys.platform != "win32":
        return 0
    user32 = ctypes.windll.user32
    sent = 0
    for win in find_game_windows(class_name="UnrealWindow", window_name_prefix="SilverPalace"):
        hwnd_val = win.hwnd.value if hasattr(win.hwnd, "value") else win.hwnd
        if hwnd_val:
            user32.PostMessageW(int(hwnd_val), WM_CLOSE, 0, 0)
            sent += 1
    if close_launcher:
        for win in find_game_windows(class_name="", window_name_prefix="白银之城"):
            if "Qt" in (win.class_name or ""):
                hwnd_val = win.hwnd.value if hasattr(win.hwnd, "value") else win.hwnd
                if hwnd_val:
                    user32.PostMessageW(int(hwnd_val), WM_CLOSE, 0, 0)
                    sent += 1
    return sent


class CloseGamePCAction(PlatformCustomAction):
    """Layer 0 MaaFramework CustomAction ``SP_CloseGamePC`` closing the client via ``WM_CLOSE``."""

    NAME = "SP_CloseGamePC"

    def __init__(
        self,
        *,
        dry_run: bool = False,
        telemetry: RunTelemetry | None = None,
        log_fn: Callable[[str], None] | None = None,
    ) -> None:
        super().__init__()
        self._dry_run = dry_run
        self._telemetry = telemetry
        self._log_fn = log_fn

    def run(self, context: Context, argv: CustomAction.RunArg) -> CustomAction.RunResult:
        t0 = time.perf_counter()
        result = self._run_impl(context, argv)
        if self._telemetry is not None:
            self._telemetry.record_action((time.perf_counter() - t0) * 1000.0)
        return result

    def _run_impl(self, context: Context, argv: CustomAction.RunArg) -> CustomAction.RunResult:
        params = self.merged_params(context, argv)
        dry_run = bool(params.get("dry_run", False)) or self._dry_run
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
            if self._log_fn is not None:
                self._log_fn(f"SP_CloseGamePC dry-run (close_launcher={close_launcher})")
            return CustomAction.RunResult(success=True)
        if sys.platform != "win32":
            return CustomAction.RunResult(success=False)

        send_wm_close_to_windows(close_launcher=close_launcher)
        timeout_s = self.param_float(params, "exit_timeout_s", 10.0)
        closed = self.poll_until(
            context,
            lambda: not find_game_windows(class_name="UnrealWindow", window_name_prefix="SilverPalace"),
            timeout_s=timeout_s,
            interval_s=0.5,
        )
        if self._log_fn is not None:
            self._log_fn(f"SP_CloseGamePC finished (closed={closed}, close_launcher={close_launcher})")
        return CustomAction.RunResult(success=closed)


def create_lifecycle_actions(
    *,
    dry_run: bool = False,
    telemetry: RunTelemetry | None = None,
    log_fn: Callable[[str], None] | None = None,
) -> dict[str, CustomAction]:
    """Instantiate Layer 0 process-lifecycle MaaFramework custom actions."""
    return {
        CloseGamePCAction.NAME: CloseGamePCAction(
            dry_run=dry_run,
            telemetry=telemetry,
            log_fn=log_fn,
        ),
    }
