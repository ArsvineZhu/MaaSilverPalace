from __future__ import annotations

import ast
import json
import statistics
from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest

from maasp.ariadne import SP_EXIT_COFFEEHOUSE, SP_GOTO_COFFEEHOUSE, resolve_navigation_target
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
from maasp.platform.config import (
    DEFAULT_RESOURCE_DIR,
    PROJECT_ROOT,
    RuntimeConfig,
    daily_resource_overlays,
)
from maasp.platform.controller import StaticImageController
from maasp.platform.runtime import MaaSPRuntime

COFFEE_SRC_DIR = PROJECT_ROOT / "src" / "maasp" / "domains" / "minigames" / "coffeehouse"
COFFEE_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "coffeehouse"
WORLD_CAPTURES_DIR = PROJECT_ROOT / "docs" / "captures" / "world"


def _draw_icon(idx: int, size: tuple[int, int] = (68, 70)) -> np.ndarray:
    w, h = size
    palettes = [
        ((35, 65, 165), (210, 230, 245), "circle"),
        ((235, 225, 195), (90, 140, 210), "rect"),
        ((40, 145, 235), (20, 60, 140), "diamond"),
        ((60, 175, 70), (220, 245, 180), "triangle"),
        ((165, 50, 195), (245, 200, 255), "cross"),
        ((215, 155, 45), (255, 245, 210), "ring"),
        ((45, 95, 210), (195, 240, 255), "bars"),
    ]
    bg, fg, shape = palettes[idx % len(palettes)]
    tile = np.full((h, w, 3), (38, 36, 34), dtype=np.uint8)
    cv2.rectangle(tile, (8, 9), (w - 9, h - 10), bg, -1)
    cx, cy = w // 2, h // 2
    if shape == "circle":
        cv2.circle(tile, (cx, cy), 17, fg, -1)
        cv2.circle(tile, (cx, cy), 7, bg, -1)
    elif shape == "rect":
        cv2.rectangle(tile, (15, 16), (w - 15, h - 16), fg, -1)
    elif shape in {"diamond", "triangle"}:
        pts = (
            [[cx, 12], [w - 13, cy], [cx, h - 12], [13, cy]]
            if shape == "diamond"
            else [[cx, 12], [w - 13, h - 13], [13, h - 13]]
        )
        cv2.fillConvexPoly(tile, np.array(pts, dtype=np.int32), fg)
    elif shape == "cross":
        cv2.rectangle(tile, (cx - 6, 12), (cx + 6, h - 12), fg, -1)
        cv2.rectangle(tile, (12, cy - 6), (w - 12, cy + 6), fg, -1)
    elif shape == "ring":
        cv2.circle(tile, (cx, cy), 19, fg, 5)
    else:
        for bx in (15, 29, 43):
            cv2.rectangle(tile, (bx, 13), (bx + 8, h - 13), fg, -1)
    return tile


def _build_match_frame(
    layout: CoffeehouseLayout,
    *,
    step: MatchStep,
    order_slots: dict[int, int],
    selected_tiles: tuple[int, ...] = (),
    next_active: bool = False,
) -> np.ndarray:
    frame = np.full((layout.height, layout.width, 3), (28, 26, 24), dtype=np.uint8)
    icons: dict[int, np.ndarray] = {}
    for tile_idx in range(layout.tile_count(step)):
        tx, ty, tw, th = layout.tile_rect(tile_idx)
        icons[tile_idx] = _draw_icon(tile_idx, size=(tw, th))
        frame[ty : ty + th, tx : tx + tw] = icons[tile_idx]
    ox, oy, _, _ = layout.order_strip_rect()
    stride = float(layout.match["order_slot_stride_x"])
    rw, rh = layout.match["template_resize_wh"]
    for slot_idx, tile_idx in order_slots.items():
        sx, sy = round(ox + stride * slot_idx) + 8, oy + 12
        frame[sy : sy + int(rh), sx : sx + int(rw)] = cv2.resize(icons[tile_idx], (int(rw), int(rh)))
    dx, dy = (int(v) for v in layout.match["selected_badge"]["offset_xy"])
    half = int(layout.match["selected_badge"]["half_size"])
    for tile_idx in selected_tiles:
        cx, cy = layout.tile_center(tile_idx)
        frame[cy + dy - half : cy + dy + half, cx + dx - half : cx + dx + half] = (40, 220, 60)
    if next_active:
        nx, ny, nw, nh = layout.match["next_button"]["active_roi"]
        frame[ny : ny + nh, nx : nx + nw] = (80, 235, 110)
    return frame


