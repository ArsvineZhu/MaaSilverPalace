from __future__ import annotations

import ast
import json
from pathlib import Path
from typing import Any, ClassVar

import cv2
import pytest

from maasp.domains.minigames.scarlet_gambit.models import GameState, ShopItemSnapshot
from maasp.domains.minigames.scarlet_gambit.recognizers.board import BoardReaderRecognition
from maasp.domains.minigames.scarlet_gambit.recognizers.layout import (
    compact_ocr_text,
    load_character_specs,
    load_ui_layout,
    match_character_from_texts,
    normalize_ocr_text,
    resolve_character_spec,
)
from maasp.domains.minigames.scarlet_gambit.recognizers.shop import ShopReaderRecognition
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.domains.minigames.scarlet_gambit.solver import WaxSeal
from maasp.host import register_components
from maasp.platform.config import DEFAULT_RESOURCE_DIR, PROJECT_ROOT
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker, summarize_timings_ms

pytestmark = pytest.mark.unit
CAP = PROJECT_ROOT / "docs" / "captures"


def test_ui_layout_and_bilingual_ocr_matching() -> None:
    lo = load_ui_layout(DEFAULT_RESOURCE_DIR)
    assert (lo.width, lo.height, len(lo.shop_slots)) == (1280, 720, 4)
    assert {"en_us", "zh_cn"}.issubset(lo.ocr_anchors) and len(lo.informant_slot_points("board")) >= 6
    assert (lo.difficulty_point(1), lo.difficulty_point(5)) == ((105, 118), (105, 414))
    seals = (
        lo.wax_seal_point(0, total_seals=1),
        lo.wax_seal_point(0, total_seals=2),
        lo.wax_seal_point(1, total_seals=2),
    )
    assert seals == ((1071, 178), (1038, 178), (1104, 178))
    assert lo.wax_seal_use_point(0, total_seals=2) == (1038, 267)
    assert lo.state_hit_box(GameState.TUTORIAL_MODAL) == (534, 655, 212, 37)
    assert GameState.CURIO_EXCHANGE_TUTORIAL is GameState.TUTORIAL_MODAL
    assert normalize_ocr_text("Ġain   +10  Integrity") == "gain +10 integrity"
    assert compact_ocr_text("Skip and Exit") == "skipandexit"
    anchors = [
        (GameState.REWARD_CLAIM, "state_bottom_bar", "SkipandExit"),
        (GameState.TABLE_SERVICE_SHOP, "state_bottom_bar", "Reroll NextRound"),
        (GameState.TUTORIAL_MODAL, "state_tutorial_header", "ambit-Curio Exchange"),
        (GameState.LOBBY, "state_top_left", "红藤秘弈"),
        (GameState.LOBBY, "state_bottom_bar", "开始挑战"),
        (GameState.LEVEL_SELECT, "state_bottom_bar", "开始竞秘"),
        (GameState.SCARLET_FINALE_PROMPT, "state_bottom_bar", "红藤尽头"),
        (GameState.TABLE_SERVICE_SHOP, "state_bottom_bar", "更换 下一回合"),
        (GameState.REWARD_CLAIM, "state_bottom_bar", "跳过并退出"),
        (GameState.PAUSED_MODAL, "state_pause_col", "暂时离开 终止并结算"),
    ]
    assert all(lo.match_state_anchor(s, k, t) for s, k, t in anchors)
    assert (lo.parse_purchase_price("9Purchase"), lo.parse_purchase_price("12 购买")) == (9, 12)
    diffs = [lo.parse_difficulty([t]) for t in ("Difficulty IV", "Difficulty l", "难度 VI", "难度 5")]
    assert diffs == [4, 1, 6, 5]
    rar = [lo.match_rarity(r) for r in ("Common", "普通", "罕见", "稀有", "至高")]
    assert rar == ["Common", "Common", "Rare", "Epic", "Legendary"]
    assert lo.detect_edition("Fear: +50 Chips") == lo.detect_edition("恐惧：+50传闻") == "fear"
    assert lo.detect_edition("Delight: 1.5x Integrity") == lo.detect_edition("愉悦：×1.5可信度") == "delight"
    assert lo.detect_edition("狡猾：+10可信度") == "cunning"


