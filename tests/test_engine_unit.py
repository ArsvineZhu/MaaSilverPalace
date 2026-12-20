from __future__ import annotations

import ast
import json
from pathlib import Path
from typing import Any, ClassVar

import cv2
import pytest

from maasp.composition import register_components
from maasp.domains.minigames.scarlet_gambit.models import GameState
from maasp.domains.minigames.scarlet_gambit.recognizers.board import BoardReaderRecognition
from maasp.domains.minigames.scarlet_gambit.recognizers.layout import (
    compact_ocr_text,
    load_character_specs,
    load_ui_layout,
    match_character_from_texts,
    normalize_ocr_text,
    resolve_character_spec,
)
from maasp.domains.minigames.scarlet_gambit.session import RunSession
from maasp.domains.minigames.scarlet_gambit.solver import WaxSeal
from maasp.platform.config import DEFAULT_RESOURCE_DIR, PROJECT_ROOT
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker, summarize_timings_ms

pytestmark = pytest.mark.unit

CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures"


def test_ui_layout_loads_all_states_and_bilingual_anchors() -> None:
    layout = load_ui_layout(DEFAULT_RESOURCE_DIR)
    assert layout.width == 1280
    assert layout.height == 720
    assert "en_us" in layout.ocr_anchors
    assert "zh_cn" in layout.ocr_anchors
    assert len(layout.shop_slots) == 4
    assert len(layout.informant_slot_points("board")) >= 6
    assert layout.difficulty_point(1) == (105, 118)
    assert layout.difficulty_point(5) == (105, 414)
    assert layout.wax_seal_point(0, total_seals=1) == (1071, 178)
    assert layout.wax_seal_point(0, total_seals=2) == (1038, 178)
    assert layout.wax_seal_point(1, total_seals=2) == (1104, 178)
    assert layout.wax_seal_use_point(0, total_seals=2) == (1038, 267)
    assert layout.state_hit_box(GameState.TUTORIAL_MODAL) == (534, 655, 212, 37)
    assert GameState.CURIO_EXCHANGE_TUTORIAL is GameState.TUTORIAL_MODAL


def test_bilingual_ocr_normalization_and_matching() -> None:
    layout = load_ui_layout(DEFAULT_RESOURCE_DIR)

    # NFKD diacritic folding + whitespace collapse (ppocr_v6/small resilience)
    assert normalize_ocr_text("Ġain   +10  Integrity") == "gain +10 integrity"
    assert compact_ocr_text("Skip and Exit") == "skipandexit"

    # English (spaced & spaceless)
    assert layout.match_state_anchor(GameState.REWARD_CLAIM, "state_bottom_bar", "SkipandExit")
    assert layout.match_state_anchor(GameState.TABLE_SERVICE_SHOP, "state_bottom_bar", "Reroll NextRound")
    assert layout.match_state_anchor(
        GameState.TUTORIAL_MODAL, "state_tutorial_header", "ambit-Curio Exchange"
    )
    assert layout.parse_purchase_price("9Purchase") == 9
    assert layout.parse_difficulty(["Difficulty IV"]) == 4
    assert layout.parse_difficulty(["Difficulty l"]) == 1
    assert layout.match_rarity("Common") == "Common"
    assert layout.detect_edition("Fear: +50 Chips") == "fear"
    assert layout.detect_edition("Delight: 1.5x Integrity") == "delight"

    # Simplified Chinese (zh_cn — live-verified anchors from #66/#68)
    assert layout.match_state_anchor(GameState.LOBBY, "state_top_left", "红藤秘弈")
    assert layout.match_state_anchor(GameState.LOBBY, "state_bottom_bar", "开始挑战")
    assert layout.match_state_anchor(GameState.LEVEL_SELECT, "state_bottom_bar", "开始竞秘")
    assert layout.match_state_anchor(GameState.SCARLET_FINALE_PROMPT, "state_bottom_bar", "红藤尽头")
    assert layout.match_state_anchor(GameState.TABLE_SERVICE_SHOP, "state_bottom_bar", "更换 下一回合")
    assert layout.match_state_anchor(GameState.REWARD_CLAIM, "state_bottom_bar", "跳过并退出")
    assert layout.match_state_anchor(GameState.PAUSED_MODAL, "state_pause_col", "暂时离开 终止并结算")
    assert layout.parse_purchase_price("12 购买") == 12
    assert layout.parse_difficulty(["难度 VI"]) == 6
    assert layout.parse_difficulty(["难度 5"]) == 5
    assert layout.match_rarity("普通") == "Common"
    assert layout.match_rarity("罕见") == "Rare"
    assert layout.match_rarity("稀有") == "Epic"
    assert layout.match_rarity("至高") == "Legendary"
    assert layout.detect_edition("恐惧：+50传闻") == "fear"
    assert layout.detect_edition("狡猾：+10可信度") == "cunning"
    assert layout.detect_edition("愉悦：×1.5可信度") == "delight"