@pytest.mark.unit
def test_coffeehouse_ast_isolation_and_ariadne_pipeline_guards() -> None:
    allowed = (
        "maasp.platform",
        "maasp.vision",
        "maasp.c3",
        "maasp.ariadne",
        "maasp.domains.minigames.coffeehouse",
    )
    for py_file in sorted(COFFEE_SRC_DIR.rglob("*.py")):
        tree = ast.parse(py_file.read_text(encoding="utf-8"))
        for node in ast.walk(tree):
            mods = (
                [a.name for a in node.names]
                if isinstance(node, ast.Import)
                else (
                    [node.module]
                    if isinstance(node, ast.ImportFrom) and node.level == 0 and node.module
                    else []
                )
            )
            for mod in mods:
                if mod == "maasp" or mod.startswith("maasp."):
                    assert mod.startswith(allowed), f"Forbidden import in {py_file.name}: {mod}"

    base_pipe = DEFAULT_RESOURCE_DIR / "pipeline"
    doc: dict[str, Any] = {}
    for sub in ("navigation", "domains/minigames/coffeehouse"):
        for pf in sorted((base_pipe / sub).glob("*.json")):
            doc.update(json.loads(pf.read_text(encoding="utf-8")))

    assert doc["SP_Goto_Coffeehouse"]["next"][:3] == [
        "SP_Coffee_LobbyReached",
        "[JumpBack]SP_Ariadne_GotoCoffee",
        "[JumpBack]SP_Coffee_DismissRulesModal",
    ]
    assert doc["SP_Ariadne_GotoCoffee"]["action"]["param"]["custom_action_param"] == {
        "target": "sp://minigame/coffeehouse",
        "fallback_on_failure": True,
    }
    assert doc["SP_Exit_Coffeehouse"]["next"][:3] == [
        "SP_MainWorld_Reached",
        "[JumpBack]SP_Coffee_ConfirmExit",
        "[JumpBack]SP_Ariadne_ExitCoffee",
    ]
    assert doc["SP_Ariadne_ExitCoffee"]["action"]["param"]["custom_action_param"] == {
        "target": "sp://world/idle",
        "fallback_on_failure": True,
    }
    assert doc["SP_Coffee_PlayMatch"]["attach"]["claim_rewards"] is False
    assert resolve_navigation_target("coffeehouse").raw == "sp://minigame/coffeehouse"
    assert (SP_GOTO_COFFEEHOUSE, SP_EXIT_COFFEEHOUSE) == ("SP_Goto_Coffeehouse", "SP_Exit_Coffeehouse")


