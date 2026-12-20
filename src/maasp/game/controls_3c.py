from __future__ import annotations

import ctypes
import sys
import time
from collections.abc import Callable, Generator
from contextlib import contextmanager
from dataclasses import dataclass
from enum import StrEnum

from maa.controller import Controller
from maa.define import MaaWin32InputMethodEnum

from maasp.platform.config import Win32ControllerConfig
from maasp.platform.controller import create_win32_controller, find_game_window

# ---------------------------------------------------------------------------
# Win32 SendInput mouse button helpers (for 3D locked-cursor combat actions)
# ---------------------------------------------------------------------------

_INPUT_MOUSE = 0
_MOUSEEVENTF_LEFTDOWN = 0x0002
_MOUSEEVENTF_LEFTUP = 0x0004
_MOUSEEVENTF_RIGHTDOWN = 0x0008
_MOUSEEVENTF_RIGHTUP = 0x0010
_MOUSEEVENTF_MIDDLEDOWN = 0x0020
_MOUSEEVENTF_MIDDLEUP = 0x0040
_SW_RESTORE = 9


class _MOUSEINPUT(ctypes.Structure):
    _fields_ = [
        ("dx", ctypes.c_long),
        ("dy", ctypes.c_long),
        ("mouseData", ctypes.c_ulong),
        ("dwFlags", ctypes.c_ulong),
        ("time", ctypes.c_ulong),
        ("dwExtraInfo", ctypes.c_size_t),
    ]


class _INPUT_UNION(ctypes.Union):
    _fields_ = [("mi", _MOUSEINPUT)]


class _INPUT(ctypes.Structure):
    _fields_ = [
        ("type", ctypes.c_ulong),
        ("union", _INPUT_UNION),
    ]


_MOUSE_BUTTON_FLAGS: dict[str, tuple[int, int]] = {
    "left": (_MOUSEEVENTF_LEFTDOWN, _MOUSEEVENTF_LEFTUP),
    "right": (_MOUSEEVENTF_RIGHTDOWN, _MOUSEEVENTF_RIGHTUP),
    "middle": (_MOUSEEVENTF_MIDDLEDOWN, _MOUSEEVENTF_MIDDLEUP),
}


def send_mouse_button(
    button: str,
    hold_ms: int = 80,
    *,
    sleep_fn: Callable[[float], None] = time.sleep,
) -> None:
    """Press and release a Win32 mouse button via SendInput (works under 3D cursor lock)."""
    if sys.platform != "win32":
        raise RuntimeError("send_mouse_button is only supported on Windows.")
    key = button.strip().lower()
    if key not in _MOUSE_BUTTON_FLAGS:
        valid = ", ".join(sorted(_MOUSE_BUTTON_FLAGS))
        raise ValueError(f"Unknown mouse button {button!r}. Valid values: {valid}")

    down_flag, up_flag = _MOUSE_BUTTON_FLAGS[key]
    user32 = ctypes.windll.user32
    input_size = ctypes.sizeof(_INPUT)

    down_inp = _INPUT(
        type=_INPUT_MOUSE,
        union=_INPUT_UNION(mi=_MOUSEINPUT(0, 0, 0, down_flag, 0, 0)),
    )
    up_inp = _INPUT(
        type=_INPUT_MOUSE,
        union=_INPUT_UNION(mi=_MOUSEINPUT(0, 0, 0, up_flag, 0, 0)),
    )
    user32.SendInput(1, ctypes.byref(down_inp), input_size)
    try:
        if hold_ms > 0:
            sleep_fn(hold_ms / 1000.0)
    finally:
        user32.SendInput(1, ctypes.byref(up_inp), input_size)


# ---------------------------------------------------------------------------
# Verified SilverPalace 3C keymap (extracted from Settings -> 键鼠)
# ---------------------------------------------------------------------------


class MoveDirection(StrEnum):
    """Supported 8-way horizontal 3D movement directions."""

    FORWARD = "forward"
    BACKWARD = "backward"
    LEFT = "left"
    RIGHT = "right"
    FORWARD_LEFT = "forward_left"
    FORWARD_RIGHT = "forward_right"
    BACKWARD_LEFT = "backward_left"
    BACKWARD_RIGHT = "backward_right"


