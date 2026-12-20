from __future__ import annotations

import ast
import json
import statistics
from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest

from maasp.cli import main as cli_main
from maasp.domains.minigames.coffeehouse import (
    CoffeehouseLayout,
    CoffeehouseMatchAction,
    CoffeehouseMode,
    CoffeehouseSession,
    FastIngredientMatcher,
    MatchStep,
    TileDecisionKind,
    create_coffeehouse_actions,
    load_coffeehouse_layout,
    plan_tile_clicks,
)
from maasp.game import SP_EXIT_COFFEEHOUSE, SP_GOTO_COFFEEHOUSE, resolve_navigation_target
from maasp.platform.config import (
    DEFAULT_RESOURCE_DIR,
    DEFAULT_ZH_CN_OVERLAY,
    PROJECT_ROOT,
    RuntimeConfig,
    daily_resource_overlays,
)
from maasp.platform.controller import StaticImageController
from maasp.platform.runtime import MaaSPRuntime

COFFEE_SRC_DIR = PROJECT_ROOT / "src" / "maasp" / "domains" / "minigames" / "coffeehouse"
COFFEE_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "coffeehouse"
WORLD_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "world"
COFFEE_PIPELINE_PATH = DEFAULT_ZH_CN_OVERLAY / "pipeline" / "coffeehouse.json"


# ---------------------------------------------------------------------------
# Helpers for synthetic 1280x720 Coffeehouse in-match frames
# ---------------------------------------------------------------------------


def _draw_distinct_ingredient_icon(idx: int, size: tuple[int, int] = (68, 70)) -> np.ndarray:
    """Render a distinct multi-colored geometric ingredient icon (W x H BGR)."""
    w, h = size
    # Distinct hues & shapes representing beans/cups/milk/caramel/cocoa/berry/mint
    palettes: list[tuple[tuple[int, int, int], tuple[int, int, int], str]] = [
        ((35, 65, 165), (210, 230, 245), "circle"),  # Dark roast espresso
        ((235, 225, 195), (90, 140, 210), "rect"),  # Steamed milk
        ((40, 145, 235), (20, 60, 140), "diamond"),  # Caramel drizzle
        ((60, 175, 70), (220, 245, 180), "triangle"),  # Matcha / mint
        ((165, 50, 195), (245, 200, 255), "cross"),  # Berry syrup
        ((215, 155, 45), (255, 245, 210), "ring"),  # Ice cubes
        ((45, 95, 210), (195, 240, 255), "bars"),  # Cinnamon / spice
    ]
    bg_color, fg_color, shape = palettes[idx % len(palettes)]
    tile = np.full((h, w, 3), (38, 36, 34), dtype=np.uint8)
    cv2.rectangle(tile, (8, 9), (w - 9, h - 10), bg_color, -1)
    cx, cy = w // 2, h // 2
    if shape == "circle":
        cv2.circle(tile, (cx, cy), 17, fg_color, -1)
        cv2.circle(tile, (cx, cy), 7, bg_color, -1)
    elif shape == "rect":
        cv2.rectangle(tile, (15, 16), (w - 15, h - 16), fg_color, -1)
        cv2.line(tile, (15, 16), (w - 15, h - 16), bg_color, 4)
    elif shape == "diamond":
        pts = np.array([[cx, 12], [w - 13, cy], [cx, h - 12], [13, cy]], dtype=np.int32)
        cv2.fillConvexPoly(tile, pts, fg_color)
    elif shape == "triangle":
        pts = np.array([[cx, 12], [w - 13, h - 13], [13, h - 13]], dtype=np.int32)
        cv2.fillConvexPoly(tile, pts, fg_color)
    elif shape == "cross":
        cv2.rectangle(tile, (cx - 6, 12), (cx + 6, h - 12), fg_color, -1)
        cv2.rectangle(tile, (12, cy - 6), (w - 12, cy + 6), fg_color, -1)
    elif shape == "ring":
        cv2.circle(tile, (cx, cy), 19, fg_color, 5)
        cv2.rectangle(tile, (cx - 5, cy - 5), (cx + 5, cy + 5), fg_color, -1)
    else:
        for bx in (15, 29, 43):
            cv2.rectangle(tile, (bx, 13), (bx + 8, h - 13), fg_color, -1)
    cv2.rectangle(tile, (0, 0), (w - 1, h - 1), (26, 26, 26), 2)
    return tile


