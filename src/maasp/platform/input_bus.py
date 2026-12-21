"""Centralized 2D controller input and 3D foreground Seize / Win32 SendInput bus (Layer 0)."""

from __future__ import annotations

import ctypes
import sys
import time
from collections.abc import Callable, Generator, Sequence
from contextlib import AbstractContextManager, contextmanager
from dataclasses import dataclass, field
from typing import Any, Literal, Protocol

import numpy as np

from maasp.platform.registry import InputSettings, load_registry
from maasp.platform.viewport import AnchorMode, Viewport

MouseButton = Literal["left", "right", "middle"]

_MOUSE_FLAGS: dict[MouseButton, tuple[int, int]] = {
    "left": (0x0002, 0x0004),
    "right": (0x0008, 0x0010),
    "middle": (0x0020, 0x0040),
}
_MOUSEEVENTF_MOVE = 0x0001
_INPUT_MOUSE = 0
_INPUT_KEYBOARD = 1
_KEYEVENTF_EXTENDEDKEY = 0x0001
_KEYEVENTF_KEYUP = 0x0002
_KEYEVENTF_SCANCODE = 0x0008
_VK_SHIFT = 0x10
_VK_LSHIFT = 0xA0
_EXTENDED_VKS: frozenset[int] = frozenset({0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2D, 0x2E})
_SW_RESTORE = 9
_HWND_NOTOPMOST = -2
_SWP_NOSIZE = 0x0001
_SWP_NOMOVE = 0x0002
_SWP_NOACTIVATE = 0x0010
_SWP_NOTOPMOST_FLAGS = _SWP_NOSIZE | _SWP_NOMOVE | _SWP_NOACTIVATE


def _await_maa_job(result: Any) -> bool:
    """Await a MaaFramework Job or coerce a plain bool return from test stubs."""
    if isinstance(result, bool):
        return result
    wait_fn = getattr(result, "wait", None)
    if callable(wait_fn):
        waited = wait_fn()
        return bool(getattr(waited, "succeeded", True))
    return bool(result)


class Win32NativeBackend(Protocol):
    """Injectable OS backend for foreground focus and relative mouse/button input."""

    def get_foreground_window(self) -> int: ...
    def set_foreground_window(self, hwnd: int) -> bool: ...
    def clear_topmost(self, hwnd: int) -> bool: ...
    def send_mouse_move_delta(self, dx: int, dy: int) -> bool: ...
    def send_mouse_button(self, button: MouseButton, *, down: bool) -> bool: ...
    def send_key(self, vk: int, *, down: bool) -> bool: ...


class RecordingWin32Backend:
    """Deterministic cross-platform stub backend for headless execution and tests."""

    def __init__(self, *, foreground_hwnd: int = 1001) -> None:
        self.foreground_hwnd = foreground_hwnd
        self.events: list[tuple[Any, ...]] = []

    def get_foreground_window(self) -> int:
        return self.foreground_hwnd

    def set_foreground_window(self, hwnd: int) -> bool:
        self.events.append(("set_foreground", hwnd))
        self.foreground_hwnd = hwnd
        return True

    def clear_topmost(self, hwnd: int) -> bool:
        self.events.append(("clear_topmost", hwnd))
        return True

    def send_mouse_move_delta(self, dx: int, dy: int) -> bool:
        self.events.append(("mouse_delta", dx, dy))
        return True

    def send_mouse_button(self, button: MouseButton, *, down: bool) -> bool:
        self.events.append(("mouse_button", button, down))
        return True

    def send_key(self, vk: int, *, down: bool) -> bool:
        self.events.append(("key", int(vk), down))
        return True


