"""Pure OCR parsers, affordability guardrails, and bounded-arena state classifier."""

from __future__ import annotations

import re
from collections.abc import Sequence
from typing import Any

import cv2
import numpy as np

from maasp.platform import OcrEntry, OcrReader, normalize_ocr_text

from .catalog import StaminaStageCatalog
from .models import ArenaState, Box, Point

_STAMINA_RATIO_RE = re.compile(r"(\d{1,4})\s*/\s*(\d{2,4})")
_PROGRESS_PCT_RE = re.compile(r"\d{1,3}%")


def parse_stamina_counter(text: str) -> tuple[int, int] | None:
    """Parse natural stamina counter text such as `'88/240'` into `(current, maximum)`."""
    match = _STAMINA_RATIO_RE.search(text)
    if not match:
        return None
    current, maximum = int(match.group(1)), int(match.group(2))
    if maximum < 60 or maximum > 1000 or current > 9999:
        return None
    return (current, maximum)


def parse_weekly_attempts(text: str) -> tuple[int, int] | None:
    """Parse weekly reward attempts text such as `'本周可收取奖励次数:0/3'` into `(remaining, total)`."""
    match = re.search(r"(\d+)\s*/\s*(\d+)", text)
    if not match:
        return None
    remaining, total = int(match.group(1)), int(match.group(2))
    if total <= 0 or total > 20 or remaining > total:
        return None
    return (remaining, total)


def can_afford_next_run(
    current_stamina: int | None,
    stage_cost: int,
    min_stamina_reserve: int,
) -> bool:
    """Return True iff executing another run keeps natural stamina >= `min_stamina_reserve`."""
    if stage_cost <= 0:
        return True
    if current_stamina is None:
        return False
    return current_stamina >= stage_cost and (current_stamina - stage_cost) >= max(0, min_stamina_reserve)