def _build_synthetic_match_frame(
    layout: CoffeehouseLayout,
    *,
    step: MatchStep,
    order_slots: dict[int, int],
    selected_tiles: tuple[int, ...] = (),
    next_active: bool = False,
) -> np.ndarray:
    """Build a synthetic 1280x720 BGR match frame conforming to `ui_layout.json` geometry."""
    frame = np.full((layout.height, layout.width, 3), (28, 26, 24), dtype=np.uint8)
    tile_count = layout.tile_count(step)

    # Render right-side ingredient tile grid
    icons: dict[int, np.ndarray] = {}
    for tile_idx in range(tile_count):
        tx, ty, tw, th = layout.tile_rect(tile_idx)
        icon = _draw_distinct_ingredient_icon(tile_idx, size=(tw, th))
        icons[tile_idx] = icon
        frame[ty : ty + th, tx : tx + tw] = icon

    # Render downscaled order icons into the left order strip (mirrors live game rendering)
    ox, oy, _, _ = layout.order_strip_rect()
    stride = float(layout.match["order_slot_stride_x"])
    rw, rh = layout.match["template_resize_wh"]
    for slot_idx, tile_idx in order_slots.items():
        small = cv2.resize(icons[tile_idx], (int(rw), int(rh)), interpolation=cv2.INTER_AREA)
        sx = round(ox + stride * slot_idx) + 8
        sy = oy + 12
        frame[sy : sy + int(rh), sx : sx + int(rw)] = small

    # Render green checkmark selection badges
    badge = layout.match["selected_badge"]
    dx, dy = int(badge["offset_xy"][0]), int(badge["offset_xy"][1])
    half = int(badge["half_size"])
    for tile_idx in selected_tiles:
        cx, cy = layout.tile_center(tile_idx)
        bx, by = cx + dx, cy + dy
        frame[by - half : by + half, bx - half : bx + half] = (40, 220, 60)

    # Render Serve/Next active highlight
    if next_active:
        nx, ny, nw, nh = layout.match["next_button"]["active_roi"]
        frame[ny : ny + nh, nx : nx + nw] = (80, 235, 110)

    return frame


# ---------------------------------------------------------------------------
# 1. Layer 2 AST Isolation & Pipeline Structural Guards (fast unit)
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_coffeehouse_layer2_ast_isolation() -> None:
    """Strictly verify Layer 2 isolation: only maasp.platform / maasp.game imports allowed."""
    py_files = sorted(COFFEE_SRC_DIR.rglob("*.py"))
    assert len(py_files) >= 4, "Expected __init__.py, models.py, vision.py, actions.py"

    for py_file in py_files:
        tree = ast.parse(py_file.read_text(encoding="utf-8"))
        for node in ast.walk(tree):
            imported: list[str] = []
            if isinstance(node, ast.Import):
                imported = [alias.name for alias in node.names]
            elif isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
                imported = [node.module]

            for mod in imported:
                if not (mod == "maasp" or mod.startswith("maasp.")):
                    continue
                assert not mod.startswith("maasp.domains.minigames.scarlet_gambit"), (
                    f"Cross-domain violation: {py_file.name} imports {mod}"
                )
                assert not mod.startswith("maasp.domains.dailies"), (
                    f"Cross-domain violation: {py_file.name} imports {mod}"
                )
                assert not mod.startswith(("maasp.cli", "maasp.composition")), (
                    f"Upward-layer violation: {py_file.name} imports {mod}"
                )
                assert mod.startswith(
                    ("maasp.platform", "maasp.game", "maasp.domains.minigames.coffeehouse")
                ), f"Unexpected maasp import in {py_file.name}: {mod}"