def test_character_resolution_and_passive_fallback() -> None:
    chars = load_character_specs(DEFAULT_RESOURCE_DIR)
    assert len(chars) == 6

    assert resolve_character_spec(1, chars)["id"] == "01_red_rose"  # type: ignore[index]
    assert resolve_character_spec("5", chars)["id"] == "05_argos"  # type: ignore[index]
    assert resolve_character_spec("02_alf", chars)["id"] == "02_alf"  # type: ignore[index]
    assert resolve_character_spec("阿芙", chars)["id"] == "02_alf"  # type: ignore[index]
    assert resolve_character_spec("auto", chars) is None

    # Bright background on 41_char02_lobby.png obscures "02 Alf" title, passive text uniquely identifies Alf
    matched = match_character_from_texts(
        ["Increases the max number of", "ecruitable Informants by"],
        chars,
    )
    assert matched is not None
    assert matched["id"] == "02_alf"


def test_argos_10_card_hand_segmentation_and_template_recognition() -> None:
    img52 = cv2.imread(str(CAPTURES_DIR / "52_char05_argos_r1_board_10cards.png"))
    assert img52 is not None

    reader = BoardReaderRecognition()
    layout = reader.layout

    # Both explicit expected_count=10 (from OCR 10/10 badge) and purely visual estimation return 10 cards
    slots_explicit = reader.detect_hand_slots(img52, expected_count=10, layout=layout)
    slots_visual = reader.detect_hand_slots(img52, expected_count=None, layout=layout)
    assert len(slots_explicit) == 10
    assert len(slots_visual) == 10

    expected_cards = [
        ("A", "moon"),
        ("K", "snowflake"),
        ("10", "moon"),
        ("6", "moon"),
        ("5", "moon"),
        ("5", "rose"),
        ("4", "feather"),
        ("2", "moon"),
        ("2", "rose"),
        ("2", "snowflake"),
    ]
    got_cards: list[tuple[str | None, str | None]] = []
    for slot in slots_explicit:
        crop = reader.normalize_card_crop(img52, slot, layout=layout)
        rank, conf = reader.recognize_rank(crop, context=None)
        suit, insignia, _ = reader.classify_suit_and_insignia(crop, exposed_w=slot[2], layout=layout)
        assert conf >= 0.80
        assert insignia == "none"
        got_cards.append((rank, suit))

    assert got_cards == expected_cards


def test_session_finale_policy_and_init_configuration() -> None:
    assert RunSession(finale_mode="tally", claim_rewards=True).should_enter_scarlet_finale is False
    assert RunSession(finale_mode="finale", claim_rewards=False).should_enter_scarlet_finale is True
    assert RunSession(finale_mode="auto", claim_rewards=False).should_enter_scarlet_finale is False
    assert RunSession(finale_mode="auto", claim_rewards=True).should_enter_scarlet_finale is True

    session = RunSession()
    session.completed_runs = 3
    session.configure_from_params(
        {
            "difficulty": 5,
            "character": "05_argos",
            "runs": 2,
            "finale_mode": "finale",
            "claim_rewards": True,
            "reorder_informants": True,
        }
    )
    assert session.completed_runs == 0
    assert session.difficulty == 5
    assert session.character_id == "05_argos"
    assert session.target_runs == 2
    assert session.finale_mode == "finale"
    assert session.claim_rewards is True
    assert session.enable_informant_reorder is True

    session.reset_for_new_run()
    assert session.run_ctx.total_rounds == 12
    assert session.run_ctx.max_informants == 4  # Argos passive: -1 Informant slot

    session.run_ctx.wax_seals = [
        WaxSeal(name="Empowerment", slot_index=0),
        WaxSeal(name="Ascension", slot_index=1),
    ]
    session.record_wax_seal_use(0)
    assert [s.name for s in session.run_ctx.wax_seals] == ["Ascension"]
    assert session.run_ctx.wax_seals[0].slot_index == 0


