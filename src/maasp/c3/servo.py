"""L1-C camera calibration and critically-damped visual servoing."""

from __future__ import annotations

import json
import statistics
import time
from dataclasses import dataclass
from pathlib import Path

import numpy as np

from maasp.c3.actuators import Actuators3C
from maasp.c3.layout import C3Layout
from maasp.c3.sensors import MinimapCompassSensor
from maasp.platform import CameraSettings, InputBusProtocol


def _wrap_signed_deg(delta_deg: float) -> float:
    return ((delta_deg + 180.0) % 360.0) - 180.0


@dataclass(frozen=True, slots=True)
class CalibrationRecord:
    """Single-state camera mouse-sensitivity calibration fingerprint (zero version fields)."""

    deg_per_px: float
    sensitivity_setting: int | None
    layout_digest: str

    def save(self, path: Path) -> None:
        path.parent.mkdir(parents=True, exist_ok=True)
        payload = {
            "deg_per_px": self.deg_per_px,
            "sensitivity_setting": self.sensitivity_setting,
            "layout_digest": self.layout_digest,
        }
        path.write_text(json.dumps(payload, indent=2), encoding="utf-8")

    @classmethod
    def load(cls, path: Path, *, expected_digest: str) -> CalibrationRecord | None:
        if not path.is_file():
            return None
        try:
            raw = json.loads(path.read_text(encoding="utf-8"))
        except OSError, json.JSONDecodeError:
            return None
        if not isinstance(raw, dict) or raw.get("layout_digest") != expected_digest:
            return None
        rate = raw.get("deg_per_px")
        sens = raw.get("sensitivity_setting")
        if not isinstance(rate, (int, float)) or isinstance(rate, bool) or float(rate) <= 0.0:
            return None
        if sens is not None and (isinstance(sens, bool) or not isinstance(sens, int)):
            return None
        return cls(deg_per_px=float(rate), sensitivity_setting=sens, layout_digest=expected_digest)


@dataclass(frozen=True, slots=True)
class TurnResult:
    """Outcome of a closed-loop yaw-rotation maneuver."""

    converged: bool
    final_yaw_deg: float
    error_deg: float
    iterations: int
    total_dx_px: int


