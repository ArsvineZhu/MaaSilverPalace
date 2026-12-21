"""L3 `希尔伯特旅馆` (Hilbert Hotel) state machine reusing L1 CombatKernel & L2 SettingsGuard."""

from __future__ import annotations

import time
from collections.abc import Callable
from contextlib import AbstractContextManager, nullcontext
from typing import Any

import cv2
import numpy as np
from maa.controller import Controller

from maasp.ariadne import AutomationSettingsProfile, SettingsGuard
from maasp.c3 import (
    Actuators3C,
    CombatKernel,
    CombatKernelConfig,
    MinimapRadarSensor,
    MoveDirection,
    load_c3_layout,
)
from maasp.platform import InputBus, OcrEntry, OcrReader, normalize_ocr_text
from maasp.platform.controller import capture_frame
from maasp.platform.telemetry import RunTelemetry, StuckStateTracker
from maasp.vision import VisionEngine

from .catalog import HilbertLayout, load_hilbert_layout
from .models import HilbertConfig, HilbertRunResult, HilbertState, HilbertStopReason

_VK_ESC = 0x1B
_VK_F = 0x46
_VK_F2 = 0x71


def _entries_text(entries: list[OcrEntry]) -> str:
    return " ".join(text for _, text in entries)


def _match_kw(text: str, keywords: tuple[str, ...]) -> bool:
    norm = normalize_ocr_text(text)
    return bool(norm) and any(normalize_ocr_text(kw) in norm for kw in keywords if kw)