def compute_frame_fingerprint(frame_bgr: np.ndarray) -> bytes:
    """Compute a fast, deterministic 32x18 grayscale fingerprint for StuckStateTracker."""
    small = cv2.resize(frame_bgr, (32, 18), interpolation=cv2.INTER_AREA)
    gray = cv2.cvtColor(small, cv2.COLOR_BGR2GRAY) if small.ndim == 3 else small
    return bytes((gray // 16).astype(np.uint8).tobytes())


def entries_text(entries: Sequence[OcrEntry]) -> str:
    return " ".join(text for _, text in entries)


def _match_keywords(text: str, keywords: Sequence[str]) -> bool:
    norm = normalize_ocr_text(text)
    return bool(norm) and any(normalize_ocr_text(kw) in norm for kw in keywords if kw)


def _find_keyword_center(
    entries: Sequence[OcrEntry],
    keywords: Sequence[str],
    *,
    exclude: Sequence[str] = (),
) -> Point | None:
    norm_kws = [normalize_ocr_text(kw) for kw in keywords if kw]
    norm_excl = [normalize_ocr_text(kw) for kw in exclude if kw]
    for box, text in entries:
        norm = normalize_ocr_text(text)
        if any(ex in norm for ex in norm_excl):
            continue
        if any(kw in norm for kw in norm_kws):
            return (box[0] + box[2] // 2, box[1] + box[3] // 2)
    return None


def classify_arena_state(
    frame_bgr: np.ndarray,
    ocr_fn: OcrReader,
    catalog: StaminaStageCatalog,
) -> tuple[ArenaState, dict[str, Any]]:
    """Classify the current bounded-arena 3D combat frame using externalized ROIs & bilingual keywords."""
    meta: dict[str, Any] = {}

    def read_roi(name: str) -> list[OcrEntry]:
        roi: Box = catalog.arena_roi(name)
        return ocr_fn(frame_bgr, roi)

    def try_roi(name: str) -> list[OcrEntry]:
        try:
            return ocr_fn(frame_bgr, catalog.arena_roi(name))
        except KeyError:
            return []

    parsed_stamina = parse_stamina_counter(entries_text(read_roi("stamina_counter")))
    if parsed_stamina is None:
        parsed_stamina = parse_stamina_counter(entries_text(try_roi("reward_modal_stamina")))
    if parsed_stamina is not None:
        meta["stamina"], meta["stamina_max"] = parsed_stamina

    # 1. Hard safety priority: Stamina Refill Modal Guard (NEVER confirm!)
    if _match_keywords(entries_text(read_roi("refill_modal")), catalog.arena_keywords("refill_guard")):
        return ArenaState.REFILL_GUARD, meta

    # 2. Reward claim modal & Victory / Defeat settlement overlays
    settlement_entries = read_roi("settlement_actions")
    banner_text = entries_text(read_roi("banner"))
    combined = f"{banner_text} {entries_text(settlement_entries)}"

    retry_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("retry"))
    exit_xy = _find_keyword_center(settlement_entries, catalog.arena_keywords("exit"))
    claim_xy = _find_keyword_center(
        settlement_entries,
        catalog.arena_keywords("claim_rewards"),
        exclude=catalog.arena_keywords("claim_exclude"),
    )
    if retry_xy is not None:
        meta["retry_xy"] = retry_xy
    if exit_xy is not None:
        meta["exit_xy"] = exit_xy
    if claim_xy is not None:
        meta["claim_xy"] = claim_xy

    if _match_keywords(combined, catalog.arena_keywords("defeat")):
        return ArenaState.DEFEAT, meta
    if _match_keywords(combined, catalog.arena_keywords("claim_rewards")):
        return ArenaState.CLAIM_REWARDS, meta
    if _match_keywords(combined, catalog.arena_keywords("victory")) or (
        retry_xy is not None and exit_xy is not None
    ):
        return ArenaState.VICTORY, meta

    # 3. Tier / difficulty selection screen (shows 进入历练)
    try:
        tier_text = entries_text(ocr_fn(frame_bgr, catalog.ui_roi("weekly_enter_trial")))
    except KeyError:
        tier_text = ""
    if _match_keywords(tier_text, catalog.arena_keywords("tier_enter")):
        meta["enter_trial_xy"] = catalog.ui_click_xy("weekly_enter_trial")
        return ArenaState.TIER_SELECT, meta

    # 4. Loading screen
    loading_text = entries_text(read_roi("loading"))
    if _match_keywords(loading_text, catalog.arena_keywords("loading")) or _PROGRESS_PCT_RE.search(
        loading_text
    ):
        return ArenaState.LOADING, meta

    # 5. Active combat HUD / objective vs in-world interact prompts vs Main World idle HUD
    combat_text = (
        f"{banner_text} {entries_text(read_roi('combat_hud'))} {entries_text(try_roi('combat_objective'))}"
    )
    if _match_keywords(combat_text, catalog.arena_keywords("combat_active")):
        return ArenaState.COMBAT_ACTIVE, meta

    interact_text = entries_text(read_roi("interact_prompt"))
    if _match_keywords(interact_text, catalog.arena_keywords("reward_beacon_interact")):
        return ArenaState.REWARD_BEACON_INTERACT, meta
    if _match_keywords(interact_text, catalog.arena_keywords("interact_start")):
        return ArenaState.INTERACT_START, meta

    if _match_keywords(entries_text(read_roi("world_hud")), catalog.arena_keywords("world_idle")):
        return ArenaState.WORLD_IDLE, meta

    return ArenaState.UNKNOWN, meta


def classify_active_combat_fast(
    frame_bgr: np.ndarray,
    ocr_fn: OcrReader,
    catalog: StaminaStageCatalog,
) -> tuple[ArenaState, dict[str, Any]]:
    """Low-latency active-combat poll checking only `combat_objective` and `world_hud` first."""
    obj_text = entries_text(ocr_fn(frame_bgr, catalog.arena_roi("combat_objective")))
    if _match_keywords(obj_text, catalog.arena_keywords("combat_active")):
        return ArenaState.COMBAT_ACTIVE, {}
    world_text = entries_text(ocr_fn(frame_bgr, catalog.arena_roi("world_hud")))
    if _match_keywords(world_text, catalog.arena_keywords("world_idle")):
        return ArenaState.WORLD_IDLE, {}
    return classify_arena_state(frame_bgr, ocr_fn, catalog)
