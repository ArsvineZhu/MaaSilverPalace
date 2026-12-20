from __future__ import annotations

from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest
from maa.define import CustomRecognitionResult, OCRResult
from maa.pipeline import JOCR, JRecognitionType

from maasp.composition import create_runtime
from maasp.domains.minigames.scarlet_gambit import solver as solver_mod
from maasp.domains.minigames.scarlet_gambit.analysis import analyze_image_offline
from maasp.domains.minigames.scarlet_gambit.models import GameState
from maasp.domains.minigames.scarlet_gambit.recognizers.layout import (
    load_character_specs,
    load_ui_layout,
    match_character_from_texts,
)
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.domains.minigames.scarlet_gambit.solver import WaxSeal, WaxSealAction
from maasp.platform.config import DEFAULT_RESOURCE_DIR, PROJECT_ROOT, RuntimeConfig
from maasp.platform.controller import StaticImageController

pytestmark = [pytest.mark.ocr, pytest.mark.slow]

CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures"

EXPECTED_STATES: dict[str, GameState] = {
    "01_lobby.png": GameState.LOBBY,
    "02_rules_01.png": GameState.RULES_MODAL,
    "02_rules_02.png": GameState.RULES_MODAL,
    "02_rules_03.png": GameState.RULES_MODAL,
    "03_difficulty_select.png": GameState.LEVEL_SELECT,
    "04_loading.png": GameState.LOADING,
    "05_round_start.png": GameState.ROUND_START,
    "06_match_board.png": GameState.MATCH_BOARD,
    "07_hand_types_01.png": GameState.HAND_TYPES_OVERLAY,
    "07_hand_types_detail.png": GameState.HAND_TYPES_OVERLAY,
    "08_deck_view.png": GameState.DECK_VIEW_POPUP,
    "09_cards_selected.png": GameState.MATCH_BOARD,
    "10_scoring_anim.png": GameState.MATCH_BOARD,
    "11_round_clear_anim.png": GameState.MATCH_BOARD,
    "12_round_success.png": GameState.ROUND_SUCCESS,
    "13_shop.png": GameState.TABLE_SERVICE_SHOP,
    "13_shop_after_buy.png": GameState.TABLE_SERVICE_SHOP,
    "13_shop_after_reroll.png": GameState.TABLE_SERVICE_SHOP,
    "13_shop_after_seal.png": GameState.TABLE_SERVICE_SHOP,
    "14_informant_tooltip.png": GameState.TABLE_SERVICE_SHOP,
    "15_round2_start.png": GameState.ROUND_START,
    "16_round2_board.png": GameState.MATCH_BOARD,
    "17_wax_seal_use.png": GameState.MATCH_BOARD,
    "18_wax_seal_target.png": GameState.WAX_SEAL_TARGET,
    "19_insignia_applied.png": GameState.MATCH_BOARD,
    "20_suit_sort.png": GameState.MATCH_BOARD,
    "21_after_discard.png": GameState.MATCH_BOARD,
    "22_round3_start.png": GameState.ROUND_START,
    "23_round6_boss_start.png": GameState.ROUND_START,
    "24_round6_board_5informants.png": GameState.MATCH_BOARD,
    "25_pause_exit_modal.png": GameState.PAUSED_MODAL,
    "26_run_settlement.png": GameState.VICTORY_SUMMARY,
    "27_reward_claim.png": GameState.REWARD_CLAIM,
    "28_diff4_round1_start.png": GameState.ROUND_START,
    "29_diff4_round1_board.png": GameState.MATCH_BOARD,
    "30_defeat_settlement.png": GameState.DEFEAT_SUMMARY,
    "31_defeat_actions.png": GameState.DEFEAT_ACTIONS,
    "32_diff5_level_select.png": GameState.LEVEL_SELECT,
    "33_tutorial_curio_exchange.png": GameState.TUTORIAL_MODAL,
    "34_scarlet_finale_prompt.png": GameState.SCARLET_FINALE_PROMPT,
    "35_scarlet_finale_shop.png": GameState.TABLE_SERVICE_SHOP,
    "36_scarlet_finale_round1_start.png": GameState.ROUND_START,
    "37_scarlet_finale_round1_board.png": GameState.MATCH_BOARD,
    "38_scarlet_finale_victory.png": GameState.VICTORY_SUMMARY,
    "39_scarlet_finale_rewards.png": GameState.REWARD_CLAIM,
    "40_lobby_after_diff5_unlocked.png": GameState.LOBBY,
    "41_char02_lobby.png": GameState.LOBBY,
    "42_char03_lobby.png": GameState.LOBBY,
    "43_char04_lobby.png": GameState.LOBBY,
    "44_char05_lobby.png": GameState.LOBBY,
    "45_char06_lobby.png": GameState.LOBBY,
    "46_char02_alf_level_select.png": GameState.LEVEL_SELECT,
    "47_char02_alf_r1_start.png": GameState.ROUND_START,
    "48_char02_alf_r1_board.png": GameState.MATCH_BOARD,
    "49_char02_alf_deck_view.png": GameState.DECK_VIEW_POPUP,
    "50_char03_lorin_r1_board.png": GameState.MATCH_BOARD,
    "51_char03_lorin_deck_view.png": GameState.DECK_VIEW_POPUP,
    "52_char05_argos_r1_board_10cards.png": GameState.MATCH_BOARD,
}

