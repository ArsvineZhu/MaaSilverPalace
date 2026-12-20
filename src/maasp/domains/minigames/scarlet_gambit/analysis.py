from __future__ import annotations

import time
from pathlib import Path
from typing import Any

import cv2
import numpy as np
from maa.custom_action import CustomAction
from maa.custom_recognition import CustomRecognition
from maa.define import CustomRecognitionResult, OCRResult
from maa.pipeline import JOCR, JRecognitionType

from maasp.platform.config import DEFAULT_RESOURCE_DIR, DEFAULT_USER_DIR, RuntimeConfig
from maasp.platform.controller import StaticImageController
from maasp.platform.runtime import ComponentRegistryTarget, MaaSPRuntime

from .actions import create_default_actions
from .models import BoardSnapshot, CardSnapshot, GameState, ShopItemSnapshot, ShopSnapshot
from .recognizers import (
    BoardReaderRecognition,
    ShopReaderRecognition,
    StateClassifierRecognition,
    create_default_recognizers,
)
from .recognizers.layout import load_character_specs, load_ui_layout, match_character_from_texts
from .session import RunSession, snapshot_card_to_solver, snapshot_shop_item_to_offer
from .solver import DiscardAction, PlayAction, choose_board_action, choose_shop_action


def register_scarlet_gambit_components(
    target: ComponentRegistryTarget | Any,
    *,
    session: RunSession | None = None,
    resource_dir: Path | None = None,
) -> tuple[dict[str, CustomRecognition], dict[str, CustomAction]]:
    """Register Scarlet Gambit custom recognizers and actions onto a Resource or AgentServer."""
    active_session = session or RunSession(resource_dir=resource_dir)
    eff_res = resource_dir or active_session.resource_dir
    ui = load_ui_layout(eff_res, preferred_locale=active_session.locale)

    recos = create_default_recognizers(
        layout=ui,
        resource_dir=eff_res,
        preferred_locale=active_session.locale,
        unknown_items_log_path=active_session.unknown_items_log_path,
        telemetry=active_session.telemetry,
    )
    for name, recognizer in recos.items():
        if not target.register_custom_recognition(name, recognizer):
            raise RuntimeError(f"Failed to register custom recognition {name!r}.")

    state_classifier = recos.get(StateClassifierRecognition.NAME)
    board_reader = recos.get(BoardReaderRecognition.NAME)
    shop_reader = recos.get(ShopReaderRecognition.NAME)

    acts = create_default_actions(
        active_session,
        board_reader=board_reader if isinstance(board_reader, BoardReaderRecognition) else None,
        shop_reader=shop_reader if isinstance(shop_reader, ShopReaderRecognition) else None,
        state_classifier=(
            state_classifier if isinstance(state_classifier, StateClassifierRecognition) else None
        ),
        layout=ui,
        resource_dir=eff_res,
    )
    for name, action in acts.items():
        if not target.register_custom_action(name, action):
            raise RuntimeError(f"Failed to register custom action {name!r}.")

    return recos, acts


def _board_snapshot_from_dict(bdict: dict[str, Any]) -> BoardSnapshot:
    return BoardSnapshot(
        hand=[CardSnapshot(**c) for c in bdict.get("hand", [])],
        hand_count=bdict.get("hand_count", 0),
        hand_capacity=bdict.get("hand_capacity", 8),
        deck_remaining=bdict.get("deck_remaining"),
        deck_total=bdict.get("deck_total"),
        current_score=bdict.get("current_score"),
        target_score=bdict.get("target_score"),
        round_num=bdict.get("round_num"),
        total_rounds=bdict.get("total_rounds"),
        is_scarlet_finale=bdict.get("is_scarlet_finale", False),
        plays_left=bdict.get("plays_left"),
        discards_left=bdict.get("discards_left"),
        insider_info=bdict.get("insider_info"),
        informants_count=bdict.get("informants_count"),
        informants_max=bdict.get("informants_max", 5),
        wax_seals_count=bdict.get("wax_seals_count"),
        wax_seals_max=bdict.get("wax_seals_max", 2),
        interactive=bdict.get("interactive", False),
    )


def _shop_snapshot_from_dict(sdict: dict[str, Any]) -> ShopSnapshot:
    return ShopSnapshot(
        items=[ShopItemSnapshot(**it) for it in sdict.get("items", [])],
        insider_info=sdict.get("insider_info"),
        reroll_cost=sdict.get("reroll_cost"),
        informants_count=sdict.get("informants_count"),
        informants_max=sdict.get("informants_max", 5),
        wax_seals_count=sdict.get("wax_seals_count"),
        wax_seals_max=sdict.get("wax_seals_max", 2),
    )


