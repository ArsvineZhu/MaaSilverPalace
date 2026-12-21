"""L1 pitch-safe 3D world marker homing skill shared across Combat, Bounties, and Hilbert."""

from __future__ import annotations

import time
from collections.abc import Callable, Sequence
from dataclasses import dataclass
from typing import Any

import cv2
import numpy as np

from maasp.c3.actuators import Actuators3C, CancelCheck, MoveDirection
from maasp.c3.layout import C3Layout
from maasp.c3.minimap import MinimapRadarSensor
from maasp.c3.sensors import compute_adaptive_step_ms, sense_marker_approach
from maasp.platform import Box, OcrReader, load_registry, normalize_ocr_text
from maasp.platform.controller import capture_frame
from maasp.vision import VisionEngine

_BLACK_FRAME_MEAN_THRESHOLD = 3.0


@dataclass(frozen=True, slots=True)
class HomingConfig:
    """Caller-supplied parameters for one pitch-safe marker approach session."""

    prompt_roi: Box
    prompt_terms: Sequence[str]
    max_steps: int = 28
    est_mps: float = 4.0
    interact_hold_ms: int = 80
    interact_settle_s: float = 1.6
    use_minimap_bearing: bool = False
    max_consecutive_misses: int = 3
    max_divergence_steps: int = 2


@dataclass(frozen=True, slots=True)
class HomingResult:
    """Outcome of a bounded WorldMarkerHomingSkill invocation."""

    reached: bool
    interacted: bool
    steps_taken: int
    last_distance_m: float | None
    est_mps: float


def _capture_non_black(controller: Any, sleep_fn: Callable[[float], None]) -> np.ndarray:
    frame = capture_frame(controller)
    if float(frame.mean()) < _BLACK_FRAME_MEAN_THRESHOLD:
        sleep_fn(0.35)
        frame = capture_frame(controller)
    return frame


def _prompt_matches(frame: np.ndarray, ocr_fn: OcrReader, roi: Box, terms: Sequence[str]) -> bool:
    norm_terms = [normalize_ocr_text(t) for t in terms if normalize_ocr_text(t)]
    if not norm_terms:
        return False
    entries = ocr_fn(frame, roi)
    norm_text = normalize_ocr_text(" ".join(text for _, text in entries))
    return bool(norm_text) and any(t in norm_text for t in norm_terms)


def _signed_bearing_deg(bearing_deg: float) -> float:
    return ((bearing_deg + 180.0) % 360.0) - 180.0