@dataclass(frozen=True)
class KeyMap3C:
    """Default SilverPalace PC 3C virtual-key codes (verified in Settings -> 键鼠)."""

    forward: int = 0x57  # W (向前移动)
    backward: int = 0x53  # S (向后移动)
    left: int = 0x41  # A (向左移动)
    right: int = 0x44  # D (向右移动)
    walk_toggle: int = 0x11  # Ctrl (走/跑切换)
    dash: int = 0x10  # Shift (冲刺)
    jump: int = 0x20  # Space (跳跃)
    skill: int = 0x45  # E (技能)
    ultimate: int = 0x51  # Q (绝技)
    interact: int = 0x46  # F (拾取/交互)
    quest_track: int = 0x47  # G (任务追踪)
    mount: int = 0x56  # V (召唤马匹/下马)
    release_cursor: int = 0x12  # Alt (释放光标)
    party_slots: tuple[int, int, int, int] = (0x31, 0x32, 0x33, 0x34)  # 1, 2, 3, 4
    attack_button: str = "left"  # LMB (普通攻击)
    parry_button: str = "right"  # RMB (化解)
    lock_on_button: str = "middle"  # MMB (视角/锁定 / 观察)

    def direction_keys(self, direction: MoveDirection | str) -> tuple[int, ...]:
        """Resolve an 8-way direction name to its underlying VK tuple."""
        d = MoveDirection(direction.strip().lower()) if isinstance(direction, str) else direction
        mapping: dict[MoveDirection, tuple[int, ...]] = {
            MoveDirection.FORWARD: (self.forward,),
            MoveDirection.BACKWARD: (self.backward,),
            MoveDirection.LEFT: (self.left,),
            MoveDirection.RIGHT: (self.right,),
            MoveDirection.FORWARD_LEFT: (self.forward, self.left),
            MoveDirection.FORWARD_RIGHT: (self.forward, self.right),
            MoveDirection.BACKWARD_LEFT: (self.backward, self.left),
            MoveDirection.BACKWARD_RIGHT: (self.backward, self.right),
        }
        return mapping[d]


DEFAULT_KEYMAP_3C = KeyMap3C()


# ---------------------------------------------------------------------------
# Layer 1 3C action controller
# ---------------------------------------------------------------------------


