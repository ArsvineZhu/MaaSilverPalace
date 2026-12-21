from __future__ import annotations

from pathlib import Path

import cv2
import numpy as np
import pytest

from maasp.platform.config import DEFAULT_RESOURCE_DIR, RuntimeConfig


def _draw_texts(items: list[tuple[str, tuple[int, int], float, int]]) -> np.ndarray:
    img = np.full((720, 1280, 3), 245, dtype=np.uint8)
    for text, org, scale, thickness in items:
        cv2.putText(img, text, org, cv2.FONT_HERSHEY_SIMPLEX, scale, (20, 20, 20), thickness, cv2.LINE_AA)
    return img


def make_lobby_frame() -> np.ndarray:
    return _draw_texts(
        [
            ("Scarlet Gambit", (45, 58), 1.0, 2),
            ("260/300", (1070, 58), 1.0, 2),
            ("01 Red Rose", (180, 280), 1.2, 3),
            ("Cleared: 3/8", (1060, 680), 0.75, 2),
            ("Challenge", (1065, 640), 1.0, 2),
        ]
    )


def make_telemetry_frame() -> np.ndarray:
    return _draw_texts(
        [
            ("Score 12500", (60, 120), 1.2, 3),
            ("Target 24000", (60, 220), 1.2, 3),
            ("Hands 3", (60, 320), 1.2, 3),
            ("Discards 2", (60, 420), 1.2, 3),
            ("Gold 85", (640, 120), 1.2, 3),
            ("Reroll 15", (640, 220), 1.2, 3),
        ]
    )


@pytest.fixture()
def lobby_frame() -> np.ndarray:
    return make_lobby_frame()


@pytest.fixture()
def telemetry_frame() -> np.ndarray:
    return make_telemetry_frame()


@pytest.fixture()
def runtime_config(tmp_path: Path) -> RuntimeConfig:
    return RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "maa_user",
        inference_provider="cpu",
        debug_mode=False,
        save_draw=False,
    )
