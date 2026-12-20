from __future__ import annotations

import ctypes
import functools
import json
import math
import sys
import time
from collections.abc import Callable, Generator, Sequence
from contextlib import contextmanager
from dataclasses import dataclass
from datetime import UTC, datetime
from pathlib import Path

import cv2
import numpy as np
from maa.controller import Controller
from maa.define import MaaWin32InputMethodEnum

from maasp.platform.config import PROJECT_ROOT, TARGET_HEIGHT, TARGET_WIDTH, Win32ControllerConfig
from maasp.platform.controller import capture_frame, create_win32_controller, find_game_window

# ---------------------------------------------------------------------------
# Win32 SendInput relative mouse movement (Unreal 3D RawInput camera control)
# ---------------------------------------------------------------------------

_INPUT_MOUSE = 0
_MOUSEEVENTF_MOVE = 0x0001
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


def send_relative_mouse_move(
    dx: int,
    dy: int = 0,
    *,
    step_px: int = 20,
    interval_s: float = 0.005,
) -> None:
    """Inject constant-velocity relative mouse deltas via Win32 SendInput.

    Unreal Engine's 3D camera consumes relative WM_INPUT / mouse deltas when the
    game window holds foreground focus. Breaking large deltas into uniform small
    steps keeps cursor speed constant, avoiding nonlinear Windows pointer
    acceleration and per-frame delta clamping.
    """
    if sys.platform != "win32":
        raise RuntimeError("send_relative_mouse_move is only supported on Windows.")
    if step_px <= 0:
        raise ValueError(f"step_px must be positive, got {step_px}.")

    user32 = ctypes.windll.user32
    rem_x = int(dx)
    rem_y = int(dy)
    input_size = ctypes.sizeof(_INPUT)

    while rem_x != 0 or rem_y != 0:
        sx = max(-step_px, min(step_px, rem_x))
        sy = max(-step_px, min(step_px, rem_y))
        inp = _INPUT(
            type=_INPUT_MOUSE,
            union=_INPUT_UNION(
                mi=_MOUSEINPUT(
                    dx=sx,
                    dy=sy,
                    mouseData=0,
                    dwFlags=_MOUSEEVENTF_MOVE,
                    time=0,
                    dwExtraInfo=0,
                )
            ),
        )
        user32.SendInput(1, ctypes.byref(inp), input_size)
        rem_x -= sx
        rem_y -= sy
        if (rem_x != 0 or rem_y != 0) and interval_s > 0:
            time.sleep(interval_s)


# ---------------------------------------------------------------------------
# Pure geometry, angle math, and minimap camera-cone yaw estimation
# ---------------------------------------------------------------------------


@dataclass(frozen=True)
class MinimapGeometry:
    """Verified 1280x720 North-up minimap geometry for SilverPalace.

    The camera view cone rendered at the minimap center (128, 95) is a
    translucent white 90-degree flat-topped isosceles triangle (half-angle
    45 deg, forward projection depth ~20 px, fading radially from r=6..20).
    """

    center_x: int = 128
    center_y: int = 95
    crop_radius: int = 28
    cone_half_angle_deg: float = 45.0
    cone_inner_radius_px: float = 6.0
    cone_max_forward_px: float = 20.0
    cone_outer_radius_px: float = 26.5
    arrow_max_radius_px: float = 13.5
    reference_width: int = TARGET_WIDTH
    reference_height: int = TARGET_HEIGHT


DEFAULT_MINIMAP_GEOMETRY = MinimapGeometry()
DEFAULT_CALIBRATION_PATH = PROJECT_ROOT / "config" / "camera_calibration.json"


def is_window_foreground(hwnd: int) -> bool:
    """Return True if ``hwnd`` currently holds Windows foreground focus."""
    if sys.platform != "win32":
        return True
    return int(ctypes.windll.user32.GetForegroundWindow()) == int(hwnd)


@dataclass(frozen=True)
class YawEstimate:
    """Estimated 3D camera horizontal compass yaw from the North-up minimap.

    Compass convention: 0 deg = North (up), 90 deg = East (right),
    180 deg = South (down), 270 deg = West (left).
    """

    yaw_deg: float
    confidence: float
    valid: bool
    mode: str = "single_frame"


@dataclass(frozen=True)
class CameraCalibrationResult:
    """Result of live closed-loop deg_per_px horizontal sensitivity calibration."""

    deg_per_px: float
    samples: tuple[tuple[int, float, float], ...]
    std_deg_per_px: float
    initial_yaw_deg: float
    final_yaw_deg: float
    valid: bool
    minimap_bg: np.ndarray | None = None
    rejected_pairs: int = 0
    from_cache: bool = False