class WorldMarkerHomingSkill:
    """Steers via gold-ring front check, distance OCR, obstacle detour, and optional radar bearing."""

    def __init__(
        self,
        controller: Any,
        actuators: Actuators3C,
        layout: C3Layout,
        *,
        vision: VisionEngine,
        ocr_fn: OcrReader,
        radar_sensor: MinimapRadarSensor | None = None,
        sleep_fn: Callable[[float], None] = time.sleep,
    ) -> None:
        self._controller = controller
        self._actuators = actuators
        self._layout = layout
        self._vision = vision
        self._ocr_fn = ocr_fn
        self._radar = radar_sensor
        self._sleep = sleep_fn

    def home(
        self,
        template_bgr: np.ndarray,
        config: HomingConfig,
        *,
        abort_if_state_changed: Callable[[np.ndarray], bool] | None = None,
        cancel_check: CancelCheck | None = None,
    ) -> HomingResult:
        """Approach ``template_bgr`` until interact prompt matches, state changes, or guard trips."""
        min_conf = load_registry().camera.marker_min_confidence
        step_cap = max(1, int(config.max_steps))
        last_center: tuple[int, int] | None = None
        prev_dist_m: float | None = None
        est_mps = float(config.est_mps)
        stuck_forward = 0
        detour_count = 0
        consecutive_misses = 0
        divergence_count = 0
        steps_taken = 0

        with self._actuators.foreground_lease() as lease:
            km = self._actuators.keymap

            def _step_dir(direction: MoveDirection, duration_ms: int) -> None:
                if lease is not None:
                    vk = {
                        MoveDirection.FORWARD: km.forward,
                        MoveDirection.BACKWARD: km.backward,
                        MoveDirection.LEFT: km.left,
                        MoveDirection.RIGHT: km.right,
                    }.get(direction)
                    if vk is not None:
                        lease.key_tap(vk, hold_ms=duration_ms)
                        return
                self._actuators.move(direction, duration_ms, sprint=False, cancel_check=cancel_check)

            for _ in range(step_cap):
                if cancel_check is not None and cancel_check():
                    return HomingResult(False, False, steps_taken, prev_dist_m, est_mps)
                if lease is not None and not lease.ownership_valid:
                    return HomingResult(False, False, steps_taken, prev_dist_m, est_mps)
                steps_taken += 1

                frame = _capture_non_black(self._controller, self._sleep)
                if abort_if_state_changed is not None and abort_if_state_changed(frame):
                    return HomingResult(True, False, steps_taken, prev_dist_m, est_mps)
                if _prompt_matches(frame, self._ocr_fn, config.prompt_roi, config.prompt_terms):
                    if lease is not None:
                        lease.key_tap(km.interact, hold_ms=config.interact_hold_ms)
                    else:
                        self._actuators.tap_interact()
                    self._sleep(config.interact_settle_s)
                    return HomingResult(True, True, steps_taken, prev_dist_m, est_mps)

                reading = sense_marker_approach(
                    frame,
                    template_bgr,
                    self._layout,
                    self._vision,
                    self._ocr_fn,
                    min_confidence=min_conf,
                )
                if not reading.found:
                    last_center = None
                    stuck_forward = 0
                    consecutive_misses += 1
                    if consecutive_misses >= max(1, config.max_consecutive_misses):
                        return HomingResult(False, False, steps_taken, prev_dist_m, est_mps)
                    if config.use_minimap_bearing and self._radar is not None:
                        bearing = self._radar.sense(frame).primary_bearing_deg
                        if bearing is not None:
                            signed = _signed_bearing_deg(bearing)
                            if signed < -25.0:
                                _step_dir(MoveDirection.LEFT, 320)
                            elif signed > 25.0:
                                _step_dir(MoveDirection.RIGHT, 320)
                            else:
                                _step_dir(MoveDirection.FORWARD, 380)
                            self._sleep(0.22)
                            continue
                    if prev_dist_m is not None and prev_dist_m <= 6.0:
                        _step_dir(MoveDirection.BACKWARD, 380)
                    prev_dist_m = None
                    self._sleep(0.25)
                    continue

                consecutive_misses = 0
                bx, by = reading.center
                diverged = (
                    prev_dist_m is not None
                    and reading.distance_m is not None
                    and reading.distance_m > prev_dist_m + 1.0
                )
                if diverged:
                    divergence_count += 1
                    if divergence_count >= max(1, config.max_divergence_steps):
                        return HomingResult(False, False, steps_taken, reading.distance_m, est_mps)
                else:
                    divergence_count = 0

                if not reading.in_front or diverged:
                    last_center = None
                    prev_dist_m = None
                    stuck_forward = 0
                    if bx < 450:
                        _step_dir(MoveDirection.BACKWARD, 380)
                        _step_dir(MoveDirection.LEFT, 420)
                    elif bx > 830:
                        _step_dir(MoveDirection.BACKWARD, 380)
                        _step_dir(MoveDirection.RIGHT, 420)
                    else:
                        _step_dir(MoveDirection.BACKWARD, 450)
                    self._sleep(0.25)
                    continue

                if bx < 520:
                    last_center = None
                    stuck_forward = 0
                    _step_dir(MoveDirection.LEFT, 360)
                    self._sleep(0.20)
                    continue
                if bx > 760:
                    last_center = None
                    stuck_forward = 0
                    _step_dir(MoveDirection.RIGHT, 360)
                    self._sleep(0.20)
                    continue
                if by > 500:
                    last_center = None
                    prev_dist_m = None
                    stuck_forward = 0
                    _step_dir(MoveDirection.BACKWARD, 350)
                    self._sleep(0.20)
                    continue

                if (
                    last_center is not None
                    and abs(bx - last_center[0]) <= 15
                    and abs(by - last_center[1]) <= 15
                ):
                    stuck_forward += 1
                else:
                    stuck_forward = 0
                last_center = (bx, by)

                if stuck_forward >= 3:
                    stuck_forward = 0
                    detour_count += 1
                    side = MoveDirection.RIGHT if detour_count % 2 == 1 else MoveDirection.LEFT
                    _step_dir(MoveDirection.BACKWARD, 450)
                    _step_dir(side, 900)
                    _step_dir(MoveDirection.FORWARD, 520)
                    prev_dist_m = None
                    self._sleep(0.25)
                    continue

                hold_ms = compute_adaptive_step_ms(reading.distance_m, est_mps)
                old_dist = reading.distance_m
                _step_dir(MoveDirection.FORWARD, hold_ms)
                if old_dist is not None:
                    prev_dist_m = old_dist
                self._sleep(0.22)
                if old_dist is not None and hold_ms > 0:
                    post = sense_marker_approach(
                        _capture_non_black(self._controller, self._sleep),
                        template_bgr,
                        self._layout,
                        self._vision,
                        self._ocr_fn,
                        min_confidence=min_conf,
                    )
                    if post.in_front and post.distance_m is not None:
                        delta_m = old_dist - post.distance_m
                        if delta_m >= 0.5:
                            measured = delta_m / (hold_ms / 1000.0)
                            est_mps = max(1.5, min(10.0, est_mps * 0.6 + measured * 0.4))
                        prev_dist_m = post.distance_m

        return HomingResult(False, False, steps_taken, prev_dist_m, est_mps)


def load_marker_template(path: Any) -> np.ndarray | None:
    """Read a BGR marker template from disk, returning None if missing."""
    img = cv2.imread(str(path), cv2.IMREAD_COLOR)
    return img if img is not None and img.size > 0 else None
