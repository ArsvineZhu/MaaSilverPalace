"""L1 unified high-frequency (zero-OCR hot loop, aggressive DPS) 3D combat kernel."""

from __future__ import annotations

import time
from collections.abc import Callable
from dataclasses import dataclass
from typing import Any, Literal

import numpy as np

from maasp.c3.actuators import Actuators3C, CancelCheck, MoveDirection
from maasp.c3.layout import C3Layout
from maasp.c3.minimap import MinimapRadarSensor
from maasp.c3.qte import CombatQteSensor
from maasp.platform import ForegroundLeaseProtocol
from maasp.platform.controller import capture_frame

KernelStopReason = Literal["exit_predicate", "timeout", "cancelled"]


@dataclass(frozen=True, slots=True)
class CombatKernelConfig:
    """Wall-clock tuning knobs for the unified Simplified-Mode 3D combat kernel."""

    max_duration_s: float = 150.0
    attack_hold_ms: int = 28
    parry_hold_ms: int = 35
    dodge_hold_ms: int = 40
    main_dps_slot: int = 0
    main_dps_interval_s: float = 2.5
    skill_interval_s: float = 0.85
    ult_interval_s: float = 1.6
    include_skill: bool = True
    include_ultimate: bool = True
    state_check_interval_s: float = 1.8
    no_enemy_exit_streak: int = 8
    gap_close_interval_s: float = 1.2
    gap_close_move_ms: int = 220
    hot_sleep_s: float = 0.005
    lock_on_initial: bool = True


@dataclass(frozen=True, slots=True)
class CombatKernelResult[ExitT]:
    """Execution summary returned when CombatKernel leaves an active encounter."""

    stop_reason: KernelStopReason
    exit_value: ExitT | None
    ticks: int
    parries: int
    dodges: int
    pre_alerts: int
    gap_closes: int
    elapsed_s: float
    last_frame: np.ndarray | None = None


def _signed_bearing_deg(bearing_deg: float) -> float:
    return ((bearing_deg + 180.0) % 360.0) - 180.0