def validate_symmetric_pair(
    d1: int,
    delta1_deg: float,
    d2: int,
    delta2_deg: float,
    *,
    max_asymmetry_ratio: float = 0.25,
    min_delta_deg: float = 3.0,
) -> tuple[bool, float, float, float]:
    """Validate a paired (+dx, -dx) camera probe against human mouse interference.

    Computes ``rate1 = delta1_deg / d1`` and ``rate2 = delta2_deg / d2``.
    Rejects the pair if either delta is below ``min_delta_deg``, if the two
    rates disagree in sign, or if their relative mismatch
    ``|rate1 - rate2| / max(|rate1|, |rate2|)`` exceeds ``max_asymmetry_ratio``.

    Returns ``(accepted, rate1, rate2, asymmetry_ratio)``.
    """
    if d1 == 0 or d2 == 0:
        return False, 0.0, 0.0, 1.0
    if abs(delta1_deg) < min_delta_deg or abs(delta2_deg) < min_delta_deg:
        return False, 0.0, 0.0, 1.0

    rate1 = float(delta1_deg) / float(d1)
    rate2 = float(delta2_deg) / float(d2)
    if rate1 * rate2 <= 0.0:
        return False, rate1, rate2, 1.0

    denom = max(abs(rate1), abs(rate2))
    asymmetry = abs(rate1 - rate2) / denom if denom > 1e-12 else 1.0
    return asymmetry <= max_asymmetry_ratio, rate1, rate2, asymmetry


def save_calibration(
    result: CameraCalibrationResult,
    path: Path | str = DEFAULT_CALIBRATION_PATH,
    *,
    camera_h_sensitivity: int | None = None,
) -> Path:
    """Persist a verified camera sensitivity calibration to JSON."""
    if not result.valid or not math.isfinite(result.deg_per_px) or abs(result.deg_per_px) < 1e-6:
        raise ValueError(f"Refusing to persist invalid calibration result: {result!r}")

    target = Path(path)
    target.parent.mkdir(parents=True, exist_ok=True)
    payload: dict[str, object] = {
        "schema_version": 1,
        "deg_per_px": round(float(result.deg_per_px), 8),
        "std_deg_per_px": round(float(result.std_deg_per_px), 8),
        "sample_count": len(result.samples),
        "rejected_pairs": int(result.rejected_pairs),
        "camera_h_sensitivity": camera_h_sensitivity,
        "calibrated_at_utc": datetime.now(UTC).isoformat().replace("+00:00", "Z"),
    }
    target.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
    return target


def load_calibration(
    path: Path | str = DEFAULT_CALIBRATION_PATH,
    *,
    expected_h_sensitivity: int | None = None,
) -> CameraCalibrationResult | None:
    """Load a persisted camera calibration JSON if present and valid."""
    source = Path(path)
    if not source.is_file():
        return None
    try:
        raw = json.loads(source.read_text(encoding="utf-8"))
    except OSError, json.JSONDecodeError:
        return None
    if not isinstance(raw, dict):
        return None

    deg_per_px = raw.get("deg_per_px")
    std_deg = raw.get("std_deg_per_px", 0.0)
    if not isinstance(deg_per_px, (int, float)) or isinstance(deg_per_px, bool):
        return None
    deg_val = float(deg_per_px)
    if not math.isfinite(deg_val) or abs(deg_val) < 1e-6:
        return None

    stored_sens = raw.get("camera_h_sensitivity")
    if (
        expected_h_sensitivity is not None
        and stored_sens is not None
        and stored_sens != expected_h_sensitivity
    ):
        return None

    std_val = float(std_deg) if isinstance(std_deg, (int, float)) and not isinstance(std_deg, bool) else 0.0
    return CameraCalibrationResult(
        deg_per_px=deg_val,
        samples=(),
        std_deg_per_px=std_val if math.isfinite(std_val) else 0.0,
        initial_yaw_deg=0.0,
        final_yaw_deg=0.0,
        valid=True,
        minimap_bg=None,
        rejected_pairs=0,
        from_cache=True,
    )


@dataclass(frozen=True)
class RotateResult:
    """Outcome of a closed-loop rotate_to_yaw maneuver."""

    target_yaw_deg: float
    final_yaw_deg: float
    error_deg: float
    iterations: int
    total_dx_px: int
    converged: bool


def normalize_angle_deg(deg: float) -> float:
    """Normalize an angle in degrees into [0.0, 360.0)."""
    return float(deg % 360.0)


def angular_diff_deg(target_deg: float, current_deg: float) -> float:
    """Shortest signed angular delta (target - current) in (-180.0, 180.0].

    Positive means clockwise (turn right); negative means counter-clockwise (turn left).
    """
    diff = (float(target_deg) - float(current_deg) + 180.0) % 360.0 - 180.0
    if diff <= -180.0:
        diff += 360.0
    return float(diff)


