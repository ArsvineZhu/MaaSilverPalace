from __future__ import annotations

from pathlib import Path
from typing import Any

import cv2
import numpy as np
import pytest
from maa.define import CustomRecognitionResult

from maasp.domains.minigames.scarlet_gambit.models import GameState
from maasp.domains.minigames.scarlet_gambit.recognizers.layout import (
    load_character_specs,
    load_ui_layout,
    match_character_from_texts,
)
from maasp.host import create_runtime
from maasp.platform.config import DEFAULT_RESOURCE_DIR, PROJECT_ROOT, RuntimeConfig
from maasp.platform.controller import StaticImageController

CAP = PROJECT_ROOT / "docs" / "captures"


@pytest.mark.unit
def test_ui_layout_and_all_6_character_text_matching() -> None:
    layout = load_ui_layout(DEFAULT_RESOURCE_DIR)
    x, y, w, h = layout.roi("lobby_deck_info")
    assert x >= 0 and x + w <= 1280 and y >= 0 and y + h <= 720

    chars = load_character_specs(DEFAULT_RESOURCE_DIR)
    assert len(chars) >= 6
    for spec in chars:
        cid = str(spec["id"])
        aliases = [
            str(spec.get("name_en", "")),
            str(spec.get("name_zh", "")),
            *(str(k) for k in spec.get("keywords", ())),
        ]
        probe = next((a for a in aliases if a.strip()), cid)
        matched = match_character_from_texts([probe], chars)
        assert matched is not None and matched["id"] == cid


@pytest.mark.ocr
@pytest.mark.slow
def test_state_board_and_shop_readers_on_local_captures_if_present(tmp_path: Path) -> None:
    if not (CAP / "01_lobby.png").is_file():
        pytest.skip("Local Scarlet Gambit captures not present in git clone")
    fbox: dict[str, np.ndarray] = {"img": np.zeros((720, 1280, 3), dtype=np.uint8)}
    cfg = RuntimeConfig(resource_dir=DEFAULT_RESOURCE_DIR, user_dir=tmp_path, inference_provider="cpu")
    with create_runtime(StaticImageController(lambda: fbox["img"]), cfg) as rt:
        for fn, exp_state in (
            ("01_lobby.png", GameState.LOBBY),
            ("06_match_board.png", GameState.MATCH_BOARD),
            ("13_shop.png", GameState.TABLE_SERVICE_SHOP),
        ):
            p = CAP / fn
            if not p.is_file():
                continue
            img = cv2.imread(str(p))
            assert img is not None
            fbox["img"] = img
            det: Any = rt.run_task(
                "SG_State_Classifier", pipeline_override={"SG_State_Classifier": {"timeout": 300}}
            )
            assert det and det.nodes and det.nodes[0].recognition
            best = det.nodes[0].recognition.best_result
            assert isinstance(best, CustomRecognitionResult) and best.detail.get("state") == str(exp_state)
