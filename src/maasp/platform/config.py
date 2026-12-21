from __future__ import annotations

from dataclasses import dataclass, field
from pathlib import Path

from maa.define import (
    LoggingLevelEnum,
    MaaWin32InputMethodEnum,
    MaaWin32ScreencapMethodEnum,
)


def _resolve_resource_root(project_root: Path) -> Path:
    repo_res = project_root / "assets" / "resource"
    if repo_res.is_dir():
        return repo_res
    portable_res = project_root / "resource"
    if portable_res.is_dir():
        return portable_res
    return repo_res


PROJECT_ROOT = Path(__file__).resolve().parents[3]
DEFAULT_ASSETS_RESOURCE_ROOT = _resolve_resource_root(PROJECT_ROOT)
DEFAULT_RESOURCE_DIR = DEFAULT_ASSETS_RESOURCE_ROOT / "base"
DEFAULT_BILINGUAL_OCR_OVERLAY = DEFAULT_RESOURCE_DIR
DEFAULT_ZH_CN_OVERLAY = DEFAULT_ASSETS_RESOURCE_ROOT / "zh_cn"
DEFAULT_EN_US_OVERLAY = DEFAULT_ASSETS_RESOURCE_ROOT / "en_us"
DEFAULT_OCR_MODEL_DIR = DEFAULT_RESOURCE_DIR / "model" / "ocr"
DEFAULT_DATA_DIR = PROJECT_ROOT / "data"
DEFAULT_USER_DIR = PROJECT_ROOT
DEFAULT_UNKNOWN_ITEMS_LOG = PROJECT_ROOT / "logs" / "unknown_items.jsonl"


def locale_resource_overlays(locale: str = "zh_cn") -> tuple[Path, ...]:
    """Return the locale-specific MaaFramework overlay directory when its pipeline exists."""
    overlay = DEFAULT_ASSETS_RESOURCE_ROOT / locale
    if (overlay / "pipeline").is_dir():
        return (overlay,)
    return ()


def default_resource_overlays() -> tuple[Path, ...]:
    """Return default MaaFramework resource overlays.

    Empty by default because ``DEFAULT_RESOURCE_DIR`` points directly to the unified
    ``assets/resource/base`` bundle containing the bilingual ``ppocr_v6`` OCR model.
    """
    return ()


def daily_resource_overlays(locale: str = "zh_cn") -> tuple[Path, ...]:
    """Return MaaFramework overlays including declarative locale-specific ``SP_*`` pipelines."""
    return locale_resource_overlays(locale)


TARGET_WIDTH = 1280
TARGET_HEIGHT = 720

_SCREENCAP_NAME_MAP: dict[str, MaaWin32ScreencapMethodEnum] = {
    member.name.lower(): member
    for member in MaaWin32ScreencapMethodEnum
    if member != MaaWin32ScreencapMethodEnum.Null
}

_INPUT_NAME_MAP: dict[str, MaaWin32InputMethodEnum] = {
    member.name.lower(): member
    for member in MaaWin32InputMethodEnum
    if member != MaaWin32InputMethodEnum.Null
}


def parse_screencap_method(value: str | int | MaaWin32ScreencapMethodEnum) -> MaaWin32ScreencapMethodEnum:
    """Parse a Win32 screencap method enum from enum, int, or case-insensitive name."""
    if isinstance(value, MaaWin32ScreencapMethodEnum):
        return value
    if isinstance(value, int):
        return MaaWin32ScreencapMethodEnum(value)
    key = value.strip().lower()
    if key in _SCREENCAP_NAME_MAP:
        return _SCREENCAP_NAME_MAP[key]
    valid = ", ".join(
        sorted(m.name for m in MaaWin32ScreencapMethodEnum if m != MaaWin32ScreencapMethodEnum.Null)
    )
    raise ValueError(f"Unknown Win32 screencap method {value!r}. Valid values: {valid}")


def parse_input_method(value: str | int | MaaWin32InputMethodEnum) -> MaaWin32InputMethodEnum:
    """Parse a Win32 input method enum from enum, int, or case-insensitive name."""
    if isinstance(value, MaaWin32InputMethodEnum):
        return value
    if isinstance(value, int):
        return MaaWin32InputMethodEnum(value)
    key = value.strip().lower()
    if key in _INPUT_NAME_MAP:
        return _INPUT_NAME_MAP[key]
    valid = ", ".join(sorted(m.name for m in MaaWin32InputMethodEnum if m != MaaWin32InputMethodEnum.Null))
    raise ValueError(f"Unknown Win32 input method {value!r}. Valid values: {valid}")


@dataclass(frozen=True)
class Win32ControllerConfig:
    """Verified Win32Controller defaults for SilverPalace (UnrealWindow, 1280x720 scaled)."""

    class_name: str = "UnrealWindow"
    window_name_prefix: str = "SilverPalace"
    screencap_method: MaaWin32ScreencapMethodEnum = MaaWin32ScreencapMethodEnum.FramePool
    mouse_method: MaaWin32InputMethodEnum = MaaWin32InputMethodEnum.SendMessageWithCursorPos
    keyboard_method: MaaWin32InputMethodEnum = MaaWin32InputMethodEnum.SendMessageWithCursorPos
    screenshot_target_short_side: int = TARGET_HEIGHT


@dataclass(frozen=True)
class RuntimeConfig:
    """Configuration for initializing MaaFramework Toolkit, Resource, and Tasker."""

    resource_dir: Path = field(default_factory=lambda: DEFAULT_RESOURCE_DIR)
    resource_overlays: tuple[Path, ...] = field(default_factory=default_resource_overlays)
    user_dir: Path = field(default_factory=lambda: DEFAULT_USER_DIR)
    inference_provider: str = "auto"  # "auto" | "cpu" | "directml" | "webgpu"
    inference_device_id: int = -1
    debug_mode: bool = False
    save_draw: bool = False
    save_on_error: bool = True
    stdout_level: LoggingLevelEnum = LoggingLevelEnum.Error
    locale: str = "zh_cn"
    unknown_items_log_path: Path = field(default_factory=lambda: DEFAULT_UNKNOWN_ITEMS_LOG)