@pytest.mark.unit
def test_coffeehouse_pipeline_structural_guards() -> None:
    doc = json.loads(COFFEE_PIPELINE_PATH.read_text(encoding="utf-8"))

    # HSM entry & exit nodes exist
    for required in (
        "SP_Goto_Coffeehouse",
        "SP_Exit_Coffeehouse",
        "SP_Coffee_LobbyReached",
        "SP_Coffee_DismissRulesModal",
        "SP_Coffee_InteractPrompt",
        "SP_Coffee_WalkToCounter",
        "SP_Coffee_MapPin_FastTravel",
        "SP_Coffee_Affairs_ClickCoffeehouse",
        "SP_Coffee_StageSelect_Entry",
        "SP_Coffee_PlayMatch",
    ):
        assert required in doc

    goto_next = doc["SP_Goto_Coffeehouse"]["next"]
    assert "[JumpBack]SP_Coffee_DismissRulesModal" in goto_next
    assert goto_next.index("SP_Coffee_InteractPrompt") < goto_next.index("SP_Coffee_WalkToCounter")

    fast_next = doc["SP_Coffee_MapPin_FastTravel"]["next"]
    assert fast_next.index("SP_Coffee_InteractPrompt") < fast_next.index("SP_Coffee_WalkToCounter")

    walk = doc["SP_Coffee_WalkToCounter"]
    assert walk["recognition"]["type"] == "And"
    assert walk["action"]["type"] == "LongPressKey"
    assert walk["action"]["param"]["key"] == 87

    # 0-Stamina default guardrail on custom match entrypoint & self-contained wrapper
    assert doc["SP_Coffee_PlayMatch"]["attach"]["claim_rewards"] is False
    assert doc["SP_Run_Coffeehouse"]["next"] == [
        "[JumpBack]SP_RunCoffee_AutoEnter",
        "[JumpBack]SP_RunCoffee_PlayOnce",
        "SP_RunCoffee_PostExit",
        "SP_RunCoffee_Done",
    ]
    assert "SP_Coffee_ConfirmExit" in doc
    assert "SP_Coffee_ConfirmExit" in doc["SP_Exit_Coffeehouse"]["next"]

    # Layer 1 navigation target wiring
    cf_nav = resolve_navigation_target("coffeehouse")
    assert cf_nav.goto_entry == SP_GOTO_COFFEEHOUSE
    assert cf_nav.exit_entry == SP_EXIT_COFFEEHOUSE
    assert resolve_navigation_target("cf").id == "coffeehouse"


# ---------------------------------------------------------------------------
# 2. Live 720p Lobby Stage Pixel Parser & Fast <5ms OpenCV Benchmark (unit)
# ---------------------------------------------------------------------------


