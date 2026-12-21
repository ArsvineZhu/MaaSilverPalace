"""Closed-loop pitch-safe visual homing to post-combat Trials reward beacon."""

from __future__ import annotations

import time
from collections.abc import Callable
from pathlib import Path
from typing import Any

import cv2
import numpy as np
from maa.controller import Controller

from maasp.c3 import (
    Actuators3C,
    CameraServo,
    MarkerSensor,
    MoveDirection,
    compute_adaptive_step_ms,
    load_c3_layout,
    sense_marker_approach,
)
from maasp.platform import OcrReader, load_registry, normalize_ocr_text
from maasp.platform.config import DEFAULT_RESOURCE_DIR
from maasp.platform.controller import capture_frame
from maasp.vision import VisionEngine

from .catalog import StaminaStageCatalog

DEFAULT_REWARD_BOOK_TEMPLATE = DEFAULT_RESOURCE_DIR / "image" / "stamina" / "reward_book_marker.png"
_REWARD_PROMPT_TERMS: tuple[str, ...] = ("领取奖励", "收取奖励", "claimreward", "claimrewards")
_BLACK_FRAME_MEAN_THRESHOLD = 3.0


def _capture_non_black(
    controller: Controller | Any,
    sleep_fn: Callable[[float], None],
) -> np.ndarray:
    frame = capture_frame(controller)
    if float(frame.mean()) < _BLACK_FRAME_MEAN_THRESHOLD:
        sleep_fn(0.35)
        frame = capture_frame(controller)
    return frame


def _has_reward_prompt(
    frame: np.ndarray,
    ocr_fn: OcrReader,
    catalog: StaminaStageCatalog,
) -> bool:
    entries = ocr_fn(frame, catalog.arena_roi("interact_prompt"))
    norm = normalize_ocr_text(" ".join(text for _, text in entries))
    return any(term in norm for term in _REWARD_PROMPT_TERMS)


def home_to_reward_beacon(
    controller: Controller | Any,
    actuators: Actuators3C,
    vision: VisionEngine,
    marker_sensor: MarkerSensor,
    catalog: StaminaStageCatalog,
    *,
    ocr_fn: OcrReader,
    camera_servo: CameraServo | None = None,
    template_path: Path = DEFAULT_REWARD_BOOK_TEMPLATE,
    cancel_check: Callable[[], bool] | None = None,
    sleep_fn: Callable[[float], None] = time.sleep,
) -> bool:
    """Steer via pitch-safe distance-aware WASD onto ``reward_book_marker.png`` and press ``F``."""
    _ = (camera_servo, marker_sensor)
    tpl = cv2.imread(str(template_path))
    if tpl is None:
        return False

    reg = load_registry()
    c3_layout = load_c3_layout()
    min_conf = reg.camera.marker_min_confidence
    step_cap = min(int(reg.locomotion.max_approach_steps), 28)
    last_center: tuple[int, int] | None = None
    prev_dist_m: float | None = None
    est_mps = 4.0
    stuck_forward = 0
    detour_count = 0

    with actuators.foreground_lease() as lease:
        km = actuators.keymap

        def _step_dir(direction: MoveDirection, duration_ms: int) -> None:
            if lease is not None:
                vk_map = {
                    MoveDirection.FORWARD: km.forward,
                    MoveDirection.BACKWARD: km.backward,
                    MoveDirection.LEFT: km.left,
                    MoveDirection.RIGHT: km.right,
                }
                vk = vk_map.get(direction)
                if vk is not None:
                    lease.key_tap(vk, hold_ms=duration_ms)
                    return
            actuators.move(direction, duration_ms, sprint=False, cancel_check=cancel_check)

        for _ in range(step_cap):
            if cancel_check is not None and cancel_check():
                return False

            frame = _capture_non_black(controller, sleep_fn)
            if _has_reward_prompt(frame, ocr_fn, catalog):
                if lease is not None:
                    lease.key_tap(km.interact, hold_ms=80)
                else:
                    actuators.tap_interact()
                sleep_fn(1.8)
                return True

            reading = sense_marker_approach(
                frame,
                tpl,
                c3_layout,
                vision,
                ocr_fn,
                min_confidence=min_conf,
            )
            if not reading.found:
                last_center = None
                prev_dist_m = None
                stuck_forward = 0
                _step_dir(MoveDirection.BACKWARD, 550)
                sleep_fn(0.25)
                continue

            bx, by = reading.center
            if not reading.in_front or (
                prev_dist_m is not None
                and reading.distance_m is not None
                and reading.distance_m > prev_dist_m + 1.0
            ):
                last_center = None
                prev_dist_m = None
                stuck_forward = 0
                if bx < 450:
                    _step_dir(MoveDirection.BACKWARD, 450)
                    _step_dir(MoveDirection.LEFT, 480)
                elif bx > 830:
                    _step_dir(MoveDirection.BACKWARD, 450)
                    _step_dir(MoveDirection.RIGHT, 480)
                else:
                    _step_dir(MoveDirection.BACKWARD, 700)
                sleep_fn(0.25)
                continue

            if bx < 520:
                last_center = None
                stuck_forward = 0
                _step_dir(MoveDirection.LEFT, 360)
                sleep_fn(0.20)
                continue
            if bx > 760:
                last_center = None
                stuck_forward = 0
                _step_dir(MoveDirection.RIGHT, 360)
                sleep_fn(0.20)
                continue

            if by > 500:
                last_center = None
                prev_dist_m = None
                stuck_forward = 0
                _step_dir(MoveDirection.BACKWARD, 350)
                sleep_fn(0.20)
                continue

            if last_center is not None and abs(bx - last_center[0]) <= 15 and abs(by - last_center[1]) <= 15:
                stuck_forward += 1
            else:
                stuck_forward = 0
            last_center = (bx, by)

            if stuck_forward >= 3:
                stuck_forward = 0
                detour_count += 1
                side_dir = MoveDirection.RIGHT if detour_count % 2 == 1 else MoveDirection.LEFT
                _step_dir(MoveDirection.BACKWARD, 450)
                _step_dir(side_dir, 900)
                _step_dir(MoveDirection.FORWARD, 520)
                prev_dist_m = None
                sleep_fn(0.25)
                continue

            hold_ms = compute_adaptive_step_ms(reading.distance_m, est_mps)
            old_dist = reading.distance_m
            _step_dir(MoveDirection.FORWARD, hold_ms)
            if old_dist is not None:
                prev_dist_m = old_dist
            sleep_fn(0.22)
            if old_dist is not None and hold_ms > 0:
                post = sense_marker_approach(
                    _capture_non_black(controller, sleep_fn),
                    tpl,
                    c3_layout,
                    vision,
                    ocr_fn,
                    min_confidence=min_conf,
                )
                if post.in_front and post.distance_m is not None:
                    delta_m = old_dist - post.distance_m
                    if delta_m >= 0.5:
                        measured = delta_m / (hold_ms / 1000.0)
                        est_mps = max(1.5, min(10.0, est_mps * 0.6 + measured * 0.4))
                    prev_dist_m = post.distance_m

    return False
