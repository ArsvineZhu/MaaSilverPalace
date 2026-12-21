"""L1-C bounded closed-loop motor skills: unstuck, approach, and combat driver."""

from __future__ import annotations

import math
import time
from collections.abc import Callable, Mapping, Sequence
from enum import StrEnum

import numpy as np

from maasp.c3.actuators import Actuators3C, CancelCheck, MoveDirection
from maasp.c3.layout import C3Layout
from maasp.c3.sensors import MarkerSensor, WorldHudSensor, WorldHudSnapshot
from maasp.c3.servo import CameraServo
from maasp.platform import (
    CameraSettings,
    CombatMotorSettings,
    InputBusProtocol,
    LocomotionSettings,
    Point,
)
from maasp.vision import FrameContext, VisionEngine, normalize_vision_text

ModalPredicate = Callable[[FrameContext], bool]
CombatStopPredicate = Callable[[FrameContext, WorldHudSnapshot], bool]


class UnstuckOutcome(StrEnum):
    """Result of tracking forward visual progress and executing bypass phases."""

    PROGRESS_OK = "progress_ok"
    RECOVERED = "recovered"
    ESCALATE_TELEPORT = "escalate_teleport"
    CANCELLED = "cancelled"


class UnstuckSkill:
    """Tracks marker displacement and runs a 3-phase obstacle bypass before escalating."""

    def __init__(self, actuators: Actuators3C, layout: C3Layout) -> None:
        self._actuators = actuators
        self._layout = layout
        self._last_marker: Point | None = None
        self._stuck_streak: int = 0
        self._bypass_phase: int = 0

    @property
    def stuck_streak(self) -> int:
        return self._stuck_streak

    @property
    def bypass_phase(self) -> int:
        return self._bypass_phase

    def reset(self) -> None:
        self._last_marker = None
        self._stuck_streak = 0
        self._bypass_phase = 0

    def observe_and_recover(
        self,
        marker_center: Point | None,
        settings: LocomotionSettings,
        *,
        cancel_check: CancelCheck | None = None,
    ) -> UnstuckOutcome:
        """Update stuck detector with latest marker position and trigger bypass if needed."""
        if cancel_check is not None and cancel_check():
            return UnstuckOutcome.CANCELLED

        if marker_center is not None:
            if self._last_marker is not None:
                disp = math.hypot(
                    float(marker_center[0] - self._last_marker[0]),
                    float(marker_center[1] - self._last_marker[1]),
                )
                if disp >= settings.stuck_pixel_eps:
                    self._last_marker = marker_center
                    self._stuck_streak = 0
                    self._bypass_phase = 0
                    return UnstuckOutcome.PROGRESS_OK
                self._stuck_streak += 1
            self._last_marker = marker_center
        else:
            self._stuck_streak += 1

        if self._stuck_streak < settings.stuck_streak_limit:
            return UnstuckOutcome.PROGRESS_OK

        self._stuck_streak = 0
        self._bypass_phase += 1
        back_ms = self._layout.timing.unstuck_back_ms

        if self._bypass_phase == 1:
            ok = self._actuators.vault(settings.vault_hold_ms, cancel_check=cancel_check)
            return UnstuckOutcome.RECOVERED if ok else UnstuckOutcome.CANCELLED
        if self._bypass_phase == 2:
            if not self._actuators.move(MoveDirection.BACKWARD, back_ms, cancel_check=cancel_check):
                return UnstuckOutcome.CANCELLED
            if not self._actuators.move(
                MoveDirection.RIGHT, settings.strafe_hold_ms, cancel_check=cancel_check
            ):
                return UnstuckOutcome.CANCELLED
            ok = self._actuators.vault(settings.vault_hold_ms, cancel_check=cancel_check)
            return UnstuckOutcome.RECOVERED if ok else UnstuckOutcome.CANCELLED
        if self._bypass_phase == 3:
            if not self._actuators.move(MoveDirection.BACKWARD, back_ms, cancel_check=cancel_check):
                return UnstuckOutcome.CANCELLED
            if not self._actuators.move(
                MoveDirection.LEFT, settings.strafe_hold_ms, cancel_check=cancel_check
            ):
                return UnstuckOutcome.CANCELLED
            ok = self._actuators.vault(settings.vault_hold_ms, cancel_check=cancel_check)
            return UnstuckOutcome.RECOVERED if ok else UnstuckOutcome.CANCELLED

        return UnstuckOutcome.ESCALATE_TELEPORT


class ApproachOutcome(StrEnum):
    """Terminal result of closed-loop visual approach and interact attempt."""

    INTERACTED = "interacted"
    ALREADY_OPEN = "already_open"
    ESCALATE_TELEPORT = "escalate_teleport"
    TIMED_OUT = "timed_out"
    CANCELLED = "cancelled"


def _prompt_matches(
    ctx: FrameContext,
    prompts: Sequence[str],
    terms: Mapping[str, Sequence[str]] | Sequence[str],
) -> bool:
    if not prompts:
        return False
    norm_prompts = [normalize_vision_text(p) for p in prompts if p.strip()]
    norm_keys = [
        normalize_vision_text(k) for k in ctx.locales.resolve_terms(terms) if normalize_vision_text(k)
    ]
    return bool(norm_keys) and any(k in p for p in norm_prompts for k in norm_keys)