def _fingerprint(frame_bgr: np.ndarray) -> bytes:
    small = cv2.resize(frame_bgr, (32, 18), interpolation=cv2.INTER_AREA)
    gray = cv2.cvtColor(small, cv2.COLOR_BGR2GRAY) if small.ndim == 3 else small
    return bytes((gray // 16).astype(np.uint8).tobytes())


def classify_active_hilbert_fast(
    frame_bgr: np.ndarray,
    ocr_fn: OcrReader,
    layout: HilbertLayout,
) -> HilbertState | None:
    """Single-ROI fast check keeping L1 CombatKernel hot loops at high frequency."""
    obj = _entries_text(ocr_fn(frame_bgr, layout.roi("combat_objective")))
    if _match_kw(obj, layout.keywords("combat_active")):
        return None
    title = _entries_text(ocr_fn(frame_bgr, layout.roi("modal_title")))
    if _match_kw(title, layout.keywords("catalyst_pick")):
        return HilbertState.CATALYST_PICK
    if _match_kw(title, layout.keywords("courtesy_pick")):
        return HilbertState.COURTESY_CARD_PICK
    return classify_hilbert_state(frame_bgr, ocr_fn, layout)


def classify_hilbert_state(
    frame_bgr: np.ndarray,
    ocr_fn: OcrReader,
    layout: HilbertLayout,
) -> HilbertState:
    """Classify the current Hilbert Hotel UI or room frame from externalized ROIs."""
    banner = _entries_text(ocr_fn(frame_bgr, layout.roi("banner")))
    settle_actions = _entries_text(ocr_fn(frame_bgr, layout.roi("settlement_actions")))
    confirm_title = _entries_text(ocr_fn(frame_bgr, layout.roi("exit_confirm_title")))
    combined_banner = f"{banner} {settle_actions}"
    if _match_kw(f"{confirm_title} {combined_banner}", layout.keywords("exit_confirm")):
        return HilbertState.EXIT_CONFIRM
    if _match_kw(combined_banner, layout.keywords("settlement")):
        return HilbertState.SETTLEMENT

    loading = _entries_text(ocr_fn(frame_bgr, layout.roi("loading")))
    if _match_kw(loading, layout.keywords("loading")):
        return HilbertState.LOADING

    title = _entries_text(ocr_fn(frame_bgr, layout.roi("modal_title")))
    if _match_kw(title, layout.keywords("catalyst_pick")):
        return HilbertState.CATALYST_PICK
    if _match_kw(title, layout.keywords("courtesy_pick")):
        return HilbertState.COURTESY_CARD_PICK
    if _match_kw(title, layout.keywords("pause_menu")):
        return HilbertState.PAUSE_MENU

    weekly = _entries_text(ocr_fn(frame_bgr, layout.roi("weekly_title")))
    if _match_kw(weekly, layout.keywords("weekly_modal")):
        return HilbertState.WEEKLY_REWARD_MODAL

    checkin = _entries_text(ocr_fn(frame_bgr, layout.roi("checkin_action")))
    if _match_kw(checkin, layout.keywords("tier_select")):
        return HilbertState.TIER_SELECT

    combat_obj = _entries_text(ocr_fn(frame_bgr, layout.roi("combat_objective")))
    if _match_kw(combat_obj, layout.keywords("combat_active")):
        return HilbertState.COMBAT_ACTIVE

    room_obj = _entries_text(ocr_fn(frame_bgr, layout.roi("room_objective")))
    if _match_kw(room_obj, layout.keywords("room_transition")):
        return HilbertState.ROOM_TRANSITION
    if _match_kw(room_obj, layout.keywords("room_idle")):
        return HilbertState.ROOM_IDLE

    left_rail = _entries_text(ocr_fn(frame_bgr, layout.roi("zone_left_rail")))
    if _match_kw(left_rail, layout.keywords("zone_lobby")):
        return HilbertState.ZONE_LOBBY

    todo_tabs = _entries_text(ocr_fn(frame_bgr, layout.roi("todo_tab_bar")))
    if _match_kw(f"{title} {todo_tabs}", layout.keywords("todo_panel")):
        return HilbertState.TODO_PANEL

    prompt = _entries_text(ocr_fn(frame_bgr, layout.roi("interact_prompt")))
    if _match_kw(prompt, layout.keywords("room_idle")):
        return HilbertState.ROOM_IDLE
    if _match_kw(prompt, layout.keywords("room_transition")):
        return HilbertState.ROOM_TRANSITION
    if _match_kw(f"{title} {room_obj}", layout.keywords("shop_or_event")):
        return HilbertState.SHOP_OR_EVENT

    world = _entries_text(ocr_fn(frame_bgr, layout.roi("world_hud")))
    if _match_kw(world, layout.keywords("world_idle")):
        return HilbertState.WORLD_IDLE

    pause_actions = _entries_text(ocr_fn(frame_bgr, layout.roi("pause_actions")))
    if _match_kw(pause_actions, layout.keywords("pause_menu")):
        return HilbertState.PAUSE_MENU

    return HilbertState.UNKNOWN


class HilbertRunner:
    """Orchestrates zero-stamina `希尔伯特旅馆` runs using shared L1 CombatKernel."""

    def __init__(
        self,
        controller: Controller | Any,
        *,
        ocr_fn: OcrReader,
        config: HilbertConfig | None = None,
        layout: HilbertLayout | None = None,
        controls_3c: Actuators3C | None = None,
        settings_guard: AbstractContextManager[Any] | None = None,
        telemetry: RunTelemetry | None = None,
        stuck_tracker: StuckStateTracker | None = None,
        sleep_fn: Callable[[float], None] = time.sleep,
        clock_fn: Callable[[], float] = time.monotonic,
        cancel_check: Callable[[], bool] | None = None,
    ) -> None:
        self._controller = controller
        self._ocr_fn = ocr_fn
        self._config = config or HilbertConfig()
        self._layout = layout or load_hilbert_layout()
        self._bus = InputBus(controller)
        self._c3_layout = load_c3_layout()
        self._controls = controls_3c or Actuators3C(
            self._bus,
            self._c3_layout,
            dry_run=self._config.dry_run,
        )
        self._settings_guard = settings_guard
        self._telemetry = telemetry or RunTelemetry()
        self._stuck = stuck_tracker or StuckStateTracker(
            warn_threshold=5,
            max_repeats=12,
            max_unknown_retries=12,
        )
        self._sleep = sleep_fn
        self._clock = clock_fn
        self._cancel_check = cancel_check
        self._logs: list[str] = []

    def _log(self, msg: str) -> None:
        self._logs.append(msg)

    def _is_cancelled(self) -> bool:
        return bool(self._cancel_check is not None and self._cancel_check())

    def _click(self, point: tuple[int, int]) -> None:
        if not self._config.dry_run:
            self._controller.post_click(int(point[0]), int(point[1])).wait()

    def _press_key(self, vk: int) -> None:
        if not self._config.dry_run:
            self._controller.post_click_key(int(vk)).wait()

    def _guard_context(self) -> AbstractContextManager[Any]:
        if not self._config.use_settings_guard:
            return nullcontext()
        if self._settings_guard is None:
            profile = AutomationSettingsProfile(
                simplified_combat=True,
                minimap_lock_north=True,
                restore_on_exit=self._config.restore_settings_on_exit,
            )
            self._settings_guard = SettingsGuard(
                VisionEngine(ocr_reader=self._ocr_fn),
                self._bus,
                profile=profile,
                dry_run=self._config.dry_run,
                sleep_fn=self._sleep,
            )
        return self._settings_guard

    def _build_result(
        self,
        *,
        succeeded: bool,
        rooms_cleared: int,
        stop_reason: HilbertStopReason,
        t_start: float,
    ) -> HilbertRunResult:
        self._telemetry.mark_finished()
        return HilbertRunResult(
            succeeded=succeeded,
            rooms_cleared=rooms_cleared,
            tier=self._config.tier,
            difficulty=self._config.difficulty,
            stop_reason=stop_reason,
            elapsed_s=max(0.0, self._clock() - t_start),
            logs=tuple(self._logs),
            telemetry_summary=self._telemetry.to_dict(),
        )

    def _run_combat_room(
        self,
        radar_sensor: MinimapRadarSensor,
    ) -> tuple[HilbertState, str, np.ndarray | None]:
        kernel = CombatKernel(
            self._controller,
            self._controls,
            self._c3_layout,
            radar_sensor=radar_sensor,
            sleep_fn=self._sleep,
            clock_fn=self._clock,
        )
        kcfg = CombatKernelConfig(
            max_duration_s=self._config.combat_timeout_s,
            main_dps_slot=self._config.main_dps_slot,
        )

        def _check_exit(cf: np.ndarray) -> HilbertState | None:
            return classify_active_hilbert_fast(cf, self._ocr_fn, self._layout)

        kres = kernel.run(kcfg, check_exit=_check_exit, cancel_check=self._is_cancelled)
        self._log(
            f"hilbert_kernel_done stop={kres.stop_reason} ticks={kres.ticks} "
            f"parries={kres.parries} dodges={kres.dodges} pre_alerts={kres.pre_alerts} "
            f"gap_closes={kres.gap_closes} elapsed_s={kres.elapsed_s:.2f}"
        )
        if kres.ticks > 0:
            self._telemetry.record_action((kres.elapsed_s * 1000.0) / float(kres.ticks))
        if kres.stop_reason == "cancelled":
            return HilbertState.UNKNOWN, "cancelled", kres.last_frame
        if kres.stop_reason == "timeout":
            return HilbertState.UNKNOWN, "timeout", kres.last_frame
        assert kres.exit_value is not None
        return kres.exit_value, "exit_predicate", kres.last_frame

    def run(self) -> HilbertRunResult:
        """Execute zero-stamina Hilbert Hotel runs up to `max_rooms` rooms."""
        t_start = self._clock()
        self._logs.clear()
        self._telemetry.reset()
        self._stuck.reset()

        if self._config.dry_run:
            self._log(
                f"dry_run_complete tier={self._config.tier} "
                f"difficulty={self._config.difficulty} max_rooms={self._config.max_rooms}"
            )
            return self._build_result(
                succeeded=True,
                rooms_cleared=0,
                stop_reason=HilbertStopReason.DRY_RUN_COMPLETE,
                t_start=t_start,
            )

        radar = MinimapRadarSensor(self._c3_layout)
        rooms_cleared = 0
        opened_todo = False
        teleported_to_maid = False
        exiting_run = False
        room_combat_counted = False
        pending_state: tuple[HilbertState, np.ndarray | None] | None = None
        stop_reason = HilbertStopReason.COMPLETED_ROOMS
        succeeded = True

        with self._guard_context():
            while True:
                if self._is_cancelled():
                    stop_reason, succeeded = HilbertStopReason.CANCELLED, False
                    break
                if (self._clock() - t_start) >= self._config.session_timeout_s:
                    stop_reason, succeeded = HilbertStopReason.TIMEOUT, False
                    break

                if pending_state is not None:
                    state, pf = pending_state
                    pending_state = None
                    frame = pf if pf is not None else capture_frame(self._controller)
                else:
                    frame = capture_frame(self._controller)
                    state = classify_hilbert_state(frame, self._ocr_fn, self._layout)

                decision = self._stuck.observe(
                    state.value,
                    _fingerprint(frame),
                    animating=state in (HilbertState.LOADING, HilbertState.COMBAT_ACTIVE),
                )
                if decision.status == "abort":
                    stop_reason, succeeded = HilbertStopReason.STUCK_ABORT, False
                    break
                if decision.status == "recover":
                    self._telemetry.record_stuck_recovery()
                    self._click(self._layout.click_xy("neutral_dismiss"))

                if state is HilbertState.LOADING:
                    self._sleep(0.8)
                    continue
                if state is HilbertState.WORLD_IDLE:
                    if exiting_run:
                        stop_reason = HilbertStopReason.COMPLETED_ROOMS
                        break
                    if teleported_to_maid:
                        self._log("hilbert_interact_maid")
                        self._press_key(_VK_F)
                        self._sleep(1.5)
                        teleported_to_maid = False
                    elif not opened_todo:
                        self._log("hilbert_open_todo_f2")
                        self._press_key(_VK_F2)
                        opened_todo = True
                        self._sleep(1.1)
                    else:
                        self._press_key(_VK_F)
                        self._sleep(1.2)
                    continue
                if state is HilbertState.TODO_PANEL:
                    self._log("hilbert_todo_select_and_teleport")
                    self._click(self._layout.click_xy("hilbert_tab"))
                    self._sleep(0.7)
                    self._click(self._layout.click_xy("hilbert_card"))
                    teleported_to_maid = True
                    self._sleep(2.4)
                    continue
                if state is HilbertState.WEEKLY_REWARD_MODAL:
                    self._log("hilbert_close_weekly_modal")
                    self._click(self._layout.click_xy("close_x"))
                    self._sleep(0.8)
                    continue
                if state is HilbertState.ZONE_LOBBY:
                    if exiting_run:
                        self._log("hilbert_exit_zone_lobby")
                        self._click(self._layout.click_xy("close_x"))
                        self._sleep(1.0)
                        continue
                    tier_idx = max(0, min(len(self._layout.tier_positions) - 1, self._config.tier - 1))
                    pt = self._layout.tier_positions[tier_idx]
                    self._log(f"hilbert_select_tier tier={self._config.tier} xy={pt}")
                    self._click(pt)
                    self._sleep(1.0)
                    continue
                if state is HilbertState.TIER_SELECT:
                    if exiting_run:
                        self._log("hilbert_exit_tier_select")
                        self._click(self._layout.click_xy("close_x"))
                        self._sleep(1.0)
                        continue
                    diff_idx = max(
                        0, min(len(self._layout.difficulty_positions) - 1, self._config.difficulty - 1)
                    )
                    pt = self._layout.difficulty_positions[diff_idx]
                    self._log(f"hilbert_checkin diff={self._config.difficulty} xy={pt}")
                    self._click(pt)
                    self._sleep(0.45)
                    self._click(self._layout.click_xy("checkin_btn"))
                    self._sleep(3.0)
                    continue
                if state is HilbertState.ROOM_IDLE:
                    room_combat_counted = False
                    if rooms_cleared >= self._config.max_rooms:
                        exiting_run = True
                        self._log("hilbert_target_rooms_reached_esc_exit")
                        self._press_key(_VK_ESC)
                        self._sleep(0.9)
                        continue
                    self._log("hilbert_start_room_combat")
                    self._press_key(_VK_F)
                    self._sleep(1.5)
                    continue
                if state is HilbertState.COMBAT_ACTIVE:
                    next_state, kstop, last_f = self._run_combat_room(radar)
                    if kstop == "cancelled":
                        stop_reason, succeeded = HilbertStopReason.CANCELLED, False
                        break
                    if kstop == "timeout":
                        stop_reason, succeeded = HilbertStopReason.TIMEOUT, False
                        break
                    if not room_combat_counted and next_state in (
                        HilbertState.CATALYST_PICK,
                        HilbertState.COURTESY_CARD_PICK,
                        HilbertState.ROOM_TRANSITION,
                    ):
                        rooms_cleared += 1
                        room_combat_counted = True
                        self._log(f"hilbert_room_cleared count={rooms_cleared}/{self._config.max_rooms}")
                    if next_state is not HilbertState.UNKNOWN:
                        pending_state = (next_state, last_f)
                    continue
                if state in (HilbertState.CATALYST_PICK, HilbertState.COURTESY_CARD_PICK):
                    if not room_combat_counted:
                        rooms_cleared += 1
                        room_combat_counted = True
                    card_idx = max(
                        0, min(len(self._layout.card_positions) - 1, self._config.preferred_card_index)
                    )
                    self._log(f"hilbert_pick_card state={state.value} idx={card_idx}")
                    self._click(self._layout.card_positions[card_idx])
                    self._sleep(0.45)
                    self._click(self._layout.click_xy("card_confirm"))
                    self._sleep(1.6)
                    continue
                if state is HilbertState.ROOM_TRANSITION:
                    if rooms_cleared >= self._config.max_rooms:
                        exiting_run = True
                        self._log("hilbert_target_rooms_reached_esc_exit")
                        self._press_key(_VK_ESC)
                        self._sleep(0.9)
                        continue
                    self._log("hilbert_grapple_and_enter_next_room")
                    self._press_key(_VK_F)
                    self._sleep(1.8)
                    self._controls.move(
                        MoveDirection.FORWARD, 1300, sprint=False, cancel_check=self._is_cancelled
                    )
                    self._sleep(2.2)
                    continue
                if state is HilbertState.SHOP_OR_EVENT:
                    self._log("hilbert_skip_shop_or_event")
                    self._click(self._layout.click_xy("close_x"))
                    self._sleep(0.9)
                    continue
                if state is HilbertState.PAUSE_MENU:
                    exiting_run = True
                    self._log("hilbert_pause_save_and_exit")
                    self._click(self._layout.click_xy("pause_save"))
                    self._sleep(1.5)
                    continue
                if state is HilbertState.EXIT_CONFIRM:
                    exiting_run = True
                    self._click(self._layout.click_xy("exit_confirm_ok"))
                    self._sleep(1.8)
                    continue
                if state is HilbertState.SETTLEMENT:
                    exiting_run = True
                    settle_txt = _entries_text(self._ocr_fn(frame, self._layout.roi("settlement_actions")))
                    banner_txt = _entries_text(self._ocr_fn(frame, self._layout.roi("banner")))
                    if _match_kw(f"{banner_txt} {settle_txt}", self._layout.keywords("exit_confirm")):
                        self._log("hilbert_settlement_confirm_modal")
                        self._click(self._layout.click_xy("exit_confirm_ok"))
                        self._sleep(1.8)
                        continue
                    self._log("hilbert_settlement_exit")
                    btn_key = (
                        "defeat_settle"
                        if _match_kw(f"{banner_txt} {settle_txt}", self._layout.keywords("defeat_settle"))
                        else "settlement_close"
                    )
                    self._click(self._layout.click_xy(btn_key))
                    self._sleep(2.2)
                    if btn_key == "settlement_close":
                        stop_reason = HilbertStopReason.SETTLEMENT_COMPLETE
                        break
                    continue

                self._telemetry.record_unknown_retry()
                self._sleep(0.5)

        return self._build_result(
            succeeded=succeeded,
            rooms_cleared=rooms_cleared,
            stop_reason=stop_reason,
            t_start=t_start,
        )
