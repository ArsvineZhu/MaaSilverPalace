"""MaaFramework CustomAction bindings backed by AriadneRouter (Layer 2)."""

from __future__ import annotations

import functools
import json
from collections.abc import Callable, Mapping
from pathlib import Path
from typing import Any

from maa.custom_action import CustomAction

from maasp.c3 import Actuators3C, ApproachOutcome, MoveDirection, load_c3_layout
from maasp.platform import (
    AnchorMode,
    ErrorCode,
    InputBus,
    InputBusProtocol,
    MaaSPError,
    PlatformCustomAction,
)
from maasp.vision import LocaleChain, RoiSpec, VisionEngine

from .router import AriadneRouter, VisionPort
from .uri import SP_ARIADNE_GOTO

DEFAULT_APPROACH_TERMS_PATH = Path(__file__).with_name("approach_terms.json")


@functools.lru_cache(maxsize=2)
def _load_approach_terms(path: str) -> dict[str, Any]:
    raw = json.loads(Path(path).read_text(encoding="utf-8"))
    if not isinstance(raw, dict):
        raise ValueError(f"Expected JSON object in {path}")
    return raw


def _roi_from_dict(raw: Mapping[str, Any]) -> RoiSpec:
    box = raw["box"]
    return RoiSpec(
        box=(int(box[0]), int(box[1]), int(box[2]), int(box[3])),
        anchor=AnchorMode(str(raw["anchor"]).lower()),
        label=str(raw.get("label", "")),
    )


def _make_default_c3_runner(
    vision: VisionPort,
    bus: InputBusProtocol,
) -> Callable[[Mapping[str, Any]], ApproachOutcome]:
    """Build a bounded last-meter 3C approach runner (<= 3 forward steps + F interact)."""
    layout = load_c3_layout()
    actuators = Actuators3C(bus, layout)
    data = _load_approach_terms(str(DEFAULT_APPROACH_TERMS_PATH))
    interact_roi = _roi_from_dict(data["interact_prompt_roi"])
    marker_roi = _roi_from_dict(data["floating_marker_roi"])
    default_terms: Mapping[str, Any] = data["default_terms"]
    skills: Mapping[str, Any] = data["skills"]

    def _run(params: Mapping[str, Any]) -> ApproachOutcome:
        skill_name = str(params.get("skill", ""))
        skill_cfg = skills.get(skill_name)
        if isinstance(skill_cfg, Mapping):
            terms = skill_cfg.get("terms", default_terms)
            step_ms = int(skill_cfg.get("step_ms", 850))
        else:
            terms = default_terms
            step_ms = 850

        for step_idx in range(4):
            ctx = vision.bind_frame(bus.capture())
            if vision.has_text(ctx, terms, roi=interact_roi):
                actuators.tap_interact()
                return ApproachOutcome.INTERACTED
            if step_idx < 3 and vision.has_text(ctx, terms, roi=marker_roi):
                actuators.move(MoveDirection.FORWARD, step_ms, sprint=False)
                continue
            break
        return ApproachOutcome.ESCALATE_TELEPORT

    return _run


class AriadneGotoAction(PlatformCustomAction):
    """Custom action routing pipeline nodes to a declarative ``sp://`` StateURI.

    When ``fallback_on_failure`` is true (used by ``[JumpBack]SP_Ariadne_*`` primary
    navigation nodes with ``max_hit: 1``), recoverable navigation misses yield
    ``RunResult(success=True)`` so MaaFramework jumps back to the parent entry node,
    retires ``SP_Ariadne_*`` via ``max_hit: 1``, and seamlessly executes the
    declarative fallback node chain. Non-recoverable safety redlines
    (``SAFETY_REDLINE_BLOCKED``, ``UIPI_PERMISSION_DENIED``) ALWAYS fail closed
    immediately with ``RunResult(success=False)`` and ``tasker.post_stop()``.
    """

    def __init__(
        self,
        router: AriadneRouter | None = None,
        default_target: str | None = None,
        *,
        locale: str = "zh_cn",
        router_factory: Callable[[Any], AriadneRouter] | None = None,
    ) -> None:
        super().__init__()
        self._router = router
        self._default_target = default_target
        self._locale = locale
        self._router_factory = router_factory
        self.last_outcome: tuple[str, str] | None = None

    def _resolve_router(self, context: Any) -> AriadneRouter:
        if self._router is not None:
            return self._router
        if self._router_factory is not None:
            return self._router_factory(context)
        vision = VisionEngine.from_context(context, locales=LocaleChain(active=self._locale))
        bus = InputBus(context.tasker.controller)
        return AriadneRouter(vision, bus, approach_skill=_make_default_c3_runner(vision, bus))

    def run(self, context: Any, argv: Any) -> CustomAction.RunResult:
        params = self.merged_params(context, argv)
        target_raw = params.get("target") or self._default_target
        if not target_raw:
            self.last_outcome = ("invalid_param", ErrorCode.NAVIGATION_FAILED.value)
            return CustomAction.RunResult(success=False)

        fallback_on_failure = bool(params.get("fallback_on_failure", False))
        try:
            obs = self._resolve_router(context).goto(str(target_raw))
            self.last_outcome = ("succeeded", obs.uri.raw)
            return CustomAction.RunResult(success=True)
        except MaaSPError as exc:
            if exc.code in {ErrorCode.SAFETY_REDLINE_BLOCKED, ErrorCode.UIPI_PERMISSION_DENIED}:
                self.last_outcome = ("aborted_redline", exc.code.value)
                tasker = getattr(context, "tasker", None)
                post_stop = getattr(tasker, "post_stop", None)
                if callable(post_stop):
                    post_stop()
                return CustomAction.RunResult(success=False)
            if fallback_on_failure:
                self.last_outcome = ("fallback_to_declarative", exc.code.value)
                return CustomAction.RunResult(success=True)
            self.last_outcome = ("failed", exc.code.value)
            return CustomAction.RunResult(success=False)


def create_ariadne_actions(
    router: AriadneRouter | None = None,
    *,
    locale: str = "zh_cn",
    router_factory: Callable[[Any], AriadneRouter] | None = None,
) -> dict[str, PlatformCustomAction]:
    """Expose MaaFramework custom actions backed by ``AriadneRouter``."""
    return {
        SP_ARIADNE_GOTO: AriadneGotoAction(
            router,
            locale=locale,
            router_factory=router_factory,
        ),
    }
