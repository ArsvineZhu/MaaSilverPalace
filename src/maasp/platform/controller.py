from __future__ import annotations

import ctypes
from collections.abc import Callable
from pathlib import Path
from typing import Any

import cv2
import numpy as np
from maa.controller import Controller, CustomController, Win32Controller
from maa.toolkit import DesktopWindow, Toolkit

from .config import Win32ControllerConfig


class WindowNotFoundError(RuntimeError):
    """Raised when the target SilverPalace game window cannot be located."""


def find_game_windows(
    *,
    class_name: str = "UnrealWindow",
    window_name_prefix: str = "SilverPalace",
) -> list[DesktopWindow]:
    """Discover matching SilverPalace desktop windows via MaaToolkit."""
    matches: list[DesktopWindow] = []
    for win in Toolkit.find_desktop_windows():
        if class_name and win.class_name != class_name:
            continue
        if window_name_prefix and not win.window_name.startswith(window_name_prefix):
            continue
        matches.append(win)
    return matches


def find_game_window(config: Win32ControllerConfig | None = None) -> DesktopWindow:
    """Return the first matching SilverPalace desktop window or raise WindowNotFoundError."""
    cfg = config or Win32ControllerConfig()
    windows = find_game_windows(
        class_name=cfg.class_name,
        window_name_prefix=cfg.window_name_prefix,
    )
    if not windows:
        raise WindowNotFoundError(
            f"No desktop window matched class_name={cfg.class_name!r}, "
            f"window_name_prefix={cfg.window_name_prefix!r}."
        )
    return windows[0]


def create_win32_controller(
    window_or_hwnd: DesktopWindow | ctypes.c_void_p | int | None = None,
    config: Win32ControllerConfig | None = None,
    *,
    connect: bool = False,
) -> Win32Controller:
    """Build a configured MaaFramework 6.0 Win32Controller for SilverPalace.

    Defaults to FramePool screencap and SendMessageWithCursorPos input (verified for
    UnrealWindow without stealing foreground focus), scaled to 720p short side (1280x720).
    """
    cfg = config or Win32ControllerConfig()
    if window_or_hwnd is None:
        hwnd: ctypes.c_void_p | int = find_game_window(cfg).hwnd
    elif isinstance(window_or_hwnd, DesktopWindow):
        hwnd = window_or_hwnd.hwnd
    else:
        hwnd = window_or_hwnd

    controller = Win32Controller(
        hWnd=hwnd,
        screencap_method=int(cfg.screencap_method),
        mouse_method=int(cfg.mouse_method),
        keyboard_method=int(cfg.keyboard_method),
    )

    if cfg.screenshot_target_short_side > 0:
        controller.set_screenshot_target_short_side(cfg.screenshot_target_short_side)

    if connect:
        job = controller.post_connection().wait()
        if not job.succeeded:
            raise RuntimeError(
                f"Failed to connect Win32Controller (hwnd={hwnd!r}, "
                f"screencap={cfg.screencap_method.name}, "
                f"mouse={cfg.mouse_method.name}, keyboard={cfg.keyboard_method.name})."
            )

    return controller


def capture_frame(controller: Controller) -> np.ndarray:
    """Capture a single BGR frame via the given MaaFramework controller."""
    job = controller.post_screencap().wait()
    if not job.succeeded:
        raise RuntimeError("Controller screencap failed.")
    return job.get()


def save_screenshot(image_bgr: np.ndarray, output_path: str | Path) -> Path:
    """Save a BGR numpy array screenshot as an RGB PNG file."""
    path = Path(output_path)
    path.parent.mkdir(parents=True, exist_ok=True)
    if image_bgr.ndim != 3 or image_bgr.shape[2] < 3:
        raise ValueError(f"Expected HxWx3 BGR image, got shape {image_bgr.shape}.")
    ok, encoded = cv2.imencode(".png", image_bgr[:, :, :3])
    if not ok:
        raise RuntimeError(f"Failed to encode screenshot PNG for {path}.")
    path.write_bytes(encoded.tobytes())
    return path


class StaticImageController(CustomController):
    """In-memory CustomController for headless tests and offline pipeline replay.

    maafw 6.0.0 wheels do not bundle MaaDbgControlUnit.dll, so feeding synthetic or
    recorded BGR frames through CustomController is the supported offline test path.
    """

    def __init__(
        self,
        image_or_provider: np.ndarray | Callable[[], np.ndarray],
        *,
        uuid: str = "maasp-static-controller",
    ) -> None:
        super().__init__()
        self._provider: Callable[[], np.ndarray] = (
            image_or_provider if callable(image_or_provider) else (lambda: image_or_provider)
        )
        self._uuid = uuid
        self.events: list[tuple[str, dict[str, Any]]] = []

    def connect(self) -> bool:
        self.events.append(("connect", {}))
        return True

    def request_uuid(self) -> str:
        return self._uuid

    def start_app(self, intent: str) -> bool:
        self.events.append(("start_app", {"intent": intent}))
        return True

    def stop_app(self, intent: str) -> bool:
        self.events.append(("stop_app", {"intent": intent}))
        return True

    def screencap(self) -> np.ndarray:
        frame = self._provider()
        return np.ascontiguousarray(frame, dtype=np.uint8)

    def click(self, x: int, y: int) -> bool:
        self.events.append(("click", {"x": x, "y": y}))
        return True

    def swipe(self, x1: int, y1: int, x2: int, y2: int, duration: int) -> bool:
        self.events.append(("swipe", {"x1": x1, "y1": y1, "x2": x2, "y2": y2, "duration": duration}))
        return True

    def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
        self.events.append(("touch_down", {"contact": contact, "x": x, "y": y, "pressure": pressure}))
        return True

    def touch_move(self, contact: int, x: int, y: int, pressure: int) -> bool:
        self.events.append(("touch_move", {"contact": contact, "x": x, "y": y, "pressure": pressure}))
        return True

    def touch_up(self, contact: int) -> bool:
        self.events.append(("touch_up", {"contact": contact}))
        return True

    def click_key(self, keycode: int) -> bool:
        self.events.append(("click_key", {"keycode": keycode}))
        return True

    def input_text(self, text: str) -> bool:
        self.events.append(("input_text", {"text": text}))
        return True

    def key_down(self, keycode: int) -> bool:
        self.events.append(("key_down", {"keycode": keycode}))
        return True

    def key_up(self, keycode: int) -> bool:
        self.events.append(("key_up", {"keycode": keycode}))
        return True