class Controls3C:
    """Layer 1 3D character control primitives for SilverPalace.

    Keyboard movement/skills use the provided MaaFramework ``Controller``
    (compatible with non-intrusive ``SendMessageWithCursorPos`` and offline
    ``StaticImageController``). Mouse-button combat primitives (LMB attack,
    RMB parry, MMB lock-on) use foreground ``SendInput`` with guaranteed
    ``post_inactive()`` focus release unless an injectable ``mouse_button_fn``
    or ``dry_run=True`` is configured.
    """

    def __init__(
        self,
        controller: Controller,
        *,
        hwnd: int | None = None,
        seize_controller: Controller | None = None,
        keymap: KeyMap3C = DEFAULT_KEYMAP_3C,
        mouse_button_fn: Callable[[str, int], None] | None = None,
        dry_run: bool = False,
        sleep_fn: Callable[[float], None] = time.sleep,
    ) -> None:
        self._controller = controller
        self._hwnd = hwnd
        self._seize_controller = seize_controller
        self._keymap = keymap
        self._mouse_button_fn = mouse_button_fn
        self._dry_run = dry_run
        self._sleep = sleep_fn
        self._action_log: list[str] = []

    @property
    def keymap(self) -> KeyMap3C:
        return self._keymap

    @property
    def action_log(self) -> tuple[str, ...]:
        """Read-only trace of 3C primitives executed on this instance."""
        return tuple(self._action_log)

    def clear_action_log(self) -> None:
        self._action_log.clear()

    def _record(self, entry: str) -> None:
        self._action_log.append(entry)

    def _resolve_seize_controller(self) -> Controller | None:
        if self._dry_run or self._mouse_button_fn is not None or sys.platform != "win32":
            return None
        if self._seize_controller is not None:
            return self._seize_controller
        target_hwnd = self._hwnd
        if target_hwnd is None:
            win = find_game_window()
            raw = win.hwnd.value if hasattr(win.hwnd, "value") else win.hwnd
            target_hwnd = int(raw) if raw is not None else None
            self._hwnd = target_hwnd
        if target_hwnd is None:
            return None
        cfg = Win32ControllerConfig(
            mouse_method=MaaWin32InputMethodEnum.Seize,
            keyboard_method=MaaWin32InputMethodEnum.Seize,
        )
        self._seize_controller = create_win32_controller(target_hwnd, cfg, connect=True)
        return self._seize_controller

    @contextmanager
    def _foreground_combat_session(self) -> Generator[None]:
        if self._dry_run or self._mouse_button_fn is not None or sys.platform != "win32":
            yield
            return
        user32 = ctypes.windll.user32
        prev_fg = int(user32.GetForegroundWindow())
        seize = self._resolve_seize_controller()
        try:
            if seize is not None:
                seize.post_touch_move(640, 360, contact=0, pressure=0).wait()
                self._sleep(0.08)
            if self._hwnd is not None and int(user32.GetForegroundWindow()) != self._hwnd:
                user32.ShowWindow(self._hwnd, _SW_RESTORE)
                user32.SetForegroundWindow(self._hwnd)
                self._sleep(0.08)
            yield
        finally:
            if seize is not None:
                seize.post_inactive().wait()
            if prev_fg and prev_fg != self._hwnd:
                user32.SetForegroundWindow(prev_fg)

    def _tap_key(self, vk: int, hold_ms: int = 0) -> bool:
        if self._dry_run:
            return True
        if hold_ms <= 0:
            return bool(self._controller.post_click_key(vk).wait().succeeded)
        ok_down = bool(self._controller.post_key_down(vk).wait().succeeded)
        try:
            self._sleep(hold_ms / 1000.0)
        finally:
            ok_up = bool(self._controller.post_key_up(vk).wait().succeeded)
        return ok_down and ok_up

    def _press_mouse(self, button: str, hold_ms: int) -> bool:
        if self._dry_run:
            return True
        if self._mouse_button_fn is not None:
            self._mouse_button_fn(button, hold_ms)
            return True
        send_mouse_button(button, hold_ms, sleep_fn=self._sleep)
        return True

    def move(
        self,
        direction: MoveDirection | str,
        duration_ms: int,
        *,
        sprint: bool = False,
    ) -> bool:
        """Hold directional movement key(s) for ``duration_ms`` with guaranteed release."""
        if duration_ms < 0:
            raise ValueError(f"duration_ms must be >= 0, got {duration_ms}.")
        keys = self._keymap.direction_keys(direction)
        dir_label = direction.value if isinstance(direction, MoveDirection) else direction.strip().lower()
        self._record(f"move({dir_label}, {duration_ms}ms, sprint={sprint})")
        if self._dry_run or duration_ms == 0:
            return True

        pressed: list[int] = []
        ok = True
        try:
            for vk in keys:
                if not self._controller.post_key_down(vk).wait().succeeded:
                    ok = False
                pressed.append(vk)
            if sprint and not self._controller.post_click_key(self._keymap.dash).wait().succeeded:
                # Default SilverPalace setting: 角色冲刺模式 = 疾跑维持 (single Shift tap toggles sprint)
                ok = False
            self._sleep(duration_ms / 1000.0)
        finally:
            for vk in reversed(pressed):
                self._controller.post_key_up(vk).wait()
        return ok

    def dash(
        self,
        direction: MoveDirection | str | None = None,
        *,
        hold_ms: int = 120,
    ) -> bool:
        """Trigger a dash/dodge (Shift), optionally biased in a movement direction."""
        label = direction.value if isinstance(direction, MoveDirection) else (direction or "neutral")
        self._record(f"dash({label})")
        if self._dry_run:
            return True
        if direction is None:
            return self._tap_key(self._keymap.dash)

        keys = self._keymap.direction_keys(direction)
        pressed: list[int] = []
        ok = True
        try:
            for vk in keys:
                ok = bool(self._controller.post_key_down(vk).wait().succeeded) and ok
                pressed.append(vk)
            ok = self._tap_key(self._keymap.dash) and ok
            if hold_ms > 0:
                self._sleep(hold_ms / 1000.0)
        finally:
            for vk in reversed(pressed):
                self._controller.post_key_up(vk).wait()
        return ok

    def jump(self) -> bool:
        """Tap Jump (Space)."""
        self._record("jump()")
        return self._tap_key(self._keymap.jump)

    def attack(self, *, hold_ms: int = 80, _in_session: bool = False) -> bool:
        """Perform Normal Attack (LMB); short tap or hold chains preset combos in Simplified Mode."""
        if hold_ms < 0:
            raise ValueError(f"hold_ms must be >= 0, got {hold_ms}.")
        self._record(f"attack(hold_ms={hold_ms})")
        if _in_session:
            return self._press_mouse(self._keymap.attack_button, hold_ms)
        with self._foreground_combat_session():
            return self._press_mouse(self._keymap.attack_button, hold_ms)

    def parry(self, *, hold_ms: int = 80, _in_session: bool = False) -> bool:
        """Perform Parry / Deflect (RMB, 化解)."""
        if hold_ms < 0:
            raise ValueError(f"hold_ms must be >= 0, got {hold_ms}.")
        self._record(f"parry(hold_ms={hold_ms})")
        if _in_session:
            return self._press_mouse(self._keymap.parry_button, hold_ms)
        with self._foreground_combat_session():
            return self._press_mouse(self._keymap.parry_button, hold_ms)

    def skill(self, *, hold_ms: int = 0) -> bool:
        """Trigger Elemental/Resonance Skill (E, 技能)."""
        if hold_ms < 0:
            raise ValueError(f"hold_ms must be >= 0, got {hold_ms}.")
        self._record(f"skill(hold_ms={hold_ms})")
        return self._tap_key(self._keymap.skill, hold_ms=hold_ms)

    def ultimate(self) -> bool:
        """Trigger Ultimate / Burst (Q, 绝技)."""
        self._record("ultimate()")
        return self._tap_key(self._keymap.ultimate)

    def switch_character(self, slot: int) -> bool:
        """Switch active party member to 1-indexed slot in {1, 2, 3, 4}."""
        if slot not in (1, 2, 3, 4):
            raise ValueError(f"Character slot must be 1..4, got {slot}.")
        self._record(f"switch_character({slot})")
        vk = self._keymap.party_slots[slot - 1]
        return self._tap_key(vk)

    def interact(self) -> bool:
        """Tap Interact / Pickup (F, 拾取/交互)."""
        self._record("interact()")
        return self._tap_key(self._keymap.interact)

    def lock_on(self, *, _in_session: bool = False) -> bool:
        """Toggle/re-center combat target lock-on (MMB)."""
        self._record("lock_on()")
        if _in_session:
            return self._press_mouse(self._keymap.lock_on_button, 60)
        with self._foreground_combat_session():
            return self._press_mouse(self._keymap.lock_on_button, 60)

    def simplified_combat_cycle(
        self,
        *,
        cycles: int = 1,
        attack_hold_ms: int = 380,
        attack_bursts: int = 3,
        interval_ms: int = 100,
        include_parry: bool = True,
        include_skill: bool = True,
        include_ultimate: bool = True,
        include_dash: bool = False,
        stop_check: Callable[[], bool] | None = None,
    ) -> int:
        """Execute combat loop tailored for SilverPalace's Simplified Mode (简化模式).

        In Simplified Mode (with 辅助化解 / 进攻辅助 / 自动释放处决 / 自动释放大招 /
        自动释放切人 enabled), tapping or holding LMB drives the preset combo
        sequence, auto-executes, auto-ultimates, and auto-switches party members.
        An inline RMB parry (``include_parry=True``) clears live slow-motion ``化解``
        QTE prompts immediately, and optional E/Q taps serve as fallbacks.

        Returns the number of completed cycles (exits early if ``stop_check()``
        returns True).
        """
        if cycles < 1:
            raise ValueError(f"cycles must be >= 1, got {cycles}.")
        if attack_bursts < 1:
            raise ValueError(f"attack_bursts must be >= 1, got {attack_bursts}.")

        completed = 0
        with self._foreground_combat_session():
            for _ in range(cycles):
                if stop_check is not None and stop_check():
                    break
                if include_parry:
                    if stop_check is not None and stop_check():
                        return completed
                    self.parry(hold_ms=80, _in_session=True)
                    if interval_ms > 0 and not self._dry_run:
                        self._sleep(interval_ms / 1000.0)
                for _ in range(attack_bursts):
                    if stop_check is not None and stop_check():
                        return completed
                    self.attack(hold_ms=attack_hold_ms, _in_session=True)
                    if interval_ms > 0 and not self._dry_run:
                        self._sleep(interval_ms / 1000.0)
                if include_skill:
                    if stop_check is not None and stop_check():
                        return completed
                    self.skill()
                    if interval_ms > 0 and not self._dry_run:
                        self._sleep(interval_ms / 1000.0)
                if include_ultimate:
                    if stop_check is not None and stop_check():
                        return completed
                    self.ultimate()
                    if interval_ms > 0 and not self._dry_run:
                        self._sleep(interval_ms / 1000.0)
                if include_dash:
                    if stop_check is not None and stop_check():
                        return completed
                    self.dash()
                completed += 1
        return completed