def _build_windows_backend() -> Win32NativeBackend:
    if sys.platform != "win32":
        raise RuntimeError("Real Win32 backend is only available on Windows")

    user32 = ctypes.windll.user32

    class _MouseInput(ctypes.Structure):
        _fields_ = [
            ("dx", ctypes.c_long),
            ("dy", ctypes.c_long),
            ("mouseData", ctypes.c_ulong),
            ("dwFlags", ctypes.c_ulong),
            ("time", ctypes.c_ulong),
            ("dwExtraInfo", ctypes.c_size_t),
        ]

    class _KeybdInput(ctypes.Structure):
        _fields_ = [
            ("wVk", ctypes.c_ushort),
            ("wScan", ctypes.c_ushort),
            ("dwFlags", ctypes.c_ulong),
            ("time", ctypes.c_ulong),
            ("dwExtraInfo", ctypes.c_size_t),
        ]

    class _InputUnion(ctypes.Union):
        _fields_ = [("mi", _MouseInput), ("ki", _KeybdInput)]

    class _Input(ctypes.Structure):
        _fields_ = [("type", ctypes.c_ulong), ("union", _InputUnion)]

    class _CtypesWin32Backend:
        def get_foreground_window(self) -> int:
            return int(user32.GetForegroundWindow())

        def clear_topmost(self, hwnd: int) -> bool:
            if hwnd <= 0:
                return True
            return bool(
                user32.SetWindowPos(
                    ctypes.c_void_p(int(hwnd)),
                    ctypes.c_void_p(_HWND_NOTOPMOST),
                    0,
                    0,
                    0,
                    0,
                    _SWP_NOTOPMOST_FLAGS,
                )
            )

        def set_foreground_window(self, hwnd: int) -> bool:
            if hwnd <= 0:
                return False
            if user32.IsIconic(hwnd):
                user32.ShowWindow(hwnd, _SW_RESTORE)
            fg_hwnd = int(user32.GetForegroundWindow())
            if fg_hwnd == hwnd:
                return True
            cur_tid = int(ctypes.windll.kernel32.GetCurrentThreadId())
            fg_tid = int(user32.GetWindowThreadProcessId(fg_hwnd, None)) if fg_hwnd else 0
            tgt_tid = int(user32.GetWindowThreadProcessId(hwnd, None))
            attached_fg = False
            attached_tgt = False
            try:
                if fg_tid and fg_tid != cur_tid:
                    attached_fg = bool(user32.AttachThreadInput(cur_tid, fg_tid, True))
                if tgt_tid and tgt_tid != cur_tid and tgt_tid != fg_tid:
                    attached_tgt = bool(user32.AttachThreadInput(cur_tid, tgt_tid, True))
                user32.BringWindowToTop(hwnd)
                user32.SetForegroundWindow(hwnd)
            finally:
                if attached_tgt:
                    user32.AttachThreadInput(cur_tid, tgt_tid, False)
                if attached_fg:
                    user32.AttachThreadInput(cur_tid, fg_tid, False)
            return int(user32.GetForegroundWindow()) == hwnd

        def _send_mouse(self, dx: int, dy: int, flags: int) -> bool:
            item = _Input(
                type=_INPUT_MOUSE,
                union=_InputUnion(
                    mi=_MouseInput(dx=dx, dy=dy, mouseData=0, dwFlags=flags, time=0, dwExtraInfo=0)
                ),
            )
            return int(user32.SendInput(1, ctypes.byref(item), ctypes.sizeof(_Input))) == 1

        def send_mouse_move_delta(self, dx: int, dy: int) -> bool:
            return self._send_mouse(dx, dy, _MOUSEEVENTF_MOVE)

        def send_mouse_button(self, button: MouseButton, *, down: bool) -> bool:
            down_flag, up_flag = _MOUSE_FLAGS[button]
            return self._send_mouse(0, 0, down_flag if down else up_flag)

        def send_key(self, vk: int, *, down: bool) -> bool:
            mapped_vk = _VK_LSHIFT if int(vk) == _VK_SHIFT else int(vk)
            scan = int(user32.MapVirtualKeyW(mapped_vk, 0))
            flags = _KEYEVENTF_SCANCODE if scan else 0
            if mapped_vk in _EXTENDED_VKS:
                flags |= _KEYEVENTF_EXTENDEDKEY
            if not down:
                flags |= _KEYEVENTF_KEYUP
            item = _Input(
                type=_INPUT_KEYBOARD,
                union=_InputUnion(
                    ki=_KeybdInput(
                        wVk=mapped_vk,
                        wScan=scan,
                        dwFlags=flags,
                        time=0,
                        dwExtraInfo=0,
                    )
                ),
            )
            return int(user32.SendInput(1, ctypes.byref(item), ctypes.sizeof(_Input))) == 1

    return _CtypesWin32Backend()