def _read_lobby_character_via_tasker(
    runtime: MaaSPRuntime,
    frame: np.ndarray,
    *,
    resource_dir: Path,
) -> dict[str, Any] | None:
    if runtime.tasker is None:
        return None
    layout = load_ui_layout(resource_dir)
    roi = layout.roi("lobby_deck_info")
    job = runtime.tasker.post_recognition(JRecognitionType.OCR, JOCR(roi=roi), frame).wait()
    detail = job.get()
    if not detail or not detail.nodes or detail.nodes[0].recognition is None:
        return None
    texts = [
        r.text.strip()
        for r in detail.nodes[0].recognition.all_results
        if isinstance(r, OCRResult) and r.score >= 0.35 and r.text.strip()
    ]
    return match_character_from_texts(texts, load_character_specs(resource_dir))


def analyze_image_offline(
    image_path: Path,
    *,
    resource_dir: Path = DEFAULT_RESOURCE_DIR,
    user_dir: Path = DEFAULT_USER_DIR,
    inference_provider: str = "cpu",
    locale: str | None = None,
) -> dict[str, Any]:
    """Run state classification, board/shop reading, and solver recommendation offline on one PNG."""
    frame = cv2.imread(str(image_path))
    if frame is None:
        raise FileNotFoundError(f"Could not read image: {image_path}")

    ctrl = StaticImageController(frame)
    rt_cfg = RuntimeConfig(
        resource_dir=resource_dir,
        user_dir=user_dir,
        inference_provider=inference_provider,
    )
    session = RunSession(resource_dir=resource_dir, locale=locale)
    report: dict[str, Any] = {
        "image": str(image_path),
        "shape": [int(frame.shape[1]), int(frame.shape[0])],
    }

    with MaaSPRuntime(
        ctrl,
        rt_cfg,
        telemetry=session.telemetry,
        registrar=lambda target: register_scarlet_gambit_components(
            target,
            session=session,
            resource_dir=resource_dir,
        ),
    ) as runtime:
        state_detail = runtime.run_task(
            "SG_State_Classifier",
            pipeline_override={"SG_State_Classifier": {"timeout": 500, "rate_limit": 50}},
        )
        state_payload: dict[str, Any] = {"state": str(GameState.UNKNOWN)}
        if state_detail and state_detail.nodes:
            reco = state_detail.nodes[0].recognition
            if (
                reco
                and reco.hit
                and isinstance(reco.best_result, CustomRecognitionResult)
                and isinstance(reco.best_result.detail, dict)
            ):
                state_payload = reco.best_result.detail
        report["state"] = state_payload

        state_str = state_payload.get("state", str(GameState.UNKNOWN))

        if state_str == str(GameState.LOBBY):
            ch = _read_lobby_character_via_tasker(runtime, frame, resource_dir=resource_dir)
            if ch is not None:
                report["lobby_character"] = {"id": ch["id"], "deck_number": ch.get("deck_number")}

        elif state_str == str(GameState.MATCH_BOARD):
            board_detail = runtime.run_task("SG_Read_Board")
            if board_detail and board_detail.nodes:
                reco = board_detail.nodes[0].recognition
                if (
                    reco
                    and reco.hit
                    and isinstance(reco.best_result, CustomRecognitionResult)
                    and isinstance(reco.best_result.detail, dict)
                ):
                    bdict = reco.best_result.detail
                    report["board"] = bdict
                    board = _board_snapshot_from_dict(bdict)
                    if board.interactive and board.hand:
                        ctx = session.sync_from_board(board)
                        cards = [snapshot_card_to_solver(c) for c in board.hand]
                        decision = choose_board_action(cards, ctx)
                        if isinstance(decision, PlayAction):
                            report["decision"] = {
                                "action": "play",
                                "card_indices": list(decision.card_indices),
                                "cards": [cards[i].short_label() for i in decision.card_indices],
                                "hand_type": decision.hand_type.display_name,
                                "expected_score": decision.expected_score,
                                "is_lethal": decision.is_lethal,
                                "reason": decision.reason,
                            }
                        else:
                            assert isinstance(decision, DiscardAction)
                            report["decision"] = {
                                "action": "discard",
                                "card_indices": list(decision.card_indices),
                                "cards": [cards[i].short_label() for i in decision.card_indices],
                                "reason": decision.reason,
                            }

        elif state_str == str(GameState.TABLE_SERVICE_SHOP):
            shop_detail = runtime.run_task("SG_Read_Shop")
            if shop_detail and shop_detail.nodes:
                reco = shop_detail.nodes[0].recognition
                if (
                    reco
                    and reco.hit
                    and isinstance(reco.best_result, CustomRecognitionResult)
                    and isinstance(reco.best_result.detail, dict)
                ):
                    sdict = reco.best_result.detail
                    report["shop"] = sdict
                    shop = _shop_snapshot_from_dict(sdict)
                    ctx = session.sync_from_shop(shop)
                    offers = [snapshot_shop_item_to_offer(i) for i in shop.items]
                    decision = choose_shop_action(offers, ctx, reroll_cost=shop.reroll_cost or 4)
                    report["decision"] = {
                        "action": decision.action.value,
                        "slot_index": decision.slot_index,
                        "offer_name": decision.offer_name,
                        "cost": decision.cost,
                        "reason": decision.reason,
                    }

    return report