def test_telemetry_and_stuck_state_tracker(tmp_path: Path) -> None:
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
    assert data["total_nodes"] == 1
    assert data["unknown_state_retries"] == 1
    assert data["stuck_recoveries"] == 1
    assert data["state_counts"] == {"lobby": 1, "match_board": 1}
    assert data["timings"]["solver_ms"]["p50_ms"] == 4.2
    assert summarize_timings_ms([])["count"] == 0

    summary = tel.format_console_summary()
    assert "state_classify_ms" in summary
    assert "solver_ms" in summary

    out = tel.save_json(tmp_path / "telemetry.json")
    loaded = json.loads(out.read_text(encoding="utf-8"))
    assert loaded["total_nodes"] == 1

    tracker = StuckStateTracker(warn_threshold=3, max_repeats=6, max_unknown_retries=5)
    fp = b"same-frame"
    assert tracker.observe("match_board", fp).status == "ok"
    assert tracker.observe("match_board", fp).status == "ok"
    assert tracker.observe("match_board", fp).status == "recover"
    assert tracker.observe("match_board", fp).status == "ok"
    assert tracker.observe("match_board", fp).status == "recover"
    assert tracker.observe("match_board", fp).status == "abort"

    tracker.reset()
    # Unknown retries recover at 3 and abort at 5
    statuses = [tracker.observe("unknown", b"").status for _ in range(5)]
    assert statuses == ["ok", "ok", "recover", "ok", "abort"]


def test_register_components_works_with_duck_typed_agent_server() -> None:
    class FakeAgentServer:
        recognizers: ClassVar[dict[str, Any]] = {}
        actions: ClassVar[dict[str, Any]] = {}

        @classmethod
        def register_custom_recognition(cls, name: str, recognition: Any) -> bool:
            cls.recognizers[name] = recognition
            return True

        @classmethod
        def register_custom_action(cls, name: str, action: Any) -> bool:
            cls.actions[name] = action
            return True

    recos, acts = register_components(FakeAgentServer, session=RunSession())
    assert set(recos.keys()) == {"SGStateClassifier", "SGBoardReader", "SGShopReader"}
    assert set(acts.keys()) == {
        "SGCardAction",
        "SGShopAction",
        "SGNavigationAction",
        "SP_CloseGamePC",
        "SP_Coffee_MatchLoop",
        "SP_StaminaCombatRun",
    }
    assert set(FakeAgentServer.recognizers.keys()) == set(recos.keys())
    assert set(FakeAgentServer.actions.keys()) == set(acts.keys())


def test_pi_v2_interface_json_and_agent_entrypoint_structure() -> None:
    iface_path = PROJECT_ROOT / "assets" / "interface.json"
    agent_path = PROJECT_ROOT / "agent" / "main.py"
    assert iface_path.is_file()
    assert agent_path.is_file()

    doc = json.loads(iface_path.read_text(encoding="utf-8"))
    assert doc["interface_version"] == 2
    controllers = {c["name"]: c for c in doc["controller"]}
    assert "Win32-Background" in controllers
    assert controllers["Win32-Background"]["win32"]["mouse"] == "SendMessageWithCursorPos"
    assert controllers["Win32-Background"]["win32"]["screencap"] == "FramePool"

    tasks = {t["name"]: t for t in doc["task"]}
    assert "ScarletGambit" in tasks
    sg_task = tasks["ScarletGambit"]
    assert sg_task["entry"] == "SP_Run_ScarletGambit"
    for opt in (
        "SG_AutoNavigate",
        "SG_Difficulty",
        "SG_Character",
        "SG_Runs",
        "SG_FinaleMode",
        "SG_ClaimRewards",
        "SG_ReorderInformants",
    ):
        assert opt in sg_task["option"]
        assert opt in doc["option"]

    # Default claim_rewards MUST be 0-Free-Time skip and AutoNavigate defaults to auto_enter_exit
    assert doc["option"]["SG_AutoNavigate"]["default_case"] == "auto_enter_exit"
    assert doc["option"]["SG_ClaimRewards"]["default_case"] == "skip"


