from __future__ import annotations

import hashlib
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import numpy as np
from maa.context import Context
from maa.custom_recognition import CustomRecognition
from maa.define import Rect

from maasp.platform.telemetry import RunTelemetry

from ..models import GameState, StateSnapshot
from .base import BaseCustomRecognition
from .layout import (
    UILayout,
    compact_ocr_text,
    load_character_specs,
    load_ui_layout,
    match_character_from_texts,
)


def _default_state_hit_boxes() -> dict[GameState, tuple[int, int, int, int]]:
    layout = load_ui_layout()
    boxes: dict[GameState, tuple[int, int, int, int]] = {}
    for st in GameState:
        if st is GameState.UNKNOWN:
            continue
        spec = layout.states.get(str(st))
        if spec is not None:
            boxes[st] = spec.hit_box
    return boxes


# Populated dynamically from resource/data/ui_layout.json (zero hardcoded coordinates)
STATE_HIT_BOXES: dict[GameState, tuple[int, int, int, int]] = _default_state_hit_boxes()


@dataclass(frozen=True)
class StateAnchorRule:
    """Optional custom override rule (retained for compatibility with unit tests)."""

    state: GameState
    roi: tuple[int, int, int, int]
    required_keywords: tuple[str, ...]
    hit_box: tuple[int, int, int, int]


DEFAULT_STATE_RULES: tuple[StateAnchorRule, ...] = ()


def image_fingerprint(image: np.ndarray) -> bytes:
    """Fast deterministic fingerprint of a 1280x720 frame for per-frame cache & stuck detection."""
    sample = np.ascontiguousarray(image[::16, ::16, :])
    return hashlib.blake2b(sample.tobytes(), digest_size=16).digest()


