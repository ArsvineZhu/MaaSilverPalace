"""Trials post-combat reward-beacon homing wrapper delegating to L1 WorldMarkerHomingSkill."""

from __future__ import annotations

import time
from collections.abc import Callable
from pathlib import Path
from typing import Any

from maa.controller import Controller

from maasp.c3 import (
    Actuators3C,
    CameraServo,
    HomingConfig,
    MarkerSensor,
    WorldMarkerHomingSkill,
    load_c3_layout,
    load_marker_template,
)
from maasp.platform import OcrReader, load_registry
from maasp.platform.config import DEFAULT_RESOURCE_DIR
from maasp.vision import VisionEngine

from .catalog import StaminaStageCatalog

DEFAULT_REWARD_BOOK_TEMPLATE = DEFAULT_RESOURCE_DIR / "image" / "stamina" / "reward_book_marker.png"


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
    """Delegate pitch-safe adaptive WASD reward-beacon homing to L1 WorldMarkerHomingSkill."""
    _ = (camera_servo, marker_sensor)
    tpl = load_marker_template(template_path)
    if tpl is None:
        return False

    reg = load_registry()
    skill = WorldMarkerHomingSkill(
        controller,
        actuators,
        load_c3_layout(),
        vision=vision,
        ocr_fn=ocr_fn,
        sleep_fn=sleep_fn,
    )
    config = HomingConfig(
        prompt_roi=catalog.arena_roi("interact_prompt"),
        prompt_terms=catalog.arena_keywords("reward_beacon_interact"),
        max_steps=min(int(reg.locomotion.max_approach_steps), 28),
        interact_hold_ms=80,
        interact_settle_s=1.8,
        use_minimap_bearing=False,
    )
    return skill.home(tpl, config, cancel_check=cancel_check).interacted