def test_shop_reader_catalog_lookup_and_unknown_item_logger(tmp_path: Path) -> None:
    from maasp.domains.minigames.scarlet_gambit.models import ShopItemSnapshot
    from maasp.domains.minigames.scarlet_gambit.recognizers.shop import ShopReaderRecognition

    log_path = tmp_path / "unknown_items.jsonl"
    reader = ShopReaderRecognition(unknown_items_log_path=log_path)

    # Known items resolve cleanly across EN and ZH via CatalogRegistry
    kind_en, cid_en = reader._lookup_catalog_entry("Trio Crown", "", "informant")
    assert (kind_en, cid_en) == ("informant", "trio_crown")
    kind_zh, cid_zh = reader._lookup_catalog_entry("完美拉格", "", "informant")
    assert (kind_zh, cid_zh) == ("drink", "ambrosia_lager")

    # Unseen item logs schema-compatible JSONL record via UnknownItemLogger
    kind_u, cid_u = reader._lookup_catalog_entry("Mysterious Unseen Crown", "+99 Chips", "informant")
    assert kind_u == "informant"
    assert cid_u is None
    reader._log_unknown_item(
        ShopItemSnapshot(
            slot_index=0,
            kind=kind_u,
            box=(0, 0, 10, 10),
            purchase_point=(5, 5),
            name="Mysterious Unseen Crown",
            rarity="Epic",
            description="+99 Chips",
            price=8,
            edition="cunning",
        )
    )
    assert log_path.is_file()
    lines = log_path.read_text(encoding="utf-8").strip().splitlines()
    assert len(lines) == 1
    rec = json.loads(lines[0])
    assert rec["kind"] == "informant"
    assert rec["name"] == "Mysterious Unseen Crown"
    assert rec["price"] == 8


def test_four_layer_downward_only_import_boundaries() -> None:
    """Enforce Layer 3 -> Layer 2 -> Layer 1 -> Layer 0 and zero sibling domain coupling."""
    src_root = PROJECT_ROOT / "src" / "maasp"

    def imported_maasp_modules(py_file: Path) -> set[str]:
        tree = ast.parse(py_file.read_text(encoding="utf-8"))
        mods: set[str] = set()
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                for alias in node.names:
                    if alias.name == "maasp" or alias.name.startswith("maasp."):
                        mods.add(alias.name)
            elif (
                isinstance(node, ast.ImportFrom)
                and node.level == 0
                and node.module
                and (node.module == "maasp" or node.module.startswith("maasp."))
            ):
                mods.add(node.module)
        return mods

    # Layer 0 (platform/) must never import Layer 1, Layer 2, or Layer 3
    for py_file in (src_root / "platform").rglob("*.py"):
        for mod in imported_maasp_modules(py_file):
            assert not mod.startswith(("maasp.game", "maasp.domains", "maasp.cli", "maasp.composition")), (
                f"Layer 0 violation: {py_file} imports {mod}"
            )

    # Layer 1 (game/) must never import Layer 2 or Layer 3
    for py_file in (src_root / "game").rglob("*.py"):
        for mod in imported_maasp_modules(py_file):
            assert not mod.startswith(("maasp.domains", "maasp.cli", "maasp.composition")), (
                f"Layer 1 violation: {py_file} imports {mod}"
            )

    # Layer 2 sibling isolation: dailies <-> minigames must never import each other
    for py_file in (src_root / "domains" / "dailies").rglob("*.py"):
        for mod in imported_maasp_modules(py_file):
            assert not mod.startswith(("maasp.domains.minigames", "maasp.cli", "maasp.composition")), (
                f"Layer 2 dailies violation: {py_file} imports {mod}"
            )

    for py_file in (src_root / "domains" / "minigames" / "scarlet_gambit").rglob("*.py"):
        for mod in imported_maasp_modules(py_file):
            assert not mod.startswith(("maasp.domains.dailies", "maasp.cli", "maasp.composition")), (
                f"Layer 2 scarlet_gambit violation: {py_file} imports {mod}"
            )