@pytest.mark.unit
def test_fast_opencv_matcher_planner_qte_and_guards() -> None:
    layout = load_coffeehouse_layout()
    matcher = FastIngredientMatcher(layout)

    f_beans = _build_match_frame(layout, step=MatchStep.BEANS, order_slots={0: 1, 2: 4}, selected_tiles=(1,))
    assert matcher.match_order_self_template(f_beans, MatchStep.BEANS).required_tiles == (1, 4)
    assert matcher.match_order_hsv(f_beans, MatchStep.BEANS).required_tiles == (1, 4)
    assert matcher.detect_selected_tiles(f_beans, MatchStep.BEANS) == [1]

    f_mix = _build_match_frame(
        layout, step=MatchStep.MIX, order_slots={1: 0, 2: 3, 3: 6}, selected_tiles=(0, 3, 6), next_active=True
    )
    assert matcher.match_order_self_template(f_mix, MatchStep.MIX).required_tiles == (0, 3, 6)
    assert matcher.is_next_button_active(f_mix) is True

    rw, rh = layout.match["template_resize_wh"]
    trim = int(layout.match["template_trim_px"])
    bank = {
        j: cv2.resize(_draw_icon(j), (int(rw), int(rh)))[trim:-trim, trim:-trim]
        for j in range(layout.tile_count(MatchStep.MIX))
    }
    assert matcher.match_order_template_bank(f_mix, MatchStep.MIX, bank).required_tiles == (0, 3, 6)
    st_times = [matcher.match_order_self_template(f_mix, MatchStep.MIX).elapsed_ms for _ in range(30)]
    assert statistics.median(st_times) < 5.0

    assert (
        plan_tile_clicks(
            (0, 3), (0, 2, 3), next_active=True, step=MatchStep.MIX, allow_extra_ingredients=True
        ).kind
        is TileDecisionKind.SERVE_NEXT
    )
    assert (
        plan_tile_clicks(
            (0, 3), (0, 2, 3), next_active=True, step=MatchStep.MIX, allow_extra_ingredients=False
        ).kind
        is TileDecisionKind.RESET_ORDER
    )
    assert (
        plan_tile_clicks(
            (1, 4), (0, 1), next_active=False, step=MatchStep.BEANS, allow_extra_ingredients=True
        ).kind
        is TileDecisionKind.RESET_ORDER
    )

    frame_ok = np.zeros((720, 1280, 3), dtype=np.uint8)
    frame_red = frame_ok.copy()
    rx, ry, rw2, rh2 = layout.match["guards"]["settlement_cost_red_roi"]
    frame_red[ry : ry + rh2, rx : rx + rw2] = (30, 40, 220)
    assert matcher.is_reward_cost_insufficient(frame_red) is True
    assert CoffeehouseMatchAction(session=CoffeehouseSession()).decide_settlement_click(frame_ok)[0] == (
        "skip_exit_zero_stamina"
    )
    act_opt = CoffeehouseMatchAction(session=CoffeehouseSession(claim_rewards=True))
    assert act_opt.decide_settlement_click(frame_ok)[0] == "claim_reward_opt_in"
    assert act_opt.decide_settlement_click(frame_red)[0] == "abort_insufficient_free_time"

    heat_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    heat_frame[312:318, 845:859, 2] = 200
    assert matcher.check_heat_qte_release(heat_frame, 300) is True
    foam_frame = np.zeros((720, 1280, 3), dtype=np.uint8)
    foam_frame[310:340, 853:861] = (100, 190, 235)
    arrow = np.zeros((24, 24, 3), dtype=np.uint8)
    cv2.fillConvexPoly(arrow, np.array([[2, 2], [22, 12], [2, 22]], dtype=np.int32), (240, 240, 240))
    foam_frame[300:324, 810:834] = arrow
    assert matcher.analyze_foam_qte(foam_frame, arrow, prev_arrow_y=307.0).should_trigger is True

    session = CoffeehouseSession()
    session.configure_from_params({"mode": "fast_farm", "stage_index": 6, "runs": 3, "dry_run": True})
    session.cups_completed = 5
    assert session.mode is CoffeehouseMode.FAST_FARM and session.should_fast_quit_now is True
    assert CoffeehouseMatchAction.NAME in create_coffeehouse_actions(session=session, layout=layout)
    assert cli_main(["minigame", "coffeehouse", "--stage", "1", "--runs", "1", "--dry-run", "--json"]) == 0


@pytest.mark.ocr
@pytest.mark.slow
def test_coffeehouse_local_captures_if_present(tmp_path: Path) -> None:
    lobby_path = COFFEE_CAPTURES_DIR / "12_coffeehouse_lobby.png"
    if not lobby_path.is_file():
        pytest.skip("Local coffeehouse screenshot captures not present in git clone")
    matcher = FastIngredientMatcher()
    img_lobby = cv2.imread(str(lobby_path))
    assert img_lobby is not None and len(matcher.read_lobby_stages(img_lobby)) == 7

    box: dict[str, np.ndarray] = {"img": img_lobby}
    cfg = RuntimeConfig(
        resource_dir=DEFAULT_RESOURCE_DIR,
        resource_overlays=daily_resource_overlays(),
        user_dir=tmp_path,
        inference_provider="cpu",
    )
    with MaaSPRuntime(StaticImageController(lambda: box["img"]), cfg) as rt:
        detail = rt.run_task(
            "SP_Coffee_LobbyReached",
            pipeline_override={"SP_Coffee_LobbyReached": {"action": {"type": "DoNothing"}, "next": []}},
        )
        assert detail is not None and bool(detail.nodes[0].recognition and detail.nodes[0].recognition.hit)
