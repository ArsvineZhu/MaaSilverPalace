from __future__ import annotations

from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest
from maa.define import CustomRecognitionResult

from maasp.domains.minigames.scarlet_gambit import solver as solver_mod
from maasp.domains.minigames.scarlet_gambit.actions.navigation import parse_difficulty_text
from maasp.domains.minigames.scarlet_gambit.analysis import analyze_image_offline
from maasp.domains.minigames.scarlet_gambit.models import GameState
from maasp.domains.minigames.scarlet_gambit.recognizers.shop import ShopReaderRecognition
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.domains.minigames.scarlet_gambit.solver import WaxSeal, WaxSealAction
from maasp.host import create_runtime
from maasp.platform.config import DEFAULT_RESOURCE_DIR, PROJECT_ROOT, RuntimeConfig
from maasp.platform.controller import StaticImageController

pytestmark = [pytest.mark.ocr, pytest.mark.slow]
CAP = PROJECT_ROOT / "docs" / "captures"


@pytest.fixture(scope="module")
def offline_harness(tmp_path_factory: pytest.TempPathFactory):
    fbox: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        user_dir=tmp_path_factory.mktemp("sg_b"),
        inference_provider="cpu",
    )
    with create_runtime(StaticImageController(lambda: fbox["img"]), cfg) as rt:
        yield rt, fbox


def _cap(name: str) -> np.ndarray:
    p = CAP / name
    if not p.is_file():
        pytest.skip(f"Local capture not present: {name}")
    img = cv2.imread(str(p))
    assert img is not None
    return img


def _clicks(c: StaticImageController) -> list[tuple[int, int]]:
    return [(e[1]["x"], e[1]["y"]) for e in c.events if e[0] == "touch_down"]


def _run(
    c: StaticImageController,
    ud: Path,
    entry: str,
    ov: dict[str, Any] | None = None,
    s: RunSession | None = None,
) -> Any:
    cfg = RuntimeConfig(resource_dir=DEFAULT_RESOURCE_DIR, user_dir=ud, inference_provider="cpu")
    with create_runtime(c, cfg, session=s) as rt:
        det = rt.run_task(entry, pipeline_override=ov)
    assert det is not None and det.status.succeeded
    return det


def _cn(action: str, param: dict[str, Any], stop: bool = False) -> dict[str, Any]:
    n: dict[str, Any] = {
        "pre_delay": 0,
        "post_delay": 0,
        "action": {"type": "Custom", "param": {"custom_action": action, "custom_action_param": param}},
    }
    if stop:
        n["next"] = ["SG_Stop"]
    return n


def test_curio_tutorial_and_scarlet_finale_policies(tmp_path: Path) -> None:
    fs = {"pre_delay": 0, "post_delay": 0, "next": ["SG_Stop"]}
    c33 = StaticImageController(_cap("33_tutorial_curio_exchange.png"))
    _run(c33, tmp_path / "t", "SG_State_OverlayDismiss", {"SG_State_OverlayDismiss": fs})
    assert _clicks(c33) == [(640, 673)]

    i34, i39 = _cap("34_scarlet_finale_prompt.png"), _cap("39_scarlet_finale_rewards.png")
    cases = [
        ("tally", False, 466),
        ("tally", True, 466),
        ("finale", False, 814),
        ("auto", False, 466),
        ("auto", True, 814),
    ]
    for i, (m, cl, x) in enumerate(cases):
        c = StaticImageController(i34)
        _run(
            c,
            tmp_path / f"f{i}",
            "SG_State_ScarletFinalePrompt",
            {"SG_State_ScarletFinalePrompt": fs},
            RunSession(finale_mode=m, claim_rewards=cl),
        )
        assert _clicks(c) == [(x, 647)]

    c39, s39 = StaticImageController(i39), RunSession(claim_rewards=True, target_runs=1)
    _run(c39, tmp_path / "p", "SG_State_RewardClaim", {"SG_State_RewardClaim": fs}, s39)
    assert s39.completed_runs == 1 and _clicks(c39) == [(471, 659)]