EXPECTED_LOBBY_CHARACTERS: dict[str, tuple[str, bool]] = {
    "01_lobby.png": ("01_red_rose", False),
    "40_lobby_after_diff5_unlocked.png": ("01_red_rose", False),
    "41_char02_lobby.png": ("02_alf", False),
    "42_char03_lobby.png": ("03_lorin", False),
    "43_char04_lobby.png": ("04_bentham", False),
    "44_char05_lobby.png": ("05_argos", False),
    "45_char06_lobby.png": ("06_gratia", True),
}

EXPECTED_BOARDS: dict[str, dict[str, Any]] = {
    "06_match_board.png": {
        "cards": [
            ("A", "rose", False, "none"),
            ("Q", "rose", False, "none"),
            ("7", "snowflake", False, "none"),
            ("7", "feather", False, "none"),
            ("6", "snowflake", False, "none"),
            ("5", "moon", False, "none"),
            ("5", "snowflake", False, "none"),
            ("4", "snowflake", False, "none"),
        ],
        "round_num": 1,
        "total_rounds": 6,
        "current_score": 0,
        "target_score": 120,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 15,
        "informants_count": 0,
        "wax_seals_count": 0,
    },
    "09_cards_selected.png": {
        "cards": [
            ("A", "rose", False, "none"),
            ("Q", "rose", False, "none"),
            ("7", "snowflake", True, "none"),
            ("7", "feather", True, "none"),
            ("6", "snowflake", False, "none"),
            ("5", "moon", True, "none"),
            ("5", "snowflake", True, "none"),
            ("4", "snowflake", False, "none"),
        ],
        "round_num": 1,
        "total_rounds": 6,
        "current_score": 0,
        "target_score": 120,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 15,
        "informants_count": 0,
        "wax_seals_count": 0,
        "preview_chips": 40,
        "preview_integrity": 2,
    },
    "16_round2_board.png": {
        "cards": [
            ("A", "feather", False, "none"),
            ("Q", "snowflake", False, "none"),
            ("8", "snowflake", False, "none"),
            ("7", "rose", False, "none"),
            ("7", "feather", False, "none"),
            ("5", "feather", False, "none"),
            ("3", "moon", False, "none"),
            ("2", "moon", False, "none"),
        ],
        "round_num": 2,
        "total_rounds": 6,
        "current_score": 0,
        "target_score": 225,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 1,
        "informants_count": 2,
        "wax_seals_count": 1,
    },
    "19_insignia_applied.png": {
        "cards": [
            ("A", "feather", False, "bellow"),
            ("Q", "snowflake", False, "bellow"),
            ("8", "snowflake", False, "none"),
            ("7", "rose", False, "none"),
            ("7", "feather", False, "none"),
            ("5", "feather", False, "none"),
            ("3", "moon", False, "none"),
            ("2", "moon", False, "none"),
        ],
        "round_num": 2,
        "total_rounds": 6,
        "current_score": 0,
        "target_score": 225,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 1,
        "informants_count": 2,
        "wax_seals_count": 0,
    },
    "20_suit_sort.png": {
        "cards": [
            ("3", "moon", False, "none"),
            ("2", "moon", False, "none"),
            ("7", "rose", False, "none"),
            ("Q", "snowflake", False, "bellow"),
            ("8", "snowflake", False, "none"),
            ("A", "feather", False, "bellow"),
            ("7", "feather", False, "none"),
            ("5", "feather", False, "none"),
        ],
        "round_num": 2,
        "total_rounds": 6,
        "current_score": 0,
        "target_score": 225,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 1,
        "informants_count": 2,
        "wax_seals_count": 0,
    },
    "21_after_discard.png": {
        "cards": [
            ("A", "feather", False, "bellow"),
            ("Q", "snowflake", False, "bellow"),
            ("8", "snowflake", False, "none"),
            ("7", "rose", False, "none"),
            ("7", "feather", False, "none"),
            ("5", "feather", False, "none"),
            ("4", "rose", False, "none"),
            ("3", "moon", False, "none"),
        ],
        "round_num": 2,
        "total_rounds": 6,
        "current_score": 0,
        "target_score": 225,
        "plays_left": 4,
        "discards_left": 3,
        "insider_info": 1,
        "informants_count": 2,
        "wax_seals_count": 0,
        "deck_remaining": 43,
    },
    "24_round6_board_5informants.png": {
        "cards": [
            ("A", "feather", False, "bellow"),
            ("K", "moon", False, "none"),
            ("K", "snowflake", False, "none"),
            ("J", "rose", False, "none"),
            ("J", "feather", False, "none"),
            ("6", "snowflake", False, "none"),
            ("4", "moon", False, "none"),
            ("3", "rose", False, "none"),
        ],
        "round_num": 6,
        "total_rounds": 6,
        "current_score": 0,
        "target_score": 2000,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 20,
        "informants_count": 5,
        "wax_seals_count": 0,
    },
    "29_diff4_round1_board.png": {
        "cards": [
            ("K", "moon", False, "none"),
            ("K", "snowflake", False, "none"),
            ("J", "feather", False, "none"),
            ("9", "feather", False, "none"),
            ("7", "moon", False, "none"),
            ("7", "rose", False, "none"),
            ("5", "snowflake", False, "none"),
            ("5", "feather", False, "none"),
        ],
        "round_num": 1,
        "total_rounds": 12,
        "current_score": 0,
        "target_score": 150,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 15,
        "informants_count": 0,
        "wax_seals_count": 0,
    },
    "37_scarlet_finale_round1_board.png": {
        "cards": [
            ("Q", "snowflake", False, "none"),
            ("J", "rose", False, "none"),
            ("J", "snowflake", False, "none"),
            ("J", "feather", False, "none"),
            ("4", "rose", False, "none"),
            ("4", "feather", False, "none"),
            ("3", "snowflake", False, "none"),
            ("2", "feather", False, "none"),
        ],
        "round_num": 13,
        "total_rounds": 20,
        "current_score": 0,
        "target_score": 20000,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 71,
        "informants_count": 5,
        "wax_seals_count": 2,
        "is_scarlet_finale": True,
    },
    "48_char02_alf_r1_board.png": {
        "cards": [
            ("K", "rose", False, "none"),
            ("Q", "rose", False, "none"),
            ("J", "feather", False, "none"),
            ("9", "snowflake", False, "none"),
            ("9", "feather", False, "none"),
            ("7", "feather", False, "none"),
            ("5", "moon", False, "none"),
            ("3", "moon", False, "none"),
        ],
        "round_num": 1,
        "total_rounds": 12,
        "current_score": 0,
        "target_score": 150,
        "plays_left": 3,
        "discards_left": 4,
        "insider_info": 5,
        "informants_count": 0,
        "informants_max": 6,
        "wax_seals_count": 0,
    },
    "50_char03_lorin_r1_board.png": {
        "cards": [
            ("10", "rose", False, "none"),
            ("9", "moon", False, "none"),
            ("8", "feather", False, "none"),
            ("6", "snowflake", False, "none"),
            ("5", "rose", False, "none"),
            ("5", "feather", False, "none"),
            ("2", "moon", False, "none"),
            ("2", "feather", False, "none"),
        ],
        "round_num": 1,
        "total_rounds": 12,
        "current_score": 0,
        "target_score": 150,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 5,
        "informants_count": 0,
        "wax_seals_count": 0,
        "deck_remaining": 32,
        "deck_total": 40,
    },
    "52_char05_argos_r1_board_10cards.png": {
        "cards": [
            ("A", "moon", False, "none"),
            ("K", "snowflake", False, "none"),
            ("10", "moon", False, "none"),
            ("6", "moon", False, "none"),
            ("5", "moon", False, "none"),
            ("5", "rose", False, "none"),
            ("4", "feather", False, "none"),
            ("2", "moon", False, "none"),
            ("2", "rose", False, "none"),
            ("2", "snowflake", False, "none"),
        ],
        "round_num": 1,
        "total_rounds": 12,
        "current_score": 0,
        "target_score": 150,
        "plays_left": 4,
        "discards_left": 4,
        "insider_info": 5,
        "informants_count": 0,
        "informants_max": 4,
        "wax_seals_count": 0,
        "hand_capacity": 10,
        "deck_remaining": 42,
    },
}


