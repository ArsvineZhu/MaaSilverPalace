from __future__ import annotations

from pathlib import Path

import cv2
import numpy as np
import pytest

from maasp.platform.config import DEFAULT_RESOURCE_DIR, RuntimeConfig


def make_lobby_frame() -> np.ndarray:
    """Create a synthetic 1280x720 BGR image resembling the Scarlet Gambit lobby."""
    img = np.full((720, 1280, 3), 245, dtype=np.uint8)
    cv2.putText(
        img,
        "Scarlet Gambit",
        (45, 58),
        cv2.FONT_HERSHEY_SIMPLEX,
        1.0,
        (25, 25, 25),
        2,
        cv2.LINE_AA,
    )
    cv2.putText(
        img,
        "260/300",
        (1070, 58),
        cv2.FONT_HERSHEY_SIMPLEX,
        1.0,
        (25, 25, 25),
        2,
        cv2.LINE_AA,
    )
    cv2.putText(
        img,
        "01 Red Rose",
        (180, 280),
        cv2.FONT_HERSHEY_SIMPLEX,
        1.2,
        (25, 25, 25),
        3,
        cv2.LINE_AA,
    )
    cv2.putText(
        img,
        "Cleared: 3/8",
        (1060, 680),
        cv2.FONT_HERSHEY_SIMPLEX,
        0.75,
        (25, 25, 25),
        2,
        cv2.LINE_AA,
    )
    cv2.putText(
        img,
        "Challenge",
        (1065, 640),
        cv2.FONT_HERSHEY_SIMPLEX,
        1.0,
        (25, 25, 25),
        2,
        cv2.LINE_AA,
    )
    return img


def make_telemetry_frame() -> np.ndarray:
    """Create a synthetic 1280x720 BGR image with board and shop numeric text."""
    img = np.full((720, 1280, 3), 245, dtype=np.uint8)
    cv2.putText(img, "Score 12500", (60, 120), cv2.FONT_HERSHEY_SIMPLEX, 1.2, (20, 20, 20), 3, cv2.LINE_AA)
    cv2.putText(img, "Target 24000", (60, 220), cv2.FONT_HERSHEY_SIMPLEX, 1.2, (20, 20, 20), 3, cv2.LINE_AA)
    cv2.putText(img, "Hands 3", (60, 320), cv2.FONT_HERSHEY_SIMPLEX, 1.2, (20, 20, 20), 3, cv2.LINE_AA)
    cv2.putText(img, "Discards 2", (60, 420), cv2.FONT_HERSHEY_SIMPLEX, 1.2, (20, 20, 20), 3, cv2.LINE_AA)
    cv2.putText(img, "Gold 85", (640, 120), cv2.FONT_HERSHEY_SIMPLEX, 1.2, (20, 20, 20), 3, cv2.LINE_AA)
    cv2.putText(img, "Reroll 15", (640, 220), cv2.FONT_HERSHEY_SIMPLEX, 1.2, (20, 20, 20), 3, cv2.LINE_AA)
    return img


@pytest.fixture()
def lobby_frame() -> np.ndarray:
    return make_lobby_frame()


@pytest.fixture()
def telemetry_frame() -> np.ndarray:
    return make_telemetry_frame()


@pytest.fixture()
def runtime_config(tmp_path: Path) -> RuntimeConfig:
    """Hermetic RuntimeConfig using CPU EP and temporary user/log directory."""
    return RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "maa_user",
        inference_provider="cpu",
        debug_mode=False,
        save_draw=False,
    )