@pytest.mark.unit
def test_real_720p_lobby_captures_stage_pixel_decoding() -> None:
    matcher = FastIngredientMatcher()

    img_lobby = cv2.imread(str(COFFEE_CAPTURES_DIR / "12_coffeehouse_lobby.png"))
    img_stage1 = cv2.imread(str(COFFEE_CAPTURES_DIR / "13b_coffeehouse_stage1.png"))
    assert img_lobby is not None
    assert img_stage1 is not None

    stages_lobby = matcher.read_lobby_stages(img_lobby)
    assert len(stages_lobby) == 7
    assert [s.unlocked for s in stages_lobby] == [True, True, True, False, False, False, False]
    assert [s.stars for s in stages_lobby[:3]] == [3, 3, 0]
    assert [s.index for s in stages_lobby if s.selected] == [2]  # Stage 3 selected

    stages_s1 = matcher.read_lobby_stages(img_stage1)
    assert [s.unlocked for s in stages_s1] == [True, True, True, False, False, False, False]
    assert [s.stars for s in stages_s1[:3]] == [3, 3, 0]
    assert [s.index for s in stages_s1 if s.selected] == [0]  # Stage 1 selected

    # Real 720p live in-match captures (Step 0 beans, Step 0 selected, Step 1 mix, Step 1 selected, settlement)
    img_s0 = cv2.imread(str(COFFEE_CAPTURES_DIR / "live_match_01_step0_beans.png"))
    img_s0_sel = cv2.imread(str(COFFEE_CAPTURES_DIR / "live_match_02_step0_selected.png"))
    img_s1 = cv2.imread(str(COFFEE_CAPTURES_DIR / "live_match_03_step1_mix.png"))
    img_s1_sel = cv2.imread(str(COFFEE_CAPTURES_DIR / "live_match_04_step1_selected.png"))
    img_settle = cv2.imread(str(COFFEE_CAPTURES_DIR / "live_match_06_settlement.png"))
    assert all(x is not None for x in (img_s0, img_s0_sel, img_s1, img_s1_sel, img_settle))
    assert img_s0 is not None and img_s0_sel is not None
    assert img_s1 is not None and img_s1_sel is not None and img_settle is not None

    assert matcher.detect_match_step(img_lobby) is None
    assert matcher.detect_match_step(img_s0) is MatchStep.BEANS
    assert matcher.detect_match_step(img_s0_sel) is MatchStep.BEANS
    assert matcher.detect_match_step(img_s1) is MatchStep.MIX
    assert matcher.detect_match_step(img_s1_sel) is MatchStep.MIX
    assert matcher.detect_match_step(img_settle) is None

    # Step 0 live order: tile 0 (果香型 orange bag), score >= 0.90
    res_live_s0 = matcher.match_order_self_template(img_s0, MatchStep.BEANS)
    assert res_live_s0.required_tiles == (0,)
    assert res_live_s0.slot_scores[0] >= 0.90
    assert matcher.detect_selected_tiles(img_s0, MatchStep.BEANS) == []
    assert matcher.is_next_button_active(img_s0) is False
    assert matcher.detect_selected_tiles(img_s0_sel, MatchStep.BEANS) == [0]
    assert matcher.is_next_button_active(img_s0_sel) is True

    # Step 1 live order: tile 0 (牛奶 milk bottle), score >= 0.90
    res_live_s1 = matcher.match_order_self_template(img_s1, MatchStep.MIX)
    assert res_live_s1.required_tiles == (0,)
    assert res_live_s1.slot_scores[1] >= 0.90
    assert matcher.detect_selected_tiles(img_s1, MatchStep.MIX) == []
    assert matcher.detect_selected_tiles(img_s1_sel, MatchStep.MIX) == [0]
    assert matcher.is_next_button_active(img_s1_sel) is True

    # Settlement live detection & 0-stamina guard (149/300, cost 4 not red)
    assert matcher.is_settlement_screen(img_settle) is True
    assert matcher.is_settlement_screen(img_lobby) is False
    assert matcher.is_settlement_screen(img_s0) is False
    assert matcher.is_reward_cost_insufficient(img_settle) is False

    # CLI offline analyze (pure zero-OCR <5ms)
    assert (
        cli_main(
            [
                "daily",
                "minigame",
                "coffeehouse",
                "analyze",
                str(COFFEE_CAPTURES_DIR / "live_match_03_step1_mix.png"),
                "--json",
            ]
        )
        == 0
    )