class ApproachSkill:
    """Closed-loop visual homing skill combining servo tracking, unstuck, and VisionEngine."""

    def __init__(
        self,
        bus: InputBusProtocol,
        vision: VisionEngine,
        actuators: Actuators3C,
        servo: CameraServo,
        hud_sensor: WorldHudSensor,
        marker_sensor: MarkerSensor,
        unstuck: UnstuckSkill,
        layout: C3Layout,
    ) -> None:
        self._bus = bus
        self._vision = vision
        self._actuators = actuators
        self._servo = servo
        self._hud = hud_sensor
        self._marker = marker_sensor
        self._unstuck = unstuck
        self._layout = layout

    def run(
        self,
        camera_settings: CameraSettings,
        locomotion_settings: LocomotionSettings,
        *,
        expected_prompt_terms: Mapping[str, Sequence[str]] | Sequence[str] = (),
        template_bgr: np.ndarray | None = None,
        modal_open_predicate: ModalPredicate | None = None,
        cancel_check: CancelCheck | None = None,
    ) -> ApproachOutcome:
        """Approach a target marker until interact prompt matches or modal opens."""
        self._unstuck.reset()
        turn_streak = 0
        poll_s = self._layout.timing.approach_poll_s

        for _ in range(max(1, int(locomotion_settings.max_approach_steps))):
            if cancel_check is not None and cancel_check():
                return ApproachOutcome.CANCELLED

            ctx = self._vision.bind_frame(self._bus.capture(), viewport=self._bus.viewport())
            if modal_open_predicate is not None and modal_open_predicate(ctx):
                return ApproachOutcome.ALREADY_OPEN

            hud = self._hud.sense(ctx, self._vision)
            if _prompt_matches(ctx, hud.interact_prompts, expected_prompt_terms):
                self._actuators.tap_interact()
                return ApproachOutcome.INTERACTED

            marker_center: Point | None = None
            if template_bgr is not None:
                det = self._marker.detect(
                    ctx,
                    template_bgr,
                    self._vision,
                    min_confidence=camera_settings.marker_min_confidence,
                )
                if det.found:
                    marker_center = det.center
                    turned, turn_streak = self._servo.step_screen_tracking(
                        det.error_x_px, turn_streak, camera_settings
                    )
                    if turned:
                        if poll_s > 0.0:
                            time.sleep(poll_s)
                        continue
                else:
                    turn_streak = 0

            if not self._actuators.move(
                MoveDirection.FORWARD,
                locomotion_settings.step_hold_ms,
                cancel_check=cancel_check,
            ):
                return ApproachOutcome.CANCELLED
            self._servo.invalidate_background()

            outcome = self._unstuck.observe_and_recover(
                marker_center, locomotion_settings, cancel_check=cancel_check
            )
            if outcome is UnstuckOutcome.CANCELLED:
                return ApproachOutcome.CANCELLED
            if outcome is UnstuckOutcome.ESCALATE_TELEPORT:
                return ApproachOutcome.ESCALATE_TELEPORT

        return ApproachOutcome.TIMED_OUT


class CombatMotorSkill:
    """Generic Simplified-Mode 3D combat loop driven by VisionEngine HUD cues and stop predicate."""

    def __init__(
        self,
        bus: InputBusProtocol,
        vision: VisionEngine,
        actuators: Actuators3C,
        hud_sensor: WorldHudSensor,
        layout: C3Layout,
    ) -> None:
        self._bus = bus
        self._vision = vision
        self._actuators = actuators
        self._hud = hud_sensor
        self._layout = layout

    def run(
        self,
        settings: CombatMotorSettings,
        *,
        stop_when: CombatStopPredicate,
        cancel_check: CancelCheck | None = None,
    ) -> bool:
        """Execute combat bursts until ``stop_when`` succeeds or arena timeout expires."""
        start_ts = time.monotonic()
        arena_deadline = start_ts + settings.max_arena_duration_s
        entry_deadline = start_ts + settings.combat_entry_timeout_s
        entered_combat = False
        poll_s = self._layout.timing.combat_poll_s

        while time.monotonic() < arena_deadline:
            if cancel_check is not None and cancel_check():
                return False

            ctx = self._vision.bind_frame(self._bus.capture(), viewport=self._bus.viewport())
            hud = self._hud.sense(ctx, self._vision)
            if hud.combat_active:
                entered_combat = True
            if stop_when(ctx, hud):
                return True
            if not entered_combat and time.monotonic() >= entry_deadline:
                return False

            burst_ok = self._actuators.combat_burst(
                clicks=settings.burst_clicks,
                click_hold_ms=settings.burst_click_hold_ms,
                click_gap_ms=settings.burst_click_gap_ms,
                lock_on=True,
                parry=hud.parry_cue,
                dodge=hud.dodge_cue,
                cast_skill=True,
                cast_ult=True,
                cancel_check=cancel_check,
            )
            if not burst_ok and cancel_check is not None and cancel_check():
                return False
            if poll_s > 0.0:
                time.sleep(poll_s)

        return False