class CameraServo:
    """Closed-loop minimap yaw controller and screen-space visual servo."""

    def __init__(
        self,
        bus: InputBusProtocol,
        actuators: Actuators3C,
        compass: MinimapCompassSensor,
        layout: C3Layout,
        *,
        calibration: CalibrationRecord | None = None,
    ) -> None:
        self._bus = bus
        self._actuators = actuators
        self._compass = compass
        self._layout = layout
        self._calibration: CalibrationRecord | None = None
        if calibration is not None and calibration.layout_digest == layout.digest:
            self._calibration = calibration
        self._reference_bg: np.ndarray | None = None

    @property
    def calibration(self) -> CalibrationRecord | None:
        return self._calibration

    @property
    def is_calibrated(self) -> bool:
        return self._calibration is not None

    @property
    def reference_bg(self) -> np.ndarray | None:
        return self._reference_bg

    def invalidate_background(self) -> None:
        """Clear cached minimap background after movement or teleport."""
        self._reference_bg = None

    def set_calibration(self, record: CalibrationRecord) -> bool:
        """Install a cached calibration only if its layout digest matches."""
        if record.layout_digest != self._layout.digest or record.deg_per_px <= 0.0:
            self._calibration = None
            return False
        self._calibration = record
        return True

    def _capture_crop(self) -> np.ndarray:
        frame = self._bus.capture()
        vp = self._bus.viewport()
        return self._compass.crop_minimap(frame, viewport=vp)

    def _sleep_settle(self, seconds: float) -> None:
        if seconds > 0.0:
            time.sleep(seconds)

    def calibrate(
        self,
        settings: CameraSettings,
        *,
        sensitivity_setting: int | None = None,
    ) -> CalibrationRecord:
        """Measure deg/px using symmetric (+dx, -dx) probe pairs with asymmetry rejection."""
        probe_dx = max(1, int(settings.probe_dx_px))
        settle_s = self._layout.timing.calibration_settle_s
        accepted_rates: list[float] = []
        collected_crops: list[np.ndarray] = []

        for pair_idx in range(max(1, int(settings.calibration_pairs))):
            sign = 1 if (pair_idx % 2 == 0) else -1
            step_a = sign * probe_dx
            step_b = -step_a
            with self._bus.foreground_lease() as lease:
                if not lease.ownership_valid:
                    continue
                crop_0 = self._capture_crop()
                collected_crops.append(crop_0)

                lease.mouse_delta(step_a, 0, steps=8)
                self._sleep_settle(settle_s)
                if not lease.ownership_valid:
                    continue
                crop_1 = self._capture_crop()
                collected_crops.append(crop_1)

                lease.mouse_delta(step_b, 0, steps=8)
                self._sleep_settle(settle_s)
                if not lease.ownership_valid:
                    continue
                crop_2 = self._capture_crop()
                collected_crops.append(crop_2)

            d1, _ = self._compass.read_pair_yaw_delta(crop_0, crop_1)
            d2, _ = self._compass.read_pair_yaw_delta(crop_1, crop_2)

            r1 = abs(d1) / float(probe_dx)
            r2 = abs(d2) / float(probe_dx)
            denom = max(r1, r2)
            if denom <= 1e-6 or d1 * d2 >= 0.0:
                continue
            if (abs(r1 - r2) / denom) > settings.max_asymmetry_ratio:
                continue
            accepted_rates.append(0.5 * (r1 + r2))

        if not accepted_rates:
            raise RuntimeError("Camera calibration rejected all probe pairs")

        if len(collected_crops) >= 2:
            self._reference_bg = self._compass.estimate_background(collected_crops)

        record = CalibrationRecord(
            deg_per_px=float(statistics.median(accepted_rates)),
            sensitivity_setting=sensitivity_setting,
            layout_digest=self._layout.digest,
        )
        self._calibration = record
        return record

    def rotate_to_yaw(self, target_yaw_deg: float, settings: CameraSettings) -> TurnResult:
        """Iteratively turn the camera until minimap yaw is within tolerance."""
        if self._calibration is None:
            raise RuntimeError("CameraServo.rotate_to_yaw called before calibration")

        target = target_yaw_deg % 360.0
        deg_per_px = self._calibration.deg_per_px
        max_iters = max(1, int(settings.max_turn_iters))
        settle_s = self._layout.timing.turn_settle_s
        total_dx = 0

        for iteration in range(1, max_iters + 1):
            crop = self._capture_crop()
            reading = self._compass.read_yaw(crop, reference_bg=self._reference_bg)
            err = _wrap_signed_deg(target - reading.yaw_deg)
            if abs(err) <= settings.yaw_tolerance_deg:
                return TurnResult(
                    converged=True,
                    final_yaw_deg=reading.yaw_deg,
                    error_deg=err,
                    iterations=iteration,
                    total_dx_px=total_dx,
                )

            raw_dx = round((err / deg_per_px) * settings.servo_gain)
            max_step = max(1, int(settings.servo_max_step_dx))
            step_dx = max(-max_step, min(max_step, raw_dx)) or (1 if err > 0.0 else -1)
            self._actuators.camera_impulse(step_dx, 0)
            total_dx += step_dx
            self._sleep_settle(settle_s)

        crop = self._capture_crop()
        reading = self._compass.read_yaw(crop, reference_bg=self._reference_bg)
        err = _wrap_signed_deg(target - reading.yaw_deg)
        return TurnResult(
            converged=abs(err) <= settings.yaw_tolerance_deg,
            final_yaw_deg=reading.yaw_deg,
            error_deg=err,
            iterations=max_iters,
            total_dx_px=total_dx,
        )

    def step_screen_tracking(
        self,
        error_x_px: int,
        turn_streak: int,
        settings: CameraSettings,
    ) -> tuple[bool, int]:
        """Critically-damped screen-space visual servo preventing turn oscillation."""
        deadband = int(settings.servo_deadband_px)
        abs_err = abs(error_x_px)
        if abs_err <= deadband:
            return (False, 0)
        if turn_streak >= settings.servo_max_turn_streak and abs_err <= deadband * 1.75:
            return (False, 0)

        max_step = max(1, int(settings.servo_max_step_dx))
        dx = max(-max_step, min(max_step, int(error_x_px * settings.servo_gain))) or (
            1 if error_x_px > 0 else -1
        )
        self._actuators.camera_impulse(dx, 0)
        return (True, turn_streak + 1)