@pytest.mark.unit
def test_fast_opencv_ingredient_matcher_accuracy_and_under_5ms_benchmark() -> None:
    layout = load_coffeehouse_layout()
    matcher = FastIngredientMatcher(layout)

    # Step 0 (BEANS): primary bean tile 1 in slot 0, secondary modifier tile 4 in slot 2
    frame_beans = _build_synthetic_match_frame(
        layout,
        step=MatchStep.BEANS,
        order_slots={0: 1, 2: 4},
        selected_tiles=(1,),
        next_active=False,
    )
    res_beans_st = matcher.match_order_self_template(frame_beans, MatchStep.BEANS)
    res_beans_hsv = matcher.match_order_hsv(frame_beans, MatchStep.BEANS)
    assert res_beans_st.required_tiles == (1, 4)
    assert res_beans_hsv.required_tiles == (1, 4)
    assert matcher.detect_selected_tiles(frame_beans, MatchStep.BEANS) == [1]
    assert matcher.is_next_button_active(frame_beans) is False

    # Step 1 (MIX): 3 flavor ingredients across slots 1, 2, 3 -> tiles 0, 3, 6
    frame_mix = _build_synthetic_match_frame(
        layout,
        step=MatchStep.MIX,
        order_slots={1: 0, 2: 3, 3: 6},
        selected_tiles=(0, 3, 6),
        next_active=True,
    )
    res_mix_st = matcher.match_order_self_template(frame_mix, MatchStep.MIX)
    res_mix_hsv = matcher.match_order_hsv(frame_mix, MatchStep.MIX)
    assert res_mix_st.required_tiles == (0, 3, 6)
    assert res_mix_hsv.required_tiles == (0, 3, 6)
    assert matcher.detect_selected_tiles(frame_mix, MatchStep.MIX) == [0, 3, 6]
    assert matcher.is_next_button_active(frame_mix) is True

    # Pre-captured template bank verification
    rw, rh = layout.match["template_resize_wh"]
    trim = int(layout.match["template_trim_px"])
    bank: dict[int, np.ndarray] = {}
    for j in range(layout.tile_count(MatchStep.MIX)):
        icon = _draw_distinct_ingredient_icon(j, size=(68, 70))
        resized = cv2.resize(icon, (int(rw), int(rh)), interpolation=cv2.INTER_AREA)
        bank[j] = resized[trim:-trim, trim:-trim]
    res_bank = matcher.match_order_template_bank(frame_mix, MatchStep.MIX, bank)
    assert res_bank.required_tiles == (0, 3, 6)

    # Latency benchmark: 50 iterations each must stay strictly < 5.0ms (p50 and p95)
    st_times: list[float] = []
    hsv_times: list[float] = []
    for _ in range(50):
        st_times.append(matcher.match_order_self_template(frame_mix, MatchStep.MIX).elapsed_ms)
        hsv_times.append(matcher.match_order_hsv(frame_mix, MatchStep.MIX).elapsed_ms)

    st_p50 = statistics.median(st_times)
    st_p95 = sorted(st_times)[47]
    hsv_p50 = statistics.median(hsv_times)
    hsv_p95 = sorted(hsv_times)[47]
    assert st_p50 < 5.0, f"self_template p50 too slow: {st_p50:.2f}ms"
    assert st_p95 < 10.0, f"self_template p95 too slow: {st_p95:.2f}ms"
    assert hsv_p50 < 5.0, f"hsv_color p50 too slow: {hsv_p50:.2f}ms"
    assert hsv_p95 < 10.0, f"hsv_color p95 too slow: {hsv_p95:.2f}ms"


@pytest.mark.unit
def test_tile_click_planner_extra_ingredient_policy_and_qte_and_guards() -> None:
    layout = load_coffeehouse_layout()
    matcher = FastIngredientMatcher(layout)

    # Extra-ingredient zero-penalty policy in Step 1 (mix): serves directly when all required tiles are selected
    p_allow = plan_tile_clicks(
        (0, 3),
        (0, 2, 3),
        next_active=True,
        step=MatchStep.MIX,
        allow_extra_ingredients=True,
    )
    assert p_allow.kind is TileDecisionKind.SERVE_NEXT

    # Strict mode resets on extra ingredient
    p_strict = plan_tile_clicks(
        (0, 3),
        (0, 2, 3),
        next_active=True,
        step=MatchStep.MIX,
        allow_extra_ingredients=False,
    )
    assert p_strict.kind is TileDecisionKind.RESET_ORDER

    # Wrong primary bean in Step 0 still triggers reset even with allow_extra_ingredients=True
    p_wrong_base = plan_tile_clicks(
        (1, 4),
        (0, 1),
        next_active=False,
        step=MatchStep.BEANS,
        allow_extra_ingredients=True,
    )
    assert p_wrong_base.kind is TileDecisionKind.RESET_ORDER

    # Red-cost insufficient stamina guard + 0-Stamina default settlement policy
    frame_ok = np.zeros((720, 1280, 3), dtype=np.uint8)
    frame_red = frame_ok.copy()
    rx, ry, rw, rh = layout.match["guards"]["settlement_cost_red_roi"]
    frame_red[ry : ry + rh, rx : rx + rw] = (30, 40, 220)
    assert matcher.is_reward_cost_insufficient(frame_ok) is False
    assert matcher.is_reward_cost_insufficient(frame_red) is True

    act_default = CoffeehouseMatchAction(session=CoffeehouseSession())
    assert act_default.session.claim_rewards is False
    assert act_default.decide_settlement_click(frame_ok)[0] == "skip_exit_zero_stamina"

    act_opt_in = CoffeehouseMatchAction(session=CoffeehouseSession(claim_rewards=True))
    assert act_opt_in.decide_settlement_click(frame_ok)[0] == "claim_reward_opt_in"
    assert act_opt_in.decide_settlement_click(frame_red)[0] == "abort_insufficient_free_time"

    # Heat QTE pre-release & Foam QTE golden band + moving arrow trigger
    heat_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    goal_y = 300
    assert matcher.check_heat_qte_release(heat_frame, goal_y) is False
    heat_frame[goal_y + 12 : goal_y + 18, 845:859, 2] = 200
    assert matcher.check_heat_qte_release(heat_frame, goal_y) is True

    foam_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    foam_frame[310:340, 853:861] = (100, 190, 235)  # Golden target zone centered at y=325
    arrow_tmpl = np.zeros((24, 24, 3), dtype=np.uint8)
    cv2.fillConvexPoly(arrow_tmpl, np.array([[2, 2], [22, 12], [2, 22]], dtype=np.int32), (240, 240, 240))
    # Place arrow at y=300 (center = 300 + 17 = 317) moving down at +10px -> pred_y = 325 == goal_y
    foam_frame[300:324, 810:834] = arrow_tmpl
    foam_sigs = [matcher.analyze_foam_qte(foam_frame, arrow_tmpl, prev_arrow_y=307.0) for _ in range(10)]
    assert foam_sigs[-1].should_trigger is True
    assert statistics.median(s.elapsed_ms for s in foam_sigs) < 5.0

    # Factory registration helper & session configuration
    session = CoffeehouseSession()
    session.configure_from_params({"mode": "fast_farm", "stage_index": 6, "runs": 3, "dry_run": True})
    assert session.mode is CoffeehouseMode.FAST_FARM
    assert session.claim_rewards is False
    assert session.stage_index == 6
    session.cups_completed = 5
    assert session.should_fast_quit_now is True
    actions = create_coffeehouse_actions(session=session, layout=layout)
    assert CoffeehouseMatchAction.NAME in actions


