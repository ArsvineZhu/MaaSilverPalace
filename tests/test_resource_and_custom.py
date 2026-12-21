from __future__ import annotations

import pytest
from maa.resource import Resource

from maasp.ariadne import create_ariadne_actions
from maasp.domains.bounties import create_bounty_actions
from maasp.domains.combat import create_combat_actions
from maasp.domains.hilbert import create_hilbert_actions
from maasp.domains.minigames.coffeehouse import create_coffeehouse_actions
from maasp.domains.minigames.scarlet_gambit import (
    RunSession,
    create_default_actions,
    create_default_recognizers,
)
from maasp.host import register_components
from maasp.platform import DEFAULT_RESOURCE_DIR, RuntimeConfig, create_lifecycle_actions, init_maa_options

pytestmark = pytest.mark.ocr

EXPECTED_NODES = {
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


def test_resource_bundle_loads_cleanly(runtime_config: RuntimeConfig) -> None:
    init_maa_options(runtime_config)
    resource = Resource()
    resource.use_cpu()
    job = resource.post_bundle(DEFAULT_RESOURCE_DIR).wait()
    assert job.succeeded and resource.loaded
    detail = resource.get_load_detail(job.job_id)
    assert detail is not None and detail["errors"] == []
    assert EXPECTED_NODES.issubset(resource.node_list)
    for node_name in EXPECTED_NODES:
        assert resource.get_node_object(node_name) is not None


def test_custom_recognition_and_action_registration(runtime_config: RuntimeConfig) -> None:
    init_maa_options(runtime_config)
    resource = Resource()
    recognizers, actions = register_components(resource, session=RunSession())
    expected_actions = (
        set(create_lifecycle_actions())
        | set(create_ariadne_actions())
        | set(create_combat_actions())
        | set(create_bounty_actions())
        | set(create_hilbert_actions())
        | set(create_coffeehouse_actions())
        | set(create_default_actions())
    )
    assert set(recognizers) == set(create_default_recognizers())
    assert set(actions) == expected_actions
    assert set(recognizers).issubset(resource.custom_recognition_list)
    assert set(actions).issubset(resource.custom_action_list)
    assert resource.unregister_custom_recognition("SGStateClassifier")
    assert "SGStateClassifier" not in resource.custom_recognition_list
    assert resource.unregister_custom_action("SGCardAction")
    assert "SGCardAction" not in resource.custom_action_list