def bench_captures_offline(
    captures_dir: Path,
    *,
    resource_dir: Path = DEFAULT_RESOURCE_DIR,
    user_dir: Path = DEFAULT_USER_DIR,
    inference_provider: str = "cpu",
) -> dict[str, Any]:
    """Run offline state/board/shop/solver telemetry benchmark across all PNG captures in a directory."""
    capture_files = sorted(captures_dir.glob("*.png"))
    if not capture_files:
        raise FileNotFoundError(f"No PNG captures found in {captures_dir}")

    frame_box: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    ctrl = StaticImageController(lambda: frame_box["img"])
    session = RunSession(resource_dir=resource_dir)
    rt_cfg = RuntimeConfig(
        resource_dir=resource_dir,
        user_dir=user_dir,
        inference_provider=inference_provider,
    )

    state_by_file: dict[str, str] = {}
    unknown_files: list[str] = []
    lobby_characters: dict[str, str | None] = {}
    boards_benchmarked = 0
    shops_benchmarked = 0

    with MaaSPRuntime(
        ctrl,
        rt_cfg,
        telemetry=session.telemetry,
        registrar=lambda target: register_scarlet_gambit_components(
            target,
            session=session,
            resource_dir=resource_dir,
        ),
    ) as runtime:
        ov = {"SG_State_Classifier": {"timeout": 300, "rate_limit": 50}}
        for path in capture_files:
            img = cv2.imread(str(path))
            if img is None:
                continue
            frame_box["img"] = img

            st_detail = runtime.run_task("SG_State_Classifier", pipeline_override=ov)
            state_str = str(GameState.UNKNOWN)
            animating = False
            if st_detail and st_detail.nodes:
                reco = st_detail.nodes[0].recognition
                if (
                    reco
                    and reco.hit
                    and isinstance(reco.best_result, CustomRecognitionResult)
                    and isinstance(reco.best_result.detail, dict)
                ):
                    state_str = str(reco.best_result.detail.get("state", str(GameState.UNKNOWN)))
                    animating = bool(reco.best_result.detail.get("animating", False))

            state_by_file[path.name] = state_str
            if state_str == str(GameState.UNKNOWN):
                unknown_files.append(path.name)

            if state_str == str(GameState.LOBBY):
                ch = _read_lobby_character_via_tasker(runtime, img, resource_dir=resource_dir)
                lobby_characters[path.name] = str(ch["id"]) if ch is not None else None

            elif state_str == str(GameState.MATCH_BOARD) and not animating:
                b_detail = runtime.run_task("SG_Read_Board")
                if b_detail and b_detail.nodes:
                    reco = b_detail.nodes[0].recognition
                    if (
                        reco
                        and reco.hit
                        and isinstance(reco.best_result, CustomRecognitionResult)
                        and isinstance(reco.best_result.detail, dict)
                    ):
                        board = _board_snapshot_from_dict(reco.best_result.detail)
                        if board.interactive and board.hand:
                            boards_benchmarked += 1
                            bench_session = RunSession(resource_dir=resource_dir)
                            ctx = bench_session.sync_from_board(board)
                            cards = [snapshot_card_to_solver(c) for c in board.hand]
                            t_s = time.perf_counter()
                            choose_board_action(cards, ctx)
                            session.telemetry.record_solver((time.perf_counter() - t_s) * 1000.0)

            elif state_str == str(GameState.TABLE_SERVICE_SHOP):
                s_detail = runtime.run_task("SG_Read_Shop")
                if s_detail and s_detail.nodes:
                    reco = s_detail.nodes[0].recognition
                    if (
                        reco
                        and reco.hit
                        and isinstance(reco.best_result, CustomRecognitionResult)
                        and isinstance(reco.best_result.detail, dict)
                    ):
                        shop = _shop_snapshot_from_dict(reco.best_result.detail)
                        shops_benchmarked += 1
                        bench_session = RunSession(resource_dir=resource_dir)
                        ctx = bench_session.sync_from_shop(shop)
                        offers = [snapshot_shop_item_to_offer(i) for i in shop.items]
                        t_s = time.perf_counter()
                        choose_shop_action(offers, ctx, reroll_cost=shop.reroll_cost or 4)
                        session.telemetry.record_solver((time.perf_counter() - t_s) * 1000.0)

    session.telemetry.mark_finished()
    return {
        "captures_dir": str(captures_dir),
        "total_captures": len(capture_files),
        "unknown_files": unknown_files,
        "boards_benchmarked": boards_benchmarked,
        "shops_benchmarked": shops_benchmarked,
        "lobby_characters": lobby_characters,
        "states": state_by_file,
        "telemetry": session.telemetry.to_dict(),
    }