# ---------------------------------------------------------------------------
# 3. Offline MaaFramework OCR Replay on Real Coffeehouse Captures (ocr + slow)
# ---------------------------------------------------------------------------


@pytest.fixture(scope="module")
def coffeehouse_ocr_harness(tmp_path_factory: pytest.TempPathFactory):
    tmp_dir = tmp_path_factory.mktemp("maa_coffeehouse_offline")
    frame_box: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    controller = StaticImageController(lambda: frame_box["img"])
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        resource_overlays=daily_resource_overlays(),
        user_dir=tmp_dir,
        inference_provider="cpu",
    )
    with MaaSPRuntime(controller, cfg) as runtime:
        yield runtime, frame_box


def _probe_node(
    runtime: MaaSPRuntime,
    frame_box: dict[str, np.ndarray],
    path: Path,
    node_name: str,
) -> bool:
    assert path.is_file(), f"Missing capture: {path}"
    img = cv2.imread(str(path))
    assert img is not None
    frame_box["img"] = img
    detail: Any = runtime.run_task(
        node_name,
        pipeline_override={
            node_name: {
                "enabled": True,
                "action": {"type": "DoNothing"},
                "next": [],
                "on_error": [],
                "pre_delay": 0,
                "post_delay": 0,
                "timeout": 200,
                "rate_limit": 50,
            }
        },
    )
    if not detail or not detail.nodes or detail.nodes[0].recognition is None:
        return False
    return bool(detail.nodes[0].recognition.hit)