def default_win32_backend() -> Win32NativeBackend:
    """Return the native Win32 backend on Windows or a recording stub elsewhere."""
    return _build_windows_backend() if sys.platform == "win32" else RecordingWin32Backend()


class ForegroundLeaseProtocol(Protocol):
    """Contract yielded by ``InputBusProtocol.foreground_lease()`` to Layer 1 3C."""

    @property
    def ownership_valid(self) -> bool: ...
    def mouse_delta(self, dx: int, dy: int, steps: int = 1) -> bool: ...
    def mouse_button(self, button: MouseButton, hold_ms: int = 75) -> bool: ...
    def key_tap(self, vk: int, hold_ms: int = 50) -> bool: ...


class InputBusProtocol(Protocol):
    """Layer 0 input and frame capture bus consumed by Layer 1 3C and Layer 2 Router."""

    def capture(self) -> np.ndarray: ...
    def viewport(self) -> Viewport: ...
    def click(
        self,
        x: int,
        y: int,
        *,
        anchor: AnchorMode = AnchorMode.PROPORTIONAL,
        allow_redline: bool = False,
    ) -> bool: ...
    def tap_key(self, vk: int, hold_ms: int = 0) -> bool: ...
    def hold_keys(
        self,
        vks: Sequence[int],
        duration_s: float,
        *,
        cancel_check: Callable[[], bool] | None = None,
    ) -> bool: ...
    def key_held(self, vk: int) -> AbstractContextManager[None]: ...
    def foreground_lease(self) -> AbstractContextManager[ForegroundLeaseProtocol]: ...
    def release_all(self) -> None: ...


@dataclass
class ForegroundLease:
    """Scoped handle for relative mouse deltas and buttons while holding foreground focus."""

    backend: Win32NativeBackend
    target_hwnd: int
    settings: InputSettings
    _held_buttons: set[MouseButton] = field(default_factory=set)
    _held_vks: set[int] = field(default_factory=set)

    @property
    def ownership_valid(self) -> bool:
        return self.target_hwnd <= 0 or self.backend.get_foreground_window() == self.target_hwnd

    def mouse_delta(self, dx: int, dy: int, steps: int = 1) -> bool:
        """Send relative mouse movement split evenly across ``steps``."""
        step_count = max(1, steps)
        sent_x = 0
        sent_y = 0
        ok = True
        for idx in range(1, step_count + 1):
            target_x = round(dx * idx / step_count)
            target_y = round(dy * idx / step_count)
            step_dx = target_x - sent_x
            step_dy = target_y - sent_y
            sent_x = target_x
            sent_y = target_y
            if (step_dx != 0 or step_dy != 0) and not self.backend.send_mouse_move_delta(step_dx, step_dy):
                ok = False
        return ok

    def mouse_button(self, button: MouseButton, hold_ms: int = 75) -> bool:
        """Press, hold, and reliably release a mouse button."""
        duration_ms = hold_ms if hold_ms > 0 else self.settings.mouse_hold_ms
        self._held_buttons.add(button)
        ok_down = self.backend.send_mouse_button(button, down=True)
        try:
            if duration_ms > 0:
                time.sleep(duration_ms / 1000.0)
        finally:
            ok_up = self.backend.send_mouse_button(button, down=False)
            self._held_buttons.discard(button)
        return bool(ok_down and ok_up)

    def key_tap(self, vk: int, hold_ms: int = 50) -> bool:
        """Press, hold, and reliably release a key via native hardware scancode SendInput."""
        code = int(vk)
        duration_ms = hold_ms if hold_ms > 0 else self.settings.key_tap_hold_ms
        self._held_vks.add(code)
        ok_down = self.backend.send_key(code, down=True)
        try:
            if duration_ms > 0:
                time.sleep(duration_ms / 1000.0)
        finally:
            ok_up = self.backend.send_key(code, down=False)
            self._held_vks.discard(code)
        return bool(ok_down and ok_up)

    def release_buttons(self) -> None:
        """Release any mouse buttons and keys still marked as held."""
        for button in list(self._held_buttons):
            try:
                self.backend.send_mouse_button(button, down=False)
            finally:
                self._held_buttons.discard(button)
        for vk in list(self._held_vks):
            try:
                self.backend.send_key(vk, down=False)
            finally:
                self._held_vks.discard(vk)