class CombatKernel:
    """High-speed 20-30 Hz QTE/radar-driven combat loop with relentless offense.

    Hot-tick priority inside one foreground lease (guaranteed HWND_NOTOPMOST cleanup):
      1. Zero-OCR `[RMB]` parry / `[Shift]` dodge (context-boosted on minimap pre-alert).
      2. Aggressive short `LMB` tap even during minimap pre-alert (NEVER pauses DPS;
         suppresses only slow E/Q, party-switch, gap-close, and OCR exit checks).
      3. Wall-clock radar-driven gap closing for distant inner blips or off-map rim arcs.
      4. Wall-clock Main-DPS return (`1..4`) and aggressive `E`/`Q` casts whenever safe.
    """

    def __init__(
        self,
        controller: Any,
        actuators: Actuators3C,
        layout: C3Layout,
        *,
        radar_sensor: MinimapRadarSensor | None = None,
        qte_sensor: CombatQteSensor | None = None,
        sleep_fn: Callable[[float], None] = time.sleep,
        clock_fn: Callable[[], float] = time.monotonic,
    ) -> None:
        self._controller = controller
        self._actuators = actuators
        self._layout = layout
        self._radar = radar_sensor or MinimapRadarSensor(layout)
        self._qte = qte_sensor or CombatQteSensor(layout)
        self._sleep = sleep_fn
        self._clock = clock_fn

    def _dispatch_parry(self, lease: ForegroundLeaseProtocol | None, hold_ms: int) -> bool:
        if lease is not None:
            return bool(lease.mouse_button(self._actuators.keymap.parry_button, hold_ms=hold_ms))
        return self._actuators.tap_parry(hold_ms=hold_ms)

    def _dispatch_dodge(self, lease: ForegroundLeaseProtocol | None, hold_ms: int) -> bool:
        if lease is not None:
            return bool(lease.key_tap(self._actuators.keymap.sprint, hold_ms=hold_ms))
        return self._actuators.tap_dodge(hold_ms=hold_ms)

    def _dispatch_attack(self, lease: ForegroundLeaseProtocol | None, hold_ms: int) -> bool:
        if lease is not None:
            return bool(lease.mouse_button(self._actuators.keymap.attack_button, hold_ms=hold_ms))
        return self._actuators.combat_burst(
            clicks=1,
            click_hold_ms=hold_ms,
            click_gap_ms=0,
            lock_on=False,
            parry=False,
            dodge=False,
            cast_skill=False,
            cast_ult=False,
        )

    def _dispatch_gap_close(
        self,
        lease: ForegroundLeaseProtocol | None,
        bearing_deg: float | None,
        move_ms: int,
        cancel_check: CancelCheck | None,
    ) -> None:
        km = self._actuators.keymap
        if lease is not None:
            lease.mouse_button(km.lock_on_button, hold_ms=self._layout.timing.lock_on_hold_ms)
            if bearing_deg is not None:
                signed = _signed_bearing_deg(bearing_deg)
                if signed < -40.0:
                    lease.key_tap(km.left, hold_ms=160)
                elif signed > 40.0:
                    lease.key_tap(km.right, hold_ms=160)
            lease.key_tap(km.forward, hold_ms=move_ms)
            return
        self._actuators.tap_lock_on()
        self._actuators.move(MoveDirection.FORWARD, move_ms, sprint=False, cancel_check=cancel_check)

    def run[ExitT](
        self,
        config: CombatKernelConfig,
        *,
        check_exit: Callable[[np.ndarray], ExitT | None],
        on_tick: Callable[[int, Actuators3C], None] | None = None,
        cancel_check: CancelCheck | None = None,
    ) -> CombatKernelResult[ExitT]:
        """Run active 3D combat until ``check_exit`` returns non-None, timeout, or cancel."""
        t_start = self._clock()
        deadline = t_start + max(1.0, config.max_duration_s)
        cooldown_s = max(0.0, self._layout.qte_icons.cooldown_ms / 1000.0)
        melee_r = self._layout.minimap.radar.melee_radius_px

        last_parry_ts = -1e9
        last_dodge_ts = -1e9
        last_skill_ts = -1e9
        last_ult_ts = -1e9
        last_main_dps_ts = -1e9
        last_gap_close_ts = t_start
        last_exit_check_ts = t_start
        no_enemy_streak = 0
        ticks = 0
        parries = 0
        dodges = 0
        pre_alerts = 0
        gap_closes = 0

        with self._actuators.foreground_lease() as lease:
            if config.lock_on_initial and (lease is None or lease.ownership_valid):
                if lease is not None:
                    lease.mouse_button(
                        self._actuators.keymap.lock_on_button,
                        hold_ms=self._layout.timing.lock_on_hold_ms,
                    )
                else:
                    self._actuators.tap_lock_on()

            while True:
                now = self._clock()
                if cancel_check is not None and cancel_check():
                    return CombatKernelResult(
                        "cancelled", None, ticks, parries, dodges, pre_alerts, gap_closes, now - t_start
                    )
                if now >= deadline:
                    return CombatKernelResult(
                        "timeout", None, ticks, parries, dodges, pre_alerts, gap_closes, now - t_start
                    )

                frame = capture_frame(self._controller)
                radar = self._radar.sense(frame)
                qte = self._qte.sense(frame, radar=radar)

                if radar.has_enemies:
                    no_enemy_streak = 0
                else:
                    no_enemy_streak += 1

                # NEVER run OCR exit check during active parry/dodge telegraph windows
                if (
                    not radar.any_attack_telegraph
                    and not qte.any_cue
                    and (
                        (now - last_exit_check_ts) >= config.state_check_interval_s
                        or no_enemy_streak >= config.no_enemy_exit_streak
                    )
                ):
                    last_exit_check_ts = now
                    no_enemy_streak = 0
                    exit_val = check_exit(frame)
                    if exit_val is not None:
                        return CombatKernelResult(
                            "exit_predicate",
                            exit_val,
                            ticks,
                            parries,
                            dodges,
                            pre_alerts,
                            gap_closes,
                            self._clock() - t_start,
                            last_frame=frame,
                        )

                if on_tick is not None:
                    on_tick(ticks, self._actuators)

                # Yield gently if the user explicitly clicked away from the game window
                if lease is not None and not lease.ownership_valid:
                    ticks += 1
                    self._sleep(0.05)
                    continue

                # Priority 1: Immediate QTE icon reaction (pre-alert boosted threshold)
                if qte.parry and (now - last_parry_ts) >= cooldown_s:
                    self._dispatch_parry(lease, config.parry_hold_ms)
                    last_parry_ts = now
                    parries += 1
                    ticks += 1
                    if config.hot_sleep_s > 0.0:
                        self._sleep(config.hot_sleep_s)
                    continue
                if qte.dodge and (now - last_dodge_ts) >= cooldown_s:
                    self._dispatch_dodge(lease, config.dodge_hold_ms)
                    last_dodge_ts = now
                    dodges += 1
                    ticks += 1
                    if config.hot_sleep_s > 0.0:
                        self._sleep(config.hot_sleep_s)
                    continue

                # Priority 2: Minimap telegraph active -> keep attacking fast with short LMB, skip E/Q/switch
                if radar.any_attack_telegraph:
                    pre_alerts += 1
                    self._dispatch_attack(lease, config.attack_hold_ms)
                    ticks += 1
                    if config.hot_sleep_s > 0.0:
                        self._sleep(config.hot_sleep_s)
                    continue

                # Priority 3: Wall-clock radar-driven gap closing (inner distant blips or off-map rim arcs)
                nearest = radar.nearest_enemy
                needs_gap_close = (nearest is not None and nearest.dist_px > melee_r) or (
                    nearest is None and bool(radar.offmap_arcs)
                )
                if needs_gap_close and (now - last_gap_close_ts) >= config.gap_close_interval_s:
                    last_gap_close_ts = now
                    self._dispatch_gap_close(
                        lease, radar.primary_bearing_deg, config.gap_close_move_ms, cancel_check
                    )
                    gap_closes += 1
                    ticks += 1
                    continue

                # Priority 4: Aggressive wall-clock Main-DPS return + short LMB + E/Q casts
                if 1 <= config.main_dps_slot <= 4 and (now - last_main_dps_ts) >= config.main_dps_interval_s:
                    last_main_dps_ts = now
                    if lease is not None:
                        lease.key_tap(
                            self._actuators.keymap.party[config.main_dps_slot - 1],
                            hold_ms=self._layout.timing.party_switch_hold_ms,
                        )
                    else:
                        self._actuators.switch_party(config.main_dps_slot)

                self._dispatch_attack(lease, config.attack_hold_ms)
                if config.include_skill and (now - last_skill_ts) >= config.skill_interval_s:
                    last_skill_ts = now
                    if lease is not None:
                        lease.key_tap(
                            self._actuators.keymap.skill,
                            hold_ms=self._layout.timing.skill_hold_ms,
                        )
                    else:
                        self._actuators.combat_burst(
                            clicks=0,
                            click_hold_ms=0,
                            click_gap_ms=0,
                            lock_on=False,
                            cast_skill=True,
                            cast_ult=False,
                        )
                elif config.include_ultimate and (now - last_ult_ts) >= config.ult_interval_s:
                    last_ult_ts = now
                    if lease is not None:
                        lease.key_tap(
                            self._actuators.keymap.ult,
                            hold_ms=self._layout.timing.ult_hold_ms,
                        )
                    else:
                        self._actuators.combat_burst(
                            clicks=0,
                            click_hold_ms=0,
                            click_gap_ms=0,
                            lock_on=False,
                            cast_skill=False,
                            cast_ult=True,
                        )

                ticks += 1
                if config.hot_sleep_s > 0.0:
                    self._sleep(config.hot_sleep_s)