@functools.lru_cache(maxsize=8)
def _build_cone_templates(
    geometry: MinimapGeometry,
) -> tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray]:
    """Precompute 360 flat-topped 90-degree camera-cone templates in minimap crop coordinates.

    Returns:
        dist: (S, S) float32 radius from crop center.
        t_diff: (360, S*S) float32 interior cone template for differential matching.
        t_in: (360, S*S) float32 interior template for single-frame contrast matching.
        t_out: (360, S*S) float32 surround ring template for single-frame contrast matching.
    """
    radius = geometry.crop_radius
    size = 2 * radius + 1
    yy, xx = np.mgrid[-radius : radius + 1, -radius : radius + 1].astype(np.float32)
    dist = np.hypot(xx, yy)
    ang = (np.degrees(np.arctan2(xx, -yy)) + 360.0) % 360.0

    hw = geometry.cone_half_angle_deg
    r_in = geometry.cone_inner_radius_px
    fwd_max = geometry.cone_max_forward_px
    r_out = geometry.cone_outer_radius_px

    t_diff = np.zeros((360, size, size), dtype=np.float32)
    t_in = np.zeros((360, size, size), dtype=np.float32)
    t_out = np.zeros((360, size, size), dtype=np.float32)

    fade_span = max(1.0, fwd_max - r_in + 1.0)
    for yaw in range(360):
        dth = ((ang - float(yaw) + 180.0) % 360.0) - 180.0
        ad = np.abs(dth)
        proj = dist * np.cos(np.radians(dth))

        inside_diff = (ad <= hw) & (dist >= r_in) & (proj <= fwd_max)
        t_diff[yaw] = np.where(
            inside_diff,
            np.clip(1.0 - (proj - r_in) / fade_span, 0.1, 1.0),
            0.0,
        )

        inside_single = (ad <= max(5.0, hw - 2.0)) & (dist >= r_in + 0.5) & (proj <= fwd_max - 1.0)
        t_in[yaw] = np.where(
            inside_single,
            np.clip(1.0 - (proj - r_in) / (fade_span + 1.0), 0.15, 1.0),
            0.0,
        )

        surround = ((ad <= hw) & (proj >= fwd_max + 0.5) & (proj <= r_out)) | (
            (ad >= hw + 3.0) & (ad <= hw + 20.0) & (dist >= r_in + 1.0) & (dist <= r_out - 3.0)
        )
        t_out[yaw] = surround.astype(np.float32)

    return dist, t_diff.reshape(360, -1), t_in.reshape(360, -1), t_out.reshape(360, -1)


def extract_minimap_crop(
    bgr_frame: np.ndarray,
    geometry: MinimapGeometry = DEFAULT_MINIMAP_GEOMETRY,
) -> np.ndarray:
    """Crop the (2R+1, 2R+1, 3) uint8 minimap center region from a BGR frame.

    Automatically rescales frames that do not match the canonical 1280x720 grid.
    """
    if bgr_frame.ndim != 3 or bgr_frame.shape[2] < 3:
        raise ValueError(f"Expected HxWx3 BGR frame, got shape {bgr_frame.shape}.")

    h, w = bgr_frame.shape[:2]
    frame = bgr_frame[:, :, :3]
    if (w, h) != (geometry.reference_width, geometry.reference_height):
        frame = cv2.resize(
            frame,
            (geometry.reference_width, geometry.reference_height),
            interpolation=cv2.INTER_AREA,
        )

    r = geometry.crop_radius
    cx, cy = geometry.center_x, geometry.center_y
    if cy - r < 0 or cx - r < 0 or cy + r + 1 > frame.shape[0] or cx + r + 1 > frame.shape[1]:
        raise ValueError(
            f"Minimap crop ({cx}±{r}, {cy}±{r}) exceeds frame dimensions {frame.shape[1]}x{frame.shape[0]}."
        )
    return np.ascontiguousarray(frame[cy - r : cy + r + 1, cx - r : cx + r + 1], dtype=np.uint8)


def estimate_minimap_background(
    bgr_frames: Sequence[np.ndarray],
    geometry: MinimapGeometry = DEFAULT_MINIMAP_GEOMETRY,
) -> np.ndarray:
    """Estimate the static cone-free minimap background via element-wise minimum.

    Because the camera view cone strictly brightens underlying map pixels via
    additive white alpha blending, taking the pixel-wise minimum over 2+ frames
    whose cones do not overlap completely removes the cone while keeping static
    terrain, icons, and the player arrow intact.
    """
    if len(bgr_frames) < 2:
        raise ValueError("Need at least 2 frames to estimate cone-free minimap background.")
    crops = [extract_minimap_crop(frame, geometry).astype(np.float32) for frame in bgr_frames]
    return np.min(np.stack(crops, axis=0), axis=0)


def _subdegree_peak(scores: np.ndarray) -> tuple[float, float]:
    """Locate the argmax angle with parabolic sub-degree refinement on a 360-bin circular curve."""
    best = int(np.argmax(scores))
    s_prev = float(scores[(best - 1) % 360])
    s_curr = float(scores[best])
    s_next = float(scores[(best + 1) % 360])
    denom = s_prev - 2.0 * s_curr + s_next
    delta = 0.0
    if abs(denom) > 1e-8:
        delta = float(np.clip(0.5 * (s_prev - s_next) / denom, -0.5, 0.5))
    return normalize_angle_deg(best + delta), s_curr