@pytest.fixture(scope="module")
def offline_harness(tmp_path_factory: pytest.TempPathFactory):
    """Shared MaaFramework runtime for fast offline verification across all 58 captures."""
    tmp_dir = tmp_path_factory.mktemp("maa_offline")
    frame_box: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    controller = StaticImageController(lambda: frame_box["img"])
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_dir,
        inference_provider="cpu",
    )
    with create_runtime(controller, cfg) as runtime:
        yield runtime, frame_box


def test_state_classifier_100_percent_on_all_58_captures(offline_harness) -> None:
    runtime, frame_box = offline_harness
    assert len(EXPECTED_STATES) == 58

    mismatches: list[str] = []
    ov = {"SG_State_Classifier": {"timeout": 300, "rate_limit": 50}}
    for fname, expected in sorted(EXPECTED_STATES.items()):
        path = CAPTURES_DIR / fname
        assert path.is_file(), f"Missing expected capture: {path}"
        img = cv2.imread(str(path))
        assert img is not None
        frame_box["img"] = img

        detail = runtime.run_task("SG_State_Classifier", pipeline_override=ov)
        assert detail is not None
        assert detail.nodes
        reco = detail.nodes[0].recognition
        assert reco is not None and reco.hit, f"Classifier failed to hit on {fname}"
        assert isinstance(reco.best_result, CustomRecognitionResult)
        payload = reco.best_result.detail
        assert isinstance(payload, dict)
        got = payload.get("state")
        if got != str(expected):
            mismatches.append(
                f"{fname}: expected={expected.value}, got={got} (anchors={payload.get('matched_anchors')})"
            )

        if fname in ("10_scoring_anim.png", "11_round_clear_anim.png"):
            assert payload.get("animating") is True, f"Expected animating=True on {fname}"
        if fname == "39_scarlet_finale_rewards.png":
            assert payload.get("has_claim_rewards") is False
        if fname == "27_reward_claim.png":
            assert payload.get("has_claim_rewards") is True
        if fname == "45_char06_lobby.png":
            assert payload.get("challenge_locked") is True

    assert not mismatches, "State classification mismatches:\n" + "\n".join(mismatches)