class InputBus:
    """Single Layer 0 gateway for 2D controller actions and 3D foreground leases."""

    def __init__(
        self,
        controller: Any,
        *,
        hwnd: int | None = None,
        seize: Any | None = None,
        win32: Win32NativeBackend | None = None,
        settings: InputSettings | None = None,
        viewport_override: Viewport | None = None,
    ) -> None:
        self._controller = controller
        if hwnd is not None:
            self._hwnd = int(hwnd)
        else:
            info = getattr(controller, "info", None)
            if (
                isinstance(info, dict)
                and info.get("type") == "win32"
                and isinstance(info.get("hwnd"), int)
                and not isinstance(info.get("hwnd"), bool)
                and info["hwnd"] > 0
            ):
                self._hwnd = int(info["hwnd"])
            else:
                self._hwnd = 0
        self._seize = seize
        self._custom_win32 = win32 is not None
        self._win32 = win32 if win32 is not None else default_win32_backend()
        self._settings = settings if settings is not None else load_registry().input
        self._viewport_override = viewport_override
        self._held_vks: set[int] = set()
        self._active_lease: ForegroundLease | None = None
        self._lease_depth: int = 0
        self._prev_hwnd: int = 0

    def _ensure_seize(self) -> Any | None:
        if self._seize is not None:
            return self._seize
        if self._custom_win32 or self._hwnd <= 0 or sys.platform != "win32":
            return None
        from maa.define import MaaWin32InputMethodEnum

        from maasp.platform.config import Win32ControllerConfig
        from maasp.platform.controller import create_win32_controller

        cfg = Win32ControllerConfig(
            mouse_method=MaaWin32InputMethodEnum.Seize,
            keyboard_method=MaaWin32InputMethodEnum.Seize,
        )
        self._seize = create_win32_controller(self._hwnd, cfg, connect=True)
        return self._seize

    def capture(self) -> np.ndarray:
        """Capture a fresh BGR frame via MaaFramework ``post_screencap`` or stub ``cached_image``."""
        post_sc: Any = getattr(self._controller, "post_screencap", None)
        if callable(post_sc):
            pending: Any = post_sc()
            job: Any = pending.wait()
            if not job.succeeded:
                raise RuntimeError("Controller post_screencap failed.")
            frame = job.get()
            if isinstance(frame, np.ndarray):
                return frame
        cached: Any = getattr(self._controller, "cached_image", None)
        frame = cached() if callable(cached) else cached
        if isinstance(frame, np.ndarray):
            return frame
        raise RuntimeError("Controller returned no valid numpy frame.")

    def viewport(self) -> Viewport:
        """Return the active ``Viewport`` derived from override or captured frame."""
        if self._viewport_override is not None:
            return self._viewport_override
        return Viewport.from_frame(self.capture())

    def click(
        self,
        x: int,
        y: int,
        *,
        anchor: AnchorMode = AnchorMode.PROPORTIONAL,
        allow_redline: bool = False,
    ) -> bool:
        """Project reference coordinates and click after safety redline validation."""
        vp = self.viewport()
        px, py = vp.project_point((x, y), anchor=anchor)
        if not allow_redline:
            vp.assert_click_safe(px, py)
        return _await_maa_job(self._controller.post_click(px, py))

    def tap_key(self, vk: int, hold_ms: int = 0) -> bool:
        """Press and release a virtual key with guaranteed release."""
        if hold_ms <= 0 and hasattr(self._controller, "post_click_key"):
            return _await_maa_job(self._controller.post_click_key(int(vk)))
        duration_ms = hold_ms if hold_ms > 0 else self._settings.key_tap_hold_ms
        self._held_vks.add(vk)
        ok_down = _await_maa_job(self._controller.post_key_down(int(vk)))
        try:
            if duration_ms > 0:
                time.sleep(duration_ms / 1000.0)
        finally:
            ok_up = _await_maa_job(self._controller.post_key_up(int(vk)))
            self._held_vks.discard(vk)
        return ok_down and ok_up

    def hold_keys(
        self,
        vks: Sequence[int],
        duration_s: float,
        *,
        cancel_check: Callable[[], bool] | None = None,
    ) -> bool:
        """Hold one or more keys for ``duration_s`` and release every key in ``finally``."""
        unique_vks = list(dict.fromkeys(int(k) for k in vks))
        if not unique_vks:
            return True
        if duration_s < 0:
            raise ValueError(f"duration_s must be non-negative, got {duration_s}")
        poll_s = max(0.005, self._settings.poll_interval_ms / 1000.0)
        pressed: list[int] = []
        try:
            for vk in unique_vks:
                self._held_vks.add(vk)
                _await_maa_job(self._controller.post_key_down(vk))
                pressed.append(vk)
            deadline = time.monotonic() + duration_s
            while True:
                if cancel_check is not None and cancel_check():
                    return False
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    return True
                time.sleep(min(remaining, poll_s))
        finally:
            for vk in reversed(pressed):
                try:
                    _await_maa_job(self._controller.post_key_up(vk))
                finally:
                    self._held_vks.discard(vk)

    @contextmanager
    def key_held(self, vk: int) -> Generator[None]:
        """Hold ``vk`` for the duration of a context block (e.g., Alt cursor unlock)."""
        code = int(vk)
        self._held_vks.add(code)
        _await_maa_job(self._controller.post_key_down(code))
        try:
            yield
        finally:
            try:
                _await_maa_job(self._controller.post_key_up(code))
            finally:
                self._held_vks.discard(code)

    @contextmanager
    def foreground_lease(self) -> Generator[ForegroundLease]:
        """Acquire foreground focus (re-entrantly), verify ``hwnd``, and restore prior window on exit."""
        if self._lease_depth > 0 and self._active_lease is not None:
            self._lease_depth += 1
            try:
                if not self._active_lease.ownership_valid and self._hwnd > 0:
                    self._win32.set_foreground_window(self._hwnd)
                    self._win32.clear_topmost(self._hwnd)
                    if self._settings.foreground_settle_ms > 0:
                        time.sleep(self._settings.foreground_settle_ms / 1000.0)
                yield self._active_lease
            finally:
                self._lease_depth -= 1
            return

        prev_hwnd = self._win32.get_foreground_window()
        self._prev_hwnd = prev_hwnd
        seize = self._ensure_seize()
        if seize is not None and hasattr(seize, "post_touch_move"):
            _await_maa_job(seize.post_touch_move(640, 360, contact=0, pressure=0))
            if self._hwnd > 0:
                self._win32.clear_topmost(self._hwnd)
        if self._hwnd > 0 and prev_hwnd != self._hwnd:
            self._win32.set_foreground_window(self._hwnd)
            self._win32.clear_topmost(self._hwnd)
            if self._settings.foreground_settle_ms > 0:
                time.sleep(self._settings.foreground_settle_ms / 1000.0)
        lease = ForegroundLease(
            backend=self._win32,
            target_hwnd=self._hwnd,
            settings=self._settings,
        )
        self._active_lease = lease
        self._lease_depth = 1
        try:
            yield lease
        finally:
            self._lease_depth = 0
            try:
                lease.release_buttons()
                self.release_all()
            finally:
                self._active_lease = None
                if seize is not None and hasattr(seize, "post_inactive"):
                    _await_maa_job(seize.post_inactive())
                if self._hwnd > 0:
                    self._win32.clear_topmost(self._hwnd)
                if prev_hwnd and self._hwnd > 0 and prev_hwnd != self._hwnd:
                    self._win32.set_foreground_window(prev_hwnd)

    def release_all(self) -> None:
        """Emergency release for every tracked key and active lease mouse button."""
        if self._active_lease is not None:
            self._active_lease.release_buttons()
        for vk in list(self._held_vks):
            try:
                _await_maa_job(self._controller.post_key_up(vk))
            finally:
                self._held_vks.discard(vk)