def _golden_arrow_mask(crop_bgr: np.ndarray, dist: np.ndarray, max_radius: float) -> np.ndarray:
    """Mask the opaque cream/gold player facing chevron so it does not bias cone fitting."""
    b = crop_bgr[:, :, 0].astype(np.float32)
    g = crop_bgr[:, :, 1].astype(np.float32)
    r = crop_bgr[:, :, 2].astype(np.float32)
    return (dist <= max_radius) & (r > 165.0) & (g > 155.0) & ((r - b) > 28.0)


def read_minimap_yaw_deg(
    bgr_frame: np.ndarray,
    *,
    reference_bg: np.ndarray | None = None,
    geometry: MinimapGeometry = DEFAULT_MINIMAP_GEOMETRY,
) -> YawEstimate:
    """Estimate 3D camera compass yaw in [0, 360) from the North-up minimap cone.

    When ``reference_bg`` (from ``estimate_minimap_background`` or a stationary
    prior capture) is provided, uses differential flat-topped 90-degree triangle
    template matching (< 1 ms, ~1-4 deg accuracy even on cluttered streets).
    Without ``reference_bg``, falls back to single-frame surround-subtracted
    brightness/desaturation template matching with POI-icon masking.
    """
    crop = extract_minimap_crop(bgr_frame, geometry)
    dist, t_diff, t_in, t_out = _build_cone_templates(geometry)
    crop_f = crop.astype(np.float32)
    arrow = _golden_arrow_mask(crop, dist, geometry.arrow_max_radius_px)

    if reference_bg is not None:
        if reference_bg.shape != crop.shape:
            bg = extract_minimap_crop(reference_bg, geometry).astype(np.float32)
        else:
            bg = reference_bg.astype(np.float32)

        pos = np.clip((crop_f - bg).mean(axis=-1) - 3.0, 0.0, None)
        valid = (~arrow) & (dist >= geometry.cone_inner_radius_px) & (dist <= geometry.cone_outer_radius_px)
        p_vec = (pos * valid).ravel()
        energy = float(p_vec.sum())
        p_norm = float(np.linalg.norm(p_vec))
        if energy < 60.0 or p_norm < 1e-5:
            return YawEstimate(yaw_deg=0.0, confidence=0.0, valid=False, mode="differential")

        v_vec = valid.astype(np.float32).ravel()
        t_norm = np.sqrt((t_diff**2) @ v_vec) + 1e-6
        scores = (t_diff @ p_vec) / (t_norm * p_norm)
        yaw, peak_cos = _subdegree_peak(scores)
        confidence = float(np.clip(peak_cos, 0.0, 1.0))
        return YawEstimate(
            yaw_deg=yaw,
            confidence=confidence,
            valid=confidence >= 0.45,
            mode="differential",
        )

    # Single-frame surround-subtracted cone estimator (no background reference)
    b, g, rch = crop_f[:, :, 0], crop_f[:, :, 1], crop_f[:, :, 2]
    gray = 0.114 * b + 0.587 * g + 0.299 * rch
    sat = cv2.cvtColor(crop, cv2.COLOR_BGR2HSV)[:, :, 1].astype(np.float32)

    arrow_m = cv2.dilate(arrow.astype(np.uint8), np.ones((3, 3), np.uint8)) > 0
    cyan = ((b > rch + 16.0) & (b > 95.0)).astype(np.uint8)
    cyan_m = cv2.dilate(cyan, np.ones((5, 5), np.uint8)) > 0
    dark = (gray < 42.0).astype(np.uint8)
    near_dark = cv2.dilate(dark, np.ones((7, 7), np.uint8)) > 0
    poi_white_m = near_dark & (gray > 175.0) & (sat < 55.0)
    poi_m = (dark > 0) | poi_white_m

    valid = (
        (~arrow_m)
        & (~cyan_m)
        & (~poi_m)
        & (dist >= geometry.cone_inner_radius_px)
        & (dist <= geometry.cone_outer_radius_px + 0.5)
    )
    v = valid.astype(np.float32).ravel()
    if float(v.sum()) < 80.0:
        return YawEstimate(yaw_deg=0.0, confidence=0.0, valid=False, mode="single_frame")

    feat = (gray - 0.35 * sat).ravel()
    f_in = (t_in @ (feat * v)) / np.maximum(t_in @ v, 1.0)
    f_out = (t_out @ (feat * v)) / np.maximum(t_out @ v, 1.0)
    scores = f_in - f_out
    yaw, peak_val = _subdegree_peak(scores)

    std = float(np.std(scores))
    snr = (peak_val - float(np.median(scores))) / (std + 1e-5)
    # Map SNR [1.0, 3.0] -> confidence [0.25, 0.95]
    confidence = float(np.clip((snr - 0.5) / 2.5, 0.0, 0.95)) if peak_val > 0 else 0.0
    valid_est = peak_val >= 8.0 and snr >= 1.2
    return YawEstimate(
        yaw_deg=yaw,
        confidence=confidence,
        valid=valid_est,
        mode="single_frame",
    )