def test_lobby_character_recognition_across_all_6_characters(offline_harness) -> None:
    runtime, frame_box = offline_harness
    assert runtime.tasker is not None
    layout = load_ui_layout(DEFAULT_RESOURCE_DIR)
    chars = load_character_specs(DEFAULT_RESOURCE_DIR)
    roi = layout.roi("lobby_deck_info")

    for fname, (expected_char_id, expected_locked) in EXPECTED_LOBBY_CHARACTERS.items():
        img = cv2.imread(str(CAPTURES_DIR / fname))
        assert img is not None
        frame_box["img"] = img

        det = runtime.run_task("SG_State_Classifier")
        assert det is not None and det.nodes
        reco = det.nodes[0].recognition
        assert reco is not None and reco.hit
        assert isinstance(reco.best_result, CustomRecognitionResult)
        assert reco.best_result.detail["state"] == "lobby"
        assert reco.best_result.detail["challenge_locked"] is expected_locked

        job = runtime.tasker.post_recognition(JRecognitionType.OCR, JOCR(roi=roi), img).wait()
        ocr_det = job.get()
        assert ocr_det is not None and ocr_det.nodes and ocr_det.nodes[0].recognition is not None
        texts = [
            r.text.strip()
            for r in ocr_det.nodes[0].recognition.all_results
            if isinstance(r, OCRResult) and r.score >= 0.35 and r.text.strip()
        ]
        matched = match_character_from_texts(texts, chars)
        assert matched is not None, f"Failed to identify character on {fname}: texts={texts}"
        assert matched["id"] == expected_char_id, f"{fname}: got {matched['id']} != {expected_char_id}"


def test_board_reader_cards_and_hud_on_all_12_board_captures(offline_harness) -> None:
    runtime, frame_box = offline_harness
    assert len(EXPECTED_BOARDS) == 12

    for fname, expected in EXPECTED_BOARDS.items():
        img = cv2.imread(str(CAPTURES_DIR / fname))
        assert img is not None
        frame_box["img"] = img

        detail = runtime.run_task("SG_Read_Board")
        assert detail is not None and detail.status.succeeded
        reco = detail.nodes[0].recognition
        assert reco is not None and reco.hit
        assert isinstance(reco.best_result, CustomRecognitionResult)
        board = reco.best_result.detail
        assert isinstance(board, dict)

        got_cards = [(c["rank"], c["suit"], c["selected"], c["insignia"]) for c in board["hand"]]
        assert got_cards == expected["cards"], f"Card mismatch on {fname}: {got_cards}"

        for key in (
            "round_num",
            "total_rounds",
            "current_score",
            "target_score",
            "plays_left",
            "discards_left",
            "insider_info",
            "informants_count",
            "wax_seals_count",
        ):
            assert board[key] == expected[key], f"{fname} HUD {key}: got {board[key]} != {expected[key]}"

        for opt_key in (
            "preview_chips",
            "preview_integrity",
            "deck_remaining",
            "deck_total",
            "informants_max",
            "hand_capacity",
            "is_scarlet_finale",
        ):
            if opt_key in expected:
                assert board[opt_key] == expected[opt_key], f"{fname} {opt_key}: {board[opt_key]}"


def test_shop_reader_on_all_5_shop_captures(offline_harness) -> None:
    runtime, frame_box = offline_harness

    def read(fname: str) -> dict[str, Any]:
        img = cv2.imread(str(CAPTURES_DIR / fname))
        assert img is not None
        frame_box["img"] = img
        detail = runtime.run_task("SG_Read_Shop")
        assert detail is not None and detail.status.succeeded
        reco = detail.nodes[0].recognition
        assert reco is not None and reco.hit
        assert isinstance(reco.best_result, CustomRecognitionResult)
        assert isinstance(reco.best_result.detail, dict)
        return reco.best_result.detail

    s1 = read("13_shop.png")
    assert s1["insider_info"] == 25
    assert s1["reroll_cost"] == 4
    assert s1["informants_count"] == 0
    assert s1["wax_seals_count"] == 0
    assert [it["name"] for it in s1["items"]] == [
        "The Deal",
        "Trio Crown",
        "Five Moons Lager",
        "Transformation",
    ]
    assert [it["price"] for it in s1["items"]] == [9, 4, 3, 3]
    assert s1["items"][0]["edition"] == "fear"
    assert s1["items"][0]["rarity"] == "Rare"
    assert s1["items"][1]["rarity"] == "Common"
    assert all(not it["sold"] for it in s1["items"])

    s2 = read("13_shop_after_buy.png")
    assert s2["insider_info"] == 18
    assert s2["reroll_cost"] == 4
    assert s2["informants_count"] == 1
    assert [it["sold"] for it in s2["items"]] == [False, True, True, False]
    assert s2["items"][0]["name"] == "The Deal"
    assert s2["items"][3]["name"] == "Transformation"

    s3 = read("13_shop_after_reroll.png")
    assert s3["insider_info"] == 14
    assert s3["reroll_cost"] == 5
    assert [it["name"] for it in s3["items"]] == [
        "Frost Crown",
        "Grand Debut",
        "Solo Lager",
        "Empowerment",
    ]
    assert [it["price"] for it in s3["items"]] == [5, 10, 3, 3]
    assert s3["items"][1]["edition"] == "delight"

    s4 = read("13_shop_after_seal.png")
    assert s4["reroll_cost"] == 5
    assert s4["informants_count"] == 2
    assert s4["wax_seals_count"] == 1
    assert [it["sold"] for it in s4["items"]] == [False, True, False, True]
    assert s4["items"][0]["name"] == "Frost Crown"
    assert s4["items"][0]["price"] == 5
    assert s4["items"][2]["name"] == "Solo Lager"
    assert s4["items"][2]["price"] == 3

    s5 = read("35_scarlet_finale_shop.png")
    assert s5["insider_info"] == 71
    assert s5["reroll_cost"] == 4
    assert s5["informants_count"] == 5
    assert s5["wax_seals_count"] == 2
    assert [it["name"] for it in s5["items"]] == [
        "Family Crown",
        "Pair Crown",
        "Solo Lager",
        "Disappearance",
    ]
    assert [it["kind"] for it in s5["items"]] == ["informant", "informant", "drink", "wax_seal"]
    assert [it["price"] for it in s5["items"]] == [4, 3, 3, 3]