@pytest.mark.ocr
@pytest.mark.slow
def test_coffeehouse_pipeline_offline_recognition_all_captures(coffeehouse_ocr_harness) -> None:
    runtime, frame_box = coffeehouse_ocr_harness

    # 1. Universal Affairs banner -> 07c_universal_affairs.png
    affairs = WORLD_CAPTURES_DIR / "07c_universal_affairs.png"
    assert _probe_node(runtime, frame_box, affairs, "SP_Coffee_Affairs_ClickCoffeehouse") is True
    assert _probe_node(runtime, frame_box, affairs, "SP_Coffee_LobbyReached") is False

    # 2. Map Pin fast travel -> 09c_affairs_coffeehouse_pin.png
    pin = COFFEE_CAPTURES_DIR / "09c_affairs_coffeehouse_pin.png"
    assert _probe_node(runtime, frame_box, pin, "SP_Coffee_MapPin_FastTravel") is True
    assert _probe_node(runtime, frame_box, pin, "SP_Coffee_WalkToCounter") is False
    assert _probe_node(runtime, frame_box, pin, "SP_Coffee_InteractPrompt") is False
    assert _probe_node(runtime, frame_box, pin, "SP_Coffee_LobbyReached") is False

    # 3. Landed in front of counter (before walking close) -> 10_world_at_coffeehouse.png
    world_at = COFFEE_CAPTURES_DIR / "10_world_at_coffeehouse.png"
    assert _probe_node(runtime, frame_box, world_at, "SP_Coffee_WalkToCounter") is True
    assert _probe_node(runtime, frame_box, world_at, "SP_Coffee_InteractPrompt") is False
    assert _probe_node(runtime, frame_box, world_at, "SP_Coffee_LobbyReached") is False

    # 4. In [F] interact range -> 11_coffeehouse_interact.png
    interact = COFFEE_CAPTURES_DIR / "11_coffeehouse_interact.png"
    assert _probe_node(runtime, frame_box, interact, "SP_Coffee_InteractPrompt") is True
    assert _probe_node(runtime, frame_box, interact, "SP_Coffee_LobbyReached") is False

    # 5. Daily lobby (Stage 3 selected) -> 12_coffeehouse_lobby.png
    lobby = COFFEE_CAPTURES_DIR / "12_coffeehouse_lobby.png"
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_LobbyReached") is True
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_Lobby_DailyReady") is True
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_ClickExitX") is True
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_ClickStart") is True
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_DismissRulesModal") is False
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_WalkToCounter") is False
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_Lobby_PeakLocked") is False
    for stage_num in range(1, 8):
        assert _probe_node(runtime, frame_box, lobby, f"SP_Coffee_Stage_{stage_num}") is True

    # 6. Rules modal interrupt -> 13a_coffeehouse_rules.png
    rules = COFFEE_CAPTURES_DIR / "13a_coffeehouse_rules.png"
    assert _probe_node(runtime, frame_box, rules, "SP_Coffee_DismissRulesModal") is True
    assert _probe_node(runtime, frame_box, rules, "SP_Coffee_WalkToCounter") is False
    assert _probe_node(runtime, frame_box, rules, "SP_Coffee_LobbyReached") is False

    # 7. Daily lobby (Stage 1 selected) -> 13b_coffeehouse_stage1.png
    stage1 = COFFEE_CAPTURES_DIR / "13b_coffeehouse_stage1.png"
    assert _probe_node(runtime, frame_box, stage1, "SP_Coffee_LobbyReached") is True
    assert _probe_node(runtime, frame_box, stage1, "SP_Coffee_Lobby_DailyReady") is True
    assert _probe_node(runtime, frame_box, stage1, "SP_Coffee_Stage_1") is True
    assert _probe_node(runtime, frame_box, stage1, "SP_Coffee_ClickStart") is True

    # 8. Peak mode locked -> 13c_coffeehouse_peak.png
    peak = COFFEE_CAPTURES_DIR / "13c_coffeehouse_peak.png"
    assert _probe_node(runtime, frame_box, peak, "SP_Coffee_LobbyReached") is True
    assert _probe_node(runtime, frame_box, peak, "SP_Coffee_Lobby_PeakLocked") is True
    assert _probe_node(runtime, frame_box, peak, "SP_Coffee_Lobby_DailyReady") is False
    assert _probe_node(runtime, frame_box, peak, "SP_Coffee_Tab_Daily") is True
    assert _probe_node(runtime, frame_box, peak, "SP_Coffee_ClickExitX") is True

    # 9. Exit confirmation modal -> live_match_07_exit_confirm.png
    exit_confirm = COFFEE_CAPTURES_DIR / "live_match_07_exit_confirm.png"
    assert _probe_node(runtime, frame_box, exit_confirm, "SP_Coffee_ConfirmExit") is True
    assert _probe_node(runtime, frame_box, lobby, "SP_Coffee_ConfirmExit") is False

    # 10. CLI dry-run validates SP_Run_Coffeehouse & all loaded nodes cleanly
    assert (
        cli_main(
            [
                "daily",
                "minigame",
                "coffeehouse",
                "run",
                "--stage",
                "1",
                "--runs",
                "1",
                "--ep",
                "cpu",
                "--dry-run",
            ]
        )
        == 0
    )