def test_character_resolution_and_argos_10_card_segmentation() -> None:
    chars = load_character_specs(DEFAULT_RESOURCE_DIR)
    assert len(chars) == 6 and resolve_character_spec("auto", chars) is None
    for q, eid in ((1, "01_red_rose"), ("5", "05_argos"), ("02_alf", "02_alf"), ("阿芙", "02_alf")):
        assert (r := resolve_character_spec(q, chars)) is not None and r["id"] == eid
    txt = ["Increases the max number of", "ecruitable Informants by"]
    assert (m := match_character_from_texts(txt, chars)) is not None and m["id"] == "02_alf"

    cap52 = CAP / "52_char05_argos_r1_board_10cards.png"
    if not cap52.is_file():
        pytest.skip("Local screenshot capture not present in git clone")
    img = cv2.imread(str(cap52))
    assert img is not None
    rd = BoardReaderRecognition()
    slots = rd.detect_hand_slots(img, expected_count=10, layout=rd.layout)
    assert len(slots) == len(rd.detect_hand_slots(img, expected_count=None, layout=rd.layout)) == 10
    got: list[tuple[str | None, str | None]] = []
    for s in slots:
        crop = rd.normalize_card_crop(img, s, layout=rd.layout)
        rk, conf = rd.recognize_rank(crop, context=None)
        suit, ins, _ = rd.classify_suit_and_insignia(crop, exposed_w=s[2], layout=rd.layout)
        assert conf >= 0.80 and ins == "none"
        got.append((rk, suit))
    exp = "A:moon K:snowflake 10:moon 6:moon 5:moon 5:rose 4:feather 2:moon 2:rose 2:snowflake"
    assert got == [(p.split(":")[0], p.split(":")[1]) for p in exp.split()]