def test_curio_exchange_tutorial_dismisses_cleanly(tmp_path: Path) -> None:
    img33 = cv2.imread(str(CAPTURES_DIR / "33_tutorial_curio_exchange.png"))
    assert img33 is not None

    ctrl = StaticImageController(img33)
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "tut_user",
        inference_provider="cpu",
    )
    with create_runtime(ctrl, cfg) as rt:
        det = rt.run_task(
            "SG_State_OverlayDismiss",
            pipeline_override={
                "SG_State_OverlayDismiss": {
                    "pre_delay": 0,
                    "post_delay": 0,
                    "next": ["SG_Stop"],
                }
            },
        )
    assert det is not None and det.status.succeeded
    clicks = [(e[1]["x"], e[1]["y"]) for e in ctrl.events if e[0] == "touch_down"]
    assert clicks == [(640, 673)]


def test_scarlet_finale_3_mode_policy_and_post_claim_exit(tmp_path: Path) -> None:
    img34 = cv2.imread(str(CAPTURES_DIR / "34_scarlet_finale_prompt.png"))
    img39 = cv2.imread(str(CAPTURES_DIR / "39_scarlet_finale_rewards.png"))
    assert img34 is not None and img39 is not None

    cases = [
        ("tally", False, (466, 647)),
        ("tally", True, (466, 647)),
        ("finale", False, (814, 647)),
        ("auto", False, (466, 647)),
        ("auto", True, (814, 647)),
    ]
    for idx, (mode, claim, expected_pt) in enumerate(cases):
        ctrl = StaticImageController(img34)
        cfg = RuntimeConfig(
            resource_dir=DEFAULT_RESOURCE_DIR,
            user_dir=tmp_path / f"finale_{idx}",
            inference_provider="cpu",
        )
        session = RunSession(finale_mode=mode, claim_rewards=claim)
        with create_runtime(ctrl, cfg, session=session) as rt:
            det = rt.run_task(
                "SG_State_ScarletFinalePrompt",
                pipeline_override={
                    "SG_State_ScarletFinalePrompt": {
                        "pre_delay": 0,
                        "post_delay": 0,
                        "next": ["SG_Stop"],
                    }
                },
            )
        assert det is not None and det.status.succeeded
        clicks = [(e[1]["x"], e[1]["y"]) for e in ctrl.events if e[0] == "touch_down"]
        assert clicks == [expected_pt], f"mode={mode} claim={claim}: got {clicks}"

    # Post-claim reward screen (39_scarlet_finale_rewards.png) has Exit + Try Again only ->
    # MUST click Exit (471, 659) even if claim_rewards=True (never click Try Again!).
    ctrl39 = StaticImageController(img39)
    cfg39 = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "post_claim_exit",
        inference_provider="cpu",
    )
    session39 = RunSession(claim_rewards=True, target_runs=1)
    with create_runtime(ctrl39, cfg39, session=session39) as rt:
        det39 = rt.run_task(
            "SG_State_RewardClaim",
            pipeline_override={
                "SG_State_RewardClaim": {
                    "pre_delay": 0,
                    "post_delay": 0,
                    "next": ["SG_Stop"],
                }
            },
        )
    assert det39 is not None and det39.status.succeeded
    assert session39.completed_runs == 1
    clicks39 = [(e[1]["x"], e[1]["y"]) for e in ctrl39.events if e[0] == "touch_down"]
    assert clicks39 == [(471, 659)]


def test_lobby_character_cycling_selects_argos_and_sets_session_character(tmp_path: Path) -> None:
    frames = [
        cv2.imread(str(CAPTURES_DIR / "40_lobby_after_diff5_unlocked.png")),
        cv2.imread(str(CAPTURES_DIR / "45_char06_lobby.png")),
        cv2.imread(str(CAPTURES_DIR / "44_char05_lobby.png")),
    ]
    assert all(f is not None for f in frames)
    idx_box = {"i": 0}

    class CyclingLobbyController(StaticImageController):
        def screencap(self) -> np.ndarray:
            frame = frames[idx_box["i"]]
            assert frame is not None
            return np.ascontiguousarray(frame, dtype=np.uint8)

        def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
            super().touch_down(contact, x, y, pressure)
            # Clicking prev (< Q at x=47) or next (> E at x=1232) advances scripted lobby character
            if (x < 100 or x > 1180) and 300 <= y <= 410 and idx_box["i"] < len(frames) - 1:
                idx_box["i"] += 1
            return True

    ctrl = CyclingLobbyController(frames[0])  # type: ignore[arg-type]
    session = RunSession(character="05_argos", target_runs=1)
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "char_cycle_user",
        inference_provider="cpu",
    )
    with create_runtime(ctrl, cfg, session=session) as rt:
        det = rt.run_task(
            "SG_State_Lobby",
            pipeline_override={
                "SG_State_Lobby": {
                    "pre_delay": 0,
                    "post_delay": 0,
                    "action": {
                        "type": "Custom",
                        "param": {
                            "custom_action": "SGNavigationAction",
                            "custom_action_param": {
                                "command": "lobby",
                                "character_cycle_delay_s": 0.0,
                            },
                        },
                    },
                    "next": ["SG_Stop"],
                }
            },
        )
    assert det is not None and det.status.succeeded
    assert session.character_id == "05_argos"
    clicks = [(e[1]["x"], e[1]["y"]) for e in ctrl.events if e[0] == "touch_down"]
    # Shortest path from 01 -> 05 around 6-char ring is 2 backward steps (< Q at 47, 355), then Challenge!
    assert (47, 355) in clicks
    assert clicks[-1] == (1110, 635)


