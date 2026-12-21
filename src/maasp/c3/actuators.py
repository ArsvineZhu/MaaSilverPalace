"""L1-A open-loop 3C actuators wrapping the Layer 0 InputBus."""

from __future__ import annotations

import time
from collections.abc import Callable, Sequence
from contextlib import AbstractContextManager, nullcontext
from enum import StrEnum

from maasp.c3.layout import C3Layout, KeymapLayout
from maasp.platform import ForegroundLeaseProtocol, InputBusProtocol

CancelCheck = Callable[[], bool]


class MoveDirection(StrEnum):
    """8-way character movement directions."""

    FORWARD = "forward"
    BACKWARD = "backward"
    LEFT = "left"
    RIGHT = "right"
    FORWARD_LEFT = "forward_left"
    FORWARD_RIGHT = "forward_right"
    BACKWARD_LEFT = "backward_left"
    BACKWARD_RIGHT = "backward_right"


class Actuators3C:
    """Open-loop 3C keyboard, camera-delta, and mouse-button combat primitives."""

    def __init__(
        self,
        bus: InputBusProtocol,
        layout: C3Layout,
        *,
        dry_run: bool = False,
    ) -> None:
        self._bus = bus
        self._layout = layout
        self._dry_run = dry_run
        self._log: list[str] = []

    @property
    def action_log(self) -> tuple[str, ...]:
        """Read-only record of executed actuator commands for deterministic verification."""
        return tuple(self._log)

    @property
    def dry_run(self) -> bool:
        return self._dry_run

    @property
    def keymap(self) -> KeymapLayout:
        """Read-only access to the active virtual-key and mouse-button bindings."""
        return self._layout.keymap

    def clear_action_log(self) -> None:
        self._log.clear()

    def foreground_lease(self) -> AbstractContextManager[ForegroundLeaseProtocol | None]:
        """Hold one foreground lease across multiple combat bursts (no-op in dry-run mode)."""
        if self._dry_run:
            return nullcontext(None)
        return self._bus.foreground_lease()

    def _direction_vks(self, direction: MoveDirection, *, sprint: bool) -> tuple[int, ...]:
        km = self._layout.keymap
        mapping: dict[MoveDirection, tuple[int, ...]] = {
            MoveDirection.FORWARD: (km.forward,),
            MoveDirection.BACKWARD: (km.backward,),
            MoveDirection.LEFT: (km.left,),
            MoveDirection.RIGHT: (km.right,),
            MoveDirection.FORWARD_LEFT: (km.forward, km.left),
            MoveDirection.FORWARD_RIGHT: (km.forward, km.right),
            MoveDirection.BACKWARD_LEFT: (km.backward, km.left),
            MoveDirection.BACKWARD_RIGHT: (km.backward, km.right),
        }
        vks = mapping[direction]
        return (*vks, km.sprint) if sprint else vks

    def _record(self, entry: str) -> None:
        self._log.append(entry)

    def _sleep_ms(self, duration_ms: int, cancel_check: CancelCheck | None) -> bool:
        if duration_ms <= 0:
            return not (cancel_check is not None and cancel_check())
        deadline = time.monotonic() + (duration_ms / 1000.0)
        while time.monotonic() < deadline:
            if cancel_check is not None and cancel_check():
                return False
            remaining = deadline - time.monotonic()
            if remaining > 0.0:
                time.sleep(min(0.01, remaining))
        return not (cancel_check is not None and cancel_check())

    def move(
        self,
        direction: MoveDirection,
        duration_ms: int,
        *,
        sprint: bool = False,
        cancel_check: CancelCheck | None = None,
    ) -> bool:
        """Hold 8-way movement keys for ``duration_ms`` milliseconds."""
        if duration_ms <= 0:
            return True
        if cancel_check is not None and cancel_check():
            self._record(f"move:{direction.value}:cancelled")
            return False
        self._record(f"move:{direction.value}:{duration_ms}ms:sprint={sprint}")
        if self._dry_run:
            return True
        vks: Sequence[int] = self._direction_vks(direction, sprint=sprint)
        return self._bus.hold_keys(vks, duration_ms / 1000.0, cancel_check=cancel_check)

    def vault(
        self,
        forward_ms: int,
        *,
        cancel_check: CancelCheck | None = None,
    ) -> bool:
        """Hold forward while triggering a mid-stride jump to clear low obstacles."""
        if forward_ms <= 0:
            return True
        if cancel_check is not None and cancel_check():
            self._record("vault:cancelled")
            return False
        self._record(f"vault:{forward_ms}ms")
        if self._dry_run:
            return True
        km = self._layout.keymap
        tm = self._layout.timing
        delay_ms = min(tm.vault_jump_delay_ms, max(0, forward_ms // 2))
        tail_ms = max(0, forward_ms - delay_ms)
        with self._bus.key_held(km.forward):
            if not self._sleep_ms(delay_ms, cancel_check):
                return False
            self._bus.tap_key(km.jump, hold_ms=tm.vault_jump_hold_ms)
            if not self._sleep_ms(tail_ms, cancel_check):
                return False
        return True

    def tap_interact(self) -> bool:
        """Tap the interact key (F)."""
        self._record("tap_interact")
        if self._dry_run:
            return True
        return self._bus.tap_key(self._layout.keymap.interact, hold_ms=self._layout.timing.interact_hold_ms)

    def tap_lock_on(self) -> bool:
        """Pulse the camera lock-on button (MMB) under a foreground lease."""
        self._record("tap_lock_on")
        if self._dry_run:
            return True
        with self._bus.foreground_lease() as lease:
            if not lease.ownership_valid:
                self._record("tap_lock_on:lease_lost")
                return False
            return lease.mouse_button(
                self._layout.keymap.lock_on_button,
                hold_ms=self._layout.timing.lock_on_hold_ms,
            )

    def tap_mount(self) -> bool:
        """Tap the mount toggle key (V)."""
        self._record("tap_mount")
        if self._dry_run:
            return True
        return self._bus.tap_key(self._layout.keymap.mount, hold_ms=self._layout.timing.interact_hold_ms)

    def switch_party(self, slot_1_to_4: int) -> bool:
        """Switch to party member slot 1..4 via SendInput scancode under foreground lease."""
        if slot_1_to_4 < 1 or slot_1_to_4 > 4:
            raise ValueError(f"slot_1_to_4 must be in [1, 4], got {slot_1_to_4}")
        self._record(f"switch_party:{slot_1_to_4}")
        if self._dry_run:
            return True
        vk = self._layout.keymap.party[slot_1_to_4 - 1]
        with self._bus.foreground_lease() as lease:
            if not lease.ownership_valid:
                self._record(f"switch_party:{slot_1_to_4}:lease_lost")
                return False
            return lease.key_tap(vk, hold_ms=self._layout.timing.party_switch_hold_ms)

    def with_unlocked_cursor(self) -> AbstractContextManager[None]:
        """Hold Alt to unlock the mouse cursor while inside the context block."""
        self._record("with_unlocked_cursor")
        if self._dry_run:
            return nullcontext()
        return self._bus.key_held(self._layout.keymap.unlock_cursor)

    def camera_impulse(self, dx: int, dy: int = 0, *, steps: int = 8) -> bool:
        """Send a relative camera mouse impulse under a foreground ownership lease."""
        if dx == 0 and dy == 0:
            return True
        step_count = max(1, steps)
        self._record(f"camera_impulse:dx={dx}:dy={dy}:steps={step_count}")
        if self._dry_run:
            return True
        with self._bus.foreground_lease() as lease:
            if not lease.ownership_valid:
                self._record("camera_impulse:lease_lost")
                return False
            lease.mouse_delta(dx, dy, steps=step_count)
            return bool(lease.ownership_valid)

    def tap_parry(self, *, hold_ms: int = 0) -> bool:
        """Pulse the parry button (RMB) under a foreground lease."""
        duration_ms = hold_ms if hold_ms > 0 else self._layout.timing.parry_hold_ms
        self._record(f"tap_parry:{duration_ms}ms")
        if self._dry_run:
            return True
        with self._bus.foreground_lease() as lease:
            if not lease.ownership_valid:
                self._record("tap_parry:lease_lost")
                return False
            return lease.mouse_button(self._layout.keymap.parry_button, hold_ms=duration_ms)

    def tap_dodge(self, *, hold_ms: int = 0) -> bool:
        """Tap the dodge/sprint key (LeftShift) via SendInput scancode under a foreground lease."""
        duration_ms = hold_ms if hold_ms > 0 else self._layout.timing.dodge_hold_ms
        self._record(f"tap_dodge:{duration_ms}ms")
        if self._dry_run:
            return True
        with self._bus.foreground_lease() as lease:
            if not lease.ownership_valid:
                self._record("tap_dodge:lease_lost")
                return False
            return lease.key_tap(self._layout.keymap.sprint, hold_ms=duration_ms)

    def combat_burst(
        self,
        *,
        clicks: int,
        click_hold_ms: int,
        click_gap_ms: int,
        lock_on: bool = True,
        parry: bool = False,
        dodge: bool = False,
        cast_skill: bool = True,
        cast_ult: bool = True,
        cancel_check: CancelCheck | None = None,
    ) -> bool:
        """Execute a single combat action burst inside one foreground lease (MMB/RMB/LMB + E/Q)."""
        if cancel_check is not None and cancel_check():
            self._record("combat_burst:cancelled")
            return False
        self._record(
            f"combat_burst:clicks={clicks}:lock_on={lock_on}:"
            f"parry={parry}:dodge={dodge}:skill={cast_skill}:ult={cast_ult}"
        )
        if self._dry_run:
            return True

        km = self._layout.keymap
        tm = self._layout.timing
        with self._bus.foreground_lease() as lease:
            if not lease.ownership_valid:
                self._record("combat_burst:lease_lost")
                return False
            if lock_on:
                lease.mouse_button(km.lock_on_button, hold_ms=tm.lock_on_hold_ms)
            if parry:
                lease.mouse_button(km.parry_button, hold_ms=tm.parry_hold_ms)
            if dodge:
                if parry and not self._sleep_ms(40, cancel_check):
                    return False
                lease.key_tap(km.sprint, hold_ms=tm.dodge_hold_ms)
            for idx in range(max(0, clicks)):
                if cancel_check is not None and cancel_check():
                    return False
                if not lease.ownership_valid:
                    self._record("combat_burst:lease_lost")
                    return False
                lease.mouse_button(km.attack_button, hold_ms=click_hold_ms)
                if idx + 1 < clicks and click_gap_ms > 0 and not self._sleep_ms(click_gap_ms, cancel_check):
                    return False
            if cast_skill:
                if cancel_check is not None and cancel_check():
                    return False
                lease.key_tap(km.skill, hold_ms=tm.skill_hold_ms)
            if cast_ult:
                if cancel_check is not None and cancel_check():
                    return False
                lease.key_tap(km.ult, hold_ms=tm.ult_hold_ms)
            return bool(lease.ownership_valid)