def test_lobby_character_cycling_and_wax_seal_execution(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    fr = [
        _cap(n) for n in ("40_lobby_after_diff5_unlocked.png", "45_char06_lobby.png", "44_char05_lobby.png")
    ]
    ix = {"i": 0}

    class _Cycle(StaticImageController):
        def screencap(self) -> np.ndarray:
            return np.ascontiguousarray(fr[ix["i"]], dtype=np.uint8)

        def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
            super().touch_down(contact, x, y, pressure)
            if (x < 100 or x > 1180) and 300 <= y <= 410 and ix["i"] < 2:
                ix["i"] += 1
            return True

    cc, sc = _Cycle(fr[0]), RunSession(character="05_argos", target_runs=1)
    ov = {
        "SG_State_Lobby": _cn(
            "SGNavigationAction", {"command": "lobby", "character_cycle_delay_s": 0.0}, True
        )
    }
    _run(cc, tmp_path / "c", "SG_State_Lobby", ov, sc)
    cp = _clicks(cc)
    assert sc.character_id == "05_argos" and (47, 355) in cp and cp[-1] == (1110, 635)

    imgs = {
        k: _cap(f)
        for k, f in [
            ("b", "16_round2_board.png"),
            ("t", "18_wax_seal_target.png"),
            ("d", "19_insignia_applied.png"),
        ]
    }
    wsa = WaxSealAction(0, "Empowerment", "empowerment", (0, 1), 120.0, "test")
    monkeypatch.setattr(solver_mod, "choose_wax_seal_action", lambda _c, seals, _ctx: wsa if seals else None)
    st = {"s": "b"}

    class _Wax(StaticImageController):
        def screencap(self) -> np.ndarray:
            return np.ascontiguousarray(imgs[st["s"]], dtype=np.uint8)

        def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
            super().touch_down(contact, x, y, pressure)
            if st["s"] == "b" and abs(x - 1071) <= 20 and abs(y - 267) <= 20:
                st["s"] = "t"
            elif st["s"] == "t" and abs(x - 806) <= 25 and abs(y - 661) <= 20:
                st["s"] = "d"
            return True

    wc, ws = _Wax(imgs["b"]), RunSession()
    ws.run_ctx.wax_seals = [WaxSeal(name="Empowerment", slot_index=0)]
    wp = {
        "mode": "auto",
        "modal_settle_delay_s": 0.0,
        "click_delay_s": 0.0,
        "wax_seal_target_timeout_s": 2.0,
        "wax_seal_settle_timeout_s": 2.0,
    }
    _run(
        wc, tmp_path / "w", "SG_State_MatchBoard", {"SG_State_MatchBoard": _cn("SGCardAction", wp, True)}, ws
    )
    wpts = _clicks(wc)
    assert ws.run_ctx.wax_seals == [] and ws.run_ctx.wax_seals_used == 1
    assert {(1071, 178), (1071, 267), (806, 661)}.issubset(wpts) and len(wpts) == 5


def test_full_state_machine_pipeline_replay_end_to_end(tmp_path: Path) -> None:
    scr = [
        "01_lobby",
        "03_difficulty_select",
        "04_loading",
        "33_tutorial_curio_exchange",
        "05_round_start",
        "06_match_board",
        "12_round_success",
        "13_shop",
        "13_shop_after_buy",
        "26_run_settlement",
        "27_reward_claim",
        "01_lobby",
    ]
    ld, ix = [_cap(f"{n}.png") for n in scr], {"i": 0}

    class _Scr(StaticImageController):
        def screencap(self) -> np.ndarray:
            f = ld[ix["i"]]
            if scr[ix["i"]] == "04_loading":
                ix["i"] += 1
            return np.ascontiguousarray(f, dtype=np.uint8)

        def touch_down(self, contact: int, x: int, y: int, pressure: int) -> bool:
            super().touch_down(contact, x, y, pressure)
            cur = scr[ix["i"]]
            adv = (
                (cur == "03_difficulty_select" and x > 900)
                or (cur == "06_match_board" and x > 700 and 430 <= y <= 490)
                or cur not in ("03_difficulty_select", "06_match_board")
            )
            if adv and ix["i"] < len(ld) - 1:
                ix["i"] += 1
            return True

    fast = ("Lobby", "OverlayDismiss", "RoundStart", "RoundSuccess", "VictorySummary", "RewardClaim")
    ov = {
        **{f"SG_State_{n}": {"pre_delay": 0, "post_delay": 0} for n in fast},
        "SG_State_LevelSelect": _cn(
            "SGNavigationAction",
            {"command": "level_select", "select_delay_s": 0.0, "verify_difficulty": False},
        ),
        "SG_State_Loading": _cn("SGNavigationAction", {"command": "loading", "wait_s": 0.0}),
        "SG_State_MatchBoard": _cn(
            "SGCardAction",
            {
                "mode": "auto",
                "click_delay_s": 0.0,
                "verify_selection": False,
                "play_poll_timeout_s": 0.0,
                "discard_poll_timeout_s": 0.0,
            },
        ),
        "SG_State_Shop": _cn(
            "SGShopAction",
            {
                "mode": "auto",
                "buy_delay_s": 0.0,
                "reroll_delay_s": 0.0,
                "next_round_delay_s": 0.0,
                "drink_settle_timeout_s": 0.0,
            },
        ),
    }
    ctrl, sess = _Scr(ld[0]), RunSession(difficulty=1, target_runs=1, claim_rewards=False)
    vis = {n.name for n in _run(ctrl, tmp_path / "e", "SG_Entry", ov, sess).nodes}
    assert sess.completed_runs == 1 and sess.telemetry.total_nodes >= 10
    exp_n = {f"SG_State_{n}" for n in (*fast, "LevelSelect", "Loading", "MatchBoard", "Shop")} | {"SG_Stop"}
    assert exp_n.issubset(vis)
    pts = _clicks(ctrl)
    assert {(1110, 635), (105, 118), (1111, 661), (640, 673), (820, 460), (414, 659)}.issubset(pts) and (
        866,
        659,
    ) not in pts


def test_offline_analysis_shop_kind_drink_anim_and_difficulty_verify(tmp_path: Path, offline_harness) -> None:
    infer = ShopReaderRecognition._infer_kind
    assert (
        infer(
            "Solo Lager",
            "",
            "Increase the level of High Cards. Gain +10 Chips and +2 Integrity.",
            "informant",
        )
        == "drink"
    )
    assert (
        infer(
            "Ambrosia Lager",
            "",
            "Increase the level of Straight Flushes. Gain +40 Chips and +4 Integrity.",
            "informant",
        )
        == "drink"
    )
    assert infer("Verdant Growth", "", "Transform up to 3 cards into Rose cards.", "informant") == "wax_seal"
    assert (
        infer("Frost Crown", "Common", "Snowflake cards grant +3 Integrity during scoring.", "drink")
        == "informant"
    )
    assert [
        parse_difficulty_text([t])
        for t in ("Difficulty I", "Difficulty IV", "Difficulty VIII", "Difficulty l")
    ] == [1, 4, 8, 1]

    rt, fbox = offline_harness
    syn = np.full((720, 1280, 3), 30, dtype=np.uint8)
    cv2.putText(
        syn,
        "Straight Flush Level 1",
        (555, 195),
        cv2.FONT_HERSHEY_SIMPLEX,
        0.7,
        (240, 240, 240),
        2,
        cv2.LINE_AA,
    )
    fbox["img"] = syn
    det = rt.run_task(
        "SG_State_Classifier", pipeline_override={"SG_State_Classifier": {"timeout": 200, "rate_limit": 50}}
    )
    if det and det.nodes and det.nodes[0].recognition and det.nodes[0].recognition.hit:
        b = det.nodes[0].recognition.best_result
        assert (
            isinstance(b, CustomRecognitionResult)
            and isinstance(b.detail, dict)
            and b.detail["state"] != str(GameState.HAND_TYPES_OVERLAY)
        )

    if not (CAP / "06_match_board.png").is_file():
        pytest.skip("Local capture not present in git clone")
    br = analyze_image_offline(CAP / "06_match_board.png", user_dir=tmp_path / "a1", inference_provider="cpu")
    assert (
        br["state"]["state"],
        br["decision"]["action"],
        br["decision"]["expected_score"],
        br["decision"]["is_lethal"],
    ) == ("match_board", "play", 128, True)
    sr = analyze_image_offline(CAP / "13_shop.png", user_dir=tmp_path / "a2", inference_provider="cpu")
    assert (sr["state"]["state"], sr["decision"]["action"], sr["decision"]["offer_name"]) == (
        "table_service_shop",
        "buy",
        "Trio Crown",
    )

    i03 = _cap("03_difficulty_select.png")
    cok, cbad = StaticImageController(i03), StaticImageController(i03)
    p1 = {"command": "level_select", "select_delay_s": 0.0, "verify_difficulty": True}
    _run(
        cok,
        tmp_path / "dv",
        "SG_State_LevelSelect",
        {"SG_State_LevelSelect": _cn("SGNavigationAction", p1, True)},
        RunSession(difficulty=4),
    )
    _run(
        cbad,
        tmp_path / "dv",
        "SG_State_LevelSelect",
        {"SG_State_LevelSelect": _cn("SGNavigationAction", {**p1, "select_attempts": 2}, True)},
        RunSession(difficulty=1),
    )
    assert {(105, 340), (1111, 661)}.issubset(_clicks(cok)) and _clicks(cbad) == [(105, 118), (105, 118)]