def test_wax_seal_execution_flow_in_card_action(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    """Verify SGCardAction executes Wax Seal: slot -> Use -> WAX_SEAL_TARGET -> targets -> Confirm -> settle."""
    img16 = cv2.imread(str(CAPTURES_DIR / "16_round2_board.png"))
    img18 = cv2.imread(str(CAPTURES_DIR / "18_wax_seal_target.png"))
    img19 = cv2.imread(str(CAPTURES_DIR / "19_insignia_applied.png"))
    assert img16 is not None and img18 is not None and img19 is not None

    monkeypatch.setattr(
        solver_mod,
        "choose_wax_seal_action",
        lambda cards, seals, ctx: (
            WaxSealAction(
                seal_index=0,
                seal_name="Empowerment",
                seal_id="empowerment",
                target_card_indices=(0, 1),
                expected_score_gain=120.0,
                reason="Apply Bellow Insignia to A and Q",
            )
            if seals
            else None
        ),
    )

    stage = {"s": "board"}

    class WaxSealController(StaticImageController):
        def screencap(self) -> np.ndarray:
            cur = {"board": img16, "target": img18, "done": img19}[stage["s"]]
            return np.ascontiguousarray(cur, dtype=np.uint8)

        def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
            super().touch_down(contact, x, y, pressure)
            if stage["s"] == "board" and abs(x - 1071) <= 20 and abs(y - 267) <= 20:
                stage["s"] = "target"
            elif stage["s"] == "target" and abs(x - 806) <= 25 and abs(y - 661) <= 20:
                stage["s"] = "done"
            return True

    ctrl = WaxSealController(img16)
    session = RunSession()
    session.run_ctx.wax_seals = [WaxSeal(name="Empowerment", slot_index=0)]
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "wax_seal_exec",
        inference_provider="cpu",
    )

    with create_runtime(ctrl, cfg, session=session) as rt:
        det = rt.run_task(
            "SG_State_MatchBoard",
            pipeline_override={
                "SG_State_MatchBoard": {
                    "pre_delay": 0,
                    "post_delay": 0,
                    "action": {
                        "type": "Custom",
                        "param": {
                            "custom_action": "SGCardAction",
                            "custom_action_param": {
                                "mode": "auto",
                                "modal_settle_delay_s": 0.0,
                                "click_delay_s": 0.0,
                                "wax_seal_target_timeout_s": 2.0,
                                "wax_seal_settle_timeout_s": 2.0,
                            },
                        },
                    },
                    "next": ["SG_Stop"],
                }
            },
        )
    assert det is not None and det.status.succeeded
    assert session.run_ctx.wax_seals == []
    assert session.run_ctx.wax_seals_used == 1
    clicks = [(e[1]["x"], e[1]["y"]) for e in ctrl.events if e[0] == "touch_down"]
    assert (1071, 178) in clicks  # Wax Seal slot
    assert (1071, 267) in clicks  # Popup Use button
    assert (806, 661) in clicks  # Confirm button on WAX_SEAL_TARGET
    assert len(clicks) == 5  # slot, Use, card 0, card 1, Confirm


