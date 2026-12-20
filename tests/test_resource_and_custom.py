from __future__ import annotations

import pytest
from maa.resource import Resource

from maasp.composition import register_components
from maasp.domains.combat import create_combat_actions
from maasp.domains.minigames.coffeehouse import create_coffeehouse_actions
from maasp.domains.minigames.scarlet_gambit.actions import create_default_actions
from maasp.domains.minigames.scarlet_gambit.recognizers import create_default_recognizers
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.game.actions import create_game_actions
from maasp.platform.config import DEFAULT_RESOURCE_DIR, RuntimeConfig
from maasp.platform.runtime import init_maa_options

pytestmark = pytest.mark.ocr


def test_resource_bundle_loads_cleanly(runtime_config: RuntimeConfig) -> None:
    init_maa_options(runtime_config)

    resource = Resource()
    resource.use_cpu()
    job = resource.post_bundle(DEFAULT_RESOURCE_DIR).wait()

    assert job.succeeded
    assert resource.loaded

    detail = resource.get_load_detail(job.job_id)
    assert detail is not None
    assert detail["errors"] == []

    nodes = set(resource.node_list)
    expected_nodes = {
        "SP_Run_ScarletGambit",
        "SG_Init",
        "SG_Entry",
        "SG_State_Lobby",
        "SG_State_LevelSelect",
        "SG_State_Loading",
        "SG_State_RoundStart",
        "SG_State_MatchBoard",
        "SG_State_ScarletFinalePrompt",
        "SG_State_RoundSuccess",
        "SG_State_Shop",
        "SG_State_VictorySummary",
        "SG_State_RewardClaim",
        "SG_State_DefeatSummary",
        "SG_State_DefeatActions",
        "SG_State_OverlayDismiss",
        "SG_State_UnknownRecover",
        "SG_State_Classifier",
        "SG_Read_Board",
        "SG_Read_Shop",
        "SG_Stop",
    }
    assert expected_nodes.issubset(nodes)

    for node_name in expected_nodes:
        parsed = resource.get_node_object(node_name)
        assert parsed is not None


def test_custom_recognition_and_action_registration(runtime_config: RuntimeConfig) -> None:
    init_maa_options(runtime_config)

    resource = Resource()
    recognizers, actions = register_components(resource, session=RunSession())

    assert set(recognizers.keys()) == set(create_default_recognizers().keys())
    assert set(actions.keys()) == (
        set(create_game_actions().keys())
        | set(create_combat_actions().keys())
        | set(create_coffeehouse_actions().keys())
        | set(create_default_actions().keys())
    )
    assert set(recognizers.keys()).issubset(set(resource.custom_recognition_list))
    assert set(actions.keys()).issubset(set(resource.custom_action_list))

    assert resource.unregister_custom_recognition("SGStateClassifier")
    assert "SGStateClassifier" not in resource.custom_recognition_list

    assert resource.unregister_custom_action("SGCardAction")
    assert "SGCardAction" not in resource.custom_action_list
