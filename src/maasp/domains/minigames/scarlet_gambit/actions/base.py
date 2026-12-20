from __future__ import annotations

from pathlib import Path

import numpy as np
from maa.context import Context
from maa.custom_action import CustomAction

from maasp.platform.runtime import PlatformCustomAction

from ..recognizers.layout import UILayout, load_ui_layout
from ..recognizers.state import image_fingerprint
from ..session import RunSession

VK_ESCAPE = 0x1B


class BaseCustomAction(PlatformCustomAction):
    """Shared helpers for Scarlet Gambit MaaFramework 6.0 CustomAction subclasses."""

    def __init__(
        self,
        session: RunSession | None = None,
        *,
        layout: UILayout | None = None,
        resource_dir: Path | None = None,
    ) -> None:
        super().__init__()
        self.session = session
        eff_res = resource_dir or (session.resource_dir if session else None)
        pref_loc = session.locale if session else None
        self._layout = layout or load_ui_layout(eff_res, preferred_locale=pref_loc)

    @property
    def layout(self) -> UILayout:
        return self._layout

    def observe_stuck_state(
        self,
        context: Context,
        argv: CustomAction.RunArg,
        *,
        state_name: str,
        frame: np.ndarray | None = None,
        animating: bool = False,
        dry_run: bool = False,
    ) -> str:
        """Run bounded stuck-state detection & recovery via RunSession.stuck_tracker.

        Returns `'ok'`, `'recovered'`, or `'abort'`.
        """
        session = self.session
        if session is None:
            return "ok"

        fp_bytes = b""
        if frame is not None:
            fp_bytes = image_fingerprint(frame)
        elif argv.reco_detail and argv.reco_detail.best_result is not None:
            detail = getattr(argv.reco_detail.best_result, "detail", None)
            if isinstance(detail, dict):
                fp_hex = str(detail.get("frame_fingerprint", ""))
                if fp_hex:
                    try:
                        fp_bytes = bytes.fromhex(fp_hex)
                    except ValueError:
                        fp_bytes = fp_hex.encode("utf-8")

        decision = session.stuck_tracker.observe(state_name, fp_bytes, animating=animating)
        if decision.status == "ok":
            return "ok"

        if decision.status == "recover":
            session.telemetry.record_stuck_recovery()
            session.log(f"STUCK RECOVERY: {decision.reason}")
            if not dry_run:
                self.click_key(context, VK_ESCAPE)
                self.sleep_cancellable(context, self._layout.timing_s("modal_settle_delay", 0.35))
            return "recovered"

        session.log(f"STUCK ABORT: {decision.reason}")
        context.override_next(argv.node_name, ["SG_Stop"])
        return "abort"
