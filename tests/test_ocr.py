from __future__ import annotations

import numpy as np
import pytest
from maa.define import OCRResult
from maa.pipeline import JOCR, JRecognitionType

from maasp.composition import create_runtime
from maasp.platform.config import DEFAULT_OCR_MODEL_DIR, RuntimeConfig
from maasp.platform.controller import StaticImageController

pytestmark = [pytest.mark.ocr, pytest.mark.slow]


def test_ocr_model_files_present() -> None:
    for filename in ("det.onnx", "rec.onnx", "keys.txt"):
        path = DEFAULT_OCR_MODEL_DIR / filename
        assert path.is_file(), f"Missing OCR model asset: {path}"
        assert path.stat().st_size > 0, f"Empty OCR model asset: {path}"


def test_maafw_ocr_reads_english_and_numbers(
    runtime_config: RuntimeConfig,
    lobby_frame: np.ndarray,
) -> None:
    controller = StaticImageController(lobby_frame)

    with create_runtime(controller, runtime_config) as runtime:
        assert runtime.tasker is not None

        job = runtime.tasker.post_recognition(
            JRecognitionType.OCR,
            JOCR(roi=(0, 0, 1280, 720)),
            lobby_frame,
        ).wait()
        detail = job.get()
        assert detail is not None
        assert detail.status.succeeded
        assert len(detail.nodes) == 1

        reco = detail.nodes[0].recognition
        assert reco is not None
        assert reco.hit

        texts = [r.text for r in reco.all_results if isinstance(r, OCRResult)]
        joined = " | ".join(texts)

        assert any("Scarlet Gambit" in t for t in texts), f"OCR output: {joined}"
        assert any("260/300" in t for t in texts), f"OCR output: {joined}"
        assert any("Challenge" in t for t in texts), f"OCR output: {joined}"
        assert any("Red Rose" in t for t in texts), f"OCR output: {joined}"
