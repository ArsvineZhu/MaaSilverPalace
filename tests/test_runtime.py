from __future__ import annotations

import numpy as np
import pytest
from maa.define import CustomRecognitionResult

from maasp.composition import create_runtime
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.platform.config import RuntimeConfig
from maasp.platform.controller import StaticImageController

pytestmark = [pytest.mark.ocr, pytest.mark.slow]


def test_pipeline_entry_and_state_classifier(
    runtime_config: RuntimeConfig,
    lobby_frame: np.ndarray,
) -> None:
    controller = StaticImageController(lobby_frame)
    # Mark target runs already met so SG_State_Lobby cleanly stops at SG_Stop without clicking
    session = RunSession(target_runs=0, completed_runs=0)

    with create_runtime(controller, runtime_config, session=session) as runtime:
        detail = runtime.run_task("SG_Entry")
        assert detail is not None
        assert detail.status.succeeded

        node_names = [node.name for node in detail.nodes]
        assert "SG_Entry" in node_names
        assert "SG_State_Lobby" in node_names
        assert "SG_Stop" in node_names

        lobby_node = next(n for n in detail.nodes if n.name == "SG_State_Lobby")
        assert lobby_node.recognition is not None
        assert lobby_node.recognition.hit
        best = lobby_node.recognition.best_result
        assert isinstance(best, CustomRecognitionResult)
        assert isinstance(best.detail, dict)
        assert best.detail["state"] == "lobby"

        assert not any(ev[0] == "touch_down" for ev in controller.events)


def test_sg_init_merges_pi_v2_attach_options(
    runtime_config: RuntimeConfig,
    lobby_frame: np.ndarray,
) -> None:
    controller = StaticImageController(lobby_frame)
    session = RunSession()

    with create_runtime(controller, runtime_config, session=session) as runtime:
        detail = runtime.run_task(
            "SG_Init",
            pipeline_override={
                "SG_Init": {
                    "attach": {
                        "difficulty": 5,
                        "character": "05_argos",
                        "runs": 0,
                        "finale_mode": "finale",
                        "claim_rewards": True,
                        "reorder_informants": True,
                    }
                }
            },
        )
        assert detail is not None
        assert detail.status.succeeded

    assert session.difficulty == 5
    assert session.character_id == "05_argos"
    assert session.target_runs == 0
    assert session.finale_mode == "finale"
    assert session.claim_rewards is True
    assert session.enable_informant_reorder is True


def test_board_and_shop_readers_extract_telemetry(
    runtime_config: RuntimeConfig,
    telemetry_frame: np.ndarray,
) -> None:
    controller = StaticImageController(telemetry_frame)

    with create_runtime(controller, runtime_config) as runtime:
        board_detail = runtime.run_task(
            "SG_Read_Board",
            pipeline_override={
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
            },
        )
        assert board_detail is not None
        assert board_detail.status.succeeded
        board_node = next(n for n in board_detail.nodes if n.name == "SG_Read_Board")
        assert board_node.recognition is not None
        assert isinstance(board_node.recognition.best_result, CustomRecognitionResult)
        payload = board_node.recognition.best_result.detail
        assert payload["current_score"] == 12500
        assert payload["target_score"] == 24000
        assert payload["plays_left"] == 3
        assert payload["discards_left"] == 2

        shop_detail = runtime.run_task(
            "SG_Read_Shop",
            pipeline_override={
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
            },
        )
        assert shop_detail is not None
        assert shop_detail.status.succeeded
        shop_node = next(n for n in shop_detail.nodes if n.name == "SG_Read_Shop")
        assert shop_node.recognition is not None
        assert isinstance(shop_node.recognition.best_result, CustomRecognitionResult)
        shop_payload = shop_node.recognition.best_result.detail
        assert shop_payload["insider_info"] == 85
        assert shop_payload["reroll_cost"] == 15


def test_custom_actions_emit_expected_controller_events(
    runtime_config: RuntimeConfig,
    lobby_frame: np.ndarray,
) -> None:
    controller = StaticImageController(lobby_frame)

    with create_runtime(controller, runtime_config) as runtime:
        detail = runtime.run_task(
            "SG_Action_Test",
            pipeline_override={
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
            },
        )
        assert detail is not None
        assert detail.status.succeeded

    touch_downs = [e[1] for e in controller.events if e[0] == "touch_down"]
    key_downs = [e[1] for e in controller.events if e[0] == "key_down"]
    assert [(p["x"], p["y"]) for p in touch_downs] == [(300, 520), (420, 520), (900, 600)]
    assert [k["keycode"] for k in key_downs] == [0x1B]
