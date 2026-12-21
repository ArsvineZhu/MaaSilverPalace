"""Viewport coordinate projection and top-right stamina '+' safety redline (Layer 0)."""

from __future__ import annotations

from dataclasses import dataclass, field
from enum import StrEnum
from typing import TYPE_CHECKING

from maasp.platform.diag import ErrorCode, MaaSPError
from maasp.platform.registry import ViewportSettings, load_registry

if TYPE_CHECKING:
    import numpy as np

Box = tuple[int, int, int, int]
Point = tuple[int, int]


class AnchorMode(StrEnum):
    """Horizontal projection strategy from 1280x720 reference coordinates."""

    LEFT = "left"
    CENTER = "center"
    RIGHT = "right"
    PROPORTIONAL = "proportional"


def _default_viewport_settings() -> ViewportSettings:
    return load_registry().viewport


def _clamp_int(value: int, low: int, high: int) -> int:
    if high < low:
        return low
    return max(low, min(high, value))


@dataclass(frozen=True, slots=True)
class Viewport:
    """Projects 1280x720 reference geometry onto actual frame dimensions (16:9, 16:10, 21:9)."""

    width: int = 1280
    height: int = 720
    settings: ViewportSettings = field(default_factory=_default_viewport_settings)

    def __post_init__(self) -> None:
        if self.width <= 0 or self.height <= 0:
            raise ValueError(f"Viewport dimensions must be positive, got {self.width}x{self.height}")

    @classmethod
    def from_frame(
        cls,
        frame: np.ndarray,
        *,
        settings: ViewportSettings | None = None,
    ) -> Viewport:
        """Construct a ``Viewport`` from an image frame array ``(H, W, ...)``."""
        if frame.ndim < 2:
            raise ValueError(f"Expected frame with at least 2 dimensions, got shape {frame.shape}")
        resolved = settings if settings is not None else _default_viewport_settings()
        return cls(width=int(frame.shape[1]), height=int(frame.shape[0]), settings=resolved)

    @property
    def ref_width(self) -> int:
        return self.settings.reference_width

    @property
    def ref_height(self) -> int:
        return self.settings.reference_height

    @property
    def scale_y(self) -> float:
        return self.height / self.ref_height

    @property
    def scale_x(self) -> float:
        return self.width / self.ref_width

    def _project_x(self, ref_x: int, anchor: AnchorMode) -> int:
        sy = self.scale_y
        if anchor is AnchorMode.LEFT:
            raw = ref_x * sy
        elif anchor is AnchorMode.RIGHT:
            dist_from_right = (self.ref_width - ref_x) * sy
            raw = self.width - dist_from_right
        elif anchor is AnchorMode.CENTER:
            offset_from_center = (ref_x - self.ref_width * 0.5) * sy
            raw = self.width * 0.5 + offset_from_center
        else:
            raw = ref_x * self.scale_x
        return _clamp_int(round(raw), 0, self.width - 1)

    def _project_y(self, ref_y: int) -> int:
        return _clamp_int(round(ref_y * self.scale_y), 0, self.height - 1)

    def project_point(self, pt: Point, anchor: AnchorMode = AnchorMode.PROPORTIONAL) -> Point:
        """Project a reference ``(x, y)`` point and clamp inside ``[0, width) x [0, height)``."""
        return (self._project_x(pt[0], anchor), self._project_y(pt[1]))

    def project_box(self, box: Box, anchor: AnchorMode = AnchorMode.PROPORTIONAL) -> Box:
        """Project a reference ``(x, y, w, h)`` box and clamp strictly inside the frame."""
        x, y, w, h = box
        if w <= 0 or h <= 0:
            raise ValueError(f"Box width and height must be positive, got {box}")
        x0 = self._project_x(x, anchor)
        y0 = self._project_y(y)
        sx = self.scale_x if anchor is AnchorMode.PROPORTIONAL else self.scale_y
        pw = min(max(1, round(w * sx)), self.width - x0)
        ph = min(max(1, round(h * self.scale_y)), self.height - y0)
        return (x0, y0, pw, ph)

    def stamina_redline_box(self) -> Box:
        """Return the protected top-right stamina '+' box in current viewport pixels."""
        guard_w = round(self.settings.stamina_plus_guard_right_px * self.scale_y)
        guard_h = round(self.settings.stamina_plus_guard_top_px * self.scale_y)
        x0 = max(0, self.width - guard_w)
        return (x0, 0, self.width - x0, min(self.height, guard_h))

    def is_click_forbidden(self, x: int, y: int) -> bool:
        """Return True if ``(x, y)`` falls inside the top-right stamina '+' redline."""
        guard_w = round(self.settings.stamina_plus_guard_right_px * self.scale_y)
        guard_h = round(self.settings.stamina_plus_guard_top_px * self.scale_y)
        return x >= (self.width - guard_w) and y <= guard_h

    def assert_click_safe(self, x: int, y: int) -> None:
        """Raise ``MaaSPError(SAFETY_REDLINE_BLOCKED)`` if ``(x, y)`` is forbidden."""
        if self.is_click_forbidden(x, y):
            raise MaaSPError(
                ErrorCode.SAFETY_REDLINE_BLOCKED,
                f"Blocked click at ({x}, {y}) inside top-right stamina '+' redline "
                f"for viewport {self.width}x{self.height}",
                recoverable=True,
            )


def scale_point(
    pt: Point,
    ref_size: tuple[int, int],
    frame_size: tuple[int, int],
    anchor: AnchorMode = AnchorMode.PROPORTIONAL,
) -> Point:
    """Stateless point projection helper from ``ref_size`` onto ``frame_size``."""
    settings = ViewportSettings(
        reference_width=ref_size[0],
        reference_height=ref_size[1],
        stamina_plus_guard_right_px=280,
        stamina_plus_guard_top_px=65,
    )
    return Viewport(width=frame_size[0], height=frame_size[1], settings=settings).project_point(pt, anchor)


def scale_roi(
    roi: Box,
    ref_size: tuple[int, int],
    frame_size: tuple[int, int],
    anchor: AnchorMode = AnchorMode.PROPORTIONAL,
) -> Box:
    """Stateless ROI projection helper from ``ref_size`` onto ``frame_size``."""
    settings = ViewportSettings(
        reference_width=ref_size[0],
        reference_height=ref_size[1],
        stamina_plus_guard_right_px=280,
        stamina_plus_guard_top_px=65,
    )
    return Viewport(width=frame_size[0], height=frame_size[1], settings=settings).project_box(roi, anchor)