def test_full_state_machine_pipeline_replay_end_to_end(tmp_path: Path) -> None:
    """Drive the full SG_Entry MaaFramework pipeline through a scripted multi-state run."""
    script = [
        "01_lobby.png",
        "03_difficulty_select.png",
        "04_loading.png",
        "33_tutorial_curio_exchange.png",
        "05_round_start.png",
        "06_match_board.png",
        "12_round_success.png",
        "13_shop.png",
        "13_shop_after_buy.png",
        "26_run_settlement.png",
        "27_reward_claim.png",
        "01_lobby.png",
    ]
    loaded = [cv2.imread(str(CAPTURES_DIR / name)) for name in script]
    assert all(img is not None for img in loaded)

    state_idx = {"i": 0}

    class ScriptedController(StaticImageController):
        def _advance_on_action(self) -> None:
            if state_idx["i"] < len(loaded) - 1:
                state_idx["i"] += 1

        def screencap(self) -> np.ndarray:
            frame = loaded[state_idx["i"]]
            assert frame is not None
            if script[state_idx["i"]] == "04_loading.png":
                state_idx["i"] += 1
            return np.ascontiguousarray(frame, dtype=np.uint8)

        def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
            super().touch_down(contact, x, y, pressure)
            cur = script[state_idx["i"]]
            if cur == "03_difficulty_select.png":
                if x > 900:
                    self._advance_on_action()
            elif cur == "06_match_board.png":
                if x > 700 and 430 <= y <= 490:
                    self._advance_on_action()
            else:
                self._advance_on_action()
            return True

    ctrl = ScriptedController(loaded[0])  # type: ignore[arg-type]
    session = RunSession(difficulty=1, target_runs=1, claim_rewards=False)
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "e2e_user",
        inference_provider="cpu",
    )

    fast_override = {
        "SG_State_Lobby": {"pre_delay": 0, "post_delay": 0},
        "SG_State_LevelSelect": {
            "pre_delay": 0,
            "post_delay": 0,
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "SGNavigationAction",
                    "custom_action_param": {
                        "command": "level_select",
                        "select_delay_s": 0.0,
                        "verify_difficulty": False,
                    },
                },
            },
        },
        "SG_State_Loading": {
            "pre_delay": 0,
            "post_delay": 0,
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "SGNavigationAction",
                    "custom_action_param": {"command": "loading", "wait_s": 0.0},
                },
            },
        },
        "SG_State_OverlayDismiss": {"pre_delay": 0, "post_delay": 0},
        "SG_State_RoundStart": {"pre_delay": 0, "post_delay": 0},
        "SG_State_MatchBoard": {
            "pre_delay": 0,
            "post_delay": 0,
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "SGCardAction",
                    "custom_action_param": {
                        "mode": "auto",
                        "click_delay_s": 0.0,
                        "verify_selection": False,
                        "play_poll_timeout_s": 0.0,
                        "discard_poll_timeout_s": 0.0,
                    },
                },
            },
        },
        "SG_State_RoundSuccess": {"pre_delay": 0, "post_delay": 0},
        "SG_State_Shop": {
            "pre_delay": 0,
            "post_delay": 0,
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "SGShopAction",
                    "custom_action_param": {
                        "mode": "auto",
                        "buy_delay_s": 0.0,
                        "reroll_delay_s": 0.0,
                        "next_round_delay_s": 0.0,
                        "drink_settle_timeout_s": 0.0,
                    },
                },
            },
        },
        "SG_State_VictorySummary": {"pre_delay": 0, "post_delay": 0},
        "SG_State_RewardClaim": {"pre_delay": 0, "post_delay": 0},
    }

    with create_runtime(ctrl, cfg, session=session) as runtime:
        detail = runtime.run_task("SG_Entry", pipeline_override=fast_override)

    assert detail is not None
    assert detail.status.succeeded
    assert session.completed_runs == 1
    assert session.telemetry.total_nodes >= 10
    assert len(session.telemetry.state_classify_ms) >= 10

    visited_nodes = [n.name for n in detail.nodes]
    for required in (
        "SG_State_Lobby",
        "SG_State_LevelSelect",
        "SG_State_Loading",
        "SG_State_OverlayDismiss",
        "SG_State_RoundStart",
        "SG_State_MatchBoard",
        "SG_State_RoundSuccess",
        "SG_State_Shop",
        "SG_State_VictorySummary",
        "SG_State_RewardClaim",
        "SG_Stop",
    ):
        assert required in visited_nodes, f"Missing node {required} in {visited_nodes}"

    clicks = [(e[1]["x"], e[1]["y"]) for e in ctrl.events if e[0] == "touch_down"]
    assert (1110, 635) in clicks  # Challenge
    assert (105, 118) in clicks  # Difficulty I
    assert (1111, 661) in clicks  # Begin
    assert (640, 673) in clicks  # Curio Exchange Tutorial Confirm
    assert (820, 460) in clicks  # Play
    assert (414, 659) in clicks  # Skip and Exit (0 Free Time)
    assert (866, 659) not in clicks  # Never clicked Claim Rewards!


def test_cli_analyze_offline_board_and_shop(tmp_path: Path) -> None:
    board_report = analyze_image_offline(
        CAPTURES_DIR / "06_match_board.png",
        user_dir=tmp_path / "cli_analyze_1",
        inference_provider="cpu",
    )
    assert board_report["state"]["state"] == "match_board"
    assert board_report["decision"]["action"] == "play"
    assert board_report["decision"]["expected_score"] == 128
    assert board_report["decision"]["is_lethal"] is True

    shop_report = analyze_image_offline(
        CAPTURES_DIR / "13_shop.png",
        user_dir=tmp_path / "cli_analyze_2",
        inference_provider="cpu",
    )
    assert shop_report["state"]["state"] == "table_service_shop"
    assert shop_report["decision"]["action"] == "buy"
    assert shop_report["decision"]["offer_name"] == "Trio Crown"