def read_pair_yaw_delta_deg(
    before_frame: np.ndarray,
    after_frame: np.ndarray,
    *,
    geometry: MinimapGeometry = DEFAULT_MINIMAP_GEOMETRY,
) -> tuple[YawEstimate, YawEstimate, float]:
    """Estimate (before_yaw, after_yaw, signed_delta_deg) directly from two stationary frames.

    Subtracting two frames before/after a camera turn cancels the static minimap
    completely: positive residuals trace the new cone, negative residuals trace
    the old cone.
    """
    crop_a = extract_minimap_crop(before_frame, geometry)
    crop_b = extract_minimap_crop(after_frame, geometry)
    dist, t_diff, _, _ = _build_cone_templates(geometry)

    diff = (crop_b.astype(np.float32) - crop_a.astype(np.float32)).mean(axis=-1)
    arrow = _golden_arrow_mask(crop_b, dist, geometry.arrow_max_radius_px)
    valid = (~arrow) & (dist >= geometry.cone_inner_radius_px) & (dist <= geometry.cone_outer_radius_px)
    d_vec = (diff * valid).ravel()
    d_norm = float(np.linalg.norm(d_vec))
    if d_norm < 25.0:
        invalid = YawEstimate(yaw_deg=0.0, confidence=0.0, valid=False, mode="differential")
        return invalid, invalid, 0.0

    v_vec = valid.astype(np.float32).ravel()
    t_norm = np.sqrt((t_diff**2) @ v_vec) + 1e-6
    scores = (t_diff @ d_vec) / (t_norm * d_norm)

    after_yaw, after_peak = _subdegree_peak(scores)
    before_yaw, neg_peak = _subdegree_peak(-scores)
    after_conf = float(np.clip(after_peak * 1.4, 0.0, 1.0))
    before_conf = float(np.clip(neg_peak * 1.4, 0.0, 1.0))

    est_before = YawEstimate(
        yaw_deg=before_yaw,
        confidence=before_conf,
        valid=before_conf >= 0.35,
        mode="differential",
    )
    est_after = YawEstimate(
        yaw_deg=after_yaw,
        confidence=after_conf,
        valid=after_conf >= 0.35,
        mode="differential",
    )
    delta = angular_diff_deg(after_yaw, before_yaw)
    return est_before, est_after, delta


# ---------------------------------------------------------------------------
# Live CameraController (/world/camera_calibrated contract)
# ---------------------------------------------------------------------------


