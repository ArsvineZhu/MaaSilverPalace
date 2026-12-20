from __future__ import annotations

import json
import time
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import cv2
import numpy as np
from numpy.lib.stride_tricks import sliding_window_view

from .models import (
    MatchStep,
    OrderMatchResult,
    QteSignal,
    StageInfo,
    TileActionPlan,
    TileDecisionKind,
)

DEFAULT_LAYOUT_PATH = Path(__file__).with_name("ui_layout.json")


def _as_rect(raw: Sequence[int | float]) -> tuple[int, int, int, int]:
    return (int(raw[0]), int(raw[1]), int(raw[2]), int(raw[3]))


def _as_point(raw: Sequence[int | float]) -> tuple[int, int]:
    return (round(float(raw[0])), round(float(raw[1])))


def _crop_rect(frame: np.ndarray, rect: tuple[int, int, int, int]) -> np.ndarray:
    h, w = frame.shape[:2]
    x, y, rw, rh = rect
    x0 = max(0, min(w, x))
    y0 = max(0, min(h, y))
    x1 = max(x0, min(w, x + rw))
    y1 = max(y0, min(h, y + rh))
    return frame[y0:y1, x0:x1]


@dataclass(frozen=True)
class CoffeehouseLayout:
    """Externalized 1280x720 Coffeehouse geometry, ROIs, and vision thresholds."""

    raw: dict[str, Any]

    @property
    def width(self) -> int:
        return int(self.raw["coordinate_space"]["width"])

    @property
    def height(self) -> int:
        return int(self.raw["coordinate_space"]["height"])

    @property
    def lobby(self) -> dict[str, Any]:
        return self.raw["lobby"]

    @property
    def match(self) -> dict[str, Any]:
        return self.raw["match"]

    def lobby_point(self, name: str) -> tuple[int, int]:
        return _as_point(self.lobby["points"][name])

    def match_button(self, name: str) -> tuple[int, int]:
        return _as_point(self.match["buttons"][name])

    def stage_center(self, stage_index: int) -> tuple[int, int]:
        lb = self.lobby
        x = int(lb["stage_card_x"])
        y = round(float(lb["stage_card_y0"]) + float(lb["stage_card_dy"]) * stage_index)
        return (x, y)

    def tile_count(self, step: MatchStep) -> int:
        counts = self.match["tile_grid"]["step_tile_counts"]
        return int(counts[step.value])

    def tile_center(self, tile_index: int) -> tuple[int, int]:
        grid = self.match["tile_grid"]
        cols = int(grid["cols"])
        ox, oy = float(grid["origin_xy"][0]), float(grid["origin_xy"][1])
        sx, sy = float(grid["step_xy"][0]), float(grid["step_xy"][1])
        cx = round(ox + sx * (tile_index % cols))
        cy = round(oy + sy * (tile_index // cols))
        return (cx, cy)

    def tile_rect(self, tile_index: int) -> tuple[int, int, int, int]:
        cx, cy = self.tile_center(tile_index)
        hx, hy = self.match["tile_grid"]["half_size_xy"]
        return (cx - int(hx), cy - int(hy), int(hx) * 2, int(hy) * 2)

    def order_strip_rect(self) -> tuple[int, int, int, int]:
        return _as_rect(self.match["order_strip_roi"])

    def order_slot_rect(self, slot_index: int) -> tuple[int, int, int, int]:
        ox, oy, _, _ = self.order_strip_rect()
        stride = float(self.match["order_slot_stride_x"])
        bx, by, bw, bh = self.match["order_slot_hsv_box_xywh"]
        return (round(ox + stride * slot_index + bx), oy + int(by), int(bw), int(bh))


def load_coffeehouse_layout(
    path: Path | None = None,
    *,
    overrides: Mapping[str, Any] | None = None,
) -> CoffeehouseLayout:
    """Load Coffeehouse `ui_layout.json` with optional nested dict overrides."""
    target = path or DEFAULT_LAYOUT_PATH
    data: dict[str, Any] = json.loads(target.read_text(encoding="utf-8"))
    if overrides:
        _deep_merge(data, overrides)
    return CoffeehouseLayout(raw=data)


def _deep_merge(base: dict[str, Any], patch: Mapping[str, Any]) -> None:
    for key, val in patch.items():
        if isinstance(val, Mapping) and isinstance(base.get(key), dict):
            _deep_merge(base[key], val)
        else:
            base[key] = val


class FastIngredientMatcher:
    """Zero-OCR `< 5ms` OpenCV/NumPy matcher for Coffeehouse lobby & in-match serving."""

    def __init__(self, layout: CoffeehouseLayout | None = None) -> None:
        self.layout = layout or load_coffeehouse_layout()

    def read_lobby_stages(self, frame_bgr: np.ndarray) -> list[StageInfo]:
        """Decode unlocked/locked state, 0-3 stars, and selection highlight for all 7 stages (<0.5ms)."""
        lb = self.layout.lobby
        stage_specs: list[dict[str, Any]] = lb["stages"]
        star_y0 = float(lb["star_y0"])
        star_dy = float(lb["star_dy"])
        star_xs = [int(x) for x in lb["star_xs"]]
        hx, hy = int(lb["star_patch_half_xy"][0]), int(lb["star_patch_half_xy"][1])
        dark_g_max = int(lb["star_dark_green_max"])
        dark_min_px = int(lb["star_dark_min_pixels"])

        ux0, ux1 = int(lb["unlocked_x_slice"][0]), int(lb["unlocked_x_slice"][1])
        uy0_off, uy1_off = int(lb["unlocked_y_offsets"][0]), int(lb["unlocked_y_offsets"][1])
        unlocked_min = float(lb["unlocked_mean_min"])

        bx0, bx1 = int(lb["selected_border_x_slice"][0]), int(lb["selected_border_x_slice"][1])
        by_half = int(lb["selected_border_y_half"])
        border_g_min = int(lb["selected_border_green_min"])

        stages: list[StageInfo] = []
        for idx, spec in enumerate(stage_specs):
            y_star = round(star_y0 + star_dy * idx)
            cx, cy = self.layout.stage_center(idx)

            unlocked_patch = frame_bgr[y_star + uy0_off : y_star + uy1_off, ux0:ux1]
            unlocked = bool(unlocked_patch.size > 0 and float(unlocked_patch.mean()) >= unlocked_min)

            border_patch = frame_bgr[cy - by_half : cy + by_half, bx0:bx1, 1]
            selected = bool(unlocked and border_patch.size > 0 and int(border_patch.max()) >= border_g_min)

            stars = 0
            if unlocked:
                for sx in star_xs:
                    patch = frame_bgr[y_star - hy : y_star + hy, sx - hx : sx + hx, 1]
                    if patch.size > 0 and int((patch < dark_g_max).sum()) > dark_min_px:
                        stars += 1

            stages.append(
                StageInfo(
                    index=idx,
                    stage_id=str(spec["id"]),
                    name_zh=str(spec["names"]["zh_cn"]),
                    unlocked=unlocked,
                    stars=stars,
                    selected=selected,
                    click_point=(cx, cy),
                )
            )
        return stages

    def match_order_self_template(
        self,
        frame_bgr: np.ndarray,
        step: MatchStep,
    ) -> OrderMatchResult:
        """Match left order icons directly against downscaled right-side tiles (zero pre-captured templates).

        Adapted from MIT `Gloaming02/silverpalace-auto` (`coffee/coffee.py`) into 1280x720 coordinates,
        accelerated with exact vectorized BLAS normalized cross-correlation (identical math to
        `cv2.TM_CCOEFF_NORMED`, zero OpenCV thread-pool jitter). Typically executes in ~1.5-2.5ms.
        """
        t0 = time.perf_counter()
        m = self.layout.match
        strip = _crop_rect(frame_bgr, self.layout.order_strip_rect())
        tile_count = self.layout.tile_count(step)
        scale = float(m.get("self_template_scale", 0.35))
        resize_w = max(6, round(int(m["template_resize_wh"][0]) * scale))
        resize_h = max(6, round(int(m["template_resize_wh"][1]) * scale))
        trim = max(1, round(int(m["template_trim_px"]) * scale)) if int(m["template_trim_px"]) > 0 else 0

        templates: dict[int, np.ndarray] = {}
        for tile_idx in range(tile_count):
            tile_crop = _crop_rect(frame_bgr, self.layout.tile_rect(tile_idx))
            if tile_crop.size == 0:
                continue
            resized = cv2.resize(tile_crop, (resize_w, resize_h), interpolation=cv2.INTER_AREA)
            templates[tile_idx] = resized[trim:-trim, trim:-trim] if trim > 0 else resized

        score_matrix = self._batched_ncc_scores(
            strip,
            templates,
            tile_count=tile_count,
            scale=scale,
            start_slot=1 if step is MatchStep.MIX else 0,
        )
        required, matched_slots, slot_scores = self._decode_score_matrix(
            score_matrix,
            step=step,
            primary_thresh=float(m["thresholds"]["beans_primary"]),
            secondary_thresh=float(m["thresholds"]["beans_secondary"]),
            mix_thresh=float(m["thresholds"]["mix_item"]),
        )
        elapsed_ms = (time.perf_counter() - t0) * 1000.0
        return OrderMatchResult(
            step=step,
            required_tiles=required,
            matched_slots=matched_slots,
            slot_scores=slot_scores,
            elapsed_ms=elapsed_ms,
            method="self_template",
        )

    def _batched_ncc_scores(
        self,
        strip_bgr: np.ndarray,
        templates: Mapping[int, np.ndarray],
        *,
        tile_count: int,
        scale: float,
        start_slot: int = 0,
    ) -> np.ndarray:
        """Compute exact zero-mean unit-norm NCC across all order slots and templates in one BLAS pass."""
        m = self.layout.match
        slot_count = int(m["order_slot_count"])
        score_matrix = np.zeros((slot_count, tile_count), dtype=np.float32)
        if strip_bgr.size == 0 or not templates:
            return score_matrix

        sw_strip = max(8, round(strip_bgr.shape[1] * scale))
        sh_strip = max(8, round(strip_bgr.shape[0] * scale))
        strip_small = cv2.resize(strip_bgr, (sw_strip, sh_strip), interpolation=cv2.INTER_AREA).astype(
            np.float32
        )

        # Normalize all valid templates into (D, K) matrix
        first_tmpl = next(iter(templates.values()))
        kh, kw = int(first_tmpl.shape[0]), int(first_tmpl.shape[1])
        if sh_strip < kh or sw_strip < kw:
            return score_matrix

        valid_ids: list[int] = []
        vecs: list[np.ndarray] = []
        for tile_idx, tmpl in templates.items():
            if not (0 <= tile_idx < tile_count):
                continue
            if tmpl.shape[0] != kh or tmpl.shape[1] != kw:
                tmpl_use = cv2.resize(tmpl, (kw, kh), interpolation=cv2.INTER_AREA)
            else:
                tmpl_use = tmpl
            vec = tmpl_use.astype(np.float32).reshape(-1)
            vec = vec - float(vec.mean())
            norm = float(np.linalg.norm(vec))
            if norm > 1e-6:
                valid_ids.append(tile_idx)
                vecs.append(vec / norm)

        if not vecs:
            return score_matrix

        tmpl_mat = np.stack(vecs, axis=1)  # (D, K)
        stride_x = float(m["order_slot_stride_x"]) * scale
        search_off = round(int(m["order_slot_search_offset_x"]) * scale)
        search_w = max(4, round(int(m["order_slot_search_width_x"]) * scale))

        all_wins = sliding_window_view(strip_small, (kh, kw, 3))[:, :, 0]
        nx_max = int(all_wins.shape[1])
        dim = kh * kw * 3

        for slot_idx in range(start_slot, slot_count):
            x0 = max(0, round(slot_idx * stride_x) + search_off)
            x1 = min(nx_max, round(slot_idx * stride_x) + search_w)
            if x1 <= x0:
                continue
            patches = all_wins[:, x0:x1].reshape(-1, dim)
            patches = patches - patches.mean(axis=1, keepdims=True)
            norms = np.linalg.norm(patches, axis=1, keepdims=True)
            valid_mask = norms[:, 0] > 1e-4
            if not np.any(valid_mask):
                continue
            corr = (patches[valid_mask] / norms[valid_mask]) @ tmpl_mat
            best_per_tile = np.maximum(0.0, corr.max(axis=0))
            for col_i, tile_idx in enumerate(valid_ids):
                score_matrix[slot_idx, tile_idx] = float(best_per_tile[col_i])

        return score_matrix

    def match_order_hsv(
        self,
        frame_bgr: np.ndarray,
        step: MatchStep,
    ) -> OrderMatchResult:
        """Ultra-fast (<1.0ms) HSV 2D histogram correlation matcher between order slots and right-side tiles."""
        t0 = time.perf_counter()
        m = self.layout.match
        tile_count = self.layout.tile_count(step)
        slot_count = int(m["order_slot_count"])
        min_sat = float(m["thresholds"]["hsv_min_saturation_mean"])
        hsv_thresh = float(m["thresholds"]["hsv_match"])

        tile_hists: list[np.ndarray | None] = []
        for tile_idx in range(tile_count):
            crop = _crop_rect(frame_bgr, self.layout.tile_rect(tile_idx))
            tile_hists.append(self._hsv_hist(crop, min_sat=min_sat))

        score_matrix = np.zeros((slot_count, tile_count), dtype=np.float32)
        start_slot = 1 if step is MatchStep.MIX else 0
        for slot_idx in range(start_slot, slot_count):
            slot_crop = _crop_rect(frame_bgr, self.layout.order_slot_rect(slot_idx))
            slot_hist = self._hsv_hist(slot_crop, min_sat=min_sat)
            if slot_hist is None:
                continue
            for tile_idx, t_hist in enumerate(tile_hists):
                if t_hist is None:
                    continue
                corr = float(cv2.compareHist(slot_hist, t_hist, cv2.HISTCMP_CORREL))
                score_matrix[slot_idx, tile_idx] = max(0.0, corr)

        required, matched_slots, slot_scores = self._decode_score_matrix(
            score_matrix,
            step=step,
            primary_thresh=hsv_thresh,
            secondary_thresh=hsv_thresh,
            mix_thresh=hsv_thresh,
        )
        elapsed_ms = (time.perf_counter() - t0) * 1000.0
        return OrderMatchResult(
            step=step,
            required_tiles=required,
            matched_slots=matched_slots,
            slot_scores=slot_scores,
            elapsed_ms=elapsed_ms,
            method="hsv_color",
        )

    def match_order_template_bank(
        self,
        frame_bgr: np.ndarray,
        step: MatchStep,
        templates: Mapping[int, np.ndarray],
    ) -> OrderMatchResult:
        """Match left order slots against an external pre-calibrated tile_index -> BGR template bank."""
        t0 = time.perf_counter()
        m = self.layout.match
        strip = _crop_rect(frame_bgr, self.layout.order_strip_rect())
        tile_count = self.layout.tile_count(step)
        scale = float(m.get("self_template_scale", 0.35))
        scaled_bank: dict[int, np.ndarray] = {}
        for tile_idx, tmpl in templates.items():
            if not (0 <= tile_idx < tile_count) or tmpl.size == 0:
                continue
            tw = max(4, round(tmpl.shape[1] * scale))
            th = max(4, round(tmpl.shape[0] * scale))
            scaled_bank[tile_idx] = cv2.resize(tmpl, (tw, th), interpolation=cv2.INTER_AREA)

        score_matrix = self._batched_ncc_scores(
            strip,
            scaled_bank,
            tile_count=tile_count,
            scale=scale,
            start_slot=1 if step is MatchStep.MIX else 0,
        )
        required, matched_slots, slot_scores = self._decode_score_matrix(
            score_matrix,
            step=step,
            primary_thresh=float(m["thresholds"]["beans_primary"]),
            secondary_thresh=float(m["thresholds"]["beans_secondary"]),
            mix_thresh=float(m["thresholds"]["mix_item"]),
        )
        elapsed_ms = (time.perf_counter() - t0) * 1000.0
        return OrderMatchResult(
            step=step,
            required_tiles=required,
            matched_slots=matched_slots,
            slot_scores=slot_scores,
            elapsed_ms=elapsed_ms,
            method="template_bank",
        )

    def _decode_score_matrix(
        self,
        score_matrix: np.ndarray,
        *,
        step: MatchStep,
        primary_thresh: float,
        secondary_thresh: float,
        mix_thresh: float,
    ) -> tuple[tuple[int, ...], dict[int, int], dict[int, float]]:
        matched_slots: dict[int, int] = {}
        slot_scores: dict[int, float] = {}
        primary_count = int(self.layout.match["tile_grid"]["beans_primary_count"])

        if step is MatchStep.BEANS:
            row0 = score_matrix[0, :primary_count]
            best_primary = int(np.argmax(row0))
            best_score = float(row0[best_primary])
            if best_score < primary_thresh:
                return ((), {}, {})
            items: list[int] = [best_primary]
            matched_slots[0] = best_primary
            slot_scores[0] = round(best_score, 4)

            secondary_block = score_matrix[1:, primary_count:]
            if secondary_block.size > 0:
                flat_idx = int(np.argmax(secondary_block))
                rel_slot, rel_tile = divmod(flat_idx, secondary_block.shape[1])
                sec_score = float(secondary_block[rel_slot, rel_tile])
                if sec_score > secondary_thresh:
                    tile_idx = int(rel_tile + primary_count)
                    items.append(tile_idx)
                    matched_slots[int(rel_slot + 1)] = tile_idx
                    slot_scores[int(rel_slot + 1)] = round(sec_score, 4)
            return (tuple(items), matched_slots, slot_scores)

        # Step 1 (MIX): evaluate slots 1..3 across all available mix tiles
        items_mix: list[int] = []
        for slot_idx in range(1, score_matrix.shape[0]):
            row = score_matrix[slot_idx]
            best_tile = int(np.argmax(row))
            best_val = float(row[best_tile])
            if best_val > mix_thresh:
                if best_tile not in items_mix:
                    items_mix.append(best_tile)
                matched_slots[slot_idx] = best_tile
                slot_scores[slot_idx] = round(best_val, 4)
        return (tuple(items_mix), matched_slots, slot_scores)

    @staticmethod
    def _hsv_hist(crop_bgr: np.ndarray, *, min_sat: float) -> np.ndarray | None:
        if crop_bgr.size == 0:
            return None
        hsv = cv2.cvtColor(crop_bgr, cv2.COLOR_BGR2HSV)
        if float(hsv[:, :, 1].mean()) < min_sat:
            return None
        hist = cv2.calcHist([hsv], [0, 1], None, [18, 8], [0, 180, 0, 256])
        cv2.normalize(hist, hist, alpha=0.0, beta=1.0, norm_type=cv2.NORM_MINMAX)
        return hist

    def detect_match_step(self, frame_bgr: np.ndarray) -> MatchStep | None:
        """Zero-OCR `<0.05ms` classifier distinguishing Step 0 (BEANS) vs Step 1 (MIX) vs non-panel frames."""
        det = self.layout.match["step_detector"]
        r0 = _crop_rect(frame_bgr, _as_rect(det["row0_label_roi"]))
        r2 = _crop_rect(frame_bgr, _as_rect(det["row2_label_roi"]))
        dark = _crop_rect(frame_bgr, _as_rect(det["panel_dark_roi"]))
        if r0.size == 0 or r2.size == 0 or dark.size == 0:
            return None
        if float(r0.mean()) < float(det["row0_mean_min"]) or float(dark.mean()) > float(
            det["panel_dark_mean_max"]
        ):
            return None
        return MatchStep.MIX if float(r2.mean()) >= float(det["row2_mix_mean_min"]) else MatchStep.BEANS

    def is_settlement_screen(self, frame_bgr: np.ndarray) -> bool:
        """Zero-OCR `<0.05ms` detector for the 3-button settlement screen (`跳过并退出` / `重新挑战` / `领取奖励`)."""
        det = self.layout.match["settlement_detector"]
        gold = _crop_rect(frame_bgr, _as_rect(det["gold_claim_roi"]))
        skip = _crop_rect(frame_bgr, _as_rect(det["skip_btn_roi"]))
        if gold.size == 0 or skip.size == 0:
            return False
        gold_bgr = gold.mean(axis=(0, 1))
        return (
            float(gold_bgr[2]) >= float(det["gold_r_min"])
            and float(gold_bgr[1]) >= float(det["gold_g_min"])
            and float(gold_bgr[0]) >= float(det["gold_b_min"])
            and float(skip.mean()) <= float(det["skip_mean_max"])
        )

    def detect_selected_tiles(self, frame_bgr: np.ndarray, step: MatchStep) -> list[int]:
        """Detect which right-side ingredient tiles currently display the green selection checkmark."""
        badge = self.layout.match["selected_badge"]
        dx, dy = int(badge["offset_xy"][0]), int(badge["offset_xy"][1])
        half = int(badge["half_size"])
        g_min = int(badge["green_min"])
        min_px = int(badge["min_pixels"])

        selected: list[int] = []
        for tile_idx in range(self.layout.tile_count(step)):
            cx, cy = self.layout.tile_center(tile_idx)
            bx, by = cx + dx, cy + dy
            patch = frame_bgr[max(0, by - half) : by + half, max(0, bx - half) : bx + half, 1]
            if patch.size > 0 and int((patch > g_min).sum()) > min_px:
                selected.append(tile_idx)
        return selected

    def is_next_button_active(self, frame_bgr: np.ndarray) -> bool:
        """True when the bottom-right Serve/Next button is highlighted and clickable."""
        btn = self.layout.match["next_button"]
        patch = _crop_rect(frame_bgr, _as_rect(btn["active_roi"]))
        if patch.size == 0:
            return False
        return int(patch[:, :, 1].max()) > int(btn["active_green_max_min"])

    def is_reward_cost_insufficient(self, frame_bgr: np.ndarray) -> bool:
        """True when settlement Free Time cost digits turn red (insufficient stamina guard)."""
        guard = self.layout.match["guards"]
        patch = _crop_rect(frame_bgr, _as_rect(guard["settlement_cost_red_roi"])).astype(np.int32)
        if patch.size == 0:
            return False
        red_mask = (patch[:, :, 2] > int(guard["red_channel_min"])) & (
            patch[:, :, 1] < int(guard["green_channel_max"])
        )
        return int(red_mask.sum()) > int(guard["red_min_pixels"])

    def check_heat_qte_release(self, frame_bgr: np.ndarray, goal_y: int) -> bool:
        """Return True when the rising heat gauge hits the 1-frame pre-release threshold."""
        qte = self.layout.match["qte"]["heat"]
        x0, x1 = int(qte["bar_x_slice"][0]), int(qte["bar_x_slice"][1])
        dy0, dy1 = int(qte["release_y_offsets"][0]), int(qte["release_y_offsets"][1])
        r_min = int(qte["release_red_min"])
        ratio_min = float(qte["release_ratio_min"])
        patch = frame_bgr[max(0, goal_y + dy0) : goal_y + dy1, x0:x1, 2]
        if patch.size == 0:
            return False
        return float((patch > r_min).mean()) > ratio_min

    def analyze_foam_qte(
        self,
        frame_bgr: np.ndarray,
        arrow_template: np.ndarray,
        prev_arrow_y: float | None = None,
    ) -> QteSignal:
        """Track golden foam target zone and moving arrow with 1-frame velocity lead (<2ms)."""
        t0 = time.perf_counter()
        qte = self.layout.match["qte"]["foam"]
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
                cv2.cvtColor(arrow_template, cv2.COLOR_BGR2GRAY)
                if arrow_template.ndim == 3
                else arrow_template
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
