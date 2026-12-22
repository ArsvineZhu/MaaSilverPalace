from __future__ import annotations

import time
from pathlib import Path

import cv2
import numpy as np
from maa.context import Context
from maa.custom_recognition import CustomRecognition
from maa.define import Rect

from maasp.platform.config import DEFAULT_RESOURCE_DIR
from maasp.platform.telemetry import RunTelemetry

from ..models import BoardSnapshot, CardSnapshot
from .base import BaseCustomRecognition
from .layout import UILayout, load_ui_layout

DEFAULT_RANK_TEMPLATE_DIR = DEFAULT_RESOURCE_DIR / "image" / "ranks"

# Standard playing card rank labels for OCR fallback validation
_VALID_RANKS = frozenset({"A", "K", "Q", "J", "10", "9", "8", "7", "6", "5", "4", "3", "2"})


class BoardReaderRecognition(BaseCustomRecognition):
    """Data-driven match board reader supporting 1-12+ cards (incl. Argos 10-card overlapping hands)."""

    NAME = "SGBoardReader"

    def __init__(
        self,
        rank_template_dir: Path | None = None,
        *,
        layout: UILayout | None = None,
        resource_dir: Path | None = None,
        preferred_locale: str | None = None,
        telemetry: RunTelemetry | None = None,
    ) -> None:
        super().__init__()
        base_dir = resource_dir or DEFAULT_RESOURCE_DIR
        self._rank_template_dir = rank_template_dir or (base_dir / "image" / "ranks")
        self._layout = layout or load_ui_layout(resource_dir, preferred_locale=preferred_locale)
        self._telemetry = telemetry
        self._rank_templates: dict[str, np.ndarray] | None = None

    @property
    def layout(self) -> UILayout:
        return self._layout

    def set_telemetry(self, telemetry: RunTelemetry | None) -> None:
        self._telemetry = telemetry

    def _load_rank_templates(self) -> dict[str, np.ndarray]:
        if self._rank_templates is None:
            templates: dict[str, np.ndarray] = {}
            if self._rank_template_dir.is_dir():
                for path in sorted(self._rank_template_dir.glob("*.png")):
                    img = cv2.imread(str(path), cv2.IMREAD_GRAYSCALE)
                    if img is not None:
                        templates[path.stem] = img
            self._rank_templates = templates
        return self._rank_templates

    @staticmethod
    def _estimate_overlapping_card_count(
        image: np.ndarray,
        x_min: int,
        x_max: int,
        layout: UILayout,
    ) -> int:
        """Estimate card count (>8) from periodic dark card-edge dips when hand badge OCR is absent."""
        hg = layout.hand_geometry
        span = x_max - x_min
        y1 = hg.unselected_card_y1 + 6
        y2 = min(image.shape[0], hg.unselected_card_y1 + hg.unselected_card_h - 6)
        gray = cv2.cvtColor(image[y1:y2, x_min:x_max], cv2.COLOR_BGR2GRAY)
        col_mean = gray.mean(axis=0)

        # Score candidate counts N in 9..max_hand_cards by how dark the predicted card edges are
        best_n = 9
        best_score = float("inf")
        for n in range(9, hg.max_hand_cards + 1):
            stride = (span - hg.unselected_card_w) / (n - 1)
            if stride < 24.0:
                break
            edge_vals: list[float] = []
            for idx in range(1, n):
                ex = round(idx * stride)
                lo = max(0, ex - 2)
                hi = min(len(col_mean), ex + 3)
                if hi > lo:
                    edge_vals.append(float(col_mean[lo:hi].min()))
            if edge_vals:
                score = sum(edge_vals) / len(edge_vals)
                if score < best_score:
                    best_score = score
                    best_n = n
        return best_n

    @classmethod
    def detect_hand_slots(
        cls,
        image: np.ndarray,
        *,
        expected_count: int | None = None,
        layout: UILayout | None = None,
    ) -> list[tuple[int, int, int, int, bool]]:
        """Detect dynamic hand size (1..12+ cards, including overlapping hands) and selection lift.

        Returns list of `(x1, y1, visible_w, h, selected)` left-to-right.
        """
        ui = layout or load_ui_layout()
        hg = ui.hand_geometry
        bx, by, bw, bh = hg.scan_band_roi
        thr = hg.white_rgb_threshold

        band = image[by : by + bh, bx : bx + bw]
        white = (band[:, :, 0] > thr) & (band[:, :, 1] > thr) & (band[:, :, 2] > thr)
        col_ratio = white.mean(axis=0)
        xs = np.where(col_ratio > 0.35)[0] + bx
        if len(xs) < 40:
            return []

        x_min, x_max = int(xs[0]), int(xs[-1]) + 1
        span = x_max - x_min

        if expected_count is not None and 1 <= expected_count <= hg.max_hand_cards:
            count = expected_count
        elif span > round(8 * hg.unselected_card_w) + 6:
            count = cls._estimate_overlapping_card_count(image, x_min, x_max, ui)
        else:
            count = max(1, min(8, round(span / hg.unselected_card_w)))

        if count == 1:
            x1_list = [x_min]
            vis_widths = [max(1, min(span, round(hg.unselected_card_w)))]
        elif span < count * hg.unselected_card_w - 6.0:
            # Overlapping hand layout (e.g. 05 Argos 10-card hand inside ~603px container)
            stride = max(24.0, (span - hg.unselected_card_w) / (count - 1))
            x1_list = [round(x_min + idx * stride) for idx in range(count)]
            vis_widths = [
                max(1, round(stride)) if idx < count - 1 else max(1, round(hg.unselected_card_w))
                for idx in range(count)
            ]
        else:
            # Non-overlapping layout (1..8 cards)
            stride = span / count
            x1_list = [round(x_min + idx * stride) for idx in range(count)]
            vis_widths = [max(1, round(x_min + (idx + 1) * stride) - x1_list[idx]) for idx in range(count)]

        lift_y1, lift_y2 = hg.lift_y_range
        img_w = image.shape[1]
        slots: list[tuple[int, int, int, int, bool]] = []
        for x1, vis_w in zip(x1_list, vis_widths, strict=True):
            # Inspect lift strip strictly inside this card's unobstructed horizontal band
            pad_x = min(10, max(2, vis_w // 6))
            lx1 = max(0, min(img_w - 1, x1 + pad_x))
            lx2 = max(lx1 + 1, min(img_w, x1 + vis_w - pad_x))
            lift_patch = image[lift_y1:lift_y2, lx1:lx2]
            lift_white = float(
                (
                    (lift_patch[:, :, 0] > thr) & (lift_patch[:, :, 1] > thr) & (lift_patch[:, :, 2] > thr)
                ).mean()
            )
            selected = lift_white > 0.50

            y1 = hg.selected_card_y1 if selected else hg.unselected_card_y1
            h = hg.selected_card_h if selected else hg.unselected_card_h
            slots.append((x1, y1, vis_w, h, selected))

        return slots

    @staticmethod
    def normalize_card_crop(
        image: np.ndarray,
        slot: tuple[int, int, int, int, bool],
        *,
        layout: UILayout | None = None,
    ) -> np.ndarray:
        """Extract a normalized unselected-size BGR card crop, compensating for selection scale-up."""
        ui = layout or load_ui_layout()
        hg = ui.hand_geometry
        target_w = round(hg.unselected_card_w)
        target_h = hg.unselected_card_h

        x1, y1, vis_w, _h, selected = slot
        img_h, img_w = image.shape[:2]

        if selected:
            cx = x1 + max(vis_w, target_w) / 2.0
            sx1 = max(0, round(cx - hg.selected_card_w / 2.0))
            sy1 = max(0, hg.selected_card_y1)
            sx2 = min(img_w, sx1 + hg.selected_card_w)
            sy2 = min(img_h, sy1 + hg.selected_card_h)
            crop = image[sy1:sy2, sx1:sx2]
            return cv2.resize(crop, (target_w, target_h), interpolation=cv2.INTER_AREA)

        sx1 = max(0, x1)
        sy1 = max(0, y1)
        sx2 = min(img_w, sx1 + target_w)
        sy2 = min(img_h, sy1 + target_h)
        crop = image[sy1:sy2, sx1:sx2]
        if crop.shape[0] != target_h or crop.shape[1] != target_w:
            return cv2.resize(crop, (target_w, target_h), interpolation=cv2.INTER_AREA)
        return crop

    def recognize_rank(
        self,
        card_bgr: np.ndarray,
        context: Context | None = None,
    ) -> tuple[str | None, float]:
        """Recognize card rank via 13-rank template matching, with MaaFW OCR fallback."""
        rx, ry, rw, rh = self._layout.hand_geometry.rank_crop_roi
        gray = cv2.cvtColor(card_bgr, cv2.COLOR_BGR2GRAY)
        roi = gray[ry : ry + rh, rx : rx + rw]
        templates = self._load_rank_templates()

        best_rank: str | None = None
        best_score = -1.0
        for rank, tmpl in templates.items():
            if tmpl.shape[0] > roi.shape[0] or tmpl.shape[1] > roi.shape[1]:
                continue
            res = cv2.matchTemplate(roi, tmpl, cv2.TM_CCOEFF_NORMED)
            score = float(res.max())
            if score > best_score:
                best_score = score
                best_rank = rank

        if best_rank is not None and best_score >= 0.72:
            return best_rank, round(best_score, 4)

        if context is not None:
            ocr_hits = self.run_ocr_crop(
                context,
                card_bgr,
                (rx + 1, ry + 2, max(1, rw - 4), max(1, rh - 3)),
                scale=3,
                only_rec=True,
                pad=4,
            )
            for hit in ocr_hits:
                token = hit.text.strip().upper().replace("O", "0").replace("I", "1")
                if token in _VALID_RANKS:
                    return token, round(float(hit.score), 4)

        return best_rank, round(max(0.0, best_score), 4)

    @staticmethod
    def _sample_suit_rgb(
        patch: np.ndarray,
        *,
        min_colored: int,
    ) -> tuple[tuple[float, float, float] | None, int]:
        if patch.size == 0:
            return None, 0
        b = patch[:, :, 0].astype(np.float32)
        g = patch[:, :, 1].astype(np.float32)
        r = patch[:, :, 2].astype(np.float32)
        chroma = np.maximum(np.maximum(r, g), b) - np.minimum(np.minimum(r, g), b)
        luma = (r + g + b) / 3.0
        colored_mask = (chroma > 22.0) & (luma < 230.0)
        colored_count = int(colored_mask.sum())
        if colored_count < min_colored:
            return None, colored_count
        mr = float(r[colored_mask].mean())
        mg = float(g[colored_mask].mean())
        mb = float(b[colored_mask].mean())
        return (round(mr, 1), round(mg, 1), round(mb, 1)), colored_count

    @classmethod
    def classify_suit_and_insignia(
        cls,
        card_bgr: np.ndarray,
        *,
        exposed_w: int | None = None,
        layout: UILayout | None = None,
    ) -> tuple[str | None, str, tuple[float, float, float] | None]:
        """Classify suit via data-driven RGB prototypes from ui_layout.json and detect Insignias."""
        ui = layout or load_ui_layout()
        hg = ui.hand_geometry
        cx, cy, cw, ch = hg.center_suit_roi
        # Stay strictly inside the card's unobstructed horizontal strip on overlapping hands
        cx2 = cx + cw
        if exposed_w is not None:
            cx2 = min(cx2, max(cx + 8, exposed_w - 2))
        center = card_bgr[cy : cy + ch, cx:cx2]

        rgb, _colored_count = cls._sample_suit_rgb(center, min_colored=20)
        if rgb is None:
            # Fallback to mini suit icon below rank (unobstructed even under heavy overlap)
            mx, my, mw, mh = hg.mini_suit_roi
            mini = card_bgr[my : my + mh, mx : mx + mw]
            rgb, _ = cls._sample_suit_rgb(mini, min_colored=6)

        if rgb is None:
            luma = center.mean(axis=2) if center.size else np.empty((0,), dtype=np.float32)
            dark_count = int((luma < 170.0).sum())
            if dark_count > 80:
                return None, "chaos", None
            return None, "none", None

        vec = np.array(rgb, dtype=np.float32)
        suit = min(
            hg.suit_rgb_prototypes,
            key=lambda name: float(
                np.linalg.norm(vec - np.array(hg.suit_rgb_prototypes[name], dtype=np.float32))
            ),
        )

        # Detect Bellow Insignia silver-gray wings in upper card margins
        gray = cv2.cvtColor(card_bgr, cv2.COLOR_BGR2GRAY)
        left_wing = gray[34:54, 4:16]
        left_gray_ratio = float(((left_wing > 130) & (left_wing < 218)).mean())
        if exposed_w is None or exposed_w >= 70:
            right_wing = gray[34:54, 57:69]
            right_gray_ratio = float(((right_wing > 130) & (right_wing < 218)).mean())
            is_bellow = left_gray_ratio > 0.35 and right_gray_ratio > 0.35
        else:
            # On tightly overlapping cards (<70px exposed), right margin is covered by next card
            is_bellow = left_gray_ratio > 0.42
        insignia = "bellow" if is_bellow else "none"

        return suit, insignia, rgb

    def read_board(
        self,
        context: Context,
        image: np.ndarray,
        *,
        custom_rois: dict[str, list[int]] | None = None,
    ) -> BoardSnapshot:
        """Read full match board state (hand cards + HUD counters) from a 1280x720 BGR image."""
        t0 = time.perf_counter()
        snapshot = self._read_board_impl(context, image, custom_rois=custom_rois)
        if self._telemetry is not None:
            self._telemetry.record_board_read((time.perf_counter() - t0) * 1000.0)
        return snapshot

    def _read_board_impl(
        self,
        context: Context,
        image: np.ndarray,
        *,
        custom_rois: dict[str, list[int]] | None = None,
    ) -> BoardSnapshot:
        snapshot = BoardSnapshot()
        layout = self._layout

        if custom_rois:
            for field_name, coords in custom_rois.items():
                if len(coords) != 4:
                    continue
                roi_rect = (int(coords[0]), int(coords[1]), int(coords[2]), int(coords[3]))
                results = self.run_ocr(context, image, roi=roi_rect)
                texts = [r.text.strip() for r in results if r.text.strip()]
                snapshot.raw_ocr[field_name] = texts
                val = self.extract_first_int(texts)
                if field_name == "current_score":
                    snapshot.current_score = val
                elif field_name == "target_score":
                    snapshot.target_score = val
                elif field_name in ("hands_left", "plays_left"):
                    snapshot.plays_left = val
                elif field_name == "discards_left":
                    snapshot.discards_left = val
                elif field_name == "insider_info":
                    snapshot.insider_info = val
            return snapshot

        # 1. Read hand count badge FIRST so overlapping 9..12+ card hands (e.g. 05 Argos 10/10)
        #    get exact slot segmentation count!
        hand_cnt_res = self.run_ocr(context, image, roi=layout.roi("board_hand_count"))
        hand_cnt_texts = [r.text.strip() for r in hand_cnt_res if r.text.strip()]
        snapshot.raw_ocr["hand_count"] = hand_cnt_texts
        hand_frac = self.extract_fraction(hand_cnt_texts)
        expected_hand_count: int | None = None
        if hand_frac is not None:
            expected_hand_count, snapshot.hand_capacity = hand_frac

        # 2. Detect & parse hand cards
        slots = self.detect_hand_slots(
            image,
            expected_count=expected_hand_count,
            layout=layout,
        )
        click_y = layout.hand_geometry.click_y
        for idx, slot in enumerate(slots):
            x1, y1, vis_w, h, selected = slot
            card_bgr = self.normalize_card_crop(image, slot, layout=layout)
            rank, rank_conf = self.recognize_rank(card_bgr, context=context)
            suit, insignia, suit_rgb = self.classify_suit_and_insignia(
                card_bgr,
                exposed_w=None if selected else vis_w,
                layout=layout,
            )
            click_x = round(x1 + vis_w / 2.0)
            snapshot.hand.append(
                CardSnapshot(
                    slot_index=idx,
                    box=(x1, y1, vis_w, h),
                    click_point=(click_x, click_y),
                    rank=None if insignia == "chaos" else rank,
                    suit=None if insignia == "chaos" else suit,
                    selected=selected,
                    insignia=insignia,
                    edition="none",
                    rank_confidence=rank_conf,
                    suit_rgb=suit_rgb,
                )
            )
        snapshot.hand_count = len(snapshot.hand)

        # 3. HUD OCR using externalized ROIs from ui_layout.json
        you_res = self.run_ocr_crop(context, image, layout.roi("board_you_score"), scale=2, only_rec=True)
        you_texts = [r.text.strip() for r in you_res if r.text.strip()]
        snapshot.raw_ocr["you"] = you_texts
        snapshot.current_score = self.extract_first_int(you_texts)

        opp_res = self.run_ocr_crop(context, image, layout.roi("board_opponent_score"), scale=2, pad=6)
        opp_texts = [r.text.strip() for r in opp_res if r.text.strip()]
        snapshot.raw_ocr["opponent"] = opp_texts
        snapshot.target_score = self.extract_first_int(opp_texts)

        round_res = self.run_ocr(context, image, roi=layout.roi("board_round"))
        round_texts = [r.text.strip() for r in round_res if r.text.strip()]
        snapshot.raw_ocr["round"] = round_texts
        round_frac = self.extract_fraction(round_texts)
        if round_frac is not None:
            snapshot.round_num, snapshot.total_rounds = round_frac

        finale_res = self.run_ocr(context, image, roi=layout.roi("board_scarlet_finale_badge"))
        finale_texts = [r.text.strip() for r in finale_res if r.text.strip()]
        snapshot.raw_ocr["scarlet_finale"] = finale_texts
        snapshot.is_scarlet_finale = bool(
            layout.match_keyword(" ".join(finale_texts), "scarlet_finale") is not None
            or (snapshot.total_rounds is not None and snapshot.total_rounds > 12)
        )

        money_res = self.run_ocr(context, image, roi=layout.roi("board_insider_info"))
        money_texts = [r.text.strip() for r in money_res if r.text.strip()]
        snapshot.raw_ocr["insider_info"] = money_texts
        bankroll_texts = [t for t in money_texts if not t.startswith("+") and not t.startswith("-")]
        snapshot.insider_info = self.extract_first_int(bankroll_texts)

        play_res = self.run_ocr(context, image, roi=layout.roi("board_play_button_text"))
        play_texts = [r.text.strip() for r in play_res if r.text.strip()]
        snapshot.raw_ocr["play"] = play_texts
        snapshot.plays_left = self.extract_first_int(play_texts)

        discard_res = self.run_ocr(context, image, roi=layout.roi("board_discard_button_text"))
        discard_texts = [r.text.strip() for r in discard_res if r.text.strip()]
        snapshot.raw_ocr["discard"] = discard_texts
        snapshot.discards_left = self.extract_first_int(discard_texts)

        inf_res = self.run_ocr(context, image, roi=layout.roi("board_informants_count"))
        inf_texts = [r.text.strip() for r in inf_res if r.text.strip()]
        snapshot.raw_ocr["informants"] = inf_texts
        inf_frac = self.extract_fraction(inf_texts)
        if inf_frac is not None:
            snapshot.informants_count, snapshot.informants_max = inf_frac

        seal_res = self.run_ocr(context, image, roi=layout.roi("board_wax_seals_count"))
        seal_texts = [r.text.strip() for r in seal_res if r.text.strip()]
        snapshot.raw_ocr["wax_seals"] = seal_texts
        seal_frac = self.extract_fraction(seal_texts)
        if seal_frac is not None:
            snapshot.wax_seals_count, snapshot.wax_seals_max = seal_frac

        deck_res = self.run_ocr(context, image, roi=layout.roi("board_deck_count"))
        deck_texts = [r.text.strip() for r in deck_res if r.text.strip()]
        snapshot.raw_ocr["deck"] = deck_texts
        deck_frac = self.extract_fraction(deck_texts)
        if deck_frac is not None:
            snapshot.deck_remaining, snapshot.deck_total = deck_frac

        # Live hand preview (present whenever >=1 card is selected)
        lbl_res = self.run_ocr(context, image, roi=layout.roi("board_preview_hand_label"))
        lbl_texts = [r.text.strip() for r in lbl_res if r.score >= 0.5 and r.text.strip()]
        if lbl_texts:
            snapshot.preview_hand_label = " ".join(lbl_texts)
            chips_res = self.run_ocr(context, image, roi=layout.roi("board_preview_chips"))
            int_res = self.run_ocr(context, image, roi=layout.roi("board_preview_integrity"))
            snapshot.preview_chips = self.extract_first_int([r.text for r in chips_res])
            snapshot.preview_integrity = self.extract_first_int([r.text for r in int_res])

        snapshot.interactive = bool(
            snapshot.hand_count > 0
            and (snapshot.plays_left is not None or snapshot.discards_left is not None)
        )
        return snapshot

    def read_settle_counters(
        self,
        context: Context,
        image: np.ndarray,
    ) -> tuple[int | None, int | None, int | None]:
        """Lightweight settle probe reading only plays, discards, and score (3 OCR calls vs 14)."""
        layout = self._layout
        play_res = self.run_ocr(context, image, roi=layout.roi("board_play_button_text"))
        plays = self.extract_first_int([r.text.strip() for r in play_res if r.text.strip()])

        discard_res = self.run_ocr(context, image, roi=layout.roi("board_discard_button_text"))
        discards = self.extract_first_int([r.text.strip() for r in discard_res if r.text.strip()])

        you_res = self.run_ocr_crop(context, image, layout.roi("board_you_score"), scale=2, only_rec=True)
        score = self.extract_first_int([r.text.strip() for r in you_res if r.text.strip()])
        return plays, discards, score

    def analyze(
        self,
        context: Context,
        argv: CustomRecognition.AnalyzeArg,
    ) -> CustomRecognition.AnalyzeResult:
        params = self.parse_param(argv.custom_recognition_param)
        custom_rois = params.get("rois")
        snapshot = self.read_board(context, argv.image, custom_rois=custom_rois)

        box = (
            argv.roi
            if argv.roi.w > 0 and argv.roi.h > 0
            else Rect(0, 0, int(argv.image.shape[1]), int(argv.image.shape[0]))
        )
        return CustomRecognition.AnalyzeResult(
            box=box,
            detail=snapshot.to_detail(),
        )