class CameraController:
    """Layer 1 closed-loop 3D camera calibration and yaw alignment controller.

    Implements the ``/world/camera_calibrated`` HSM gate:
    1. Measures live horizontal sensitivity ``deg_per_px = Δyaw / dx`` using
       paired symmetric ``(+dx, -dx)`` probes on the North-up minimap facing
       cone with foreground verification and >25% asymmetry rejection to guard
       against human mouse interference.
    2. Caches a cone-free minimap background crop at the current position for
       sub-2 deg differential yaw readout during closed-loop turns, and supports
       optional persistence to ``config/camera_calibration.json``.
    3. Acquires Unreal foreground focus via ``Seize`` ONLY for each brief
       relative-mouse pulse and immediately calls ``post_inactive()`` and
       restores the previous foreground window afterward.
    """

    def __init__(
        self,
        controller: Controller,
        *,
        hwnd: int | None = None,
        seize_controller: Controller | None = None,
        mouse_mover: Callable[[int, int], None] | None = None,
        foreground_check: Callable[[], bool] | None = None,
        calibration_path: Path | str | None = None,
        geometry: MinimapGeometry = DEFAULT_MINIMAP_GEOMETRY,
        deg_per_px: float | None = None,
        step_px: int = 20,
        step_interval_s: float = 0.005,
        dry_run: bool = False,
        sleep_fn: Callable[[float], None] = time.sleep,
    ) -> None:
        self._controller = controller
        self._hwnd = hwnd
        self._seize_controller = seize_controller
        self._owns_seize = False
        self._mouse_mover = mouse_mover
        self._foreground_check = foreground_check
        self._calibration_path: Path | None = Path(calibration_path) if calibration_path is not None else None
        self._geometry = geometry
        self._deg_per_px: float | None = deg_per_px
        self._step_px = step_px
        self._step_interval_s = step_interval_s
        self._dry_run = dry_run
        self._sleep = sleep_fn
        self._minimap_bg: np.ndarray | None = None
        self._calibrated: bool = deg_per_px is not None

    @property
    def geometry(self) -> MinimapGeometry:
        return self._geometry

    @property
    def deg_per_px(self) -> float | None:
        return self._deg_per_px

    @property
    def minimap_bg(self) -> np.ndarray | None:
        return self._minimap_bg

    @property
    def calibration_path(self) -> Path | None:
        return self._calibration_path

    @property
    def is_calibrated(self) -> bool:
        return self._calibrated and self._deg_per_px is not None

    def invalidate_background(self) -> None:
        """Clear cached stationary minimap background (call after walking/teleporting)."""
        self._minimap_bg = None

    def load_cached_calibration(
        self,
        path: Path | str | None = None,
        *,
        expected_h_sensitivity: int | None = None,
    ) -> CameraCalibrationResult | None:
        """Load persisted ``deg_per_px`` from JSON cache and mark controller calibrated."""
        target = Path(path) if path is not None else self._calibration_path
        if target is None:
            return None
        loaded = load_calibration(target, expected_h_sensitivity=expected_h_sensitivity)
        if loaded is not None and loaded.valid:
            self._deg_per_px = loaded.deg_per_px
            self._calibrated = True
        return loaded

    def _resolve_seize_controller(self) -> Controller | None:
        if self._mouse_mover is not None or self._dry_run:
            return None
        if self._seize_controller is not None:
            return self._seize_controller
        if sys.platform != "win32":
            return None

        target_hwnd = self._hwnd
        if target_hwnd is None:
            win = find_game_window()
            raw = win.hwnd.value if hasattr(win.hwnd, "value") else win.hwnd
            target_hwnd = int(raw) if raw is not None else None
            self._hwnd = target_hwnd
        if target_hwnd is None:
            return None

        seize_cfg = Win32ControllerConfig(
            mouse_method=MaaWin32InputMethodEnum.Seize,
            keyboard_method=MaaWin32InputMethodEnum.Seize,
        )
        self._seize_controller = create_win32_controller(target_hwnd, seize_cfg, connect=True)
        self._owns_seize = True
        return self._seize_controller

    def _is_foreground(self) -> bool:
        if self._foreground_check is not None:
            return bool(self._foreground_check())
        if self._dry_run or self._mouse_mover is not None or sys.platform != "win32":
            return True
        if self._hwnd is None:
            return True
        return is_window_foreground(self._hwnd)

    def _acquire_foreground(self, seize: Controller | None) -> None:
        """Bring SilverPalace to foreground and park cursor at viewport center without clicking."""
        if seize is not None:
            # Non-clicking touch_move activates foreground without triggering LMB attack.
            seize.post_touch_move(640, 360, contact=0, pressure=0).wait()
            self._sleep(0.15)
        if self._hwnd is not None and sys.platform == "win32" and not is_window_foreground(self._hwnd):
            user32 = ctypes.windll.user32
            user32.ShowWindow(self._hwnd, _SW_RESTORE)
            user32.SetForegroundWindow(self._hwnd)
            self._sleep(0.15)

    @contextmanager
    def _foreground_session(self) -> Generator[None]:
        """Acquire foreground Unreal camera focus cleanly and release immediately on exit."""
        if self._dry_run or self._mouse_mover is not None or sys.platform != "win32":
            yield
            return

        user32 = ctypes.windll.user32
        prev_fg = int(user32.GetForegroundWindow())
        seize = self._resolve_seize_controller()
        try:
            self._acquire_foreground(seize)
            yield
        finally:
            if seize is not None:
                seize.post_inactive().wait()
            if prev_fg and prev_fg != self._hwnd:
                user32.SetForegroundWindow(prev_fg)

    def _inject_delta(self, dx: int, dy: int = 0) -> None:
        if self._dry_run or (dx == 0 and dy == 0):
            return
        if self._mouse_mover is not None:
            self._mouse_mover(int(dx), int(dy))
            return
        send_relative_mouse_move(
            int(dx),
            int(dy),
            step_px=self._step_px,
            interval_s=self._step_interval_s,
        )

    def _pulse_camera(self, dx: int, dy: int = 0) -> bool:
        """Send one brief relative mouse pulse under verified foreground focus and immediately release."""
        if self._dry_run or (dx == 0 and dy == 0):
            return True
        with self._foreground_session():
            if not self._is_foreground():
                return False
            self._inject_delta(dx, dy)
            return self._is_foreground()

    def read_yaw(self, *, use_cached_bg: bool = True) -> YawEstimate:
        """Capture a live frame and estimate current compass yaw."""
        frame = capture_frame(self._controller)
        bg = self._minimap_bg if use_cached_bg else None
        return read_minimap_yaw_deg(frame, reference_bg=bg, geometry=self._geometry)

    def calibrate_sensitivity(
        self,
        *,
        probe_dx: int = 1800,
        pairs: int = 2,
        max_asymmetry_ratio: float = 0.25,
        max_retries: int = 2,
        settle_s: float = 0.25,
        use_cache: bool = False,
        save_cache: bool = True,
        camera_h_sensitivity: int | None = None,
    ) -> CameraCalibrationResult:
        """Measure live ``deg_per_px`` via human-interference-resistant symmetric probes.

        Each pair executes ``(+dx, -dx)`` (alternating ``(-dx, +dx)`` across pairs
        so the camera explores both directions and returns to its original yaw):
        - Focus is held only during each brief pulse and released via
          ``post_inactive()`` immediately afterward while ``FramePool`` captures
          the settled minimap frame in the background.
        - Foreground ownership (``GetForegroundWindow() == hwnd``) is verified
          before and after every pulse; any focus loss discards the pair.
        - Any pair whose ``+dx`` and ``-dx`` yaw gains disagree by more than
          ``max_asymmetry_ratio`` (default 25%) or disagree in sign is discarded
          as human mouse interference and never saved.
        """
        if pairs < 1:
            raise ValueError(f"pairs must be >= 1 for symmetric calibration, got {pairs}.")
        if probe_dx == 0:
            raise ValueError("probe_dx must be non-zero.")
        if not (0.0 < max_asymmetry_ratio <= 1.0):
            raise ValueError(f"max_asymmetry_ratio must be in (0, 1], got {max_asymmetry_ratio}.")
        if max_retries < 0:
            raise ValueError(f"max_retries must be >= 0, got {max_retries}.")

        if use_cache and self._calibration_path is not None:
            cached = self.load_cached_calibration(expected_h_sensitivity=camera_h_sensitivity)
            if cached is not None:
                return cached

        if self._dry_run:
            rate = self._deg_per_px if self._deg_per_px is not None else 0.05
            self._deg_per_px = rate
            self._calibrated = True
            return CameraCalibrationResult(
                deg_per_px=rate,
                samples=(),
                std_deg_per_px=0.0,
                initial_yaw_deg=0.0,
                final_yaw_deg=0.0,
                valid=True,
                minimap_bg=None,
            )

        accepted_pairs: list[tuple[int, int, np.ndarray, np.ndarray, np.ndarray, float, float]] = []
        rejected_pairs = 0
        max_attempts = pairs + max_retries

        for _ in range(max_attempts):
            if len(accepted_pairs) >= pairs:
                break

            sign = 1 if (len(accepted_pairs) % 2 == 0) else -1
            d1 = sign * abs(probe_dx)
            d2 = -d1

            f0 = capture_frame(self._controller)
            fg1 = self._pulse_camera(d1, 0)
            if settle_s > 0:
                self._sleep(settle_s)
            f1 = capture_frame(self._controller)

            fg2 = self._pulse_camera(d2, 0)
            if settle_s > 0:
                self._sleep(settle_s)
            f2 = capture_frame(self._controller)

            if not (fg1 and fg2):
                rejected_pairs += 1
                continue

            eb1, ea1, delta1 = read_pair_yaw_delta_deg(f0, f1, geometry=self._geometry)
            eb2, ea2, delta2 = read_pair_yaw_delta_deg(f1, f2, geometry=self._geometry)
            if not (eb1.valid and ea1.valid and eb2.valid and ea2.valid):
                rejected_pairs += 1
                continue

            ok, _r1, _r2, _asym = validate_symmetric_pair(
                d1,
                delta1,
                d2,
                delta2,
                max_asymmetry_ratio=max_asymmetry_ratio,
            )
            if not ok:
                rejected_pairs += 1
                continue

            accepted_pairs.append((d1, d2, f0, f1, f2, delta1, delta2))

        if not accepted_pairs:
            return CameraCalibrationResult(
                deg_per_px=0.0,
                samples=(),
                std_deg_per_px=0.0,
                initial_yaw_deg=0.0,
                final_yaw_deg=0.0,
                valid=False,
                minimap_bg=None,
                rejected_pairs=rejected_pairs,
            )

        # Build cone-free background across non-overlapping frames from accepted pairs.
        bg_frames: list[np.ndarray] = [accepted_pairs[0][2]]
        for _, _, _f0, f1, _f2, _, _ in accepted_pairs:
            bg_frames.append(f1)
        bg = estimate_minimap_background(bg_frames, self._geometry)

        samples: list[tuple[int, float, float]] = []
        rates: list[float] = []
        for d1, d2, f0, f1, f2, raw_delta1, raw_delta2 in accepted_pairs:
            e0 = read_minimap_yaw_deg(f0, reference_bg=bg, geometry=self._geometry)
            e1 = read_minimap_yaw_deg(f1, reference_bg=bg, geometry=self._geometry)
            e2 = read_minimap_yaw_deg(f2, reference_bg=bg, geometry=self._geometry)
            use_d1, use_d2 = raw_delta1, raw_delta2
            if e0.valid and e1.valid and e2.valid:
                ref_d1 = angular_diff_deg(e1.yaw_deg, e0.yaw_deg)
                ref_d2 = angular_diff_deg(e2.yaw_deg, e1.yaw_deg)
                ref_ok, _, _, _ = validate_symmetric_pair(
                    d1,
                    ref_d1,
                    d2,
                    ref_d2,
                    max_asymmetry_ratio=max_asymmetry_ratio,
                )
                if ref_ok:
                    use_d1, use_d2 = ref_d1, ref_d2

            r1 = use_d1 / float(d1)
            r2 = use_d2 / float(d2)
            samples.append((d1, use_d1, r1))
            samples.append((d2, use_d2, r2))
            rates.extend((r1, r2))

        median_rate = float(np.median(rates))
        std_rate = float(np.std(rates))
        init_est = read_minimap_yaw_deg(accepted_pairs[0][2], reference_bg=bg, geometry=self._geometry)
        final_est = read_minimap_yaw_deg(accepted_pairs[-1][4], reference_bg=bg, geometry=self._geometry)

        self._deg_per_px = median_rate
        self._minimap_bg = bg
        self._calibrated = True

        result = CameraCalibrationResult(
            deg_per_px=median_rate,
            samples=tuple(samples),
            std_deg_per_px=std_rate,
            initial_yaw_deg=init_est.yaw_deg if init_est.valid else 0.0,
            final_yaw_deg=final_est.yaw_deg if final_est.valid else 0.0,
            valid=True,
            minimap_bg=bg,
            rejected_pairs=rejected_pairs,
            from_cache=False,
        )
        if save_cache and self._calibration_path is not None:
            save_calibration(
                result,
                self._calibration_path,
                camera_h_sensitivity=camera_h_sensitivity,
            )
        return result

    def rotate_to_yaw(
        self,
        target_deg: float,
        *,
        tolerance_deg: float = 6.0,
        max_iters: int = 6,
        settle_s: float = 0.22,
        auto_calibrate: bool = True,
        max_step_dx: int = 3200,
    ) -> RotateResult:
        """Closed-loop rotate the 3D camera until minimap yaw converges to ``target_deg``.

        Releases foreground focus via ``post_inactive()`` immediately after each
        brief rotation pulse and aborts cleanly if foreground focus is lost.
        """
        target = normalize_angle_deg(target_deg)
        if tolerance_deg <= 0:
            raise ValueError(f"tolerance_deg must be positive, got {tolerance_deg}.")
        if max_iters < 1:
            raise ValueError(f"max_iters must be >= 1, got {max_iters}.")

        if self._dry_run:
            return RotateResult(
                target_yaw_deg=target,
                final_yaw_deg=target,
                error_deg=0.0,
                iterations=0,
                total_dx_px=0,
                converged=True,
            )

        if not self.is_calibrated:
            if not auto_calibrate:
                raise RuntimeError(
                    "CameraController is not calibrated. Call calibrate_sensitivity() "
                    "or pass auto_calibrate=True."
                )
            cal = self.calibrate_sensitivity()
            if not cal.valid:
                raise RuntimeError("Live camera sensitivity calibration failed (no valid yaw delta).")

        assert self._deg_per_px is not None
        rate = self._deg_per_px
        if abs(rate) < 1e-6:
            raise RuntimeError(f"Invalid calibrated deg_per_px={rate!r}.")

        total_dx = 0
        iterations = 0
        last_yaw = 0.0
        last_err = 180.0
        converged = False
        prev_frame: np.ndarray | None = None

        def _estimate_frame_yaw(curr_frame: np.ndarray, prior_frame: np.ndarray | None) -> YawEstimate:
            if self._minimap_bg is not None:
                est_bg = read_minimap_yaw_deg(
                    curr_frame,
                    reference_bg=self._minimap_bg,
                    geometry=self._geometry,
                )
                if est_bg.valid:
                    return est_bg
            if prior_frame is not None:
                _eb, ea, pair_delta = read_pair_yaw_delta_deg(
                    prior_frame,
                    curr_frame,
                    geometry=self._geometry,
                )
                if ea.valid and abs(pair_delta) >= 20.0:
                    if abs(pair_delta) >= 70.0 and self._minimap_bg is None:
                        self._minimap_bg = estimate_minimap_background(
                            [prior_frame, curr_frame],
                            self._geometry,
                        )
                    return ea
            return read_minimap_yaw_deg(curr_frame, reference_bg=None, geometry=self._geometry)

        for it in range(max_iters):
            frame = capture_frame(self._controller)
            est = _estimate_frame_yaw(frame, prev_frame)
            if not est.valid:
                break

            last_yaw = est.yaw_deg
            last_err = angular_diff_deg(target, est.yaw_deg)
            if abs(last_err) <= tolerance_deg:
                converged = True
                break

            # Slight damping on refinement iterations prevents micro-overshoot oscillation
            gain = 1.0 if it == 0 else 0.9
            raw_dx = round((last_err * gain) / rate)
            dx = max(-max_step_dx, min(max_step_dx, raw_dx))
            if dx == 0:
                converged = abs(last_err) <= tolerance_deg
                break

            fg_ok = self._pulse_camera(dx, 0)
            if not fg_ok:
                break
            prev_frame = frame
            total_dx += dx
            iterations += 1
            if settle_s > 0:
                self._sleep(settle_s)
        else:
            # Re-check final frame after the last applied correction
            frame = capture_frame(self._controller)
            est = _estimate_frame_yaw(frame, prev_frame)
            if est.valid:
                last_yaw = est.yaw_deg
                last_err = angular_diff_deg(target, est.yaw_deg)
                converged = abs(last_err) <= tolerance_deg

        return RotateResult(
            target_yaw_deg=target,
            final_yaw_deg=last_yaw,
            error_deg=last_err,
            iterations=iterations,
            total_dx_px=total_dx,
            converged=converged,
        )
