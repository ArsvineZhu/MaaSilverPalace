from __future__ import annotations

import time
from collections.abc import Sequence
from typing import Any

import cv2
import numpy as np
from numpy.lib.stride_tricks import sliding_window_view

from .models import MatchStep, QteSignal, TileActionPlan, TileDecisionKind


def _as_rect(raw: Sequence[int | float]) -> tuple[int, int, int, int]:
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def check_heat_qte_release(layout: Any, frame_bgr: np.ndarray, goal_y: int) -> bool:
    """Return True when the rising heat gauge hits the 1-frame pre-release threshold."""
    qte = layout.match["qte"]["heat"]
    x0, x1 = int(qte["bar_x_slice"][0]), int(qte["bar_x_slice"][1])
    dy0, dy1 = int(qte["release_y_offsets"][0]), int(qte["release_y_offsets"][1])
    r_min = int(qte["release_red_min"])
    ratio_min = float(qte["release_ratio_min"])
    patch = frame_bgr[max(0, goal_y + dy0) : goal_y + dy1, x0:x1, 2]
    if patch.size == 0:
        return False
    return float((patch > r_min).mean()) > ratio_min


def analyze_foam_qte(
    layout: Any,
    frame_bgr: np.ndarray,
    arrow_template: np.ndarray,
    prev_arrow_y: float | None = None,
) -> QteSignal:
    """Track golden foam target zone and moving arrow with 1-frame velocity lead (<2ms)."""
    t0 = time.perf_counter()
    qte = layout.match["qte"]["foam"]
    bx, by, bw, bh = _as_rect(qte["bar_roi"])
    bar = frame_bgr[by : by + bh, bx : bx + bw]
    bright = (
        (bar[:, :, 2].mean(axis=1) > float(qte["gold_r_min"]))
        & (bar[:, :, 1].mean(axis=1) > float(qte["gold_g_min"]))
        & (bar[:, :, 0].mean(axis=1) < float(qte["gold_b_max"]))
    )
    pos = np.where(bright)[0]
    ax, ay, aw, ah = _as_rect(qte["arrow_search_roi"])
    search = frame_bgr[ay : ay + ah, ax : ax + aw]

    if (
        int(qte["gold_band_min_px"]) < len(pos) < int(qte["gold_band_max_px"])
        and search.shape[0] >= arrow_template.shape[0]
        and search.shape[1] >= arrow_template.shape[1]
    ):
        s_gray = cv2.cvtColor(search, cv2.COLOR_BGR2GRAY) if search.ndim == 3 else search
        t_gray = (
            cv2.cvtColor(arrow_template, cv2.COLOR_BGR2GRAY) if arrow_template.ndim == 3 else arrow_template
        )
        scale = 0.5
        s_sm = cv2.resize(
            s_gray,
            (max(4, round(s_gray.shape[1] * scale)), max(4, round(s_gray.shape[0] * scale))),
            interpolation=cv2.INTER_AREA,
        ).astype(np.float32)
        t_sm = cv2.resize(
            t_gray,
            (max(4, round(t_gray.shape[1] * scale)), max(4, round(t_gray.shape[0] * scale))),
            interpolation=cv2.INTER_AREA,
        ).astype(np.float32)
        th, tw = t_sm.shape
        if s_sm.shape[0] >= th and s_sm.shape[1] >= tw:
            t_vec = t_sm.reshape(-1)
            t_vec = t_vec - float(t_vec.mean())
            t_norm = float(np.linalg.norm(t_vec))
            if t_norm > 1e-6:
                t_unit = t_vec / t_norm
                step_px = 2
                wins = sliding_window_view(s_sm, (th, tw))[::step_px, ::step_px]
                ny, nx = wins.shape[0], wins.shape[1]
                patches = wins.reshape(-1, th * tw)
                patches = patches - patches.mean(axis=1, keepdims=True)
                norms = np.linalg.norm(patches, axis=1)
                valid = norms > 1e-4
                best_val = 0.0
                best_y_sm = 0
                if np.any(valid):
                    scores = np.zeros(ny * nx, dtype=np.float32)
                    scores[valid] = (patches[valid] / norms[valid, None]) @ t_unit
                    best_flat = int(np.argmax(scores))
                    best_val = float(scores[best_flat])
                    best_y_sm = (best_flat // nx) * step_px
                if best_val > float(qte["arrow_match_min"]):
                    cur_y = float(ay + (best_y_sm / scale) + int(qte["arrow_y_offset"]))
                    goal_y = float(by + float(np.median(pos)))
                    clip_px = float(qte["speed_clip_px"])
                    speed = (
                        0.0
                        if prev_arrow_y is None
                        else float(np.clip(cur_y - prev_arrow_y, -clip_px, clip_px))
                    )
                    pred_y = cur_y + speed * float(qte["lead_factor"])
                    trigger = abs(pred_y - goal_y) < float(qte["trigger_tolerance_px"])
                    return QteSignal(
                        kind="foam",
                        target_y=goal_y,
                        current_y=cur_y,
                        predicted_y=pred_y,
                        should_trigger=trigger,
                        elapsed_ms=(time.perf_counter() - t0) * 1000.0,
                    )

    return QteSignal(
        kind="foam",
        target_y=None,
        current_y=None,
        predicted_y=None,
        should_trigger=False,
        elapsed_ms=(time.perf_counter() - t0) * 1000.0,
    )


def plan_tile_clicks(
    required_tiles: Sequence[int],
    selected_tiles: Sequence[int],
    *,
    next_active: bool,
    step: MatchStep,
    allow_extra_ingredients: bool = True,
    beans_primary_count: int = 3,
) -> TileActionPlan:
    """Choose the next deterministic tile action for the current order step.

    Honors the official Coffeehouse rule: extra ingredients incur zero rating penalty
    (`超出顾客需求之外的配料并不会影响顾客评价`). When `allow_extra_ingredients=True`,
    accidental extras never force a slow reset unless a conflicting mandatory primary bean
    slot was selected in Step 0.
    """
    if not required_tiles:
        if step is MatchStep.MIX:
            if selected_tiles and not allow_extra_ingredients:
                return TileActionPlan(
                    kind=TileDecisionKind.RESET_ORDER,
                    reason=f"unexpected_extra_tiles:{list(selected_tiles)}",
                )
            if next_active:
                return TileActionPlan(kind=TileDecisionKind.SERVE_NEXT, reason="no_mix_required")
        return TileActionPlan(kind=TileDecisionKind.WAIT, reason="order_not_ready")

    req_set = set(required_tiles)
    sel_set = set(selected_tiles)
    extras = [idx for idx in selected_tiles if idx not in req_set]

    if extras:
        if not allow_extra_ingredients:
            return TileActionPlan(
                kind=TileDecisionKind.RESET_ORDER,
                reason=f"unexpected_extra_tiles:{extras}",
            )
        # In Step 0, row 0 (0..2) is the single mandatory coffee base; a wrong base needs reset
        if step is MatchStep.BEANS and any(idx < beans_primary_count for idx in extras):
            return TileActionPlan(
                kind=TileDecisionKind.RESET_ORDER,
                reason=f"wrong_primary_bean:{extras}",
            )

    missing = [idx for idx in required_tiles if idx not in sel_set]
    if missing:
        return TileActionPlan(
            kind=TileDecisionKind.CLICK_TILE,
            tile_index=missing[0],
            reason=f"select_missing_tile:{missing[0]}",
        )

    if next_active:
        return TileActionPlan(kind=TileDecisionKind.SERVE_NEXT, reason="all_required_selected")

    return TileActionPlan(kind=TileDecisionKind.WAIT, reason="waiting_next_button_active")