class StateClassifierRecognition(BaseCustomRecognition):
    """Data-driven bilingual (en_us + zh_cn) classifier for all Scarlet Gambit UI states.

    All ROIs, hit boxes, and localized OCR anchor patterns are loaded from `ui_layout.json`.
    Supports:
    - `custom_recognition_param.target_state`: return hit ONLY if classified state matches.
    - `custom_recognition_param.expected_states`: list of states accepted as hit (empty = any non-UNKNOWN).
    - Per-frame fingerprint cache so multiple state nodes on the same screenshot run OCR once.
    """

    NAME = "SGStateClassifier"

    def __init__(
        self,
        rules: tuple[StateAnchorRule, ...] = DEFAULT_STATE_RULES,
        *,
        layout: UILayout | None = None,
        resource_dir: Path | None = None,
        preferred_locale: str | None = None,
        telemetry: RunTelemetry | None = None,
    ) -> None:
        super().__init__()
        self._custom_rules = rules
        self._resource_dir = resource_dir
        self._layout = layout or load_ui_layout(resource_dir, preferred_locale=preferred_locale)
        self._characters = load_character_specs(resource_dir)
        self._telemetry = telemetry
        self._last_fp: bytes | None = None
        self._last_snapshot: StateSnapshot | None = None

    @property
    def layout(self) -> UILayout:
        return self._layout

    def set_telemetry(self, telemetry: RunTelemetry | None) -> None:
        self._telemetry = telemetry

    def classify(self, context: Context, image: np.ndarray) -> StateSnapshot:
        """Classify a 1280x720 BGR image into one of the Scarlet Gambit GameStates."""
        fp = image_fingerprint(image)
        if fp == self._last_fp and self._last_snapshot is not None:
            return self._last_snapshot

        t0 = time.perf_counter()
        snapshot = self._classify_uncached(context, image, fp_hex=fp.hex())
        elapsed_ms = (time.perf_counter() - t0) * 1000.0
        if self._telemetry is not None:
            self._telemetry.record_state_classify(elapsed_ms, str(snapshot.state))

        self._last_fp = fp
        self._last_snapshot = snapshot
        return snapshot

    def read_lobby_character(
        self,
        context: Context,
        image: np.ndarray,
    ) -> dict[str, Any] | None:
        """Read active Lobby character spec from `lobby_deck_info` ROI using characters.json."""
        roi = self._layout.roi("lobby_deck_info")
        texts = self._roi_texts(context, image, roi, min_score=0.35)
        matched = match_character_from_texts(texts, self._characters)
        if matched is not None:
            return matched

        # Upscaled crop fallback if background art reduced contrast on title/passive
        crop_hits = self.run_ocr_crop(context, image, roi, scale=2, min_score=0.35)
        crop_texts = [r.text.strip() for r in crop_hits if r.text.strip()]
        return match_character_from_texts(texts + crop_texts, self._characters)

    def _roi_texts(
        self,
        context: Context,
        image: np.ndarray,
        roi: tuple[int, int, int, int],
        *,
        min_score: float = 0.45,
    ) -> list[str]:
        results = self.run_ocr(context, image, roi=roi)
        return [r.text.strip() for r in results if r.score >= min_score and r.text.strip()]

    def _has_exclusive_keyword(
        self,
        state: GameState,
        other_state: GameState,
        roi_ref: str,
        text: str,
    ) -> list[str]:
        """Match anchor keywords that belong to `state` at `roi_ref` and NOT to `other_state`."""
        other_kws = {
            compact_ocr_text(kw)
            for spec in self._layout.state_anchor_specs(other_state, roi_ref=roi_ref)
            for kw in spec.keywords
        }
        compact = compact_ocr_text(text)
        hits: list[str] = []
        for spec in self._layout.state_anchor_specs(state, roi_ref=roi_ref):
            for kw in spec.keywords:
                kw_c = compact_ocr_text(kw)
                if kw_c not in other_kws and kw_c in compact:
                    hits.append(kw)
        return hits

    def _classify_uncached(
        self,
        context: Context,
        image: np.ndarray,
        *,
        fp_hex: str,
    ) -> StateSnapshot:
        layout = self._layout
        collected: list[str] = []
        probed_cache: dict[str, str] = {}

        def probe_roi(roi_key: str, min_score: float = 0.45) -> str:
            if roi_key in probed_cache:
                return probed_cache[roi_key]
            texts = self._roi_texts(context, image, layout.roi(roi_key), min_score=min_score)
            collected.extend(texts)
            joined = " ".join(texts)
            probed_cache[roi_key] = joined
            return joined

        def make(
            state: GameState,
            anchors: list[str],
            *,
            animating: bool = False,
            challenge_locked: bool = False,
            has_claim_rewards: bool | None = None,
        ) -> StateSnapshot:
            return StateSnapshot(
                state=state,
                confidence=0.95,
                matched_anchors=anchors,
                ocr_texts=collected,
                animating=animating,
                frame_fingerprint=fp_hex,
                challenge_locked=challenge_locked,
                has_claim_rewards=has_claim_rewards,
            )

        # 1. Bottom action bar — fast-path discriminator for Shop, Finale Prompt, Reward Claim,
        #    Tutorial Modal, Wax Seal Target, Lobby, Level Select, and Defeat Actions.
        bottom = probe_roi("state_bottom_bar")

        shop_hits = layout.match_state_anchor(GameState.TABLE_SERVICE_SHOP, "state_bottom_bar", bottom)
        if shop_hits:
            return make(GameState.TABLE_SERVICE_SHOP, shop_hits)

        finale_hits = layout.match_state_anchor_keywords_all(
            GameState.SCARLET_FINALE_PROMPT, "state_bottom_bar", bottom
        )
        if finale_hits and (
            len(finale_hits) >= 2 or layout.match_keyword(bottom, "scarlet_finale") is not None
        ):
            return make(GameState.SCARLET_FINALE_PROMPT, finale_hits)

        reward_hits = layout.match_state_anchor(GameState.REWARD_CLAIM, "state_bottom_bar", bottom)
        if reward_hits:
            has_claim = (
                layout.match_keyword(bottom, "claim_rewards") is not None
                or layout.match_keyword(bottom, "skip_and_exit") is not None
            )
            return make(GameState.REWARD_CLAIM, reward_hits, has_claim_rewards=has_claim)

        # Distinguish TUTORIAL_MODAL ("Confirm" + tutorial header) from WAX_SEAL_TARGET ("Cancel" [+ "Confirm"])
        wax_hits = layout.match_state_anchor_keywords_all(
            GameState.WAX_SEAL_TARGET, "state_bottom_bar", bottom
        )
        if wax_hits:
            tut_confirm_hits = layout.match_state_anchor(
                GameState.TUTORIAL_MODAL, "state_tutorial_confirm", bottom
            )
            if tut_confirm_hits:
                tut_hdr = probe_roi("state_tutorial_header")
                tut_hdr_hits = layout.match_state_anchor(
                    GameState.TUTORIAL_MODAL, "state_tutorial_header", tut_hdr
                )
                if tut_hdr_hits:
                    return make(GameState.TUTORIAL_MODAL, [*tut_hdr_hits, *tut_confirm_hits])

            cancel_hits = self._has_exclusive_keyword(
                GameState.WAX_SEAL_TARGET,
                GameState.TUTORIAL_MODAL,
                "state_bottom_bar",
                bottom,
            )
            # Filter out confirm keywords when checking if cancel alone is present
            confirm_kws = {
                compact_ocr_text(kw)
                for spec in layout.state_anchor_specs(
                    GameState.TUTORIAL_MODAL, roi_ref="state_tutorial_confirm"
                )
                for kw in spec.keywords
            }
            non_confirm_hits = [kw for kw in cancel_hits if compact_ocr_text(kw) not in confirm_kws]
            has_confirm = bool(tut_confirm_hits)

            if non_confirm_hits and has_confirm:
                return make(GameState.WAX_SEAL_TARGET, [*non_confirm_hits, *tut_confirm_hits])
            if non_confirm_hits:
                meta = probe_roi("state_board_meta")
                meta_hits = layout.match_state_anchor(GameState.MATCH_BOARD, "state_board_meta", meta)
                if meta_hits:
                    return make(GameState.WAX_SEAL_TARGET, [*non_confirm_hits, *meta_hits])

        lobby_btn_hits = layout.match_state_anchor(GameState.LOBBY, "state_bottom_bar", bottom)
        if lobby_btn_hits:
            top_left = probe_roi("state_top_left")
            lobby_top_hits = layout.match_state_anchor(GameState.LOBBY, "state_top_left", top_left)
            if lobby_top_hits:
                return make(GameState.LOBBY, [*lobby_top_hits, *lobby_btn_hits], challenge_locked=False)

        begin_hits = layout.match_state_anchor(GameState.LEVEL_SELECT, "state_bottom_bar", bottom)
        if begin_hits:
            top_left = probe_roi("state_top_left")
            level_top_hits = layout.match_state_anchor(GameState.LEVEL_SELECT, "state_top_left", top_left)
            if level_top_hits:
                return make(GameState.LEVEL_SELECT, [*level_top_hits, *begin_hits])

        defeat_btn_hits = layout.match_state_anchor(GameState.DEFEAT_ACTIONS, "state_bottom_bar", bottom)
        if defeat_btn_hits:
            settle_hdr = probe_roi("state_settle_header")
            defeat_hdr_hits = layout.match_state_anchor(
                GameState.DEFEAT_SUMMARY, "state_settle_header", settle_hdr
            )
            if defeat_hdr_hits:
                return make(GameState.DEFEAT_ACTIONS, [*defeat_hdr_hits, *defeat_btn_hits])
            # Post-claim Victory Reward screen ("Exit" + "Try Again", no Claim Rewards button)
            return make(GameState.REWARD_CLAIM, defeat_btn_hits, has_claim_rewards=False)

        # Fast-path MATCH_BOARD when unobstructed bright hand cards sit at the bottom
        # (skips 6 irrelevant modal/banner OCR probes on active play frames).
        hx, hy, hw, hh = layout.roi("state_hand_presence_band")
        white_thr = layout.hand_geometry.white_rgb_threshold
        hand_band = image[hy : hy + hh, hx : hx + hw]
        white_cols = (
            (hand_band[:, :, 0] > white_thr)
            & (hand_band[:, :, 1] > white_thr)
            & (hand_band[:, :, 2] > white_thr)
        ).mean(axis=0)
        has_hand_cards_fast = int((white_cols > 0.35).sum()) >= 50
        if has_hand_cards_fast:
            fast_meta = probe_roi("state_board_meta")
            fast_meta_hits = layout.match_state_anchor(GameState.MATCH_BOARD, "state_board_meta", fast_meta)
            if fast_meta_hits:
                fast_deck = probe_roi("state_deck_header")
                fast_deck_hits = layout.match_state_anchor(
                    GameState.DECK_VIEW_POPUP, "state_deck_header", fast_deck
                )
                if fast_deck_hits:
                    return make(GameState.DECK_VIEW_POPUP, fast_deck_hits)
                fast_btns = probe_roi("state_board_buttons")
                fast_btn_hits = layout.match_state_anchor(
                    GameState.MATCH_BOARD, "state_board_buttons", fast_btns
                )
                if fast_btn_hits:
                    return make(GameState.MATCH_BOARD, [*fast_meta_hits, *fast_btn_hits], animating=False)

        # 2. Paused modal (left button column)
        pause_col = probe_roi("state_pause_col")
        pause_hits = layout.match_state_anchor(GameState.PAUSED_MODAL, "state_pause_col", pause_col)
        if pause_hits:
            return make(GameState.PAUSED_MODAL, pause_hits)

        # 3. Rules modal header
        rules_hdr = probe_roi("state_rules_header")
        rules_hits = layout.match_state_anchor(GameState.RULES_MODAL, "state_rules_header", rules_hdr)
        if rules_hits:
            return make(GameState.RULES_MODAL, rules_hits)

        # 4. Hand Types overlay header (guard against Drink upgrade animation via `hand_level` regex!)
        hand_hdr = probe_roi("state_hand_types_header")
        hand_hits = layout.match_state_anchor_keywords_all(
            GameState.HAND_TYPES_OVERLAY, "state_hand_types_header", hand_hdr
        )
        if hand_hits:
            is_drink_level_banner = any(
                pat.search(hand_hdr) for pat in layout.compiled_patterns("hand_level")
            )
            # First keyword per locale is the table-specific header ("chips x integrity" / "传闻")
            primary_headers = {
                compact_ocr_text(spec.keywords[0])
                for spec in layout.state_anchor_specs(
                    GameState.HAND_TYPES_OVERLAY, roi_ref="state_hand_types_header"
                )
                if spec.keywords
            }
            has_primary = any(compact_ocr_text(kw) in primary_headers for kw in hand_hits)
            if has_primary or not is_drink_level_banner:
                return make(GameState.HAND_TYPES_OVERLAY, hand_hits)

        # 5. Round Start & Round Success banners
        banner = probe_roi("state_round_banner")
        rs_hits = layout.match_state_anchor(GameState.ROUND_START, "state_round_banner", banner)
        if rs_hits:
            return make(GameState.ROUND_START, rs_hits)
        rsucc_hits = layout.match_state_anchor(GameState.ROUND_SUCCESS, "state_round_banner", banner)
        if rsucc_hits:
            return make(GameState.ROUND_SUCCESS, rsucc_hits)

        # 6. Victory Summary / Defeat Summary / Settlement Mid
        settle_hdr = probe_roi("state_settle_header")
        vic_hdr_hits = layout.match_state_anchor(GameState.VICTORY_SUMMARY, "state_settle_header", settle_hdr)
        if vic_hdr_hits:
            mid = probe_roi("state_settle_mid")
            mid_hits = layout.match_state_anchor(GameState.REWARD_CLAIM, "state_settle_mid", mid)
            if mid_hits:
                has_claim = (
                    layout.match_keyword(bottom, "claim_rewards") is not None
                    or layout.match_keyword(bottom, "skip_and_exit") is not None
                )
                return make(
                    GameState.REWARD_CLAIM,
                    [*vic_hdr_hits, *mid_hits],
                    has_claim_rewards=has_claim,
                )
            return make(GameState.VICTORY_SUMMARY, vic_hdr_hits)

        def_hdr_hits = layout.match_state_anchor(GameState.DEFEAT_SUMMARY, "state_settle_header", settle_hdr)
        if def_hdr_hits:
            mid = probe_roi("state_settle_mid")
            mid_hits = layout.match_state_anchor(GameState.DEFEAT_ACTIONS, "state_settle_mid", mid)
            if mid_hits:
                return make(GameState.DEFEAT_ACTIONS, [*def_hdr_hits, *mid_hits])
            return make(GameState.DEFEAT_SUMMARY, def_hdr_hits)

        # Secondary check for Victory/Defeat summary if crest occluded header text
        summary_stats = probe_roi("state_summary_stats")
        stats_hits = layout.match_state_anchor(
            GameState.VICTORY_SUMMARY, "state_summary_stats", summary_stats
        )
        if stats_hits:
            cx, cy, cw, ch = layout.roi("state_summary_crest")
            crest = image[cy : cy + ch, cx : cx + cw]
            warmth = float((crest[:, :, 2].astype(float) - crest[:, :, 0].astype(float)).mean())
            if warmth > 22.0:
                return make(GameState.VICTORY_SUMMARY, [*stats_hits, "golden_crest"])
            return make(GameState.DEFEAT_SUMMARY, [*stats_hits, "silver_crest"])

        # 7. Deck View popup & Match Board (including scoring / round-clear animations)
        board_meta = probe_roi("state_board_meta")
        meta_hits = layout.match_state_anchor(GameState.MATCH_BOARD, "state_board_meta", board_meta)
        if meta_hits:
            deck_hdr = probe_roi("state_deck_header")
            deck_hits = layout.match_state_anchor(GameState.DECK_VIEW_POPUP, "state_deck_header", deck_hdr)
            if deck_hits:
                return make(GameState.DECK_VIEW_POPUP, deck_hits)

            board_btns = probe_roi("state_board_buttons")
            btn_hits = layout.match_state_anchor(GameState.MATCH_BOARD, "state_board_buttons", board_btns)
            has_btns = bool(btn_hits)

            hx, hy, hw, hh = layout.roi("state_hand_presence_band")
            white_thr = layout.hand_geometry.white_rgb_threshold
            hand_band = image[hy : hy + hh, hx : hx + hw]
            white_cols = (
                (hand_band[:, :, 0] > white_thr)
                & (hand_band[:, :, 1] > white_thr)
                & (hand_band[:, :, 2] > white_thr)
            ).mean(axis=0)
            has_hand_cards = int((white_cols > 0.35).sum()) >= 50
            animating = not (has_btns and has_hand_cards)

            anchors = [*meta_hits, *btn_hits]
            if animating:
                anchors.append("animating")
            return make(GameState.MATCH_BOARD, anchors, animating=animating)

        # 8. Tutorial Modal fallback (if Confirm button sat below state_bottom_bar)
        tut_hdr = probe_roi("state_tutorial_header")
        tut_hdr_hits = layout.match_state_anchor(GameState.TUTORIAL_MODAL, "state_tutorial_header", tut_hdr)
        if tut_hdr_hits:
            tut_btn = probe_roi("state_tutorial_confirm")
            tut_btn_hits = layout.match_state_anchor(
                GameState.TUTORIAL_MODAL, "state_tutorial_confirm", tut_btn
            )
            if tut_btn_hits:
                return make(GameState.TUTORIAL_MODAL, [*tut_hdr_hits, *tut_btn_hits])

        # 9. Top-left header fallback for Level Selection and Locked-Character Lobby (e.g. 45_char06_lobby.png)
        top_left = probe_roi("state_top_left")
        lvl_exclusive = self._has_exclusive_keyword(
            GameState.LEVEL_SELECT, GameState.LOBBY, "state_top_left", top_left
        )
        if lvl_exclusive:
            return make(GameState.LEVEL_SELECT, lvl_exclusive)

        lobby_top_only = layout.match_state_anchor(GameState.LOBBY, "state_top_left", top_left)
        if lobby_top_only:
            return make(GameState.LOBBY, [*lobby_top_only, "locked_or_no_challenge"], challenge_locked=True)

        # 10. Loading screen lore text
        loading_area = probe_roi("state_loading_area")
        load_hits = layout.match_state_anchor(GameState.LOADING, "state_loading_area", loading_area)
        if load_hits:
            return make(GameState.LOADING, load_hits)

        # 10b. Center confirmation modal (e.g. "提示：将结算奖励并重置进度，是否继续？" / unfinished run resume)
        confirm_texts = self._roi_texts(context, image, (360, 245, 560, 215), min_score=0.45)
        if confirm_texts:
            collected.extend(confirm_texts)
            confirm_compact = compact_ocr_text(" ".join(confirm_texts))
            has_confirm_btn = any(k in confirm_compact for k in ("确认", "confirm"))
            has_confirm_body = any(
                k in confirm_compact
                for k in ("重置进度", "是否继续", "未完成", "结算奖励", "reset", "continue")
            )
            if has_confirm_btn and has_confirm_body:
                return make(GameState.TUTORIAL_MODAL, ["confirm_modal", *confirm_texts[:3]])

        # 11. Custom test rules fallback
        if self._custom_rules:
            full = " ".join(self._roi_texts(context, image, (0, 0, int(image.shape[1]), int(image.shape[0]))))
            full_compact = compact_ocr_text(full)
            for rule in self._custom_rules:
                if all(compact_ocr_text(kw) in full_compact for kw in rule.required_keywords):
                    return make(rule.state, list(rule.required_keywords))

        return StateSnapshot(
            state=GameState.UNKNOWN,
            confidence=0.0,
            matched_anchors=[],
            ocr_texts=collected,
            animating=False,
            frame_fingerprint=fp_hex,
        )

    def analyze(
        self,
        context: Context,
        argv: CustomRecognition.AnalyzeArg,
    ) -> CustomRecognition.AnalyzeResult:
        params = self.parse_param(argv.custom_recognition_param)
        snapshot = self.classify(context, argv.image)

        target_state = params.get("target_state")
        expected_states = params.get("expected_states")
        allow_animating = bool(params.get("allow_animating", True))

        matched = snapshot.state != GameState.UNKNOWN
        if target_state is not None:
            if isinstance(target_state, list):
                matched = str(snapshot.state) in {str(s) for s in target_state}
            else:
                matched = str(snapshot.state) == str(target_state)
        elif expected_states:
            matched = str(snapshot.state) in {str(s) for s in expected_states}

        if matched and not allow_animating and snapshot.animating:
            matched = False

        if matched:
            box_tuple = self._layout.state_hit_box(snapshot.state)
            return CustomRecognition.AnalyzeResult(
                box=Rect(*box_tuple),
                detail=snapshot.to_detail(),
            )

        return CustomRecognition.AnalyzeResult(
            box=None,
            detail=snapshot.to_detail(),
        )
