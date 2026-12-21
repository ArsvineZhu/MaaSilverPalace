from __future__ import annotations

import numpy as np
import pytest
from maa.define import CustomRecognitionResult

from maasp.domains.minigames.scarlet_gambit import RunSession
from maasp.host import create_runtime
from maasp.platform.config import RuntimeConfig
from maasp.platform.controller import StaticImageController

pytestmark = [pytest.mark.ocr, pytest.mark.slow]


def test_pipeline_entry_and_state_classifier(runtime_config: RuntimeConfig, lobby_frame: np.ndarray) -> None:
    controller = StaticImageController(lobby_frame)
    with create_runtime(
        controller, runtime_config, session=RunSession(target_runs=0, completed_runs=0)
    ) as rt:
        detail = rt.run_task("SG_Entry")
        assert detail is not None and detail.status.succeeded
        names = [n.name for n in detail.nodes]
        assert {"SG_Entry", "SG_State_Lobby", "SG_Stop"}.issubset(names)
        lobby_node = next(n for n in detail.nodes if n.name == "SG_State_Lobby")
        assert lobby_node.recognition is not None and lobby_node.recognition.hit
        best = lobby_node.recognition.best_result
        assert isinstance(best, CustomRecognitionResult) and isinstance(best.detail, dict)
        assert best.detail["state"] == "lobby"
        assert not any(ev[0] == "touch_down" for ev in controller.events)


def test_sg_init_merges_pi_v2_attach_options(runtime_config: RuntimeConfig, lobby_frame: np.ndarray) -> None:
    session = RunSession()
    attach = {
        "difficulty": 5,
        "character": "05_argos",
        "runs": 0,
        "finale_mode": "finale",
        "claim_rewards": True,
        "reorder_informants": True,
    }
    with create_runtime(StaticImageController(lobby_frame), runtime_config, session=session) as rt:
        detail = rt.run_task("SG_Init", pipeline_override={"SG_Init": {"attach": attach}})
        assert detail is not None and detail.status.succeeded
    assert (session.difficulty, session.character_id, session.target_runs, session.finale_mode) == (
        5,
        "05_argos",
        0,
        "finale",
    )
    assert session.claim_rewards is True and session.enable_informant_reorder is True


def test_board_and_shop_readers_extract_telemetry(
    runtime_config: RuntimeConfig, telemetry_frame: np.ndarray
) -> None:
    with create_runtime(StaticImageController(telemetry_frame), runtime_config) as rt:
        board_ov = {
            "SG_Read_Board": {
                "enabled": True,
                "recognition": {
                    "type": "Custom",
                    "param": {
                        "custom_recognition": "SGBoardReader",
                        "custom_recognition_param": {
                            "rois": {
                                "current_score": [30, 60, 420, 90],
                                "target_score": [30, 160, 420, 90],
                                "plays_left": [30, 260, 320, 90],
                                "discards_left": [30, 360, 340, 90],
                            }
                        },
                    },
                },
                "next": ["SG_Stop"],
            }
        }
        b_det = rt.run_task("SG_Read_Board", pipeline_override=board_ov)
        assert b_det is not None and b_det.status.succeeded
        b_node = next(n for n in b_det.nodes if n.name == "SG_Read_Board")
        assert b_node.recognition is not None and isinstance(
            b_node.recognition.best_result, CustomRecognitionResult
        )
        bp = b_node.recognition.best_result.detail
        assert isinstance(bp, dict) and (
            bp["current_score"],
            bp["target_score"],
            bp["plays_left"],
            bp["discards_left"],
        ) == (12500, 24000, 3, 2)

        shop_ov = {
            "SG_Read_Shop": {
                "enabled": True,
                "recognition": {
                    "type": "Custom",
                    "param": {
                        "custom_recognition": "SGShopReader",
                        "custom_recognition_param": {
                            "rois": {
                                "insider_info": [600, 60, 320, 90],
                                "reroll_cost": [600, 160, 320, 90],
                            }
                        },
                    },
                },
                "next": ["SG_Stop"],
            }
        }
        s_det = rt.run_task("SG_Read_Shop", pipeline_override=shop_ov)
        assert s_det is not None and s_det.status.succeeded
        s_node = next(n for n in s_det.nodes if n.name == "SG_Read_Shop")
        assert s_node.recognition is not None and isinstance(
            s_node.recognition.best_result, CustomRecognitionResult
        )
        sp = s_node.recognition.best_result.detail
        assert isinstance(sp, dict) and (sp["insider_info"], sp["reroll_cost"]) == (85, 15)


def test_custom_actions_emit_expected_controller_events(
    runtime_config: RuntimeConfig, lobby_frame: np.ndarray
) -> None:
    controller = StaticImageController(lobby_frame)
    ov = {
        "SG_Action_Test": {
            "recognition": {"type": "DirectHit"},
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "SGCardAction",
                    "custom_action_param": {
                        "mode": "play",
                        "card_points": [[300, 520], [420, 520]],
                        "confirm_point": [900, 600],
                        "click_delay_ms": 0,
                    },
                },
            },
            "next": ["SG_Action_Dismiss"],
        },
        "SG_Action_Dismiss": {
            "recognition": {"type": "DirectHit"},
            "action": {
                "type": "Custom",
                "param": {
                    "custom_action": "SGNavigationAction",
                    "custom_action_param": {"command": "dismiss_modal"},
                },
            },
            "next": ["SG_Stop"],
        },
    }
    with create_runtime(controller, runtime_config) as rt:
        detail = rt.run_task("SG_Action_Test", pipeline_override=ov)
        assert detail is not None and detail.status.succeeded
    assert [(e[1]["x"], e[1]["y"]) for e in controller.events if e[0] == "touch_down"] == [
        (300, 520),
        (420, 520),
        (900, 600),
    ]
    assert [e[1]["keycode"] for e in controller.events if e[0] == "key_down"] == [0x1B]