def test_shop_dynamic_kind_inference_and_slot0_drink(offline_harness) -> None:
    """Verify Table Service Slot 0 Drinks are classified as 'drink' rather than 'informant'."""
    from maasp.domains.minigames.scarlet_gambit.recognizers.shop import ShopReaderRecognition

    assert (
        ShopReaderRecognition._infer_kind(
            "Solo Lager",
            "",
            "Increase the level of High Cards. Gain +10 Chips and +2 Integrity.",
            "informant",
        )
        == "drink"
    )
    assert (
        ShopReaderRecognition._infer_kind(
            "Ambrosia Lager",
            "",
            "Increase the level of Straight Flushes. Gain +40 Chips and +4 Integrity.",
            "informant",
        )
        == "drink"
    )
    assert (
        ShopReaderRecognition._infer_kind(
            "Verdant Growth",
            "",
            "Transform up to 3 cards into Rose cards.",
            "informant",
        )
        == "wax_seal"
    )
    assert (
        ShopReaderRecognition._infer_kind(
            "Frost Crown",
            "Common",
            "Snowflake cards grant +3 Integrity during scoring.",
            "drink",
        )
        == "informant"
    )

    repro = PROJECT_ROOT / "debug" / "verify_shop_slot0_drink.png"
    if repro.is_file():
        runtime, frame_box = offline_harness
        img = cv2.imread(str(repro))
        assert img is not None
        frame_box["img"] = img
        detail = runtime.run_task("SG_Read_Shop")
        assert detail is not None and detail.status.succeeded
        reco = detail.nodes[0].recognition
        assert reco is not None and reco.hit
        assert isinstance(reco.best_result, CustomRecognitionResult)
        shop = reco.best_result.detail
        assert isinstance(shop, dict)
        assert shop["items"][0]["name"] == "Solo Lager"
        assert shop["items"][0]["kind"] == "drink"
        assert shop["items"][1]["name"] == "Frost Crown"
        assert shop["items"][1]["kind"] == "informant"
        assert shop["items"][2]["kind"] == "drink"
        assert shop["items"][3]["kind"] == "wax_seal"


def test_drink_upgrade_animation_not_classified_as_hand_types_overlay(offline_harness) -> None:
    """Verify Drink upgrade animations ('Straight Flush Level 1') never trigger HAND_TYPES_OVERLAY."""
    runtime, frame_box = offline_harness

    synth = np.full((720, 1280, 3), 30, dtype=np.uint8)
    cv2.putText(
        synth,
        "Straight Flush Level 1",
        (555, 195),
        cv2.FONT_HERSHEY_SIMPLEX,
        0.7,
        (240, 240, 240),
        2,
        cv2.LINE_AA,
    )
    frame_box["img"] = synth
    detail = runtime.run_task(
        "SG_State_Classifier",
        pipeline_override={"SG_State_Classifier": {"timeout": 200, "rate_limit": 50}},
    )
    if detail and detail.nodes and detail.nodes[0].recognition and detail.nodes[0].recognition.hit:
        best = detail.nodes[0].recognition.best_result
        assert isinstance(best, CustomRecognitionResult)
        assert best.detail["state"] != str(GameState.HAND_TYPES_OVERLAY)


def test_level_select_verifies_difficulty_before_clicking_begin(tmp_path: Path) -> None:
    """Verify Level Select parses 'Difficulty IV' on 03_difficulty_select.png and only clicks Begin when matched."""
    from maasp.domains.minigames.scarlet_gambit.actions.navigation import parse_difficulty_text

    assert parse_difficulty_text(["Difficulty I"]) == 1
    assert parse_difficulty_text(["Difficulty IV"]) == 4
    assert parse_difficulty_text(["Difficulty VIII"]) == 8
    assert parse_difficulty_text(["Difficulty l"]) == 1

    img03 = cv2.imread(str(CAPTURES_DIR / "03_difficulty_select.png"))
    assert img03 is not None

    ctrl_match = StaticImageController(img03)
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path / "diff_verify_match",
        inference_provider="cpu",
    )
    with create_runtime(ctrl_match, cfg, session=RunSession(difficulty=4)) as rt:
        det = rt.run_task(
            "SG_State_LevelSelect",
            pipeline_override={
                "SG_State_LevelSelect": {
                    "pre_delay": 0,
                    "post_delay": 0,
                    "action": {
                        "type": "Custom",
                        "param": {
                            "custom_action": "SGNavigationAction",
                            "custom_action_param": {
                                "command": "level_select",
                                "select_delay_s": 0.0,
                                "verify_difficulty": True,
                            },
                        },
                    },
                    "next": ["SG_Stop"],
                }
            },
        )
    assert det is not None and det.status.succeeded
    clicks_match = [(e[1]["x"], e[1]["y"]) for e in ctrl_match.events if e[0] == "touch_down"]
    assert (105, 340) in clicks_match
    assert (1111, 661) in clicks_match

    ctrl_mismatch = StaticImageController(img03)
    with create_runtime(ctrl_mismatch, cfg, session=RunSession(difficulty=1)) as rt:
        det2 = rt.run_task(
            "SG_State_LevelSelect",
            pipeline_override={
                "SG_State_LevelSelect": {
                    "pre_delay": 0,
                    "post_delay": 0,
                    "action": {
                        "type": "Custom",
                        "param": {
                            "custom_action": "SGNavigationAction",
                            "custom_action_param": {
                                "command": "level_select",
                                "select_delay_s": 0.0,
                                "select_attempts": 2,
                                "verify_difficulty": True,
                            },
                        },
                    },
                    "next": ["SG_Stop"],
                }
            },
        )
    assert det2 is not None and det2.status.succeeded
    clicks_mismatch = [(e[1]["x"], e[1]["y"]) for e in ctrl_mismatch.events if e[0] == "touch_down"]
    assert clicks_mismatch == [(105, 118), (105, 118)]
    assert (1111, 661) not in clicks_mismatch