def test_session_telemetry_stuck_registry_interface_and_boundaries(tmp_path: Path) -> None:
    assert not RunSession(finale_mode="tally", claim_rewards=True).should_enter_scarlet_finale
    assert RunSession(finale_mode="finale", claim_rewards=False).should_enter_scarlet_finale
    assert not RunSession(finale_mode="auto", claim_rewards=False).should_enter_scarlet_finale
    assert RunSession(finale_mode="auto", claim_rewards=True).should_enter_scarlet_finale
    sess = RunSession(completed_runs=3)
    sess.configure_from_params(
        {
            "difficulty": 5,
            "character": "05_argos",
            "runs": 2,
            "finale_mode": "finale",
            "claim_rewards": True,
            "reorder_informants": True,
        }
    )
    vals = (
        sess.completed_runs,
        sess.difficulty,
        sess.character_id,
        sess.target_runs,
        sess.finale_mode,
        sess.claim_rewards,
        sess.enable_informant_reorder,
    )
    assert vals == (0, 5, "05_argos", 2, "finale", True, True)
    sess.reset_for_new_run()
    assert (sess.run_ctx.total_rounds, sess.run_ctx.max_informants) == (12, 4)
    sess.run_ctx.wax_seals = [WaxSeal("Empowerment", slot_index=0), WaxSeal("Ascension", slot_index=1)]
    sess.record_wax_seal_use(0)
    assert [(s.name, s.slot_index) for s in sess.run_ctx.wax_seals] == [("Ascension", 0)]

    tel = RunTelemetry()
    tel.record_state_classify(12.5, "lobby")
    tel.record_state_classify(25.0, "match_board")
    tel.record_board_read(40.0)
    tel.record_solver(4.2)
    tel.record_shop_read(35.0)
    tel.record_action(150.0)
    tel.record_unknown_retry()
    tel.record_stuck_recovery()
    tel.mark_finished()
    data = tel.to_dict()
    assert (data["total_nodes"], data["unknown_state_retries"], data["stuck_recoveries"]) == (1, 1, 1)
    assert data["state_counts"] == {"lobby": 1, "match_board": 1}
    assert data["timings"]["solver_ms"]["p50_ms"] == 4.2 and summarize_timings_ms([])["count"] == 0
    summary = tel.format_console_summary()
    assert "state_classify_ms" in summary and "solver_ms" in summary
    assert json.loads(tel.save_json(tmp_path / "tel.json").read_text("utf-8"))["total_nodes"] == 1
    tr = StuckStateTracker(warn_threshold=3, max_repeats=6, max_unknown_retries=5)
    assert [tr.observe("match_board", b"same").status for _ in range(6)] == [
        "ok",
        "ok",
        "recover",
        "ok",
        "recover",
        "abort",
    ]
    tr.reset()
    assert [tr.observe("unknown", b"").status for _ in range(5)] == ["ok", "ok", "recover", "ok", "abort"]

    class FakeServer:
        recognizers: ClassVar[dict[str, Any]] = {}
        actions: ClassVar[dict[str, Any]] = {}

        def register_custom_recognition(self, name: str, recognition: Any) -> bool:
            self.recognizers[name] = recognition
            return True

        def register_custom_action(self, name: str, action: Any) -> bool:
            self.actions[name] = action
            return True

    recos, acts = register_components(FakeServer(), session=RunSession())
    assert set(recos) == set(FakeServer.recognizers) == {"SGStateClassifier", "SGBoardReader", "SGShopReader"}
    exp_acts = {
        "SGCardAction",
        "SGShopAction",
        "SGNavigationAction",
        "SP_CloseGamePC",
        "SP_Coffee_MatchLoop",
        "SP_StaminaCombatRun",
        "SP_BountyRun",
        "SP_HilbertRun",
        "SP_AriadneGoto",
    }
    assert set(acts) == set(FakeServer.actions) == exp_acts
    doc = json.loads((PROJECT_ROOT / "assets" / "interface.json").read_text("utf-8"))
    assert doc["interface_version"] == 2 and (PROJECT_ROOT / "agent" / "main.py").is_file()
    w32 = {c["name"]: c for c in doc["controller"]}["Win32-Background"]["win32"]
    assert (w32["mouse"], w32["screencap"]) == ("SendMessageWithCursorPos", "FramePool")
    sg = {t["name"]: t for t in doc["task"]}["ScarletGambit"]
    assert sg["entry"] == "SP_Run_ScarletGambit"
    assert doc["option"]["SG_AutoNavigate"]["default_case"] == "auto_enter_exit"
    assert doc["option"]["SG_ClaimRewards"]["default_case"] == "claim"
    sg_opts = (
        "SG_AutoNavigate",
        "SG_Difficulty",
        "SG_Character",
        "SG_Runs",
        "SG_FinaleMode",
        "SG_ClaimRewards",
        "SG_ReorderInformants",
    )
    assert all(o in sg["option"] and o in doc["option"] for o in sg_opts)

    log_p = tmp_path / "u.jsonl"
    sr = ShopReaderRecognition(unknown_items_log_path=log_p)
    assert sr._lookup_catalog_entry("Trio Crown", "", "informant") == ("informant", "trio_crown")
    assert sr._lookup_catalog_entry("完美拉格", "", "informant") == ("drink", "ambrosia_lager")
    ku, cu = sr._lookup_catalog_entry("Mysterious Unseen Crown", "+99 Chips", "informant")
    assert (ku, cu) == ("informant", None)
    sr._log_unknown_item(
        ShopItemSnapshot(
            slot_index=0,
            kind=ku,
            box=(0, 0, 10, 10),
            purchase_point=(5, 5),
            name="Mysterious Unseen Crown",
            rarity="Epic",
            description="+99 Chips",
            price=8,
            edition="cunning",
        )
    )
    rec = json.loads(log_p.read_text("utf-8").strip())
    assert (rec["kind"], rec["name"], rec["price"]) == ("informant", "Mysterious Unseen Crown", 8)

    src = PROJECT_ROOT / "src" / "maasp"
    hi = ("maasp.catalog", "maasp.host", "maasp.cli")
    rules = [
        ("platform", ("maasp.vision", "maasp.c3", "maasp.ariadne", "maasp.domains", *hi)),
        ("vision", ("maasp.ariadne", "maasp.domains", *hi)),
        ("c3", ("maasp.ariadne", "maasp.domains", *hi)),
        ("ariadne", ("maasp.domains", *hi)),
        ("domains/dailies", ("maasp.domains.minigames", "maasp.domains.combat", *hi)),
        (
            "domains/minigames/scarlet_gambit",
            ("maasp.domains.dailies", "maasp.domains.combat", "maasp.domains.minigames.coffeehouse", *hi),
        ),
    ]
    for sub, forb in rules:
        for pf in (src / sub).rglob("*.py"):
            for nd in ast.walk(ast.parse(pf.read_text("utf-8"))):
                mods = (
                    [a.name for a in nd.names]
                    if isinstance(nd, ast.Import)
                    else (
                        [nd.module] if isinstance(nd, ast.ImportFrom) and nd.level == 0 and nd.module else []
                    )
                )
                assert not any(m.startswith(forb) for m in mods if m == "maasp" or m.startswith("maasp.")), (
                    f"Boundary violation in {pf}"
                )
